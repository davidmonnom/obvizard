import { Events } from "@wailsio/runtime";
import { ChatState as ChatStateEvent, ChatText as ChatTextEvent } from "../../bindings/events";
import { ChatService, ChatStatus } from "../../bindings/obvizard/internal/app";
import type { ChatTurn, WorkspaceConfig } from "../../bindings/obvizard/internal/app";
import type { Effort } from "../../bindings/obvizard/internal/review";
import type { ChatMessage } from "../../bindings/obvizard/internal/storage";

export type { ChatMessage, ChatTurn };

export function isAnswering(turn?: ChatTurn) {
    return turn?.status === ChatStatus.ChatPreparing || turn?.status === ChatStatus.ChatRunning;
}

/** A conversation about one finished check, as the Chat tab shows it. */
export interface ChatView {
    loading: boolean;
    /** Why the conversation couldn't be opened. */
    unavailable?: string;
    /** The assistant's program name, such as "Codex". */
    agent: string;
    /** Whether the assistant has a conversation to continue in a terminal. */
    resumable: boolean;
    messages: ChatMessage[];
    /** The answer being written, or the last one that ended without an answer. */
    turn?: ChatTurn;
    stop?: "pending" | "failed";
    /** A message that got no answer, to put back in the composer once. */
    unsent?: string;
}

/**
 * Follows a conversation: its saved messages, then the answer being written, from the backend's
 * events. The backend owns the answer: it keeps going when the page reloads.
 *
 * A conversation is a store outside React: `subscribe` and `getSnapshot` are for
 * useSyncExternalStore, and every change publishes a new view, never a changed one.
 */
export class Conversation {
    private current: ChatView = { loading: true, agent: "", resumable: false, messages: [] };
    private readonly listeners = new Set<() => void>();
    private sequence = 0;
    private starting?: Promise<void>;
    private readonly finished = new Set<string>();

    constructor(readonly id: string) {}

    /** The conversation as last published. */
    get view(): ChatView {
        return this.current;
    }

    readonly subscribe = (listener: () => void) => {
        this.listeners.add(listener);
        return () => {
            this.listeners.delete(listener);
        };
    };

    readonly getSnapshot = () => this.current;

    connect() {
        // Keep live progress when the history request returns an older snapshot.
        let heard = false;
        let ended = false;
        const offState = Events.On(ChatStateEvent, ({ data }) => {
            if (data?.conversation === this.id) {
                heard = true;
                ended ||= !isAnswering(data);
                this.receive(data);
            }
        });
        const offText = Events.On(ChatTextEvent, ({ data }) => {
            const turn = this.view.turn;
            if (
                data?.conversation === this.id &&
                turn?.turnId === data.turnId &&
                isAnswering(turn)
            ) {
                this.update({ turn: { ...turn, text: turn.text + data.delta } });
            }
        });
        let current = true;
        ChatService.ChatHistory(this.id)
            .then((history) => {
                if (!current) {
                    return;
                }
                const messages = history.messages ?? [];
                const known = new Set(messages.map((message) => message.id));
                // An in-flight event can arrive before history with the completed answer.
                const finishedInHistory =
                    history.turn &&
                    history.turn.turnId === this.view.turn?.turnId &&
                    !isAnswering(history.turn);
                const asked = finishedInHistory ? undefined : this.view.turn?.question?.id;
                this.update({
                    loading: false,
                    agent: history.agent,
                    resumable: ended ? this.view.resumable : history.resumable,
                    // Keep what the events added meanwhile.
                    messages: [
                        ...messages,
                        ...this.view.messages.filter((message) => !known.has(message.id)),
                    ].filter((message) => message.id !== asked),
                });
                // The answer can finish between reading the messages and reading the turn.
                if (history.turn && (!heard || finishedInHistory)) {
                    this.receive(history.turn);
                }
            })
            .catch((error: unknown) => {
                if (current) {
                    this.update({
                        loading: false,
                        unavailable:
                            error instanceof Error
                                ? error.message
                                : "Obvizard couldn't open this conversation.",
                    });
                }
            });
        return () => {
            current = false;
            offState();
            offText();
        };
    }

