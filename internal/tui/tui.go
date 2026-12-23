package tui

// This file owns the high-level Bubble Tea model, message handling, and
// workflow transitions for the TUI.

import (
	"errors"
	"fmt"
	"github.com/PVRLabs/aibadger/internal/dirpolicy"
	sharedsettings "github.com/PVRLabs/aibadger/internal/settings"
	"os"
	"strings"
	"time"

	"github.com/PVRLabs/aibadger/internal/clipboard"
	"github.com/PVRLabs/aibadger/internal/engine"
	"github.com/PVRLabs/aibadger/internal/externalcontext"
	"github.com/PVRLabs/aibadger/internal/extractor"
	"github.com/PVRLabs/aibadger/internal/protocol"
	"github.com/PVRLabs/aibadger/internal/reviewtask"
	"github.com/PVRLabs/aibadger/internal/startup"
	"github.com/PVRLabs/aibadger/internal/taggedfile"
	"github.com/PVRLabs/aibadger/internal/workflow"
	"github.com/PVRLabs/aibadger/internal/writer"
	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"
)

type state int

const (
	stateHome state = iota
	stateOnboarding
	stateScanning
	stateScanComplete
	stateWaitingForExtractions
	stateContextWarning
	stateContextReady
	stateWaitingForCode
	stateTextResponse
	stateWritePreview
	stateWriting
	stateManualCopy
	stateHelp
	statePromptFileSaving
	statePromptFileReveal
	stateBadge
)

const (
	topologyPromptKind    = workflow.TopologyPromptKind
	codeContextPromptKind = workflow.CodeContextPromptKind
	// Bubble Tea's default renderer wakes at 60 FPS even while the view is
	// unchanged; 10 FPS keeps scan animation responsive without burning idle CPU.
	tuiRendererFPS  = 10
	helpCommand     = "/help"
	reviewCommand   = "/review"
	codeCommand     = "/code"
	designCommand   = "/design"
	followupCommand = "/followup"
	badgeCommand    = "/badge"
)

type Model struct {
	root                 string
	cfg                  Config
	prepareReviewContext func(string, reviewtask.Options) (startup.Context, error)

	state  state
	goal   string
	status tuiMessage
	err    error

	goalInput               textarea.Model
	paste                   textarea.Model
	goalFocus               goalFocusState
	goalAttachmentSelected  int
	goalAttachments         []goalAttachment
	goalInputLastRuneAt     time.Time
	goalInputLastRuneBefore string
	goalPasteBaseline       string
	goalPasteBuffer         string
	goalPasteCapture        bool
	startupGoalLiteral      bool

	eng                     *engine.Engine
	session                 *workflow.Session
	reviewOptions           reviewtask.Options
	reviewMaxPromptBytes    int
	schemaA                 string
	schemaB                 string
	commands                []extractor.Command
	metadata                []protocol.ExtractionMetadata
	pendingSchemaB          string
	pendingMetadata         []protocol.ExtractionMetadata
	pendingExtractedCount   int
	pendingFailedCommands   []string
	pendingSafetyExclusions []string
	updates                 []writer.FileUpdate
	response                string

	onboardingCompletionSaved bool
	settingsWriteAllowed      bool
	settings                  Settings
	startupWarnings           []string

	manualCopyKind string
	manualCopyText string

	promptFileKind        string
	promptFilePath        string
	promptFileDestination promptFileDestination
	promptFileSavingKind  string

	externalRoots       []taggedfile.ExternalRoot
	completion          completionState
	largeProjectPending bool
	scanFrame           int
	width               int
	height              int
}

type scanDoneMsg struct {
	eng *engine.Engine
	err error
}

type tickMsg time.Time

type copyDoneMsg struct {
	kind string
	text string
	err  error
}

type promptFileDestination int

const (
	promptFileDestinationTemp promptFileDestination = iota
	promptFileDestinationDownloads
)

type savePromptDoneMsg struct {
	kind         string
	text         string
	path         string
	destination  promptFileDestination
	canReveal    bool
	clipboardErr error
	err          error
}

type openPromptFileDoneMsg struct {
	kind        string
	path        string
	destination promptFileDestination
	err         error
}

type contextDoneMsg struct {
	schema           string
	metadata         []protocol.ExtractionMetadata
	extractedCount   int
	failedCommands   []string
	safetyExclusions []string
	err              error
}

type writeDoneMsg struct {
	updates []writer.FileUpdate
	errs    []error
}

type goalPasteFlushMsg struct{}

// Run starts the interactive Bubble Tea TUI.
func Run(root string) error {
	return RunWithConfig(root, DefaultConfig())
}

func RunWithConfig(root string, cfg Config) error {
	if err := engine.CheckDisabledAndExit(root, os.Stdout); err != nil {
		return nil
	}
	_, err := tea.NewProgram(NewModel(root, cfg), tea.WithAltScreen(), tea.WithFPS(tuiRendererFPS)).Run()
	return err
}

