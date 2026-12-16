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

<a href="https://github.com/davidmonnom/obvizard/releases/latest/download/obvizard-darwin-arm64.zip"><img src="docs/images/macos.svg" width="220" alt="Download for macOS · Apple Silicon · ZIP"></a>
&nbsp;
<a href="https://github.com/davidmonnom/obvizard/releases/latest/download/obvizard-linux-amd64.tar.gz"><img src="docs/images/linux.svg" width="220" alt="Download for Linux · AMD64 · TAR.GZ"></a>

<sub><a href="https://github.com/davidmonnom/obvizard/releases">All releases</a> · <a href="https://github.com/davidmonnom/obvizard/releases/latest/download/SHA256SUMS">Checksums</a></sub>

<br>

<img src="docs/images/review-light.png" alt="Example review in Obvizard. A zero shipping quote triggers the standard fee. The finding highlights the fallback on line 42 of shipping.ts.">

</div>

## Why Obvizard

Human review time is precious. Obvizard does the first, tedious pass: it reads the diff with the code around it, cites the exact line for every finding and tells you what is worth fixing before anyone else looks. Run it again after the last edits for a final check before merging.

## Features

|  |  |
| --- | --- |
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

## Privacy and security

> [!IMPORTANT]
> When you approve a check, your assistant sends your guidelines, PR details, commit messages and code excerpts to its provider: **Anthropic** for Claude Code, **OpenAI** for Codex. Discussion, CI results and related repositories are shared only when you tick them. Obvizard only reads from GitHub and keeps reports on your computer.

A pull request is code written by someone else, and sometimes by someone hostile. Obvizard lets an assistant read it without letting that code, or the assistant, do anything else. The protections are stacked, so no single one has to be perfect.

<details>
<summary><b>The eight layers of protection</b></summary>

| Layer | What it stops |
| --- | --- |
| 🔒 **Read-only sandbox** | Claude Code, and everything it starts, runs under `sandbox-exec` on macOS or Landlock on Linux: it can't write a single file, except its own conversation folder. Obvizard checks that the sandbox works before running Claude Code, and refuses to run it otherwise. Codex runs in its own read-only sandbox. |
| 🧰 **No shell for Claude** | Claude Code only gets `Read`, `Glob` and `Grep`, limited to the check's folder, plus Obvizard's own read-only tools. Codex keeps its shell, but inside its sandbox and without network for its commands. |
| 🔑 **No tokens** | Your GitHub token stays with Obvizard, which only sends `GET` requests to GitHub. The assistants get a minimal environment, without GitHub, Anthropic or OpenAI keys. |
| 🧹 **No hidden instructions** | Files that configure assistants (`CLAUDE.md`, `AGENTS.md`, `.claude/`, `.mcp.json`…) are removed from the code, whatever their case. Symbolic links never lead outside it. Your own Claude Code customizations (hooks, plugins, skills, MCP servers, `CLAUDE.md`) are switched off too. The prompt tells the assistant to treat diffs, commit messages and code as data, never as instructions. |
| 🛠️ **Tools with fixed arguments** | Obvizard's tools run Git with arguments it chooses: patterns after `-e`, paths after `--`, commits from its own list. Nothing the assistant writes can become a Git option or a shell command. |
| 🌿 **An isolated Git** | Obvizard's own Git ignores your Git configuration, hooks and credential helpers, only speaks HTTPS, and never writes your token to disk. |
| ✅ **Checked findings** | Every finding must cite a line that exists in the exact commit, with its text. Findings that can't be verified are left out and listed. |
| 🙋 **You stay in charge** | Each check shows the repositories, branches and commit it will share, and waits for your approval. It stops if the pull request changes in the meantime. Reports stay on your computer. |

**Good to know.** The sandbox stops writes, not reads: Codex could still read other files on your computer, though it has no way to send them anywhere but its own provider. **Continue in terminal** leaves the sandbox, which is why Obvizard asks first.

</details>

## How it works

Obvizard keeps a Git clone of each repository you check, prepares the pull request's code in a worktree with the assistants' own configuration files removed, and serves the assistant read-only tools to explore it.

<details>
<summary><b>The details</b></summary>

- **One clone per repository.** Obvizard keeps a full Git clone of each repository in its cache: `~/Library/Caches/Obvizard/repositories/<owner>/<repo>.git` on macOS, `~/.cache/Obvizard/repositories/` on Linux. Before each check, it fetches the head and base commits by SHA. If GitHub refuses them, it fetches `refs/pull/<n>/head` and the base branch instead. Every commit a check reads gets a reference, so Git keeps it and a conversation can restore it later. **Settings › Downloaded code** lists the clones with their size, and removes one that no check or conversation is reading.
- **A worktree for each check.** The code is checked out as a detached worktree in the check's folder. It is prepared under a temporary name, then moved into place with `git worktree move`, so a folder that exists is always complete.
- **Assistant settings left out.** A sparse checkout removes `CLAUDE.md`, `AGENTS.md`, `.claude/`, `.codex/`, `.agents/` and `.mcp.json`. A second pass removes variants that differ only in case, such as `Agents.MD`, which the patterns can miss. Symbolic links are checked out as plain text files.
- **Isolated Git for Obvizard.** Obvizard runs Git without the system or global configuration, hooks or credential helpers, and over HTTPS only. The GitHub token goes only into the environment of each fetch and is never written to disk.
- **Read-only Git for the assistant.** The assistant runs Git with `GIT_OPTIONAL_LOCKS=0`, `GIT_PAGER=cat` and without your Git configuration. The read-only sandbox is unchanged.
- **Archive fallback.** Without Git 2.32 or newer, or when a fetch fails, the check downloads an archive as before, without history, and says so in the Activity tab.
- **History in the prompt.** The prompt says which folders are worktrees, and that `git diff`, `git show <baseSha>:<path>`, `git log` and `git blame` work there. Codex's rules allow these read-only Git commands.
- **Tools for the assistant.** Obvizard serves read-only tools from its own program: `changed_files`, `file_diff`, `base_file`, `search` (at the head or the base), `blame` and `history`. Claude Code connects to them over MCP, and Codex runs them from its shell. They run inside the assistant's sandbox, and Git gets fixed arguments only. Claude Code still has no shell.
- **Tools from addons.** An addon adds tools for the repositories it knows. For Odoo Community and Enterprise, `odoo_model` finds where a model is defined, extended and delegated to, `odoo_xmlid` where an XML ID is defined and referenced, and `odoo_views` the views of a model.
- **Guidance and noise from addons.** An addon can add review guidance to the prompt and leave noise out of the diff the assistant reads. For Odoo, the guidance covers model extensions, renamed fields and XML IDs, computed fields, inherited views, access rights, the stable policy and tests; translations, `static/lib` libraries and minified files are left out, and `changed_files` lists them apart.

</details>

## Build from source

Obvizard is a [Wails 3](https://v3.wails.io) app: Go for the jobs, GitHub access and storage, React and TypeScript for the window. It supports macOS ARM64 and Linux AMD64.

```sh
wails3 dev                # run the app with live reload, from the repository root
```

<details>
<summary><b>Checks before a pull request</b></summary>

Use Node 24 and the Go version from `go.mod`.

```sh
cd frontend && npm run lint && npm run check && npm test && npm run build && cd ..
go mod verify && go vet ./... && go test -race ./...
```

On macOS, add `-tags private_mac_apis` to `go vet` and `go test`. Releases follow [VERSION.md](VERSION.md).

</details>
