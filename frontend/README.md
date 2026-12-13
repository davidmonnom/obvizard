# Obvizard frontend

Run `wails3 dev` from the repository root to generate the native bindings and start the app. Run the npm commands below from `frontend/`.

## Where to make changes

| Area | Files |
| --- | --- |
| Startup, layout and keyboard shortcuts | [main.tsx](src/main.tsx), [app.ts](src/app.ts) |
| Sidebar, search and assistant usage | [sidebar/](src/sidebar), [use_checks.ts](src/use_checks.ts) |
| Findings, activity and source details | [review/](src/review) |
| Adding, confirming and starting checks | [dialogs/](src/dialogs) |
| Workspace, appearance and downloaded code | [settings/](src/settings) |
| Shared controls and icons | [ui/](src/ui) |
| Shared logic, formatting, hooks and library adapters | [lib/](src/lib) |
| Repository-specific behavior | [addons/](src/addons) |
| Themes and styles by UI area | [styles/](styles), loaded in the order defined in [index.css](styles/index.css) |
| Fonts and wizard artwork | [public/](public) |

Go owns running checks and SQLite persistence. [ReviewQueue](src/lib/reviews.ts) tracks native events by job ID and generation. React subscribes when the view mounts and disconnects on cleanup. TanStack Query manages native reads and mutations. Each approval dialog uses a fresh preview and cancels outstanding work when closed.

## Local checks

- `npm run format` fixes braces and applies Prettier.
- `npm run lint` checks formatting, braces and React hooks.
- `npm run check` type-checks the UI against the generated Wails bindings.
- `npm test` runs the regression suite with simulated native services.
- `npm run build` generates the production assets embedded by Go.

Use named exports, snake_case file names, four spaces, double quotes and braces on all control statements. Keep generated files in `bindings/` and `dist/` out of source control.