func NewModel(root string, cfg Config) Model {
	cfg = cfg.withDefaults()
	goalInput := textarea.New()
	goalInput.Placeholder = "Describe the task..."
	goalInput.Prompt = "> "
	goalInput.CharLimit = 0
	goalInput.SetWidth(initialEditorWidth())
	goalInput.SetHeight(goalEditorHeight("", 0, goalInput.Width()))
	goalInput.Focus()

	paste := textarea.New()
	paste.Placeholder = "Paste here..."
	paste.Prompt = "  "
	paste.CharLimit = 0
	paste.SetWidth(initialEditorWidth())
	paste.SetHeight(12)
	paste.Cursor.SetMode(cursor.CursorStatic)
	paste.Blur()

	m := Model{
		root:                   root,
		cfg:                    cfg,
		state:                  stateHome,
		goalInput:              goalInput,
		paste:                  paste,
		goalFocus:              goalFocusEditor,
		goalAttachmentSelected: -1,
		session:                workflow.NewSession(nil, cfg.WhitespaceMode),
		reviewOptions:          reviewtask.Options{Mode: reviewtask.ModeDefault},
		prepareReviewContext:   reviewtask.BuildInteractiveContext,
	}

	suppliedConfig := cfg
	settings, resolvedCfg, showOnboarding, onboardingCompleted, settingsWriteAllowed, settingsWarnings := loadSettingsState(cfg.SettingsPath, cfg)
	cfg = resolvedCfg
	effective, projectWarnings := sharedsettings.OverlayProject(settings, root)
	cfg, _ = resolveSettingsLimits(cfg, effective.Limits)
	if effective.ExcludeGeneratedDirectories != nil || effective.AdditionalExcludedDirectories != nil {
		cfg.DirectoryPolicy = effective.DirectoryPolicy()
	}
	defaultConfig := DefaultConfig().withDefaults()
	if suppliedConfig.MaxTopFilesPerPackage != 0 {
		cfg.MaxTopFilesPerPackage = suppliedConfig.MaxTopFilesPerPackage
	}
	if suppliedConfig.MaxFilesPerDirectory != defaultConfig.MaxFilesPerDirectory {
		cfg.MaxFilesPerDirectory = suppliedConfig.MaxFilesPerDirectory
	}
	if suppliedConfig.MaxContextFileBytes != defaultConfig.MaxContextFileBytes {
		cfg.MaxContextFileBytes = suppliedConfig.MaxContextFileBytes
	}
	if suppliedConfig.MaxTopologyPromptBytes != defaultConfig.MaxTopologyPromptBytes {
		cfg.MaxTopologyPromptBytes = suppliedConfig.MaxTopologyPromptBytes
	}
	if suppliedConfig.MaxPromptTwoBytes != defaultConfig.MaxPromptTwoBytes {
		cfg.MaxPromptTwoBytes = suppliedConfig.MaxPromptTwoBytes
	}
	settingsWarnings = append(settingsWarnings, projectWarnings...)
	m.cfg = cfg
	m.reviewMaxPromptBytes = cfg.MaxTopologyPromptBytes
	m.externalRoots = loadExternalRoots(root, cfg.DirectoryPolicy)
	m.settings = settings
	m.settingsWriteAllowed = settingsWriteAllowed
	m.startupWarnings = settingsWarnings
	if effective.WhitespaceMode != "" {
		cfg.WhitespaceMode = writer.WhitespaceMode(effective.WhitespaceMode)
		m.cfg = cfg
		m.session.WhitespaceMode = cfg.WhitespaceMode
	}
	m.onboardingCompletionSaved = onboardingCompleted
	if m.cfg.Startup.Goal != "" || m.cfg.Startup.Status.Text != "" || len(m.cfg.Startup.Attachments) > 0 {
		m.applyStartupGoal()
	}
	if showOnboarding && !m.cfg.SkipOnboarding && m.cfg.Startup.Goal == "" {
		m.state = stateOnboarding
		m.goalInput.Blur()
	}
	return m
}

func (m *Model) applyStartupGoal() {
	if !m.cfg.Startup.LiteralGoal && strings.TrimSpace(m.cfg.Startup.Goal) == badgeCommand {
		m.state = stateBadge
		m.status = tuiMessage{}
		m.err = nil
		m.setGoalInputValue("")
		m.setGoalAttachments(nil)
		m.resizeGoalEditor()
		m.completion.suppressedKey = ""
		m.goalInput.Blur()
		m.paste.Blur()
		return
	}
	m.state = stateHome
	m.status = startupMessage(m.cfg.Startup.Status.Severity, m.cfg.Startup.Status.Text)
	m.err = nil
	if protocol.NormalizeFocus(m.cfg.Focus) == protocol.FocusReview {
		m.reviewOptions = reviewOptionsFromStartup(m.cfg.Startup)
		m.reviewOptions.DirectoryPolicy = &m.cfg.DirectoryPolicy
		m.reviewOptions.MaxPromptBytes = m.reviewMaxPromptBytes
	}
	m.startupGoalLiteral = m.cfg.Startup.LiteralGoal
	m.setGoalInputValue(m.cfg.Startup.Goal)
	m.setGoalAttachments(startupGoalAttachments(m.cfg.Startup.Attachments))
	m.resizeGoalEditor()
	m.completion.suppressedKey = ""
	m.goalInput.Focus()
	m.paste.Blur()
}

func (m *Model) setGoalAttachments(attachments []goalAttachment) {
	m.goalAttachments = append([]goalAttachment(nil), attachments...)
	m.goalFocus = goalFocusEditor
	if len(m.goalAttachments) == 0 {
		m.goalAttachmentSelected = -1
		return
	}
	if m.goalAttachmentSelected < 0 || m.goalAttachmentSelected >= len(m.goalAttachments) {
		m.goalAttachmentSelected = 0
	}
}

