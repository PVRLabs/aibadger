![AI Badger](assets/hero.png)

# AI Badger - Local AI Code Review & Context Tool

**Get a second opinion on your code changes from the AI chat you already use, without connecting it to your repository.**

Prepare an independent AI review of your Git changes directly from VS Code or the command line. Paste the prepared request into ChatGPT, Claude, Gemini, Grok or a local model. Badger prepares focused context on your machine, and you control what you share.

**No API keys | No automatic uploads | No telemetry | Works with any AI chat**

[![Release](https://img.shields.io/github/v/release/PVRLabs/aibadger)](https://github.com/PVRLabs/aibadger/releases/latest)
[![License](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Homebrew](https://img.shields.io/badge/Homebrew-available-brightgreen)](https://github.com/PVRLabs/homebrew-tap)
[![VS Code Marketplace](https://img.shields.io/badge/VS_Code-Marketplace-007ACC)](https://marketplace.visualstudio.com/items?itemName=pvrlabs.ai-badger)
[![skills.sh](https://skills.sh/b/PVRLabs/aibadger)](https://skills.sh/PVRLabs/aibadger)

[Install for VS Code](https://marketplace.visualstudio.com/items?itemName=pvrlabs.ai-badger) | [Install the CLI](#install) | [Try the interactive demo](https://pvrlabs.xyz/aibadger/demo.html)

<a name="quick-start"></a>

## Prepare a code review in seconds

### VS Code

1. Install the [AI Badger extension](https://marketplace.visualstudio.com/items?itemName=pvrlabs.ai-badger).
2. Inspect your Git changes in Source Control.
3. Choose **AI Badger: Copy All Changes for Review**.
4. Paste the prepared request into your preferred AI chat.

No CLI, API keys or additional AI integration required.

To narrow a review, select one or more changed files in Source Control,
right-click, and choose **AI Badger: Copy Selected Changes for Review**.

To share specific files as context, right-click your selection in the Explorer
and choose **AI Badger: Copy File for AI** for one file or
**AI Badger: Copy Selected Files for AI** for multiple files.

### Command line

```bash
brew install pvrlabs/tap/badger
cd your-project
badger review
```

No Homebrew? See the [curl installer and other installation options](#install).

Copy the prepared review request and paste it into your AI chat.

[Free AI chat reviews](docs/free-web-chat-ai-reviews.md) - Compare free AI chats and learn how to upload large review requests.

For repository exploration and design questions, see [the Map and Extract workflow](#how-it-works).

## Who it's for

- **Coding-agent users.** Have another AI model independently review changes made by Codex, Claude Code, Cursor or Copilot.
- **AI chat subscribers.** Use the ChatGPT, Claude or other AI chat subscription you already have, without a separate API integration.
- **Developers working with substantial repository context.** Share relevant files instead of dumping entire projects into an AI chat.
- **Privacy-conscious developers and local-model users.** Prepare context locally and control exactly what you share with your AI.

<a name="agent-skills"></a>

## Check your coding agent's work

Ask your coding agent to use the `badger-review` skill to save a short summary
of the session. Run `badger continue` to combine that summary with the current
Git changes, then copy the review request into another AI chat for an
independent review. The `handoff` skill uses the same local handoff to prepare
a prompt for continuing a coding, debugging, or design session in another chat.

See the [Agent Skills guide](skills/README.md) for setup and usage.

<a name="why-ai-badger"></a>

## Why focused context matters

A direct review starts with your Git diff and relevant supporting context so
the AI can assess the changes in its first reply when it has enough information.
For deeper design and code questions, Badger starts with a compact overview of
the repository, then extracts the specific files or snippets the AI requests.

**Experimental results:**

- **Codex:** 30.8% less uncached input across three implementation tasks compared with planning without repository context. Total coding token savings varied by task. [Study and methodology](docs/articles/where-ai-badger-helps-a-coding-agent/index.md)
- **OpenCode:** 63.2% fewer total tokens (including cache reads) and 54.5% shorter coding-agent runtime in a single-run comparison of a Badger-assisted handoff with direct prompting. [Study and methodology](docs/articles/can-ai-badger-reduce-local-coding-agent-token-usage/index.md)

These measurements cover coding-agent execution only and exclude external AI preparation.

## Offline Codebase Map

<table>
  <tr>
    <td width="240">
      <a href="https://pvrlabs.xyz/aibadger/codemap/">
        <img src="docs/images/codemap-thumbnail.webp" alt="Treemap of AI Badger repository folders" width="240">
      </a>
    </td>
    <td>
      <p>Explore your codebase visually. Run <code>badger map</code> to generate an interactive, offline HTML map of your repository and see where source lines are concentrated. The report opens from disk and works entirely offline without AI.</p>
      <p><a href="https://pvrlabs.xyz/aibadger/codemap/">Try the live demo</a> | <a href="docs/codemap.md">Map your own repository</a></p>
    </td>
  </tr>
</table>

<a name="how-it-works"></a>

## Going deeper: design and code questions

[![AI Badger's two-stage Code workflow](assets/demo.gif)](https://pvrlabs.xyz/aibadger/demo.html)

*The demo shows the two-stage Code workflow for deeper repository questions.*

<a name="specialized-modes"></a>

Run `badger` from your project root to start in Design focus, or choose it
explicitly with `badger design`. Design is for exploring architecture and
planning changes. Press Enter with an empty editor to explore the project.
Run `badger code` for implementation tasks and proposed file changes.

1. **Map.** Enter your goal and paste Prompt 1, which includes a compact
   repository overview, into your AI chat.
2. **Extract.** Paste the AI's file requests into Badger. It reads the requested
   context locally and prepares Prompt 2 for you to paste into the same chat.
3. **Review.** Read the answer in your chat. In Code focus, you can paste the
   response back into Badger to inspect proposed changes and explicitly confirm
   any file writes.

See the [full usage documentation](docs/usage.md).

## Install

### Homebrew (Recommended)

```bash
brew install pvrlabs/tap/badger
```

### Quick Curl Install

```bash
curl -fsSL https://raw.githubusercontent.com/PVRLabs/aibadger/main/install.sh | sh
```

See [docs/install.md](docs/install.md) for [Windows](docs/install.md#windows), [source builds](docs/install.md#build-from-source), and more.

Install the standalone [AI Badger extension for VS Code](https://marketplace.visualstudio.com/items?itemName=pvrlabs.ai-badger) ([GitHub](https://github.com/PVRLabs/aibadger-vscode)).

## Privacy

Badger prepares context on your machine. You choose what to copy or attach to
your AI chat. Once you share it, the provider's data handling policies apply.

See [Privacy & Safety](docs/privacy.md) and [Verify Local-Only Operation](docs/network-verification.md) for details and reproducible verification steps.

## Learn More

- [Usage Examples & Walkthrough](docs/usage.md)
- [Browser Handoff Guide](docs/handoff.md)
- [Configuration for user limits and external context](docs/settings.md)
- [API Reference](docs/api.md) - Non-interactive commands for editors and scripts
- [Agent Integrations](docs/agents.md) - Compact repository orientation for coding agents
- [Limitations & Supported Projects](docs/limitations.md)
- [Contributing](docs/development.md)

---

**If AI Badger makes coding easier for you, give it a star on GitHub.**
