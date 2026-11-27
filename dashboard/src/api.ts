// The dashboard's only way to the server: /admin/* with the session
// cookie, echoing the CSRF token on every write.

export class ApiError extends Error {
    constructor(
        readonly status: number,
        readonly errorClass: string,
        message: string,
    ) {
        super(message);
    }
}

let csrf = "";

/** setCSRF remembers the session's token; every sign-in answer carries it. */
export function setCSRF(token: string) {
    csrf = token;
}

type Method = "GET" | "POST" | "PUT" | "DELETE";

export async function api<T>(method: Method, path: string, body?: unknown): Promise<T> {
    const headers: Record<string, string> = {};
    if (method !== "GET") headers["X-Helm-CSRF"] = csrf;
    if (body !== undefined) headers["Content-Type"] = "application/json";
    const res = await fetch(path, {
        method,
        headers,
        credentials: "same-origin",
        body: body === undefined ? undefined : JSON.stringify(body),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
        const err = (data as { error?: { class?: string; message?: string } }).error;
        throw new ApiError(res.status, err?.class ?? "server", err?.message ?? res.statusText);
    }
    return data as T;
}

export const get = <T>(path: string) => api<T>("GET", path);