func (m *Model) appendGoalAttachment(attachment goalAttachment) {
	m.goalAttachments = append(m.goalAttachments, attachment)
	if len(m.goalAttachments) == 1 {
		m.goalAttachmentSelected = 0
		return
	}
	if m.goalAttachmentSelected < 0 || m.goalAttachmentSelected >= len(m.goalAttachments) {
		m.goalAttachmentSelected = 0
	}
}

func startupGoalAttachments(attachmentsIn []startup.Attachment) []goalAttachment {
	attachments := make([]goalAttachment, 0, len(attachmentsIn))
	for _, attachment := range attachmentsIn {
		if strings.TrimSpace(attachment.Text) == "" {
			continue
		}
		kind := goalAttachmentType(strings.TrimSpace(attachment.Type))
		source := strings.TrimSpace(attachment.Source)
		var converted goalAttachment
		if kind == goalAttachmentReview {
			converted = newGoalReviewAttachment(source, attachment.Text, attachment.FilesChanged, attachment.Additions, attachment.Deletions, attachment.SensitivePaths)
			converted.ReviewPaths = append([]string(nil), attachment.ReviewPaths...)
		} else if kind == goalAttachmentText {
			converted = newGoalTextAttachment(source, attachment.Text)
		} else {
			converted = newGoalGitDiffAttachmentWithStats(source, attachment.Text, attachment.FilesChanged, attachment.Additions, attachment.Deletions)
		}
		converted.reviewGenerated = attachment.ReviewGenerated
		attachments = append(attachments, converted)
	}
	return attachments
}

func startupMessage(severity, text string) tuiMessage {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "success":
		return successMessage(text)
	case "warning":
		return warningMessage(text)
	case "error":
		return errorMessage(text)
	default:
		return neutralMessage(text)
	}
}

func loadExternalRoots(root string, policies ...dirpolicy.Policy) []taggedfile.ExternalRoot {
	contexts, err := externalcontext.Load(root, policies...)
	if err != nil || len(contexts) == 0 {
		return nil
	}
	roots := make([]taggedfile.ExternalRoot, 0, len(contexts))
	for _, ctx := range contexts {
		ctx := ctx
		roots = append(roots, taggedfile.ExternalRoot{
			Path:    ctx.Path,
			AbsPath: ctx.AbsPath,
			IsOmitted: func(relPath, absPath string) bool {
				return externalcontext.IsOmittedPath(ctx.AbsPath, absPath, relPath)
			},
		})
	}
	return roots
}

func loadSettingsState(settingsPath string, cfg Config) (Settings, Config, bool, bool, bool, []string) {
	if settingsPath == "" {
		return Settings{}, cfg, false, true, false, nil
	}
	settings, err := LoadSettings(settingsPath)
	cfg.DirectoryPolicy = settings.DirectoryPolicy()
	if err != nil {
		if os.IsNotExist(err) {
			return Settings{}, cfg, true, false, true, nil
		}
		var limitsErr limitsDecodeError
		if errors.As(err, &limitsErr) {
			return settings, cfg, !settings.FirstRunOnboardingCompleted, settings.FirstRunOnboardingCompleted, false, []string{settingsLoadWarning(settingsPath, err)}
		}
		return Settings{}, cfg, false, false, false, []string{settingsLoadWarning(settingsPath, err)}
	}
	resolved, warnings := resolveSettingsLimits(cfg, settings.Limits)
	warnings = append(warnings, settings.Warnings...)
	return settings, resolved, !settings.FirstRunOnboardingCompleted, settings.FirstRunOnboardingCompleted, len(settings.Warnings) == 0, warnings
}

func (m Model) refreshTopologyPrompt() (Model, []string) {
	schema, warnings := m.workflowSession().GenerateMapDetailed(m.goal)
	m.schemaA = schema
	return m, warnings
}

func taggedFileWarningMessage(warnings []string) tuiMessage {
	if len(warnings) == 0 {
		return tuiMessage{}
	}
	lines := []string{"Tagged file references produced warnings:"}
	for _, warning := range warnings {
		lines = append(lines, "- "+warning)
	}
	return warningMessage(strings.Join(lines, "\n"))
}

