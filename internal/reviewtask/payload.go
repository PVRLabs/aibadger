package reviewtask

import (
	"errors"
	"fmt"
	"github.com/PVRLabs/aibadger/internal/dirpolicy"
	"github.com/PVRLabs/aibadger/internal/settings"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/PVRLabs/aibadger/internal/defaults"
	"github.com/PVRLabs/aibadger/internal/promptpolicy"
	"github.com/PVRLabs/aibadger/internal/protocol"
	"github.com/PVRLabs/aibadger/internal/scanner"
	"github.com/PVRLabs/aibadger/internal/startup"
)

const (
	maxInitialReviewPayloadBytes    = defaults.MaxContextPayloadBytes
	maxInitialReviewFileBytes       = 64 * 1024
	maxRepositoryLabelBytes         = 128
	minimumInteractiveTopologyBytes = 40 * 1024
)

const repositoryFallbackLabel = "repository"

// repositoryLabel derives display-only metadata from the supplied repository
// root. It deliberately does not resolve or inspect Git metadata: sequential
// review payloads must remain attributable by the local directory basename
// only.
func repositoryLabel(root string) string {
	return sanitizeRepositoryLabel(filepath.Base(filepath.Clean(root)))
}

func sanitizeRepositoryLabel(label string) string {
	label = strings.ToValidUTF8(label, "_")
	var sanitized strings.Builder
	for _, r := range label {
		switch {
		case unicode.IsControl(r), r == '\u2028', r == '\u2029', r == '[', r == ']', r == ':':
			sanitized.WriteByte('_')
		default:
			sanitized.WriteRune(r)
		}
	}
	label = truncateUTF8(sanitized.String(), maxRepositoryLabelBytes)
	if strings.TrimSpace(label) == "" || label == "." || label == ".." || label == "/" || label == "\\" {
		return repositoryFallbackLabel
	}
	return label
}

func truncateUTF8(value string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(value) <= maxBytes {
		return value
	}
	value = value[:maxBytes]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}

func repositoryMarker(label string) string {
	return "[REPOSITORY: " + sanitizeRepositoryLabel(label) + "]\n"
}

// RepositoryMarker returns the display-only marker for a repository root.
// Callers that add it around another payload must account for its bytes in
// that payload's limit.
func RepositoryMarker(root string) string {
	return repositoryMarker(repositoryLabel(root))
}

// ContextStatus explains how one changed file is represented in an initial
// review payload.
type ContextStatus string

const (
	ContextIncluded          ContextStatus = "complete-file-included"
	ContextAddedPatch        ContextStatus = "diff-only-complete-in-patch"
	ContextDeleted           ContextStatus = "diff-only-deleted"
	ContextBinary            ContextStatus = "diff-only-binary"
	ContextSensitive         ContextStatus = "diff-only-sensitive"
	ContextOversized         ContextStatus = "diff-only-oversized"
	ContextUnavailable       ContextStatus = "diff-only-unavailable"
	ContextChangedDuringRead ContextStatus = "diff-only-changed-during-read"
	ContextBudget            ContextStatus = "diff-only-budget"
	contextPending           ContextStatus = "pending-full-file-read"
)

// PayloadFailure is a typed non-Git failure from initial payload generation.
type PayloadFailure string

const (
	PayloadFailureNone              PayloadFailure = ""
	PayloadFailureNoChanges         PayloadFailure = "no_changes"
	PayloadFailureExcludedAll       PayloadFailure = "excluded_all"
	PayloadFailureMandatoryOverflow PayloadFailure = "mandatory_overflow"
	PayloadFailureTopologyScan      PayloadFailure = "topology_scan"
)

// FileContext records one changed path's explicit payload disposition.
type FileContext struct {
	Path           string
	Status         ContextStatus
	Content        string
	Untracked      bool
	suppressStatus bool
}

