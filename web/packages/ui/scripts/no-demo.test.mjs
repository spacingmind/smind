// The web demo (ADR-0051) is gone for good (ADR-0052 H7, web relay client PR 4): its files, its build mode, its scripts, its
// workflows and its e2e suite must not come back, and nothing may keep referring to them. Plans and ADRs are history and are not scanned.
import assert from "node:assert/strict";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { test } from "node:test";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../../../..");
const SELF = fileURLToPath(import.meta.url);
// Its job is to assert the demo workflows are gone, so it names them.
const NAMES_THE_WORKFLOWS = path.join(path.dirname(SELF), "deploy-workflows.test.mjs");

const GONE = [
  "web/packages/ui/src/demo",
  "web/packages/ui/scripts/demo-csp.mjs",
  "web/packages/ui/scripts/demo-csp.d.mts",
  "web/packages/ui/scripts/vite-plugin-demo-security.ts",
  "web/packages/ui/scripts/check-demo-build.mjs",
  "web/packages/ui/scripts/check-demo-build.test.mjs",
  "web/packages/ui/wrangler.demo.jsonc",
  ".github/workflows/demo-build.yml",
  ".github/workflows/demo-deploy.yml",
  "web/e2e/specs-demo",
  "web/e2e/playwright.demo.config.ts",
];

// What a surviving reference looks like: the build flag, the module path, the output directory, the package scripts.
const FORBIDDEN = [/__SMIND_DEMO__/, /\bIS_DEMO\b/, /@\/demo\b/, /dist-demo/, /\b(build|preview|check):demo\b/, /--mode demo\b/, /demo-(build|deploy)\.yml/, /check-demo-build/];

const SCANNED_DIRS = ["web/packages/ui/src", "web/packages/ui/scripts", "web/packages/relay-web/src", "web/e2e", ".github/workflows"];
const SCANNED_FILES = ["web/packages/ui/vite.config.ts", "web/packages/ui/package.json", "web/e2e/package.json", ".gitignore", "Taskfile.yml"];
const SKIP_DIRS = new Set(["node_modules", "test-results", "playwright-report", "dist", "dist-hosted"]);

function walk(dir, out = []) {
  if (!existsSync(dir)) return out;
  for (const e of readdirSync(dir)) {
    if (SKIP_DIRS.has(e)) continue;
    const p = path.join(dir, e);
    if (statSync(p).isDirectory()) walk(p, out);
    else out.push(p);
  }
  return out;
}

test("no_demo_code_remains", () => {
  for (const rel of GONE) assert.ok(!existsSync(path.join(ROOT, rel)), `${rel} must not exist`);

  const files = [...SCANNED_DIRS.flatMap((d) => walk(path.join(ROOT, d))), ...SCANNED_FILES.map((f) => path.join(ROOT, f)).filter(existsSync)].filter((f) => f !== SELF && f !== NAMES_THE_WORKFLOWS);
  assert.ok(files.length > 50, "the scan really looks at the tree");
  const hits = [];
  for (const f of files) {
    if (!/\.(m?[jt]sx?|json|ya?ml|md|d\.mts|jsonc)$|\.gitignore$/.test(f)) continue;
    const text = readFileSync(f, "utf8");
    for (const re of FORBIDDEN) if (re.test(text)) hits.push(`${path.relative(ROOT, f)}: ${re}`);
  }
  assert.deepEqual(hits, [], `references to the removed demo:\n${hits.join("\n")}`);
});
