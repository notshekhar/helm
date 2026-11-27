import { SQL } from "bun";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

// A real helm for the browser test: built from source, on its own schema
// of HELM_TEST_DATABASE_URL, on high ports, with one owner invited.

const repo = join(import.meta.dir, "..", "..");
const schema = "helm_e2e_dashboard";
export const adminPort = 47361;
const apiPort = 47360;
const upstreamPort = 47362;

/**
 * fakeOpenRouter answers every chat call with one word, so the upstream
 * test button works without leaving the machine.
 */
function fakeOpenRouter() {
    return Bun.serve({
        hostname: "127.0.0.1",
        port: upstreamPort,
        fetch: () =>
            Response.json({
                id: "r1",
                object: "chat.completion",
                created: 1,
                model: "m",
                choices: [{ index: 0, message: { role: "assistant", content: "hi" }, finish_reason: "stop" }],
                usage: { prompt_tokens: 1, completion_tokens: 1 },
            }),
    });
}

export interface Helm {
    admin: string;
    ownerInvite: string;
    stop: () => Promise<void>;
}

async function run(cmd: string[], env: Record<string, string>): Promise<string> {
    const p = Bun.spawn(cmd, { cwd: repo, env: { ...process.env, ...env }, stdout: "pipe", stderr: "pipe" });
    const [out, err, code] = await Promise.all([new Response(p.stdout).text(), new Response(p.stderr).text(), p.exited]);
    if (code !== 0) throw new Error(`${cmd.join(" ")}: exit ${code}\n${out}${err}`);
    return out;
}

/** freshSchema drops and recreates the test's schema and returns a URL that uses it. */
async function freshSchema(base: string): Promise<string> {
    const db = new SQL(base);
    await db.unsafe(`drop schema if exists ${schema} cascade; create schema ${schema}`);
    await db.close();
    const url = new URL(base);
    url.searchParams.set("search_path", schema);
    return url.toString();
}

async function waitReady(url: string, log: () => string) {
    for (let i = 0; i < 100; i++) {
        if (await fetch(url).then((r) => r.ok, () => false)) return;
        await Bun.sleep(100);
    }
    throw new Error(`helm never became ready:\n${log()}`);
}

export async function startHelm(base: string): Promise<Helm> {
    const dir = mkdtempSync(join(tmpdir(), "helm-dash-"));
    const bin = join(dir, "helm");
    await run(["go", "build", "-o", bin, "./cmd/helm"], { CGO_ENABLED: "0" });
    // its own HELM_HOME, so the binary never reads the real ~/.helm/.env
    const env = { HELM_DATABASE_URL: await freshSchema(base), HELM_HOME: dir };
    await run([bin, "migrate"], env);
    const db = new SQL(env.HELM_DATABASE_URL);
    await db.unsafe(`update upstreams set enabled = (id = 'openrouter'), base_url = 'http://127.0.0.1:${upstreamPort}'`);
    await db.close();
    const created = await run([bin, "admin", "create-owner", "owner@x.test"], env);
    const ownerInvite = created.split("\n").find((l) => l.startsWith("  "))!.trim();

    const upstream = fakeOpenRouter();
    let log = "";
    const serve = Bun.spawn([bin, "serve"], {
        cwd: repo,
        env: {
            ...process.env,
            ...env,
            HELM_API_ADDR: `127.0.0.1:${apiPort}`,
            HELM_ADMIN_ADDR: `127.0.0.1:${adminPort}`,
            HELM_CATALOG_REFRESH: "0",
            OPENROUTER_API_KEY: "test-key",
        },
        stdout: "ignore",
        stderr: "pipe",
    });
    (async () => {
        for await (const chunk of serve.stderr) log += new TextDecoder().decode(chunk);
    })();
    await waitReady(`http://127.0.0.1:${apiPort}/readyz`, () => log);
    return {
        admin: `http://127.0.0.1:${adminPort}`,
        ownerInvite,
        stop: async () => {
            serve.kill("SIGTERM");
            await serve.exited;
            await upstream.stop(true);
            rmSync(dir, { recursive: true, force: true });
        },
    };
}
