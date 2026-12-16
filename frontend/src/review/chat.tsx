import {
    type KeyboardEvent,
    type SubmitEvent,
    useEffect,
    useLayoutEffect,
    useRef,
    useState,
    useSyncExternalStore,
} from "react";
import { ChatService, ChatStatus } from "../../bindings/obvizard/internal/app";
import { useFeedback, useLimits, usePreferences } from "../app";
import { Dialog } from "../dialogs/dialog";
import { toolCall } from "../lib/activity";
import { shortNameOf } from "../lib/assistant";
import { type ChatMessage, type ChatTurn, Conversation, isAnswering } from "../lib/chat";
import { errorMessage } from "../lib/errors";
import { copyText } from "../lib/report";
import { Alert } from "../ui/common";
import { Markdown } from "./markdown";
import { describeConsumption, isConsumption } from "../lib/consumption";

const suggestions = [
    "Why does the first finding matter?",
    "What did you check besides the findings?",
    "Which files did you read, and why?",
];

/** What the assistant is doing, in a few words, while no text has come yet. */
function liveStatus(turn: ChatTurn, agent: string): string {
    const last = turn.activity?.at(-1) ?? "";
    if (turn.status === ChatStatus.ChatPreparing) {
        return last.startsWith("Preparing the code") ? "Preparing the code…" : "Getting ready…";
    }
    const call = toolCall(last);
    if (call) {
        return call.verb === "read"
            ? `Reading ${call.target || "a file"}…`
            : `Searching ${call.target || "the code"}…`;
    }
    if (last.startsWith("Starting the conversation again")) {
        return "Starting again from the report…";
    }
    return `${agent} is thinking…`;
}

function Question({ text }: { text: string }) {
    return (
        <li className="chat-message" data-role="user">
            <p className="chat-question">{text}</p>
        </li>
    );
}

function Answer({ message, agent }: { message: ChatMessage; agent: string }) {
    return (
        <li className="chat-message" data-role="assistant">
            {message.restarted && (
                <p className="chat-note">
                    {`${agent} no longer had the conversation of the review, so it started a new one from the report.`}
                </p>
            )}
            <Markdown text={message.text} />
            {message.stopped && <p className="chat-note">You stopped this answer.</p>}
            {isConsumption(message.usage) && (
                <p className="chat-usage">{describeConsumption(message.usage)}</p>
            )}
        </li>
    );
}

function Live({ turn, agent }: { turn: ChatTurn; agent: string }) {
    return (
        <>
            {turn.question && <Question text={turn.question.text} />}
            {isAnswering(turn) && (
                <li className="chat-message" data-role="assistant" aria-busy="true">
                    {turn.text ? <Markdown text={turn.text} /> : null}
                    <p className="chat-live" aria-live="polite">
                        <span className="chat-pulse" aria-hidden="true" />
                        {turn.text ? `${agent} is writing…` : liveStatus(turn, agent)}
                    </p>
                </li>
            )}
        </>
    );
}

function Empty({ agent, ask }: { agent: string; ask: (text: string) => void }) {
    return (
        <div className="chat-empty">
            <h2 className="section-title">{`Ask ${agent} about this review`}</h2>
            <p className="quiet">
                {`${agent} continues the conversation that wrote the report, with the same code, still read-only.`}
            </p>
            <div className="chat-suggestions">
                {suggestions.map((text) => (
                    <button key={text} className="button secondary small" onClick={() => ask(text)}>
                        {text}
                    </button>
                ))}
            </div>
        </div>
    );
}

function TerminalDialog({
    conversation,
    agent,
    close,
}: {
    conversation: string;
    agent: string;
    close: () => void;
}) {
    const preferences = usePreferences();
    const feedback = useFeedback();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    async function launch(open: boolean) {
        setBusy(true);
        setError("");
        try {
            const result = await ChatService.ContinueInTerminal({
                conversation,
                workspace: preferences.config,
                effort: preferences.effort,
                open,
            });
            if (!result.opened) {
                await copyText(result.command);
            }
            close();
            feedback.notify({
                text: result.opened
                    ? `${agent} is open in a terminal.`
                    : open
                      ? "No terminal could be opened. The command is copied: paste it in your terminal."
                      : "Command copied. Paste it in your terminal.",
                done: true,
            });
        } catch (failure) {
            setError(errorMessage(failure, "Obvizard couldn't prepare the conversation."));
        } finally {
            setBusy(false);
        }
    }

    return (
        <Dialog
            id="chat-terminal"
            title="chat-terminal-title"
            description="chat-terminal-description"
            cancel={() => !busy && close()}
        >
            <form onSubmit={(event) => event.preventDefault()}>
                <header className="dialog-header">
                    <div>
                        <h2 id="chat-terminal-title">Continue in a terminal?</h2>
                        <p id="chat-terminal-description">
                            {`${agent} opens in the folder of this check, with the same conversation and read-only tools. It runs outside Obvizard's sandbox, with your usual permissions. Messages you send there don't appear in this tab.`}
                        </p>
                    </div>
                </header>
                {error && (
                    <p className="field-status" data-kind="error" role="alert">
                        {error}
                    </p>
                )}
                <footer className="dialog-actions">
                    <button
                        type="button"
                        className="button secondary"
                        disabled={busy}
                        onClick={close}
                    >
                        Cancel
                    </button>
                    <button
                        type="button"
                        className="button secondary"
                        disabled={busy}
                        onClick={() => void launch(false)}
                    >
                        Copy the command
                    </button>
                    <button
                        type="button"
                        className="button primary"
                        data-focus
                        disabled={busy}
                        onClick={() => void launch(true)}
                    >
                        {busy ? "Preparing the code…" : "Open a terminal"}
                    </button>
                </footer>
            </form>
        </Dialog>
    );
}

