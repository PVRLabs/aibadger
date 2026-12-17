# Use free web chats for AI Badger reviews

AI Badger prepares a review request from your Git changes and relevant repository
context. Send it to a web chat for an independent review, then decide which
findings to act on in your editor or coding agent. See the
[review workflow](usage.md#walkthrough).

**Want to see AI Badger in action first?** [Try the interactive demo](https://pvrlabs.xyz/aibadger/demo.html) to explore how Badger prepares repository context for an AI chat.

This guide compares [free AI web chats and affordable paid upgrades](#free-tiers-and-paid-upgrades) and explains how to use them for independent code reviews without exhausting your primary coding allowance.

## Free tiers and paid upgrades

Plan details and Badger observations are dated **December 17, 2026**. The
comparison covers free consumer web chats and affordable paid upgrades. Prices and availability can vary by region. Usage limits
depend on the provider and the request, so a short chat message gives little
indication of how many full reviews you can run.

| Web chat | What worked on Free | Free limits | What the first paid step adds |
| --- | --- | --- | --- |
| [Claude](https://claude.ai/) | Pasting Badger requests worked for several reviews in testing. | Anthropic caps usage over five-hour and weekly windows. Longer conversations can use more of the allowance. | Pro ($20/month billed monthly) adds usage in both windows and access to more models. [Pricing](https://claude.com/pricing) · [Usage and length limits](https://support.claude.com/en/articles/11647753-how-do-usage-and-length-limits-work) |
| [Gemini](https://gemini.google.com/) | A mid-sized review worked as an attachment. The paste box stopped accepting text around 32,000 characters in testing. | Google lists a 32,000-token context window and compute-based usage limits. | Google AI Plus raises the context window to 128,000 tokens and provides twice the standard usage allowance. [Gemini limits](https://support.google.com/gemini/answer/16275805) |
| [Microsoft Copilot](https://copilot.microsoft.com/) | One pasted review worked in the consumer web chat at copilot.microsoft.com. Microsoft supports file uploads on Free. | Free usage is subject to available capacity. A review quota and context size are unspecified in Microsoft’s guidance. | Microsoft 365 Personal offers higher Copilot usage limits. Microsoft describes chat and deep reasoning usage as extensive. [Free availability](https://support.microsoft.com/en-us/microsoft-365-copilot/learning/changes-microsoft-copilot-app) · [Plans](https://www.microsoft.com/en-us/copilot/pricing/individuals) · [Usage limits](https://support.microsoft.com/en-us/microsoft-365-copilot/ai-credits-and-limits-for-microsoft-365-subscriptions) |
| [ChatGPT](https://chatgpt.com/) | OpenAI documents **Think** on Free and supports pasting or uploading text. The number of full Badger reviews available with Think is unverified. | Everyday text chat is unlimited subject to abuse safeguards. File uploads have a separate limit. | Go retains Think and increases file upload limits and context. Plus ($20/month) adds advanced reasoning and higher usage limits. [Free](https://help.openai.com/en/articles/9275245-chatgpt-s-free-tier-faq) · [Go](https://help.openai.com/en/articles/11989085-what-is-chatgpt-go) · [Plus](https://help.openai.com/en/articles/6950777-what-is-chatgpt-plus) |
| [AWS Quick](https://quick.aws.com/) | Code review quality was very good in informal AI Badger tests during the 30-day Plus trial. Attach `badger-prompt.txt`, because the paste box stopped accepting text at around 45,000 characters in testing. | New accounts get a 30-day Plus trial. On the ongoing Free plan, usage resets monthly and rolling session limits apply. AI Badger hasn’t tested review capacity after the trial. [Usage limits](https://docs.aws.amazon.com/quick/latest/userguide/standalone-usage.html) | Plus increases usage capacity. [Pricing](https://aws.amazon.com/quick/pricing/) |
| [Grok](https://grok.com/) | Direct pasting worked well. Informal AI Badger tests suggest Free can handle roughly one substantial review per day. This is an estimate, not a guaranteed quota. | Free chat requests are limited. | The X Subscription offers more capacity through a weekly allowance shared by Grok and Cursor. [Pricing](https://grok.com/pricing) · [Shared usage](https://help.x.com/en/using-x/x-subscription) |

A sample Badger request from December 16, 2026 was about 105 KB of text, roughly
25,000–30,000 tokens at four characters per token. Code and diffs can tokenize
differently, so use this as a rough estimate. A request near 30,000 tokens
leaves little room in Gemini Free for an answer or follow-up. Start with a
narrower selection when approaching that limit. [Gemini context limits](https://support.google.com/gemini/answer/16275805)

If you use Codex on ChatGPT Plus and your account has moved to shared usage,
higher-reasoning reviews in ChatGPT draw from the same allowance as Codex.
Check **Settings → Usage** for your balance.
[ChatGPT and Codex shared usage](https://help.openai.com/en/articles/20001625-understanding-chatgpt-and-codex-shared-usage-limits)

## Run a review

1. Prepare the Badger request and check that you can share its contents with
   the chat provider. See [Badger’s privacy guide](privacy.md).
2. Open a fresh chat for each review. Choose a reasoning mode if the chat offers
   one, such as **Think** in ChatGPT.
3. Attach the saved text file or paste the request into the chat. Ask the
   chat to follow the review instructions inside. Attaching a file bypasses
   the paste box’s character limit. The uploaded text still counts toward the
   model’s context limit.
4. If the request is close to the chat’s context limit, narrow the Badger
   selection to the files or commits relevant to the review. Leave room for
   the answer and any follow-up. Attached text still uses context.
5. If you hit a usage limit, spread reviews across reset windows or try another
   chat. Fresh chats keep earlier reviews out of the history the model has to
   process.

### Using the CLI

Run `badger review` in your repository to prepare the request. At the copy
prompt, press **D** to save `badger-prompt.txt` in Downloads or copy the request
to the clipboard. Each successful save overwrites the previous file at that
path. See the [CLI delivery options](usage.md#step-4-copy-optional-supplemental-context).

<img src="images/cli-review-delivery.webp" alt="AI Badger CLI showing the repository scan, review context, privacy notice, 6 KB prompt size, and D shortcut to save to Downloads" width="700">

*In the CLI, copy the generated review prompt or save it to Downloads for upload.*

### Using VS Code

In a local VS Code desktop window, open **Source Control**. These three
commands work with the extension alone.

| Scope | Where to find the command |
| --- | --- |
| Selected files | Select one or more changed Git files, right-click the selection, and choose **AI Badger: Save Selected Changes for Review**. |
| One repository | Open the Git repository’s actions menu or right-click its **Changes** group and choose **AI Badger: Save All Changes for Review**. With a single repository, also check the Source Control title menu. |
| All repositories with changes | Click the download icon immediately to the right of Copy in the workspace-level **CHANGES** toolbar, or choose **AI Badger: Save Workspace Changes for Review** in the Command Palette. |

Attach `badger-prompt.txt` from Downloads to your chat. Each successful save
overwrites that same file. See the [extension’s guide to saving review prompts](https://github.com/PVRLabs/aibadger-vscode#save-review-prompts-to-downloads).

With the Badger CLI installed, open **AI Badger: Deep Review**, add optional
guidance, and choose **Save to Downloads**. Attach `badger-prompt.txt` from
Downloads to start the review. If the AI requests more context, follow
[Continuing a review](#continuing-a-review). See the [Deep Review guide](https://github.com/PVRLabs/aibadger-vscode#deep-review).

In remote or web sessions, use **Copy** where available and paste the request
into your chat, or run `badger review` in a terminal with the CLI installed.

<img src="https://raw.githubusercontent.com/PVRLabs/aibadger-vscode/main/media/ai-badger-vscode-deep-review.jpg" alt="VS Code Source Control beside the AI Badger Deep Review panel with an optional guidance field" width="700">

*Use the guidance field in Deep Review to tell the reviewer what to focus on.*

## Continuing a review

Send supplemental context in the same conversation so the reviewer can refer
to the original request.

In VS Code Deep Review, paste the AI’s selector-only response into the panel
and choose **Save to Downloads** again. This overwrites the initial
`badger-prompt.txt` with the supplemental context. Attach the updated file
to your next message. You can also choose **Continue Review** to copy the
context and paste it into the chat.

For the CLI, see [how to provide supplemental review context](usage.md#step-3-read-the-findings-or-request-more-context).

## Feedback and corrections

AI chat limits, pricing and features change frequently. If you find outdated or
inaccurate information, or have additional observations from your own testing,
please [open an issue](https://github.com/PVRLabs/aibadger/issues/new).
