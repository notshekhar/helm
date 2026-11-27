// @helm/client — the AI SDK provider products use to call helm
// (docs/helm/client.md).
import type { FetchFunction } from "@ai-sdk/provider-utils";
import { HelmLanguageModel } from "./model.ts";
import { PolicyCache } from "./policy.ts";
import type { HelmCallSettings } from "./transport.ts";

export type HelmSettings = {
    /** helm's address, e.g. http://helm:7300. */
    baseURL: string;
    /** This product's caller secret. */
    secret: string;
    /** For tests and custom transports. */
    fetch?: FetchFunction;
};

export type HelmProvider = (modelId: string, settings?: HelmCallSettings) => HelmLanguageModel;

export function createHelm(settings: HelmSettings): HelmProvider {
    const transport = {
        baseURL: settings.baseURL.replace(/\/+$/, ""),
        secret: settings.secret,
        fetch: settings.fetch ?? globalThis.fetch,
        policies: new PolicyCache(),
    };
    return (modelId, call = {}) => new HelmLanguageModel(modelId, call, transport);
}

export { HelmLanguageModel } from "./model.ts";
export { canonicalJSON, policyHash } from "./policy.ts";
export type { HelmErrorData } from "./errors.ts";
export type { HelmProviderOptions } from "./request.ts";
export type { HelmCallSettings } from "./transport.ts";
export type * from "./policy-types.ts";
export { WIRE_VERSION, type HelmAttempt, type HelmEffort, type HelmSummary } from "./wire.ts";
