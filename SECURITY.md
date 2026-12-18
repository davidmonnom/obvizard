# Security

## Reporting a vulnerability

Please don't open a public issue. Report it privately through [GitHub's security advisories](https://github.com/davidmonnom/obvizard/security/advisories/new), with the steps to reproduce it and the version you use (shown under the app name in the sidebar).

Only the [latest release](https://github.com/davidmonnom/obvizard/releases/latest) gets security fixes.

## What is shared

When you approve a check, your assistant sends your guidelines, the documents of your skills (all of them, or those you tick and the skills they point to), PR details, commit messages and code excerpts to its provider: **Anthropic** for Claude Code, **OpenAI** for Codex. Discussion, CI results and related repositories are shared only when you tick them. Obvizard only sends `GET` requests to GitHub, and keeps reports, preferences and caches on your computer.

## How Obvizard protects you

A pull request is code written by someone else, and sometimes by someone hostile. Obvizard lets an assistant read it without letting that code, or the assistant, do anything else. The protections are stacked, so no single one has to be perfect.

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

## Privacy

> [!IMPORTANT]
> When you approve a check, your assistant sends your guidelines, the documents of your skills (all of them, or those you tick and the skills they point to), PR details, commit messages and code excerpts to its provider: **Anthropic** for Claude Code, **OpenAI** for Codex. Discussion, CI results and related repositories are shared only when you tick them. Obvizard only reads from GitHub and keeps reports on your computer.

See [SECURITY.md](SECURITY.md) for every layer of protection and how to report a vulnerability.