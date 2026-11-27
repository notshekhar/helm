import { useCallback, useState, type ComponentType } from "react";
import { href, useRoute } from "./router";
import { SessionProvider, useSession, type StepUpPrompt } from "./session";
import { StepUp, type StepUpAnswer } from "./StepUp";
import { SignIn } from "./pages/SignIn";
import { Overview } from "./pages/Overview";
import { Upstreams } from "./pages/Upstreams";
import { Models } from "./pages/Models";
import { Callers } from "./pages/Callers";
import { Policies } from "./pages/Policies";
import { Health } from "./pages/Health";
import { Usage } from "./pages/Usage";
import { Team } from "./pages/Team";
import { Audit } from "./pages/Audit";
import { Account } from "./pages/Account";
import "./app.css";

/** Each page, the permission it needs to be listed, and its component. */
const pages: { path: string; title: string; needs: string; page: ComponentType<{ route: string[] }> }[] = [
    { path: "", title: "Overview", needs: "overview:read", page: Overview },
    { path: "upstreams", title: "Upstreams", needs: "upstreams:read", page: Upstreams },
    { path: "models", title: "Models", needs: "catalog:read", page: Models },
    { path: "callers", title: "Callers", needs: "callers:read", page: Callers },
    { path: "policies", title: "Policies", needs: "policies:read", page: Policies },
    { path: "health", title: "Health", needs: "health:read", page: Health },
    { path: "usage", title: "Usage", needs: "usage:read", page: Usage },
    { path: "team", title: "Team", needs: "operators:invite", page: Team },
    { path: "audit", title: "Audit", needs: "audit:read", page: Audit },
    { path: "account", title: "Account", needs: "self", page: Account },
];

export function App() {
    const route = useRoute();
    const [stepUp, setStepUp] = useState<{
        twoFactor: boolean;
        submit: (answer: StepUpAnswer) => Promise<void>;
        finish: (ok: boolean) => void;
    } | null>(null);
    const prompt: StepUpPrompt = useCallback(
        (twoFactor, submit) =>
            new Promise<boolean>((resolve) =>
                setStepUp({
                    twoFactor,
                    submit,
                    finish: (ok) => {
                        setStepUp(null);
                        resolve(ok);
                    },
                }),
            ),
        [],
    );
    const invite = route[0] === "setup" ? (route[1] ?? "") : undefined;
    return (
        <SessionProvider stepUp={prompt} signIn={(signedIn) => <SignIn signedIn={signedIn} invite={invite} />}>
            <Shell route={route} />
            {stepUp && <StepUp twoFactor={stepUp.twoFactor} submit={stepUp.submit} finish={stepUp.finish} />}
        </SessionProvider>
    );
}

function Shell({ route }: { route: string[] }) {
    const { me, can, signOut } = useSession();
    const visible = pages.filter((p) => can(p.needs));
    const current = visible.find((p) => p.path === (route[0] ?? "")) ?? visible[0];
    const Page = current.page;
    return (
        <div className="shell">
            <nav className="nav" aria-label="Pages">
                <div className="nav-brand">helm</div>
                {visible.map((p) => (
                    <a key={p.path} href={href(p.path)} className={`nav-link ${p === current ? "nav-current" : ""}`} aria-current={p === current ? "page" : undefined}>
                        {p.title}
                    </a>
                ))}
                <div className="nav-foot">
                    <div className="nav-who" title={me.email}>
                        {me.email}
                    </div>
                    <div className="muted">{me.role}</div>
                    <button type="button" className="nav-signout" onClick={signOut}>
                        Sign out
                    </button>
                </div>
            </nav>
            <main className="main">
                <Page route={route.slice(1)} />
            </main>
        </div>
    );
}
