package reviewtask

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/PVRLabs/aibadger/internal/protocol"
)

func TestRepositoryLabelUsesSafeBoundedBasename(t *testing.T) {
	long := strings.Repeat("界", maxRepositoryLabelBytes)
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "normal", input: "/tmp/aibadger", want: "aibadger"},
		{name: "empty", input: "", want: repositoryFallbackLabel},
		{name: "root", input: string(filepath.Separator), want: repositoryFallbackLabel},
		{name: "dot", input: ".", want: repositoryFallbackLabel},
		{name: "spaces", input: "/tmp/my review", want: "my review"},
		{name: "unicode", input: "/tmp/秘密", want: "秘密"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := repositoryLabel(tt.input); got != tt.want {
				t.Fatalf("repositoryLabel(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}

	sanitized := sanitizeRepositoryLabel("bad\nname[with]:\tcontrols\u2028")
	if sanitized != "bad_name_with___controls_" {
		t.Fatalf("sanitized framing characters = %q", sanitized)
	}
	if strings.ContainsAny(sanitized, "\r\n[]:") || !utf8.ValidString(sanitized) {
		t.Fatalf("sanitized label = %q, want valid one-line framing-safe output", sanitized)
	}
	if got := sanitizeRepositoryLabel(long); len(got) != 126 || !utf8.ValidString(got) {
		t.Fatalf("long label = %d bytes, valid UTF-8 = %v; want 126-byte UTF-8 boundary", len(got), utf8.ValidString(got))
	}
	if got := sanitizeRepositoryLabel(""); got != repositoryFallbackLabel {
		t.Fatalf("empty sanitized label = %q, want fallback %q", got, repositoryFallbackLabel)
	}
}

func TestBuildInitialReviewPayloadMarksBasenameAndCountsMarkerBytes(t *testing.T) {
	set := ChangeSet{Mode: ModeDefault, Changes: []Change{{Path: "app.go", Kind: ChangeAdded, Patch: "diff --git a/app.go b/app.go\n+package main"}}}
	root := filepath.Join(t.TempDir(), "privacy-safe-repo")
	result := buildInitialReviewPayload(root, set, "", reviewPayloadLimits{maxPayloadBytes: 4096, maxFileBytes: 1024}, readStableReviewFile)
	if result.Failure != PayloadFailureNone {
		t.Fatalf("result failure = %q", result.Failure)
	}
	wantMarker := "[REPOSITORY: privacy-safe-repo]\n"
	markerIndex := strings.Index(result.Payload.Prompt, wantMarker)
	taskIndex := strings.Index(result.Payload.Prompt, "[TASK]")
	if markerIndex <= taskIndex {
		t.Fatalf("prompt marker/task order = marker:%d task:%d; want task before marker", markerIndex, taskIndex)
	}
	if strings.Contains(result.Payload.Prompt, root) || result.Payload.RepositoryLabel != "privacy-safe-repo" {
		t.Fatalf("payload exposed root or wrong label: %#v", result.Payload)
	}

	files := []FileContext{{Path: "app.go", Status: ContextAddedPatch, suppressStatus: true}}
	minimum := renderInitialReviewPromptForLabel("privacy-safe-repo", set, "", files, 1024)
	markerBytes := len(repositoryMarker("privacy-safe-repo"))
	markerOffset := strings.Index(minimum, repositoryMarker("privacy-safe-repo"))
	if markerOffset < 0 {
		t.Fatalf("minimum payload omitted repository marker:\n%s", minimum)
	}
	withoutMarker := minimum[:markerOffset] + minimum[markerOffset+markerBytes:]
	if len(minimum) != len(withoutMarker)+markerBytes {
		t.Fatalf("minimum payload = %d, body = %d, marker = %d; marker was not counted", len(minimum), len(withoutMarker), markerBytes)
	}
	if got := buildInitialReviewPayload(root, set, "", reviewPayloadLimits{maxPayloadBytes: len(minimum) - 1, maxFileBytes: 1024}, readStableReviewFile); got.Failure != PayloadFailureMandatoryOverflow {
		t.Fatalf("one byte below marker-inclusive mandatory payload = %q, want overflow", got.Failure)
	}
}

func TestBuildInitialReviewPayloadTopologyKeepsGlobalPositionAndMarkerPlacement(t *testing.T) {
	repo := newGitRepo(t)
	writeTrackedFile(t, repo, "app.go", "package main\n// changed\n")
	result, err := BuildInitialReviewPayload(repo, Options{Mode: ModeDefault, IncludeTopology: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Failure != PayloadFailureNone {
		t.Fatalf("result failure = %q", result.Failure)
	}
	prompt := result.Payload.Prompt
	marker := strings.Index(prompt, "[REPOSITORY:")
	topology := strings.Index(prompt, "[PROJECT TOPOLOGY]")
	task := strings.Index(prompt, "[TASK]")
	reviewContext := strings.Index(prompt, "[REVIEW CONTEXT:")
	if marker < 0 || topology < 0 || task < 0 || reviewContext < 0 || !(topology < task && task < marker && marker < reviewContext) {
		t.Fatalf("section order topology=%d task=%d marker=%d review_context=%d:\n%s", topology, task, marker, reviewContext, prompt)
	}
}

func TestBuildInitialReviewPayloadIncludesEligibleCurrentFilesAndStatuses(t *testing.T) {
	repo := newGitRepo(t)
	writeTrackedFile(t, repo, "app.go", "package main\n// current supporting content\n")
	writeTrackedFile(t, repo, "added.go", "package added\n")
	writeTrackedFile(t, repo, ".env", "TOKEN=secret\n")
	runGitCmd(t, repo, "add", "added.go")

	result, err := BuildInitialReviewPayload(repo, Options{Mode: ModeDefault, ExtraFocus: "  Check concurrency.  "})
	if err != nil {
		t.Fatalf("BuildInitialReviewPayload() error = %v", err)
	}
	if result.Failure != PayloadFailureNone {
		t.Fatalf("Failure = %q", result.Failure)
	}
	statuses := payloadStatuses(result.Payload.Files)
	if statuses["app.go"] != ContextIncluded || statuses["added.go"] != ContextAddedPatch {
		t.Fatalf("statuses = %v", statuses)
	}
	if _, ok := statuses[".env"]; ok {
		t.Fatalf("sensitive untracked path received a payload status: %v", statuses)
	}
	if !strings.Contains(result.Payload.Prompt, "Check concurrency.") || !strings.Contains(result.Payload.Prompt, "current supporting content") {
		t.Fatalf("prompt missing guidance or supporting content:\n%s", result.Payload.Prompt)
	}
	for _, want := range []string{
		"[TASK]",
		"[CONSTRAINT]",
		"If additional unchanged context is genuinely necessary",
		"FILE:<path>",
		"PREFIX:<path>#<literal prefix from the start of the target line>",
		"NEAR:<path>#<literal string from a nearby unique line or comment>",
	} {
		if !strings.Contains(result.Payload.Prompt, want) {
			t.Fatalf("prompt missing shared review instruction %q:\n%s", want, result.Payload.Prompt)
		}
	}
	if strings.Count(result.Payload.Prompt, "package added") != 1 {
		t.Fatalf("added file was duplicated:\n%s", result.Payload.Prompt)
	}
	if strings.Contains(result.Payload.Prompt, "Path: .env") {
		t.Fatalf("sensitive file was duplicated as supporting context:\n%s", result.Payload.Prompt)
	}
	if strings.Contains(result.Payload.Prompt, ".env") || strings.Contains(result.Payload.Prompt, "TOKEN=secret") {
		t.Fatalf("sensitive untracked path or contents leaked:\n%s", result.Payload.Prompt)
	}
}

func TestSensitiveTrackedPathsIncludesSortedDeduplicatedRenamePaths(t *testing.T) {
	got := sensitiveTrackedPaths([]Change{
		{Path: "config/credentials.json", PreviousPath: ".env"},
		{Path: ".env", PreviousPath: "notes.txt"},
		{Path: "cmd/app.go", PreviousPath: "config/credentials.json"},
	})
	want := []string{".env", "config/credentials.json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sensitiveTrackedPaths() = %v, want %v", got, want)
	}
}

func TestInitialContextStatusTreatsSensitiveRenameSourceAsSensitive(t *testing.T) {
	got := initialContextStatus(Change{Path: "config/runtime.txt", PreviousPath: ".env", Kind: ChangeRenamed})
	if got != ContextSensitive {
		t.Fatalf("initialContextStatus() = %q, want %q", got, ContextSensitive)
	}
}

func TestRenderReviewContextFencesAndPreservesMarkdownSource(t *testing.T) {
	badge := "[![GitHub stars](https://img.shields.io/github/stars/PVRLabs/statlite?style=flat)](https://github.com/PVRLabs/statlite/stargazers)"
	diff := "+" + badge + "\n+```md\n+inside\n+```\n+````"
	content := badge + "\n```md\ninside\n```\n````\n"
	got := renderReviewContext(
		oneModifiedChangeSet("README.md", diff),
		[]FileContext{{Path: "README.md", Content: content, Status: ContextIncluded}},
		64*1024,
	)

	for _, want := range []string{
		"Diff:\n`````diff\n" + diff + "\n`````",
		"Path: README.md\n`````text\n" + content + "`````",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("payload did not preserve safely fenced source %q:\n%s", want, got)
		}
	}
}

func TestBuildInteractiveContextIncludesTrackedDiffStats(t *testing.T) {
	repo := newGitRepo(t)
	writeTrackedFile(t, repo, "app.go", "package main\n// one\n// two\n")

	ctx, err := BuildInteractiveContext(repo, Options{Mode: ModeDefault})
	if err != nil {
		t.Fatal(err)
	}
	if len(ctx.Attachments) != 1 {
		t.Fatalf("attachments = %d, want 1", len(ctx.Attachments))
	}
	attachment := ctx.Attachments[0]
	if !strings.HasPrefix(attachment.Text, "[REPOSITORY: "+repositoryLabel(repo)+"]\n") {
		t.Fatalf("interactive review attachment does not begin with basename marker:\n%s", attachment.Text)
	}
	if strings.Contains(attachment.Text, repo) {
		t.Fatalf("interactive review attachment leaked absolute root %q", repo)
	}
	if attachment.FilesChanged != 1 || attachment.Additions != 2 || attachment.Deletions != 4 {
		t.Fatalf("stats = files:%d +%d/-%d, want files:1 +2/-4", attachment.FilesChanged, attachment.Additions, attachment.Deletions)
	}
	if strings.Contains(ctx.Goal, "[REPOSITORY:") {
		t.Fatalf("editable review guidance unexpectedly contains repository marker: %q", ctx.Goal)
	}
}

func TestBuildInitialReviewPayloadIncludesSmallUntrackedWorkingTreeAddition(t *testing.T) {
	repo := newGitRepo(t)
	writeTrackedFile(t, repo, "notes/new.go", "package notes\nconst hidden = 42\n")

	result, err := BuildInitialReviewPayload(repo, Options{Mode: ModeDefault})
	if err != nil {
		t.Fatal(err)
	}
	if result.Failure != PayloadFailureNone || len(result.Payload.ChangeSet.Changes) != 0 {
		t.Fatalf("result = %+v", result)
	}
	if !strings.Contains(result.Payload.Prompt, "[REVIEW CONTEXT: GIT-UNTRACKED FILES]") || !strings.Contains(result.Payload.Prompt, "untracked working-tree additions") || !strings.Contains(result.Payload.Prompt, "notes/new.go") {
		t.Fatalf("prompt missing untracked path section:\n%s", result.Payload.Prompt)
	}
	if !strings.Contains(result.Payload.Prompt, "[REVIEW CONTEXT: UNTRACKED WORKING-TREE ADDITION]") || !strings.Contains(result.Payload.Prompt, "const hidden") || strings.Contains(result.Payload.Prompt, "Diff:") {
		t.Fatalf("untracked addition was not represented as complete working-tree content:\n%s", result.Payload.Prompt)
	}
}

func TestBuildInitialReviewPayloadSelectedUntrackedUsesSameFilePolicy(t *testing.T) {
	repo := newGitRepo(t)
	writeTrackedFile(t, repo, "scratch/new.go", "package scratch\nconst selected = true\n")

	result, err := BuildInitialReviewPayload(repo, Options{Mode: ModeDefault, SelectedPaths: []string{"scratch/new.go"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Failure != PayloadFailureNone || !strings.Contains(result.Payload.Prompt, "scratch/new.go") {
		t.Fatalf("result = %+v", result)
	}
	if !strings.Contains(result.Payload.Prompt, "const selected = true") || !result.Payload.Files[0].Untracked || len(result.Payload.ChangeSet.Changes) != 0 {
		t.Fatalf("selected untracked contents did not use untracked supporting context: %+v", result.Payload)
	}
	if !reflect.DeepEqual(result.Payload.ChangeSet.SelectedPaths, []string{"scratch/new.go"}) {
		t.Fatalf("selected paths = %v, want original selection", result.Payload.ChangeSet.SelectedPaths)
	}
	ctx := initialPayloadStartupContext(result.Payload)
	if !reflect.DeepEqual(ctx.ReviewSelectedPaths, []string{"scratch/new.go"}) {
		t.Fatalf("startup selected paths = %v, want original selection", ctx.ReviewSelectedPaths)
	}
}

func TestReviewPayloadAttachmentPathsMatchFilesChanged(t *testing.T) {
	set := oneModifiedChangeSet("app.go", "+package app")
	set.UntrackedPaths = []string{"scratch/new.go"}
	reader := func(string, int) ([]byte, stableFileOutcome) {
		return []byte("package app\n"), stableFileOK
	}
	result := buildInitialReviewPayload("/unused", set, "", defaultReviewPayloadLimits, reader)
	if result.Failure != PayloadFailureNone {
		t.Fatalf("building review payload failed: %s", result.Failure)
	}

	ctx := initialPayloadStartupContext(result.Payload)
	if len(ctx.Attachments) != 1 {
		t.Fatalf("got %d attachments, want 1", len(ctx.Attachments))
	}
	attachment := ctx.Attachments[0]
	want := []string{"app.go", "scratch/new.go"}
	if !reflect.DeepEqual(attachment.ReviewPaths, want) {
		t.Fatalf("ReviewPaths = %v, want %v", attachment.ReviewPaths, want)
	}
	if attachment.FilesChanged != len(attachment.ReviewPaths) {
		t.Fatalf("FilesChanged = %d, want %d", attachment.FilesChanged, len(attachment.ReviewPaths))
	}
}

func TestUntrackedFilePolicyExactOversizedBinaryAndUnstable(t *testing.T) {
	set := ChangeSet{Mode: ModeDefault, UntrackedPaths: []string{"exact.go", "large.go", "data.bin", "unstable.go"}}
	reader := func(path string, limit int) ([]byte, stableFileOutcome) {
		switch filepath.Base(path) {
		case "exact.go":
			return []byte(strings.Repeat("x", limit)), stableFileOK
		case "large.go":
			return nil, stableFileOversized
		case "data.bin":
			return []byte{'a', 0, 'b'}, stableFileOK
		case "unstable.go":
			return nil, stableFileChanged
		default:
			t.Fatalf("unexpected file read: %s", path)
			return nil, stableFileUnavailable
		}
	}
	result := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: 10000, maxFileBytes: 16}, reader)
	statuses := payloadStatuses(result.Payload.Files)
	if statuses["exact.go"] != ContextIncluded || statuses["large.go"] != ContextOversized || statuses["data.bin"] != ContextBinary || statuses["unstable.go"] != ContextChangedDuringRead {
		t.Fatalf("statuses = %v", statuses)
	}
	if strings.Contains(result.Payload.Prompt, "a\x00b") || strings.Contains(result.Payload.Prompt, "TOKEN=") {
		t.Fatalf("binary or sensitive content leaked:\n%s", result.Payload.Prompt)
	}
	if !strings.Contains(result.Payload.Prompt, "large.go — path only: file exceeds 16 bytes full-file limit") ||
		!strings.Contains(result.Payload.Prompt, "data.bin — path only: binary file") {
		t.Fatalf("untracked omissions were not labeled path-only:\n%s", result.Payload.Prompt)
	}
}

func TestTrackedTextClassificationRemainsGitAuthoritative(t *testing.T) {
	set := ChangeSet{Mode: ModeDefault, Changes: []Change{{
		Path:  "legacy.txt",
		Kind:  ChangeModified,
		Patch: "diff --git a/legacy.txt b/legacy.txt\n+textual patch",
	}}}
	latin1 := []byte{'c', 'a', 'f', 0xe9, '\n'}
	result := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: 4096, maxFileBytes: 64}, func(string, int) ([]byte, stableFileOutcome) {
		return latin1, stableFileOK
	})
	if result.Failure != PayloadFailureNone || result.Payload.Files[0].Status != ContextIncluded {
		t.Fatalf("tracked Git-text file was reclassified: %+v", result)
	}
	if !strings.Contains(result.Payload.Prompt, string(latin1)) || strings.Contains(result.Payload.Prompt, "diff only: binary file") {
		t.Fatalf("tracked working-tree context was omitted or mislabeled:\n%s", result.Payload.Prompt)
	}
}

func TestPayloadUntrackedOmissionTextParticipatesInMandatoryBudget(t *testing.T) {
	set := ChangeSet{Mode: ModeDefault, UntrackedPaths: []string{"new.go"}, UntrackedOmitted: 7}
	baseline := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: 4096, maxFileBytes: 100}, readStableReviewFile)
	if baseline.Failure != PayloadFailureNone || !strings.Contains(baseline.Payload.Prompt, "7 additional relevant Git-untracked paths omitted") {
		t.Fatalf("baseline = %+v", baseline)
	}
	exact := len(renderInitialReviewPromptForLabel("unused", set, "", []FileContext{{Path: "new.go", Status: contextPending, Untracked: true}}, 100))
	if got := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: exact, maxFileBytes: 100}, readStableReviewFile); got.Failure != PayloadFailureNone {
		t.Fatalf("exact boundary = %+v", got)
	}
	if got := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: exact - 1, maxFileBytes: 100}, readStableReviewFile); got.Failure != PayloadFailureMandatoryOverflow {
		t.Fatalf("overflow boundary = %+v", got)
	}
}

