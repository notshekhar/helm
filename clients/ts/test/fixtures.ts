// Reads the golden fixtures in helm's testdata/, shared with the Go tests.
import { convertBase64ToUint8Array } from "@ai-sdk/provider-utils";

const root = new URL("../../../testdata/", import.meta.url);

export async function readText(path: string): Promise<string> {
    return Bun.file(new URL(path, root)).text();
}

export async function readJSON<T = unknown>(path: string): Promise<T> {
    return JSON.parse(await readText(path)) as T;
}

/** Reads a fixture that marks bytes as {"$bytes": base64} and URLs as {"$url": href}. */
export async function readRevived<T = unknown>(path: string): Promise<T> {
    return JSON.parse(await readText(path), (_key, value) => {
        if (value && typeof value === "object" && "$bytes" in value) return convertBase64ToUint8Array(value.$bytes);
        if (value && typeof value === "object" && "$url" in value) return new URL(value.$url);
        return value;
    }) as T;
}

/** What a value looks like on the wire: undefined fields gone, dates as strings. */
export function roundTrip<T>(value: T): unknown {
    return JSON.parse(JSON.stringify(value));
}
