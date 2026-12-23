# Usage

Badger runs from the root of the project you want to inspect:

```bash
badger
```

## Walkthrough

This example traces a full session end-to-end using `badger review`.
For a product-level explanation of what moves between Badger and the browser,
see the [Browser Handoff Guide](handoff.md).

### Step 1: Start a review

```bash
cd your-project
badger review
```

Badger loads the generated review context as a removable attachment and leaves
the editor available for optional guidance. Add any focus you want, or submit
the review as-is. If you move into the attachment list, press **Esc** to return
to the editor; while in Review focus, press **Ctrl+R** to refresh the generated
review context from the current Git state. Refresh preserves your edited review
instructions and user-added attachments, replaces only the generated review
context, and keeps the existing context if refresh fails.

> [!NOTE]
> Default review includes the complete staged and unstaged tracked diff,
> bounded complete copies of eligible changed text files, and up to 25 relevant
> Git-untracked paths in a separate section. An untracked-only review is valid.
> Untracked file contents are never included automatically.

### Step 2: Copy the review prompt to your AI chat

Badger prepares a prompt containing the authoritative Git diff, explicit
status for files represented by the diff only, any eligible supporting file
context that fits, and compact project topology. Copy it and paste it into your
AI chat (Claude, ChatGPT, Gemini, etc.).

See [Use free web chats for AI Badger reviews](free-web-chat-ai-reviews.md)
for upload options, context limits, and paid upgrades.

> [!NOTE]
> Nothing is copied until you confirm the clipboard action. Binary, sensitive,
> deleted, oversized, unavailable, and budget-excluded files remain diff-only
> with an explanatory status.

### Step 3: Read the findings or request more context

The initial prompt asks the AI to report findings immediately when the supplied
context is sufficient. A findings or no-issues response completes the review;
there is no mandatory second step.

If additional unchanged context is needed, the AI may instead reply only with
selectors such as:

```text
FILE:internal/tui/tui.go
NEAR:internal/tui/tui.go#handleKeypress
```

Copy selector-only lines back into Badger and press Enter. Badger fetches the
requested current files and prepares supplemental review context without
repeating the initial diff.

### Step 4: Copy optional supplemental context

Copy the supplemental context into the same AI conversation. The files are
read at continuation time and may be newer than the initial review context.
The AI then reports findings, risks, or a clear no-issues result.

> [!NOTE]
> Clipboard is the recommended delivery method and pressing Enter selects it.
> For either prompt, choose **Downloads** to save the exact payload as the
> stable `badger-prompt.txt` browser-upload file in your existing Downloads
> directory. Large prompts (≈128 KB or more) use an expanded menu that keeps
> Downloads distinct from the timestamped temp-file and terminal-print choices.
> If clipboard copying fails, Badger still falls back only to a temp file.

## Continue from another AI coding session

An external coding agent can leave a short session summary for Badger in a
workspace-local `.badger-handoff` file. From a separate terminal, invoke
`badger continue` in that same directory:

```bash
cd '/path/to/your-project'
badger continue
```

The file is consumed only by this explicit command. Its body is conversation
or session context, not a repository snapshot. Keep diffs, Git status,
repository topology, source files, and untracked-file contents out of the
body; Badger collects current repository context itself when the selected mode
requires it.

The small text format is:

```text
BADGER-HANDOFF-V1
mode: handoff

I finished the parser and focused tests. Please review the remaining edge cases.
```

Use `mode: review` when Badger should independently review the current Git
worktree, `mode: design` for reasoning where current changes are not inherently
part of the request, or `mode: handoff` to continue active repository work with
the current Git/worktree context. Design and Handoff seed the body as literal
initial goal text, so a body beginning with a slash command is not dispatched
on the first submission.

When `mode: handoff` successfully attaches current repository review context,
that generated attachment begins with `[REPOSITORY: <label>]`, using the
sanitized local repository directory basename. The handoff session text itself
is unchanged; only the optional current-repository review attachment receives
the marker. Repository-specific review continuations receive the same marker;
their selector/context behavior and clean/non-Git fallback behavior remain
unchanged.

The handoff file is ephemeral and may contain sensitive conversation context.
Do not commit it. Badger removes a valid file before starting the workflow;
invalid files are reported and left in place so they can be corrected.

### Continue from a local agent session

From the project directory, use one of these forms:

```bash
badger continue
badger continue --agent codex
badger continue --agent codex --session <session-id>
badger continue --agent claude
badger continue --agent claude --session <session-id>
```