func (m Model) Init() tea.Cmd {
	return textarea.Blink
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.goalInput.SetWidth(clamp(msg.Width-8, 40, 100))
		m.resizeGoalEditor()
		m.paste.SetWidth(clamp(msg.Width-8, 40, 100))
		m.paste.SetHeight(clamp(msg.Height-14, 8, 18))
		return m, tea.ClearScreen
	case tickMsg:
		if m.state != stateScanning {
			return m, nil
		}
		m.scanFrame++
		return m, scanTick()
	case scanDoneMsg:
		if msg.err != nil {
			m.state = stateHome
			m.err = msg.err
			m.status = tuiMessage{}
			m.focusGoalEditor()
			return m, textarea.Blink
		}
		m.eng = msg.eng
		workflow.ConfigureEngine(m.eng, m.engineOptions(0))
		m.session = workflow.NewSession(m.eng, m.cfg.WhitespaceMode)
		m.err = nil
		m.state = stateScanComplete
		m.largeProjectPending = totalFiles(m.eng.Topology) > m.cfg.LargeProjectFileThreshold
		if !m.largeProjectPending {
			var warnings []string
			m, warnings = m.refreshTopologyPrompt()
			if warning := taggedFileWarningMessage(warnings); !warning.empty() {
				m.status = warning
			}
		}
		return m, nil
	case copyDoneMsg:
		if msg.err != nil {
			m.status = warningMessage(fmt.Sprintf("%s clipboard copy failed: %v", msg.kind, msg.err))
			return m, savePromptAfterClipboardFailureCmd(msg.kind, msg.text, msg.err)
		}
		m.status = successMessage(fmt.Sprintf("%s copied to clipboard.", msg.kind))
		return m.advanceAfterCopy(msg.kind, false)
	case savePromptDoneMsg:
		if msg.destination == promptFileDestinationDownloads {
			if m.state != statePromptFileSaving || m.promptFileSavingKind != msg.kind {
				return m, nil
			}
			m.promptFileSavingKind = ""
			if msg.err != nil {
				m.state = promptDeliveryState(msg.kind)
				m.status = errorMessage(fmt.Sprintf("Could not save %s to Downloads: %v", msg.kind, msg.err))
				return m, nil
			}
			return m.handleSavedPrompt(msg)
		}
		if msg.clipboardErr != nil {
			return m.handleClipboardFallbackSave(msg)
		}
		if msg.err != nil {
			m.status = errorMessage(fmt.Sprintf("Could not save %s to temp file: %v", msg.kind, msg.err))
			return m, nil
		}
		if msg.canReveal {
			m.state = statePromptFileReveal
			m.promptFileKind = msg.kind
			m.promptFilePath = msg.path
			m.promptFileDestination = msg.destination
			m.status = successMessage(fmt.Sprintf("Saved %s to temp file:\n\n%s", msg.kind, msg.path))
			return m, nil
		}
		return m.advanceAfterTempFile(msg.kind, msg.path)
	case openPromptFileDoneMsg:
		if msg.err != nil {
			m.status = warningMessage(fmt.Sprintf("Could not open the file manager automatically.\nAttach this file to your AI chat:\n\n%s", msg.path))
		} else {
			m.status = successMessage(fmt.Sprintf("Saved %s to temp file:\n\n%s\n\nAttach this file to your AI chat.", msg.kind, msg.path))
		}
		return m.advanceAfterTempFileWithStatus(msg.kind, msg.path, m.status)
	case contextDoneMsg:
		if msg.err != nil {
			m.pendingSchemaB = ""
			m.pendingMetadata = nil
			m.pendingExtractedCount = 0
			m.pendingFailedCommands = nil
			m.pendingSafetyExclusions = nil
			m.err = msg.err
			m.status = tuiMessage{}
			return m, nil
		}
		if len(msg.failedCommands) > 0 || len(msg.safetyExclusions) > 0 {
			m.pendingSchemaB = msg.schema
			m.pendingMetadata = append([]protocol.ExtractionMetadata(nil), msg.metadata...)
			m.pendingExtractedCount = msg.extractedCount
			m.pendingFailedCommands = append([]string(nil), msg.failedCommands...)
			m.pendingSafetyExclusions = append([]string(nil), msg.safetyExclusions...)
			m.state = stateContextWarning
			m.status = warningMessage("Partial extraction detected. Review the warning below.")
			m.err = nil
			return m, nil
		}
		m.schemaB = msg.schema
		m.metadata = msg.metadata
		m.state = stateContextReady
		m.status = neutralMessage(workflow.ContextReadyStatus())
		m.err = nil
		return m, nil
	case writeDoneMsg:
		m.state = stateHome
		m.goal = ""
		m.schemaA = ""
		m.schemaB = ""
		m.commands = nil
		m.updates = nil
		m.response = ""
		m.setGoalAttachments(nil)
		m.setGoalInputValue("")
		m.resizeGoalEditor()
		m.completion.suppressedKey = ""
		m.focusGoalEditor()
		m.paste.Blur()
		if len(msg.errs) > 0 {
			m.status = errorMessage(fmt.Sprintf("Finished with %d apply error(s).", len(msg.errs)))
		} else {
			writes, deletes := countAppliedKinds(msg.updates)
			switch {
			case writes > 0 && deletes > 0:
				m.status = successMessage(fmt.Sprintf("Applied %d write(s) and %d delete(s). Ready for the next goal.", writes, deletes))
			case deletes > 0:
				m.status = successMessage(fmt.Sprintf("Deleted %d file(s). Ready for the next goal.", deletes))
			default:
				m.status = successMessage(fmt.Sprintf("Wrote %d file(s). Ready for the next goal.", writes))
			}
		}
		return m, textarea.Blink
	case goalPasteFlushMsg:
		if !m.goalPasteCapture {
			return m, nil
		}
		if !m.goalInputLastRuneAt.IsZero() && time.Since(m.goalInputLastRuneAt) < goalPasteFlushDelay {
			return m, nil
		}
		if cmd := m.finishGoalPasteCapture(); cmd != nil {
			return m, cmd
		}
		return m, nil
	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	var cmd tea.Cmd
	switch m.state {
	case stateHome:
		m.goalInput, cmd = m.goalInput.Update(msg)
		m.resizeGoalEditor()
		m.refreshCompletionCandidate()
	case stateWaitingForExtractions, stateWaitingForCode:
		m.paste, cmd = m.paste.Update(msg)
	}
	return m, cmd
}

