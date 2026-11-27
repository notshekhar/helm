import { afterAll, beforeAll, expect, test } from "bun:test";
import { chromium, type Browser, type Page } from "playwright-core";
import { startHelm, type Helm } from "./helm";
import { totp } from "./totp";

// The built single-file bundle, served by the real helm binary, in
// headless Chrome: dashboard.md#tests. Needs HELM_TEST_DATABASE_URL and
// Google Chrome; skipped without them.

const base = process.env.HELM_TEST_DATABASE_URL;
const chrome = process.env.CHROME_PATH ?? "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
const password = "correct horse battery";

let helm: Helm;
let browser: Browser;

beforeAll(async () => {
    if (!base) return;
    helm = await startHelm(base);
    browser = await chromium.launch({ executablePath: chrome, headless: true });
}, 120_000);

afterAll(async () => {
    await browser?.close();
    await helm?.stop();
});

/**
 * expectedFailures are the only non-2xx answers a clean run gets: "who am
 * I" while signed out, the invalid policy the test saves on purpose, and
 * the sign-in that answers "now the code" once 2FA is on.
 */
const expectedFailures = ["401 GET /admin/me", "400 PUT /admin/policies/default", "401 POST /admin/login"];

/**
 * watch collects uncaught exceptions, console errors and any failed
 * request not in expectedFailures. Chrome logs every failed request to the
 * console too, so those lines are checked through the response instead.
 */
function watch(page: Page): string[] {
    const problems: string[] = [];
    page.on("pageerror", (e) => problems.push(`exception: ${e.message}`));
    page.on("console", (m) => {
        if (m.type() === "error" && !m.text().startsWith("Failed to load resource")) problems.push(`console: ${m.text()}`);
    });
    page.on("response", (r) => {
        const what = `${r.status()} ${r.request().method()} ${new URL(r.url()).pathname}`;
        if (r.status() >= 400 && !expectedFailures.includes(what)) problems.push(`request: ${what}`);
    });
    return problems;
}

/** signUp takes an invite through setup in the page: a password, and in. */
async function signUp(page: Page, invite: string) {
    await page.goto(`${helm.admin}/dashboard/#/setup/${invite}`);
    await page.getByLabel("Password").fill(password);
    await page.getByRole("button", { name: "Continue" }).click();
    await page.getByRole("navigation").waitFor();
}

/** turnOn2FA scans the key on Account and confirms it; returns the recovery codes. */
async function turnOn2FA(page: Page): Promise<string[]> {
    await page.goto(`${helm.admin}/dashboard/#/account`);
    await page.getByRole("button", { name: "Turn on" }).click();
    const secret = (await page.locator("code.secret").textContent())!.trim();
    await page.getByLabel("Authenticator code").fill(totp(secret));
    await page.getByRole("button", { name: "Confirm" }).click();
    await page.getByText("Save these recovery codes").waitFor();
    return page.locator("ul.codes li").allTextContents();
}

/** firstEndpoint is the first model@upstream in the Models table. */
async function firstEndpoint(page: Page): Promise<string> {
    const row = page.locator("table", { hasText: "Sent as" }).locator("tbody tr").first();
    const [model, upstream] = await Promise.all([row.locator("td").nth(0).textContent(), row.locator("td").nth(1).textContent()]);
    return `${model!.trim()}@${upstream!.trim()}`;
}

const pages = ["Overview", "Upstreams", "Models", "Callers", "Policies", "Health", "Usage", "Team", "Audit", "Account"];

