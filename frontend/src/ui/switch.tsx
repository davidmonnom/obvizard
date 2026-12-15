import type { ReactNode } from "react";

/**
 * The app's one on/off control: a neutral key sliding in a groove. The theme toggle puts its
 * sun and moon on the key; a plain setting leaves it empty and fills the groove with the accent
 * when on. A button, so a <label> around it names it and clicking the label text toggles it.
 */
export function Switch({
    checked,
    onChange,
    id,
    label,
    title,
    tinted,
    size,
    children,
}: {
    checked: boolean;
    onChange: (checked: boolean) => void;
    id?: string;
    /** Only when no <label> names it. */
    label?: string;
    title?: string;
    /** Fill the groove with the accent while on. */
    tinted?: boolean;
    /** "small" for a setting inside a card; the default matches the 32px controls. */
    size?: "small";
    children?: ReactNode;
}) {
    return (
        <button
            type="button"
            id={id}
            className="switch"
            role="switch"
            aria-checked={checked}
            aria-label={label}
            title={title}
            data-tinted={tinted || undefined}
            data-size={size}
            onClick={() => onChange(!checked)}
        >
            <span className="switch-thumb">{children}</span>
        </button>
    );
}
