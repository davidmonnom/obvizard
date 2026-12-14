export const timeFormat = new Intl.DateTimeFormat("en-GB", {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
});
export const clockFormat = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit" });

const exactFormat = new Intl.DateTimeFormat("en-GB", {
    day: "numeric",
    month: "short",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
});
const dayFormat = new Intl.DateTimeFormat("en-GB", {
    day: "numeric",
    month: "short",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
});

/** "12 Dec 2026, 17:21:08", for a tooltip. */
export function exactTime(at: number): string {
    return exactFormat.format(at);
}

/** "12 Dec 2026, 17:21". */
export function dateTime(at: number): string {
    return dayFormat.format(at);
}

export function plural(count: number, one: string, many: string): string {
    return `${count} ${count === 1 ? one : many}`;
}

export function formatDuration(ms: number): string {
    const seconds = Math.max(0, Math.round(ms / 1000));
    if (seconds < 60) {
        return `${seconds} s`;
    }
    const minutes = Math.floor(seconds / 60);
    if (minutes < 60) {
        return seconds % 60 ? `${minutes} min ${seconds % 60} s` : `${minutes} min`;
    }
    return `${Math.floor(minutes / 60)} h ${minutes % 60} min`;
}

export function relativeTime(at: number): string {
    const seconds = Math.floor((Date.now() - at) / 1000);
    if (seconds < 10) {
        return "just now";
    }
    if (seconds < 60) {
        return `${seconds} s ago`;
    }
    const minutes = Math.floor(seconds / 60);
    if (minutes < 60) {
        return `${minutes} min ago`;
    }
    const hours = Math.floor(minutes / 60);
    if (hours < 24) {
        return `${hours} h ago`;
    }
    const days = Math.floor(hours / 24);
    return days === 1 ? "yesterday" : `${days} d ago`;
}

export function fileSize(bytes: number): string {
    if (bytes < 1 << 20) {
        return `${Math.max(1, Math.round(bytes / 1024))} KB`;
    }
    if (bytes < 1 << 30) {
        return `${Math.round(bytes / (1 << 20))} MB`;
    }
    return `${Number((bytes / (1 << 30)).toFixed(1))} GB`;
}

/** Shortens long names in the middle, keeping both ends: "18.0-pos_self_or…-rpka". */
export function middleEllipsis(text: string, max = 28): string {
    if (text.length <= max) {
        return text;
    }
    const tail = Math.floor((max - 1) / 3);
    return `${text.slice(0, max - 1 - tail)}…${text.slice(-tail)}`;
}