    /** Sends a message, answered at the effort configured in Settings, as checks are. */
    async send(text: string, workspace: WorkspaceConfig, effort: Effort) {
        const message = text.trim();
        if (!message || isAnswering(this.view.turn)) {
            return;
        }
        const turnId = `${Date.now()}-${++this.sequence}-${Math.random().toString(36).slice(2, 8)}`;
        // Shown at once; the backend's first event replaces it.
        this.update({
            unsent: undefined,
            stop: undefined,
            turn: {
                conversation: this.id,
                turnId,
                status: ChatStatus.ChatPreparing,
                question: { id: 0, role: "user", text: message, at: Date.now() },
                text: "",
                activity: [],
                resumable: false,
            },
        });
        try {
            this.starting = ChatService.SendChatMessage({
                conversation: this.id,
                turnId,
                message,
                workspace,
                effort,
            });
            await this.starting;
        } catch (error) {
            if (this.view.turn?.turnId === turnId && isAnswering(this.view.turn)) {
                this.finished.add(turnId);
                this.update({
                    stop: undefined,
                    unsent: message,
                    turn: {
                        ...this.view.turn,
                        status: ChatStatus.ChatError,
                        question: null,
                        error: error instanceof Error ? error.message : String(error),
                    },
                });
            }
        } finally {
            if (!this.view.turn || this.view.turn.turnId === turnId) {
                this.starting = undefined;
            }
        }
    }

    async cancel() {
        const turnId = this.view.turn?.turnId;
        if (!turnId || !isAnswering(this.view.turn) || this.view.stop === "pending") {
            return;
        }
        const active = () => this.view.turn?.turnId === turnId && isAnswering(this.view.turn);
        this.update({ stop: "pending" });
        try {
            // Stop is available as soon as the optimistic question appears.
            await this.starting;
            if (active()) {
                this.receive(await ChatService.CancelChat(this.id, turnId));
            }
        } catch {
            if (!active()) {
                return;
            }
            const history = await ChatService.ChatHistory(this.id).catch(() => null);
            if (!active()) {
                return;
            }
            if (history?.turn?.turnId === turnId && !isAnswering(history.turn)) {
                this.receive(history.turn);
            } else {
                this.update({ stop: "failed" });
            }
        }
    }

    /** The composer took the message back. */
    takeUnsent() {
        if (this.current.unsent !== undefined) {
            this.update({ unsent: undefined });
        }
    }

    private receive(turn: ChatTurn) {
        const shown = this.view.turn;
        // A finished turn leaves the live view. A late state must not bring it back.
        if (
            this.finished.has(turn.turnId) ||
            (shown && shown.turnId !== turn.turnId && isAnswering(shown))
        ) {
            return;
        }
        if (!isAnswering(turn)) {
            this.finished.add(turn.turnId);
        }
        if (turn.status === ChatStatus.ChatDone || (turn.answer && !isAnswering(turn))) {
            const saved = [turn.question, turn.answer].filter((message) => message != null);
            const known = new Set(this.view.messages.map((message) => message.id));
            this.update({
                messages: [
                    ...this.view.messages,
                    ...saved.filter((message) => !known.has(message.id)),
                ],
                // A stopped answer still shows that it was stopped, in its message.
                turn: undefined,
                stop: undefined,
                resumable: turn.resumable,
            });
            return;
        }
        const question = turn.question?.id;
        this.update({
            turn,
            stop: isAnswering(turn) ? this.view.stop : undefined,
            unsent: turn.unsent || this.view.unsent,
            // The turn shows its question, which may already be saved.
            messages: question
                ? this.view.messages.filter((message) => message.id !== question)
                : this.view.messages,
        });
    }

    private update(patch: Partial<ChatView>) {
        this.current = { ...this.current, ...patch };
        for (const listener of this.listeners) {
            listener();
        }
    }
}
