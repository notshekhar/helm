// Run by helm's Go test TestTypeScriptClient, which starts a real helm
// routing to a fake upstream and sets HELM_URL and HELM_SECRET. Skipped
// in a plain `bun test`.
import { expect, test } from "bun:test";
import { jsonSchema, stepCountIs, streamText, tool } from "ai";
import { createHelm, type HelmPolicy, type HelmSummary } from "../src/index.ts";

const url = process.env.HELM_URL;

// Inline, so the hash handshake runs against helm's real policy book.
const policy: HelmPolicy = {
    name: "ts-client",
    models: ["*"],
    rules: [{ name: "gw", match: {}, strategy: "priority", endpoints: ["gw"] }],
};

const search = tool({
    description: "web search",
    inputSchema: jsonSchema<{ q: string }>({ type: "object", properties: { q: { type: "string" } }, required: ["q"] }),
    execute: async ({ q }) => ({ results: [`${q} are great`] }),
});

test.skipIf(!url)("streamText runs a two-step tool loop through a real helm", async () => {
    const helm = createHelm({ baseURL: url!, secret: process.env.HELM_SECRET! });
    const result = streamText({
        model: helm("vendor/m", { policy, tenant: "oboe:user:1", conversation: "c1" }),
        prompt: "tell me about cats",
        tools: { search },
        stopWhen: stepCountIs(3),
    });

    expect(await result.text).toBe("Hello");
    const steps = await result.steps;
    expect(steps.map((s) => s.finishReason)).toEqual(["tool-calls", "stop"]);
    expect(steps[0]!.toolResults[0]?.output).toEqual({ results: ["cats are great"] });

    const summary = (await result.providerMetadata)?.helm as HelmSummary | undefined;
    expect(summary?.status).toBe("ok");
    expect(summary?.endpoint).toBe("vendor/m@gw");
    expect(summary?.upstreamCostMicroUsd).toBeGreaterThan(0);
});
