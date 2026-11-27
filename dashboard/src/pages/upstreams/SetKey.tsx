import { useState } from "react";
import { useAction } from "../../action";
import { api } from "../../api";
import { Button, Field, Input, Switch } from "../../ui/controls";
import { Dialog, Failed } from "../../ui/layout";

// The provider key is write-only: tested with a one-token call, stored
// encrypted, never shown again.

export function SetKey({ upstream, close, saved }: { upstream: string; close: () => void; saved: () => void }) {
    const [key, setKey] = useState("");
    const [saveAnyway, setSaveAnyway] = useState(false);
    const save = useAction(() => api("PUT", `/admin/upstreams/${upstream}/credential`, { key, saveAnyway }), saved);
    return (
        <Dialog
            title={`Provider key for ${upstream}`}
            onClose={close}
            actions={
                <>
                    <Button onClick={close}>Cancel</Button>
                    <Button kind="primary" disabled={save.busy || key.length < 8} onClick={() => save.act()}>
                        {save.busy ? "Testing…" : "Test and save"}
                    </Button>
                </>
            }
        >
            <p className="muted">helm makes a one-token call with the key before storing it, encrypted. It's never shown again — only its last four characters.</p>
            <Failed error={save.error} />
            <Field label="Key">
                <Input type="password" autoComplete="off" className="mono" value={key} onChange={(e) => setKey(e.target.value)} />
            </Field>
            <div className="row">
                <Switch label="Save even if the test call fails" on={saveAnyway} onChange={setSaveAnyway} />
                <span className="muted">Save even if the test call fails</span>
            </div>
        </Dialog>
    );
}
