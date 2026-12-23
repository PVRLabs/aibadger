package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PVRLabs/aibadger/internal/handoff"
	"github.com/PVRLabs/aibadger/internal/protocol"
	"github.com/PVRLabs/aibadger/internal/reviewtask"
	"github.com/PVRLabs/aibadger/internal/startup"
	"github.com/PVRLabs/aibadger/internal/testutil"
	"github.com/PVRLabs/aibadger/internal/version"
	"github.com/PVRLabs/aibadger/pkg/badger"
)

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe() error = %v", err)
	}
	defer r.Close()
	os.Stdout = w
	defer func() {
		os.Stdout = oldStdout
	}()

	fn()

	if err := w.Close(); err != nil {
		t.Fatalf("close stdout pipe error = %v", err)
	}
	var out bytes.Buffer
	if _, err := io.Copy(&out, r); err != nil {
		t.Fatalf("read stdout pipe error = %v", err)
	}
	return out.String()
}

func TestLoadConfigHelp(t *testing.T) {
	cfg := loadConfig([]string{"--help"})

	if !cfg.showHelp {
		t.Fatal("loadConfig() did not enable showHelp for --help")
	}
}

func TestLoadConfigVersionFlag(t *testing.T) {
	cfg := loadConfig([]string{"--version"})

	if !cfg.showVersion {
		t.Fatal("loadConfig() did not enable showVersion for --version")
	}
}

func TestLoadConfigVersionCommand(t *testing.T) {
	cfg := loadConfig([]string{"version"})

	if !cfg.showVersion {
		t.Fatal("loadConfig() did not enable showVersion for version command")
	}
}

func TestLoadConfigFocusCommand(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		focus protocol.Focus
	}{
		{name: "code", args: []string{"code"}, focus: protocol.FocusCode},
		{name: "design", args: []string{"design"}, focus: protocol.FocusDesign},
		{name: "review", args: []string{"review"}, focus: protocol.FocusReview},
		{name: "followup", args: []string{"followup"}, focus: protocol.FocusFollowup},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := loadConfig(tt.args)
			if cfg.focus != tt.focus {
				t.Fatalf("focus = %q, want %q", cfg.focus, tt.focus)
			}
			if !cfg.focusExplicit {
				t.Fatal("focusExplicit = false, want true")
			}
		})
	}
}

func TestLoadConfigBareFocusIsImplicit(t *testing.T) {
	cfg := loadConfig(nil)
	if cfg.focus != "" {
		t.Fatalf("focus = %q, want empty before interactive default resolution", cfg.focus)
	}
	if cfg.focusExplicit {
		t.Fatal("focusExplicit = true, want false")
	}
}

func TestLoadConfigContinueCommand(t *testing.T) {
	cfg := loadConfig([]string{"continue"})
	if !cfg.continueCommand {
		t.Fatal("continueCommand = false, want true")
	}
	if cfg.parseErr != nil {
		t.Fatalf("parseErr = %v, want nil", cfg.parseErr)
	}

	for _, args := range [][]string{{"continue", "extra"}, {"continue", "--help"}, {"continue", "--staged"}} {
		cfg := loadConfig(args)
		if cfg.parseErr == nil || cfg.parseErr.Error() != "continue command does not accept flags or arguments" {
			t.Fatalf("loadConfig(%v) parseErr = %v, want continue argument rejection", args, cfg.parseErr)
		}
	}
}

func TestApplyContinueContentMapsAllModes(t *testing.T) {
	tests := []struct {
		mode            handoff.Mode
		focus           protocol.Focus
		reviewExtra     string
		startupGoal     string
		literalStartup  bool
		handoffContinue bool
	}{
		{mode: handoff.ModeReview, focus: protocol.FocusReview, reviewExtra: "review body"},
		{mode: handoff.ModeDesign, focus: protocol.FocusDesign, startupGoal: "design body", literalStartup: true},
		{mode: handoff.ModeHandoff, focus: protocol.FocusDesign, startupGoal: "handoff body", literalStartup: true, handoffContinue: true},
	}
	for _, tt := range tests {
		t.Run(string(tt.mode), func(t *testing.T) {
			cfg := appConfig{}
			if err := applyContinueContent(&cfg, handoff.Content{Mode: tt.mode, Body: tt.startupGoal + tt.reviewExtra}); err != nil {
				t.Fatalf("applyContinueContent() error = %v", err)
			}
			if cfg.focus != tt.focus || !cfg.focusExplicit || cfg.reviewExtraFocus != tt.reviewExtra || cfg.startupGoal != tt.startupGoal || cfg.literalStartup != tt.literalStartup || cfg.handoffContinue != tt.handoffContinue {
				t.Fatalf("config = %+v, want focus=%q reviewExtra=%q startupGoal=%q literal=%t handoff=%t", cfg, tt.focus, tt.reviewExtra, tt.startupGoal, tt.literalStartup, tt.handoffContinue)
			}
		})
	}
}

func TestLoadConfigRejectsUnknownCommand(t *testing.T) {
	cfg := loadConfig([]string{"cod"})
	if cfg.parseErr == nil {
		t.Fatal("parseErr = nil, want unknown command error")
	}
	if !strings.Contains(cfg.parseErr.Error(), "unknown command: cod") {
		t.Fatalf("parseErr = %q, want unknown command detail", cfg.parseErr)
	}
}

