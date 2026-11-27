// Every helm failure is an APICallError that is never retryable: helm has
// already tried the other endpoints, and an AI SDK retry on top would
// multiply the attempts.
import { APICallError } from "@ai-sdk/provider";
import type { HelmAttempt, WireErrorBody } from "./wire.ts";

/** What `APICallError.data` holds for a helm error. */
export type HelmErrorData = { class: string; attempts: HelmAttempt[]; requestId?: string };

export type RequestInfo = { url: string; body: unknown };

export function helmError(
    req: RequestInfo,
    detail: { class: string; message: string; attempts?: HelmAttempt[]; requestId?: string },
    response?: { status: number; headers: Record<string, string>; body: string },
    cause?: unknown,
): APICallError {
    const data: HelmErrorData = { class: detail.class, attempts: detail.attempts ?? [], requestId: detail.requestId };
    return new APICallError({
        message: `helm: ${detail.class}: ${detail.message}`,
        url: req.url,
        requestBodyValues: req.body,
        statusCode: response?.status,
        responseHeaders: response?.headers,
        responseBody: response?.body,
        cause,
        isRetryable: false,
        data,
    });
}

/** Reads a non-2xx answer. A body that isn't helm's (a proxy's 502 page) still becomes a helm error. */
export async function errorFromResponse(req: RequestInfo, res: Response): Promise<APICallError> {
    const body = await res.text();
    const headers = Object.fromEntries(res.headers);
    const detail = parseErrorBody(body) ?? { class: "server", message: `HTTP ${res.status}: ${body.slice(0, 200)}` };
    return helmError(req, detail, { status: res.status, headers, body });
}

function parseErrorBody(body: string): WireErrorBody["error"] | undefined {
    try {
        const parsed = JSON.parse(body) as Partial<WireErrorBody>;
        return typeof parsed.error?.class === "string" ? parsed.error : undefined;
    } catch {
        return undefined;
    }
}
