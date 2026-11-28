// Build guard of the hosted bundle: the CSP meta with the hosted connect-src, the `_headers`/`bundle-sha256.txt`
// pair the security plugin writes, no demo-only code, and the size budget. Mirrors scripts/check-demo-build.mjs.
//
//   node scripts/check-hosted-build.mjs [dist-dir]   (default dist-hosted; budget override: HOSTED_SIZE_BUDGET_BYTES)
import { existsSync, readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { bundleHash } from "./hosted-bundle-hash.mjs";
import { cspDirectives, cspString, headersFile, inlineScriptHashes, readMetaCsp } from "./hosted-csp.mjs";

/** The connect-src the hosted meta must carry exactly, kept in sync with hosted-csp.mjs. */
const HOSTED_CONNECT_SRC = cspDirectives([], { frameAncestors: false }).find(([k]) => k === "connect-src")[1];

// TODO(ADR-0064): this budget comes from the Wave-0 size ratchet; replace the constant with the measured Wave-0 total once the hosted build first ships.
export const SIZE_BUDGET_BYTES = 6_000_000;

/** What no hosted bundle may contain: demo-only code, and a plaintext URL to a non-loopback host. */
export const FORBIDDEN = [
  { name: "/api/token", re: /\/api\/token/ },
  { name: "sessionWsProtocols", re: /sessionWsProtocols/ },
  { name: "smind-demo", re: /smind-demo/ },
  { name: "demoConnect", re: /demoConnect/ },
  {
    name: "http:// URL to a non-loopback host",
    // xmlns/w3.org namespace URLs, localhost and 127.0.0.1 are ignored (see `pre`).
    re: /http:\/\/(?!(?:localhost|127\.0\.0\.1|\[::1\]|www\.w3\.org)(?![\w.-]))(?:[a-z0-9-]+\.[a-z]|\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3})/i,
    pre: (text) => text.replace(/\sxmlns(?::[\w-]+)?\s*=\s*(?:"[^"]*"|'[^']*')/gi, ""),
  },
];

const SCANNED_EXT = new Set([".js", ".css", ".html"]);

function listFiles(dir) {
  const out = [];
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name);
    if (e.isDirectory()) out.push(...listFiles(p));
    else out.push(p);
  }
  return out;
}

function sizeBudgetBytes() {
  const v = process.env.HOSTED_SIZE_BUDGET_BYTES;
  return v && /^\d+$/.test(v) ? Number(v) : SIZE_BUDGET_BYTES;
}

/**
 * Checks a built hosted directory. Returns the list of problems; empty means the build passes. `budget` and
 * `forbidden` are injectable for tests (the default budget honors HOSTED_SIZE_BUDGET_BYTES).
 */
export function checkHostedBuild(dir, { budget = sizeBudgetBytes(), forbidden = FORBIDDEN } = {}) {
  const problems = [];
  if (!existsSync(path.join(dir, "index.html"))) return [`${dir}/index.html is missing: build the hosted client first`];

  const files = listFiles(dir);
  const rel = (f) => path.relative(dir, f).split(path.sep).join("/");

  // 1. forbidden strings, in every JS/CSS/HTML file
  for (const f of files) {
    if (!SCANNED_EXT.has(path.extname(f))) continue;
    const raw = readFileSync(f, "utf8");
    for (const { name, re, pre } of forbidden) {
      if (re.test(pre ? pre(raw) : raw)) problems.push(`${rel(f)} contains ${name}`);
    }
  }

  // 2. the CSP meta, with exactly the hosted connect-src
  const html = readFileSync(path.join(dir, "index.html"), "utf8");
  const meta = readMetaCsp(html);
  if (!meta) problems.push("index.html has no Content-Security-Policy <meta>");
  else {
    const connect = /(?:^|;\s*)connect-src ([^;]*)/.exec(meta)?.[1] ?? "";
    if (connect !== HOSTED_CONNECT_SRC) problems.push(`CSP connect-src must be exactly ${HOSTED_CONNECT_SRC} (got "${connect || "missing"}")`);
    // the whole policy, not only connect-src: any widened or dropped directive (script-src, default-src, ...) is a failure
    const expected = cspString(inlineScriptHashes(html), { frameAncestors: false });
    if (meta !== expected) problems.push("the CSP <meta> is not exactly the policy hosted-csp.mjs generates for this build's inline scripts");
  }

  // 3. the deploy pair the security plugin writes, and the hash pinning the deployed bytes
  if (!existsSync(path.join(dir, "_headers"))) problems.push("_headers is missing");
  else if (readFileSync(path.join(dir, "_headers"), "utf8") !== headersFile(inlineScriptHashes(html))) {
    problems.push("_headers is not exactly the file hosted-csp.mjs generates for this build");
  }
  const hashFile = path.join(dir, "bundle-sha256.txt");
  if (!existsSync(hashFile)) problems.push("bundle-sha256.txt is missing");
  else {
    const recorded = readFileSync(hashFile, "utf8").trim();
    if (recorded !== bundleHash(dir)) problems.push(`bundle-sha256.txt (${recorded}) does not match the bundle's hash (${bundleHash(dir)})`);
  }

  // 4. the size budget, over every JS and CSS file
  const total = files
    .filter((f) => [".js", ".css"].includes(path.extname(f)))
    .reduce((n, f) => n + readFileSync(f).byteLength, 0);
  if (total > budget) problems.push(`JS+CSS is ${total} B, over the budget of ${budget} B`);

  return problems;
}

function main(argv) {
  const dir = path.resolve(argv[0] ?? "dist-hosted");
  const problems = checkHostedBuild(dir);
  if (problems.length > 0) {
    for (const p of problems) console.error(`check-hosted-build: ${p}`);
    process.exit(1);
  }
  console.log("check-hosted-build: ok");
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) main(process.argv.slice(2));
