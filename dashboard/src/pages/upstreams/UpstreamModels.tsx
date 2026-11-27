import { useState } from "react";
import { useAction } from "../../action";
import { api } from "../../api";
import { perMTok } from "../../format";
import { useLoad } from "../../load";
import { useSession } from "../../session";
import type { ExplicitModel, Upstream } from "../../types";
import { Button, Field, Input } from "../../ui/controls";
import { Dialog, Failed, Table } from "../../ui/layout";

// Models an upstream serves that models.dev doesn't list for it. A row
// takes its details from the same model on another upstream; a model no
// upstream lists needs a price unless the upstream is free.

const path = (up: string, model: string) => `/admin/upstreams/${encodeURIComponent(up)}/models/${model.split("/").map(encodeURIComponent).join("/")}`;

/** micro turns a $/MTok figure typed by the operator into helm's micro-dollars. */
const micro = (usd: string) => Math.round(Number(usd) * 1_000_000);

const empty = { model: "", upstreamModel: "", input: "", output: "" };

export function UpstreamModels({ upstream, close }: { upstream: Upstream; close: () => void }) {
    const { can } = useSession();
    const rows = useLoad<ExplicitModel[]>(`/admin/upstreams/${encodeURIComponent(upstream.id)}/models`);
    const remove = useAction((model: string) => api("DELETE", path(upstream.id, model)), rows.reload);
    return (
        <Dialog title={`Models on ${upstream.id}`} onClose={close} actions={<Button onClick={close}>Done</Button>}>
            <Failed error={rows.error ?? remove.error} />
            <Table head={["Model", "Sent as", "Price in / out", ""]} empty="None yet: models here come from models.dev only.">
                {rows.data?.map((m) => (
                    <tr key={m.model}>
                        <td className="mono">{m.model}</td>
                        <td className="mono muted">{m.upstreamModel}</td>
                        <td className="muted nowrap">{priceOf(upstream, m)}</td>
                        <td>
                            {can("catalog:write") && (
                                <Button disabled={remove.busy} onClick={() => remove.act(m.model)}>
                                    Remove
                                </Button>
                            )}
                        </td>
                    </tr>
                ))}
            </Table>
            {can("catalog:write") && <AddModel upstream={upstream} added={rows.reload} />}
        </Dialog>
    );
}

function priceOf(upstream: Upstream, m: ExplicitModel): string {
    if (upstream.free) return "free";
    if (!m.price) return "as listed elsewhere";
    return `${perMTok(m.price.input ?? 0)} / ${perMTok(m.price.output ?? 0)}`;
}

function AddModel({ upstream, added }: { upstream: Upstream; added: () => void }) {
    const [draft, setDraft] = useState(empty);
    const add = useAction(
        () => {
            const priced = draft.input !== "" || draft.output !== "";
            const price = priced ? { input: micro(draft.input || "0"), output: micro(draft.output || "0") } : undefined;
            return api("PUT", path(upstream.id, draft.model.trim()), { upstreamModel: draft.upstreamModel.trim(), price });
        },
        () => {
            setDraft(empty);
            added();
        },
    );
    const set = (k: keyof typeof empty) => (e: React.ChangeEvent<HTMLInputElement>) => setDraft({ ...draft, [k]: e.target.value });
    return (
        <section>
            <h2>Add a model</h2>
            <Failed error={add.error} />
            <Field label="Public id">
                <Input className="mono" value={draft.model} onChange={set("model")} placeholder="anthropic/claude-sonnet-5-5" />
            </Field>
            <Field label="Sent as" hint="The id this upstream knows the model by.">
                <Input className="mono" value={draft.upstreamModel} onChange={set("upstreamModel")} placeholder="claude-sonnet-5-5" />
            </Field>
            {!upstream.free && (
                <div className="row">
                    <Field label="Input $ / M tokens">
                        <Input inputMode="decimal" value={draft.input} onChange={set("input")} placeholder="as listed" />
                    </Field>
                    <Field label="Output $ / M tokens">
                        <Input inputMode="decimal" value={draft.output} onChange={set("output")} placeholder="as listed" />
                    </Field>
                </div>
            )}
            <Button kind="primary" disabled={add.busy || !draft.model || !draft.upstreamModel} onClick={() => add.act()}>
                Add model
            </Button>
        </section>
    );
}
