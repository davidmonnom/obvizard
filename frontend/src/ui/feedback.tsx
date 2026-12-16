import { useCallback, useEffect, useRef, useState } from "react";
import { useFeedback, useNotices } from "../app";
import { Icon } from "./icon";

export interface Notice {
    text: string;
    done?: boolean;
    onEnd?: () => void;
    undo?: () => void;
}

/**
 * The error banner and the toast, with what changes them. `warn`, `notify` and `dismiss` keep the
 * same identity, so what only calls them doesn't render again when a toast comes or goes.
 */
export function useFeedbackState() {
    const [error, warn] = useState("");
    const [notice, setNotice] = useState<Notice>();
    const pending = useRef<Notice | undefined>(undefined);

    const dismiss = useCallback((undo = false) => {
        const previous = pending.current;
        pending.current = undefined;
        setNotice(undefined);
        if (undo) {
            previous?.undo?.();
        } else {
            previous?.onEnd?.();
        }
    }, []);

    const notify = useCallback(
        (next: Notice) => {
            dismiss();
            pending.current = next;
            setNotice(next);
        },
        [dismiss]
    );

    useEffect(() => {
        if (!notice) {
            return;
        }
        const finish = () => dismiss();
        const id = window.setTimeout(finish, 4000);
        window.addEventListener("beforeunload", finish);
        return () => {
            window.clearTimeout(id);
            window.removeEventListener("beforeunload", finish);
        };
    }, [notice, dismiss]);

    return { error, warn, notice, notify, dismiss };
}

export function Toasts() {
    const { notice } = useNotices();
    const { dismiss } = useFeedback();
    return (
        <div id="toasts" className="toasts" role="status" aria-live="polite">
            {notice && (
                <div className="toast">
                    {notice.done && <Icon name="check" className="toast-icon" />}
                    <span className="toast-text">{notice.text}</span>
                    {notice.undo && (
                        <button className="toast-action" onClick={() => dismiss(true)}>
                            Undo
                        </button>
                    )}
                </div>
            )}
        </div>
    );
}
