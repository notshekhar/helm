import { useMemo, useState } from "react";
import { count, ms, usd, when } from "../format";
import { useLoad } from "../load";
import type { UsageDay, UsageEvent } from "../types";
import { Button, Input, Select } from "../ui/controls";
import { Badge, Failed, Page, Table } from "../ui/layout";
import { Stats } from "../ui/stat";

// Totals come from the daily rollup; the attempt list is the newest raw
// rows, read through an index — neither aggregates raw events.

type Status = "" | "ok" | "error" | "cancelled";
const statuses: { value: Status; label: string }[] = [
    { value: "", label: "Any status" },
    { value: "ok", label: "Served" },
    { value: "error", label: "Failed" },
    { value: "cancelled", label: "Cancelled" },
];

export function Usage() {
    const days = useLoad<UsageDay[]>("/admin/usage/summary");
    const [tenant, setTenant] = useState("");
    const [status, setStatus] = useState<Status>("");
    const [applied, setApplied] = useState({ tenant: "", status: "" as Status });
    const query = new URLSearchParams({ tenant: applied.tenant, status: applied.status, limit: "200" });
    const events = useLoad<UsageEvent[]>(`/admin/usage?${query}`);

    const totals = useMemo(() => {
        const d = days.data ?? [];
        const sum = (k: "requests" | "costMicroUsd" | "inputTokens" | "outputTokens") => d.reduce((a, r) => a + r[k], 0);
        return { requests: sum("requests"), cost: sum("costMicroUsd"), input: sum("inputTokens"), output: sum("outputTokens") };
    }, [days.data]);

    return (
        <Page title="Usage">
            <Failed error={days.error ?? events.error} />
            <Stats
                items={[
                    { label: "Requests, 30 days", value: count(totals.requests) },
                    { label: "Cost, 30 days", value: usd(totals.cost) },
                    { label: "Input tokens", value: count(totals.input) },
                    { label: "Output tokens", value: count(totals.output) },
                ]}
            />
            <h2>Attempts</h2>
            <form
                className="row"
                style={{ marginBottom: 10 }}
                onSubmit={(e) => {
                    e.preventDefault();
                    setApplied({ tenant, status });
                }}
            >
                <Input aria-label="Tenant prefix" placeholder="Tenant, e.g. oboe or oboe:user:42" value={tenant} onChange={(e) => setTenant(e.target.value)} style={{ width: 280 }} />
                <Select label="Status" value={status} options={statuses} onChange={setStatus} />
                <Button type="submit">Filter</Button>
            </form>
            <Table head={["When", "Tenant", "Model", "Upstream", "Status", "Tokens in/out", "Cost", "TTFT"]}>
                {events.data?.map((e) => (
                    <tr key={e.requestId + e.attempt}>
                        <td className="muted nowrap">{when(e.createdAt)}</td>
                        <td className="mono">{e.tenant}</td>
                        <td className="mono">{e.model}</td>
                        <td className="muted">{e.endpoint.slice(e.endpoint.lastIndexOf("@") + 1)}</td>
                        <td><AttemptStatus event={e} /></td>
                        <td className="num">
                            {count(e.inputTokens)} / {count(e.outputTokens)}
                        </td>
                        <td className="num">{usd(e.costMicroUsd)}</td>
                        <td className="num">{ms(e.ttftMs)}</td>
                    </tr>
                ))}
            </Table>
            <h2>By day</h2>
            <Table head={["Day", "Product", "Policy", "Model", "Upstream", "Requests", "Cost"]}>
                {days.data?.slice(0, 200).map((d) => (
                    <tr key={[d.day, d.tenantPrefix, d.policy, d.model, d.upstream].join()}>
                        <td className="nowrap">{d.day.slice(0, 10)}</td>
                        <td>{d.tenantPrefix}</td>
                        <td>{d.policy}</td>
                        <td className="mono">{d.model}</td>
                        <td>{d.upstream}</td>
                        <td className="num">{count(d.requests)}</td>
                        <td className="num">{usd(d.costMicroUsd)}</td>
                    </tr>
                ))}
            </Table>
        </Page>
    );
}

function AttemptStatus({ event }: { event: UsageEvent }) {
    if (event.status === "ok") return <Badge tone="ok">served</Badge>;
    if (event.status === "cancelled") return <Badge>cancelled</Badge>;
    return <Badge tone="bad">{event.errorClass ?? "error"}</Badge>;
}
