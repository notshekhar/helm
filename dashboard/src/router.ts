import { useEffect, useState } from "react";

// Routing by #hash: the page is one file served at /dashboard/, so the
// path never changes and nothing depends on where helm mounts it.

function parts(): string[] {
    return location.hash.replace(/^#\/?/, "").split("/").filter(Boolean).map(decodeURIComponent);
}

/** useRoute is the current route as path parts: #/policies/default → ["policies", "default"]. */
export function useRoute(): string[] {
    const [route, setRoute] = useState(parts);
    useEffect(() => {
        const update = () => setRoute(parts());
        addEventListener("hashchange", update);
        return () => removeEventListener("hashchange", update);
    }, []);
    return route;
}

export function href(...path: string[]): string {
    return "#/" + path.map(encodeURIComponent).join("/");
}

export function go(...path: string[]) {
    location.hash = href(...path);
}