func (m Model) handleClipboardFallbackSave(msg savePromptDoneMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.state = stateManualCopy
		m.status = errorMessage(fmt.Sprintf(
			"%s clipboard copy failed: %v\nFor instructions on installing a clipboard tool visit %s\nCould not save %s to temp file: %v\nManually copy from the block below.",
			msg.kind,
			msg.clipboardErr,
			clipboard.DocsURL,
			msg.kind,
			msg.err,
		))
		m.manualCopyKind = msg.kind
		m.manualCopyText = msg.text
		return m, nil
	}

	status := warningMessage(fmt.Sprintf(
		"%s clipboard copy failed: %v\nFor instructions on installing a clipboard tool visit %s\nSaved %s to temp file:\n\n%s",
		msg.kind,
		msg.clipboardErr,
		clipboard.DocsURL,
		msg.kind,
		msg.path,
	))
	if msg.canReveal {
		m.state = statePromptFileReveal
		m.promptFileKind = msg.kind
		m.promptFilePath = msg.path
		m.promptFileDestination = promptFileDestinationTemp
		m.status = status
		return m, nil
	}
	return m.advanceAfterTempFileWithStatus(msg.kind, msg.path, warningMessage(fmt.Sprintf(
		"%s\n\nAttach this file to your AI chat, or open it and copy from it manually.",
		status.text,
	)))
}

func (m Model) submitGoal() (tea.Model, tea.Cmd) {
	if finishCmd := m.finishGoalPasteCapture(); finishCmd != nil {
		return m.submitGoal()
	}
	instruction := strings.TrimSpace(m.goalInput.Value())
	literalGoal := m.startupGoalLiteral
	m.startupGoalLiteral = false
	goal := assembleGoalSubmission(instruction, m.goalAttachments)
	if goal == "" {
		if protocol.NormalizeFocus(m.cfg.Focus) != protocol.FocusDesign || instruction != "" || len(m.goalAttachments) != 0 {
			return m, nil
		}
		goal = protocol.DefaultExplorationTask
	}
	if !literalGoal {
		if instruction == m.cfg.ExitCommand {
			return m, tea.Quit
		}
		if instruction == helpCommand {
			m.state = stateHelp
			m.goalInput.Blur()
			m.status = tuiMessage{}
			return m, nil
		}
		if reviewExtraFocus, ok := parseReviewCommand(instruction); ok {
			return m.handleReviewCommand(reviewExtraFocus)
		}
		if instruction == designCommand {
			return m.handleDesignCommand()
		}
		if instruction == codeCommand {
			return m.handleCodeCommand()
		}
		if instruction == followupCommand {
			return m.handleFollowupCommand()
		}
		if instruction == badgeCommand {
			return m.handleBadgeCommand()
		}
	}
	m.goal = goal
	m.status = tuiMessage{}
	m.err = nil
	m.state = stateScanning
	m.scanFrame = 0
	m.goalInput.Blur()
	return m, tea.Batch(scanProjectWithLimitCmd(m.root, m.cfg.MaxFilesPerDirectory, m.cfg.MaxTopFilesPerPackage, m.cfg.DirectoryPolicy), scanTick())
}

func (m Model) handleDesignCommand() (tea.Model, tea.Cmd) {
	m.cfg.Focus = protocol.FocusDesign
	m.status = successMessage("Focus set to Design.")
	m.err = nil
	m.setGoalInputValue("")
	m.setGoalAttachments(nil)
	m.resizeGoalEditor()
	m.completion.suppressedKey = ""
	m.focusGoalEditor()
	return m, textarea.Blink
}

func (m Model) handleCodeCommand() (tea.Model, tea.Cmd) {
	m.cfg.Focus = protocol.FocusCode
	m.status = successMessage("Focus set to Code.")
	m.err = nil
	m.setGoalInputValue("")
	m.setGoalAttachments(nil)
	m.resizeGoalEditor()
	m.completion.suppressedKey = ""
	m.focusGoalEditor()
	return m, textarea.Blink
}

func (m Model) handleFollowupCommand() (tea.Model, tea.Cmd) {
	m.cfg.Focus = protocol.FocusFollowup
	m.status = successMessage("Focus set to Follow-up.")
	m.err = nil
	m.setGoalInputValue(protocol.DefaultFollowupPrompt)
	m.setGoalAttachments(nil)
	m.resizeGoalEditor()
	m.completion.suppressedKey = ""
	m.focusGoalEditor()
	return m, textarea.Blink
}

func (m Model) handleBadgeCommand() (tea.Model, tea.Cmd) {
	m.state = stateBadge
	m.status = tuiMessage{}
	m.err = nil
	m.setGoalInputValue("")
	m.setGoalAttachments(nil)
	m.resizeGoalEditor()
	m.completion.suppressedKey = ""
	m.goalInput.Blur()
	return m, nil
}

func parseReviewCommand(goal string) (string, bool) {
	goal = strings.TrimSpace(goal)
	if goal == reviewCommand {
		return "", true
	}
	if !strings.HasPrefix(goal, reviewCommand+" ") {
		return "", false
	}
	return strings.TrimSpace(strings.TrimPrefix(goal, reviewCommand)), true
}