func TestInteractiveFocusDefaultsToDesign(t *testing.T) {
	if got := interactiveFocus(""); got != protocol.FocusDesign {
		t.Fatalf("interactiveFocus(\"\") = %q, want %q", got, protocol.FocusDesign)
	}
	if got := interactiveFocus(protocol.FocusCode); got != protocol.FocusCode {
		t.Fatalf("interactiveFocus(code) = %q, want %q", got, protocol.FocusCode)
	}
}

func TestApplyInteractiveFocusDistinguishesBareAndExplicitDesign(t *testing.T) {
	t.Run("bare preserves onboarding", func(t *testing.T) {
		app := loadConfig(nil)
		cfg := badger.DefaultConfig()

		applyInteractiveFocus(&cfg, &app)

		if cfg.Focus != protocol.FocusDesign {
			t.Fatalf("Focus = %q, want %q", cfg.Focus, protocol.FocusDesign)
		}
		if cfg.SkipOnboarding {
			t.Fatal("SkipOnboarding = true, want false for bare startup")
		}
		if cfg.Startup.Status.Text != "" {
			t.Fatalf("Startup.Status.Text = %q, want empty for bare startup", cfg.Startup.Status.Text)
		}
	})

	t.Run("explicit design applies startup", func(t *testing.T) {
		app := loadConfig([]string{"design"})
		cfg := badger.DefaultConfig()

		applyInteractiveFocus(&cfg, &app)

		if cfg.Focus != protocol.FocusDesign {
			t.Fatalf("Focus = %q, want %q", cfg.Focus, protocol.FocusDesign)
		}
		if !cfg.SkipOnboarding {
			t.Fatal("SkipOnboarding = false, want true for explicit Design startup")
		}
		if cfg.Startup.Status.Text != "Focus set to Design." {
			t.Fatalf("Startup.Status.Text = %q, want explicit Design status", cfg.Startup.Status.Text)
		}
	})
}

func TestLoadConfigBadgeCommand(t *testing.T) {
	cfg := loadConfig([]string{"badge"})

	if !cfg.showBadge {
		t.Fatal("showBadge = false, want true")
	}
	if cfg.focus != "" {
		t.Fatalf("focus = %q, want empty for badge command", cfg.focus)
	}
}

func TestLoadConfigReviewFlagsAndExtraFocus(t *testing.T) {
	cfg := loadConfig([]string{"review", "--branch", "main", "Check error handling and nil guards."})

	if cfg.focus != protocol.FocusReview {
		t.Fatalf("focus = %q, want %q", cfg.focus, protocol.FocusReview)
	}
	if cfg.reviewMode != reviewtask.ModeBranch {
		t.Fatalf("reviewMode = %v, want %v", cfg.reviewMode, reviewtask.ModeBranch)
	}
	if cfg.reviewRef != "main" {
		t.Fatalf("reviewRef = %q, want %q", cfg.reviewRef, "main")
	}
	if cfg.reviewExtraFocus != "Check error handling and nil guards." {
		t.Fatalf("reviewExtraFocus = %q, want %q", cfg.reviewExtraFocus, "Check error handling and nil guards.")
	}
}

func TestLoadConfigReviewPositionalExtraFocus(t *testing.T) {
	cfg := loadConfig([]string{"review", "Check", "error", "paths"})

	if cfg.reviewMode != reviewtask.ModeDefault {
		t.Fatalf("reviewMode = %v, want default", cfg.reviewMode)
	}
	if cfg.reviewExtraFocus != "Check error paths" {
		t.Fatalf("reviewExtraFocus = %q, want %q", cfg.reviewExtraFocus, "Check error paths")
	}
}

func TestLoadConfigReviewFlagsAreMutuallyExclusive(t *testing.T) {
	cfg := loadConfig([]string{"review", "--staged", "--branch", "main"})

	if cfg.parseErr == nil {
		t.Fatal("parseErr = nil, want mutually exclusive review flag error")
	}
}

func TestApplyDesignStartupInteractive(t *testing.T) {
	cfg := badger.DefaultConfig()
	cfg.Root = t.TempDir()
	app := appConfig{
		focus: protocol.FocusDesign,
	}

	applyDesignStartup(&cfg, app)
	if !cfg.SkipOnboarding {
		t.Fatal("SkipOnboarding = false, want true")
	}
	if cfg.Startup.Goal != "" {
		t.Fatalf("Startup.Goal = %q, want empty", cfg.Startup.Goal)
	}
	if cfg.Startup.LiteralGoal {
		t.Fatal("LiteralGoal = true for ordinary Design startup")
	}
	if cfg.Startup.Status.Severity != "success" {
		t.Fatalf("Startup.Status.Severity = %q, want %q", cfg.Startup.Status.Severity, "success")
	}
	if cfg.Startup.Status.Text == "" {
		t.Fatal("Startup.Status.Text is empty")
	}
	if !strings.Contains(cfg.Startup.Status.Text, "Design") {
		t.Fatalf("Startup.Status.Text = %q, want message mentioning Design", cfg.Startup.Status.Text)
	}
}

func TestApplyDesignStartupAlwaysStartsEmpty(t *testing.T) {
	cfg := badger.DefaultConfig()
	cfg.Root = t.TempDir()
	app := appConfig{
		focus: protocol.FocusDesign,
	}

	applyDesignStartup(&cfg, app)
	if cfg.Startup.Goal != "" {
		t.Fatalf("Startup.Goal = %q, want empty", cfg.Startup.Goal)
	}
}

