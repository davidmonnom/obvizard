// 24px grid adapted from Pixelarticons 2.4.2 (MIT, public/licenses/Pixelarticons.txt).
const circle = (
    <path d="M6 2h12v2H6zm0 18h12v2H6zM2 6h2v12H2zm18 0h2v12h-2zm-2-2h2v2h-2zm0 14h2v2h-2zM4 4h2v2H4zm0 14h2v2H4z" />
);

const paths = {
    pull: (
        <path d="M4 10h4V8H4zm0-6h4V2H4zM2 8h2V4H2zm6 0h2V4H8zm8 14h4v-2h-4zm0-6h4v-2h-4zm-2 4h2v-4h-2zm6 0h2v-4h-2zM12 7h5V5h-5zM5 22h2V12H5z" />
    ),
    chevron: <path d="M9 17h2v-2h2v-2h2v-2h-2V9h-2V7H9v10Z" />,
    chevronDown: <path d="M17 9v2h-2v2h-2v2h-2v-2H9v-2H7V9h10Z" />,
    rerun: (
        <>
            <path d="M16 4h2v6h-2zm-2-2h2v2h-2zm0 2h2v8h-2zM4 8H2v5h2z" />
            <path d="M4 6h16v2H4zm4 14H6v-6h2zm2 2H8v-2h2zm0-2H8v-8h2zm10-4h2v-5h-2z" />
            <path d="M20 18H4v-2h16z" />
        </>
    ),
    more: <path d="M2 10h4v4H2zm8 0h4v4h-4zm8 0h4v4h-4z" />,
    read: (
        <>
            <path d="M6 4H4v16h2zm10-2H6v2h10zm4 4h-2v14h2zm-2 14H6v2h12zM16 4h2v2h-2zm-4 0h2v6h-2z" />
            <path d="M12 8h6v2h-6zm-4 8h8v2H8zm0-4h8v2H8zm0-4h2v2H8z" />
        </>
    ),
    search: (
        <path d="M22 22h-2v-2h2v2Zm-2-2h-2v-2h2v2Zm-6-2H6v-2h8v2Zm4 0h-2v-2h2v2ZM6 16H4v-2h2v2Zm10 0h-2v-2h2v2ZM4 14H2V6h2v8Zm14 0h-2V6h2v8ZM6 6H4V4h2v2Zm10 0h-2V4h2v2Zm-2-2H6V2h8v2Z" />
    ),
    external: (
        <>
            <path d="M11 5H5v2h6V5ZM5 7H3v12h2V7Zm12 12H5v2h12v-2Zm2-6h-2v6h2v-6Zm-8 0H9v2h2v-2Zm2-2h-2v2h2v-2Zm2-2h-2v2h2V9Zm2-2h-2v2h2V7Zm2-2h-2v2h2V5Zm2-2h-2v8h2V3Z" />
            <path d="M21 3h-8v2h8V3Z" />
        </>
    ),
    copy: (
        <path d="M8 6h12v2H8zM4 2h12v2H4zm2 6h2v12H6zM2 4h2v12H2zm6 16h12v2H8zM20 8h2v12h-2zm-4-4h2v2h-2zM4 16h2v2H4z" />
    ),
    sun: (
        <path d="M13 22h-2v-3h2v3Zm-6-3H5v-2h2v2Zm12 0h-2v-2h2v2Zm-4-2H9v-2h6v2Zm-6-2H7V9h2v6Zm8 0h-2V9h2v6ZM5 13H2v-2h3v2Zm17 0h-3v-2h3v2Zm-7-4H9V7h6v2ZM7 7H5V5h2v2Zm12 0h-2V5h2v2Zm-6-2h-2V2h2v3Z" />
    ),
    moon: (
        <path d="M18 22H8v-2h10v2ZM8 20H6v-2h2v2Zm12 0h-2v-2h2v2ZM6 18H4v-2h2v2Zm16 0h-2v-4h-2v-2h2v-2h2v8ZM4 16H2V6h2v10Zm14 0h-6v-2h6v2Zm-6-2h-2v-2h2v2Zm-2-2H8V6h2v6ZM6 6H4V4h2v2Zm8-2h-2v2h-2V4H6V2h8v2Z" />
    ),
    sliders: (
        <path d="M8 15H6v7H4v-7H2v-2h6v2Zm5 7h-2V11h2v11Zm9-5h-2v5h-2v-5h-2v-2h6v2Zm-2-4h-2V2h2v11ZM6 11H4V2h2v9Zm9-2H9V7h2V2h2v5h2v2Z" />
    ),
    shield: (
        <path d="M4 2h16v2H4zM2 4h2v10H2zm18 0h2v10h-2zM4 14h2v2H4zm2 2h2v2H6zm4 4h4v2h-4zm10-6h-2v2h2zm-2 2h-2v2h2zm-2 2h-2v2h2zm-6 0H8v2h2z" />
    ),
    bell: (
        <>
            <path d="M9 2h6v2H9zM7 4h2v2H7zm8 0h2v2h-2zM5 6h2v7H5zm12 0h2v7h-2zM3 13h2v4H3zm16 0h2v4h-2z" />
            <path d="M3 15h18v2H3zm5 3h2v2H8zm6 0h2v2h-2zm-4 2h4v2h-4z" />
        </>
    ),
    monitor: (
        <path d="M4 2h16v2H4zm0 14h16v2H4zM2 4h2v12H2zm18 0h2v12h-2zm-9 14h2v2h-2zm-3 2h8v2H8z" />
    ),
    check: (
        <path d="M10 18H8v-2h2v2Zm-2-2H6v-2h2v2Zm4-2v2h-2v-2h2Zm-6 0H4v-2h2v2Zm8 0h-2v-2h2v2Zm2-2h-2v-2h2v2Zm2-2h-2V8h2v2Zm2-2h-2V6h2v2Z" />
    ),
    clock: (
        <path d="M6 2h12v2H6zM2 6h2v12H2zm18 0h2v12h-2zm-2-2h2v2h-2zM4 4h2v2H4zm2 18h12v-2H6zm12-2h2v-2h-2zM4 20h2v-2H4zm7-14h2v7h-2zm2 7h2v2h-2zm2 2h2v2h-2z" />
    ),
    key: (
        <path d="M11 18H3V16H11V18ZM23 15H21V18H17V16H19V13H21V11H11V8H13V9H23V15ZM3 16H1V8H3V16ZM17 16H15V15H13V16H11V13H17V16ZM9 14H5V10H9V14ZM11 8H3V6H11V8Z" />
    ),
    close: (
        <path d="M7 19H5V17H7V19ZM19 19H17V17H19V19ZM9 15V17H7V15H9ZM17 17H15V15H17V17ZM11 15H9V13H11V15ZM15 15H13V13H15V15ZM13 13H11V11H13V13ZM11 11H9V9H11V11ZM15 11H13V9H15V11ZM9 9H7V7H9V9ZM17 9H15V7H17V9ZM7 7H5V5H7V7ZM19 7H17V5H19V7Z" />
    ),
    plus: <path d="M13 11h7v2h-7v7h-2v-7H4v-2h7V4h2v7Z" />,
    dot: <path d="M9 9h6v6H9z" />,
    alert: (
        <>
            {circle}
            <path d="M11 6h2v8h-2zm0 10h2v2h-2z" />
        </>
    ),
    checkCircle: (
        <>
            {circle}
            <path d="M7 11h2v2H7zm2 2h2v2H9zm2-2h2v2h-2zm2-2h2v2h-2zm2-2h2v2h-2z" />
        </>
    ),
    partial: (
        <>
            {circle}
            <path d="M12 4h6v2h2v12h-2v2h-6z" />
        </>
    ),
    offline: (
        <path d="M2 2h2v2H2zm2 2h2v2H4zm2 2h2v2H6zm2 2h2v2H8zm2 2h2v2h-2zm2 2h2v2h-2zm2 2h2v2h-2zm2 2h2v2h-2zm2 2h2v2h-2zm2 2h2v2h-2zM9 4h8v2H9zm8 2h2v2h-2zm2 2h2v2h-2zm2 2h2v2h-2zM3 8h2v2H3zm-2 2h2v2H1zm5 1h2v2H6zm-2 2h2v2H4zm10-4h2v2h-2zm2 2h2v2h-2zm2 2h2v2h-2zM9 15h4v2H9zm2 4h2v2h-2z" />
    ),
} as const;

export type IconName = keyof typeof paths;

interface Props {
    name: IconName;
    className?: string;
    size?: 12 | 14 | 16 | 18 | 20;
    label?: string;
}

export function Icon({ name, className = "", size = 16, label }: Props) {
    return (
        <svg
            viewBox="0 0 24 24"
            width={size}
            height={size}
            fill="currentColor"
            shapeRendering="crispEdges"
            className={("icon " + className).trim()}
            role={label ? "img" : undefined}
            aria-label={label}
            aria-hidden={!label || undefined}
        >
            {paths[name]}
        </svg>
    );
}
