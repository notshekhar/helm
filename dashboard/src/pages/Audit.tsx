import { useState } from "react";
import { when } from "../format";
import { useLoad } from "../load";
import type { AuditEntry, Operator } from "../types";
import { Button, Input } from "../ui/controls";
import { Failed, Page, Table } from "../ui/layout";

/** Audit is the append-only log of every change and sign-in, newest first. */
export function Audit() {
    const [action, setAction] = useState("");
    const [applied, setApplied] = useState("");
    const log = useLoad<AuditEntry[]>(`/admin/audit?${new URLSearchParams(applied ? { action: applied } : {})}`);
    const people = useLoad<Operator[]>("/admin/operators");
    const who = (id?: string) => people.data?.find((p) => p.id === id)?.email ?? id ?? "helm";
    return (
        <Page title="Audit">
            <form
                className="row"
                style={{ marginBottom: 10 }}
                onSubmit={(e) => {
                    e.preventDefault();
                    setApplied(action.trim());
                }}
            >
                <Input aria-label="Action" placeholder="Action, e.g. policy.save" value={action} onChange={(e) => setAction(e.target.value)} style={{ width: 240 }} />
                <Button type="submit">Filter</Button>
            </form>
            <Failed error={log.error} />
            <Table head={["When", "Who", "Action", "Target", "Change"]}>
                {log.data?.map((e) => (
                    <tr key={e.id}>
                        <td className="muted nowrap">{when(e.at)}</td>
                        <td>
                            {who(e.operatorId)}
                            {e.tokenId && <span className="muted"> · token</span>}
                        </td>
                        <td className="mono">{e.action}</td>
                        <td className="mono muted">{e.target}</td>
                        <td className="mono muted">
                            <Change before={e.before} after={e.after} />
                        </td>
                    </tr>
                ))}
            </Table>
        </Page>
    );
}

/** brief caps a change's JSON so one big policy doesn't fill the page. */
const brief = (v: unknown) => {
    const s = JSON.stringify(v);
    return s.length > 120 ? s.slice(0, 117) + "…" : s;
};

function Change({ before, after }: { before?: unknown; after?: unknown }) {
    if (before === undefined && after === undefined) return null;
    return (
        <>
            {before !== undefined && <div>− {brief(before)}</div>}
            {after !== undefined && <div>+ {brief(after)}</div>}
        </>
    );
}
