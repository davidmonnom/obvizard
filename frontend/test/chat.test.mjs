import { after, test } from "node:test";
import assert from "node:assert/strict";
import { setImmediate as tick } from "node:timers/promises";
import { fileURLToPath } from "node:url";
import { createServer } from "vite";

const stub = fileURLToPath(new URL("./wails.mjs", import.meta.url));
const vite = await createServer({
    configFile: false,
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    resolve: {
        alias: [
            { find: "@wailsio/runtime", replacement: stub },
            { find: /^(?:\.\.\/)+bindings\/obvizard\/internal\/app$/, replacement: stub },
        ],
    },
});
after(() => vite.close());
const { parseMarkdown, parseInline, safeLink } = await vite.ssrLoadModule("/src/lib/markdown.ts");
const { Conversation } = await vite.ssrLoadModule("/src/lib/chat.ts");
const { ChatService, Events } = await vite.ssrLoadModule("/test/wails.mjs");

test("answers render as data: HTML stays text and only GitHub links open", () => {
    const inlines = parseInline(
        "See <img src=x onerror=alert(1)> and [docs](javascript:alert), [gh](https://github.com/acme/app/blob/main/a.py#L4), [ext](https://evil.example/x)."
    );
    assert.deepEqual(inlines, [
        { kind: "text", text: "See <img src=x onerror=alert(1)> and docs, " },
        { kind: "link", text: "gh", href: "https://github.com/acme/app/blob/main/a.py#L4" },
        { kind: "text", text: ", ext." },
    ]);
    assert.equal(safeLink("http://github.com/x"), undefined);
    assert.equal(safeLink("https://github.com.evil.example/x"), undefined);
});

test("inline code keeps what it contains as written", () => {
    assert.deepEqual(
        parseInline("Call `**not bold**` then **bold** and *it* or snake_case_name."),
        [
            { kind: "text", text: "Call " },
            { kind: "code", text: "**not bold**" },
            { kind: "text", text: " then " },
            { kind: "strong", text: "bold" },
            { kind: "text", text: " and " },
            { kind: "em", text: "it" },
            { kind: "text", text: " or snake_case_name." },
        ]
    );
});

test("blocks: headings, lists, quotes and fenced code, even unclosed while streaming", () => {
    const blocks = parseMarkdown(
        "## Why\nThe call moved.\nStill the same paragraph.\n\n- first\n  continued\n- second\n\n3. three\n4. four\n\n> quoted\n\n```python\ndef f():\n    return 1\n```\n\n```js\nlet x"
    );
    assert.deepEqual(
        blocks.map((block) => block.kind),
        ["heading", "paragraph", "list", "list", "quote", "code", "code"]
    );
    assert.equal(blocks[0].level, 2);
    assert.deepEqual(blocks[1].inlines, [
        { kind: "text", text: "The call moved.\nStill the same paragraph." },
    ]);
    assert.deepEqual(blocks[2].items, [
        [{ kind: "text", text: "first\ncontinued" }],
        [{ kind: "text", text: "second" }],
    ]);
    assert.equal(blocks[3].ordered, true);
    assert.equal(blocks[3].start, 3);
    assert.deepEqual(blocks[5], {
        kind: "code",
        language: "python",
        text: "def f():\n    return 1",
    });
    assert.deepEqual(blocks[6], { kind: "code", language: "js", text: "let x" });
});

function chatStub(history) {
    const calls = [];
    ChatService.ChatHistory = async (id) => {
        calls.push(["history", id]);
        return history;
    };
    ChatService.SendChatMessage = async (request) => {
        calls.push(["send", request]);
    };
    ChatService.CancelChat = async (id) => {
        calls.push(["cancel", id]);
        throw new Error("already ended");
    };
    return calls;
}

