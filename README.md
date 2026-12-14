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
