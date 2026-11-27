import { useCallback, useState } from "react";
import { useSession } from "./session";

/**
 * useAction runs a change the way every button does: busy while it runs,
 * its error kept to show, a step-up asked for when needed, and then done
 * (usually a reload) on success.
 */
export function useAction<A extends unknown[], T>(change: (...args: A) => Promise<T>, done?: (result: T) => void) {
    const { run } = useSession();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<Error | null>(null);
    const act = useCallback(
        async (...args: A) => {
            setBusy(true);
            setError(null);
            try {
                const result = await run(() => change(...args));
                done?.(result);
                return result;
            } catch (err) {
                setError(err as Error);
                return undefined;
            } finally {
                setBusy(false);
            }
        },
        [run, change, done],
    );
    return { act, busy, error, clearError: () => setError(null) };
}
