import { useState, type FormEvent } from "react";
import { Button, Field, Input } from "./ui/controls";
import { Dialog, Failed } from "./ui/layout";

/** StepUpAnswer is what confirms it's you: the password, or a code once 2FA is on. */
export type StepUpAnswer = { password: string } | { code: string };

/** StepUp asks for a fresh confirmation before a sensitive change. */
export function StepUp({
    twoFactor,
    submit,
    finish,
}: {
    twoFactor: boolean;
    submit: (answer: StepUpAnswer) => Promise<void>;
    finish: (ok: boolean) => void;
}) {
    const [value, setValue] = useState("");
    const [error, setError] = useState<Error | null>(null);
    const [busy, setBusy] = useState(false);
    const send = async (e?: FormEvent) => {
        e?.preventDefault();
        setBusy(true);
        try {
            await submit(twoFactor ? { code: value } : { password: value });
            finish(true);
        } catch (err) {
            setError(err as Error);
        } finally {
            setBusy(false);
        }
    };
    return (
        <Dialog
            title="Confirm it's you"
            onClose={() => finish(false)}
            actions={
                <>
                    <Button onClick={() => finish(false)}>Cancel</Button>
                    <Button kind="primary" onClick={() => send()} disabled={busy || value.length < (twoFactor ? 6 : 1)}>
                        Confirm
                    </Button>
                </>
            }
        >
            <form onSubmit={send}>
                <p className="muted">This change needs a fresh confirmation. It holds for 10 minutes.</p>
                <Failed error={error} />
                {twoFactor ? (
                    <Field label="Authenticator code">
                        <Input autoFocus inputMode="numeric" autoComplete="one-time-code" value={value} onChange={(e) => setValue(e.target.value)} />
                    </Field>
                ) : (
                    <Field label="Password">
                        <Input autoFocus type="password" autoComplete="current-password" value={value} onChange={(e) => setValue(e.target.value)} />
                    </Field>
                )}
            </form>
        </Dialog>
    );
}
