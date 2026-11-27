// The routing policy, as helm/internal/policy reads it. helm refuses unknown
// fields, so a typo here is a type error in the product, not a 400 later.
// Keep in step with policy.go and narrow.go.

export type HelmPolicy = {
    name: string;
    description?: string;
    callers?: string[];
    models: string[];
    aliases?: Record<string, string[]>;
    deny?: HelmDeny[];
    rules?: HelmRule[];
    defaults?: HelmDefaults;
};

export type HelmDeny = {
    upstreams?: string[];
    models?: string[];
    endpoints?: string[];
    tenant?: string;
};

export type HelmRule = {
    name: string;
    match: HelmMatch;
    strategy?: "priority" | "weighted" | "cheapest" | "fastest" | "least-used";
    endpoints?: string[];
    weights?: Record<string, number>;
    sticky?: "conversation" | "none";
    maxPrice?: HelmPriceCap;
    retry?: HelmRetry;
    timeouts?: HelmTimeouts;
};

export type HelmMatch = {
    model?: string;
    tenant?: string;
    needs?: Array<"tools" | "images" | "pdf" | "audio" | "reasoning">;
    minContext?: number;
};

export type HelmDefaults = {
    retry?: HelmRetry;
    timeouts?: HelmTimeouts;
    narrowing?: boolean;
};

export type HelmRetry = { maxAttempts: number; on?: string[] };

/** Go durations: "60s", "15m", "1h30m". */
export type HelmTimeouts = { firstToken?: string; idle?: string; total?: string };

/** US dollars per million tokens. */
export type HelmPriceCap = { inputPerMTok?: number; outputPerMTok?: number };

/** A request's own narrowing (`route`), if its policy allows it. */
export type HelmNarrowing = {
    only?: string[];
    ignore?: string[];
    order?: string[];
    sort?: "price";
    maxPrice?: HelmPriceCap;
};
