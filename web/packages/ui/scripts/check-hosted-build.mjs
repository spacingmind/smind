// Build guard of the hosted bundle: the CSP meta with the hosted connect-src, the `_headers`/`bundle-sha256.txt`
// pair the security plugin writes, and no demo-only code. (The size budget was removed 2026-12-05, Human decision:
// a slightly larger bundle is fine and the gate cost a CI round trip on almost every UI PR.)
//
//   node scripts/check-hosted-build.mjs [dist-dir]                  (default dist-hosted)
//   node scripts/check-hosted-build.mjs --production <dist>         (a non-hosted build contains no hosted code)
import { existsSync, readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { bundleHash } from "./hosted-bundle-hash.mjs";
import { cspDirectives, cspString, headersFile, inlineScriptHashes, readMetaCsp } from "./hosted-csp.mjs";

/** The connect-src the hosted meta must carry exactly, kept in sync with hosted-csp.mjs. */
const HOSTED_CONNECT_SRC = cspDirectives([], { frameAncestors: false }).find(([k]) => k === "connect-src")[1];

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

/**
 * The cascade layer order (ADR-0064): the first `@layer` statement in the built index.html must be the full order. The first declaration
 * of a layer name wins, so any other statement before it (the Astryx plugin injects its own) reorders the layers and puts Tailwind's
 * preflight above Astryx's styles.
 */
export const LAYER_ORDER = "@layer reset, theme, base, astryx-base, astryx-theme, components, utilities;";

export function layerOrderErrors(html) {
  const statements = [...html.replace(/<!--[\s\S]*?-->/g, "").matchAll(/@layer\s+[A-Za-z0-9_, -]+;/g)].map((m) => m[0].replace(/\s+/g, " "));
  if (statements.length === 0) return ["index.html declares no cascade layer order"];
  if (statements[0] !== LAYER_ORDER) {
    return [`the first @layer statement in index.html is "${statements[0]}", not "${LAYER_ORDER}": the first declaration of a layer name wins`];
  }
  return [];
}

/**
 * Checks a built hosted directory. Returns the list of problems; empty means the build passes. `forbidden` is
 * injectable for tests.
 */
export function checkHostedBuild(dir, { forbidden = FORBIDDEN } = {}) {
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

  // 2. the cascade layer order, before any other statement can reorder it
  const html = readFileSync(path.join(dir, "index.html"), "utf8");
  problems.push(...layerOrderErrors(html));

  // 3. the CSP meta, with exactly the hosted connect-src
  const meta = readMetaCsp(html);
  if (!meta) problems.push("index.html has no Content-Security-Policy <meta>");
  else {
    const connect = /(?:^|;\s*)connect-src ([^;]*)/.exec(meta)?.[1] ?? "";
    if (connect !== HOSTED_CONNECT_SRC) problems.push(`CSP connect-src must be exactly ${HOSTED_CONNECT_SRC} (got "${connect || "missing"}")`);
    // the whole policy, not only connect-src: any widened or dropped directive (script-src, default-src, ...) is a failure
    const expected = cspString(inlineScriptHashes(html), { frameAncestors: false });
    if (meta !== expected) problems.push("the CSP <meta> is not exactly the policy hosted-csp.mjs generates for this build's inline scripts");
  }

  // 4. the deploy pair the security plugin writes, and the hash pinning the deployed bytes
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

  return problems;
}

/**
 * Markers that exist only when hosted code is in the bundle: the pair screen's and the status card's data-testids
 * (src/hosted/hosted-app.tsx is the only route to them), the hash file only the hosted security plugin publishes,
 * and `installWebRandomSource` from src/lib/relay-web/controller.ts (hosted-only). Minification renames the
 * function away, but the data-testid strings survive it, so a hosted bundle always trips at least one marker.
 */
const HOSTED_ONLY_MARKERS = [
  { name: "pair-disclosure", text: "pair-disclosure" },
  { name: "relay-pending-command", text: "relay-pending-command" },
  { name: "pair-unsupported", text: "pair-unsupported" },
  { name: "bundle-sha256.txt", text: "bundle-sha256.txt" },
  { name: "installWebRandomSource", text: "installWebRandomSource" },
];

/** A build that is not the hosted client (the daemon-embedded or the desktop UI) contains no hosted code. */
export function checkProductionBuild(dir) {
  if (!existsSync(path.join(dir, "index.html"))) return [`${dir}/index.html is missing: no build to check`];
  const problems = [...layerOrderErrors(readFileSync(path.join(dir, "index.html"), "utf8"))];
  for (const f of listFiles(dir)) {
    if (!SCANNED_EXT.has(path.extname(f))) continue;
    const text = readFileSync(f, "utf8");
    for (const { name, text: needle } of HOSTED_ONLY_MARKERS) {
      if (text.includes(needle)) problems.push(`${path.relative(dir, f).split(path.sep).join("/")} contains ${name}`);
    }
  }
  return problems;
}

function main(argv) {
  const production = argv[0] === "--production";
  const dir = path.resolve((production ? argv[1] : argv[0]) ?? "dist-hosted");
  const problems = production ? checkProductionBuild(dir) : checkHostedBuild(dir);
  if (problems.length > 0) {
    for (const p of problems) console.error(`check-hosted-build: ${p}`);
    process.exit(1);
  }
  console.log(production ? "check-hosted-build: the build contains no hosted code" : "check-hosted-build: ok");
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) main(process.argv.slice(2));
