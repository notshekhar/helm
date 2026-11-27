// One POST to helm: caller secret, helm's headers, and the inline-policy
// handshake (hash always, body once, one resend on 409).
import type { FetchFunction } from "@ai-sdk/provider-utils";
import { errorFromResponse, helmError, type RequestInfo } from "./errors.ts";
import type { PolicyCache } from "./policy.ts";
import type { HelmPolicy } from "./policy-types.ts";
import type { WireRequest } from "./wire.ts";

/** Who a call is for; set per model handle. */
export type HelmCallSettings = {
    /** A named policy, or a policy object sent inline. */
    policy?: string | HelmPolicy;
    /** e.g. `oboe:user:42`; must fit the caller's ceiling. */
    tenant?: string;
    /** Keeps a conversation on one endpoint when its policy is sticky. */
    conversation?: string;
};

export type Transport = {
    baseURL: string;
    secret: string;
    fetch: FetchFunction;
    policies: PolicyCache;
};

export type CallInput = {
    path: "/v1/stream" | "/v1/generate";
    body: WireRequest;
    settings: HelmCallSettings;
    headers?: Record<string, string | undefined>;
    signal?: AbortSignal;
};

export type Sent = { response: Response; request: RequestInfo };

export async function post(t: Transport, input: CallInput): Promise<Sent> {
    const policy = input.settings.policy;
    if (policy === undefined || typeof policy === "string") return send(t, input, input.body);

    const hash = await t.policies.hash(policy);
    const withBody = { ...input.body, policy };
    const first = await send(t, input, t.policies.known(hash) ? input.body : withBody, hash, true);
    if (first.response.status !== 409) {
        t.policies.accept(hash);
        return first;
    }
    // helm restarted or evicted the policy since it last saw the body.
    t.policies.forget(hash);
    const second = await send(t, input, withBody, hash);
    t.policies.accept(hash);
    return second;
}

/** allow409 hands a 409 back to post for the one resend instead of throwing it. */
async function send(t: Transport, input: CallInput, body: WireRequest, hash?: string, allow409 = false): Promise<Sent> {
    const request: RequestInfo = { url: t.baseURL + input.path, body };
    const response = await fetchOrThrow(t, request, headersFor(t, input, hash), input.signal);
    if (response.ok) return { response, request };
    if (allow409 && response.status === 409 && body.policy === undefined) {
        await response.body?.cancel();
        return { response, request };
    }
    throw await errorFromResponse(request, response);
}

function headersFor(t: Transport, input: CallInput, hash?: string): Record<string, string> {
    const { policy, tenant, conversation } = input.settings;
    const headers: Record<string, string | undefined> = {
        ...input.headers,
        authorization: `Bearer ${t.secret}`,
        "content-type": "application/json",
        "x-helm-tenant": tenant,
        "x-helm-conversation": conversation,
        "x-helm-policy": typeof policy === "string" ? policy : undefined,
        "x-helm-policy-hash": hash,
    };
    return Object.fromEntries(Object.entries(headers).filter((e): e is [string, string] => e[1] !== undefined));
}

async function fetchOrThrow(
    t: Transport,
    request: RequestInfo,
    headers: Record<string, string>,
    signal?: AbortSignal,
): Promise<Response> {
    try {
        return await t.fetch(request.url, { method: "POST", headers, body: JSON.stringify(request.body), signal });
    } catch (cause) {
        // An abort is the caller's own doing; the AI SDK expects it as-is.
        if (signal?.aborted) throw cause;
        const message = cause instanceof Error ? cause.message : String(cause);
        throw helmError(request, { class: "connect", message }, undefined, cause);
    }
}
