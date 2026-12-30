# Changelog

Notable user-facing changes to Badger are documented here.

## Unreleased

## [v0.9.4] - 2026-12-30

### Codebase Map

- Added a Topology tab to standalone reports, with searchable package cards,
  language filters, file summaries, and project metadata.

## [v0.9.3] - 2026-12-23

- Added positional commit and cumulative range selection for reviews in the CLI
  and TUI.
- Added changed paths to review attachment previews.
- Reduced memory allocations when preparing review prompts and importing sessions.
- Added a guide to reviewing changes with free web chat tools.

## [v0.9.2] - 2026-12-13

- Improved project topology ordering and exclusion matching for more consistent
  code maps.

## [v0.9.1] - 2026-11-23

- Updated release builds to Go 1.27.4 for runtime, compiler, and security
  fixes. Building from source now requires Go 1.27.4 or newer.

## [v0.9.0] - 2026-11-13

### Project settings and discovery

- Added project-level `.badger/settings.json` settings that override user settings,
  making it possible to share configuration across a repository. Supported
  settings also apply to headless and API topology operations.
- Added settings to control generated-directory exclusions and exclude additional
  directory names from automatic discovery across Badger workflows.
- Added `limits.max_top_files_per_package` to control how many representative
  files appear in package topology.

### Project topology

- Added a modules section to topology for projects with multiple detected modules.
- Improved discovery of supplemental HTML files in mixed-language projects.

### Reliability and review

- Reduced Git staging and commit noise in review findings.

## [v0.8.3] - 2026-10-28

### Codebase Map

- Added repeatable `--exclude` patterns to omit files and directory trees from
  maps. Reports with exclusions include a copyable regeneration command;
  `--no-repro-command` omits exclusion metadata and its controls from the HTML.
- Expanded file recognition to Astro, Blade, Jinja, Twig, GraphQL, PowerShell,
  Windows batch scripts, CMake, Dockerfile, Makefile, and Justfile.

### Review exclusions

- Aligned map and review exclusions so matching a directory excludes its
  descendants. Both commands support `*` and whole-component `**`; review
  patterns using `?`, brackets, or backslashes are now rejected. Use `/` as
  the path separator on every platform.

### File extraction

- Improved compatibility with ChatGPT `FILE:` responses containing
  Markdown-escaped underscores, while preserving existing literal filenames.

## [v0.8.2] - 2026-10-26

### Windows reliability

- Fixed Unicode clipboard copying and revealing prompt files in Explorer.
- Fixed diagnosis of npm and other batch launchers, with more time for npm's
  cold startup.
- Made installer executable replacement recoverable when replacement fails,
  and suppressed PowerShell download progress noise.

### File extraction

- Fixed `FILE:` selectors ending in a Markdown line-break backslash so copied
  AI responses resolve the requested files correctly.
- Accept Markdown wrappers around extraction selectors, including inline code,
  lists, blockquotes, and fenced code blocks.

## [v0.8.1] - 2026-10-22

### Review

- Added repeatable `--exclude` glob patterns to interactive `badger review` for
  working-tree, staged, branch, and commit reviews. Refresh retains the patterns
  and marks the review scope when changes are excluded.
- Improved oversized-review diagnostics with the rendered payload size, limit,
  largest tracked patches, and a suggested narrower review.

### Codebase Map

- Expanded file recognition to additional programming and configuration formats,
  including COBOL, Ada, Fortran, RPG, SystemVerilog, VHDL, JSON, and YAML; large
  package lockfiles are omitted from map totals.
- Updated generated folder tasks to pair Design/exploration with Review and
  clarify how folder selection relates to repository-wide Git changes.

### Privacy and documentation

- Added a source-level audit of CLI network behavior, with reproduction steps
  and limits around subprocesses, operating-system services, and network-backed
  filesystems.

## [v0.8.0] - 2026-10-14

### Offline Codebase Map

- Added `badger map [path]` to generate a portable, offline HTML report of a
  codebase, with folder sizes based on nonblank source lines, language
  breakdowns, file details, search, and folder exploration.
- Reports include dark and light themes and copyable tasks for starting focused
  work in Badger. Generation requires no Git repository or provider setup;
  reports contain relative paths and aggregate metadata rather than source
  contents.
