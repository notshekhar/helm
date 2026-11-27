import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";
import { viteSingleFile } from "vite-plugin-singlefile";

// One self-contained HTML file: helm embeds it and serves it at
// /dashboard/, so scripts, styles and fonts are all inlined. Routing is by
// #hash, which keeps the page working whatever path it's served under.
export default defineConfig({
    base: "./",
    plugins: [react(), viteSingleFile({ removeViteModuleLoader: true })],
    build: {
        target: "es2022",
        assetsInlineLimit: 100_000_000,
        cssCodeSplit: false,
    },
    // `bun run dev` against a local `helm serve` on its default admin address.
    server: { proxy: { "/admin": "http://127.0.0.1:7301" } },
});