func (m Model) handleReviewCommand(extraFocus string) (tea.Model, tea.Cmd) {
	prepare := m.prepareReviewContext
	if prepare == nil {
		prepare = reviewtask.BuildInteractiveContext
	}
	mode, ref := reviewtask.ModeDefault, ""
	if words := strings.Fields(extraFocus); len(words) > 0 {
		var err error
		mode, ref, err = reviewtask.ParseSelector(words[0])
		if err != nil {
			m.status = errorMessage(err.Error())
			m.focusGoalEditor()
			return m, textarea.Blink
		}
		if mode != reviewtask.ModeDefault {
			extraFocus = strings.TrimSpace(strings.TrimPrefix(extraFocus, words[0]))
			words = words[1:]
		}
		if len(words) > 0 && words[0] == "--" {
			extraFocus = strings.TrimSpace(strings.TrimPrefix(extraFocus, "--"))
		}
	}
	opts := reviewtask.Options{
		Mode: mode, Ref: ref,
		ExtraFocus:     extraFocus,
		MaxPromptBytes: m.reviewMaxPromptBytes,
	}
	opts.DirectoryPolicy = &m.cfg.DirectoryPolicy
	opts.MaxTopFilesPerPackage = m.cfg.MaxTopFilesPerPackage
	opts.MaxFilesPerDirectory = m.cfg.MaxFilesPerDirectory
	ctx, err := prepare(m.root, opts)
	if err != nil {
		m.status = errorMessage(fmt.Sprintf("Unable to prepare review prompt: %v", err))
		m.err = nil
		m.focusGoalEditor()
		return m, textarea.Blink
	}

	m.cfg.Focus = protocol.FocusReview
	m.reviewOptions = opts
	m.state = stateHome
	m.goal = ""
	m.err = nil
	m.completion.suppressedKey = ""
	m.setGoalInputValue(ctx.Goal)
	m.setGoalAttachments(startupGoalAttachments(ctx.Attachments))
	markReviewGeneratedAttachments(m.goalAttachments)
	m.resizeGoalEditor()
	m.focusGoalEditor()
	m.paste.Blur()

	m.status = startupMessage(ctx.Status.Severity, ctx.Status.Text)

	return m, textarea.Blink
}

func reviewOptionsFromStartup(ctx startup.Context) reviewtask.Options {
	mode := reviewtask.ModeDefault
	switch strings.ToLower(strings.TrimSpace(ctx.ReviewMode)) {
	case reviewtask.ModeStaged.String():
		mode = reviewtask.ModeStaged
	case reviewtask.ModeBranch.String():
		mode = reviewtask.ModeBranch
	case reviewtask.ModeCommit.String():
		mode = reviewtask.ModeCommit
	case reviewtask.ModeRange.String():
		mode = reviewtask.ModeRange
	}
	return reviewtask.Options{
		Mode:            mode,
		Ref:             strings.TrimSpace(ctx.ReviewRef),
		ExtraFocus:      ctx.ReviewExtraFocus,
		SelectedPaths:   append([]string(nil), ctx.ReviewSelectedPaths...),
		ExcludePatterns: append([]string(nil), ctx.ReviewExcludePatterns...),
	}
}

func (m Model) handleReviewRefresh() (tea.Model, tea.Cmd) {
	prepare := m.prepareReviewContext
	if prepare == nil {
		prepare = reviewtask.BuildInteractiveContext
	}
	opts := m.reviewOptions
	opts.MaxPromptBytes = m.reviewMaxPromptBytes
	opts.DirectoryPolicy = &m.cfg.DirectoryPolicy
	opts.MaxTopFilesPerPackage = m.cfg.MaxTopFilesPerPackage
	opts.MaxFilesPerDirectory = m.cfg.MaxFilesPerDirectory
	ctx, err := prepare(m.root, opts)
	if err != nil {
		m.status = errorMessage(fmt.Sprintf("Unable to refresh review context: %v", err))
		m.err = nil
		return m, textarea.Blink
	}

	refreshed := startupGoalAttachments(ctx.Attachments)
	markReviewGeneratedAttachments(refreshed)
	m.goalAttachments = replaceReviewGeneratedAttachments(m.goalAttachments, refreshed)
	if len(m.goalAttachments) == 0 && m.goalFocus == goalFocusAttachments {
		m.focusGoalEditor()
	}
	if m.goalAttachmentSelected >= len(m.goalAttachments) {
		m.goalAttachmentSelected = len(m.goalAttachments) - 1
	}
	m.status = successMessage("Review context refreshed from the current Git state. Existing review instructions were preserved.")
	if opts.Mode == reviewtask.ModeRange || opts.Mode == reviewtask.ModeCommit {
		m.status = startupMessage(ctx.Status.Severity, ctx.Status.Text)
	}
	if strings.EqualFold(strings.TrimSpace(ctx.Status.Severity), "warning") {
		m.status = warningMessage("Review context refreshed. " + strings.TrimSpace(ctx.Status.Text))
	}
	m.err = nil
	return m, textarea.Blink
}