func TestApplyDesignStartupUsesContinuationGoal(t *testing.T) {
	cfg := badger.DefaultConfig()
	app := appConfig{focus: protocol.FocusDesign, startupGoal: "continue this design discussion", literalStartup: true}

	applyDesignStartup(&cfg, app)
	if cfg.Startup.Goal != app.startupGoal {
		t.Fatalf("Startup.Goal = %q, want %q", cfg.Startup.Goal, app.startupGoal)
	}
	if !cfg.Startup.LiteralGoal {
		t.Fatal("LiteralGoal = false for Design continuation")
	}
}

func TestApplyFollowupStartupInteractive(t *testing.T) {
	cfg := badger.DefaultConfig()
	cfg.Root = t.TempDir()
	app := appConfig{
		focus: protocol.FocusFollowup,
	}

	applyFollowupStartup(&cfg, app)
	if !cfg.SkipOnboarding {
		t.Fatal("SkipOnboarding = false, want true")
	}
	if cfg.Startup.Goal != protocol.DefaultFollowupPrompt {
		t.Fatalf("Startup.Goal = %q, want %q", cfg.Startup.Goal, protocol.DefaultFollowupPrompt)
	}
	if cfg.Startup.Status.Severity != "success" {
		t.Fatalf("Startup.Status.Severity = %q, want %q", cfg.Startup.Status.Severity, "success")
	}
	if cfg.Startup.Status.Text == "" {
		t.Fatal("Startup.Status.Text is empty")
	}
	if !strings.Contains(cfg.Startup.Status.Text, "Follow-up") {
		t.Fatalf("Startup.Status.Text = %q, want message mentioning Follow-up", cfg.Startup.Status.Text)
	}
}

func TestApplyReviewStartupUsesReviewPrompt(t *testing.T) {
	repo := newGitRepo(t)
	writeFile(t, repo, "app.go", "package main\n\nfunc main() {\n\tprintln(\"updated\")\n}\n")
	cfg := badger.DefaultConfig()
	cfg.Root = repo
	app := appConfig{
		focus:            protocol.FocusReview,
		reviewMode:       reviewtask.ModeDefault,
		reviewExtraFocus: "Check edge cases.",
	}

	if err := applyReviewStartup(&cfg, app); err != nil {
		t.Fatalf("applyReviewStartup() error = %v", err)
	}
	if !strings.Contains(cfg.Startup.Goal, "Review the following change for concrete bugs") || !strings.Contains(cfg.Startup.Goal, "Additional focus:\nCheck edge cases.") {
		t.Fatalf("Startup.Goal = %q, want editable review instruction and additional focus", cfg.Startup.Goal)
	}
	if len(cfg.Startup.Attachments) != 1 {
		t.Fatalf("Startup.Attachments length = %d, want 1", len(cfg.Startup.Attachments))
	}
	if cfg.Startup.Attachments[0].Type != "review context" {
		t.Fatalf("Startup.Attachments[0].Type = %q, want review context", cfg.Startup.Attachments[0].Type)
	}
	if cfg.Startup.Attachments[0].Text == "" {
		t.Fatal("Startup.Attachments[0].Text is empty")
	}
	if !strings.HasPrefix(cfg.Startup.Attachments[0].Text, "[REPOSITORY: "+filepath.Base(repo)+"]\n") {
		t.Fatalf("review attachment does not begin with repository marker:\n%s", cfg.Startup.Attachments[0].Text)
	}
	if strings.Contains(cfg.Startup.Attachments[0].Text, repo) {
		t.Fatalf("review attachment leaked absolute repository root %q", repo)
	}
	if !strings.Contains(cfg.Startup.Attachments[0].Text, "Diff:\n```diff") {
		t.Fatalf("review attachment missing diff:\n%s", cfg.Startup.Attachments[0].Text)
	}
	if strings.Contains(cfg.Startup.Attachments[0].Text, "Review the following change for concrete bugs") {
		t.Fatalf("review attachment duplicated editable instruction:\n%s", cfg.Startup.Attachments[0].Text)
	}
	if cfg.Startup.Status.Severity != "success" {
		t.Fatalf("Startup.Status.Severity = %q, want %q", cfg.Startup.Status.Severity, "success")
	}
	if cfg.Startup.Status.Text == "" {
		t.Fatal("Startup.Status.Text is empty")
	}
}

func TestApplyReviewStartupUsesFallbackPromptWhenNoDiff(t *testing.T) {
	cfg := badger.DefaultConfig()
	cfg.Root = t.TempDir()
	app := appConfig{focus: protocol.FocusReview}

	if err := applyReviewStartupWithBuilder(&cfg, app, func(string, reviewtask.Options) (startup.Context, error) {
		return startup.Context{Goal: "fallback review prompt", Status: startup.Status{Severity: "warning", Text: "no changes"}}, nil
	}); err != nil {
		t.Fatalf("applyReviewStartup() error = %v", err)
	}
	if !cfg.SkipOnboarding {
		t.Fatal("SkipOnboarding = false, want true")
	}
	if cfg.Startup.Status.Severity != "warning" {
		t.Fatalf("Startup.Status.Severity = %q, want %q", cfg.Startup.Status.Severity, "warning")
	}
	if cfg.Startup.Goal != "fallback review prompt" {
		t.Fatal("Startup.Goal is empty")
	}
	if len(cfg.Startup.Attachments) != 0 {
		t.Fatalf("Startup.Attachments length = %d, want 0", len(cfg.Startup.Attachments))
	}
}