func TestUntrackedOptionalBudgetStatusesCannotOverflowMandatoryPathOnlyPayload(t *testing.T) {
	set := ChangeSet{Mode: ModeDefault, UntrackedPaths: []string{"a.go", "b.go", "c.go"}}
	provisional := []FileContext{
		{Path: "a.go", Status: contextPending, Untracked: true},
		{Path: "b.go", Status: contextPending, Untracked: true},
		{Path: "c.go", Status: contextPending, Untracked: true},
	}
	mandatory := renderInitialReviewPromptForLabel("unused", set, "", provisional, 1024)
	reads := 0
	result := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{
		maxPayloadBytes: len(mandatory),
		maxFileBytes:    1024,
	}, func(string, int) ([]byte, stableFileOutcome) {
		reads++
		return []byte(strings.Repeat("content", 100)), stableFileOK
	})
	if result.Failure != PayloadFailureNone || result.Payload.Prompt != mandatory {
		t.Fatalf("optional status expansion overflowed mandatory payload: failure=%q\nprompt:\n%s", result.Failure, result.Payload.Prompt)
	}
	if reads != 1 {
		t.Fatalf("reads = %d, want stop after first optional file does not fit", reads)
	}
	for _, file := range result.Payload.Files {
		if file.Status != ContextBudget || !file.suppressStatus {
			t.Fatalf("file disposition = %+v, want suppressed budget status", file)
		}
	}
}

