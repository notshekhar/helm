// Copies the built page beside the Go package that embeds it: go:embed
// can't reach outside its package. The copy is committed, so a clean
// checkout builds with the Go toolchain alone.
import { copyFileSync } from "node:fs";
import { join } from "node:path";

const root = join(import.meta.dir, "..");
copyFileSync(join(root, "dist", "index.html"), join(root, "..", "internal", "dashboard", "dist", "index.html"));