func TestApplyReviewStartupPresentationUsesPreparedContext(t *testing.T) {
	cfg := badger.DefaultConfig()
	cfg.Root = t.TempDir()
	build := func(root string, opts reviewtask.Options) (startup.Context, error) {
		if root == "" || opts.Mode != reviewtask.ModeDefault {
			t.Fatalf("builder inputs = root %q, options %#v", root, opts)
		}
		return startup.Context{Goal: "prepared goal", Status: startup.Status{Text: "prepared", Severity: "success"}}, nil
	}
	if err := applyReviewStartupWithBuilder(&cfg, appConfig{reviewMode: reviewtask.ModeDefault}, build); err != nil {
		t.Fatalf("applyReviewStartupWithBuilder() error = %v", err)
	}
	if cfg.Startup.Goal != "prepared goal" || cfg.Startup.Status.Text != "prepared" {
		t.Fatalf("startup = %#v, want prepared context", cfg.Startup)
	}
}

func TestApplyHandoffStartupUsesBodyAndReviewAttachment(t *testing.T) {
	cfg := badger.DefaultConfig()
	cfg.Root = t.TempDir()
	body := "continue from the other agent"
	build := func(root string, opts reviewtask.Options) (startup.Context, error) {
		if root != cfg.Root || opts.Mode != reviewtask.ModeDefault {
			t.Fatalf("builder inputs = root %q, options %#v", root, opts)
		}
		return startup.Context{
			Attachments: []startup.Attachment{{Type: "review context", Text: "diff", SensitivePaths: []string{".env"}}},
			Status:      startup.Status{Text: "review status", Severity: "success"},
		}, nil
	}

	applyHandoffStartupWithBuilder(&cfg, body, build)
	if cfg.Startup.Goal != body {
		t.Fatalf("Startup.Goal = %q, want %q", cfg.Startup.Goal, body)
	}
	if !cfg.Startup.LiteralGoal {
		t.Fatal("LiteralGoal = false, want true for Handoff startup")
	}
	if cfg.Startup.Status.Severity != "success" {
		t.Fatalf("Startup.Status.Severity = %q, want success", cfg.Startup.Status.Severity)
	}
	if len(cfg.Startup.Attachments) != 1 || cfg.Startup.Attachments[0].SensitivePaths[0] != ".env" {
		t.Fatalf("Startup.Attachments = %+v, want review attachment with sensitive metadata", cfg.Startup.Attachments)
	}
}

func TestApplyHandoffStartupAttachesMarkedReviewContext(t *testing.T) {
	repo := newGitRepo(t)
	writeFile(t, repo, "app.go", "package main\n\nfunc main() {\n\tprintln(\"changed\")\n}\n")
	body := "resume this accepted handoff exactly\nwith literal guidance"
	cfg := badger.DefaultConfig()
	cfg.Root = repo

	applyHandoffStartup(&cfg, body)
	if cfg.Startup.Goal != body {
		t.Fatalf("Startup.Goal = %q, want literal handoff body %q", cfg.Startup.Goal, body)
	}
	if !cfg.Startup.LiteralGoal {
		t.Fatal("LiteralGoal = false, want true for Handoff startup")
	}
	if len(cfg.Startup.Attachments) != 1 {
		t.Fatalf("Startup.Attachments length = %d, want 1", len(cfg.Startup.Attachments))
	}
	attachment := cfg.Startup.Attachments[0]
	if !strings.HasPrefix(attachment.Text, "[REPOSITORY: "+filepath.Base(repo)+"]\n") {
		t.Fatalf("handoff review attachment does not begin with repository marker:\n%s", attachment.Text)
	}
	if strings.Contains(attachment.Text, repo) {
		t.Fatalf("handoff review attachment leaked absolute repository root %q", repo)
	}
}

func TestApplyHandoffStartupFallsBackToBodyWithWarning(t *testing.T) {
	cfg := badger.DefaultConfig()
	cfg.Root = t.TempDir()
	body := "keep this accepted session"
	applyHandoffStartupWithBuilder(&cfg, body, func(string, reviewtask.Options) (startup.Context, error) {
		return startup.Context{}, os.ErrPermission
	})

	if cfg.Startup.Goal != body {
		t.Fatalf("Startup.Goal = %q, want %q", cfg.Startup.Goal, body)
	}
	if cfg.Startup.Status.Severity != "warning" {
		t.Fatalf("Startup.Status.Severity = %q, want warning", cfg.Startup.Status.Severity)
	}
	if len(cfg.Startup.Attachments) != 0 {
		t.Fatalf("Startup.Attachments = %+v, want none", cfg.Startup.Attachments)
	}
}

func TestApplyHandoffStartupCleanResultIsSilent(t *testing.T) {
	cfg := badger.DefaultConfig()
	cfg.Root = t.TempDir()
	applyHandoffStartupWithBuilder(&cfg, "body-only continuation", func(string, reviewtask.Options) (startup.Context, error) {
		return startup.Context{}, nil
	})

	if cfg.Startup.Status.Severity != "success" {
		t.Fatalf("Startup.Status.Severity = %q, want success", cfg.Startup.Status.Severity)
	}
	if len(cfg.Startup.Attachments) != 0 {
		t.Fatalf("Startup.Attachments = %+v, want none", cfg.Startup.Attachments)
	}
}

