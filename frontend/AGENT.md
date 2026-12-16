# Obvizard frontend

Run `wails3 dev` from the repository root to generate the native bindings and start the app. Run the npm commands below from `frontend/`.

## Where to make changes

| Area | Files |
| --- | --- |
| Startup and layout | [main.tsx](src/main.tsx) |
| Shared state by area, dialogs and keyboard shortcuts | [app.ts](src/app.ts) (contexts and hooks), [providers.tsx](src/providers.tsx) |
| Sidebar, search and assistant usage | [sidebar/](src/sidebar), [use_checks.ts](src/use_checks.ts) |
| Findings, activity and source details | [review/](src/review) |
| Adding, confirming and starting checks | [dialogs/](src/dialogs) |
| Workspace, appearance and downloaded code | [settings/](src/settings) |
| Shared controls and icons | [ui/](src/ui) |
| Shared logic, formatting, hooks and library adapters | [lib/](src/lib) |
| Repository-specific behavior | [addons/](src/addons) |
| Themes and styles by UI area | [styles/](styles), loaded in the order defined in [index.css](styles/index.css) |
| Fonts and third-party licences | [public/](public) |

Go owns running checks and SQLite persistence, saved reports included: a check is done once its report is in the database. The page saves only the choices made on findings, and carries them to the next report. [ReviewQueue](src/lib/reviews.ts) tracks native events by job ID and generation. It and [Conversation](src/lib/chat.ts) are stores outside React, read with `useSyncExternalStore`: every change publishes new objects and never changes a published one. React subscribes when the view mounts and disconnects on cleanup. TanStack Query manages native reads and mutations. Each approval dialog uses a fresh preview and cancels outstanding work when closed.

State is shared one context per area ([app.ts](src/app.ts)): feedback, preferences, checks, and the shell of pages and dialogs. Read the narrowest one, so a progress message of a check doesn't render Settings again. Keep the functions of `useFeedback` stable.

## Local checks

- `npm run format` fixes braces and applies Prettier.
- `npm run lint` checks formatting, braces and React hooks.
- `npm run check` type-checks the UI against the generated Wails bindings.
- `npm test` runs the regression suite with simulated native services.
- `npm run build` generates the production assets embedded by Go.

Use named exports, snake_case file names, four spaces, double quotes and braces on all control statements. Keep generated files in `bindings/` and `dist/` out of source control.

## Design guidelines

Keep pull requests and code easy to scan. Use pixel art for the wizard, icons, selection markers and occasional sparkles in empty margins.

### Layout and appearance

- Keep styles in the matching [area stylesheet](styles/index.css). Reuse [theme tokens](styles/theme.css) across light and dark modes and all six accents. Keep every accent away from red, amber and green, which mean severity.
- Align the toolbar, tabs and content on the same centred column, up to 880 px wide. Keep it steady when a scrollbar appears. Use container queries to adapt to the 240–400 px sidebar.
- Use Inter at 14/20 px for body text, Bricolage Grotesque for page titles, IBM Plex Mono for code and Pixelify Sans for sidebar branding.
- Use 8 px corners on cards, menus and dialogs, 6 px (`--radius-control`) on buttons and fields, and pill shapes only for badges, tags, filters and switches. Apply the 2 px hard shadows to primary actions and key cards. Reserve `--shadow-float` for menus, dialogs and toasts.
- Keep [window transparency](styles/layout.css) specific to macOS. Preserve an opaque reading area and respect reduced transparency and increased contrast. Linux stays opaque.

### Interaction and feedback

- Reuse [pixel icons](src/ui/icon.tsx) and [shared controls](src/ui/common.tsx). Give icon-only buttons an accessible name and tooltip. Keep targets at least 28 px, text contrast at least 4.5:1 and keyboard focus visible.
- Use the accent for actions and selection. Pair severity colours with words. Use tinted badges in dark mode and a dot with text in the sidebar.
- Keep one finding open at most. The triangle follows the active finding on click or keyboard navigation. A/Z move between findings, C copies the active one and R switches the report to what the assistant wrote. Show ⌘ on macOS and Ctrl on Linux.
- Keep mana bars continuous. Shimmer only inside the fill and stop at a reached limit. Use `--fast` and `--slow` for transitions and honour [reduced motion](styles/motion.css).

Before shipping, check both themes at 800 × 600 and at a wider size. Resize the sidebar, navigate by keyboard and try long titles, loading, empty and error states. Hide unavailable data.
