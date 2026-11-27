// helm's SSE stream → AI SDK stream parts.
//
// helm sends `finish` and then its `helm` summary. The AI SDK wants
// `finish` last, carrying everything, so `finish` is held until the
// summary arrives and leaves with it in providerMetadata.helm.
import type { LanguageModelV3StreamPart, LanguageModelV3Usage, SharedV3ProviderMetadata } from "@ai-sdk/provider";
import { EventSourceParserStream, type EventSourceMessage } from "@ai-sdk/provider-utils";
import { toFinishReason, toStreamPart, toUsage } from "./content.ts";
import { helmError, type RequestInfo } from "./errors.ts";
import type { HelmSummary, WireOutPart, WireStreamError } from "./wire.ts";

type Finish = Extract<LanguageModelV3StreamPart, { type: "finish" }>;

export function toPartStream(body: ReadableStream<Uint8Array>, request: RequestInfo): ReadableStream<LanguageModelV3StreamPart> {
    return body
        .pipeThrough(new TextDecoderStream() as TransformStream<Uint8Array, string>)
        .pipeThrough(new EventSourceParserStream())
        .pipeThrough(partsFromEvents(request));
}

function partsFromEvents(request: RequestInfo): TransformStream<EventSourceMessage, LanguageModelV3StreamPart> {
    let finish: Finish | undefined;
    let summarised = false;
    return new TransformStream({
        transform(event, out) {
            switch (event.event) {
                case "helm":
                    summarised = true;
                    out.enqueue(withSummary(finish, JSON.parse(event.data) as HelmSummary));
                    return;
                case "error":
                    out.enqueue({ type: "error", error: streamError(request, JSON.parse(event.data) as WireStreamError) });
                    return;
                case "finish":
                    finish = toFinish(JSON.parse(event.data) as WireOutPart);
                    return;
            }
            out.enqueue(toStreamPart(JSON.parse(event.data) as WireOutPart));
        },
        flush(out) {
            // helm always ends with a summary; without one the connection broke.
            if (summarised) return;
            out.enqueue({
                type: "error",
                error: helmError(request, { class: "connect", message: "the stream ended before helm's summary" }),
            });
            if (finish) out.enqueue(finish);
        },
    });
}

function toFinish(p: WireOutPart): Finish {
    return {
        type: "finish",
        finishReason: toFinishReason(p.finishReason ?? { unified: "other" }),
        usage: p.usage ? toUsage(p.usage) : usageOf(undefined),
        providerMetadata: p.providerMetadata,
    };
}

/**
 * The summary rides on the upstream's finish. A stream that failed or was
 * cancelled has no finish, so one is made from the summary: products settle
 * billing from `finish` whatever happened.
 */
function withSummary(finish: Finish | undefined, summary: HelmSummary): Finish {
    const base = finish ?? {
        type: "finish" as const,
        finishReason: { unified: summary.status === "ok" ? "other" : "error", raw: undefined },
        usage: usageOf(summary),
    };
    const meta: SharedV3ProviderMetadata = { ...base.providerMetadata, helm: summary };
    return { ...base, providerMetadata: meta };
}

function usageOf(summary: HelmSummary | undefined): LanguageModelV3Usage {
    const u = summary?.usage;
    return {
        inputTokens: {
            total: u?.inputTokens,
            noCache: u ? u.inputTokens - u.cachedInputTokens - u.cacheWriteTokens : undefined,
            cacheRead: u?.cachedInputTokens,
            cacheWrite: u?.cacheWriteTokens,
        },
        outputTokens: {
            total: u?.outputTokens,
            text: u ? u.outputTokens - u.reasoningTokens : undefined,
            reasoning: u?.reasoningTokens,
        },
    };
}

function streamError(request: RequestInfo, e: WireStreamError) {
    return helmError(request, { class: e.class, message: e.message });
}