func TestApplyHandoffStartupNonGitResultIsSilent(t *testing.T) {
	cfg := badger.DefaultConfig()
	cfg.Root = t.TempDir()
	applyHandoffStartup(&cfg, "continue outside Git")

	if cfg.Startup.Status.Severity != "success" {
		t.Fatalf("Startup.Status.Severity = %q, want success", cfg.Startup.Status.Severity)
	}
	if len(cfg.Startup.Attachments) != 0 {
		t.Fatalf("Startup.Attachments = %+v, want none for non-Git directory", cfg.Startup.Attachments)
	}
}

func newGitRepo(t *testing.T) string {
	t.Helper()
	testutil.RequireIntegration(t)

	dir := t.TempDir()
	runGitCmd(t, dir, "init")
	runGitCmd(t, dir, "checkout", "-b", "main")
	runGitCmd(t, dir, "config", "user.name", "Badger Test")
	runGitCmd(t, dir, "config", "user.email", "badger@example.com")
	writeFile(t, dir, "app.go", "package main\n\nfunc main() {\n\tprintln(\"base\")\n}\n")
	runGitCmd(t, dir, "add", "app.go")
	runGitCmd(t, dir, "commit", "-m", "initial commit")
	return dir
}

func writeFile(t *testing.T, dir, path, contents string) {
	t.Helper()

	fullPath := filepath.Join(dir, path)
	if err := os.WriteFile(fullPath, []byte(contents), 0o644); err != nil {
		t.Fatalf("WriteFile(%s) error = %v", fullPath, err)
	}
}

func runGitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	testutil.RequireIntegration(t)

	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Badger Test",
		"GIT_AUTHOR_EMAIL=badger@example.com",
		"GIT_COMMITTER_NAME=Badger Test",
		"GIT_COMMITTER_EMAIL=badger@example.com",
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(output))
	}
	return string(output)
}

func TestPrintVersion(t *testing.T) {
	var out bytes.Buffer

	printVersion(&out)

	if got, want := out.String(), "badger "+version.Version+"\n"; got != want {
		t.Fatalf("printVersion() = %q, want %q", got, want)
	}
}

func TestPrintUsageIncludesPublicEntrypoints(t *testing.T) {
	out := captureStdout(t, func() {
		printUsage()
	})

	for _, want := range []string{
		"badger badge",
		"badger continue",
		"badger skills install",
		"badger map [path]",
		"Codebase Map:",
		"badger diagnose",
		"diagnose    Print environment information for troubleshooting and bug reports.",
		"~/.agents/skills/",
		"Launch the TUI with /badge preloaded",
		"Interactive focuses:",
		"design      Explore or design changes (default).",
		"review      Review Git changes with optional supporting context.",
		"continue    Consume .badger-handoff or select a local agent session.",
		"badger continue --agent codex [--session <session-id>]",
		"badger continue --agent claude [--session <session-id>]",
		"badger review [--staged | --branch <ref> | --commit <sha>]",
		"[extra guidance]",
		"badger api <command> --help",
		"Stable API:",
		"badger api topology --root <project>",
		"badger api prompt --root <project> --focus <code|design>",
		"badger api extract --root <project> [--focus <code|design>]",
		"badger api review-context --root <repository>",
		"[--mode <default|staged|branch|commit>]",
		"badger api review-continuation --root <repository>",
		"API commands are non-interactive and write usable prompt text to stdout.",
		"Run badger api --help or add --help to a command for complete options.",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("printUsage output missing %q:\n%s", want, out)
		}
	}
	for _, hidden := range []string{
		"--headless",
		"Dev flags",
		"api scan",
		"api goal",
		"api extraction",
		"api write-plan",
		"preloads an editable review prompt",
		"`badger review`",
	} {
		if strings.Contains(out, hidden) {
			t.Fatalf("printUsage output exposed certification-only operation %q:\n%s", hidden, out)
		}
	}
}

func TestDispatchEarlyDiagnoseHelp(t *testing.T) {
	for _, help := range []string{"--help", "-h"} {
		var stdout, stderr bytes.Buffer
		handled, err := dispatchEarlyCommand([]string{"diagnose", help}, &stdout, &stderr)
		if err != nil {
			t.Fatalf("dispatchEarlyCommand(diagnose %s) error = %v", help, err)
		}
		if !handled {
			t.Fatalf("dispatchEarlyCommand(diagnose %s) handled = false", help)
		}
		for _, want := range []string{"badger diagnose", "does not analyze project files", "network requests"} {
			if !strings.Contains(stdout.String(), want) {
				t.Fatalf("help output missing %q:\n%s", want, stdout.String())
			}
		}
		if stderr.Len() != 0 {
			t.Fatalf("stderr = %q, want empty", stderr.String())
		}
	}
}

func TestDispatchEarlyDiagnoseRejectsArguments(t *testing.T) {
	handled, err := dispatchEarlyCommand([]string{"diagnose", "--root", "."}, io.Discard, io.Discard)
	if !handled || err == nil || !strings.Contains(err.Error(), "does not accept arguments") {
		t.Fatalf("handled = %v, error = %v", handled, err)
	}
}

func TestDiagnoseIsNotAPIOperation(t *testing.T) {
	_, err := parseAPIConfig([]string{"diagnose"})
	if err == nil || err.Error() != "unknown api operation: diagnose" {
		t.Fatalf("parseAPIConfig(diagnose) error = %v", err)
	}
}

