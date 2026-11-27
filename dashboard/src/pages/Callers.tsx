import { useState } from "react";
import { useAction } from "../action";
import { api } from "../api";
import { when } from "../format";
import { useLoad } from "../load";
import { useSession } from "../session";
import type { Caller } from "../types";
import { Button, Field, TextArea } from "../ui/controls";
import { Dialog, Failed, Page, Secret, Table } from "../ui/layout";

// Our backends: the most each may use, and their two secret slots.

export function Callers() {
    const { can } = useSession();
    const callers = useLoad<Caller[]>("/admin/callers");
    const [editing, setEditing] = useState<Caller | null>(null);
    const [made, setMade] = useState<{ caller: string; secret: string } | null>(null);
    const add = useAction((id: string) => api<{ caller: string; secret: string }>("POST", `/admin/callers/${id}/secrets`), (r) => {
        setMade(r);
        callers.reload();
    });
    const remove = useAction((id: string, n: number) => api("DELETE", `/admin/callers/${id}/secrets/${n}`), callers.reload);

    return (
        <Page title="Callers">
            <Failed error={callers.error ?? add.error ?? remove.error} />
            {made && <Secret what={`secret for ${made.caller}`} value={made.secret} />}
            <Table head={["Caller", "Upstreams", "Models", "Tenants", "Inline policies", "Secrets", ""]}>
                {callers.data?.map((c) => (
                    <tr key={c.id}>
                        <td>{c.id}</td>
                        <td className="mono">{c.ceiling.upstreams.join(", ")}</td>
                        <td className="mono">{c.ceiling.models.join(", ")}</td>
                        <td className="mono">{c.ceiling.tenants.join(", ")}</td>
                        <td>{c.ceiling.inlinePolicies ? "allowed" : "named only"}</td>
                        <td>
                            {c.secrets.length === 0 && <span className="muted">none</span>}
                            {c.secrets.map((s) => (
                                <div className="row" key={s.n}>
                                    <span>
                                        slot {s.n} <span className="muted">· {when(s.createdAt)}</span>
                                    </span>
                                    {can("callers:secrets") && (
                                        <Button kind="danger" onClick={() => remove.act(c.id, s.n)} disabled={remove.busy}>
                                            Remove
                                        </Button>
                                    )}
                                </div>
                            ))}
                        </td>
                        <td>
                            <div className="row">
                                {can("callers:secrets") && c.secrets.length < 2 && (
                                    <Button onClick={() => add.act(c.id)} disabled={add.busy}>
                                        New secret
                                    </Button>
                                )}
                                {can("callers:write") && <Button onClick={() => setEditing(c)}>Edit ceiling</Button>}
                            </div>
                        </td>
                    </tr>
                ))}
            </Table>
            <p className="muted">Rotate by adding a second secret, moving the caller to it, then removing the first. Both work in between.</p>
            {editing && (
                <EditCeiling
                    caller={editing}
                    close={() => setEditing(null)}
                    saved={() => {
                        setEditing(null);
                        callers.reload();
                    }}
                />
            )}
        </Page>
    );
}

function EditCeiling({ caller, close, saved }: { caller: Caller; close: () => void; saved: () => void }) {
    const [text, setText] = useState(JSON.stringify(caller.ceiling, null, 2));
    const [parseError, setParseError] = useState<Error | null>(null);
    const save = useAction((ceiling: unknown) => api("PUT", `/admin/callers/${caller.id}`, { ceiling }), saved);
    const submit = () => {
        try {
            setParseError(null);
            save.act(JSON.parse(text));
        } catch (err) {
            setParseError(err as Error);
        }
    };
    return (
        <Dialog
            title={`Ceiling for ${caller.id}`}
            onClose={close}
            actions={
                <>
                    <Button onClick={close}>Cancel</Button>
                    <Button kind="primary" onClick={submit} disabled={save.busy}>
                        Save
                    </Button>
                </>
            }
        >
            <Failed error={parseError ?? save.error} />
            <Field label="Ceiling" hint="Every policy this caller uses is cut down to it. An edit that breaks the config is refused.">
                <TextArea value={text} onChange={(e) => setText(e.target.value)} style={{ minHeight: 220 }} />
            </Field>
        </Dialog>
    );
}