If `.badger-handoff` exists, plain `badger continue` uses it as described
above, including reporting an invalid handoff. If the file is absent, Badger
offers recent Codex sessions. `--agent codex` goes straight to that picker;
`--agent claude` opens a picker for local Claude Code sessions. `--session`
requires `--agent codex` or `--agent claude` and selects the given ID directly, even
when it is older than the picker's recent window. Selection without an
interactive terminal requires `--session`.

The picker shows local timestamps, short labels, and repository associations.
Sessions from the current repository appear first when the agent recorded a
reliable working directory, then newest first within each group. Use Up/Down
to move, Enter to select, or Esc/q to cancel. Nothing is selected automatically.

Badger imports bounded conversation text as a removable startup attachment
and seeds an editable continuation goal. It also prepares current repository
context through its usual workflow. The attachment shows when older context
was truncated. This transfers useful task history into a normal web chat; it
does not restore the agent's session, tool state, or approvals. Session files
are read only, and explicit agent selection leaves `.badger-handoff` untouched.
Claude Code transcripts are discovered under `~/.claude/projects` by default,
or under `CLAUDE_CONFIG_DIR/projects` when that variable is set.

## Install the official Agent Skills

Badger bundles two small offline Agent Skills that produce the handoff file:

- `handoff` transfers a broad coding, debugging, planning, or architecture
  session. It normally writes `mode: handoff`, or `mode: design` when the
  conversation is reasoning-only and current worktree state is irrelevant.
- `badger-review` prepares compact guidance for an independent Badger
  review and writes `mode: review`.