// InitialReviewPayload is the fully rendered, bounded initial review request.
type InitialReviewPayload struct {
	ChangeSet ChangeSet
	Guidance  string
	Files     []FileContext
	// RepositoryLabel is display metadata derived from the repository root's
	// basename. It is kept separate from the review context so interactive
	// rendering can reconstruct its attachment without copying Prompt.
	RepositoryLabel string
	// MaxFileBytes is the effective per-file limit used when rendering status
	// reasons. It keeps interactive delivery byte-for-byte equivalent to the
	// initial review payload that produced it.
	MaxFileBytes int
	Prompt       string
}

// InitialReviewResult returns either a complete payload or a typed failure.
// Typed failures never contain a partial prompt.
type InitialReviewResult struct {
	Payload  InitialReviewPayload
	Failure  PayloadFailure
	Overflow *PayloadOverflow
}

type reviewPayloadLimits struct {
	maxPayloadBytes int
	maxFileBytes    int
}

var defaultReviewPayloadLimits = reviewPayloadLimits{
	maxPayloadBytes: maxInitialReviewPayloadBytes,
	maxFileBytes:    maxInitialReviewFileBytes,
}

// BuildInitialReviewPayload inspects the repository once and renders a bounded
// initial request. It does not mutate the repository or invoke UI behavior.
func BuildInitialReviewPayload(root string, opts Options) (InitialReviewResult, error) {
	set, err := BuildChangeSet(root, opts)
	if err != nil {
		return InitialReviewResult{}, err
	}
	return buildInitialReviewPayloadFromChangeSet(root, set, opts), nil
}

func buildInitialReviewPayloadFromChangeSet(root string, set ChangeSet, opts Options) InitialReviewResult {
	return buildReviewPayloadFromChangeSet(root, set, opts, true)
}

func buildReviewPayloadFromChangeSet(root string, set ChangeSet, opts Options, includeReviewInstructions bool) InitialReviewResult {
	limits := defaultReviewPayloadLimits
	if opts.MaxPayloadBytes > 0 {
		limits.maxPayloadBytes = opts.MaxPayloadBytes
	}
	if opts.MaxFileBytes > 0 {
		limits.maxFileBytes = opts.MaxFileBytes
	}
	reader := readStableReviewFile
	if set.sourceCommit != "" {
		reader = committedFileReader(root, set.sourceCommit)
	}
	return buildInitialReviewPayloadWithScanLimits(root, set, strings.TrimSpace(opts.ExtraFocus), limits, opts.IncludeTopology, opts.MaxFilesPerDirectory, opts.MaxTopFilesPerPackage, includeReviewInstructions, reader, opts.DirectoryPolicy)
}

// BuildInteractiveContext prepares review context for editable TUI
// startup. The generated context stays byte-for-byte intact in one raw
// attachment; text entered in Goal is additional editable review guidance.
// Empty reviews allow manual input. Explicit commit and range errors propagate.
func BuildInteractiveContext(root string, opts Options) (startup.Context, error) {
	maxPromptBytes := opts.MaxPromptBytes
	if maxPromptBytes == 0 {
		maxPromptBytes = defaults.MaxTopologyPromptBytes
	}
	explicitPayloadLimit := opts.MaxPayloadBytes > 0
	if opts.MaxPayloadBytes <= 0 {
		opts.MaxPayloadBytes = InteractivePayloadBudget(maxPromptBytes)
	}
	set, err := BuildChangeSet(root, opts)
	if err != nil {
		if opts.Mode != ModeCommit && opts.Mode != ModeRange && validateOptions(opts) == nil && !isGitRepository(root) {
			return fallbackStartupContext(opts, "This directory is not a git repository. The prompt is editable."), nil
		}
		return startup.Context{}, err
	}
	result := buildInteractivePayloadFromChangeSet(root, set, opts, maxPromptBytes, explicitPayloadLimit)
	switch result.Failure {
	case PayloadFailureNoChanges:
		status := "No reviewable changes were detected. The prompt is editable."
		if set.UntrackedOmitted > 0 {
			status = fmt.Sprintf("No reviewable changes were available; %s could not be inspected. The prompt is editable.", untrackedFileCount(set.UntrackedOmitted))
		}
		if scope := set.scope(); scope != "" {
			status = scope + ". " + status
		}
		return fallbackStartupContext(opts, status), nil
	case PayloadFailureExcludedAll:
		return startup.Context{}, errors.New("No reviewable changes remain after applying --exclude patterns.")
	case PayloadFailureMandatoryOverflow:
		return startup.Context{}, errors.New(result.Overflow.Message(opts))
	case PayloadFailureTopologyScan:
		return startup.Context{}, errors.New("review prompt could not be prepared: could not scan project topology")
	case PayloadFailureNone:
		return initialPayloadStartupContext(result.Payload), nil
	default:
		return startup.Context{}, fmt.Errorf("review prompt could not be prepared: unknown payload outcome %q", result.Failure)
	}
}

