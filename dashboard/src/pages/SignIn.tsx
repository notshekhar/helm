import { useState, type FormEvent } from "react";
import { ApiError, api } from "../api";
import { Button, Field, Input } from "../ui/controls";
import { Failed } from "../ui/layout";
import type { Me } from "../types";
import "./signin.css";

// Signing in, and finishing an invite. 2FA is each person's choice, turned
// on from Account; the sign-in form asks for a code only when the server
// says the account has one.

export function SignIn({ signedIn, invite }: { signedIn: (me: Me) => void; invite?: string }) {
    return <div className="signin">{invite !== undefined ? <Setup invite={invite} signedIn={signedIn} /> : <Login signedIn={signedIn} />}</div>;
}

/** useSubmit runs a sign-in request, keeping its error and busy state. */
function useSubmit() {
    const [error, setError] = useState<Error | null>(null);
    const [busy, setBusy] = useState(false);
    const submit = async (request: () => Promise<void>) => {
        setBusy(true);
        setError(null);
        try {
            await request();
        } catch (err) {
            setError(err as Error);
        } finally {
            setBusy(false);
        }
    };
    return { error, busy, submit };
}

function Login({ signedIn }: { signedIn: (me: Me) => void }) {
    const [email, setEmail] = useState("");
    const [password, setPassword] = useState("");
    const [code, setCode] = useState("");
    const [needsCode, setNeedsCode] = useState(false);
    const { error, busy, submit } = useSubmit();
    const send = (e: FormEvent) => {
        e.preventDefault();
        submit(async () => {
            try {
                signedIn(await api<Me>("POST", "/admin/login", { email, password, code }));
            } catch (err) {
                if (err instanceof ApiError && err.errorClass === "code_required") {
                    setNeedsCode(true);
                    return;
                }
                throw err;
            }
        });
    };
    return (
        <form className="signin-box" onSubmit={send}>
            <h1>helm</h1>
            <p className="muted">Sign in to the operators' console.</p>
            <Failed error={error} />
            <Field label="Email">
                <Input type="email" autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} required />
            </Field>
            <Field label="Password">
                <Input type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required />
            </Field>
            {needsCode && (
                <Field label="Authenticator code" hint="Or one of your recovery codes.">
                    <Input autoFocus inputMode="numeric" autoComplete="one-time-code" value={code} onChange={(e) => setCode(e.target.value)} required />
                </Field>
            )}
            <Button kind="primary" type="submit" disabled={busy}>
                Sign in
            </Button>
        </form>
    );
}

function Setup({ invite: fromLink, signedIn }: { invite: string; signedIn: (me: Me) => void }) {
    const [invite, setInvite] = useState(fromLink);
    const [password, setPassword] = useState("");
    const { error, busy, submit } = useSubmit();
    const send = (e: FormEvent) => {
        e.preventDefault();
        submit(async () => {
            const me = await api<Me>("POST", "/admin/setup", { invite, password });
            location.hash = "#/";
            signedIn(me);
        });
    };
    return (
        <form className="signin-box" onSubmit={send}>
            <h1>Set up your account</h1>
            <p className="muted">Choose a password of at least 12 characters. You can turn on two-factor sign-in later, from Account.</p>
            <Failed error={error} />
            <Field label="Invite token">
                <Input className="mono" value={invite} onChange={(e) => setInvite(e.target.value)} required />
            </Field>
            <Field label="Password">
                <Input type="password" autoComplete="new-password" minLength={12} value={password} onChange={(e) => setPassword(e.target.value)} required />
            </Field>
            <Button kind="primary" type="submit" disabled={busy}>
                Continue
            </Button>
        </form>
    );
}