func TestPayloadBoundaryOmitsSensitiveUntrackedPaths(t *testing.T) {
	reads := 0
	result := buildInitialReviewPayload("/unused", ChangeSet{
		Mode: ModeDefault, UntrackedPaths: []string{".env"},
	}, "", reviewPayloadLimits{
		maxPayloadBytes: 4096,
		maxFileBytes:    1024,
	}, func(string, int) ([]byte, stableFileOutcome) {
		reads++
		return []byte("TOKEN=must-not-be-read"), stableFileOK
	})
	if result.Failure != PayloadFailureNoChanges || result.Payload.Prompt != "" {
		t.Fatalf("sensitive-only unsanitized change set = %+v, want no reviewable changes", result)
	}
	if reads != 0 {
		t.Fatalf("sensitive untracked file reads = %d, want 0", reads)
	}

	mixed := buildInitialReviewPayload("/unused", ChangeSet{
		Mode: ModeDefault, UntrackedPaths: []string{"safe.go", ".env"},
	}, "", reviewPayloadLimits{maxPayloadBytes: 4096, maxFileBytes: 1024}, func(path string, _ int) ([]byte, stableFileOutcome) {
		if filepath.Base(path) == ".env" {
			t.Fatal("sensitive untracked file was read from mixed change set")
		}
		return []byte("package safe\n"), stableFileOK
	})
	if mixed.Failure != PayloadFailureNone || strings.Contains(mixed.Payload.Prompt, ".env") || strings.Contains(mixed.Payload.Prompt, "TOKEN=") {
		t.Fatalf("mixed unsanitized change set leaked sensitive path or contents: %+v", mixed)
	}
}

