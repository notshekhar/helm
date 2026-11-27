import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { ApiError, api, get, setCSRF } from "./api";
import type { StepUpAnswer } from "./StepUp";
import type { Me } from "./types";

// Who is signed in, what they may do, and the step-up rule: a change that
// needs a fresh confirmation asks for it, then retries itself.

interface Session {
    me: Me;
    can: (permission: string) => boolean;
    /** run performs a change, asking for a step-up when the server wants one. */
    run: <T>(change: () => Promise<T>) => Promise<T>;
    signedIn: (me: Me) => void;
    signOut: () => Promise<void>;
}

const SessionContext = createContext<Session | null>(null);

export function useSession(): Session {
    const s = useContext(SessionContext);
    if (!s) throw new Error("useSession outside SessionProvider");
    return s;
}

/** StepUpPrompt asks for the password, or a code with 2FA on, and submits it; false means the person cancelled. */
export type StepUpPrompt = (twoFactor: boolean, submit: (answer: StepUpAnswer) => Promise<void>) => Promise<boolean>;

interface Props {
    signIn: (signedIn: (me: Me) => void) => ReactNode;
    stepUp: StepUpPrompt;
    children: ReactNode;
}

export function SessionProvider({ signIn, stepUp, children }: Props) {
    const [me, setMe] = useState<Me | null | undefined>(undefined);
    const prompt = useRef(stepUp);
    prompt.current = stepUp;
    const twoFactor = useRef(false);
    twoFactor.current = me?.twoFactor ?? false;

    const signedIn = useCallback((next: Me) => {
        if (next.csrf) setCSRF(next.csrf);
        setMe(next);
    }, []);

    useEffect(() => {
        get<Me>("/admin/me").then(signedIn, () => setMe(null));
    }, [signedIn]);

    const run = useCallback(async <T,>(change: () => Promise<T>): Promise<T> => {
        try {
            return await change();
        } catch (err) {
            if (!(err instanceof ApiError) || err.errorClass !== "step_up_required") throw err;
            const done = await prompt.current(twoFactor.current, (answer) => api("POST", "/admin/step-up", answer).then(() => undefined));
            if (!done) throw err;
            return change();
        }
    }, []);

    const signOut = useCallback(async () => {
        await api("POST", "/admin/logout").catch(() => undefined);
        setMe(null);
    }, []);

    if (me === undefined) return null;
    if (me === null) return <>{signIn(signedIn)}</>;
    const can = (p: string) => me.permissions.includes(p);
    return <SessionContext value={{ me, can, run, signedIn, signOut }}>{children}</SessionContext>;
}