test("a conversation follows its answer and keeps the saved messages", async () => {
    const calls = chatStub({
        agent: "Codex",
        resumable: false,
        messages: [
            { id: 1, role: "user", text: "Old?", at: 1 },
            { id: 2, role: "assistant", text: "Yes.", at: 2 },
        ],
    });
    let changes = 0;
    const conversation = new Conversation("c1");
    const loading = conversation.getSnapshot();
    const unsubscribe = conversation.subscribe(() => changes++);
    const disconnect = conversation.connect();
    await tick();
    assert.equal(conversation.view.loading, false);
    assert.equal(conversation.view.agent, "Codex");
    assert.equal(conversation.view.messages.length, 2);

    await conversation.send("  Why?  ", { agent: "claude" }, "high");
    const [, request] = calls.find(([name]) => name === "send");
    assert.equal(request.message, "Why?");
    assert.equal(request.conversation, "c1");
    assert.equal(request.effort, "high");
    const turnId = request.turnId;
    assert.equal(conversation.view.turn.question.text, "Why?");

    // Another conversation's events and stale turns are ignored.
    Events.emit("chat:text", { conversation: "other", turnId, delta: "x" });
    Events.emit("chat:state", {
        conversation: "c1",
        turnId: "old",
        status: "running",
        text: "",
        activity: [],
    });
    Events.emit("chat:state", {
        conversation: "c1",
        turnId,
        status: "running",
        text: "",
        activity: ["Read · a.py"],
        question: { id: 3, role: "user", text: "Why?", at: 3 },
    });
    Events.emit("chat:text", { conversation: "c1", turnId, delta: "Because " });
    Events.emit("chat:text", { conversation: "c1", turnId, delta: "it moved." });
    assert.equal(conversation.view.turn.text, "Because it moved.");
    assert.equal(conversation.view.turn.turnId, turnId);

    Events.emit("chat:state", {
        conversation: "c1",
        turnId,
        status: "done",
        text: "Because it moved.",
        activity: [],
        question: { id: 3, role: "user", text: "Why?", at: 3 },
        answer: { id: 4, role: "assistant", text: "Because it moved.", at: 4 },
        resumable: true,
    });
    assert.equal(conversation.view.turn, undefined);
    assert.deepEqual(
        conversation.view.messages.map((message) => message.id),
        [1, 2, 3, 4]
    );
    assert.equal(conversation.view.resumable, true);
    assert.ok(changes > 3);
    // Each change published a new view: the first one is as it was.
    assert.equal(loading.loading, true);
    assert.equal(loading.messages.length, 0);
    assert.notEqual(conversation.getSnapshot(), loading);
    const seen = changes;
    unsubscribe();
    conversation.takeUnsent();
    assert.equal(changes, seen);
    disconnect();
});

test("a message without an answer comes back to the composer", async () => {
    chatStub({ agent: "Claude Code", resumable: true, messages: [] });
    const conversation = new Conversation("c2");
    const disconnect = conversation.connect();
    await tick();
    await conversation.send("Lost?", {}, "low");
    const turnId = conversation.view.turn.turnId;
    Events.emit("chat:state", {
        conversation: "c2",
        turnId,
        status: "error",
        error: "Claude Code usage limit reached.",
        text: "",
        activity: [],
        unsent: "Lost?",
    });
    assert.equal(conversation.view.unsent, "Lost?");
    assert.equal(conversation.view.turn.error, "Claude Code usage limit reached.");
    conversation.takeUnsent();
    assert.equal(conversation.view.unsent, undefined);
    assert.equal(conversation.view.messages.length, 0);
    disconnect();
});

test("a conversation that no report uses says so", async () => {
    ChatService.ChatHistory = async () => {
        throw new Error("This conversation is no longer available.");
    };
    const conversation = new Conversation("gone");
    const disconnect = conversation.connect();
    await tick();
    assert.equal(conversation.view.unavailable, "This conversation is no longer available.");
    disconnect();
});

test("reopening during an answer shows its question once", async () => {
    const question = { id: 2, role: "user", text: "Why?", at: 2 };
    chatStub({
        agent: "Claude Code",
        resumable: false,
        messages: [{ id: 1, role: "assistant", text: "Earlier.", at: 1 }, question],
        turn: {
            conversation: "c3",
            turnId: "t1",
            status: "running",
            text: "Bec",
            activity: [],
            question,
        },
    });
    const conversation = new Conversation("c3");
    const disconnect = conversation.connect();
    await tick();
    assert.equal(conversation.view.turn.question.id, 2);
    assert.deepEqual(
        conversation.view.messages.map((message) => message.id),
        [1]
    );
    disconnect();
});