// fallbackStartupContext constructs an editable manual prompt without discovering
// changes again. Retain the requested scope so refresh uses the same options.
func fallbackStartupContext(opts Options, status string) startup.Context {
	return startup.Context{
		ReviewMode:            opts.Mode.String(),
		ReviewRef:             strings.TrimSpace(opts.Ref),
		ReviewExtraFocus:      strings.TrimSpace(opts.ExtraFocus),
		ReviewSelectedPaths:   append([]string(nil), opts.SelectedPaths...),
		ReviewExcludePatterns: append([]string(nil), opts.ExcludePatterns...),
		Goal:                  buildFallbackPrompt(strings.TrimSpace(opts.ExtraFocus)),
		Status:                startup.Status{Text: status, Severity: "warning"},
	}
}

func buildInteractivePayloadFromChangeSet(root string, set ChangeSet, opts Options, maxPromptBytes int, explicitPayloadLimit bool) InitialReviewResult {
	result := buildReviewPayloadFromChangeSet(root, set, opts, false)
	if result.Failure != PayloadFailureMandatoryOverflow || explicitPayloadLimit {
		return result
	}
	maxTaskBytes := maximumInteractivePayloadBudget(maxPromptBytes)
	if maxTaskBytes <= opts.MaxPayloadBytes {
		return result
	}
	opts.MaxPayloadBytes = maxTaskBytes
	return buildReviewPayloadFromChangeSet(root, set, opts, false)
}

// InteractivePayloadBudget reserves room in Prompt 1 for the real Review
// framing and a useful topology slice. Non-positive Prompt 1 limits retain the
// standalone review-context limit because the formatter is unbounded.
func InteractivePayloadBudget(maxPromptBytes int) int {
	if maxPromptBytes <= 0 {
		return maxInitialReviewPayloadBytes
	}
	budget := maximumInteractivePayloadBudget(maxPromptBytes)
	if budget > minimumInteractiveTopologyBytes {
		budget -= minimumInteractiveTopologyBytes
	}
	return budget
}

func maximumInteractivePayloadBudget(maxPromptBytes int) int {
	if maxPromptBytes <= 0 {
		return maxInitialReviewPayloadBytes
	}
	budget := maxPromptBytes - protocol.SchemaAMinimumOverheadBytes(protocol.FocusReview)
	if budget < 1 {
		return 1
	}
	if budget > maxInitialReviewPayloadBytes {
		return maxInitialReviewPayloadBytes
	}
	return budget
}

