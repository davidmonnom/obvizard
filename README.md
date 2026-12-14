<h1 align="center">
  <img src="build/brand/obvizard-header.svg" width="292" alt="Obvizard">
</h1>

<p align="center">
  <a href="https://github.com/davidmonnom/obvizard/actions/workflows/macos.yml"><img src="https://github.com/davidmonnom/obvizard/actions/workflows/macos.yml/badge.svg?branch=main" alt="macOS checks on main"></a>
  <a href="https://github.com/davidmonnom/obvizard/actions/workflows/linux.yml"><img src="https://github.com/davidmonnom/obvizard/actions/workflows/linux.yml/badge.svg?branch=main" alt="Linux checks on main"></a>
  <a href="https://github.com/davidmonnom/obvizard/releases/latest"><img src="https://img.shields.io/github/v/release/davidmonnom/obvizard?label=version&amp;color=7952C2" alt="Latest release"></a>
  <a href="https://github.com/davidmonnom/obvizard/releases"><img src="https://img.shields.io/github/downloads/davidmonnom/obvizard/total?color=26766F" alt="Total release downloads"></a>
</p>

<p align="center">
  <strong>Catch the obvious before code review.</strong><br>
  Obvizard uses Claude Code or Codex to spot small mistakes in GitHub pull requests,<br>
  like a typo or a call that still uses an old function name.
</p>

<p align="center">
  Fix those early so your team can spend review time on design and behavior.<br>
  After the last edits, run Obvizard again for a final check before merging.
</p>

<p align="center">
  <a href="https://github.com/davidmonnom/obvizard/releases/latest/download/obvizard-darwin-arm64.zip"><img src="docs/images/macos.svg" width="220" alt="Download for macOS · Apple Silicon · ZIP"></a>
  &nbsp;
  <a href="https://github.com/davidmonnom/obvizard/releases/latest/download/obvizard-linux-amd64.tar.gz"><img src="docs/images/linux.svg" width="220" alt="Download for Linux · AMD64 · TAR.GZ"></a>
</p>

<p align="center">
  <a href="https://github.com/davidmonnom/obvizard/releases">All releases</a> ·
  <a href="https://github.com/davidmonnom/obvizard/releases/latest/download/SHA256SUMS">Checksums</a>
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/review-dark.png">
  <img src="docs/images/review-light.png" alt="Example review in Obvizard. A zero shipping quote triggers the standard fee. The finding highlights the fallback on line 42 of shipping.ts.">
</picture>

## ✦ Features

- **Three check levels** — choose Quick, Standard or Thorough.
- **Linked pull requests** — check up to five related PRs together, one per repository.
- **Code references** — each finding points to a line verified against the exact commit.
- **Local history** — search past checks and copy a report as Markdown.
- **Ask follow-up questions** — continue the assistant's conversation about a check, in the Chat tab or in your terminal.
- **Usage** — see the tokens each check and each answer used, compared with the check before it and your other checks.

## ✦ Installation

### macOS · Apple Silicon

Download the [macOS ZIP](https://github.com/davidmonnom/obvizard/releases/latest/download/obvizard-darwin-arm64.zip). In the download folder, run `shasum -a 256 obvizard-darwin-arm64.zip` and compare the result with [SHA256SUMS](https://github.com/davidmonnom/obvizard/releases/latest/download/SHA256SUMS).

If the checksum matches, unzip the archive, drag `obvizard.app` into **Applications** and open it.

If [macOS can’t verify the developer](https://support.apple.com/en-us/102445) and you trust the release, run the following in Terminal. `xattr -cr` clears all extended attributes from the app bundle, including the quarantine flag.

```sh
cd /Applications
xattr -cr obvizard.app
open obvizard.app
```

### Linux · AMD64

Install GTK 4 and WebKitGTK 6.0. On Ubuntu 24.04 or Debian 13, run `sudo apt install libgtk-4-1 libwebkitgtk-6.0-4`.

Download the [Linux archive](https://github.com/davidmonnom/obvizard/releases/latest/download/obvizard-linux-amd64.tar.gz), then run these commands from the folder containing it.

```sh
mkdir -p "$HOME/.local/bin"
tar -xzf obvizard-linux-amd64.tar.gz -C "$HOME/.local/bin" obvizard
"$HOME/.local/bin/obvizard"
```

## ✦ Your first check

1. **Set your ground rules.** Sign in to Claude Code or Codex on your computer. In Obvizard, choose a Markdown file with your review guidelines.
2. **Start a check.** Press <kbd>⌘ N</kbd> on macOS or <kbd>Ctrl + N</kbd> on Linux and paste a PR link.
3. **Explore the findings.** Use <kbd>A</kbd> and <kbd>Z</kbd> to move between findings. Select **Open on GitHub** to inspect the code.

**What the AI sees.** When you approve a check, your assistant sends your guidelines, PR details, commit messages and code excerpts to its provider (Anthropic for Claude Code, OpenAI for Codex). Obvizard only reads from GitHub and saves reports locally.

## ✦ How it works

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

