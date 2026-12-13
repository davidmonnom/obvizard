import { useEffect, useEffectEvent, useState } from "react";

export function useClock(period?: number) {
    const [now, setNow] = useState(Date.now);

    useEffect(() => {
        if (!period) {
            return;
        }
        const id = window.setInterval(() => setNow(Date.now()), period);
        return () => window.clearInterval(id);
    }, [period]);
    return now;
}

export function useShortcut(handle: (event: KeyboardEvent) => void) {
    const listener = useEffectEvent(handle);

    useEffect(() => {
        const keydown = (event: KeyboardEvent) => {
            if (!event.defaultPrevented) {
                listener(event);
            }
        };
        document.addEventListener("keydown", keydown);
        return () => document.removeEventListener("keydown", keydown);
    }, []);
}

export function isTyping(event: KeyboardEvent) {
    return (
        event.target instanceof Element &&
        !!event.target.closest(
            "input,select,textarea,[contenteditable=true],[role=menu],[role=dialog],dialog"
        )
    );
}
