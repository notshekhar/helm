import { useState } from "react";
import { useAction } from "../action";
import { api } from "../api";
import { ago } from "../format";
import { useLoad } from "../load";
import { href } from "../router";
import { useSession } from "../session";
import { roles, type Operator, type Role } from "../types";
import { Button, Field, Input, Select } from "../ui/controls";
import { Badge, Dialog, Failed, Page, Secret, Table } from "../ui/layout";

// People: invite, change roles, deactivate, reset 2FA. The server decides
// who may grant what; the page offers only what makes sense.

/** grantable is what role may hand out: owners anything, admins up to operator. */
function grantable(role: Role): Role[] {
    return role === "owner" ? roles : roles.filter((r) => r === "viewer" || r === "operator");
}

const roleOptions = (list: Role[]) => list.map((r) => ({ value: r, label: r }));

export function Team() {
    const { me, can } = useSession();
    const people = useLoad<Operator[]>("/admin/operators");
    const [inviting, setInviting] = useState(false);
    const [link, setLink] = useState<{ email: string; token: string } | null>(null);
    const setRole = useAction((id: string, role: Role) => api("PUT", `/admin/operators/${id}/role`, { role }), people.reload);
    const deactivate = useAction((id: string) => api("POST", `/admin/operators/${id}/deactivate`), people.reload);
    const reset2FA = useAction(
        (p: Operator) => api<{ invite: string }>("POST", `/admin/operators/${p.id}/reset-2fa`).then((r) => ({ email: p.email, token: r.invite })),
        (r) => {
            setLink(r);
            people.reload();
        },
    );
    const manage = can("operators:manage");

    return (
        <Page title="Team" actions={<Button kind="primary" onClick={() => setInviting(true)}>Invite</Button>}>
            <Failed error={people.error ?? setRole.error ?? deactivate.error ?? reset2FA.error} />
            {link && <InviteLink {...link} />}
            <Table head={["Person", "Role", "2FA", "Last active", ""]}>
                {people.data?.map((p) => (
                    <tr key={p.id}>
                        <td>
                            {p.email} {p.id === me.id && <span className="muted">(you)</span>}
                        </td>
                        <td>
                            {p.id !== me.id && p.active && grantable(me.role).includes(p.role) ? (
                                <Select label={`Role of ${p.email}`} value={p.role} options={roleOptions(grantable(me.role))} onChange={(r) => setRole.act(p.id, r)} />
                            ) : (
                                p.role
                            )}
                        </td>
                        <td>{p.twoFactor ? <Badge tone="ok">on</Badge> : <Badge tone="warn">not set up</Badge>}</td>
                        <td className="muted">{p.active ? ago(p.lastActiveAt) : "deactivated"}</td>
                        <td>
                            {manage && p.id !== me.id && p.active && (
                                <div className="row">
                                    <Button onClick={() => reset2FA.act(p)}>Reset 2FA</Button>
                                    <Button kind="danger" onClick={() => deactivate.act(p.id)}>
                                        Deactivate
                                    </Button>
                                </div>
                            )}
                        </td>
                    </tr>
                ))}
            </Table>
            {inviting && (
                <InviteDialog
                    roles={grantable(me.role)}
                    close={() => setInviting(false)}
                    invited={(r) => {
                        setInviting(false);
                        setLink(r);
                        people.reload();
                    }}
                />
            )}
        </Page>
    );
}

function InviteLink({ email, token }: { email: string; token: string }) {
    const url = `${location.origin}${location.pathname}${href("setup", token)}`;
    return <Secret what={`setup link for ${email} (valid 48 hours)`} value={url} />;
}

function InviteDialog({ roles: allowed, close, invited }: { roles: Role[]; close: () => void; invited: (r: { email: string; token: string }) => void }) {
    const [email, setEmail] = useState("");
    const [role, setRole] = useState<Role>("viewer");
    const send = useAction(
        () => api<{ invite: string }>("POST", "/admin/operators", { email, role }).then((r) => ({ email, token: r.invite })),
        invited,
    );
    return (
        <Dialog
            title="Invite someone"
            onClose={close}
            actions={
                <>
                    <Button onClick={close}>Cancel</Button>
                    <Button kind="primary" onClick={() => send.act()} disabled={send.busy || !email.includes("@")}>
                        Make setup link
                    </Button>
                </>
            }
        >
            <Failed error={send.error} />
            <Field label="Email">
                <Input type="email" value={email} onChange={(e) => setEmail(e.target.value)} />
            </Field>
            <div className="field">
                <span className="field-label">Role</span>
                <Select label="Role" value={role} options={roleOptions(allowed)} onChange={setRole} />
            </div>
        </Dialog>
    );
}
