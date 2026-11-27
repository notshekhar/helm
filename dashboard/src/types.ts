// The admin API's answers, as internal/admin and internal/store write them.

export type Role = "viewer" | "operator" | "admin" | "owner";
export const roles: Role[] = ["viewer", "operator", "admin", "owner"];

export interface Me {
    id: string;
    email: string;
    role: Role;
    steppedUp: boolean;
    /** twoFactor: the account has an authenticator; sign-in and step-up then ask for its code. */
    twoFactor: boolean;
    permissions: string[];
    csrf?: string;
}

export interface Snapshot {
    version: number;
    builtAt: string;
    upstreams: number;
    policies: number;
    callers: number;
    models: number;
    endpoints: number;
    lastError?: string;
}

export interface Upstream {
    id: string;
    adapter: string;
    baseURL: string;
    credential: string;
    catalogKey?: string;
    free?: boolean;
    options?: { reasoning?: string; reportCost?: boolean };
    limits?: { concurrency?: number; rpm?: number; tpm?: number };
    enabled: boolean;
    notReady?: string;
}

export interface Credential {
    upstream: string;
    last4: string;
    setBy?: string;
    setAt: string;
}

export interface PolicyVersion {
    name: string;
    version: number;
    body: unknown;
    note: string;
    createdBy?: string;
    createdAt: string;
}

export interface Ceiling {
    upstreams: string[];
    models: string[];
    kinds?: string[];
    tenants: string[];
    maxPrice?: unknown;
    inlinePolicies: boolean;
}

export interface Caller {
    id: string;
    ceiling: Ceiling;
    secrets: { n: number; createdAt: string }[];
}

export type HealthState = "healthy" | "cooling_down" | "open" | "half_open";

export interface EndpointHealth {
    endpoint: string;
    upstream: string;
    model: string;
    state: HealthState;
    until?: string;
    ttftMs?: number;
}

export interface DryRun {
    rule: string;
    candidates: (EndpointHealth & { upstreamModel: string; inputPrice: number; outputPrice: number })[];
    dropped: { endpoint: string; by: string }[];
}

export interface CatalogModel {
    id: string;
    name: string;
    endpoints: {
        upstream: string;
        upstreamModel: string;
        kind: string;
        inputPrice: number;
        outputPrice: number;
        context?: number;
        deprecated?: boolean;
    }[];
}

export interface Catalog {
    version: number;
    models: CatalogModel[];
    unmapped: { upstream: string; upstreamModel: string; reason: string }[];
}

export interface UpstreamLive {
    upstream: string;
    attempts: number;
    errors: number;
    perMinute: number;
    p50Ms?: number;
    p95Ms?: number;
}

export interface UpstreamSpend {
    upstream: string;
    requests: number;
    costMicroUsd: number;
}

export interface Live {
    last5m: UpstreamLive[];
    lastHour: UpstreamLive[];
    today: UpstreamSpend[];
    month: UpstreamSpend[];
}

export interface UsageEvent {
    requestId: string;
    attempt: number;
    final: boolean;
    caller: string;
    tenant: string;
    policy: string;
    model: string;
    endpoint: string;
    status: string;
    errorClass?: string;
    inputTokens: number;
    outputTokens: number;
    costMicroUsd: number;
    reportedCostMicroUsd?: number;
    ttftMs?: number;
    durationMs: number;
    createdAt: string;
}

export interface UsageDay {
    day: string;
    tenantPrefix: string;
    policy: string;
    model: string;
    upstream: string;
    requests: number;
    attempts: number;
    inputTokens: number;
    outputTokens: number;
    costMicroUsd: number;
}

export interface Operator {
    id: string;
    email: string;
    role: Role;
    active: boolean;
    twoFactor: boolean;
    createdAt: string;
    lastActiveAt: string;
}

export interface Session {
    id: string;
    ip: string;
    userAgent: string;
    createdAt: string;
    lastSeenAt: string;
    current: boolean;
}

export interface Token {
    id: string;
    name: string;
    role: Role;
    last4: string;
    stepUp: boolean;
    createdAt: string;
    expiresAt: string;
    lastUsedAt: string;
    revoked: boolean;
    token?: string;
}

export interface AuditEntry {
    id: number;
    at: string;
    operatorId?: string;
    tokenId?: string;
    ip?: string;
    action: string;
    target?: string;
    before?: unknown;
    after?: unknown;
}

export interface InlinePolicy {
    hash: string;
    caller: string;
    label: string;
    body: { name?: string };
    firstSeen: string;
    lastSeen: string;
}

export interface CatalogOverride {
    key: string;
    patch: Record<string, unknown>;
    note: string;
    updatedBy?: string;
    updatedAt: string;
}

export interface ExplicitModel {
    model: string;
    upstreamModel: string;
    name?: string;
    price?: { input?: number; output?: number };
}
