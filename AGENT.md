# Obvizard development guide

Obvizard catches obvious mistakes before human review and provides a final double-check. Support only macOS ARM64 and Linux AMD64.

## Code

- Keep changes focused, name things explicitly, comment on intent and test edge cases.
- Go owns jobs, GitHub access, snapshots and SQLite. Use `gofmt`. Isolate project rules in `internal/addon/` and `frontend/src/addons/`.
- Follow [frontend conventions](frontend/AGENT.md) with strict TypeScript, named exports, snake_case filenames, four spaces, double quotes and braces.
- Use TanStack Query for native calls. Match review events by job ID and generation. Cancel stale previews and unsubscribe on unmount.
- Regenerate bindings after API changes. Never edit or commit `frontend/bindings/`, `frontend/dist/` or `bin/`.

## Checks and privacy

- Default to Quick. Limit checks to five PRs, one per repository, and two concurrent jobs.
- Confirm provider, branches and shared data against fresh metadata. Extra context is opt-in. Stop if the approved commit changes.
- Use read-only GitHub access. Run assistants in read-only sandboxes without tokens. Keep reports, preferences and caches local.
- Verify citations against the snapshot. Allow one correction, then omit invalid findings. Disclose gaps in both UI and Markdown.

## Interface

- Reuse pixel icons and controls from `frontend/src/ui/`. Split CSS by area in `frontend/styles/`. Use `theme.css` tokens. Keep Linux opaque.
- Preserve ⌘/Ctrl shortcuts, visible focus, icon labels, 28 px targets, 4.5:1 contrast and reduced motion.
- Check both themes at 800 × 600 and wider, including empty and error states. Hide missing data.

## Verification

- Start with `wails3 dev` from the root. Use Node 24 and versions from `go.mod`.
- In `frontend/`, run `npm run lint && npm run check && npm test && npm run build`. Go embeds the build.
- At the root, run `go mod verify && go vet ./... && go test -race ./...`. On macOS add `-tags private_mac_apis` to vet and test.
- Follow [VERSION.md](VERSION.md) for releases.