func (m Model) advanceAfterCopy(kind string, manual bool) (tea.Model, tea.Cmd) {
	m.manualCopyKind = ""
	m.manualCopyText = ""
	promptTwoKind := codeContextPromptKind
	switch {
	case kind == topologyPromptKind:
		if protocol.NormalizeFocus(m.cfg.Focus) == protocol.FocusReview {
			if manual {
				m.status = neutralMessage("Prompt 1: Topology shown for manual copy. Paste it into any AI chat. " + reviewPromptOneNextStep)
			} else {
				m.status = successMessage("Prompt 1: Topology copied. Paste it into any AI chat. " + reviewPromptOneNextStep)
			}
		} else if manual {
			m.status = neutralMessage("Prompt 1: Topology shown for manual copy. Paste it into any LLM chat interface, then paste extraction commands.")
		} else {
			m.status = successMessage("Prompt 1: Topology copied. Paste it into any LLM chat interface, then paste extraction commands.")
		}
		m.state = stateWaitingForExtractions
		m.resetPaste(pasteSpecForState(m.state, m.cfg.Focus).placeholder)
	case kind == codeContextPromptKind || kind == promptTwoKind:
		m.markOnboardingCompleted()
		m.state = stateWaitingForCode
		m.resetPaste(pasteSpecForState(m.state, m.cfg.Focus).placeholder)
		statusText := fmt.Sprintf("%s copied.", promptTwoKind)
		if protocol.NormalizeFocus(m.cfg.Focus) == protocol.FocusCode {
			statusText += " Next: paste the final AI response."
		}
		if manual {
			m.status = neutralMessage(statusText)
		} else {
			m.status = successMessage(statusText)
		}
	}
	return m, nil
}

func (m Model) advanceAfterTempFile(kind, path string) (tea.Model, tea.Cmd) {
	return m.advanceAfterTempFileWithStatus(kind, path, successMessage(fmt.Sprintf("Saved %s to temp file:\n\n%s\n\nAttach this file to your AI chat, or open it and copy from it manually.", kind, path)))
}

func (m Model) advanceAfterTempFileWithStatus(kind, path string, status tuiMessage) (tea.Model, tea.Cmd) {
	return m.advanceAfterSavedFileWithStatus(kind, path, promptFileDestinationTemp, status)
}

func (m Model) handleSavedPrompt(msg savePromptDoneMsg) (tea.Model, tea.Cmd) {
	if msg.destination == promptFileDestinationDownloads {
		return m.advanceAfterSavedFile(msg.kind, msg.path, msg.destination)
	}
	if msg.canReveal {
		m.state = statePromptFileReveal
		m.promptFileKind = msg.kind
		m.promptFilePath = msg.path
		m.promptFileDestination = msg.destination
		m.status = savedPromptStatus(msg.kind, msg.path, msg.destination)
		return m, nil
	}
	return m.advanceAfterSavedFile(msg.kind, msg.path, msg.destination)
}

func savedPromptStatus(kind, path string, destination promptFileDestination) tuiMessage {
	if destination == promptFileDestinationDownloads {
		return successMessage(fmt.Sprintf("Saved %s to Downloads:\n\n%s", kind, path))
	}
	return successMessage(fmt.Sprintf("Saved %s to temp file:\n\n%s", kind, path))
}

func (m Model) advanceAfterSavedFile(kind, path string, destination promptFileDestination) (tea.Model, tea.Cmd) {
	if destination == promptFileDestinationDownloads {
		return m.advanceAfterSavedFileWithStatus(kind, path, destination, successMessage(fmt.Sprintf("Saved %s to Downloads:\n\n%s\n\nUpload this file to your AI chat.", kind, path)))
	}
	return m.advanceAfterSavedFileWithStatus(kind, path, destination, successMessage(fmt.Sprintf("Saved %s to temp file:\n\n%s\n\nAttach this file to your AI chat, or open it and copy from it manually.", kind, path)))
}

func (m Model) advanceAfterSavedFileWithStatus(kind, path string, destination promptFileDestination, status tuiMessage) (tea.Model, tea.Cmd) {
	m.manualCopyKind = ""
	m.manualCopyText = ""
	m.promptFileKind = ""
	m.promptFilePath = ""
	m.promptFileDestination = promptFileDestinationTemp
	m.promptFileSavingKind = ""
	m.status = status
	promptTwoKind := codeContextPromptKind
	switch {
	case kind == topologyPromptKind:
		if protocol.NormalizeFocus(m.cfg.Focus) == protocol.FocusReview {
			m.status.text = strings.TrimSpace(m.status.text) + "\n\n" + reviewPromptOneNextStep
		}
		m.state = stateWaitingForExtractions
		m.resetPaste(pasteSpecForState(m.state, m.cfg.Focus).placeholder)
	case kind == codeContextPromptKind || kind == promptTwoKind:
		m.markOnboardingCompleted()
		m.state = stateWaitingForCode
		m.resetPaste(pasteSpecForState(m.state, m.cfg.Focus).placeholder)
	}
	return m, nil
}

const reviewPromptOneNextStep = "If the AI requests additional context, paste only its FILE:, PREFIX:, or NEAR: selectors here. Final findings require no continuation."

func promptDeliveryState(kind string) state {
	if kind == topologyPromptKind {
		return stateScanComplete
	}
	return stateContextReady
}

func (m Model) cancelPromptDelivery(kind string) (tea.Model, tea.Cmd) {
	promptTwoKind := codeContextPromptKind
	switch {
	case kind == topologyPromptKind:
		m.status = neutralMessage("Prompt 1: Topology was not copied.")
		m.state = stateWaitingForExtractions
		m.resetPaste(pasteSpecForState(m.state, m.cfg.Focus).placeholder)
	case kind == codeContextPromptKind || kind == promptTwoKind:
		m.status = neutralMessage(fmt.Sprintf("%s was not copied.", promptTwoKind))
		m.state = stateWaitingForCode
		m.resetPaste(pasteSpecForState(m.state, m.cfg.Focus).placeholder)
	}
	return m, nil
}