func TestStatusSuppressionRejectsOversizedMandatoryDiffWithoutStatusRetries(t *testing.T) {
	const fileCount = 2000
	set := ChangeSet{Mode: ModeDefault, Changes: make([]Change, 0, fileCount)}
	files := make([]FileContext, 0, fileCount)
	for i := 0; i < fileCount; i++ {
		path := fmt.Sprintf("generated/file-%04d.go", i)
		set.Changes = append(set.Changes, Change{Path: path, Kind: ChangeAdded, Patch: strings.Repeat("mandatory diff bytes", 8)})
		files = append(files, FileContext{Path: path, Status: ContextAddedPatch})
	}
	if fits, _ := suppressFileStatusesToFit(set, "", files, reviewPayloadLimits{maxPayloadBytes: 1024, maxFileBytes: 1024}, "", true); fits {
		t.Fatal("status suppression accepted an oversized authoritative diff")
	}
	for _, file := range files {
		if file.suppressStatus {
			t.Fatal("statuses were individually suppressed even though the mandatory diff alone overflowed")
		}
	}
}

func TestBuildInitialReviewPayloadUsesWorkingTreeSupportingContentForStagedReview(t *testing.T) {
	repo := newGitRepo(t)
	writeTrackedFile(t, repo, "app.go", "package main\n// staged image\n")
	runGitCmd(t, repo, "add", "app.go")
	writeTrackedFile(t, repo, "app.go", "package main\n// later worktree supporting image\n")

	result, err := BuildInitialReviewPayload(repo, Options{Mode: ModeStaged})
	if err != nil {
		t.Fatal(err)
	}
	prompt := result.Payload.Prompt
	if !strings.Contains(prompt, "staged image") || !strings.Contains(prompt, "later worktree supporting image") {
		t.Fatalf("prompt did not distinguish authoritative diff and current support:\n%s", prompt)
	}
}

func TestBuildInitialReviewPayloadUsesCommittedFilesForCommitReview(t *testing.T) {
	repo := newGitRepo(t)
	writeTrackedFile(t, repo, "app.go", "package main\n// reviewed commit\n")
	runGitCmd(t, repo, "add", "app.go")
	runGitCmd(t, repo, "commit", "-m", "reviewed")
	commit := strings.TrimSpace(runGitCmd(t, repo, "rev-parse", "HEAD"))
	writeTrackedFile(t, repo, "app.go", "package main\n// current checkout support\n")

	result, err := BuildInitialReviewPayload(repo, Options{Mode: ModeCommit, Ref: commit})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Payload.Prompt, "reviewed commit") || strings.Contains(result.Payload.Prompt, "current checkout support") || !strings.Contains(result.Payload.Prompt, "[REVIEW CONTEXT: COMMITTED FILE]") {
		t.Fatalf("prompt = %s", result.Payload.Prompt)
	}
}

func TestPayloadFileLimitUsesUTF8BytesAndReadsAtMostOneExtraByte(t *testing.T) {
	set := oneModifiedChangeSet("app.go", "diff --git a/app.go b/app.go\n")
	readLimit := -1
	reader := func(_ string, limit int) ([]byte, stableFileOutcome) {
		readLimit = limit
		return []byte("ééé"), stableFileOversized
	}
	result := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: 4096, maxFileBytes: 5}, reader)
	if readLimit != 5 || result.Payload.Files[0].Status != ContextOversized {
		t.Fatalf("readLimit=%d result=%+v", readLimit, result)
	}
}

func TestPayloadExactTotalBoundaryAndFirstBudgetFailure(t *testing.T) {
	set := ChangeSet{Mode: ModeDefault, Changes: []Change{
		{Path: "a.go", Kind: ChangeModified, Patch: "diff --git a/a.go b/a.go"},
		{Path: "b.go", Kind: ChangeModified, Patch: "diff --git a/b.go b/b.go"},
	}}
	reader := func(path string, _ int) ([]byte, stableFileOutcome) {
		return []byte(strings.Repeat(filepath.Base(path), 20)), stableFileOK
	}
	baseline := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: 10000, maxFileBytes: 100}, reader)
	exact := len(baseline.Payload.Prompt)
	result := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: exact, maxFileBytes: 100}, reader)
	if result.Failure != PayloadFailureNone || len(result.Payload.Prompt) != exact {
		t.Fatalf("exact result = %+v", result)
	}

	oneOnly := cloneFileContexts(baseline.Payload.Files)
	oneOnly[1] = FileContext{Path: "b.go", Status: ContextBudget}
	limit := len(renderInitialReviewPromptForLabel("unused", set, "", oneOnly, 200))
	result = buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: limit, maxFileBytes: 200}, reader)
	if result.Payload.Files[0].Status != ContextIncluded || result.Payload.Files[1].Status != ContextBudget {
		t.Fatalf("budget statuses = %+v", result.Payload.Files)
	}
}

func TestPayloadPendingFilesDoNotCauseFalseMandatoryOverflow(t *testing.T) {
	set := ChangeSet{Mode: ModeDefault}
	for i := 0; i < 24; i++ {
		path := strings.Repeat("nested/", 4) + fmt.Sprintf("file-%02d.go", i)
		set.Changes = append(set.Changes, Change{Path: path, Kind: ChangeModified, Patch: "p"})
	}
	finalFiles := make([]FileContext, len(set.Changes))
	oldProvisionalFiles := make([]FileContext, len(set.Changes))
	for i, change := range set.Changes {
		finalFiles[i] = FileContext{Path: change.Path, Status: ContextUnavailable}
		oldProvisionalFiles[i] = FileContext{Path: change.Path, Status: ContextBudget}
	}
	finalSize := len(renderInitialReviewPromptForLabel("unused", set, "", finalFiles, 100))
	oldProvisionalSize := len(renderInitialReviewPromptForLabel("unused", set, "", oldProvisionalFiles, 100))
	if oldProvisionalSize <= finalSize {
		t.Fatalf("old provisional size = %d, final size = %d; fixture does not prove regression", oldProvisionalSize, finalSize)
	}
	reads := 0
	result := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: finalSize, maxFileBytes: 100}, func(string, int) ([]byte, stableFileOutcome) {
		reads++
		return nil, stableFileUnavailable
	})
	if result.Failure != PayloadFailureNone || len(result.Payload.Prompt) != finalSize || reads != len(set.Changes) {
		t.Fatalf("result=%+v reads=%d, want successful %d-byte prompt after %d reads", result, reads, finalSize, len(set.Changes))
	}
}

