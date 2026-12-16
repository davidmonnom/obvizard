import type { CSSProperties, ReactNode } from "react";
import { useVersion } from "../app";
import { AppIcon } from "./wizard";

/**
 * The app's name at the top of the sidebar, compact like a native app's: the app icon carries
 * the character, the name is set like a page title, and the version and update link sit below.
 */
export function Brand({ children }: { children?: ReactNode }) {
    const version = useVersion();
    return (
        <div className="brand">
            <AppIcon className="brand-mark" />
            <span className="brand-text">
                <span className="brand-name" title="Obvizard: catch the obvious before you review.">
                    Obvizard
                </span>
                {/* From build/config.yml, as Go read it: see VERSION.md. */}
                <span className="brand-release">
                    {version && (
                        <span className="brand-version" aria-label={`Version ${version}`}>
                            v{version}
                        </span>
                    )}
                    {children}
                </span>
            </span>
        </div>
    );
}

function Sparkle({
    tone,
    dot,
    style,
}: {
    tone: "gold" | "violet" | "coral";
    dot?: boolean;
    style?: CSSProperties;
}) {
    return (
        <svg
            className={dot ? "sparkle sparkle-dot" : "sparkle"}
            data-tone={tone}
            style={style}
            viewBox="0 0 9 9"
        >
            {dot ? (
                <rect width="9" height="9" />
            ) : (
                <path d="M4 0h1v2h1v1h1v1h2v1H7v1H6v1H5v2H4V7H3V6H2V5H0V4h2V3h1V2h1z" />
            )}
        </svg>
    );
}

export function Sparkles() {
    return (
        <div className="sparkles content-sparkles" aria-hidden="true">
            <Sparkle tone="gold" style={{ top: 28, right: 40, width: 18 }} />
            <Sparkle tone="violet" style={{ top: 72, right: 22, width: 9 }} />
            <Sparkle tone="coral" dot style={{ top: 46, right: 92, width: 6 }} />
            <Sparkle tone="gold" style={{ bottom: 36, left: 24, width: 14 }} />
            <Sparkle tone="violet" dot style={{ bottom: 72, left: 44, width: 5 }} />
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
