import { useState } from "react";
import { useAction } from "../action";
import { api } from "../api";
import { ms, when } from "../format";
import { useLoad } from "../load";
import { useSession } from "../session";
import type { EndpointHealth } from "../types";
import { Button, Switch } from "../ui/controls";
import { Failed, HealthBadge, Page, Table } from "../ui/layout";
import { Stats } from "../ui/stat";

export function Health() {
    const { can } = useSession();
    const health = useLoad<EndpointHealth[]>("/admin/health");
    const [troubleOnly, setTroubleOnly] = useState(true);
    const reset = useAction((endpoint: string) => api("POST", "/admin/health/reset", { endpoint }), health.reload);

    const all = health.data ?? [];
    const trouble = all.filter((h) => h.state !== "healthy");
    const rows = troubleOnly ? trouble : all;
    return (
        <Page
            title="Health"
            actions={
                <>
                    <Switch label="Only endpoints in trouble" on={troubleOnly} onChange={setTroubleOnly} />
                    <span className="muted">Only endpoints in trouble</span>
                    <Button onClick={health.reload}>Refresh</Button>
                </>
            }
        >
            <Failed error={health.error ?? reset.error} />
            <Stats
                items={[
                    { label: "Endpoints", value: all.length },
                    { label: "Cooling down", value: all.filter((h) => h.state === "cooling_down").length },
                    { label: "Circuit open", value: all.filter((h) => h.state === "open" || h.state === "half_open").length },
                ]}
            />
            <Table head={["Endpoint", "State", "Until", "TTFT", ""]} empty={troubleOnly ? "Every endpoint is healthy." : undefined}>
                {rows.map((h) => (
                    <tr key={h.endpoint}>
                        <td className="mono">{h.endpoint}</td>
                        <td>
                            <HealthBadge state={h.state} />
                        </td>
                        <td className="muted">{h.until ? when(h.until) : "—"}</td>
                        <td className="num">{ms(h.ttftMs)}</td>
                        <td>
                            {can("health:reset") && h.state !== "healthy" && (
                                <Button onClick={() => reset.act(h.endpoint)} disabled={reset.busy}>
                                    Reset
                                </Button>
                            )}
                        </td>
                    </tr>
                ))}
            </Table>
            <p className="muted">State is this instance's own; each helm instance tracks its endpoints separately.</p>
        </Page>
    );
}