/** Keeps the newest message in view while the person is reading at the bottom. */
function useStickToBottom(dependency: unknown) {
    const end = useRef<HTMLDivElement>(null);
    const following = useRef(true);

    useEffect(() => {
        const scroller = end.current?.closest(".detail-result");
        if (!scroller) {
            return;
        }
        const track = () => {
            following.current =
                scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 80;
        };
        scroller.addEventListener("scroll", track, { passive: true });
        return () => scroller.removeEventListener("scroll", track);
    }, []);

    useLayoutEffect(() => {
        if (following.current) {
            end.current?.scrollIntoView({ block: "end" });
        }
    }, [dependency]);

    return end;
}

export function Chat({ conversation }: { conversation: string }) {
    const preferences = usePreferences();
    const limits = useLimits();
    const [session] = useState(() => new Conversation(conversation));
    const view = useSyncExternalStore(session.subscribe, session.getSnapshot);
    const [text, setText] = useState("");
    const [terminal, setTerminal] = useState(false);
    const input = useRef<HTMLTextAreaElement>(null);
    const agent = shortNameOf(view.agent) || "The assistant";
    const turn = view.turn;
    const answering = isAnswering(turn);
    const end = useStickToBottom(`${view.messages.length}:${turn?.text.length}:${turn?.status}`);

    useEffect(() => session.connect(), [session]);

    // A message that got no answer comes back to the composer, once.
    useEffect(() => {
        if (view.unsent) {
            setText((current) => current || view.unsent!);
            session.takeUnsent();
            input.current?.focus();
        }
    }, [view.unsent, session]);

    function send(message = text) {
        if (!message.trim() || answering) {
            return;
        }
        setText("");
        void session.send(message, preferences.config, preferences.effort);
    }

    function onSubmit(event: SubmitEvent<HTMLFormElement>) {
        event.preventDefault();
        send();
    }

    function onKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
        if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
            event.preventDefault();
            send();
        } else if (event.key === "Escape") {
            event.currentTarget.blur();
        }
    }

    if (view.loading) {
        return <p className="activity-empty">Opening the conversation…</p>;
    }
    if (view.unavailable) {
        return (
            <Alert icon="alert" title="This conversation isn't available" text={view.unavailable} />
        );
    }

    const empty = view.messages.length === 0 && !turn?.question && !answering;
    return (
        <div className="chat">
            <div className="chat-head">
                <p className="quiet">
                    {`${agent} answers from the review it wrote and can read the code again. It can't change anything.`}
                </p>
                <button
                    className="button secondary small"
                    disabled={!view.resumable || answering}
                    title={
                        view.resumable
                            ? `Continue this conversation with ${agent} in a terminal`
                            : "Send a message here first: there is no conversation to continue yet."
                    }
                    onClick={() => setTerminal(true)}
                >
                    Continue in terminal
                </button>
            </div>

            {empty ? (
                <Empty agent={agent} ask={(suggestion) => send(suggestion)} />
            ) : (
                <ol className="chat-log" aria-label="Conversation">
                    {view.messages.map((message) =>
                        message.role === "user" ? (
                            <Question key={message.id} text={message.text} />
                        ) : (
                            <Answer key={message.id} message={message} agent={agent} />
                        )
                    )}
                    {turn && <Live turn={turn} agent={agent} />}
                </ol>
            )}

            {turn?.status === ChatStatus.ChatError && (
                <Alert
                    icon="alert"
                    title={`${agent} couldn't answer`}
                    text={turn.error || "Something went wrong. Try again."}
                />
            )}
            {turn?.status === ChatStatus.ChatCancelled && !turn.answer && (
                <p className="chat-note">You stopped this answer before it began.</p>
            )}

            <form className="chat-composer" onSubmit={onSubmit}>
                <label htmlFor="chat-input" className="visually-hidden">
                    {`Message to ${agent}`}
                </label>
                <textarea
                    id="chat-input"
                    ref={input}
                    rows={2}
                    maxLength={limits.chatMessage}
                    placeholder={`Ask ${agent} about this review`}
                    value={text}
                    onChange={(event) => setText(event.target.value)}
                    onKeyDown={onKeyDown}
                />
                {answering ? (
                    <button
                        type="button"
                        className="button secondary"
                        disabled={view.stop === "pending"}
                        onClick={() => void session.cancel()}
                    >
                        {view.stop === "pending"
                            ? "Stopping…"
                            : view.stop === "failed"
                              ? "Retry stop"
                              : "Stop"}
                    </button>
                ) : (
                    <button type="submit" className="button primary" disabled={!text.trim()}>
                        Send
                    </button>
                )}
            </form>
            <div ref={end} />
            {terminal && (
                <TerminalDialog
                    conversation={conversation}
                    agent={agent}
                    close={() => setTerminal(false)}
                />
            )}
        </div>
    );
}
