import { useState } from "react";
import { useAction } from "../../action";
import { api, get } from "../../api";
import { useSession } from "../../session";
import type { Me } from "../../types";
import { Button, Field, Input } from "../../ui/controls";
import { Badge, Failed, Notice } from "../../ui/layout";

// Two-factor sign-in, the person's own choice. Turning it on is two
// steps — scan a key, then type the code it shows — so a mistyped key
// never locks anyone out.

export function TwoFactor() {
    const { me, signedIn } = useSession();
    const [secret, setSecret] = useState("");
    const [recoveryCodes, setRecoveryCodes] = useState<string[]>([]);
    const refresh = () => get<Me>("/admin/me").then(signedIn);
    const begin = useAction(() => api<{ totpSecret: string }>("POST", "/admin/me/2fa"), (r) => setSecret(r.totpSecret));
    const turnOff = useAction(() => api("DELETE", "/admin/me/2fa"), () => {
        setRecoveryCodes([]);
        refresh();
    });
    const confirmed = (codes: string[]) => {
        setSecret("");
        setRecoveryCodes(codes);
        refresh();
    };
    return (
        <section style={{ maxWidth: 460 }}>
            <h2>
                Two-factor sign-in <Badge tone={me.twoFactor ? "ok" : undefined}>{me.twoFactor ? "on" : "off"}</Badge>
            </h2>
            <Failed error={begin.error ?? turnOff.error} />
            {recoveryCodes.length > 0 && <RecoveryCodes codes={recoveryCodes} />}
            {secret ? (
                <Confirm secret={secret} confirmed={confirmed} cancel={() => setSecret("")} />
            ) : me.twoFactor ? (
                <>
                    <p className="muted">Signing in asks for your password and a code from your authenticator app.</p>
                    <Button kind="danger" disabled={turnOff.busy} onClick={() => turnOff.act()}>
                        Turn off
                    </Button>
                </>
            ) : (
                <>
                    <p className="muted">Off: signing in asks for your password only. Turn it on to also ask for a code from an authenticator app.</p>
                    <Button disabled={begin.busy} onClick={() => begin.act()}>
                        Turn on
                    </Button>
                </>
            )}
        </section>
    );
}

function Confirm({ secret, confirmed, cancel }: { secret: string; confirmed: (codes: string[]) => void; cancel: () => void }) {
    const [code, setCode] = useState("");
    const confirm = useAction(
        () => api<{ recoveryCodes: string[] }>("POST", "/admin/me/2fa/confirm", { code }).then((r) => r.recoveryCodes),
        confirmed,
    );
    return (
        <>
            <p className="muted">Add this key to your authenticator app (time-based, 6 digits), then type the code it shows.</p>
            <code className="secret">{secret}</code>
            <Failed error={confirm.error} />
            <Field label="Authenticator code">
                <Input autoFocus inputMode="numeric" autoComplete="one-time-code" value={code} onChange={(e) => setCode(e.target.value)} />
            </Field>
            <div className="row">
                <Button kind="primary" disabled={confirm.busy || code.length < 6} onClick={() => confirm.act()}>
                    Confirm
                </Button>
                <Button onClick={cancel}>Cancel</Button>
            </div>
        </>
    );
}

function RecoveryCodes({ codes }: { codes: string[] }) {
    return (
        <Notice tone="warn">
            Save these recovery codes somewhere safe. Each signs you in once without your authenticator, and they won't be shown again.
            <ul className="codes mono">
                {codes.map((c) => (
                    <li key={c}>{c}</li>
                ))}
            </ul>
        </Notice>
    );
}
