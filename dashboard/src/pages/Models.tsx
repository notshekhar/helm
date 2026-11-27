import { useMemo, useState } from "react";
import { useAction } from "../action";
import { api } from "../api";
import { count, perMTok } from "../format";
import { useLoad } from "../load";
import { useSession } from "../session";
import type { Catalog } from "../types";
import { Button, Input } from "../ui/controls";
import { Failed, Page, Table } from "../ui/layout";
import { Overrides } from "./models/Overrides";

/** shown caps the rows drawn at once; the search narrows the rest. */
const shown = 200;

export function Models() {
    const { can } = useSession();
    const cat = useLoad<Catalog>("/admin/catalog");
    const [query, setQuery] = useState("");
    const reload = useAction(() => api("POST", "/admin/catalog/reload"), cat.reload);

    const rows = useMemo(() => {
        const q = query.trim().toLowerCase();
        const models = cat.data?.models ?? [];
        return q ? models.filter((m) => m.id.toLowerCase().includes(q) || m.endpoints.some((e) => e.upstream.includes(q))) : models;
    }, [cat.data, query]);

    return (
        <Page
            title="Models"
            actions={
                <>
                    <Input placeholder="Search models or upstreams" value={query} onChange={(e) => setQuery(e.target.value)} style={{ width: 240 }} />
                    {can("catalog:reload") && (
                        <Button onClick={() => reload.act()} disabled={reload.busy}>
                            {reload.busy ? "Fetching…" : "Reload from models.dev"}
                        </Button>
                    )}
                </>
            }
        >
            <Failed error={cat.error ?? reload.error} />
            <Overrides changed={cat.reload} />
            {cat.data && (
                <p className="muted">
                    {count(rows.length)} of {count(cat.data.models.length)} models · config version {cat.data.version}
                </p>
            )}
            <Table head={["Model", "Upstream", "Sent as", "Input", "Output", "Context"]}>
                {rows.slice(0, shown).flatMap((m) =>
                    m.endpoints.map((e, i) => (
                        <tr key={m.id + e.upstream}>
                            <td>{i === 0 && <span className="mono">{m.id}</span>}</td>
                            <td>{e.upstream}</td>
                            <td className="mono muted">{e.upstreamModel}</td>
                            <td className="num">{perMTok(e.inputPrice)}</td>
                            <td className="num">{perMTok(e.outputPrice)}</td>
                            <td className="num">{e.context ? count(e.context) : "—"}</td>
                        </tr>
                    )),
                )}
            </Table>
            {rows.length > shown && <p className="muted">Showing the first {shown}; search to narrow.</p>}
            {cat.data && cat.data.unmapped.length > 0 && (
                <>
                    <h2>Unmapped</h2>
                    <p className="muted">Listed by an upstream, but helm couldn't give them a public id, so nothing routes to them.</p>
                    <Table head={["Upstream", "Model", "Why"]}>
                        {cat.data.unmapped.map((u) => (
                            <tr key={u.upstream + u.upstreamModel}>
                                <td>{u.upstream}</td>
                                <td className="mono">{u.upstreamModel}</td>
                                <td className="muted">{u.reason}</td>
                            </tr>
                        ))}
                    </Table>
                </>
            )}
        </Page>
    );
}
