<div align="center">

<img src="docs/images/icon.png" width="112" alt="">

# Obvizard

**Catch the obvious before code review.**

Obvizard asks Claude Code or Codex to read your GitHub pull requests and point out the small mistakes,<br>
a typo, a forgotten rename, a missing test, so your team can spend review time on design and behavior.

[![macOS checks](https://github.com/davidmonnom/obvizard/actions/workflows/macos.yml/badge.svg?branch=main)](https://github.com/davidmonnom/obvizard/actions/workflows/macos.yml)
[![Linux checks](https://github.com/davidmonnom/obvizard/actions/workflows/linux.yml/badge.svg?branch=main)](https://github.com/davidmonnom/obvizard/actions/workflows/linux.yml)
[![Latest release](https://img.shields.io/github/v/release/davidmonnom/obvizard?label=version&color=7952C2)](https://github.com/davidmonnom/obvizard/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/davidmonnom/obvizard/total?color=26766F)](https://github.com/davidmonnom/obvizard/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-5B6B7F)](LICENSE)

<a href="https://github.com/davidmonnom/obvizard/releases/latest/download/obvizard-darwin-arm64.zip"><img src="docs/images/macos.svg" width="220" alt="Download for macOS · Apple Silicon · ZIP"></a>
&nbsp;
<a href="https://github.com/davidmonnom/obvizard/releases/latest/download/obvizard-linux-amd64.tar.gz"><img src="docs/images/linux.svg" width="220" alt="Download for Linux · AMD64 · TAR.GZ"></a>

<sub><a href="https://github.com/davidmonnom/obvizard/releases">All releases</a> · <a href="https://github.com/davidmonnom/obvizard/releases/latest/download/SHA256SUMS">Checksums</a></sub>

<br>

<img src="docs/images/review.png" alt="Example review in Obvizard, split between the light and dark themes. A zero shipping quote triggers the standard fee. The finding highlights the fallback on line 42 of shipping.ts.">

</div>

## Why Obvizard

Human review time is precious. Obvizard does the first, tedious pass: it reads the diff with the code around it, cites the exact line for every finding and tells you what is worth fixing before anyone else looks. Run it again after the last edits for a final check before merging.

## Built-in MCP tools

Obvizard ships its own **MCP server**, built into the app. The assistant doesn't just get a diff pasted into a prompt: it explores the pull request like a reviewer would, with read-only tools that know which commits the check is about.

| Tool | What the assistant can do |
| --- | --- |
| `changed_files` · `file_diff` | List the files the PR changes and read the diff of each one, with as much context as it needs. |
| `base_file` | Read a file as it was before the PR, to compare. |
| `search` | Search the code at the head of the PR or at its base. |
| `definition` · `references` | Find where a function, class or variable is declared and every line that uses it. |
| `related_tests` | Find the tests that cover a file or a symbol, and see whether the PR touched them. |
| `blame` · `history` | See who changed a line, when, and why. |

Addons add tools for the projects they know. For **Odoo**, `odoo_model`, `odoo_field`, `odoo_views`, `odoo_xmlid`, `odoo_depends` and `odoo_access` follow models, fields, views, XML IDs, module dependencies and access rights across Community and Enterprise.

Claude Code connects to the server over MCP as `mcp__obvizard__*`. Codex runs the same tools from its shell. Either way, the tools run inside the assistant's sandbox and give Git fixed arguments only.

## Sandboxed by design

A pull request is code written by someone else, and sometimes by someone hostile. Obvizard lets an assistant **read** it, and nothing else.

- 🔒 **Read-only sandbox.** Claude Code and everything it starts run under `sandbox-exec` on macOS or Landlock on Linux. It can't write a single file outside its own conversation folder. Obvizard tests the sandbox first and refuses to run without it. Codex runs in its own read-only sandbox.
- 🧰 **No shell for Claude.** Only `Read`, `Glob`, `Grep` and Obvizard's MCP tools, limited to the check's folder.
- 🔑 **No tokens.** Your GitHub token stays with Obvizard, which only reads from GitHub. Assistants start without GitHub, Anthropic or OpenAI keys.
- 🧹 **No hidden instructions.** `CLAUDE.md`, `AGENTS.md`, `.mcp.json` and friends are removed from the code, and your own hooks, plugins and MCP servers are switched off.

Eight layers in all, so no single one has to be perfect. Read the full list in the [security policy](SECURITY.md).

## Features

|  |  |
| --- | --- |
| 🧰 **Built-in MCP tools** | The assistant explores the PR with read-only tools, not just a pasted diff. |
| 🔒 **Sandboxed** | The assistant can read the code, never write, run a shell or reach your tokens. |
| 🎚️ **Three check levels** | Quick, Standard or Thorough, chosen for each check. |
| 🔗 **Linked pull requests** | Check up to five related PRs together, one per repository. |
| 📍 **Verified citations** | Every finding points to a line checked against the exact commit. |
| 🔁 **Since the last check** | See what is new, still there or gone when you check again. |
| 💬 **Follow-up questions** | Keep talking with the assistant about a check, in the Chat tab or your terminal. |
| 🗂️ **Local history** | Search past checks, mark findings as handled and copy a report as Markdown. |
| 📊 **Usage at a glance** | Your Claude or Codex limit, and the tokens each check used. |
| 🎨 **Made for your desktop** | Light and dark themes, six accent colours, keyboard first. |

## Quick start

> [!NOTE]
> You need [Claude Code](https://docs.claude.com/en/docs/claude-code) or [Codex](https://github.com/openai/codex) installed and signed in on your computer. For private repositories, sign in with the [GitHub CLI](https://cli.github.com) (`gh auth login`) or set `GH_TOKEN`.

1. **Install** Obvizard for [macOS](#macos--apple-silicon) or [Linux](#linux--amd64).
2. **Choose your guidelines.** In Settings, pick a Markdown file with your review rules.
3. **Start a check.** Press <kbd>⌘</kbd> <kbd>N</kbd> (<kbd>Ctrl</kbd> <kbd>N</kbd> on Linux), paste a PR link and approve what will be shared.
4. **Go through the findings** with <kbd>A</kbd> and <kbd>Z</kbd>, copy one as a PR comment with <kbd>C</kbd>, mark it handled with <kbd>H</kbd>.

## Installation

### macOS · Apple Silicon

Download the [macOS ZIP](https://github.com/davidmonnom/obvizard/releases/latest/download/obvizard-darwin-arm64.zip), unzip it, drag `obvizard.app` into **Applications** and open it.

<details>
<summary><b>Verify the download</b></summary>

In the download folder, run the command below and compare the result with [SHA256SUMS](https://github.com/davidmonnom/obvizard/releases/latest/download/SHA256SUMS).

```sh
shasum -a 256 obvizard-darwin-arm64.zip
```

</details>

<details>
<summary><b>“macOS can’t verify the developer”</b></summary>

If [macOS can’t verify the developer](https://support.apple.com/en-us/102445) and you trust the release, run the following in Terminal. `xattr -cr` clears all extended attributes from the app bundle, including the quarantine flag.

```sh
cd /Applications
xattr -cr obvizard.app
open obvizard.app
```

</details>

### Linux · AMD64

Install GTK 4 and WebKitGTK 6.0, then unpack the [Linux archive](https://github.com/davidmonnom/obvizard/releases/latest/download/obvizard-linux-amd64.tar.gz) from the folder containing it.

```sh
sudo apt install libgtk-4-1 libwebkitgtk-6.0-4   # Ubuntu 24.04 or Debian 13
mkdir -p "$HOME/.local/bin"
tar -xzf obvizard-linux-amd64.tar.gz -C "$HOME/.local/bin" obvizard
"$HOME/.local/bin/obvizard"
```

<details>
<summary><b>Ubuntu 23.10 and later: allow WebKit’s sandbox</b></summary>

AppArmor stops WebKit, which draws the window, from starting its sandbox, and Obvizard says so instead of opening. Allow it with an AppArmor profile, once. The profile follows the path above, so updates keep working; change the path if you installed Obvizard elsewhere.

```sh
sudo tee /etc/apparmor.d/obvizard > /dev/null <<'EOF'
abi <abi/4.0>,
include <tunables/global>

profile obvizard @{HOME}/.local/bin/obvizard flags=(unconfined) {
  userns,

  include if exists <local/obvizard>
}
EOF
sudo apparmor_parser -r /etc/apparmor.d/obvizard
```

</details>

## Keyboard shortcuts

| Shortcut | Action |
| --- | --- |
| <kbd>⌘</kbd> <kbd>N</kbd> | Check a pull request |
| <kbd>⌘</kbd> <kbd>K</kbd> | Find a check |
| <kbd>⌘</kbd> <kbd>,</kbd> | Settings |
| <kbd>A</kbd> / <kbd>Z</kbd> | Previous / next finding |
| <kbd>C</kbd> | Copy the finding as a PR comment |
| <kbd>H</kbd> | Mark the finding as handled |
| <kbd>R</kbd> | Show the assistant’s raw output |

On Linux, use <kbd>Ctrl</kbd> instead of <kbd>⌘</kbd>.

## Privacy

> [!IMPORTANT]
> When you approve a check, your assistant sends your guidelines, PR details, commit messages and code excerpts to its provider: **Anthropic** for Claude Code, **OpenAI** for Codex. Discussion, CI results and related repositories are shared only when you tick them. Obvizard only reads from GitHub and keeps reports on your computer.

See [SECURITY.md](SECURITY.md) for every layer of protection and how to report a vulnerability.

## How it works

Obvizard keeps a Git clone of each repository you check, prepares the pull request's code in a worktree with the assistants' own configuration files removed, and serves the assistant its read-only MCP tools to explore it. [Read the details](docs/how-it-works.md).