func TestApplyBadgeStartupInteractive(t *testing.T) {
	originalTerminalInteractive := terminalInteractiveFunc
	terminalInteractiveFunc = func() bool { return true }
	defer func() { terminalInteractiveFunc = originalTerminalInteractive }()

	cfg := badger.DefaultConfig()
	if err := applyBadgeStartup(&cfg); err != nil {
		t.Fatalf("applyBadgeStartup() error = %v", err)
	}
	if !cfg.SkipOnboarding {
		t.Fatal("SkipOnboarding = false, want true")
	}
	if cfg.Startup.Goal != badgeStartupGoal {
		t.Fatalf("Startup.Goal = %q, want %q", cfg.Startup.Goal, badgeStartupGoal)
	}
	if cfg.Startup.Status.Text != "" {
		t.Fatalf("Startup.Status.Text = %q, want empty", cfg.Startup.Status.Text)
	}
}

func TestApplyBadgeStartupRejectsNonInteractive(t *testing.T) {
	originalTerminalInteractive := terminalInteractiveFunc
	terminalInteractiveFunc = func() bool { return false }
	defer func() { terminalInteractiveFunc = originalTerminalInteractive }()

	cfg := badger.DefaultConfig()
	if err := applyBadgeStartup(&cfg); err == nil {
		t.Fatal("applyBadgeStartup() error = nil, want interactive-terminal rejection")
	}
}

func TestLoadConfigRejectsReviewHeadless(t *testing.T) {
	cfg := loadConfig([]string{"review", "--headless"})
	if cfg.parseErr == nil || cfg.parseErr.Error() != "unknown flag: --headless" {
		t.Fatalf("parseErr = %v, want unsupported --headless flag", cfg.parseErr)
	}
}

func TestLoadConfigRejectsRetiredAutomationFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--step", "topology"},
		{"--input", "commands.txt"},
		{"--truncate-topology"},
	} {
		cfg := loadConfig(args)
		if cfg.parseErr == nil || !strings.Contains(cfg.parseErr.Error(), "unknown flag") {
			t.Fatalf("loadConfig(%v) parseErr = %v, want unknown flag", args, cfg.parseErr)
		}
	}
}

