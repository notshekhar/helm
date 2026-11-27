import { useEffect } from "react";
import { ago, count, ms, percent, usd } from "../format";
import { useLoad } from "../load";
import { useSession } from "../session";
import type { Live, Snapshot } from "../types";
import { Failed, Notice, Page, Table } from "../ui/layout";
import { Stats } from "../ui/stat";

/** refreshEvery is how often the live numbers update while the page is open. */
const refreshEvery = 15_000;

export function Overview() {
    const { can } = useSession();
    const snap = useLoad<Snapshot>("/admin/snapshot");
    const live = useLoad<Live>(can("usage:read") ? "/admin/usage/live" : null);
    useEffect(() => {
        const t = setInterval(() => {
            snap.reload();
            live.reload();
        }, refreshEvery);
        return () => clearInterval(t);
    }, [snap.reload, live.reload]);

    const s = snap.data;
    return (
        <Page title="Overview">
            <Failed error={snap.error ?? live.error} />
            {s?.lastError && (
                <Notice tone="bad">
                    The last config change was refused, so version {s.version} keeps serving: <span className="mono">{s.lastError}</span>
                </Notice>
            )}
            {s && (
                <Stats
                    items={[
                        { label: "Config version", value: s.version },
                        { label: "Built", value: ago(s.builtAt) },
                        { label: "Upstreams", value: s.upstreams },
                        { label: "Policies", value: s.policies },
                        { label: "Models", value: count(s.models) },
                        { label: "Endpoints", value: count(s.endpoints) },
                    ]}
                />
            )}
            {live.data && <Traffic live={live.data} />}
        </Page>
    );
}

function Traffic({ live }: { live: Live }) {
    const names = [...new Set([...live.lastHour, ...live.month].map((r) => r.upstream))].sort();
    const find = <T extends { upstream: string }>(rows: T[], name: string) => rows.find((r) => r.upstream === name);
    return (
        <>
            <h2>Per upstream</h2>
            <Table head={["Upstream", "Req/min (5 min)", "Errors (1 h)", "TTFT p50", "TTFT p95", "Spend today", "Spend this month"]} empty="No traffic recorded yet.">
                {names.map((name) => {
                    const now = find(live.last5m, name);
                    const hour = find(live.lastHour, name);
                    return (
                        <tr key={name}>
                            <td>{name}</td>
                            <td className="num">{now ? now.perMinute.toFixed(1) : "0"}</td>
                            <td className="num">{hour ? percent(hour.errors, hour.attempts) : "—"}</td>
                            <td className="num">{ms(hour?.p50Ms)}</td>
                            <td className="num">{ms(hour?.p95Ms)}</td>
                            <td className="num">{usd(find(live.today, name)?.costMicroUsd ?? 0)}</td>
                            <td className="num">{usd(find(live.month, name)?.costMicroUsd ?? 0)}</td>
                        </tr>
                    );
                })}
            </Table>
            <p className="muted">TTFT is shown as the upper edge of its bucket, so it reads a little high, never low.</p>
        </>
    );
}
