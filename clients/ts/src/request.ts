// AI SDK call options → one wire v1 request.
import type { LanguageModelV3CallOptions, SharedV3ProviderOptions } from "@ai-sdk/provider";
import type { HelmNarrowing } from "./policy-types.ts";
import { toWirePrompt } from "./prompt.ts";
import { WIRE_VERSION, type HelmEffort, type WireRequest, type WireTool } from "./wire.ts";

/** What a product may put under `providerOptions.helm`. */
export type HelmProviderOptions = {
    reasoning?: { effort: HelmEffort };
    route?: HelmNarrowing;
};

export function toWireRequest(modelId: string, options: LanguageModelV3CallOptions): WireRequest {
    const { helm, rest } = splitProviderOptions(options.providerOptions);
    return {
        v: WIRE_VERSION,
        model: modelId,
        prompt: toWirePrompt(options.prompt),
        tools: options.tools?.map(toWireTool),
        toolChoice: options.toolChoice,
        maxOutputTokens: options.maxOutputTokens,
        temperature: options.temperature,
        topP: options.topP,
        topK: options.topK,
        presencePenalty: options.presencePenalty,
        frequencyPenalty: options.frequencyPenalty,
        stopSequences: options.stopSequences,
        seed: options.seed,
        responseFormat: options.responseFormat,
        reasoning: helm.reasoning,
        providerOptions: rest,
        route: helm.route,
    };
}

/** `helm` options become wire fields; every other key passes through to helm's adapters. */
function splitProviderOptions(all: SharedV3ProviderOptions | undefined) {
    const { helm, ...rest } = all ?? {};
    return {
        helm: (helm ?? {}) as HelmProviderOptions,
        rest: Object.keys(rest).length > 0 ? rest : undefined,
    };
}

function toWireTool(tool: NonNullable<LanguageModelV3CallOptions["tools"]>[number]): WireTool {
    if (tool.type === "provider") {
        return { type: "provider", id: tool.id, name: tool.name, args: tool.args };
    }
    // inputExamples is a hint for providers that take it; helm has no field for it.
    return {
        type: "function",
        name: tool.name,
        description: tool.description,
        inputSchema: tool.inputSchema,
        strict: tool.strict,
        providerOptions: tool.providerOptions,
    };
}
