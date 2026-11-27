import type { ReactNode } from "react";

/** Stats is a hairline strip of headline numbers. */
export function Stats({ items }: { items: { label: string; value: ReactNode }[] }) {
    return (
        <div className="stats">
            {items.map((s) => (
                <div className="stat" key={s.label}>
                    <div className="stat-label">{s.label}</div>
                    <div className="stat-value">{s.value}</div>
                </div>
            ))}
        </div>
    );
}
