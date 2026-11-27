// A stand-in for helm over real HTTP: records each request and answers
// from a script, so the client is tested through fetch and SSE parsing
// rather than through a mocked fetch.
import type { HelmSummary, WireOutPart, WireRequest } from "../src/wire.ts";

export type Seen = { path: string; headers: Headers; body: WireRequest; aborted: Promise<void> };

/** Answers one request; gets everything seen so far, this one last. */
export type Script = (seen: Seen[]) => Response | Promise<Response>;

export type FakeHelm = { url: string; seen: Seen[]; stop: () => void };

export function startFakeHelm(script: Script): FakeHelm {
    const seen: Seen[] = [];
    const server = Bun.serve({
        port: 0,
        async fetch(req) {
            const aborted = new Promise<void>((resolve) => req.signal.addEventListener("abort", () => resolve()));
            const path = new URL(req.url).pathname;
            seen.push({ path, headers: req.headers, body: (await req.json()) as WireRequest, aborted });
            return script(seen);
        },
    });
    return { url: `http://127.0.0.1:${server.port}`, seen, stop: () => server.stop(true) };
}

export function sse(events: Array<[name: string, data: unknown]>): string {
    return events.map(([name, data]) => `event: ${name}\ndata: ${JSON.stringify(data)}\n\n`).join("");
}

export function sseResponse(body: string | ReadableStream<Uint8Array>): Response {
    return new Response(body, { headers: { "content-type": "text/event-stream" } });
}

export function errorResponse(status: number, cls: string, message: string): Response {
    return Response.json({ error: { class: cls, message, attempts: [{ endpoint: "m@a", class: "server", ms: 3 }] } }, { status });
}

export const summary: HelmSummary = {
    status: "ok",
    model: "vendor/m",
    endpoint: "vendor/m@up1",
    attempts: [],
    usage: { inputTokens: 10, cachedInputTokens: 0, cacheWriteTokens: 0, outputTokens: 5, reasoningTokens: 0 },
    upstreamCostMicroUsd: 42,
    durationMs: 7,
};

const finish: WireOutPart = {
    type: "finish",
    finishReason: { unified: "stop" },
    usage: { inputTokens: { total: 10 }, outputTokens: { total: 5 } },
};

/** A stream that says `text` and stops. */
export function textStream(text: string): string {
    return sse([
        ["stream-start", { type: "stream-start" }],
        ["text-start", { type: "text-start", id: "0" }],
        ["text-delta", { type: "text-delta", id: "0", delta: text }],
        ["text-end", { type: "text-end", id: "0" }],
        ["finish", finish],
        ["helm", summary],
    ]);
}

/** A stream whose model calls one tool. */
export function toolCallStream(toolName: string, input: unknown): string {
    return sse([
        ["stream-start", { type: "stream-start" }],
        ["tool-call", { type: "tool-call", toolCallId: "call-1", toolName, input: JSON.stringify(input) }],
        ["finish", { ...finish, finishReason: { unified: "tool-calls", raw: "tool_calls" } }],
        ["helm", summary],
    ]);
}
