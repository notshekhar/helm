// The official OpenAI SDK against helm's /v1/chat/completions. Run by
// helm's Go test TestTypeScriptClient (real server, fake upstream), which
// sets HELM_URL and HELM_SECRET; skipped in a plain `bun test`.
import { expect, test } from "bun:test";
import OpenAI from "openai";

const url = process.env.HELM_URL;

test.skipIf(!url)("the OpenAI SDK streams a tool call, then the answer", async () => {
    const client = new OpenAI({
        baseURL: `${url}/v1`,
        apiKey: process.env.HELM_SECRET!,
        defaultHeaders: { "x-helm-tenant": "oboe:user:1", "x-helm-policy": "default" },
        maxRetries: 0,
    });
    const tools: OpenAI.ChatCompletionTool[] = [
        { type: "function", function: { name: "search", parameters: { type: "object", properties: { q: { type: "string" } } } } },
    ];
    const messages: OpenAI.ChatCompletionMessageParam[] = [{ role: "user", content: "tell me about cats" }];

    const first = await client.chat.completions.stream({ model: "vendor/m", messages, tools }).finalChatCompletion();
    const call = first.choices[0]!.message.tool_calls?.[0];
    expect(first.choices[0]!.finish_reason).toBe("tool_calls");
    expect(call?.type === "function" && call.function.name).toBe("search");
    expect(call?.type === "function" && JSON.parse(call.function.arguments)).toEqual({ q: "cats" });

    messages.push(first.choices[0]!.message, { role: "tool", tool_call_id: call!.id, content: "cats are great" });
    const chunks = [];
    for await (const chunk of await client.chat.completions.create({ model: "vendor/m", messages, tools, stream: true })) {
        chunks.push(chunk);
    }
    const text = chunks.map((c) => c.choices[0]?.delta.content ?? "").join("");
    expect(text).toBe("Hello");
    const usage = chunks.at(-1)!.usage as OpenAI.CompletionUsage & { cost: number };
    expect(usage.prompt_tokens).toBe(1000);
    expect(usage.cost).toBeGreaterThan(0);
});

test.skipIf(!url)("an error is the SDK's APIError with helm's class", async () => {
    const client = new OpenAI({ baseURL: `${url}/v1`, apiKey: process.env.HELM_SECRET!, maxRetries: 0 });
    const call = client.chat.completions.create(
        { model: "nobody/nothing", messages: [{ role: "user", content: "hi" }] },
        { headers: { "x-helm-tenant": "oboe:user:1", "x-helm-policy": "default" } },
    );
    const error = await call.catch((e: unknown) => e);
    expect(error).toBeInstanceOf(OpenAI.APIError);
    expect((error as InstanceType<typeof OpenAI.APIError>).status).toBe(404);
});
