# Writing code
- Code must be well spaced and readable. It must follow best practices and style conventions.
- Variable and function names must be explicit and consistent.
- Comments must explain why the code does something, not how.
- Code must be tested and robust against errors and edge cases.
- Code must be maintainable and easy for other developers to understand.

# Features

## Checking pull requests
- Runs on macOS and Linux (Windows isn't supported). Shortcuts use ⌘ on macOS and Ctrl on Linux.
- Check a GitHub pull request from its link (⌘N), with Claude Code or Codex.
- Check up to 5 related pull requests together, one per repository; split them back into separate checks at any time.
- Before starting, confirm the provider, the branches and what will be shared, from fresh GitHub metadata.
- Optionally read a related repository's target branch as context (off by default, preselectable in Settings).
- Three depths: Quick, Standard and Thorough.
- Up to 2 checks run at once; the others wait for a free slot. Checks can be stopped and started again (⌘↵).
- No clone: the code is downloaded from GitHub at the exact commit, and the check stops if the pull request moves meanwhile.

## Trustworthy findings
- The assistant runs read-only: in the macOS sandbox or Linux Landlock (5.13 or newer) for Claude Code, in Codex's own read-only sandbox for Codex, without GitHub or provider tokens.
- Every finding cites a line that is checked against the commit under review; the assistant gets one chance to fix a wrong citation, otherwise the finding is left out.
- Each finding has a severity (to fix, to look at, nothing blocking), a kind, its file and line, why it matters and the code around it.
- The report also lists what the check couldn't verify.

## Reading the results
- A verdict, then the findings: browse them with Z (next) and A (previous), copy one as a PR comment with C, or open its line on GitHub.
- Copy the whole report as Markdown.
- Tabs for the findings, the live activity of a check and the details (branches, commits, changes, guidelines file).
- The sidebar lists the checks in progress and ready, with their status; search them with ⌘K.
- Assistant usage (5-hour and weekly limits) shown in the sidebar, refreshable for Codex.

## Settings
- Assistant (Claude Code or Codex) and the paths to their programs.
- A Markdown guidelines file added to every check.
- Appearance: light, dark or following macOS, and 8 accent colours.
- Downloaded code: see its size, keep versions, delete them or clear the cache.
- Resizable sidebar (240 to 400px).

## Projects
- Addons recognise their own repositories: they can suggest a context repository, require paired pull requests to target the same branch, rename repositories and read titles in the project's convention.
- Bundled addon: Odoo (`odoo/odoo` and `odoo/enterprise`).

## Privacy
- Only reads from GitHub; private repositories use `gh auth login`, `GH_TOKEN` or `GITHUB_TOKEN`.
- Reports, preferences and downloaded code stay on the computer.

# Requirements

## Platform
Only the following platforms are supported, ARM linux isn't supported for now.
Intel Mac (x86_64) will never be supported.
- MacOS ARM64
- Linux x86_64