func initialPayloadStartupContext(payload InitialReviewPayload) startup.Context {
	status := "Loaded Git changes and supporting review context. Add optional guidance before submitting."
	if scope := payload.ChangeSet.scope(); scope != "" {
		status = "Loaded " + scope + ". Add optional guidance before submitting."
	}
	contextPrompt := repositoryMarker(payload.RepositoryLabel) + renderReviewContext(payload.ChangeSet, payload.Files, payload.MaxFileBytes)
	additions, deletions := reviewPatchStats(payload.ChangeSet.Changes)
	paths := make([]string, 0, len(payload.ChangeSet.Changes)+len(payload.ChangeSet.UntrackedPaths))
	for _, change := range payload.ChangeSet.Changes {
		paths = append(paths, escapeReviewPath(change.Path))
	}
	for _, path := range payload.ChangeSet.UntrackedPaths {
		paths = append(paths, escapeReviewPath(path))
	}
	return startup.Context{
		ReviewMode:            payload.ChangeSet.Mode.String(),
		ReviewRef:             payload.ChangeSet.Ref,
		ReviewExtraFocus:      payload.Guidance,
		ReviewSelectedPaths:   append([]string(nil), payload.ChangeSet.SelectedPaths...),
		ReviewExcludePatterns: append([]string(nil), payload.ChangeSet.ExcludePatterns...),
		Goal:                  buildReviewInstruction(payload.Guidance),
		Attachments: []startup.Attachment{{
			Type:            "review context",
			Source:          "review context",
			Text:            contextPrompt,
			SizeBytes:       int64(len(contextPrompt)),
			Lines:           countReviewTextLines(contextPrompt),
			FilesChanged:    len(paths),
			ReviewPaths:     paths,
			Additions:       additions,
			Deletions:       deletions,
			ReviewGenerated: true,
			SensitivePaths:  sensitiveReviewPaths(payload.ChangeSet),
		}},
		Status: startup.Status{
			Text:     status,
			Severity: "success",
		},
	}
}

