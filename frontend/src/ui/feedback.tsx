import { useEffect, useRef, useState } from "react";
import { Icon } from "./icon";

interface Notice {
    text: string;
    done?: boolean;
    onEnd?: () => void;
    undo?: () => void;
}

export function useFeedback() {
    const [error, warn] = useState("");
    const [notice, setNotice] = useState<Notice>();
    const pending = useRef<Notice | undefined>(undefined);

    function dismiss(undo = false) {
        const previous = pending.current;
        pending.current = undefined;
        setNotice(undefined);
        if (undo) {
            previous?.undo?.();
        } else {
            previous?.onEnd?.();
        }
    }

    function notify(next: Notice) {
        dismiss();
        pending.current = next;
        setNotice(next);
    }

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
    }, [notice]);

    const toasts = (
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
    return { error, warn, notify, dismiss, toasts };
}
