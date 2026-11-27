import { useState } from "react";
import { useAction } from "../action";
import { api } from "../api";
import { when } from "../format";
import { useLoad } from "../load";
import { useSession } from "../session";
import type { Credential, Upstream } from "../types";
import { Button, Switch } from "../ui/controls";
import { Badge, Failed, Page, Table } from "../ui/layout";
import { EditUpstream } from "./upstreams/EditUpstream";
import { SetKey } from "./upstreams/SetKey";
import { UpstreamModels } from "./upstreams/UpstreamModels";

// Provider accounts: on/off, edit, and the write-only provider key.

export function Upstreams() {
    const { can } = useSession();
    const ups = useLoad<Upstream[]>("/admin/upstreams");
    const creds = useLoad<Credential[]>("/admin/credentials");
    const [editing, setEditing] = useState<Upstream | null>(null);
    const [keyFor, setKeyFor] = useState<string | null>(null);
    const [modelsOf, setModelsOf] = useState<Upstream | null>(null);
    const toggle = useAction((id: string, enabled: boolean) => api("PUT", `/admin/upstreams/${id}/enabled`, { enabled }), ups.reload);

    const stored = (id: string) => creds.data?.find((c) => c.upstream === id);
    return (
        <Page
            title="Upstreams"
            actions={
                can("upstreams:write") && (
                    <Button kind="primary" onClick={() => setEditing({ id: "", adapter: "openaicompat", baseURL: "", credential: "", enabled: false })}>
                        Add upstream
                    </Button>
                )
            }
        >
            <Failed error={ups.error ?? toggle.error} />
            <Table head={["", "Upstream", "Base URL", "Key", "Limits", ""]}>
                {ups.data?.map((u) => (
                    <tr key={u.id}>
                        <td>
                            <Switch label={`${u.id} enabled`} on={u.enabled} disabled={!can("upstreams:toggle") || toggle.busy} onChange={(on) => toggle.act(u.id, on)} />
                        </td>
                        <td>
                            <div className="row">
                                {u.id}
                                {u.notReady && (
                                    <span title={u.notReady}>
                                        <Badge tone="warn">needs a key</Badge>
                                    </span>
                                )}
                            </div>
                            <div className="muted">{u.adapter}</div>
                        </td>
                        <td className="mono">{u.baseURL}</td>
                        <td>
                            <KeyRef upstream={u} stored={stored(u.id)} />
                        </td>
                        <td className="muted">{limits(u)}</td>
                        <td>
                            <div className="row">
                                {can("upstreams:toggle") && <TestCall upstream={u.id} />}
                                {can("credentials:write") && <Button onClick={() => setKeyFor(u.id)}>Set key</Button>}
                                <Button onClick={() => setModelsOf(u)}>Models</Button>
                                {can("upstreams:write") && <Button onClick={() => setEditing(u)}>Edit</Button>}
                            </div>
                        </td>
                    </tr>
                ))}
            </Table>
            {editing && (
                <EditUpstream
                    upstream={editing}
                    close={() => setEditing(null)}
                    saved={() => {
                        setEditing(null);
                        ups.reload();
                    }}
                />
            )}
            {modelsOf && <UpstreamModels upstream={modelsOf} close={() => setModelsOf(null)} />}
            {keyFor && (
                <SetKey
                    upstream={keyFor}
                    close={() => setKeyFor(null)}
                    saved={() => {
                        setKeyFor(null);
                        creds.reload();
                    }}
                />
            )}
        </Page>
    );
}

/** TestCall makes a one-token call with the upstream's key as it is now. */
function TestCall({ upstream }: { upstream: string }) {
    const [outcome, setOutcome] = useState<{ ok: boolean; error?: string } | null>(null);
    const test = useAction(() => api<{ ok: boolean; error?: string }>("POST", `/admin/upstreams/${encodeURIComponent(upstream)}/test`), setOutcome);
    return (
        <>
            {outcome && (
                <span title={outcome.error}>
                    <Badge tone={outcome.ok ? "ok" : "bad"}>{outcome.ok ? "works" : "failed"}</Badge>
                </span>
            )}
            <Button disabled={test.busy} title={test.error?.message} onClick={() => test.act()}>
                {test.busy ? "Testing…" : "Test"}
            </Button>
        </>
    );
}

function KeyRef({ upstream, stored }: { upstream: Upstream; stored?: Credential }) {
    if (upstream.credential.startsWith("stored:")) {
        return stored ? (
            <span title={`set ${when(stored.setAt)}`}>
                stored <span className="mono">••••{stored.last4}</span>
            </span>
        ) : (
            <span className="muted">stored, not set yet</span>
        );
    }
    return <span className="mono">{upstream.credential}</span>;
}

function limits(u: Upstream): string {
    const l = u.limits ?? {};
    const parts = [l.concurrency && `${l.concurrency} in flight`, l.rpm && `${l.rpm} rpm`, l.tpm && `${l.tpm} tpm`].filter(Boolean);
    return parts.length ? parts.join(" · ") : "none";
}