test.skipIf(!base)(
    "owner signs up, every page renders cleanly, an invalid policy is refused, an operator sees less",
    async () => {
        const owner = await browser.newPage();
        const problems = watch(owner);
        await signUp(owner, helm.ownerInvite);

        for (const title of pages) {
            await owner.getByRole("navigation").getByRole("link", { name: title, exact: true }).click();
            await owner.getByRole("heading", { level: 1, name: title }).waitFor();
            await owner.waitForLoadState("networkidle");
        }
        await owner.goto(`${helm.admin}/dashboard/#/upstreams`);
        await owner.getByText("openrouter").first().waitFor();

        // The test call reaches the upstream (a local fake) with its key.
        const openrouter = owner.locator("tr", { hasText: "openrouter" }).first();
        await openrouter.getByRole("button", { name: "Test", exact: true }).click();
        await openrouter.getByText("works", { exact: true }).waitFor();

        // An upstream's own model: added with a price, served, removed.
        await openrouter.getByRole("button", { name: "Models", exact: true }).click();
        const models = owner.getByRole("dialog");
        await models.getByLabel("Public id").fill("local/house-model");
        await models.getByLabel("Sent as").fill("house-model");
        await models.getByLabel("Input $ / M tokens").fill("1");
        await models.getByLabel("Output $ / M tokens").fill("2");
        await models.getByRole("button", { name: "Add model" }).click();
        await models.getByRole("cell", { name: "local/house-model" }).waitFor();
        await expect(models.getByText("$1.00/M / $2.00/M").count()).resolves.toBe(1);
        await models.getByRole("button", { name: "Remove" }).click();
        await models.getByText("None yet").waitFor();
        await models.getByRole("button", { name: "Done" }).click();

        // An override hides a model; helm lists it as unmapped, then removing
        // the override brings it back.
        await owner.goto(`${helm.admin}/dashboard/#/models`);
        await owner.getByRole("button", { name: "Add override" }).click();
        const hidden = "endpoint:" + (await firstEndpoint(owner));
        await owner.getByLabel("Applies to").fill(hidden);
        await owner.getByRole("dialog").getByRole("button", { name: "Save" }).click();
        await owner.getByRole("cell", { name: hidden }).waitFor();
        await owner.getByText("hidden by an override").first().waitFor();
        await owner.getByRole("button", { name: "Remove" }).click();
        await owner.getByText("No overrides").waitFor();

        // The editor shows the validator's own reason and saves nothing.
        await owner.goto(`${helm.admin}/dashboard/#/policies/default`);
        const editor = owner.getByLabel("Policy JSON");
        await owner.waitForFunction(() => document.querySelector("textarea")?.value.includes('"default"'));
        await editor.fill(JSON.stringify({ name: "default", models: ["nobody/*"] }));
        await owner.getByRole("button", { name: "Save new version" }).click();
        await expect(owner.getByRole("alert").textContent()).resolves.toContain("matches no model");
        await owner.getByRole("navigation").getByRole("link", { name: "Policies", exact: true }).click();
        await expect(owner.locator("td.num").first().textContent()).resolves.toBe("v1");

        // An invited operator: no Team or Audit, and no key button.
        await owner.goto(`${helm.admin}/dashboard/#/team`);
        await owner.getByRole("button", { name: "Invite" }).click();
        await owner.getByLabel("Email").fill("operator@x.test");
        await owner.getByRole("button", { name: "Role" }).click();
        await owner.getByRole("option", { name: "operator" }).click();
        await owner.getByRole("button", { name: "Make setup link" }).click();
        const link = (await owner.locator("code.secret").textContent())!.trim();

        const context = await browser.newContext();
        const operator = await context.newPage();
        problems.push(...watch(operator));
        await signUp(operator, link.split("#/setup/")[1]);
        const nav = operator.getByRole("navigation");
        await nav.getByRole("link", { name: "Policies", exact: true }).waitFor();
        expect(await nav.getByRole("link", { name: "Team", exact: true }).count()).toBe(0);
        expect(await nav.getByRole("link", { name: "Audit", exact: true }).count()).toBe(0);
        await nav.getByRole("link", { name: "Upstreams", exact: true }).click();
        await operator.getByText("openrouter").first().waitFor();
        expect(await operator.getByRole("button", { name: "Set key" }).count()).toBe(0);
        await context.close();

        // 2FA, turned on from Account: sign-in then asks for a code (here a
        // recovery code, since the confirming code's 30s step is spent).
        const recovery = await turnOn2FA(owner);
        await owner.getByRole("button", { name: "Sign out" }).click();
        await owner.getByLabel("Email").fill("owner@x.test");
        await owner.getByLabel("Password").fill(password);
        await owner.getByRole("button", { name: "Sign in" }).click();
        await owner.getByLabel("Authenticator code").fill(recovery[0]);
        await owner.getByRole("button", { name: "Sign in" }).click();
        await owner.getByRole("navigation").waitFor();

        // Signing out ends the session: a reload lands on sign-in.
        await owner.getByRole("button", { name: "Sign out" }).click();
        await owner.getByRole("button", { name: "Sign in" }).waitFor();
        await owner.reload();
        await owner.getByRole("button", { name: "Sign in" }).waitFor();

        expect(problems).toEqual([]);
    },
    120_000,
);
