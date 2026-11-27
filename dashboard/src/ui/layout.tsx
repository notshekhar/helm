import { useEffect, useRef, type ReactNode } from "react";
import type { HealthState } from "../types";
import "./layout.css";

// The pieces every page is built from: a header, tables, status marks,
// notices and a dialog.

export function Page({ title, actions, children }: { title: string; actions?: ReactNode; children: ReactNode }) {
    return (
        <section className="page">
            <header className="page-head">
                <h1>{title}</h1>
                {actions && <div className="page-actions">{actions}</div>}
            </header>
            {children}
        </section>
    );
}

export function Table({ head, children, empty }: { head: ReactNode[]; children: ReactNode; empty?: string }) {
    const rows = Array.isArray(children) ? children.flat().filter(Boolean) : children ? [children] : [];
    return (
        <div className="table-wrap">
            <table className="table">
                <thead>
                    <tr>
                        {head.map((h, i) => (
                            <th key={i}>{h}</th>
                        ))}
                    </tr>
                </thead>
                <tbody>
                    {rows.length > 0 ? (
                        children
                    ) : (
                        <tr>
                            <td colSpan={head.length} className="table-empty">
                                {empty ?? "Nothing here yet."}
                            </td>
                        </tr>
                    )}
                </tbody>
            </table>
        </div>
    );
}

type Tone = "ok" | "warn" | "bad" | "plain";

export function Badge({ tone = "plain", children }: { tone?: Tone; children: ReactNode }) {
    return <span className={`badge badge-${tone}`}>{children}</span>;
}

const healthTone: Record<HealthState, Tone> = { healthy: "ok", cooling_down: "warn", half_open: "warn", open: "bad" };
const healthLabel: Record<HealthState, string> = { healthy: "healthy", cooling_down: "cooling down", half_open: "half open", open: "circuit open" };

export function HealthBadge({ state }: { state: HealthState }) {
    return <Badge tone={healthTone[state]}>{healthLabel[state]}</Badge>;
}

export function Notice({ tone = "plain", children }: { tone?: Tone; children: ReactNode }) {
    return (
        <div className={`notice notice-${tone}`} role={tone === "bad" ? "alert" : undefined}>
            {children}
        </div>
    );
}

/** Failed shows a load or action error, or nothing. */
export function Failed({ error }: { error?: Error | null }) {
    return error ? <Notice tone="bad">{error.message}</Notice> : null;
}

/** Dialog is modal: focus moves in, Escape closes, the page behind is inert. */
export function Dialog({ title, onClose, children, actions }: { title: string; onClose: () => void; children: ReactNode; actions: ReactNode }) {
    const box = useRef<HTMLDivElement>(null);
    useEffect(() => {
        box.current?.querySelector<HTMLElement>("input, textarea, button")?.focus();
        const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
        addEventListener("keydown", onKey);
        return () => removeEventListener("keydown", onKey);
    }, [onClose]);
    return (
        <div className="dialog-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
            <div className="dialog" role="dialog" aria-modal="true" aria-label={title} ref={box}>
                <h1>{title}</h1>
                <div className="dialog-body">{children}</div>
                <div className="dialog-actions">{actions}</div>
            </div>
        </div>
    );
}

/** Secret shows a value that is shown once and never again. */
export function Secret({ value, what }: { value: string; what: string }) {
    return (
        <Notice tone="warn">
            <div>Copy this {what} now — helm keeps only a hash and won't show it again.</div>
            <code className="secret">{value}</code>
        </Notice>
    );
}
