import { useLayoutEffect, useRef, type ReactNode } from "react";
import { useShell, useShellActions } from "../app";

interface Props {
    id?: string;
    className?: string;
    title: string;
    description?: string;
    cancel: () => void;
    children: ReactNode;
}

export function Dialog({ id, className, title, description, cancel, children }: Props) {
    const ref = useRef<HTMLDialogElement>(null);

    useLayoutEffect(() => {
        const dialog = ref.current!;
        dialog.showModal();
        dialog.querySelector<HTMLElement>("[data-focus]")?.focus();
        return () => dialog.close();
    }, []);
    return (
        <dialog
            id={id}
            ref={ref}
            className={className}
            aria-labelledby={title}
            aria-describedby={description}
            onCancel={(event) => {
                event.preventDefault();
                cancel();
            }}
        >
            {children}
        </dialog>
    );
}

export function Confirmation() {
    const { question } = useShell();
    const { answer } = useShellActions();
    if (!question) {
        return null;
    }

    return (
        <Dialog
            id="confirm-review"
            title="confirm-review-title"
            description="confirm-review-description"
            cancel={() => answer(false)}
        >
            <form onSubmit={(event) => event.preventDefault()}>
                <header className="dialog-header">
                    <div>
                        <h2 id="confirm-review-title">{question.title}</h2>
                        <p id="confirm-review-description">{question.description}</p>
                    </div>
                </header>
                <footer className="dialog-actions">
                    <button
                        type="button"
                        className="button secondary"
                        onClick={() => answer(false)}
                    >
                        Cancel
                    </button>
                    <button
                        type="button"
                        id="confirm-review-action"
                        className={`button ${question.tone}`}
                        onClick={() => answer(true)}
                    >
                        {question.action}
                    </button>
                </footer>
            </form>
        </Dialog>
    );
}
