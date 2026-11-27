import { useEffect, useState } from "react";
import { useAction } from "../../action";
import { api } from "../../api";
import { parseJSON, pretty } from "../../json";
import { useLoad } from "../../load";
import { go } from "../../router";
import { useSession } from "../../session";
import type { PolicyVersion } from "../../types";
import { Button, Input, TextArea } from "../../ui/controls";
import { Badge, Failed, Notice, Page } from "../../ui/layout";
import { DryRunPanel } from "./DryRunPanel";
import { Versions } from "./Versions";

const template = { name: "", models: ["*"], rules: [{ name: "everything", match: {}, strategy: "priority" }] };


/** Editor edits one named policy; name null is a new one. */
export function Editor({ name }: { name: string | null }) {
    const { can } = useSession();
    const head = useLoad<PolicyVersion>(name ? `/admin/policies/${encodeURIComponent(name)}` : null);
    const [text, setText] = useState(name ? "" : pretty(template));
    const [note, setNote] = useState("");
    const [saved, setSaved] = useState<number | null>(null);

    useEffect(() => {
        if (head.data) setText(pretty(head.data.body));
    }, [head.data]);

    const draft = parseJSON<{ name?: string }>(text);
    const target = name ?? draft.value?.name ?? "";
    const changed = !head.data || pretty(head.data.body) !== text;
    const save = useAction(
        () => api<{ version: number }>("PUT", `/admin/policies/${encodeURIComponent(target)}`, { policy: draft.value, note }),
        (r) => {
            setSaved(r.version);
            setNote("");
            if (!name) go("policies", target);
            else head.reload();
        },
    );

    return (
        <Page
            title={name ?? "New policy"}
            actions={
                <>
                    {head.data && <Badge>live v{head.data.version}</Badge>}
                    {head.data && changed && <Badge tone="warn">draft differs from live</Badge>}
                    <Button onClick={() => go("policies")}>All policies</Button>
                </>
            }
        >
            <Failed error={head.error} />
            {saved && <Notice tone="ok">Saved as v{saved}. It serves from the next request.</Notice>}
            <div className="split">
                <div>
                    <TextArea aria-label="Policy JSON" value={text} onChange={(e) => setText(e.target.value)} style={{ minHeight: 440 }} />
                    {draft.error && <Notice tone="bad">Not valid JSON: {draft.error}</Notice>}
                    <Failed error={save.error} />
                    {can("policies:write") && (
                        <div className="row" style={{ marginTop: 10 }}>
                            <Input placeholder="What changed, for the history" value={note} onChange={(e) => setNote(e.target.value)} style={{ flex: 1 }} />
                            <Button kind="primary" onClick={() => save.act()} disabled={save.busy || !!draft.error || !target || !changed}>
                                Save new version
                            </Button>
                        </div>
                    )}
                </div>
                <div>
                    {can("policies:dryrun") && <DryRunPanel name={target} draft={draft.value} />}
                    {name && (
                        <section>
                            <h2>History</h2>
                            <Versions name={name} live={head.data?.version} rolledBack={head.reload} />
                        </section>
                    )}
                </div>
            </div>
        </Page>
    );
}