func (m Model) submitExtractions() (tea.Model, tea.Cmd) {
	input := strings.TrimSpace(m.paste.Value())
	session := m.workflowSession()
	if protocol.NormalizeFocus(m.cfg.Focus) == protocol.FocusReview {
		result := session.ParseStrictExtractionInputDetailed(input)
		if len(result.Failures) > 0 || result.Empty {
			m.status = tuiMessage{}
			if len(result.Failures) > 0 && result.Count > 0 {
				m.err = fmt.Errorf("Review continuation mixes selectors with findings or invalid text.")
			} else {
				m.err = fmt.Errorf("No review selectors found. Final findings require no continuation.")
			}
			return m, nil
		}
		m.commands = result.Commands
		m.status = successMessage(fmt.Sprintf("Parsed %d review selector(s).", result.Count))
		m.err = nil
		return m, reviewContinuationCmd(session, m.commands)
	}
	result := session.ParseExtractionInput(input)
	m.commands = result.Commands
	if result.Empty {
		m.status = tuiMessage{}
		m.err = fmt.Errorf("No extraction commands found. Paste FILE/PREFIX/NEAR commands and press Enter.")
		return m, nil
	}
	m.status = successMessage(fmt.Sprintf("Parsed %d extraction command(s).", result.Count))
	m.err = nil
	return m, contextCmd(session, m.goal, m.commands)
}

func (m Model) acceptPartialExtractionWarning() (tea.Model, tea.Cmd) {
	m.schemaB = m.pendingSchemaB
	m.metadata = append([]protocol.ExtractionMetadata(nil), m.pendingMetadata...)
	m.pendingSchemaB = ""
	m.pendingMetadata = nil
	m.pendingExtractedCount = 0
	m.pendingFailedCommands = nil
	m.pendingSafetyExclusions = nil
	m.state = stateContextReady
	m.status = warningMessage("Proceeding with available context after extraction warnings.")
	m.err = nil
	return m, nil
}

func (m Model) rejectPartialExtractionWarning() (tea.Model, tea.Cmd) {
	m.pendingSchemaB = ""
	m.pendingMetadata = nil
	m.pendingExtractedCount = 0
	m.pendingFailedCommands = nil
	m.pendingSafetyExclusions = nil
	m.schemaB = ""
	m.metadata = nil
	m.state = stateWaitingForExtractions
	m.status = neutralMessage("Returned to extraction input. Adjust the file requests and try again.")
	m.err = nil
	m.paste.Focus()
	m.goalInput.Blur()
	return m, nil
}

func (m Model) submitFinalResponse() (tea.Model, tea.Cmd) {
	input := strings.TrimSpace(m.paste.Value())
	final := m.workflowSession().ParseFinalResponse(input)
	m.updates = final.Parse.Updates
	m.response = final.Parse.Text
	if final.HasErrors {
		m.state = stateWaitingForCode
		m.status = tuiMessage{}
		m.err = errors.Join(final.Parse.Errors...)
		return m, nil
	}
	if !final.HasUpdates {
		m.state = stateTextResponse
		m.status = tuiMessage{}
		m.paste.Blur()
		return m, nil
	}
	m.state = stateWritePreview
	if final.HasNotes {
		m.status = successMessage(fmt.Sprintf("Parsed %d file operation(s). AI also included notes.", len(m.updates)))
	} else {
		m.status = successMessage(fmt.Sprintf("Parsed %d file operation(s).", len(m.updates)))
	}
	return m, nil
}

func (m Model) submitPasteState() (tea.Model, tea.Cmd) {
	switch m.state {
	case stateWaitingForExtractions:
		return m.submitExtractions()
	case stateWaitingForCode:
		return m.submitFinalResponse()
	default:
		return m, nil
	}
}

func (m Model) returnHome(status tuiMessage) (tea.Model, tea.Cmd) {
	m.state = stateHome
	m.status = status
	m.err = nil
	m.goal = ""
	m.schemaA = ""
	m.schemaB = ""
	m.commands = nil
	m.pendingSchemaB = ""
	m.pendingMetadata = nil
	m.pendingExtractedCount = 0
	m.pendingFailedCommands = nil
	m.pendingSafetyExclusions = nil
	m.updates = nil
	m.response = ""
	m.setGoalInputValue("")
	m.resizeGoalEditor()
	m.completion.suppressedKey = ""
	m.focusGoalEditor()
	m.paste.Blur()
	return m, textarea.Blink
}

func (m *Model) resizeGoalEditor() {
	height := goalEditorHeight(m.goalInput.Value(), m.height, m.goalInput.Width())
	if m.goalInput.Height() == height {
		return
	}
	m.goalInput.SetHeight(height)
}

func initialEditorWidth() int {
	if width, _, err := term.GetSize(os.Stdout.Fd()); err == nil && width > 0 {
		return clamp(width-8, 40, 100)
	}
	return 76
}

func (m *Model) resetPaste(placeholder string) {
	m.paste.SetValue("")
	m.paste.Placeholder = placeholder
	m.paste.Focus()
	m.goalInput.Blur()
}

func (m *Model) markOnboardingCompleted() {
	if m.cfg.SettingsPath == "" || m.onboardingCompletionSaved || !m.settingsWriteAllowed {
		return
	}
	m.settings.FirstRunOnboardingCompleted = true
	_ = SaveSettings(m.cfg.SettingsPath, m.settings)
	m.onboardingCompletionSaved = true
}
