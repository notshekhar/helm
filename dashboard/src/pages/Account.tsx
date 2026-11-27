import { useState } from "react";
import { useAction } from "../action";
import { api } from "../api";
import { ago, when } from "../format";
import { useLoad } from "../load";
import { useSession } from "../session";
import { roles, type Role, type Session, type Token } from "../types";
import { Button, Field, Input, Select } from "../ui/controls";
import { Badge, Dialog, Failed, Notice, Page, Secret, Table } from "../ui/layout";
import { TwoFactor } from "./account/TwoFactor";

// Your own account: password, two-factor sign-in, where you're signed in,
// and access tokens.

export function Account() {
    const { me } = useSession();
    return (
        <Page title="Account">
            <p className="muted">
                {me.email} · {me.role}
            </p>
            <Password />
            <TwoFactor />
            <Sessions />
            <Tokens />
        </Page>
    );
}

function Password() {
    const [current, setCurrent] = useState("");
    const [next, setNext] = useState("");
    const [done, setDone] = useState(false);
    const change = useAction(() => api("POST", "/admin/me/password", { current, next }), () => {
        setDone(true);
        setCurrent("");
        setNext("");
    });
    return (
        <section style={{ maxWidth: 360 }}>
            <h2>Password</h2>
            {done && <Notice tone="ok">Changed. Your other sessions were signed out.</Notice>}
            <Failed error={change.error} />
            <Field label="Current password">
                <Input type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} />
            </Field>
            <Field label="New password" hint="At least 12 characters.">
                <Input type="password" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} />
            </Field>
            <Button onClick={() => change.act()} disabled={change.busy || next.length < 12 || !current}>
                Change password
            </Button>
        </section>
    );
}

function Sessions() {
    const sessions = useLoad<Session[]>("/admin/me/sessions");
    const revoke = useAction((id: string) => api("DELETE", `/admin/me/sessions/${id}`), sessions.reload);
    return (
        <section>
            <h2>Where you're signed in</h2>
            <Failed error={sessions.error ?? revoke.error} />
            <Table head={["Browser", "Address", "Signed in", "Last seen", ""]}>
                {sessions.data?.map((s) => (
                    <tr key={s.id}>
                        <td className="muted clip" title={s.userAgent}>{s.userAgent || "unknown"}</td>
                        <td className="mono">{s.ip}</td>
                        <td className="muted nowrap">{when(s.createdAt)}</td>
                        <td className="muted">{ago(s.lastSeenAt)}</td>
                        <td>
                            {s.current ? (
                                <Badge>this one</Badge>
                            ) : (
                                <Button kind="danger" onClick={() => revoke.act(s.id)}>
                                    Sign out
                                </Button>
                            )}
                        </td>
                    </tr>
                ))}
            </Table>
        </section>
    );
}

function Tokens() {
    const tokens = useLoad<Token[]>("/admin/me/tokens");
    const [creating, setCreating] = useState(false);
    const [made, setMade] = useState<string | null>(null);
    const revoke = useAction((id: string) => api("DELETE", `/admin/me/tokens/${id}`), tokens.reload);
    return (
        <section>
            <h2>Access tokens</h2>
            <p className="muted">For scripts: the same admin API with a bearer token, under the same permissions and audit log.</p>
            {made && <Secret what="token" value={made} />}
            <Failed error={tokens.error ?? revoke.error} />
            <div className="row" style={{ marginBottom: 10 }}>
                <Button onClick={() => setCreating(true)}>New token</Button>
            </div>
            <Table head={["Name", "Role", "Ends", "Last used", ""]} empty="No tokens.">
                {tokens.data?.map((t) => (
                    <tr key={t.id}>
                        <td>
                            {t.name} <span className="mono muted">…{t.last4}</span>
                        </td>
                        <td>{t.role}</td>
                        <td className="muted">{t.revoked ? "revoked" : when(t.expiresAt)}</td>
                        <td className="muted">{ago(t.lastUsedAt)}</td>
                        <td>
                            {!t.revoked && (
                                <Button kind="danger" onClick={() => revoke.act(t.id)}>
                                    Revoke
                                </Button>
                            )}
                        </td>
                    </tr>
                ))}
            </Table>
            {creating && (
                <NewToken
                    close={() => setCreating(false)}
                    made={(secret) => {
                        setCreating(false);
                        setMade(secret);
                        tokens.reload();
                    }}
                />
            )}
        </section>
    );
}

const ttls = [
    { value: "24", label: "1 day" },
    { value: "168", label: "7 days" },
    { value: "720", label: "30 days" },
    { value: "2160", label: "90 days" },
];

function NewToken({ close, made }: { close: () => void; made: (secret: string) => void }) {
    const { me } = useSession();
    const [name, setName] = useState("");
    const [role, setRole] = useState<Role>("viewer");
    const [ttl, setTTL] = useState("168");
    const create = useAction(
        () => api<Token>("POST", "/admin/me/tokens", { name, role, ttlHours: Number(ttl) }).then((t) => t.token ?? ""),
        made,
    );
    const upTo = roles.slice(0, roles.indexOf(me.role) + 1).map((r) => ({ value: r, label: r }));
    return (
        <Dialog
            title="New access token"
            onClose={close}
            actions={
                <>
                    <Button onClick={close}>Cancel</Button>
                    <Button kind="primary" onClick={() => create.act()} disabled={create.busy || !name}>
                        Create
                    </Button>
                </>
            }
        >
            <Failed error={create.error} />
            <Field label="Name">
                <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="deploy script" />
            </Field>
            <div className="row">
                <div className="field">
                    <span className="field-label">Role</span>
                    <Select label="Role" value={role} options={upTo} onChange={setRole} />
                </div>
                <div className="field">
                    <span className="field-label">Lasts</span>
                    <Select label="Lasts" value={ttl} options={ttls} onChange={setTTL} />
                </div>
            </div>
        </Dialog>
    );
}
