import type { ReactNode } from "react";
import { useClock } from "../lib/hooks";
import { exactTime, relativeTime } from "../lib/format";
import type { Tone } from "../lib/status";
import { Icon, type IconName } from "./icon";

export function Pill({ tone, children }: { tone?: Tone; children: ReactNode }) {
    return (
        <span className="pill" data-tone={tone || undefined}>
            {children}
        </span>
    );
}

export function ManaBar({
    value,
    label,
    status,
}: {
    value: number;
    label?: string;
    status?: string;
}) {
    const percent = Math.max(0, Math.min(100, value));
    return (
        <span
            className="mana-bar"
            data-status={status}
            role={label ? "progressbar" : undefined}
            aria-label={label}
            aria-valuenow={label ? percent : undefined}
            aria-hidden={!label || undefined}
        >
            <span className="mana-fill" style={{ width: percent + "%" }}>
                {/* A real element, not ::after: WebKit drops pseudo-element animations when the
                    fill's width changes, leaving the shine stuck in the middle. */}
                <span className="mana-shine" />
            </span>
        </span>
    );
}

export function Kbd({ children }: { children: string }) {
    return (
        <kbd className="kbd-hint" aria-hidden="true">
            {children}
        </kbd>
    );
}

export function Archive({
    message,
    label,
    children,
}: {
    message: string;
    label: string;
    children: ReactNode;
}) {
    return (
        <div className="archive">
            <p className="quiet">{message}</p>
            <details>
                <summary>{label}</summary>
                {children}
            </details>
        </div>
    );
}

export function Alert({
    icon,
    title,
    text,
    info,
    children,
}: {
    icon: IconName;
    title: string;
    text: string;
    info?: boolean;
    children?: ReactNode;
}) {
    return (
        <div className="error-card" data-kind={info ? "info" : "blocking"} role="alert">
            <span className="error-tile">
                <Icon name={icon} size={20} />
            </span>
            <div className="error-text">
                <strong>{title}</strong>
                <p>{text}</p>
            </div>
            {children && <div className="error-actions">{children}</div>}
        </div>
    );
}

export function RelativeTime({ at, className }: { at: number; className?: string }) {
    useClock(15000);
    return (
        <time className={className} dateTime={new Date(at).toISOString()} title={exactTime(at)}>
            {relativeTime(at)}
        </time>
    );
}