func sensitiveReviewPaths(set ChangeSet) []string {
	paths := sensitiveTrackedPaths(set.Changes)
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		seen[path] = struct{}{}
	}
	for _, path := range set.UntrackedPaths {
		if !promptpolicy.IsSensitivePath(path) {
			continue
		}
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

func sensitiveTrackedPaths(changes []Change) []string {
	seen := make(map[string]struct{})
	paths := make([]string, 0)
	for _, change := range changes {
		for _, path := range []string{change.Path, change.PreviousPath} {
			if path == "" || !promptpolicy.IsSensitivePath(path) {
				continue
			}
			if _, ok := seen[path]; ok {
				continue
			}
			seen[path] = struct{}{}
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths
}

func reviewPatchStats(changes []Change) (additions, deletions int) {
	for _, change := range changes {
		for line := range strings.SplitSeq(change.Patch, "\n") {
			switch {
			case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
				additions++
			case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
				deletions++
			}
		}
	}
	return additions, deletions
}

type stableFileOutcome int

const (
	stableFileOK stableFileOutcome = iota
	stableFileOversized
	stableFileUnavailable
	stableFileChanged
)

type stableFileReader func(string, int) ([]byte, stableFileOutcome)

func buildInitialReviewPayload(root string, set ChangeSet, guidance string, limits reviewPayloadLimits, readFile stableFileReader) InitialReviewResult {
	return buildInitialReviewPayloadWithTopology(root, set, guidance, limits, false, 0, true, readFile)
}

func buildInitialReviewPayloadWithTopology(root string, set ChangeSet, guidance string, limits reviewPayloadLimits, includeTopology bool, maxFilesPerDirectory int, includeReviewInstructions bool, readFile stableFileReader, policies ...*dirpolicy.Policy) InitialReviewResult {
	return buildInitialReviewPayloadWithScanLimits(root, set, guidance, limits, includeTopology, maxFilesPerDirectory, 0, includeReviewInstructions, readFile, policies...)
}

func buildInitialReviewPayloadWithScanLimits(root string, set ChangeSet, guidance string, limits reviewPayloadLimits, includeTopology bool, maxFilesPerDirectory, maxTopFiles int, includeReviewInstructions bool, readFile stableFileReader, policies ...*dirpolicy.Policy) InitialReviewResult {
	label := repositoryLabel(root)
	set = omitSensitiveUntrackedPaths(set)
	if len(set.Changes) == 0 && len(set.UntrackedPaths) == 0 {
		if set.ExcludedChanges {
			return InitialReviewResult{Failure: PayloadFailureExcludedAll}
		}
		return InitialReviewResult{Failure: PayloadFailureNoChanges}
	}
	files := make([]FileContext, 0, len(set.Changes)+len(set.UntrackedPaths))
	for _, change := range set.Changes {
		files = append(files, FileContext{Path: change.Path, Status: initialContextStatus(change)})
	}
	for _, path := range set.UntrackedPaths {
		status := contextPending
		if promptpolicy.IsSensitivePath(path) {
			status = ContextSensitive
		}
		files = append(files, FileContext{Path: path, Status: status, Untracked: true})
	}
	if fits, renderedBytes := suppressFileStatusesToFit(set, guidance, files, limits, "", includeReviewInstructions, label); !fits {
		return mandatoryOverflow(set, renderedBytes, limits.maxPayloadBytes)
	}
	topology := ""
	if includeTopology {
		// Reserve the complete mandatory review request before rendering topology.
		// This guarantees topology can never consume or hide the authoritative diff.
		mandatory := renderReviewPayload(set, guidance, files, limits.maxFileBytes, "", includeReviewInstructions, label)
		// renderInitialReviewPrompt inserts one separator newline between the
		// topology block and the review instruction. Reserve it alongside the
		// mandatory review payload so an exactly-filled topology remains valid.
		topologyBudget := limits.maxPayloadBytes - len(mandatory) - 1
		if topologyBudget < 1 {
			return mandatoryOverflow(set, len(mandatory), limits.maxPayloadBytes)
		}
		var policy dirpolicy.Policy
		if len(policies) > 0 && policies[0] != nil {
			policy = *policies[0]
		} else {
			userPath, _ := settings.DefaultSettingsPath()
			effective, _ := settings.LoadProject(userPath, root)
			policy = effective.DirectoryPolicy()
		}
		s := scanner.NewScanner(root, policy)
		s.MaxFilesPerDirectory = maxFilesPerDirectory
		s.MaxTopFilesPerPackage = maxTopFiles
		project, err := s.Scan()
		if err != nil {
			return InitialReviewResult{Failure: PayloadFailureTopologyScan}
		}
		formatter := protocol.NewFormatter()
		formatter.MaxTopologyPromptBytes = topologyBudget
		topology = formatter.GenerateTopology(project)
	}

	// Pending optional files render neither a limitation status nor a content
	// block. This is the smallest truthful provisional prompt, so it cannot
	// reject a review merely because a status may disappear after a successful
	// read.
	if renderedBytes := len(renderReviewPayload(set, guidance, files, limits.maxFileBytes, topology, includeReviewInstructions, label)); renderedBytes > limits.maxPayloadBytes {
		return mandatoryOverflow(set, renderedBytes, limits.maxPayloadBytes)
	}

	for i := range files {
		if files[i].Status != contextPending {
			continue
		}
		content, outcome := readFile(filepath.Join(root, filepath.FromSlash(files[i].Path)), limits.maxFileBytes)
		switch outcome {
		case stableFileOversized:
			files[i].Status = ContextOversized
		case stableFileUnavailable:
			files[i].Status = ContextUnavailable
		case stableFileChanged:
			files[i].Status = ContextChangedDuringRead
		case stableFileOK:
			if files[i].Untracked && !isReviewText(content) {
				files[i].Status = ContextBinary
			} else {
				files[i].Status = ContextIncluded
				files[i].Content = string(content)
			}
		}

		if len(renderReviewPayload(set, guidance, files, limits.maxFileBytes, topology, includeReviewInstructions, label)) <= limits.maxPayloadBytes {
			continue
		}
		if files[i].Status == ContextIncluded {
			files[i].Status = ContextBudget
			files[i].Content = ""
		}
		if len(renderReviewPayload(set, guidance, files, limits.maxFileBytes, topology, includeReviewInstructions, label)) > limits.maxPayloadBytes {
			files[i].suppressStatus = true
		}
		for j := i + 1; j < len(files); j++ {
			if files[j].Status == contextPending {
				files[j].Status = ContextBudget
				if len(renderReviewPayload(set, guidance, files, limits.maxFileBytes, topology, includeReviewInstructions, label)) > limits.maxPayloadBytes {
					files[j].suppressStatus = true
				}
			}
		}
		break
	}

	// Any pending entries remain only after budget exhaustion and were not read.
	for i := range files {
		if files[i].Status == contextPending {
			files[i].Status = ContextBudget
		}
	}
	prompt := renderReviewPayload(set, guidance, files, limits.maxFileBytes, topology, includeReviewInstructions, label)
	for len(prompt) > limits.maxPayloadBytes {
		removed := false
		for i := len(files) - 1; i >= 0; i-- {
			if files[i].Status != ContextIncluded {
				continue
			}
			files[i].Status = ContextBudget
			files[i].Content = ""
			if len(renderReviewPayload(set, guidance, files, limits.maxFileBytes, topology, includeReviewInstructions, label)) > limits.maxPayloadBytes {
				files[i].suppressStatus = true
			}
			removed = true
			break
		}
		if !removed {
			return mandatoryOverflow(set, len(prompt), limits.maxPayloadBytes)
		}
		prompt = renderReviewPayload(set, guidance, files, limits.maxFileBytes, topology, includeReviewInstructions, label)
	}
	if len(prompt) > limits.maxPayloadBytes {
		return mandatoryOverflow(set, len(prompt), limits.maxPayloadBytes)
	}
	return InitialReviewResult{Payload: InitialReviewPayload{ChangeSet: set, Guidance: guidance, Files: files, RepositoryLabel: label, MaxFileBytes: limits.maxFileBytes, Prompt: prompt}}
}

func omitSensitiveUntrackedPaths(set ChangeSet) ChangeSet {
	if len(set.UntrackedPaths) == 0 {
		return set
	}
	paths := make([]string, 0, len(set.UntrackedPaths))
	for _, path := range set.UntrackedPaths {
		if !promptpolicy.IsSensitivePath(path) {
			paths = append(paths, path)
		}
	}
	set.UntrackedPaths = paths
	return set
}

func suppressFileStatusesToFit(set ChangeSet, guidance string, files []FileContext, limits reviewPayloadLimits, topology string, includeReviewInstructions bool, labels ...string) (bool, int) {
	renderedBytes := len(renderReviewPayload(set, guidance, files, limits.maxFileBytes, topology, includeReviewInstructions, labels...))
	if renderedBytes <= limits.maxPayloadBytes {
		return true, renderedBytes
	}
	statusBytes := len(renderFileContextStatus(files, limits.maxFileBytes))
	// When the complete status block disappears, renderReviewContext also
	// trims the leading separator newline before the mandatory diff/path body.
	statusBodySeparatorBytes := 1
	if set.ExcludedChanges || set.scope() != "" {
		statusBodySeparatorBytes = 0
	}
	if statusBytes == 0 || renderedBytes-statusBytes-statusBodySeparatorBytes > limits.maxPayloadBytes {
		return false, renderedBytes
	}

	activeStatuses := 0
	for _, file := range files {
		if _, ok := renderFileContextStatusLine(file, limits.maxFileBytes); ok {
			activeStatuses++
		}
	}
	removedBytes := 0
	for i := len(files) - 1; i >= 0; i-- {
		line, ok := renderFileContextStatusLine(files[i], limits.maxFileBytes)
		if !ok {
			continue
		}
		files[i].suppressStatus = true
		removedBytes += len(line) + 1 // renderFileContextStatus appends a newline per line.
		activeStatuses--
		if activeStatuses == 0 {
			removedBytes += len("[FILE CONTEXT STATUS]\n") + statusBodySeparatorBytes
		}
		if renderedBytes-removedBytes <= limits.maxPayloadBytes {
			return true, renderedBytes - removedBytes
		}
	}
	return false, renderedBytes - removedBytes
}

func initialContextStatus(change Change) ContextStatus {
	switch {
	case change.Binary:
		return ContextBinary
	case isSensitiveChange(change):
		return ContextSensitive
	case change.Kind == ChangeAdded:
		return ContextAddedPatch
	case change.Kind == ChangeDeleted:
		return ContextDeleted
	case change.Kind == ChangeModified || change.Kind == ChangeRenamed:
		return contextPending
	default:
		return ContextUnavailable
	}
}

func isSensitiveChange(change Change) bool {
	return promptpolicy.IsSensitivePath(change.Path) || promptpolicy.IsSensitivePath(change.PreviousPath)
}

func renderInitialReviewPrompt(set ChangeSet, guidance string, files []FileContext, maxFileBytes int, topologyParts ...string) string {
	topology := ""
	if len(topologyParts) > 0 {
		topology = topologyParts[0]
	}
	return renderReviewPayload(set, guidance, files, maxFileBytes, topology, true)
}

func renderInitialReviewPromptForLabel(label string, set ChangeSet, guidance string, files []FileContext, maxFileBytes int, topologyParts ...string) string {
	topology := ""
	if len(topologyParts) > 0 {
		topology = topologyParts[0]
	}
	return renderReviewPayload(set, guidance, files, maxFileBytes, topology, true, label)
}

func renderReviewPayload(set ChangeSet, guidance string, files []FileContext, maxFileBytes int, topology string, includeReviewInstructions bool, labels ...string) string {
	var out strings.Builder
	label := repositoryFallbackLabel
	if len(labels) > 0 {
		label = labels[0]
	}
	if topology != "" {
		out.WriteString(topology)
		out.WriteByte('\n')
	}
	if includeReviewInstructions {
		reviewInstructions := protocol.InstructionsForFocus(protocol.FocusReview)
		out.WriteString(fmt.Sprintf(reviewInstructions.SchemaAConstraint, buildReviewInstruction(guidance)))
		out.WriteByte('\n')
	}
	out.WriteString(repositoryMarker(label))
	out.WriteString(renderReviewContext(set, files, maxFileBytes))
	return out.String()
}

func renderReviewContext(set ChangeSet, files []FileContext, maxFileBytes int) string {
	var out strings.Builder
	scope := set.scope()
	if set.ExcludedChanges {
		if scope != "" {
			scope += ", "
		}
		scope += "partial (excluded: " + strings.Join(set.ExcludePatterns, ", ") + ")"
	}
	if scope != "" {
		out.WriteString("Review scope: " + scope + "\n")
	}
	if status := renderFileContextStatus(files, maxFileBytes); status != "" {
		out.WriteString(status)
	}
	if len(set.Changes) > 0 {
		var diff strings.Builder
		for i, change := range set.Changes {
			if i > 0 {
				diff.WriteString("\n\n")
			}
			diff.WriteString(change.Patch)
		}
		out.WriteString("\nDiff:\n")
		out.WriteString(renderLiteralFence("diff", diff.String()))
		out.WriteByte('\n')
	}
	if len(set.UntrackedPaths) > 0 {
		out.WriteString("\n[REVIEW CONTEXT: GIT-UNTRACKED FILES]\n")
		out.WriteString("Note: These paths are untracked working-tree additions. Eligible complete contents are labeled separately below; omitted files remain path-only.\n\n")
		for _, path := range set.UntrackedPaths {
			out.WriteString("- ")
			out.WriteString(escapeReviewPath(path))
			out.WriteByte('\n')
		}
		if set.UntrackedOmitted > 0 {
			fmt.Fprintf(&out, "%d additional relevant Git-untracked paths omitted.\n", set.UntrackedOmitted)
		}
	}
	for _, file := range files {
		if file.Status != ContextIncluded {
			continue
		}
		if file.Untracked {
			out.WriteString("\n[REVIEW CONTEXT: UNTRACKED WORKING-TREE ADDITION]\nPath: ")
		} else if set.sourceCommit != "" {
			out.WriteString("\n[REVIEW CONTEXT: COMMITTED FILE]\nPath: ")
		} else {
			out.WriteString("\n[REVIEW CONTEXT: CURRENT WORKING-TREE FILE]\nPath: ")
		}
		out.WriteString(escapeReviewPath(file.Path))
		out.WriteByte('\n')
		out.WriteString(renderLiteralFence("text", file.Content))
		out.WriteByte('\n')
	}
	return strings.TrimPrefix(out.String(), "\n")
}

func isReviewText(content []byte) bool {
	return !strings.ContainsRune(string(content), '\x00') && utf8.Valid(content)
}

func renderLiteralFence(language, content string) string {
	maxRun, run := 0, 0
	for _, r := range content {
		if r == '`' {
			run++
			if run > maxRun {
				maxRun = run
			}
			continue
		}
		run = 0
	}
	fence := strings.Repeat("`", max(3, maxRun+1))
	ending := "\n"
	if strings.HasSuffix(content, "\n") {
		ending = ""
	}
	return fence + language + "\n" + content + ending + fence
}

// renderFileContextStatus is the AI-facing vocabulary shared with the VS Code
// direct-review payload. Internal ContextStatus values remain intentionally
// separate so control flow and typed results do not depend on prompt wording.
func renderFileContextStatus(files []FileContext, maxFileBytes int) string {
	if maxFileBytes <= 0 {
		maxFileBytes = maxInitialReviewFileBytes
	}
	lines := make([]string, 0, len(files)+1)
	for _, file := range files {
		line, ok := renderFileContextStatusLine(file, maxFileBytes)
		if !ok {
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	return "[FILE CONTEXT STATUS]\n" + strings.Join(lines, "\n") + "\n"
}

func renderFileContextStatusLine(file FileContext, maxFileBytes int) (string, bool) {
	if file.suppressStatus {
		return "", false
	}
	reason, ok := fileContextStatusReason(file.Status, maxFileBytes)
	if !ok {
		return "", false
	}
	disposition := "diff only"
	if file.Untracked {
		disposition = "path only"
	}
	return fmt.Sprintf("- %s — %s: %s", escapeReviewPath(file.Path), disposition, reason), true
}

func fileContextStatusReason(status ContextStatus, maxFileBytes int) (string, bool) {
	switch status {
	case ContextIncluded, contextPending:
		return "", false
	case ContextAddedPatch:
		return "tracked newly added file already complete in patch", true
	case ContextDeleted:
		return "deleted", true
	case ContextBinary:
		return "binary file", true
	case ContextSensitive:
		return "sensitive file excluded from full-file context", true
	case ContextOversized:
		if maxFileBytes%1024 == 0 {
			return fmt.Sprintf("file exceeds %d KiB full-file limit", maxFileBytes/1024), true
		}
		return fmt.Sprintf("file exceeds %d bytes full-file limit", maxFileBytes), true
	case ContextUnavailable, ContextChangedDuringRead:
		return "full file unavailable", true
	case ContextBudget:
		return "total review-context budget reached", true
	default:
		return "full file unavailable", true
	}
}

func cloneFileContexts(files []FileContext) []FileContext {
	result := make([]FileContext, len(files))
	copy(result, files)
	return result
}

func readStableReviewFile(path string, maxBytes int) ([]byte, stableFileOutcome) {
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() {
		return nil, stableFileUnavailable
	}
	if before.Size() > int64(maxBytes) {
		return nil, stableFileOversized
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, stableFileUnavailable
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(before, opened) || before.Size() != opened.Size() || before.ModTime() != opened.ModTime() {
		file.Close()
		return nil, stableFileChanged
	}
	content, readErr := io.ReadAll(io.LimitReader(file, int64(maxBytes)+1))
	afterOpen, statErr := file.Stat()
	closeErr := file.Close()
	afterPath, pathErr := os.Lstat(path)
	if len(content) > maxBytes {
		return nil, stableFileOversized
	}
	if readErr != nil || statErr != nil || closeErr != nil || pathErr != nil {
		return nil, stableFileUnavailable
	}
	if !os.SameFile(opened, afterOpen) || !os.SameFile(opened, afterPath) ||
		opened.Size() != afterOpen.Size() || opened.ModTime() != afterOpen.ModTime() ||
		opened.Size() != afterPath.Size() || opened.ModTime() != afterPath.ModTime() {
		return nil, stableFileChanged
	}
	return content, stableFileOK
}