func TestParseAPIConfig(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		want    apiConfig
		wantErr string
	}{
		{
			name: "scan with root",
			args: []string{"scan", "--root", "/project"},
			want: apiConfig{operation: "scan", root: "/project"},
		},
		{
			name: "goal with input equals syntax",
			args: []string{"goal", "--root=/project", "--input=goal.txt"},
			want: apiConfig{operation: "goal", root: "/project", inputPath: "goal.txt"},
		},
		{
			name: "topology",
			args: []string{"topology", "--root", "/project"},
			want: apiConfig{operation: "topology", root: "/project"},
		},
		{
			name: "design prompt",
			args: []string{"prompt", "--focus=design", "--root", "/project", "--input", "goal.txt"},
			want: apiConfig{operation: "prompt", root: "/project", inputPath: "goal.txt", focus: protocol.FocusDesign},
		},
		{
			name: "design extract",
			args: []string{"extract", "--root", "/project", "--focus", "design", "--input", "selectors.txt", "--goal-file", "goal.txt"},
			want: apiConfig{operation: "extract", root: "/project", inputPath: "selectors.txt", goalFilePath: "goal.txt", focus: protocol.FocusDesign},
		},
		{
			name: "default review context",
			args: []string{"review-context", "--root", "/project", "--input", "guidance.txt", "--paths-file", "paths.json", "--max-payload-bytes", "500000", "--max-file-bytes=64000"},
			want: apiConfig{operation: "review-context", root: "/project", inputPath: "guidance.txt", reviewMode: "default", pathsFilePath: "paths.json", maxReviewPayloadBytes: 500000, maxReviewFileBytes: 64000},
		},
		{
			name: "topology-aware review context",
			args: []string{"review-context", "--root", "/project", "--include-topology"},
			want: apiConfig{operation: "review-context", root: "/project", reviewMode: "default", includeReviewTopology: true},
		},
		{
			name: "branch review context",
			args: []string{"review-context", "--root=/project", "--mode", "branch", "--ref=main"},
			want: apiConfig{operation: "review-context", root: "/project", reviewMode: "branch", reviewRef: "main"},
		},
		{
			name: "review continuation",
			args: []string{"review-continuation", "--root", "/project", "--input", "selectors.txt", "--max-payload-bytes", "500000"},
			want: apiConfig{operation: "review-continuation", root: "/project", inputPath: "selectors.txt", maxReviewPayloadBytes: 500000},
		},
		{
			name:    "missing operation",
			wantErr: "api operation is required",
		},
		{
			name:    "missing root",
			args:    []string{"scan"},
			wantErr: "api scan requires --root <project>",
		},
		{
			name:    "unknown operation",
			args:    []string{"unknown"},
			wantErr: "unknown api operation: unknown",
		},
		{
			name:    "missing input",
			args:    []string{"write-plan", "--root", "/project"},
			wantErr: "api write-plan requires --input <file>",
		},
		{
			name:    "scan rejects input",
			args:    []string{"scan", "--root", "/project", "--input", "ignored.txt"},
			wantErr: "api scan does not accept --input",
		},
		{
			name:    "prompt requires focus",
			args:    []string{"prompt", "--root", "/project", "--input", "goal.txt"},
			wantErr: "api prompt requires --focus <code|design>",
		},
		{
			name:    "prompt rejects unsupported focus",
			args:    []string{"prompt", "--root", "/project", "--input", "goal.txt", "--focus", "review"},
			wantErr: `api prompt supports --focus <code|design>; got "review"`,
		},
		{
			name:    "topology rejects focus",
			args:    []string{"topology", "--root", "/project", "--focus", "design"},
			wantErr: "api topology does not accept --focus",
		},
		{
			name:    "extract requires goal file",
			args:    []string{"extract", "--root", "/project", "--input", "selectors.txt"},
			wantErr: "api extract requires --goal-file <file>",
		},
		{
			name:    "extract rejects unsupported focus",
			args:    []string{"extract", "--root", "/project", "--input", "selectors.txt", "--goal-file", "goal.txt", "--focus", "review"},
			wantErr: `api extract supports --focus <code|design>; got "review"`,
		},
		{
			name:    "prompt rejects goal file",
			args:    []string{"prompt", "--root", "/project", "--input", "goal.txt", "--focus", "code", "--goal-file", "other.txt"},
			wantErr: "api prompt does not accept --goal-file",
		},
		{name: "review invalid mode", args: []string{"review-context", "--root", "/project", "--mode", "other"}, wantErr: `api review-context supports --mode <default|staged|branch|commit>; got "other"`},
		{name: "review branch requires ref", args: []string{"review-context", "--root", "/project", "--mode", "branch"}, wantErr: "api review-context mode branch requires --ref <revision>"},
		{name: "review selected staged rejected", args: []string{"review-context", "--root", "/project", "--mode", "staged", "--paths-file", "paths.json"}, wantErr: "api review-context mode staged does not accept --paths-file"},
		{name: "review invalid byte limit", args: []string{"review-context", "--root", "/project", "--max-file-bytes", "0"}, wantErr: "api --max-file-bytes requires a positive integer"},
		{name: "continuation missing input", args: []string{"review-continuation", "--root", "/project"}, wantErr: "api review-continuation requires --input <file>"},
		{name: "continuation rejects mode", args: []string{"review-continuation", "--root", "/project", "--input", "selectors.txt", "--mode", "default"}, wantErr: "api review-continuation accepts only --root, --input, --max-payload-bytes, and --max-file-bytes"},
		{name: "continuation rejects topology", args: []string{"review-continuation", "--root", "/project", "--input", "selectors.txt", "--include-topology"}, wantErr: "api review-continuation accepts only --root, --input, --max-payload-bytes, and --max-file-bytes"},
		{name: "scan rejects review topology", args: []string{"scan", "--root", "/project", "--include-topology"}, wantErr: "api scan does not accept review-context options"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseAPIConfig(tt.args)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("parseAPIConfig() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseAPIConfig() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("parseAPIConfig() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestRunAPIHelp(t *testing.T) {
	missingRoot := filepath.Join(t.TempDir(), "does-not-exist")
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "api long help",
			args: []string{"--help"},
			want: []string{"Usage:", "Stable operations:", "topology", "prompt", "extract", "stdout", "stderr", "non-interactive", "read-only", "Examples:"},
		},
		{
			name: "api short help",
			args: []string{"-h"},
			want: []string{"Usage:", "badger api topology --root <project>"},
		},
		{
			name: "topology long help",
			args: []string{"topology", "--help"},
			want: []string{"Purpose:", "Required arguments:", "Optional arguments:", "--root <project>", "badger api topology --root .", "stdout", "stderr", "clipboard", "browser", "Failures:"},
		},
		{
			name: "topology short help bypasses root validation and scan",
			args: []string{"topology", "--root", missingRoot, "-h"},
			want: []string{"Usage:", "badger api topology --root <project>"},
		},
		{
			name: "prompt help",
			args: []string{"prompt", "--help"},
			want: []string{"--focus <code|design>", "--input <goal-file>", "first-stage", "Example:", "Failures:"},
		},
		{
			name: "extract help",
			args: []string{"extract", "-h"},
			want: []string{"--input <selector-file>", "--goal-file <goal-file>", "[--focus <code|design>]", "second-stage", "Example:", "Failures:"},
		},
		{
			name: "review context help",
			args: []string{"review-context", "--help"},
			want: []string{"--mode <default|staged|branch|commit>", "--paths-file <paths.json>", "--include-topology", "standalone review request", "Project topology", "stdout", "destination failure", "partial", "read-only"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if err := runAPI(tt.args, &stdout, &stderr); err != nil {
				t.Fatalf("runAPI(%v) error = %v", tt.args, err)
			}
			for _, want := range tt.want {
				if !strings.Contains(stdout.String(), want) {
					t.Fatalf("runAPI(%v) help missing %q:\n%s", tt.args, want, stdout.String())
				}
			}
			if stderr.Len() != 0 {
				t.Fatalf("runAPI(%v) stderr = %q, want empty", tt.args, stderr.String())
			}
		})
	}
}

func TestRunAPIGoalUsesInputFile(t *testing.T) {
	root := t.TempDir()
	inputPath := filepath.Join(root, "goal.txt")
	if err := os.WriteFile(inputPath, []byte("inspect this project\n"), 0644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	var output bytes.Buffer
	var diagnostics bytes.Buffer
	if err := runAPI([]string{"goal", "--root", root, "--input", inputPath}, &output, &diagnostics); err != nil {
		t.Fatalf("runAPI() error = %v", err)
	}
	if !strings.Contains(output.String(), "Dev goal: inspect this project") {
		t.Fatalf("runAPI() output = %q, want goal output", output.String())
	}
	if diagnostics.Len() != 0 {
		t.Fatalf("runAPI() diagnostics = %q, want empty", diagnostics.String())
	}
}

func TestReviewExcludeParsingAndStartup(t *testing.T) {
	for _, modeArgs := range [][]string{nil, {"--staged"}, {"--branch", "main"}, {"--commit=abc"}} {
		args := append([]string{"review"}, modeArgs...)
		args = append(args, "--exclude", "*.csv", "--exclude=archive/**", "--exclude", "*.csv", "focus on code")
		app := loadConfig(args)
		if app.parseErr != nil {
			t.Fatal(app.parseErr)
		}
		if strings.Join(app.reviewExcludePatterns, ",") != "*.csv,archive/**,*.csv" || app.reviewExtraFocus != "focus on code" {
			t.Fatalf("config=%+v", app)
		}
		cfg := badger.DefaultConfig()
		err := applyReviewStartupWithBuilder(&cfg, app, func(_ string, opts reviewtask.Options) (startup.Context, error) {
			if strings.Join(opts.ExcludePatterns, ",") != "*.csv,archive/**,*.csv" || opts.Mode != app.reviewMode || opts.Ref != app.reviewRef {
				t.Fatalf("options=%+v", opts)
			}
			return startup.Context{ReviewExcludePatterns: opts.ExcludePatterns}, nil
		})
		if err != nil || len(cfg.Startup.ReviewExcludePatterns) != 3 {
			t.Fatalf("startup=%+v error=%v", cfg.Startup, err)
		}
	}
	for _, args := range [][]string{{"review", "--exclude"}, {"review", "--exclude="}, {"review", "--exclude", "["}, {"code", "--exclude", "*.csv"}, {"--exclude", "*.csv"}} {
		if cfg := loadConfig(args); cfg.parseErr == nil {
			t.Errorf("accepted %v", args)
		}
	}
	if _, err := parseAPIConfig([]string{"review-context", "--root", "/repo", "--exclude", "*.csv"}); err == nil {
		t.Fatal("stable API accepted --exclude")
	}
}

func TestReviewExcludeRejectsOptionAsSeparateValue(t *testing.T) {
	for _, option := range []string{"--staged", "--branch", "--commit", "--exclude", "--", "-h"} {
		cfg := loadConfig([]string{"review", "--exclude", option})
		if cfg.parseErr == nil || !strings.Contains(cfg.parseErr.Error(), "flag needs an argument: --exclude") {
			t.Errorf("--exclude %s: error = %v, want missing argument", option, cfg.parseErr)
		}
	}
	cfg := loadConfig([]string{"review", "--exclude=--staged", "--staged"})
	if cfg.parseErr != nil || cfg.reviewMode != reviewtask.ModeStaged || strings.Join(cfg.reviewExcludePatterns, ",") != "--staged" {
		t.Fatalf("equals-form config = %+v", cfg)
	}
}

func TestReviewExcludeHelp(t *testing.T) {
	text := captureStdout(t, printUsage)
	for _, want := range []string{"[--exclude <pattern>]...", "basenames at any depth", "root-relative", "Ctrl+R retains patterns"} {
		if !strings.Contains(text, want) {
			t.Errorf("help missing %q", want)
		}
	}
}

func TestReviewSelectors(t *testing.T) {
	for _, tc := range []struct {
		arg  string
		mode reviewtask.Mode
		ref  string
	}{
		{"abc1234", reviewtask.ModeCommit, "abc1234"}, {"-7", reviewtask.ModeRange, "HEAD~7..HEAD"}, {"-3", reviewtask.ModeRange, "HEAD~3..HEAD"}, {"main..HEAD", reviewtask.ModeRange, "main..HEAD"},
	} {
		cfg := loadConfig([]string{"review", tc.arg, "Check", "errors", "--exclude", "*.csv"})
		if cfg.parseErr != nil || cfg.reviewMode != tc.mode || cfg.reviewRef != tc.ref || cfg.reviewExtraFocus != "Check errors" {
			t.Fatalf("%s: %+v", tc.arg, cfg)
		}
		for _, flag := range []string{"--staged", "--commit=HEAD", "--branch=main"} {
			if loadConfig([]string{"review", tc.arg, flag}).parseErr == nil {
				t.Errorf("accepted %s with %s", tc.arg, flag)
			}
		}
	}
	for _, arg := range []string{"~7", "-0", "--1", "-7x", "-999999999999999999999", "A..", "..B", "A...B", "A..B..C", "A..-p", "--commit=A..B"} {
		if loadConfig([]string{"review", arg}).parseErr == nil {
			t.Errorf("accepted %s", arg)
		}
	}
}

func TestReviewLiteralGuidance(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"Also...", "check"}, "Also... check"}, {[]string{"../api", "errors"}, "../api errors"},
		{[]string{"--", "abc1234", "--help"}, "abc1234 --help"}, {[]string{"--", "-7"}, "-7"}, {[]string{"--", "A..B"}, "A..B"},
	} {
		cfg := loadConfig(append([]string{"review"}, tc.args...))
		if cfg.parseErr != nil || cfg.reviewMode != reviewtask.ModeDefault || cfg.reviewExtraFocus != tc.want {
			t.Errorf("%v: %+v", tc.args, cfg)
		}
	}
	cfg := loadConfig([]string{"review", "--commit", " HEAD^{/fix bug} ", "--", "-7"})
	if cfg.parseErr != nil || cfg.reviewRef != "HEAD^{/fix bug}" || cfg.reviewExtraFocus != "-7" {
		t.Fatalf("%+v", cfg)
	}
}