test("an answer that ends before the history keeps its answer", async () => {
    const question = { id: 2, role: "user", text: "Why?", at: 2 };
    let resolve;
    ChatService.ChatHistory = () => new Promise((done) => (resolve = done));
    const conversation = new Conversation("c4");
    const disconnect = conversation.connect();
    // The history was read while the answer was running...
    const history = {
        agent: "Claude Code",
        resumable: true,
        messages: [question],
        turn: {
            conversation: "c4",
            turnId: "t1",
            status: "running",
            text: "",
            activity: [],
            question,
        },
    };
    // ...and the answer ended, without a conversation to continue, before it arrived.
    Events.emit("chat:state", {
        conversation: "c4",
        turnId: "t1",
        status: "done",
        text: "Because.",
        activity: [],
        question,
        answer: { id: 3, role: "assistant", text: "Because.", at: 3 },
        resumable: false,
    });
    resolve(history);
    await tick();
    assert.equal(conversation.view.turn, undefined);
    assert.deepEqual(
        conversation.view.messages.map((message) => message.id),
        [2, 3]
    );
    assert.equal(conversation.view.resumable, false);
    disconnect();
});

test("Stop waits for registration and targets only the requested turn", async () => {
    chatStub({ agent: "Codex", resumable: true, messages: [] });
    const conversation = new Conversation("waiting");
    const disconnect = conversation.connect();
    await tick();
    const registration = Promise.withResolvers();
    ChatService.SendChatMessage = () => registration.promise;
    const stops = [];
    ChatService.CancelChat = async (id, turnId) => {
        stops.push([id, turnId]);
        return { conversation: id, turnId, status: "cancelled", unsent: "Why?" };
    };

    const sending = conversation.send("Why?", {}, "low");
    const { turnId } = conversation.view.turn;
    const stopping = conversation.cancel();
    await conversation.cancel();
    await tick();
    assert.equal(stops.length, 0);
    registration.resolve();
    await Promise.all([sending, stopping]);
    assert.deepEqual(stops, [["waiting", turnId]]);
    assert.equal(conversation.view.unsent, "Why?");
    assert.equal(conversation.view.stop, undefined);
    disconnect();
});

test("a failed Stop can be retried and a missed completion is recovered", async () => {
    chatStub({ agent: "Codex", resumable: true, messages: [] });
    const conversation = new Conversation("retry");
    const disconnect = conversation.connect();
    await tick();
    await conversation.send("Why?", {}, "low");
    const turn = { ...conversation.view.turn, status: "running" };
    ChatService.ChatHistory = async () => ({ turn });
    await conversation.cancel();
    assert.equal(conversation.view.stop, "failed");
    const answer = { id: 2, role: "assistant", text: "Because." };
    ChatService.ChatHistory = async () => ({ turn: { ...turn, status: "done", answer } });
    await conversation.cancel();
    assert.equal(conversation.view.turn, undefined);
    assert.equal(conversation.view.messages.at(-1), answer);
    disconnect();
});

test("a late event cannot revive a finished turn, including after reopening", async () => {
    const question = { id: 1, role: "user", text: "Why?" };
    const answer = { id: 2, role: "assistant", text: "Because." };
    const turn = { conversation: "finished", turnId: "t1", status: "done", question, answer };
    for (const restored of [false, true]) {
        chatStub({
            agent: "Codex",
            resumable: true,
            messages: restored ? [question] : [],
            turn: restored ? turn : undefined,
        });
        const conversation = new Conversation("finished");
        const disconnect = conversation.connect();
        await tick();
        if (!restored) {
            Events.emit("chat:state", turn);
        }
        Events.emit("chat:state", { ...turn, status: "running", answer: undefined });
        Events.emit("chat:text", { ...turn, delta: "late" });
        assert.equal(conversation.view.turn, undefined);
        assert.deepEqual(conversation.view.messages, [question, answer]);
        disconnect();
    }
});

test("a completed history supersedes a running event received while opening chat", async () => {
    const question = { id: 1, role: "user", text: "Why?" };
    const answer = { id: 2, role: "assistant", text: "Because." };
    const running = { conversation: "opening", turnId: "t1", status: "running", question };
    chatStub({
        agent: "Codex",
        resumable: true,
        messages: [question, answer],
        turn: { ...running, status: "done", answer },
    });
    const conversation = new Conversation("opening");
    const disconnect = conversation.connect();
    Events.emit("chat:state", running);
    await tick();
    assert.equal(conversation.view.turn, undefined);
    assert.deepEqual(conversation.view.messages, [question, answer]);
    disconnect();
});
