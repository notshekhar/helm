// A helm model as an AI SDK LanguageModelV3: to a product, helm is one more
// provider, so streamText, tools and agents work unchanged.
import type {
    LanguageModelV3,
    LanguageModelV3CallOptions,
    LanguageModelV3GenerateResult,
    LanguageModelV3StreamResult,
} from "@ai-sdk/provider";
import { toContent, toFinishReason, toUsage } from "./content.ts";
import { helmError } from "./errors.ts";
import { toWireRequest } from "./request.ts";
import { toPartStream } from "./stream.ts";
import { post, type HelmCallSettings, type Transport } from "./transport.ts";
import type { WireGenerateResponse } from "./wire.ts";

export class HelmLanguageModel implements LanguageModelV3 {
    readonly specificationVersion = "v3";
    readonly provider = "helm";
    // helm picks the endpoint per call, so it can't promise any URL support:
    // files go to helm as given, and helm downloads what the endpoint can't fetch.
    readonly supportedUrls = {};

    constructor(
        readonly modelId: string,
        private readonly settings: HelmCallSettings,
        private readonly transport: Transport,
    ) {}

    async doGenerate(options: LanguageModelV3CallOptions): Promise<LanguageModelV3GenerateResult> {
        const { response, request } = await this.send("/v1/generate", options);
        const res = (await response.json()) as WireGenerateResponse;
        return {
            content: res.content.map(toContent),
            finishReason: toFinishReason(res.finishReason),
            usage: toUsage(res.usage),
            providerMetadata: { ...res.providerMetadata, helm: res.helm },
            warnings: res.warnings ?? [],
            request: { body: request.body },
            response: { modelId: res.helm.model, headers: Object.fromEntries(response.headers) },
        };
    }

    async doStream(options: LanguageModelV3CallOptions): Promise<LanguageModelV3StreamResult> {
        const { response, request } = await this.send("/v1/stream", options);
        if (!response.body) throw helmError(request, { class: "server", message: "helm answered with no stream" });
        return {
            stream: toPartStream(response.body, request),
            request: { body: request.body },
            response: { headers: Object.fromEntries(response.headers) },
        };
    }

    private send(path: "/v1/stream" | "/v1/generate", options: LanguageModelV3CallOptions) {
        return post(this.transport, {
            path,
            body: toWireRequest(this.modelId, options),
            settings: this.settings,
            headers: options.headers,
            signal: options.abortSignal,
        });
    }
}
