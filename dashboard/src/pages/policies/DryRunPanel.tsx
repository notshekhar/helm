import { useState } from "react";
import { useAction } from "../../action";
import { api } from "../../api";
import { perMTok } from "../../format";
import { useLoad } from "../../load";
import type { Caller, DryRun } from "../../types";
import { Button, Input, Select, Switch } from "../../ui/controls";
import { Failed, HealthBadge, Table } from "../../ui/layout";

/** DryRunPanel plans one request under the draft and shows every candidate's state. */
export function DryRunPanel({ name, draft }: { name: string; draft?: unknown }) {
    const callers = useLoad<Caller[]>("/admin/callers");
    const [caller, setCaller] = useState("oboe");
    const [tenant, setTenant] = useState("oboe:user:1");
    const [model, setModel] = useState("anthropic/claude-sonnet-4-5");
    const [tools, setTools] = useState(false);
    const [result, setResult] = useState<DryRun | null>(null);
    const [showDropped, setShowDropped] = useState(false);
    const run = useAction(
        () => api<DryRun>("POST", `/admin/policies/${encodeURIComponent(name || "draft")}/dry-run`, { policy: draft, request: { caller, tenant, model, tools } }),
        setResult,
    );
    const options = (callers.data ?? []).map((c) => ({ value: c.id, label: c.id }));
    return (
        <section>
            <h2>Dry run</h2>
            <div className="row">
                <Select label="Caller" value={caller} options={options.length ? options : [{ value: caller, label: caller }]} onChange={setCaller} />
                <Input aria-label="Tenant" value={tenant} onChange={(e) => setTenant(e.target.value)} style={{ width: 150 }} />
            </div>
            <div className="row" style={{ marginTop: 8 }}>
                <Input aria-label="Model" className="mono" value={model} onChange={(e) => setModel(e.target.value)} style={{ flex: 1 }} />
                <Switch label="Needs tools" on={tools} onChange={setTools} />
                <span className="muted">tools</span>
                <Button onClick={() => run.act()} disabled={run.busy || !draft}>
                    Plan
                </Button>
            </div>
            <Failed error={run.error} />
            {result && (
                <div style={{ marginTop: 10 }}>
                    <p className="muted">Rule: {result.rule || "the catch-all"}</p>
                    <Table head={["#", "Endpoint", "State", "Input", "Output"]} empty="No endpoint can serve this request.">
                        {result.candidates.map((c, i) => (
                            <tr key={c.endpoint}>
                                <td className="num">{i + 1}</td>
                                <td>
                                    <div className="mono">{c.model}</div>
                                    <div className="muted">{c.upstream}</div>
                                </td>
                                <td>
                                    <HealthBadge state={c.state} />
                                </td>
                                <td className="num">{perMTok(c.inputPrice)}</td>
                                <td className="num">{perMTok(c.outputPrice)}</td>
                            </tr>
                        ))}
                    </Table>
                    {result.dropped.length > 0 && (
                        <>
                            <Button onClick={() => setShowDropped((s) => !s)} style={{ marginTop: 8 }}>
                                {showDropped ? "Hide" : "Show"} {result.dropped.length} left out
                            </Button>
                            {showDropped && (
                                <ul className="mono muted">
                                    {result.dropped.map((d) => (
                                        <li key={d.endpoint}>
                                            {d.endpoint} — {d.by}
                                        </li>
                                    ))}
                                </ul>
                            )}
                        </>
                    )}
                </div>
            )}
        </section>
    );
}
