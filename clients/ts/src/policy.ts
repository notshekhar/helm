// Inline policies travel as a hash; the body goes only when helm may not
// know it yet (docs/helm/client.md#policies).
import type { HelmPolicy } from "./policy-types.ts";

/**
 * Canonical JSON, byte for byte what helm's policy.Hash produces: keys
 * sorted, no whitespace. Go sorts keys by UTF-8 bytes, which is code-point
 * order — not JavaScript's default UTF-16 order, which differs above U+FFFF.
 */
export function canonicalJSON(value: unknown): string {
    if (Array.isArray(value)) return `[${value.map(canonicalJSON).join(",")}]`;
    if (value !== null && typeof value === "object") {
        const members = Object.entries(value)
            .filter(([, v]) => v !== undefined)
            .sort(([a], [b]) => byCodePoint(a, b))
            .map(([k, v]) => `${JSON.stringify(k)}:${canonicalJSON(v)}`);
        return `{${members.join(",")}}`;
    }
    return JSON.stringify(value);
}

function byCodePoint(a: string, b: string): number {
    const x = [...a];
    const y = [...b];
    for (let i = 0; i < Math.min(x.length, y.length); i++) {
        const d = x[i]!.codePointAt(0)! - y[i]!.codePointAt(0)!;
        if (d !== 0) return d;
    }
    return x.length - y.length;
}

export async function policyHash(policy: HelmPolicy): Promise<string> {
    const bytes = new TextEncoder().encode(canonicalJSON(policy));
    const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
    return `sha256:${[...digest].map((b) => b.toString(16).padStart(2, "0")).join("")}`;
}

/**
 * Remembers each policy object's hash (by identity — products keep
 * policies as module constants) and which hashes helm has accepted.
 * One per client, and a client talks to one base URL, so "accepted" is
 * per helm deployment.
 */
export class PolicyCache {
    private readonly hashes = new WeakMap<HelmPolicy, Promise<string>>();
    private readonly accepted = new Set<string>();

    hash(policy: HelmPolicy): Promise<string> {
        let h = this.hashes.get(policy);
        if (!h) {
            h = policyHash(policy);
            this.hashes.set(policy, h);
        }
        return h;
    }

    known(hash: string): boolean {
        return this.accepted.has(hash);
    }

    accept(hash: string): void {
        this.accepted.add(hash);
    }

    /** helm restarted or evicted it: send the body again next time. */
    forget(hash: string): void {
        this.accepted.delete(hash);
    }
}