func TestPayloadStopsReadingAfterFirstBudgetFailure(t *testing.T) {
	set := ChangeSet{Mode: ModeDefault, Changes: []Change{
		{Path: "a.go", Kind: ChangeModified, Patch: "p1"},
		{Path: "b.go", Kind: ChangeModified, Patch: "p2"},
		{Path: "c.go", Kind: ChangeModified, Patch: "p3"},
	}}
	content := strings.Repeat("x", 256)
	desired := []FileContext{
		{Path: "a.go", Status: ContextIncluded, Content: content},
		{Path: "b.go", Status: ContextBudget},
		{Path: "c.go", Status: ContextBudget},
	}
	limit := len(renderInitialReviewPromptForLabel("unused", set, "", desired, 512))
	reads := 0
	result := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: limit, maxFileBytes: 512}, func(string, int) ([]byte, stableFileOutcome) {
		reads++
		return []byte(content), stableFileOK
	})
	if result.Failure != PayloadFailureNone || reads != 2 {
		t.Fatalf("result=%+v reads=%d, want success after first two reads", result, reads)
	}
	if got := payloadStatuses(result.Payload.Files); got["a.go"] != ContextIncluded || got["b.go"] != ContextBudget || got["c.go"] != ContextBudget {
		t.Fatalf("statuses = %v", got)
	}
}

func TestPayloadMandatoryOverflowDoesNotReadOptionalFiles(t *testing.T) {
	set := oneModifiedChangeSet("app.go", strings.Repeat("x", 200))
	reads := 0
	result := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: 10, maxFileBytes: 100}, func(string, int) ([]byte, stableFileOutcome) {
		reads++
		return []byte("content"), stableFileOK
	})
	if result.Failure != PayloadFailureMandatoryOverflow || reads != 0 || result.Payload.Prompt != "" {
		t.Fatalf("result=%+v reads=%d", result, reads)
	}
}

func TestPayloadOptionalReadOutcomesAreExplicit(t *testing.T) {
	set := ChangeSet{Changes: []Change{
		{Path: "changed.go", Kind: ChangeModified, Patch: "p1"},
		{Path: "missing.go", Kind: ChangeModified, Patch: "p2"},
		{Path: "large.go", Kind: ChangeModified, Patch: "p3"},
	}}
	reader := func(path string, _ int) ([]byte, stableFileOutcome) {
		switch filepath.Base(path) {
		case "changed.go":
			return nil, stableFileChanged
		case "missing.go":
			return nil, stableFileUnavailable
		default:
			return nil, stableFileOversized
		}
	}
	result := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: 4096, maxFileBytes: 100}, reader)
	statuses := payloadStatuses(result.Payload.Files)
	if statuses["changed.go"] != ContextChangedDuringRead || statuses["missing.go"] != ContextUnavailable || statuses["large.go"] != ContextOversized {
		t.Fatalf("statuses = %v", statuses)
	}
}

func TestRenderFileContextStatusUsesSharedVocabularyAndStableOrder(t *testing.T) {
	files := []FileContext{
		{Path: "included.go", Status: ContextIncluded},
		{Path: "deleted.go", Status: ContextDeleted},
		{Path: "new.go", Status: ContextAddedPatch},
		{Path: "image.png", Status: ContextBinary},
		{Path: ".env", Status: ContextSensitive},
		{Path: "large.go", Status: ContextOversized},
		{Path: "missing.go", Status: ContextUnavailable},
		{Path: "changed.go", Status: ContextChangedDuringRead},
		{Path: "budget.go", Status: ContextBudget},
	}
	want := strings.Join([]string{
		"[FILE CONTEXT STATUS]",
		`- deleted.go — diff only: deleted`,
		`- new.go — diff only: tracked newly added file already complete in patch`,
		`- image.png — diff only: binary file`,
		`- .env — diff only: sensitive file excluded from full-file context`,
		`- large.go — diff only: file exceeds 64 KiB full-file limit`,
		`- missing.go — diff only: full file unavailable`,
		`- changed.go — diff only: full file unavailable`,
		`- budget.go — diff only: total review-context budget reached`,
		"",
	}, "\n")
	if got := renderFileContextStatus(files, 64*1024); got != want {
		t.Fatalf("rendered status = %q, want %q", got, want)
	}
	if got := renderFileContextStatus([]FileContext{{Path: "ok.go", Status: ContextIncluded}}, 64*1024); got != "" {
		t.Fatalf("included-only status = %q, want empty", got)
	}
	if got := renderFileContextStatus([]FileContext{{Path: "unknown.go", Status: ContextStatus("internal-new-status")}}, 64*1024); strings.Contains(got, "internal-new-status") || !strings.Contains(got, "full file unavailable") {
		t.Fatalf("unknown internal status leaked into prompt: %q", got)
	}
}

func TestRenderFileContextStatusUsesEffectiveLimitAndEscapesPath(t *testing.T) {
	files := []FileContext{{Path: "dir/line\nname.go", Status: ContextOversized}}
	got := renderFileContextStatus(files, 1000)
	want := "[FILE CONTEXT STATUS]\n- dir/line\\nname.go — diff only: file exceeds 1000 bytes full-file limit\n"
	if got != want {
		t.Fatalf("rendered status = %q, want %q", got, want)
	}
}

