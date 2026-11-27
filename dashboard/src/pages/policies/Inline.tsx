import { useState } from "react";
import { useAction } from "../../action";
import { api } from "../../api";
import { ago } from "../../format";
import { useLoad } from "../../load";
import { href } from "../../router";
import { useSession } from "../../session";
import type { InlinePolicy } from "../../types";
import { Button } from "../../ui/controls";
import { Failed, Notice, Table } from "../../ui/layout";

// Inline policies callers have sent, newest first. Promoting one saves it
// as a named policy, so the caller can switch to x-helm-policy.

export function Inline({ promoted }: { promoted: () => void }) {
    const { can } = useSession();
    const seen = useLoad<InlinePolicy[]>("/admin/policies/inline");
    const [saved, setSaved] = useState<{ name: string; version: number } | null>(null);
    const promote = useAction(
        (hash: string) => api<{ name: string; version: number }>("POST", `/admin/policies/inline/${encodeURIComponent(hash)}/promote`),
        (r) => {
            setSaved(r);
            promoted();
        },
    );
    if (!seen.data?.length && !seen.error) return null;
    return (
        <section>
            <h2>Inline policies</h2>
            <p className="muted">Sent with a request instead of named. Promote one to edit it here and give it a history.</p>
            <Failed error={seen.error ?? promote.error} />
            {saved && (
                <Notice tone="ok">
                    Saved as <a href={href("policies", saved.name)}>{saved.name}</a> v{saved.version}.
                </Notice>
            )}
            <Table head={["Name", "Caller", "Hash", "Last seen", ""]}>
                {seen.data?.map((p) => (
                    <tr key={p.hash}>
                        <td>{p.body.name ?? p.label ?? "—"}</td>
                        <td>{p.caller}</td>
                        <td className="mono muted" title={p.hash}>
                            {p.hash.slice(7, 19)}
                        </td>
                        <td className="muted nowrap" title={`first seen ${ago(p.firstSeen)}`}>
                            {ago(p.lastSeen)}
                        </td>
                        <td>
                            {can("policies:write") && (
                                <Button disabled={promote.busy} onClick={() => promote.act(p.hash)}>
                                    Promote
                                </Button>
                            )}
                        </td>
                    </tr>
                ))}
            </Table>
        </section>
    );
}
