import { useCallback, useEffect, useState } from "react";
import { get } from "./api";

export interface Loaded<T> {
    data?: T;
    error?: Error;
    reload: () => void;
}

/** useLoad GETs path, again whenever path changes or reload is called. */
export function useLoad<T>(path: string | null): Loaded<T> {
    const [state, setState] = useState<{ data?: T; error?: Error }>({});
    const [tick, setTick] = useState(0);
    useEffect(() => {
        if (!path) return;
        let live = true;
        get<T>(path).then(
            (data) => live && setState({ data }),
            (error: Error) => live && setState((s) => ({ data: s.data, error })),
        );
        return () => {
            live = false;
        };
    }, [path, tick]);
    const reload = useCallback(() => setTick((t) => t + 1), []);
    return { ...state, reload };
}
