import type { ReactNode } from "react";
import { Wizard } from "./wizard";

export function Brand({ children }: { children?: ReactNode }) {
    return (
        <div className="brand">
            <Wizard size={48} className="brand-mark" />
            <span className="brand-text">
                <span className="brand-name" title="Obvizard: catch the obvious before you review.">
                    Obvizard
                </span>
                {/* From build/config.yml, read when the frontend is built: see VERSION.md. */}
                <span className="brand-release">
                    {__APP_VERSION__ && (
                        <span className="brand-version" aria-label={`Version ${__APP_VERSION__}`}>
                            v{__APP_VERSION__}
                        </span>
                    )}
                    {children}
                </span>
            </span>
            <span className="brand-sparkles sparkles" aria-hidden="true">
                <svg className="sparkle" data-tone="gold" viewBox="0 0 24 24">
                    <path d="M12 1.9l2.9 7.2 7.2 2.9-7.2 2.9-2.9 7.2-2.9-7.2-7.2-2.9 7.2-2.9z" />
                </svg>
                <svg className="sparkle sparkle-dot" data-tone="violet" viewBox="0 0 24 24">
                    <circle cx="12" cy="12" r="12" />
                </svg>
            </span>
        </div>
    );
}

export function Sparkles() {
    return (
        <div className="sparkles content-sparkles" aria-hidden="true">
            <svg
                className="sparkle"
                data-tone="gold"
                style={{ top: 28, right: 40, width: 22 }}
                viewBox="0 0 24 24"
            >
                <path d="M12 1.9l2.9 7.2 7.2 2.9-7.2 2.9-2.9 7.2-2.9-7.2-7.2-2.9 7.2-2.9z" />
            </svg>
            <svg
                className="sparkle"
                data-tone="violet"
                style={{ top: 72, right: 22, width: 11 }}
                viewBox="0 0 24 24"
            >
                <path d="M12 1.9l2.9 7.2 7.2 2.9-7.2 2.9-2.9 7.2-2.9-7.2-7.2-2.9 7.2-2.9z" />
            </svg>
            <svg
                className="sparkle sparkle-dot"
                data-tone="coral"
                style={{ top: 46, right: 92, width: 7 }}
                viewBox="0 0 24 24"
            >
                <circle cx="12" cy="12" r="12" />
            </svg>
            <svg
                className="sparkle"
                data-tone="gold"
                style={{ bottom: 36, left: 24, width: 16 }}
                viewBox="0 0 24 24"
            >
                <path d="M12 1.9l2.9 7.2 7.2 2.9-7.2 2.9-2.9 7.2-2.9-7.2-7.2-2.9 7.2-2.9z" />
            </svg>
            <svg
                className="sparkle sparkle-dot"
                data-tone="violet"
                style={{ bottom: 72, left: 44, width: 6 }}
                viewBox="0 0 24 24"
            >
                <circle cx="12" cy="12" r="12" />
            </svg>
        </div>
    );
}

export function Skeleton() {
    return (
        <>
            <div className="skeleton-page" aria-hidden="true">
                <span className="skeleton skeleton-title"></span>
                <span className="skeleton-row">
                    <span className="skeleton skeleton-chip"></span>
                    <span className="skeleton skeleton-chip"></span>
                    <span className="skeleton skeleton-chip short"></span>
                </span>
                <span className="skeleton-card skeleton-verdict">
                    <span className="skeleton skeleton-tile"></span>
                    <span className="skeleton-lines">
                        <span className="skeleton skeleton-line wide"></span>
                        <span className="skeleton skeleton-line soft"></span>
                        <span className="skeleton skeleton-line soft short"></span>
                    </span>
                </span>
                <span className="skeleton-card">
                    <span className="skeleton-row">
                        <span className="skeleton skeleton-dot"></span>
                        <span className="skeleton skeleton-chip"></span>
                    </span>
                    <span className="skeleton skeleton-line wide"></span>
                    <span className="skeleton skeleton-line soft"></span>
                </span>
            </div>
            <p className="visually-hidden">Loading your checks…</p>
        </>
    );
}
