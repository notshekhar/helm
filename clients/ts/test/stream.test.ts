import { describe, expect, test } from "bun:test";
import { APICallError, type LanguageModelV3StreamPart } from "@ai-sdk/provider";
import { toPartStream } from "../src/stream.ts";
import { sse, summary } from "./fake-helm.ts";
import { readJSON, readText, roundTrip } from "./fixtures.ts";

const request = { url: "http://helm/v1/stream", body: {} };

async function partsOf(body: string): Promise<LanguageModelV3StreamPart[]> {
    const parts: LanguageModelV3StreamPart[] = [];
    const reader = toPartStream(new Response(body).body!, request).getReader();
    for (let r = await reader.read(); !r.done; r = await reader.read()) parts.push(r.value);
    return parts;
}

describe("SSE → stream parts", () => {
    test("matches the golden parts, finish last with the summary", async () => {
        const golden = await readJSON<{ helm: unknown; parts: unknown[] }>("wire/stream-text.parts.json");
        const body = (await readText("wire/stream-text.sse")) + sse([["helm", golden.helm]]);
        expect(roundTrip(await partsOf(body))).toEqual(golden.parts);
    });

    test("an error after commit is a non-retryable APICallError, and billing still gets a finish", async () => {
        const failed = { ...summary, status: "error" as const };
        const parts = await partsOf(
            sse([
                ["text-start", { type: "text-start", id: "0" }],
                ["error", { class: "server", message: "upstream reset", retryable: true }],
                ["helm", failed],
            ]),
        );
        const error = parts.find((p) => p.type === "error");
        expect(APICallError.isInstance(error?.type === "error" && error.error)).toBe(true);
        const e = (error as { error: APICallError }).error;
        expect(e.isRetryable).toBe(false);
        expect(e.data).toEqual({ class: "server", attempts: [], requestId: undefined });

        const last = parts.at(-1);
        expect(last?.type).toBe("finish");
        if (last?.type !== "finish") return;
        expect(last.finishReason.unified).toBe("error");
        expect(last.usage.inputTokens.total).toBe(10);
        expect(last.providerMetadata?.helm).toEqual(failed);
    });

    test("a stream cut before the summary ends in an error", async () => {
        const parts = await partsOf(sse([["text-start", { type: "text-start", id: "0" }]]));
        const last = parts.at(-1);
        expect(last?.type).toBe("error");
    });

    test("keep-alive pings are not parts", async () => {
        const parts = await partsOf(": ping\n\n" + sse([["helm", summary]]));
        expect(parts.map((p) => p.type)).toEqual(["finish"]);
    });
});
