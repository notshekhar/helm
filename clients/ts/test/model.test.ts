// The client driven by the real AI SDK against a fake helm over HTTP.
import { afterEach, describe, expect, test } from "bun:test";
import { APICallError, generateText, jsonSchema, stepCountIs, streamText, tool } from "ai";
import { createHelm, policyHash, type HelmPolicy } from "../src/index.ts";
import {
    errorResponse,
    sseResponse,
    startFakeHelm,
    summary,
    textStream,
    toolCallStream,
    type FakeHelm,
    type Script,
} from "./fake-helm.ts";

let helm: FakeHelm | undefined;
afterEach(() => helm?.stop());

function client(script: Script) {
    helm = startFakeHelm(script);
    return { fake: helm, model: createHelm({ baseURL: helm.url + "/", secret: "helm_cs_test" }) };
}

const policy: HelmPolicy = { name: "test", models: ["*"], defaults: { narrowing: true } };

const weather = tool({
    description: "weather in a city",
    inputSchema: jsonSchema<{ city: string }>({
        type: "object",
        properties: { city: { type: "string" } },
        required: ["city"],
    }),
    execute: async ({ city }) => ({ city, celsius: 21 }),
});

describe("streamText through @helm/client", () => {
    test("runs a two-step tool loop, with helm's headers and the summary on finish", async () => {
        const { fake, model } = client((seen) =>
            sseResponse(seen.length === 1 ? toolCallStream("weather", { city: "Pune" }) : textStream("21°C in Pune")),
        );
        const result = streamText({
            model: model("vendor/m", { policy, tenant: "oboe:user:1", conversation: "chat-1" }),
            prompt: "weather in Pune?",
            tools: { weather },
            stopWhen: stepCountIs(3),
            providerOptions: { helm: { reasoning: { effort: "low" } }, openrouter: { x: 1 } },
        });

        expect(await result.text).toBe("21°C in Pune");
        expect(fake.seen.length).toBe(2);

        const [first, second] = fake.seen;
        expect(first!.path).toBe("/v1/stream");
        expect(first!.headers.get("authorization")).toBe("Bearer helm_cs_test");
        expect(first!.headers.get("x-helm-tenant")).toBe("oboe:user:1");
        expect(first!.headers.get("x-helm-conversation")).toBe("chat-1");
        expect(first!.headers.get("x-helm-policy-hash")).toBe(await policyHash(policy));
        expect(first!.body.reasoning).toEqual({ effort: "low" });
        expect(first!.body.providerOptions).toEqual({ openrouter: { x: 1 } });

        // The policy body goes once; after helm accepted it, the hash is enough.
        expect(first!.body.policy).toEqual(policy);
        expect(second!.body.policy).toBeUndefined();

        const toolTurn = second!.body.prompt.find((m) => m.role === "tool");
        expect(toolTurn?.content).toEqual([
            {
                type: "tool-result",
                toolCallId: "call-1",
                toolName: "weather",
                output: { type: "json", value: { city: "Pune", celsius: 21 } },
            },
        ]);

        expect((await result.providerMetadata)?.helm).toEqual(summary);
    });

    test("a 409 for an unknown hash resends once with the body", async () => {
        const { fake, model } = client((seen) => {
            const last = seen.at(-1)!;
            return last.body.policy ? sseResponse(textStream("ok")) : errorResponse(409, "policy_hash_unknown", "send it");
        });
        const generate = () => streamText({ model: model("vendor/m", { policy }), prompt: "hi" }).text;

        expect(await generate()).toBe("ok"); // first call: body sent, accepted
        expect(await generate()).toBe("ok"); // hash only → 409 → body again
        expect(fake.seen.map((s) => s.body.policy !== undefined)).toEqual([true, false, true]);
    });

    test("a refused call fails once, never retried by the AI SDK", async () => {
        const { fake, model } = client(() => errorResponse(503, "no_endpoint", "every endpoint is down"));
        let caught: unknown;
        const result = streamText({
            model: model("vendor/m", { policy: "oboe-chat" }),
            prompt: "hi",
            onError: ({ error }) => {
                caught = error;
            },
        });
        await result.consumeStream();

        expect(fake.seen.length).toBe(1);
        expect(fake.seen[0]!.headers.get("x-helm-policy")).toBe("oboe-chat");
        expect(APICallError.isInstance(caught)).toBe(true);
        const e = caught as APICallError;
        expect(e.statusCode).toBe(503);
        expect(e.isRetryable).toBe(false);
        expect(e.data).toMatchObject({ class: "no_endpoint", attempts: [{ endpoint: "m@a", class: "server" }] });
    });

    test("aborting mid-stream closes the connection to helm", async () => {
        const { fake, model } = client(() =>
            sseResponse(
                new ReadableStream({
                    start(c) {
                        c.enqueue(new TextEncoder().encode('event: text-start\ndata: {"type":"text-start","id":"0"}\n\n'));
                        c.enqueue(new TextEncoder().encode('event: text-delta\ndata: {"type":"text-delta","id":"0","delta":"Hel"}\n\n'));
                    },
                }),
            ),
        );
        const abort = new AbortController();
        const result = streamText({ model: model("vendor/m"), prompt: "hi", abortSignal: abort.signal });
        for await (const delta of result.textStream) {
            expect(delta).toBe("Hel");
            abort.abort();
        }
        await fake.seen[0]!.aborted; // resolves only if helm's side saw the close
    });
});

describe("generateText through @helm/client", () => {
    test("maps content, usage and the summary", async () => {
        const { fake, model } = client(() =>
            Response.json({
                content: [{ type: "text", text: "hello" }],
                finishReason: { unified: "stop", raw: "stop" },
                usage: { inputTokens: { total: 3 }, outputTokens: { total: 1 } },
                helm: summary,
            }),
        );
        const result = await generateText({ model: model("vendor/m"), prompt: "hi" });

        expect(fake.seen[0]!.path).toBe("/v1/generate");
        expect(result.text).toBe("hello");
        expect(result.finishReason).toBe("stop");
        expect(result.usage.inputTokens).toBe(3);
        expect(result.providerMetadata?.helm).toEqual(summary);
    });
});
