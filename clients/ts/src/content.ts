// Wire output → AI SDK output, shared by doGenerate and doStream.
import {
    InvalidResponseDataError,
    type LanguageModelV3Content,
    type LanguageModelV3FinishReason,
    type LanguageModelV3StreamPart,
    type LanguageModelV3Usage,
} from "@ai-sdk/provider";
import type { WireFinishReason, WireOutPart, WireUsage } from "./wire.ts";

/** A finished piece of output: generate's content, and whole parts in a stream. */
export function toContent(p: WireOutPart): LanguageModelV3Content {
    const meta = p.providerMetadata;
    switch (p.type) {
        case "text":
        case "reasoning":
            return { type: p.type, text: p.text ?? "", providerMetadata: meta };
        case "file":
            return { type: "file", mediaType: need(p, "mediaType"), data: fileBytes(p), providerMetadata: meta };
        case "source":
            return toSource(p);
        case "tool-call":
            return {
                type: "tool-call",
                toolCallId: need(p, "toolCallId"),
                toolName: need(p, "toolName"),
                input: p.input ?? "{}",
                providerExecuted: p.providerExecuted,
                dynamic: p.dynamic,
                providerMetadata: meta,
            };
        case "tool-result":
            return {
                type: "tool-result",
                toolCallId: need(p, "toolCallId"),
                toolName: need(p, "toolName"),
                result: need(p, "result"),
                isError: p.isError,
                preliminary: p.preliminary,
                dynamic: p.dynamic,
                providerMetadata: meta,
            };
        case "tool-approval-request":
            return {
                type: "tool-approval-request",
                approvalId: need(p, "approvalId"),
                toolCallId: need(p, "toolCallId"),
                providerMetadata: meta,
            };
    }
    throw invalid(p, `unknown content type "${p.type}"`);
}

/** One stream event's part, except `finish`, which the stream holds for helm's summary. */
export function toStreamPart(p: WireOutPart): LanguageModelV3StreamPart {
    const meta = p.providerMetadata;
    switch (p.type) {
        case "stream-start":
            return { type: "stream-start", warnings: p.warnings ?? [] };
        case "response-metadata":
            return {
                type: "response-metadata",
                id: p.id,
                modelId: p.modelId,
                timestamp: p.timestamp ? new Date(p.timestamp) : undefined,
            };
        case "text-start":
        case "text-end":
        case "reasoning-start":
        case "reasoning-end":
        case "tool-input-end":
            return { type: p.type, id: need(p, "id"), providerMetadata: meta };
        case "text-delta":
        case "reasoning-delta":
        case "tool-input-delta":
            return { type: p.type, id: need(p, "id"), delta: p.delta ?? "", providerMetadata: meta };
        case "tool-input-start":
            return {
                type: "tool-input-start",
                id: need(p, "id"),
                toolName: need(p, "toolName"),
                providerExecuted: p.providerExecuted,
                dynamic: p.dynamic,
                title: p.title,
                providerMetadata: meta,
            };
    }
    const whole = toContent(p);
    // A stream carries text and reasoning as start/delta/end, never whole.
    if (whole.type === "text" || whole.type === "reasoning") throw invalid(p, `a stream can't carry a whole "${p.type}" part`);
    return whole;
}

export function toFinishReason(r: WireFinishReason): LanguageModelV3FinishReason {
    return { unified: r.unified as LanguageModelV3FinishReason["unified"], raw: r.raw };
}

export function toUsage(u: WireUsage): LanguageModelV3Usage {
    return {
        inputTokens: {
            total: u.inputTokens.total,
            noCache: u.inputTokens.noCache,
            cacheRead: u.inputTokens.cacheRead,
            cacheWrite: u.inputTokens.cacheWrite,
        },
        outputTokens: { total: u.outputTokens.total, text: u.outputTokens.text, reasoning: u.outputTokens.reasoning },
        raw: u.raw,
    };
}

function toSource(p: WireOutPart): LanguageModelV3Content {
    const base = { type: "source" as const, id: need(p, "id"), providerMetadata: p.providerMetadata };
    if (p.sourceType === "document") {
        return { ...base, sourceType: "document", mediaType: need(p, "mediaType"), title: p.title ?? "", filename: p.filename };
    }
    return { ...base, sourceType: "url", url: need(p, "url"), title: p.title };
}

/** AI SDK output files are bytes (or base64); a URL has no V3 shape. */
function fileBytes(p: WireOutPart): string | Uint8Array {
    const d = need(p, "data");
    if ("base64" in d) return d.base64;
    if ("text" in d) return new TextEncoder().encode(d.text);
    throw invalid(p, "an output file must carry bytes, not a URL");
}

function need<K extends keyof WireOutPart>(p: WireOutPart, key: K): NonNullable<WireOutPart[K]> {
    const value = p[key];
    if (value === undefined || value === null) throw invalid(p, `a "${p.type}" part needs "${key}"`);
    return value as NonNullable<WireOutPart[K]>;
}

function invalid(p: WireOutPart, message: string): InvalidResponseDataError {
    return new InvalidResponseDataError({ data: p, message: `helm: ${message}` });
}
