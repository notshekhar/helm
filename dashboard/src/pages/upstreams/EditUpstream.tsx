import { useState } from "react";
import { useAction } from "../../action";
import { api } from "../../api";
import type { Upstream } from "../../types";
import { Button, Field, Input, Select, Switch } from "../../ui/controls";
import { Dialog, Failed } from "../../ui/layout";

/** adapters are the wire formats helm speaks, with where each base URL points. */
const adapters = [
    { value: "openaicompat", label: "OpenAI-compatible", example: "https://openrouter.ai/api/v1" },
    { value: "anthropic", label: "Anthropic Messages", example: "https://api.anthropic.com" },
    { value: "google", label: "Gemini API", example: "https://generativelanguage.googleapis.com/v1beta" },
    { value: "openairesponses", label: "OpenAI Responses", example: "https://api.openai.com/v1" },
];

export function EditUpstream({ upstream, close, saved }: { upstream: Upstream; close: () => void; saved: () => void }) {
    const [u, setU] = useState(upstream);
    const isNew = upstream.id === "";
    const save = useAction(() => {
        const { id, ...body } = u;
        return api("PUT", `/admin/upstreams/${encodeURIComponent(id)}`, body);
    }, saved);
    const set = (k: keyof Upstream) => (e: React.ChangeEvent<HTMLInputElement>) => setU({ ...u, [k]: e.target.value });
    const example = adapters.find((a) => a.value === u.adapter)?.example;
    return (
        <Dialog
            title={isNew ? "Add upstream" : `Edit ${upstream.id}`}
            onClose={close}
            actions={
                <>
                    <Button onClick={close}>Cancel</Button>
                    <Button kind="primary" disabled={save.busy || !u.id} onClick={() => save.act()}>
                        Save
                    </Button>
                </>
            }
        >
            <Failed error={save.error} />
            {isNew && (
                <Field label="Id">
                    <Input value={u.id} onChange={set("id")} placeholder="groq" />
                </Field>
            )}
            <Field label="Speaks">
                <Select label="Speaks" value={u.adapter} options={adapters} onChange={(adapter) => setU({ ...u, adapter })} />
            </Field>
            <Field label="Base URL" hint="Changing it needs a fresh second factor: the key is sent here.">
                <Input className="mono" value={u.baseURL} onChange={set("baseURL")} placeholder={example} />
            </Field>
            <Field label="Key reference" hint={`env:NAME, or stored:${u.id || "<id>"} for a key set on this page.`}>
                <Input className="mono" value={u.credential} onChange={set("credential")} />
            </Field>
            <Field label="models.dev provider" hint="Leave empty for an upstream with its own model list (prox, ollama).">
                <Input value={u.catalogKey ?? ""} onChange={set("catalogKey")} />
            </Field>
            <div className="row">
                <Switch label="Free" on={!!u.free} onChange={(free) => setU({ ...u, free })} />
                <span className="muted">Free: a subscription, so every model on it costs 0</span>
            </div>
        </Dialog>
    );
}
