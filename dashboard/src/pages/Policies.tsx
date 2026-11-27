import { ago } from "../format";
import { useLoad } from "../load";
import { href } from "../router";
import { useSession } from "../session";
import type { PolicyVersion } from "../types";
import { Failed, Page, Table } from "../ui/layout";
import { Editor } from "./policies/Editor";
import { Inline } from "./policies/Inline";

/** newPolicy is the route of the editor for a policy not yet saved. */
export const newPolicy = "new";

export function Policies({ route }: { route: string[] }) {
    if (route[0]) return <Editor name={route[0] === newPolicy ? null : route[0]} />;
    return <List />;
}

function List() {
    const { can } = useSession();
    const heads = useLoad<PolicyVersion[]>("/admin/policies");
    return (
        <Page
            title="Policies"
            actions={
                can("policies:write") && (
                    <a className="btn btn-primary btn-link" href={href("policies", newPolicy)}>
                        New policy
                    </a>
                )
            }
        >
            <Failed error={heads.error} />
            <Table head={["Policy", "Version", "Note", "Saved"]}>
                {heads.data?.map((p) => (
                    <tr key={p.name}>
                        <td>
                            <a href={href("policies", p.name)}>{p.name}</a>
                        </td>
                        <td className="num">v{p.version}</td>
                        <td className="muted">{p.note}</td>
                        <td className="muted">{ago(p.createdAt)}</td>
                    </tr>
                ))}
            </Table>
            <Inline promoted={heads.reload} />
        </Page>
    );
}