func TestReadStableReviewFileRejectsNonRegularAndOversized(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("missing", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if _, got := readStableReviewFile(filepath.Join(dir, "link"), 10); got != stableFileUnavailable {
		t.Fatalf("symlink outcome = %v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "large"), []byte("123456"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, got := readStableReviewFile(filepath.Join(dir, "large"), 5); got != stableFileOversized {
		t.Fatalf("large outcome = %v", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "exact"), []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if content, got := readStableReviewFile(filepath.Join(dir, "exact"), 5); got != stableFileOK || string(content) != "12345" {
		t.Fatalf("exact = %q, %v", content, got)
	}
	if err := os.WriteFile(filepath.Join(dir, "utf8"), []byte("ééé"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, got := readStableReviewFile(filepath.Join(dir, "utf8"), 5); got != stableFileOversized {
		t.Fatalf("UTF-8 byte boundary outcome = %v", got)
	}
}

func TestBuildInitialReviewPayloadNoChangesIsTyped(t *testing.T) {
	result, err := BuildInitialReviewPayload(newGitRepo(t), Options{Mode: ModeDefault})
	if err != nil {
		t.Fatal(err)
	}
	if result.Failure != PayloadFailureNoChanges || result.Payload.Prompt != "" {
		t.Fatalf("result = %+v", result)
	}
}

func TestBuildInteractiveContextKeepsFallbackAndRejectsMandatoryOverflow(t *testing.T) {
	clean := newGitRepo(t)
	ctx, err := BuildInteractiveContext(clean, Options{Mode: ModeDefault})
	if err != nil {
		t.Fatalf("BuildInteractiveContext(clean) error = %v", err)
	}
	if len(ctx.Attachments) != 0 || !strings.Contains(ctx.Goal, "Paste the diff below") || ctx.Status.Severity != "warning" {
		t.Fatalf("clean startup context = %#v, want editable warning fallback", ctx)
	}

	repo := newGitRepo(t)
	writeTrackedFile(t, repo, "app.go", "package main\n// changed\n")
	if _, err := BuildInteractiveContext(repo, Options{Mode: ModeDefault, MaxPayloadBytes: 1}); err == nil || !strings.Contains(err.Error(), "complete Git changes exceed") {
		t.Fatalf("BuildInteractiveContext(overflow) error = %v, want mandatory overflow", err)
	}
}

func TestInteractivePayloadBudgetReservesReviewFramingAndTopology(t *testing.T) {
	got := InteractivePayloadBudget(512 * 1024)
	want := 512*1024 - protocol.SchemaAMinimumOverheadBytes(protocol.FocusReview) - 40*1024
	if got != want {
		t.Fatalf("InteractivePayloadBudget() = %d, want %d", got, want)
	}
	if got := InteractivePayloadBudget(-1); got != maxInitialReviewPayloadBytes {
		t.Fatalf("unbounded InteractivePayloadBudget() = %d, want %d", got, maxInitialReviewPayloadBytes)
	}
	minimum := protocol.SchemaAMinimumOverheadBytes(protocol.FocusReview)
	if got := InteractivePayloadBudget(minimum + 8*1024); got != 8*1024 {
		t.Fatalf("small InteractivePayloadBudget() = %d, want %d", got, 8*1024)
	}
}

func TestInteractivePayloadRetriesWithoutTopologyReserve(t *testing.T) {
	const maxPromptBytes = 64 * 1024
	preferred := InteractivePayloadBudget(maxPromptBytes)
	maximum := maximumInteractivePayloadBudget(maxPromptBytes)
	if preferred >= maximum {
		t.Fatalf("preferred budget = %d, maximum = %d, want fallback capacity", preferred, maximum)
	}
	set := oneModifiedChangeSet("app.go", strings.Repeat("+changed\n", 4*1024))
	opts := Options{Mode: ModeDefault, MaxPayloadBytes: preferred}

	initial := buildInitialReviewPayloadFromChangeSet(t.TempDir(), set, opts)
	if initial.Failure != PayloadFailureMandatoryOverflow {
		t.Fatalf("preferred result = %q, want mandatory overflow", initial.Failure)
	}
	got := buildInteractivePayloadFromChangeSet(t.TempDir(), set, opts, maxPromptBytes, false)
	if got.Failure != PayloadFailureNone {
		t.Fatalf("fallback result = %q, want success", got.Failure)
	}
	if strings.Contains(got.Payload.Prompt, "[TASK]") || strings.Contains(got.Payload.Prompt, "[CONSTRAINT]") {
		t.Fatalf("interactive payload redundantly included Schema-A framing:\n%s", got.Payload.Prompt)
	}
	if len(got.Payload.Prompt) > maximum {
		t.Fatalf("fallback payload = %d bytes, want <= %d", len(got.Payload.Prompt), maximum)
	}
}

func oneModifiedChangeSet(path, patch string) ChangeSet {
	return ChangeSet{Mode: ModeDefault, Changes: []Change{{Path: path, Kind: ChangeModified, Patch: patch}}}
}

func payloadStatuses(files []FileContext) map[string]ContextStatus {
	result := make(map[string]ContextStatus, len(files))
	for _, file := range files {
		result[file.Path] = file.Status
	}
	return result
}

func TestPartialScopeRenderingAndBudget(t *testing.T) {
	set := ChangeSet{Mode: ModeBranch, Ref: "main", ExcludedChanges: true, ExcludePatterns: []string{"*.csv", "archive/**", "*.csv"}, Changes: []Change{{Path: "a.go", Kind: ChangeModified, Patch: "+complete"}}}
	const scope = "Review scope: partial (excluded: *.csv, archive/**, *.csv)"
	limits := reviewPayloadLimits{maxPayloadBytes: 10000, maxFileBytes: 100}
	reader := func(string, int) ([]byte, stableFileOutcome) { return nil, stableFileUnavailable }
	result := buildInitialReviewPayload("/unused", set, "", limits, reader)
	if result.Failure != PayloadFailureNone || strings.Count(result.Payload.Prompt, scope) != 1 {
		t.Fatalf("result=%+v", result)
	}
	ctx := initialPayloadStartupContext(result.Payload)
	if strings.Count(ctx.Attachments[0].Text, scope) != 1 || ctx.Attachments[0].SizeBytes != int64(len(ctx.Attachments[0].Text)) || !reflect.DeepEqual(ctx.ReviewExcludePatterns, set.ExcludePatterns) {
		t.Fatalf("context=%+v", ctx)
	}
	// Status suppression may remove status lines, but must retain the scope line.
	minimum := renderInitialReviewPromptForLabel(repositoryLabel("/unused"), set, "", nil, 100)
	limits.maxPayloadBytes = len(minimum)
	got := buildInitialReviewPayload("/unused", set, "", limits, reader)
	if got.Failure != PayloadFailureNone || got.Payload.Prompt != minimum {
		t.Fatalf("exact budget result=%+v want=%q", got, minimum)
	}
	limits.maxPayloadBytes--
	got = buildInitialReviewPayload("/unused", set, "", limits, reader)
	if got.Failure != PayloadFailureMandatoryOverflow || got.Payload.Prompt != "" {
		t.Fatalf("under budget result=%+v", got)
	}
	set.ExcludedChanges = false
	if text := renderReviewContext(set, nil, 100); strings.Contains(text, "Review scope:") {
		t.Fatalf("nonpartial context=%q", text)
	}
}

func TestExclusionEmptyDistinguishedFromClean(t *testing.T) {
	reader := func(string, int) ([]byte, stableFileOutcome) { t.Fatal("unexpected read"); return nil, stableFileOK }
	got := buildInitialReviewPayload("/unused", ChangeSet{ExcludedChanges: true}, "", defaultReviewPayloadLimits, reader)
	if got.Failure != PayloadFailureExcludedAll || got.Payload.Prompt != "" {
		t.Fatalf("result=%+v", got)
	}
	got = buildInitialReviewPayload("/unused", ChangeSet{ExcludePatterns: []string{"*.csv"}}, "", defaultReviewPayloadLimits, reader)
	if got.Failure != PayloadFailureNoChanges {
		t.Fatalf("clean result=%+v", got)
	}
}

func TestOverflowReportsRenderedBytesAndTopPatches(t *testing.T) {
	set := ChangeSet{Changes: []Change{
		{Path: "z.go", Kind: ChangeAdded, Patch: "éé"},
		{Path: "a.go", Kind: ChangeAdded, Patch: "1234"},
		{Path: "largest.go", Kind: ChangeAdded, Patch: "123456789"},
		{Path: "third.go", Kind: ChangeAdded, Patch: "12345"},
		{Path: "tiny.go", Kind: ChangeAdded, Patch: "1"},
		{Path: "second.go", Kind: ChangeAdded, Patch: "12345678"},
	}}
	files := make([]FileContext, 0, len(set.Changes))
	for _, c := range set.Changes {
		files = append(files, FileContext{Path: c.Path, Status: initialContextStatus(c)})
	}
	wantBytes := len(renderInitialReviewPromptForLabel(repositoryLabel("/unused"), set, "", files, 100))
	got := buildInitialReviewPayload("/unused", set, "", reviewPayloadLimits{maxPayloadBytes: 1, maxFileBytes: 100}, func(string, int) ([]byte, stableFileOutcome) { t.Fatal("unexpected read"); return nil, stableFileOK })
	if got.Failure != PayloadFailureMandatoryOverflow || got.Payload.Prompt != "" || got.Overflow.PayloadBytes != wantBytes || got.Overflow.LimitBytes != 1 {
		t.Fatalf("result=%+v overflow=%+v want bytes=%d", got, got.Overflow, wantBytes)
	}
	want := []PatchContributor{{Path: "largest.go", Bytes: 9}, {Path: "second.go", Bytes: 8}, {Path: "third.go", Bytes: 5}, {Path: "a.go", Bytes: 4}, {Path: "z.go", Bytes: 4}}
	if !reflect.DeepEqual(got.Overflow.LargestPatches, want) {
		t.Fatalf("contributors=%+v", got.Overflow.LargestPatches)
	}
	for _, mode := range []Mode{ModeDefault, ModeStaged, ModeBranch, ModeCommit} {
		opts := Options{Mode: mode, Ref: "main", ExcludePatterns: []string{"*.csv"}}
		message := got.Overflow.Message(opts)
		for _, text := range []string{fmt.Sprintf("Payload size at failure:    %d bytes", wantBytes), "Effective payload limit:    1 bytes", "patch bytes only", "--exclude '<pattern>'", "Excluded changes will not be reviewed."} {
			if !strings.Contains(message, text) {
				t.Fatalf("message missing %q: %s", text, message)
			}
		}
		if mode == ModeStaged && !strings.Contains(message, "badger review --staged") || mode == ModeBranch && !strings.Contains(message, "badger review --branch 'main'") || mode == ModeCommit && !strings.Contains(message, "badger review --commit 'main'") {
			t.Fatalf("scope missing: %s", message)
		}
	}
	few := mandatoryOverflow(oneModifiedChangeSet("é.go", "é"), 50, 10)
	if len(few.Overflow.LargestPatches) != 1 || few.Overflow.LargestPatches[0].Bytes != 2 {
		t.Fatalf("few=%+v", few.Overflow)
	}
}

func TestInteractiveOverflowDiagnosticsDescribeFinalAttempt(t *testing.T) {
	const maxPrompt = 64 * 1024
	opts := Options{MaxPayloadBytes: InteractivePayloadBudget(maxPrompt)}
	set := oneModifiedChangeSet("large.csv", strings.Repeat("é", maxPrompt))
	root := t.TempDir()
	first := buildReviewPayloadFromChangeSet(root, set, opts, false)
	got := buildInteractivePayloadFromChangeSet(root, set, opts, maxPrompt, false)
	if got.Failure != PayloadFailureMandatoryOverflow || got.Payload.Prompt != "" || got.Overflow.LimitBytes != maximumInteractivePayloadBudget(maxPrompt) || got.Overflow.PayloadBytes != first.Overflow.PayloadBytes {
		t.Fatalf("result=%+v overflow=%+v", got, got.Overflow)
	}
	explicit := buildInteractivePayloadFromChangeSet(root, set, opts, maxPrompt, true)
	if explicit.Overflow.LimitBytes != opts.MaxPayloadBytes {
		t.Fatalf("explicit overflow=%+v", explicit.Overflow)
	}
}

func TestInteractiveExclusionsEmptyAndCleanFallback(t *testing.T) {
	repo := newGitRepo(t)
	patterns := []string{"*.go"}
	ctx, err := BuildInteractiveContext(repo, Options{ExcludePatterns: patterns})
	if err != nil || len(ctx.Attachments) != 0 || !strings.Contains(ctx.Goal, "Paste the diff below") || !reflect.DeepEqual(ctx.ReviewExcludePatterns, patterns) {
		t.Fatalf("clean context=%+v error=%v", ctx, err)
	}
	writeTrackedFile(t, repo, "app.go", "package main\n// modified\n")
	ctx, err = BuildInteractiveContext(repo, Options{ExcludePatterns: patterns})
	if err == nil || err.Error() != "No reviewable changes remain after applying --exclude patterns." || len(ctx.Attachments) != 0 || ctx.Goal != "" {
		t.Fatalf("exclusion-empty context=%+v error=%v", ctx, err)
	}
}

func TestFallbackStartupContextRetainsScope(t *testing.T) {
	for _, mode := range []Mode{ModeDefault, ModeStaged, ModeBranch, ModeCommit} {
		t.Run(mode.String(), func(t *testing.T) {
			opts := Options{Mode: mode, Ref: " main ", ExtraFocus: " Check errors. ",
				SelectedPaths: []string{"app.go"}, ExcludePatterns: []string{"*.csv", "archive/**", "*.csv"}}
			ctx := fallbackStartupContext(opts, "No reviewable changes were detected. The prompt is editable.")
			if ctx.ReviewMode != mode.String() || ctx.ReviewRef != "main" || ctx.ReviewExtraFocus != "Check errors." ||
				!reflect.DeepEqual(ctx.ReviewSelectedPaths, opts.SelectedPaths) || !reflect.DeepEqual(ctx.ReviewExcludePatterns, opts.ExcludePatterns) {
				t.Fatalf("scope = %+v", ctx)
			}
			if len(ctx.Attachments) != 0 || ctx.Status.Severity != "warning" || !strings.Contains(ctx.Goal, "Paste the diff below") || !strings.Contains(ctx.Goal, "Check errors.") || strings.Contains(ctx.Goal, "No reviewable changes") {
				t.Fatalf("fallback = %+v", ctx)
			}
			opts.SelectedPaths[0] = "changed.go"
			opts.ExcludePatterns[0] = "changed"
			if ctx.ReviewSelectedPaths[0] != "app.go" || ctx.ReviewExcludePatterns[0] != "*.csv" {
				t.Fatal("fallback scope aliases caller options")
			}
		})
	}
}

func TestInteractiveNonGitFallbackRetainsScope(t *testing.T) {
	for _, opts := range []Options{
		{ExtraFocus: " Check errors. ", SelectedPaths: []string{"app.go"}, ExcludePatterns: []string{"*.csv"}},
		{Mode: ModeBranch, Ref: " main ", ExtraFocus: " Check errors. ", ExcludePatterns: []string{"*.csv"}},
	} {
		ctx, err := BuildInteractiveContext(t.TempDir(), opts)
		if err != nil {
			t.Fatal(err)
		}
		want := fallbackStartupContext(opts, "This directory is not a git repository. The prompt is editable.")
		if !reflect.DeepEqual(ctx, want) {
			t.Fatalf("context=%+v want=%+v", ctx, want)
		}
	}
}

func TestInteractiveNonGitRejectsInvalidOptions(t *testing.T) {
	for _, opts := range []Options{{Mode: ModeBranch}, {Mode: ModeStaged, SelectedPaths: []string{"app.go"}}, {ExcludePatterns: []string{"/absolute"}}, {MaxFileBytes: -1}} {
		if _, err := BuildInteractiveContext(t.TempDir(), opts); err == nil {
			t.Fatalf("accepted invalid options: %+v", opts)
		}
	}
}

func TestInteractiveCleanModesRetainScope(t *testing.T) {
	repo := newGitRepo(t)
	for _, opts := range []Options{
		{Mode: ModeDefault}, {Mode: ModeStaged}, {Mode: ModeBranch, Ref: "main"},
	} {
		opts.ExtraFocus = " Check errors. "
		opts.ExcludePatterns = []string{"*.csv"}
		ctx, err := BuildInteractiveContext(repo, opts)
		if err != nil {
			t.Fatal(err)
		}
		want := fallbackStartupContext(opts, "No reviewable changes were detected. The prompt is editable.")
		if !reflect.DeepEqual(ctx, want) {
			t.Fatalf("context=%+v want=%+v", ctx, want)
		}
	}
}

func TestReviewPatchStats(t *testing.T) {
	added, deleted := reviewPatchStats([]Change{
		{},
		{Patch: "--- a/foo\n+++ b/foo\n@@ hunk\n-old\n+new\n"},
		{Patch: "+another\n context\n-last\n-no newline"},
	})
	if added != 2 || deleted != 3 {
		t.Fatalf("got +%d -%d, want +2 -3", added, deleted)
	}
}

func TestPendingFileStatusIsEmpty(t *testing.T) {
	if got := renderFileContextStatus([]FileContext{{Status: contextPending}}, 1024); got != "" {
		t.Fatalf("pending status = %q, want empty", got)
	}
}

func TestCumulativeReview(t *testing.T) {
	repo := newGitRepo(t)
	commit := func(msg string) {
		runGitCmd(t, repo, "add", "-A")
		runGitCmd(t, repo, "commit", "-m", msg)
	}
	writeTrackedFile(t, repo, "temporary.go", "// reverted\n")
	writeTrackedFile(t, repo, "new.go", "// endpoint\n")
	commit("first")
	runGitCmd(t, repo, "rm", "temporary.go")
	runGitCmd(t, repo, "mv", "app.go", "renamed.go")
	commit("second")
	review := func(selector string) string {
		mode, ref, err := ParseSelector(selector)
		if err != nil {
			t.Fatal(err)
		}
		ctx, err := BuildInteractiveContext(repo, Options{Mode: mode, Ref: ref, ExtraFocus: "Check errors"})
		if err != nil || len(ctx.Attachments) != 1 || !strings.Contains(ctx.Goal, "Check errors") {
			t.Fatalf("%+v %v", ctx, err)
		}
		return ctx.Attachments[0].Text
	}
	prompt := review("-2")
	if prompt != review("HEAD~2..HEAD") || strings.Contains(prompt, "temporary.go") || !strings.Contains(prompt, "rename to renamed.go") || strings.Count(prompt, "// endpoint") != 1 || strings.Count(prompt, "Review scope:") != 1 {
		t.Fatal(prompt)
	}
	writeTrackedFile(t, repo, "renamed.go", "// later\n")
	commit("later")
	writeTrackedFile(t, repo, "renamed.go", "// dirty\n")
	historical := review("HEAD~3..HEAD~1")
	if strings.Contains(historical, "later") || strings.Contains(historical, "dirty") || strings.Count(historical, "// endpoint") != 1 || !strings.Contains(historical, "func main()") {
		t.Fatal(historical)
	}
	for _, ref := range []string{"HEAD~99..HEAD", "missing..HEAD", "HEAD..missing"} {
		opts := Options{Mode: ModeRange, Ref: ref}
		if _, err := BuildInitialReviewPayload(repo, opts); err == nil {
			t.Errorf("accepted %s", ref)
		}
		ctx, err := BuildInteractiveContext(repo, opts)
		if err == nil || len(ctx.Attachments) != 0 {
			t.Fatalf("%+v %v", ctx, err)
		}
	}
}

func TestReviewCommitResolution(t *testing.T) {
	repo := newGitRepo(t)
	writeTrackedFile(t, repo, "app.go", "package main\n// fixed\n")
	runGitCmd(t, repo, "commit", "-am", "fix bug")
	runGitCmd(t, repo, "branch", "shared")
	runGitCmd(t, repo, "tag", "shared")
	runGitCmd(t, repo, "config", "core.warnAmbiguousRefs", "true")
	for _, ref := range []string{"shared", " HEAD^{/fix bug} ", "HEAD@{2 days ago}"} {
		ctx, err := BuildInteractiveContext(repo, Options{Mode: ModeCommit, Ref: ref})
		if err != nil || len(ctx.Attachments) != 1 {
			t.Errorf("%q: attachments=%d err=%v", ref, len(ctx.Attachments), err)
		}
	}
	if _, err := BuildInteractiveContext(repo, Options{Mode: ModeCommit, Ref: "badref"}); err == nil {
		t.Fatal("missing commit produced an editable prompt")
	}
}

func TestStatusSuppressionWithScope(t *testing.T) {
	for _, set := range []ChangeSet{{Mode: ModeCommit, Ref: "HEAD"}, {Mode: ModeRange, Ref: "HEAD~2..HEAD"}} {
		set.Changes = []Change{{Path: "app.go", Kind: ChangeAdded, Patch: "patch"}}
		mandatory := len(renderReviewPayload(set, "", nil, 1024, "", false))
		for _, limit := range []int{mandatory - 1, mandatory} {
			files := []FileContext{{Path: "app.go", Status: ContextAddedPatch}}
			fits, size := suppressFileStatusesToFit(set, "", files, reviewPayloadLimits{maxPayloadBytes: limit, maxFileBytes: 1024}, "", false)
			if fits != (limit == mandatory) || size != len(renderReviewPayload(set, "", files, 1024, "", false)) {
				t.Errorf("%s limit=%d mandatory=%d fits=%t size=%d", set.Mode, limit, mandatory, fits, size)
			}
		}
	}
}