Install both through the [skills.sh](https://skills.sh/PVRLabs/aibadger)
ecosystem:

```bash
npx skills add PVRLabs/aibadger
```

Or install or update the copies bundled with the released Badger binary:

```bash
badger skills install
```

The bundled installation is offline and writes only to `~/.agents/skills/`.
Existing unrelated Skills and files are preserved. Neither installation method
installs the `badger` CLI. To complete the workflow, the CLI must be installed
separately and available on `PATH`. After using either installed Skill, open a
separate terminal in the directory where it wrote `.badger-handoff` and run
`badger continue`. Badger validates and removes an accepted handoff before
starting the selected workflow.

## Explore a project with no initial goal

Run `badger` without arguments to start in Design focus. Leave the editor empty
and press Enter. Badger silently uses this internal exploratory task and enters
the normal Map → Extract flow:

```text
Explore this project with an open mind. Explain what stands out, how its main parts fit together, and surface any interesting opportunities, risks, or improvements worth investigating.
```

The task is not shown in the editor before submission. The editor remains
visually empty and keeps the placeholder `Describe the task...`.

## Manual mode

If you want an open-ended project exploration, run `badger` without arguments.
For an implementation-oriented task, start in Code focus with `badger code` or
enter `/code` at the home screen:

```bash
cd your-project
badger code
```

Type a goal at the prompt. You can also paste a git diff or other supporting
text if you want to provide details of the change; large pasted context may be
kept as a removable attachment so the goal stays readable. To use the
zero-input Design exploration, return home, enter `/design`, and leave the
editor empty before pressing Enter.

> [!TIP]
> Badger never reads your source code ahead of time — you explicitly provide context (like a diff or error output) so only what's needed leaves your machine.

If you want Prompt 1 to include a specific file, type a tagged reference like `@docs/usage.md` in the goal input. Press `Tab` to complete `@` references from the shallow file list. Tagged references also resolve against [external context](#external-context) directories when no local file exists.

```text
Review my uncommitted changes for bugs, edge cases, and performance issues.

diff --git a/internal/tui/tui.go b/internal/tui/tui.go
index abc..def 100644
--- a/internal/tui/tui.go
+++ b/internal/tui/tui.go
@@ -42,6 +42,8 @@ func (m *Model) handleKeypress(key string) {
+    if key == "ctrl+c" {
+        return m.quit()
+    }
```

Press Enter. Then follow Steps 2-4 above.

## Example Tasks

Type or paste one of these as the initial goal in Badger.

### Find Bugs Or Performance Issues

```bash
badger code
```

```text
Look for correctness bugs, edge cases, and performance issues in the request extraction flow.
Start from the relevant entrypoints and ask for only the files or spans needed.
```

### Design A Feature

```bash
badger design
```

```text
Design a caching layer for the API client. Focus on the interface, eviction policy,
and concurrency model. See @docs/api-spec.md for the current client contract.
```

### Troubleshoot Build Errors

```bash
badger code
```

```text
Help me fix this Maven test output.

mvn clean test
WARNING: java.lang.System::load has been called by org.fusesource.jansi.internal.JansiLoader
WARNING: Use --enable-native-access=ALL-UNNAMED to avoid a warning for callers in this module
WARNING: sun.misc.Unsafe::objectFieldOffset has been called by com.google.common.util.concurrent.AbstractFuture$UnsafeAtomicHelper
WARNING: sun.misc.Unsafe::objectFieldOffset will be removed in a future release
```

### Understand Unfamiliar Code

```text
Explain how authentication is wired in this project.
Start with the main entrypoints and request only the files needed to trace the login flow.
```

### Make A Focused Implementation Request

```bash
badger code
```

```text
Add validation so empty project names are rejected before saving.
Keep the change small and include any tests that should change.
```

## Offline Codebase Map

See the [Codebase Map guide](codemap.md) for a screenshot and explanation of
folder navigation, metrics, and suggested Badger tasks.

```bash
badger map
badger map /path/to/project
badger map --help
```

Omit the path to map the current directory, or supply one directory.
Git and provider configuration are unnecessary.
The command writes `badger-codemap-<repo_name>.html` in the caller's current
working directory and prints `Generated codebase map HTML report.`, then `Use the following command to open:`,
followed by an OS-specific open command
containing the absolute report path
after successful publication.
Unusual basenames are normalized for portable filenames. Open the HTML directly
from disk: no server, upload, CDN, font download, or frontend runtime is needed.
The command does not launch a browser. Running it authorizes report creation or
replacement without another prompt; existing non-regular output paths are rejected.

Area represents recursive raw nonblank physical source lines, including comments,
not complexity or recommended AI context size. Recognized source includes Markdown;
generic `.txt` files do not count. Dependency/build/cache trees are excluded,
`bin` remains eligible, and symlinks are not followed (a symlink root is rejected).
Reports contain relative paths, aggregate metadata and bounded filename lists,
not source contents. Explore folders, search, inspect direct files and language
totals, or copy a folder path and suggested task for Badger. The standalone map
is separate from the interactive Map → Extract → Apply workflow.

Generation stops on invalid/unreadable inputs, no recognized nonblank lines,
or a hard limit: depth 50 below root, 20,000 directories including root,
100,000 recognized source files, 50 MiB per source file, or 20 MiB complete HTML.
Failures preserve an existing report and clean up staged output. Successful
reports replace existing regular reports atomically. When the destination lies
inside the source, that report is excluded from scanning so regeneration does
not count its own previous output. Limits have no command-line overrides.

Map supports repeated `--exclude <pattern>` / `--exclude=<pattern>` values before
or after the target, using the same `*` / whole-component `**` grammar as review.
Patterns are relative to the supplied mapped directory. With user exclusions,
the HTML embeds the patterns and a collapsed regeneration command by default.
Use `--no-repro-command` to omit that metadata and UI when names are sensitive;
existing report paths/counts remain embedded.
See [Codebase Map exclusions and regeneration](codemap.md#exclusions-and-regeneration)
for matching, privacy and replay limits.

## Commands

- `/help`: show the interactive command reference.
- `/code`: switch the active focus to Code and clear the current goal and attachments.
- `/review`: load current Git review context as a removable attachment and keep
  the editor available for optional guidance. It reuses the same flow as
  `badger review`. In Review focus, press **Ctrl+R** to refresh the generated
  context from the current Git state while preserving edited instructions and
  user-added attachments.
- `/design`: switch the active focus to Design and clear the current goal and attachments. Press Enter with the empty editor to start the zero-input exploration.
- `/followup`: switch the active focus to Follow-up. The active focus appears in the status bar as `Focus: Follow-up` and the prompt seeds a short follow-up framing.
- `/exit`: quit Badger.

To start in a specific focus from the command line, pass the focus name as the
first argument:

```bash
badger            # Design focus (default); empty Enter starts exploration
badger code       # Code focus
badger design     # Design focus — starts with an empty editor
badger review     # Review focus — Git context attachment plus optional guidance
badger followup   # Follow-up focus — prompt seeds a short follow-up framing
```

### Review Options

For committed changes, put the selector first and any review focus after it.
The same selectors work in the TUI, for example `/review -3 Check error handling`.
Use `--` before guidance that resembles a selector, as in
`badger review -- abc1234 needs attention` or `/review -- main..HEAD`.
If a commit or range cannot be resolved, the CLI reports an error and exits.
The TUI keeps the current editor text and attachments.

```bash
badger review abc1234                # one commit, at least seven hex digits
badger review -3 Check error handling
badger review abc1234..def5678       # net changes between two commits
```

Use a positive count with `-N`. It follows first parents,
so `-3` is equivalent to `HEAD~3..HEAD`. Both produce one cumulative diff.
Changes reverted within the range disappear. Both endpoints must resolve
to commits. Complete supporting files come from the ending commit or the
single selected commit.

```bash
badger review                        # tracked changes and untracked paths
badger review --staged               # staged changes only
badger review --branch <ref>         # changes since branching off <ref>
badger review --commit <ref>         # one commit, including symbolic refs like HEAD
```

Choose one selector or diff-source flag. Only default review includes
untracked paths. The fenced Git diff is authoritative. Staged and branch
reviews can include newer supporting files from the current checkout.

For large backfills or other changes you want to leave out, repeat `--exclude`
in any of these interactive review modes:

```bash
badger review --exclude '*.csv' --exclude 'archive/**'
badger review --staged --exclude '*.csv'
badger review --branch main --exclude '*.csv'
badger review --commit HEAD --exclude '*.csv'
```

Quote patterns so your shell passes them unchanged. Patterns without `/` match
basenames at any depth (`*.csv` includes `data/backfill.csv`). Patterns containing
`/` match repository-relative paths from the root (`archive/**` includes all
its descendants). Matching a directory excludes its descendants, including
ancestors of review paths: `vendor` omits `src/vendor/app.go` and
`src/generated` omits `src/generated/app.go`.
Only `*` (zero or more characters within a component) and whole-component
`**` (zero or more path components) are wildcards. `?`, brackets, backslashes,
embedded `**`, empty components, `.`/`..` components, trailing slashes,
absolute paths (including Windows drive-relative `C:foo` and UNC paths), and
control characters are rejected. Use `/` on Windows too. Other punctuation,
including braces, `!`, apostrophes, spaces, `$`, `;` and parentheses, is literal;
there is no negation or escape syntax. Matching is case-sensitive on every OS.
Renames are excluded if either endpoint or an ancestor matches.
Default-mode discovered untracked candidates follow the same exclusions and
retain the existing discovery bounds.

Excluded changes will not be reviewed. Included Git patches stay complete.
When patterns remove changes, the scope line includes the exclusions,
for example `Review scope: partial (excluded: *.csv, archive/**)`. Patterns are
shown in argument order, including repeats. Removing all reviewable changes
returns an explicit error; an ordinarily clean repository keeps its editable
fallback. If the complete Git changes exceed the payload limit, Badger reports
the rendered payload size at failure, the effective limit, and up to five
largest tracked patches in bytes, then suggests a narrower review. Patch sizes
exclude other payload framing and supporting context. `--exclude` is an
interactive review option; the stable API flags are unchanged.

### Deep Review API

Editor integrations and scripts can generate a complete standalone review
request from one Git repository with the stable non-interactive API. The
official [VS Code companion](https://github.com/PVRLabs/aibadger-vscode) uses
these operations for Deep Review:

```bash
badger api review-context --root . --input guidance.txt
```

Here, complete means directly usable review instructions plus Git and
supporting-file context; it does not mean the interactive TUI's topology is
included. The command does not inspect project topology, use the clipboard,
launch a provider, or access the network. The Git diff is authoritative;
eligible complete changed-file context is optional and bounded by the effective
file and total limits. If the AI returns only
`FILE:`, `PREFIX:`, or `NEAR:` selectors for additional context, pass them to
`badger api review-continuation --root . --input selectors.txt`. Findings-only
responses end the review and do not require continuation. Successful
continuation output uses compact `[REVIEW CONTINUATION]` framing and places
`[REPOSITORY: <label>]` immediately before `[CONTEXT]`, using the same
sanitized local repository basename as the initial review request; the
continuation selector and context behavior otherwise remains unchanged.

## Diagnose the local environment

Use `badger diagnose` to print a compact snapshot of the local Badger and
development-tool environment:

```bash
badger diagnose
```

The command does not analyze project files or infer project requirements, so it
can be run from any directory. Individual tools may apply their normal
current-directory selection behavior (for example, a .NET SDK selected through
`global.json`); Badger does not read or parse that metadata itself. It uses
bounded local version and availability probes and does not run builds, tests,
dependency resolution, package installation, or updates. The output is
designed to be shareable. Include the complete output when reporting an
environment-dependent Badger issue. Missing optional tools are reported as
informational `not found` entries.

Run `badger diagnose --help` for command-specific help.

## Attachments

When you paste a git diff, error output, or other supporting text into
Badger, it is preserved as a **removable attachment** so the goal input
stays clean and focused. In default mode, the `badger review` command attaches
the authoritative diff, explicit file-context status, bounded eligible
current-working-tree files, and up to 25 relevant Git-untracked paths without
their contents. Relevant untracked paths alone are enough to start a review.
See [Review Options](#review-options) for how `--staged`, `--branch`, and
`--commit` affect attachment behavior. Text pastes exceeding
16KB or 40 lines are automatically
converted into attachments.

Press **Tab** to switch focus between the goal editor and the attachment
list, then use the **arrow keys** to cycle through attachments — the focused
attachment's details are shown inline, and you can remove it with
**Backspace** or **Delete** before submitting.

While in Review focus on the home screen, press **Ctrl+R** to refresh the
generated review attachment; it also works while the attachment list has focus.
If the refresh leaves no attachments, focus returns to the editor. The selected
review mode/ref is retained; default-mode selected-path reviews also retain
their selected repository-relative paths. Exclusion patterns are retained on
refresh, and the refreshed context reports partial scope when changes are
excluded. If refresh fails (including when exclusions remove every change),
the previous generated context remains available and the error is shown.

## Configuring interactive limits

Need more context for unusually large repositories or source files? Badger's
interactive limits can be increased in `~/.badger/settings.json`. See
[Settings and External Context](settings.md) for the available limits and
ranges.

## External Context

For read-only external directories, see [Settings and External
Context](settings.md#external-context). See [privacy.md](privacy.md) for the
read-only and safety rules around external context.

## How Badger Maps Projects

Badger uses lightweight project markers and filesystem evidence to build a
useful, representative topology for the AI. It does not attempt to reconstruct
every build graph or semantic relationship.

| Language | How Badger maps the project |
| --- | --- |
| Go | Detects Go modules and summarizes conventional packages and source areas, focusing on representative files rather than the complete package graph. |
| Java | Recognizes Maven and Gradle projects and summarizes conventional main/test source trees and package structure without evaluating the build system. |
| JavaScript / TypeScript | Recognizes `package.json` projects and conservative workspace layouts using metadata and filesystem evidence; it does not build dependency or framework graphs. |
| Python | Provides first-class filesystem/project detection with representative source grouping rather than import analysis. |
| C# | Uses `.csproj` files as project boundaries, groups `.cs` files by their actual directories, and surfaces root `appsettings.json` plus simple environment variants such as `appsettings.Development.json` as context. Nested projects are recognized separately and generated outputs such as `bin/` and `obj/` are skipped; Badger does not evaluate MSBuild, solutions, namespaces, or target frameworks. |
| C++ | Uses a conservative CMake/source-layout detector for conventional root, `src/`, `include/`, `test/`, and `tests/` trees; it preserves physical files and does not evaluate CMake or compiler/build graphs. |

When multiple structural modules are detected, topology can list up to 50
root-relative module paths with known detector-provided language labels.

When a first-class detector does not apply, Badger falls back to Generic
filesystem scanning with extension-based language recognition. Generic uses
ordinary filesystem grouping, the same bounded topology and source-weighting
rules, and one dominant language label; it does
not parse languages, evaluate build systems, infer project boundaries, create
semantic relationships, or augment a project already claimed by a first-class
detector.

Generic language labels are assigned for these source extensions:

| Language | Extensions |
| --- | --- |
| Go | `.go` |
| Java | `.java` |
| Python | `.py` |
| JavaScript | `.js`, `.jsx`, `.mjs`, `.cjs` |
| TypeScript | `.ts`, `.tsx`, `.mts`, `.cts` |
| C++ | `.cpp`, `.cc`, `.cxx` |
| C | `.c` |
| Rust | `.rs` |
| Ruby | `.rb` |
| PHP | `.php` |
| C# | `.cs` |
| Kotlin | `.kt`, `.kts` |
| Swift | `.swift` |
| Ada | `.ads`, `.adb`, `.ada` |
| COBOL | `.cbl`, `.cob`, `.cobol`, `.ccp`, `.cpy` |
| JCL | `.jcl` |
| SystemVerilog | `.sv`, `.svh` |
| VHDL | `.vhd`, `.vhdl` |
| Fortran | `.f77`, `.f90`, `.f95`, `.f03`, `.f08`, `.fpp`, `.ftn` |
| PL/I | `.pli`, `.pl1` |
| RPG | `.rpgle`, `.sqlrpgle`, `.rpgleinc`, `.sqlrpg` |
| IBM CL | `.clle`, `.clp`, `.clp38` |
| ABAP | `.abap` |

Ambiguous extensions such as `.v`, `.vh`, `.f`, `.for`, `.cl`, `.inc`, `.job`,
`.prc`, and `.cmd` are intentionally omitted. Ada `.gpr` project files are
ranked as configuration/context only; they do not identify Ada projects.
Other text files may still be surfaced by Generic content sniffing, but that
does not assign them one of the named extension-based languages.
