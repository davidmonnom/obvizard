import { Events } from "@wailsio/runtime";
import { ChatState as ChatStateEvent, ChatText as ChatTextEvent } from "../../bindings/events";
import { ChatService, ChatStatus } from "../../bindings/obvizard/internal/app";
import type { ChatTurn, WorkspaceConfig } from "../../bindings/obvizard/internal/app";
import type { Effort } from "../../bindings/obvizard/internal/review";
import type { ChatMessage } from "../../bindings/obvizard/internal/storage";

export type { ChatMessage, ChatTurn };

/** The longest message the backend accepts, in characters. */
export const maxMessage = 20000;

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
    /** A message that got no answer, to put back in the composer once. */
    unsent?: string;
}

/**
 * Follows a conversation: its saved messages, then the answer being written, from the backend's
 * events. The backend owns the answer: it keeps going when the page reloads.
 */
export class Conversation {
    view: ChatView = { loading: true, agent: "", resumable: false, messages: [] };
    private sequence = 0;

    constructor(
        readonly id: string,
        private readonly changed: () => void
    ) {}

    connect() {
        // Events that come before the history are newer than it.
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
                // The turn an event already shows has its own question.
                const asked = this.view.turn?.question?.id;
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
                // A turn that ended with an answer is already in the messages.
                if (!heard && history.turn && history.turn.status !== ChatStatus.ChatDone) {
                    this.receive(history.turn, true);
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
            await ChatService.SendChatMessage({
                conversation: this.id,
                turnId,
                message,
                workspace,
                effort,
            });
        } catch (error) {
            if (this.view.turn?.turnId === turnId) {
                this.update({
                    unsent: message,
                    turn: {
                        ...this.view.turn,
                        status: ChatStatus.ChatError,
                        question: null,
                        error: error instanceof Error ? error.message : String(error),
                    },
                });
            }
        }
    }

    async cancel() {
        if (!isAnswering(this.view.turn)) {
            return;
        }
        try {
            this.receive(await ChatService.CancelChat(this.id));
        } catch {
            // The answer ended meanwhile: its own event says how.
        }
    }

    /** The composer took the message back. */
    takeUnsent() {
        this.view = { ...this.view, unsent: undefined };
    }

    private receive(turn: ChatTurn, restoring = false) {
        const shown = this.view.turn;
        // A late event of an earlier turn never replaces the current one.
        if (shown && shown.turnId !== turn.turnId && isAnswering(shown) && !restoring) {
            return;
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
                resumable: turn.resumable,
            });
            return;
        }
        const question = turn.question?.id;
        this.update({
            turn,
            unsent: turn.unsent || this.view.unsent,
            // The turn shows its question, which may already be saved.
            messages: question
                ? this.view.messages.filter((message) => message.id !== question)
                : this.view.messages,
        });
    }

    private update(patch: Partial<ChatView>) {
        this.view = { ...this.view, ...patch };
        this.changed();
    }
}