- Try the [live Codebase Map demo](https://pvrlabs.xyz/aibadger/codemap/).
- Generation skips dependency, build, and cache trees, does not follow symlinks,
  and enforces scan and report limits. Successful regeneration replaces the
  existing report; failed generation preserves it. The CLI prints a command
  for opening the report on macOS, Linux, or Windows.

### Context and response handling

- Aligned default code-context and review-payload limits at 512 KiB, with
  consistent trimming for code context and review continuation.
- Fixed AI response parsing to preserve file content with lines longer than
  64 KiB and report unterminated file blocks instead of silently dropping them.
- Avoided redundant extraction when repeated requests target the same complete
  file or request excerpts already covered by a full-file request.

### Minor polish

- Improved diagnostic version parsing to accept surrounding whitespace and
  reject similarly named tool prefixes.
- Updated `go-runewidth` from v0.0.19 to v0.0.30 for Unicode display-width fixes.
- Added a Codebase Map guide and a follow-up article comparing where Badger
  context helps coding agents.

## [v0.7.1] - 2026-09-29

### Session continuation

- Added Claude Code session import to `badger continue`, with a recent-session
  picker or direct session ID selection. Imported conversation context is
  bounded and read-only, and Claude’s config directory can be set with
  `CLAUDE_CONFIG_DIR`.

## [v0.7.0] - 2026-09-25

### Session continuation

- Added `badger continue` to import Codex sessions as startup context, with a
  recent-session picker and direct session ID selection. Work has started on
  Claude Code session import.

## [v0.6.1] - 2026-09-21

### Diagnostics

- Added the project-independent `badger diagnose` command for shareable
  troubleshooting reports covering Badger, platform, clipboard, and common
  development-tool versions and availability.
- Diagnostic probes are bounded and local-only: they do not inspect project
  files, make network requests, resolve dependencies, build, test, update, or
  install anything.

### Documentation

- Added a bug-report template requesting `badger diagnose` output.
- Clarified Badger’s repository-context/review scope, project-size guidance,
  and explicit confirmation requirements before writing changes.

## [v0.6.0] - 2026-09-17

### Project topology

- Added first-class C# topology detection from `.csproj` project boundaries,
  with literal directory grouping, nested-project detection, and generated
  output exclusions. C# support remains intentionally lightweight: Badger does
  not evaluate MSBuild, solutions, namespaces, or target frameworks.
- Added bounded C++ topology detection for conventional root, `src/`,
  `include/`, `test/`, and `tests/` layouts, including paired implementation
  and header files without evaluating build systems.
- Improved mixed-language and generic project scans to preserve useful,
  bounded project context and source coverage while keeping specialized module
  ownership boundaries intact.

### Language recognition

- Expanded deterministic Generic language recognition for legacy and
  specialized source extensions, including Ada (`.ads`, `.adb`, `.ada`),
  COBOL, JCL, SystemVerilog, VHDL, Fortran, PL/I, RPG, IBM CL, and ABAP.
- Tightened Python and Java project discovery so conventional source files are
  classified more accurately without over-claiming unrelated directories.

### Review experience

- Fixed the interactive review summary disappearing after the scan completes;
  review context details now remain visible through prompt delivery.

## [v0.5.5] - 2026-09-11

### Documentation

- Expanded manual handoff guidance for corporate and restricted development
  environments where repository access must remain local and context sharing
  with an approved browser AI is explicit.
- Upgraded the project toolchain to Go 1.27.1; source builds now require that
  version or newer.
- Documented the macOS 13 minimum for release binaries in the installation
  guide.

## [v0.5.4] - 2026-09-09

### Review experience

- Added `Ctrl+R` in the interactive Review editor to refresh generated review
  context from the current Git state while preserving edited instructions,
  user-added attachments, review mode/ref, and default-mode selected paths.
  Failed refreshes leave the existing review context unchanged.

### Interactive settings

- Added optional `~/.badger/settings.json` limits for larger interactive
  repositories and source files: directory scan count, per-file context,
  Prompt 1 topology, and Prompt 2 size targets.
- Invalid values produce visible non-blocking startup warnings. Malformed
  settings are not automatically overwritten during the same session, and
  settings writes preserve existing known fields.

## [v0.5.3] - 2026-09-03

### Prompt delivery

- Added **Save to Downloads** for both normal and large Prompt 1 and Prompt 2
  delivery screens. It safely replaces a stable `badger-prompt.txt` and shows
  the path for direct upload while clipboard remains the Enter/default choice
  and clipboard failures continue to use the separate temp-file fallback.
- Clarified prompt-delivery choices with conventional `(Y/n)` wording and a
  subordinate `d` shortcut for Downloads, while retaining clipboard as the
  default handoff.
- This is especially useful for Gemini users who encounter its approximately
  30 KB pasted-content ceiling: Gemini Apps accepts supported file uploads up
  to 100 MB, so the Downloads artifact provides a direct upload path for
  prompts that are too large to paste. See [Google's Gemini Apps file upload
  guidance](https://support.google.com/gemini/answer/14903178).

### Review experience

- Refined review prompts and the default review task to focus on concrete
  bugs, edge cases, regressions, maintainability problems, and unintended
  behavior changes. Reviews now request concise findings or an explicit
  no-issues result, with brief directional recommendations where useful,
  instead of detailed patches unless requested.
- Improved handoff summaries to preserve continuation-critical context while
  removing conversational noise and repository-recoverable details.

### Offline behavior

- Removed automatic GitHub API requests and browser launching from the
  terminal UI. GitHub prompts are now static, offline-safe calls to action,
  including a star reminder after review and design responses.

## [v0.5.2] - 2026-08-27

### Fixes

- Bound binary review context to Git's compact binary summary by avoiding
  binary deltas and textconv output, preventing large binary changes from
  exceeding the review payload limit.

## [v0.5.1] - 2026-08-26

### Review integrations

- Added a basename-derived `[REPOSITORY: <label>]` marker to generated
  standalone, interactive, and supplemental repository review-context
  payloads, including optional attachments prepared for `mode: handoff`. The
  marker is bounded, included in payload byte accounting, and does not change
  handoff text, continuation selector/context semantics, or clean/non-Git
  fallback behavior.

## [v0.5.0] - 2026-08-21

### Highlights

- Added the official `handoff` and `badger-review` Agent Skills for continuing
  active sessions and requesting independent reviews with Badger.

### Installation

- Added offline Skill installation through `badger skills install` and public
  installation through the skills.sh ecosystem.

## [v0.4.1] - 2026-08-19

### Highlights

- Deep Review and `review-context` in default working-tree mode now include bounded complete contents of eligible untracked files, instead of listing those paths only.
- Interactive review warns before copying when the prepared context includes sensitive paths.

### Safety and reliability

- Omit sensitive untracked paths and their contents from review payloads.
- Publish portable `.sha256` files for release archives so checksum verification does not depend on a `dist/` path prefix.

### Docs

- Linked the official VS Code companion from the README and install, API, and usage guides.

## [v0.4.0] - 2026-08-11

### Highlights

- Added a topology-aware review workflow for preparing focused AI code-review requests from current Git changes.
- Added stable, non-interactive `review-context` and `review-continuation` API operations for editor, script, and coding-agent integrations.
- Restored and strengthened the interactive review experience, including clearer focus guidance and safer prompt budgeting.

### Review integrations

- `review-context` supports working-tree, staged, branch, and commit review modes, optional guidance, selected changed paths, configurable payload limits, and opt-in project topology.
- `review-continuation` accepts selector-only follow-up requests and returns supplemental current context without repeating the original diff or review envelope.
- Stable review APIs keep usable output on stdout and diagnostics on stderr, avoid clipboard, browser, provider, and network access, and use repository-relative paths in normal output.

### Safety and reliability

- Hardened fenced source and diff payloads against delimiter collisions and prompt-boundary confusion.
- Improved handling of untracked, binary, sensitive, oversized, deleted, and changing files while preserving the authoritative Git diff.
- Added deterministic validation, partial-success reporting, topology failure handling, and broader interactive and API test coverage.

### Integration note

- Integrations should detect supported API operations and flags from `badger api --help` and command-specific help. The earlier development-only headless review adapter has been removed in favor of the stable review APIs.
