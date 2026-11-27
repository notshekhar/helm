// helm's native wire format, version 1 — the TypeScript side of
// helm/internal/wire. Field names follow the AI SDK, so most parts copy
// across unchanged. See docs/helm/api.md#native-wire-v1.
import type { JSONValue, SharedV3ProviderOptions, SharedV3ProviderMetadata, SharedV3Warning } from "@ai-sdk/provider";
import type { HelmNarrowing } from "./policy-types.ts";

export const WIRE_VERSION = 1;

export type WireFileData = { base64: string } | { url: string } | { text: string };

export type WirePart = {
    type: string;
    text?: string;
    mediaType?: string;
    filename?: string;
    data?: WireFileData;
    toolCallId?: string;
    toolName?: string;
    input?: unknown;
    providerExecuted?: boolean;
    output?: { type: string; value?: unknown; reason?: string };
    providerOptions?: SharedV3ProviderOptions;
};

export type WireMessage = {
    role: "system" | "user" | "assistant" | "tool";
    content: string | WirePart[];
    providerOptions?: SharedV3ProviderOptions;
};

export type WireTool =
    | {
          type: "function";
          name: string;
          description?: string;
          inputSchema: unknown;
          strict?: boolean;
          providerOptions?: SharedV3ProviderOptions;
      }
    | { type: "provider"; id: string; name: string; args: Record<string, unknown> };

export type WireRequest = {
    v: typeof WIRE_VERSION;
    model: string;
    prompt: WireMessage[];
    tools?: WireTool[];
    toolChoice?: { type: string; toolName?: string };
    maxOutputTokens?: number;
    temperature?: number;
    topP?: number;
    topK?: number;
    presencePenalty?: number;
    frequencyPenalty?: number;
    stopSequences?: string[];
    seed?: number;
    responseFormat?: { type: "text" | "json"; schema?: unknown; name?: string; description?: string };
    reasoning?: { effort: HelmEffort };
    providerOptions?: SharedV3ProviderOptions;
    route?: HelmNarrowing;
    policy?: unknown;
};

export type HelmEffort = "off" | "minimal" | "low" | "medium" | "high" | "xhigh";

/** One piece of output: a stream event's data, or an item of generate's content. */
export type WireOutPart = {
    type: string;
    id?: string;
    delta?: string;
    text?: string;
    toolCallId?: string;
    toolName?: string;
    input?: string;
    result?: JSONValue;
    isError?: boolean;
    preliminary?: boolean;
    providerExecuted?: boolean;
    dynamic?: boolean;
    title?: string;
    approvalId?: string;
    sourceType?: "url" | "document";
    url?: string;
    mediaType?: string;
    filename?: string;
    data?: WireFileData;
    modelId?: string;
    timestamp?: string;
    warnings?: SharedV3Warning[];
    finishReason?: WireFinishReason;
    usage?: WireUsage;
    providerMetadata?: SharedV3ProviderMetadata;
};

export type WireFinishReason = { unified: string; raw?: string };

export type WireUsage = {
    inputTokens: { total?: number; noCache?: number; cacheRead?: number; cacheWrite?: number };
    outputTokens: { total?: number; text?: number; reasoning?: number };
    raw?: Record<string, JSONValue>;
};

export type HelmAttempt = { endpoint: string; class: string; message?: string; ms: number };

/** The `helm` event: always last, on success, error and cancel alike. */
export type HelmSummary = {
    status: "ok" | "error" | "cancelled" | "shutdown";
    model?: string;
    endpoint?: string;
    attempts: HelmAttempt[];
    usage: {
        inputTokens: number;
        cachedInputTokens: number;
        cacheWriteTokens: number;
        outputTokens: number;
        reasoningTokens: number;
    };
    upstreamCostMicroUsd: number;
    ttftMs?: number;
    durationMs: number;
};

/** An `error` event's data. */
export type WireStreamError = { class: string; message: string; retryable: boolean };

/** The body of a call helm refused or failed before any output. */
export type WireErrorBody = {
    error: { class: string; message: string; attempts?: HelmAttempt[]; requestId?: string };
};

export type WireGenerateResponse = {
    content: WireOutPart[];
    finishReason: WireFinishReason;
    usage: WireUsage;
    providerMetadata?: SharedV3ProviderMetadata;
    warnings?: SharedV3Warning[];
    helm: HelmSummary;
};
