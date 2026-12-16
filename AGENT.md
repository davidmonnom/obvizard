# Obvizard development guide

Obvizard catches obvious mistakes before human review and provides a final double-check. Support only macOS ARM64 and Linux AMD64.

## Code

- Keep changes focused, name things explicitly, comment on intent and test edge cases.
- Go owns jobs, GitHub access, the code of checks (Git clones in `internal/gitrepo`, archives in `internal/archive`) and SQLite. Use `gofmt`. Isolate project rules in `internal/addons/` and `frontend/src/addons/`: each family of repositories, such as Odoo, is one addon package (`internal/addons/<name>/`), listed in `internal/addons/all`, holding everything specific to it: context repository, checks, tools, review guidance and noise rules. The core never names one.
- Go saves each report when its check ends, before telling the page, with what the check before it found. The page only saves the choices made on findings (`SaveTriage`), and carries them to a new report. Change the schema through `migrate` in `internal/storage`, with a new `schemaVersion`.
- Say a bound or a name both sides need once, in Go (`app.Limits`, `storage.Preference`, `storage.Accent`, the version): the page takes it from `Load` and the bindings, never from its own copy. Log with `log/slog`, cleanup failures included.
- Wire the services in `internal/app/wire.go`: each one is given what it uses (store, activity gate, conversations, code, tools) and none reaches into another.
- Follow [frontend conventions](frontend/AGENT.md) with strict TypeScript, named exports, snake_case filenames, four spaces, double quotes and braces.
- Use TanStack Query for native calls. Match review events by job ID and generation. Cancel stale previews and unsubscribe on unmount.
- `ReviewQueue` and `Conversation` are stores outside React, read with `useSyncExternalStore`: publish new objects, never change a published one. Share state through the context of its area (`frontend/src/app.ts`), not one context for everything.
- Regenerate bindings after API changes. Never edit or commit `frontend/bindings/`, `frontend/dist/` or `bin/`.

## Checks and privacy

- Default to Quick. Limit checks to five PRs, one per repository, and two concurrent jobs.
- Confirm provider, branches and shared data against fresh metadata. Extra context is opt-in. Stop if the approved commit changes.
- Use read-only GitHub access. Run assistants in read-only sandboxes without tokens. Keep reports, preferences and caches local.
- Read code from Git worktrees of Obvizard's own clones (`internal/gitrepo`), with the PR base in their history; fall back to archives when Git is missing or fails. Run Git without user or system config, hooks or credential helpers, and leave out the files that configure the assistants (`internal/assistantfiles`), as archives do.
- Serve the assistant read-only tools from Obvizard's own program (`internal/tools`): over MCP for Claude Code, as a shell command for Codex. They run inside the assistant's sandbox and run Git with fixed arguments only: patterns after `-e`, paths after `--`, revisions from the manifest. Name an addon's tools after it (`odoo_model`). Safe mode also drops MCP servers, so Claude Code runs without `--safe-mode` when tools are offered: keep `--restricted`, `--strict-mcp-config`, hooks off and `CLAUDE_CODE_DISABLE_CLAUDE_MDS` and `CLAUDE_CODE_DISABLE_AUTO_MEMORY` in its environment.
- Besides the code, a check can read what people wrote about each pull request (description, issues it closes, review comments) and the CI results of its head commit: both are opt-in in the approval dialog, fetched by Go with the read-only GitHub client and written as files of the analysis folder (`internal/review/context.go`), marked as untrusted data. The findings of the previous check and the choices made on them go the same way.
- Tools read text by name (`definition`, `references`, `related_tests`): say so in their description, and never let one run project code.
- Verify citations against the snapshot. Allow one correction, then omit invalid findings. Disclose gaps in both UI and Markdown.
- Keep the main session of a check so the Chat tab can resume it; keep the citation retry ephemeral. Claude Code may write only its transcript folder. Read each check in `<cache>/Obvizard/sessions/<conversation>/`, removing the code afterwards and restoring it at the same commits on demand.
- When resume fails, start a session seeded with the report and the messages so far. Delete a conversation's folder, messages and Claude Code transcripts once no saved report refers to it.
- Use the effort set in Settings for checks, chat answers and the terminal command. "Continue in terminal" keeps read-only tools but leaves the sandbox: warn first.

## Interface

- Reuse pixel icons and controls from `frontend/src/ui/`. Split CSS by area in `frontend/styles/`. Use `theme.css` tokens. Keep Linux opaque.
- Preserve ⌘/Ctrl shortcuts, visible focus, icon labels, 28 px targets, 4.5:1 contrast and reduced motion.
- Check both themes at 800 × 600 and wider, including empty and error states. Hide missing data.

## Verification

- Start with `wails3 dev` from the root. Use Node 24 and versions from `go.mod`.
- In `frontend/`, run `npm run lint && npm run check && npm test && npm run build`. Go embeds the build.
- At the root, run `go mod verify && go vet ./... && go test -race ./...`. On macOS add `-tags private_mac_apis` to vet and test.
- Follow [VERSION.md](VERSION.md) for releases.
