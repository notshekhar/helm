import { useState } from "react";
import { useAction } from "../../action";
import { api } from "../../api";
import { parseJSON, pretty } from "../../json";
import { ago } from "../../format";
import { useLoad } from "../../load";
import { useSession } from "../../session";
import type { CatalogOverride } from "../../types";
import { Button, Field, Input, TextArea } from "../../ui/controls";
import { Dialog, Failed, Table } from "../../ui/layout";

// Fixes on top of models.dev: hide an endpoint, correct a price or an id.
// helm refuses one that would break the config, with the reason.

const blank: CatalogOverride = { key: "", patch: { hidden: true }, note: "", updatedAt: "" };

const path = (key: string) => `/admin/catalog/overrides/${key.split("/").map(encodeURIComponent).join("/")}`;

export function Overrides({ changed }: { changed: () => void }) {
    const { can } = useSession();
    const all = useLoad<CatalogOverride[]>("/admin/catalog/overrides");
    const [editing, setEditing] = useState<CatalogOverride | null>(null);
    const done = () => {
        setEditing(null);
        all.reload();
        changed();
    };
    const remove = useAction((key: string) => api("DELETE", path(key)), done);
    return (
        <section>
            <div className="row spread">
                <h2>Overrides</h2>
                {can("catalog:write") && <Button onClick={() => setEditing(blank)}>Add override</Button>}
            </div>
            <Failed error={all.error ?? remove.error} />
            <Table head={["Applies to", "Change", "Note", "Updated", ""]} empty="No overrides: every model is as models.dev lists it.">
                {all.data?.map((o) => (
                    <tr key={o.key}>
                        <td className="mono">{o.key}</td>
                        <td className="mono muted clip">{JSON.stringify(o.patch)}</td>
                        <td className="muted">{o.note}</td>
                        <td className="muted nowrap">{ago(o.updatedAt)}</td>
                        <td>
                            {can("catalog:write") && (
                                <div className="row">
                                    <Button onClick={() => setEditing(o)}>Edit</Button>
                                    <Button disabled={remove.busy} onClick={() => remove.act(o.key)}>
                                        Remove
                                    </Button>
                                </div>
                            )}
                        </td>
                    </tr>
                ))}
            </Table>
            {editing && <EditOverride override={editing} close={() => setEditing(null)} saved={done} />}
        </section>
    );
}

function EditOverride({ override, close, saved }: { override: CatalogOverride; close: () => void; saved: () => void }) {
    const isNew = override.key === "";
    const [key, setKey] = useState(override.key);
    const [text, setText] = useState(pretty(override.patch));
    const [note, setNote] = useState(override.note);
    const patch = parseJSON(text);
    const save = useAction(() => api("PUT", path(key), { patch: patch.value, note }), saved);
    return (
        <Dialog
            title={isNew ? "Add override" : `Edit ${override.key}`}
            onClose={close}
            actions={
                <>
                    <Button onClick={close}>Cancel</Button>
                    <Button kind="primary" disabled={save.busy || !key || !!patch.error} onClick={() => save.act()}>
                        Save
                    </Button>
                </>
            }
        >
            <Failed error={save.error} />
            {isNew && (
                <Field label="Applies to" hint="vendor:anthropic, model:anthropic/claude-sonnet-5-5, or endpoint:<model>@<upstream>. The narrowest wins.">
                    <Input className="mono" value={key} onChange={(e) => setKey(e.target.value.trim())} placeholder="endpoint:anthropic/claude-sonnet-5-5@openrouter" />
                </Field>
            )}
            <Field
                label="Change"
                hint="Any of hidden, publicModel, displayName, price {input, output, cacheRead, cacheWrite} in micro-dollars per million tokens, caps {tools, structuredOutput}, limits {context, output}."
            >
                <TextArea aria-label="Override JSON" className="mono" value={text} onChange={(e) => setText(e.target.value)} style={{ minHeight: 160 }} />
            </Field>
            {patch.error && <p className="muted">Not valid JSON: {patch.error}</p>}
            <Field label="Note">
                <Input value={note} onChange={(e) => setNote(e.target.value)} placeholder="Why, for the next person" />
            </Field>
        </Dialog>
    );
}
