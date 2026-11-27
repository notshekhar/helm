import { useEffect } from "react";
import { useAction } from "../../action";
import { api } from "../../api";
import { ago } from "../../format";
import { useLoad } from "../../load";
import { useSession } from "../../session";
import type { PolicyVersion } from "../../types";
import { Button } from "../../ui/controls";
import { Badge, Failed, Table } from "../../ui/layout";

/** Versions is a policy's history, newest first, with rollback. */
export function Versions({ name, live, rolledBack }: { name: string; live?: number; rolledBack: () => void }) {
    const { can } = useSession();
    const versions = useLoad<PolicyVersion[]>(`/admin/policies/${encodeURIComponent(name)}/versions`);
    const rollback = useAction((version: number) => api("POST", `/admin/policies/${encodeURIComponent(name)}/rollback`, { version }), rolledBack);
    useEffect(versions.reload, [live, versions.reload]);
    return (
        <>
            <Failed error={versions.error ?? rollback.error} />
            <Table head={["", "Note", "Saved", ""]}>
                {versions.data?.map((v) => (
                    <tr key={v.version}>
                        <td className="num">v{v.version}</td>
                        <td className="muted">{v.note}</td>
                        <td className="muted">{ago(v.createdAt)}</td>
                        <td>
                            {v.version === live ? (
                                <Badge tone="ok">live</Badge>
                            ) : (
                                can("policies:write") && (
                                    <Button onClick={() => rollback.act(v.version)} disabled={rollback.busy}>
                                        Roll back
                                    </Button>
                                )
                            )}
                        </td>
                    </tr>
                ))}
            </Table>
        </>
    );
}
