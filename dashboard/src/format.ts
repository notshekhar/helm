// How numbers and times read on every page.

/** usd formats micro-dollars: $0.0042, $12.30, $1,204. */
export function usd(micro: number): string {
    const dollars = micro / 1_000_000;
    if (dollars === 0) return "$0";
    if (Math.abs(dollars) < 0.01) return "$" + dollars.toPrecision(2);
    return dollars.toLocaleString("en-US", { style: "currency", currency: "USD", maximumFractionDigits: 2 });
}

/** perMTok formats a price per million tokens. */
export const perMTok = (micro: number) => usd(micro) + "/M";

export const count = (n: number) => n.toLocaleString("en-US");

export function ms(n?: number): string {
    if (!n) return "—";
    return n < 1000 ? `${n} ms` : `${(n / 1000).toFixed(1)} s`;
}

export function percent(part: number, whole: number): string {
    if (!whole) return "—";
    return `${((part / whole) * 100).toFixed(1)}%`;
}

/** when is a timestamp as a short local date and time, the year only when it isn't this one; "—" for Go's zero time. */
export function when(iso?: string): string {
    if (!iso || iso.startsWith("0001-")) return "—";
    const d = new Date(iso);
    const year = d.getFullYear() === new Date().getFullYear() ? undefined : "numeric";
    return d.toLocaleString(undefined, { year, month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
}

/** ago is a short relative time: 4 s ago, 12 min ago, 3 h ago. */
export function ago(iso?: string, now = Date.now()): string {
    if (!iso || iso.startsWith("0001-")) return "never";
    const s = Math.round((now - new Date(iso).getTime()) / 1000);
    if (s < 60) return `${s} s ago`;
    if (s < 3600) return `${Math.round(s / 60)} min ago`;
    if (s < 86400) return `${Math.round(s / 3600)} h ago`;
    return `${Math.round(s / 86400)} d ago`;
}
