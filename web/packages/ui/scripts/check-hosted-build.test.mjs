// checkHostedBuild over tiny synthetic dists: a good dist passes; a missing/weak CSP, a forbidden string, a stale
// hash and an oversize initial bundle are each flagged.
import assert from "node:assert/strict";
import { randomBytes } from "node:crypto";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";

import { BUDGET, FINAL_BUDGET, LAYER_ORDER, checkHostedBuild, checkProductionBuild, layerOrderErrors } from "./check-hosted-build.mjs";
import { bundleHash } from "./hosted-bundle-hash.mjs";
import { cspMetaTag, headersFile, inlineScriptHashes } from "./hosted-csp.mjs";

const BOOT = "(function(){var x=1;})();";

/** Writes a minimal but valid hosted dist into a temp dir; `over` replaces files by relative path. */
function makeDist(over = {}) {
  const dir = mkdtempSync(path.join(tmpdir(), "hosted-dist-"));
  const bareHtml = `<!doctype html><html><head><style>${LAYER_ORDER}</style></head><body><script>${BOOT}</script><script type="module" crossorigin src="./assets/index-a.js"></script><link rel="stylesheet" href="./assets/index-a.css"></body></html>`;
  const hashes = inlineScriptHashes(bareHtml);
  const html = bareHtml.replace("<head>", `<head>${cspMetaTag(hashes)}`);
  const files = {
    "index.html": html,
    "_headers": headersFile(hashes),
    "assets/index-a.js": "console.log('entry');",
    "assets/index-a.css": "body{margin:0}",
    ...over,
  };
  for (const [name, text] of Object.entries(files)) {
    if (text === null) continue;
    mkdirSync(path.dirname(path.join(dir, name)), { recursive: true });
    writeFileSync(path.join(dir, name), text);
  }
  // the hash is written after (and computed from) every other file, exactly like the plugin's writeBundle
  if (!("bundle-sha256.txt" in over)) writeFileSync(path.join(dir, "bundle-sha256.txt"), `${bundleHash(dir)}\n`);
  else if (over["bundle-sha256.txt"] !== null) writeFileSync(path.join(dir, "bundle-sha256.txt"), over["bundle-sha256.txt"]);
  return dir;
}

function withDist(over, fn) {
  const dir = makeDist(over);
  try {
    return fn(dir);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

test("check_hosted_build_passes_a_good_dist", () => {
  withDist({}, (dir) => assert.deepEqual(checkHostedBuild(dir), []));
  // the documented exemptions (namespace URLs, loopback hosts) stay allowed
  withDist(
    { "assets/index-a.js": `var ns='http://www.w3.org/2000/svg',x=xmlns="http://www.w3.org/1999/xhtml",a="http://localhost:8080",b="http://127.0.0.1:4648",c=x.startsWith("http://");` },
    (dir) => assert.deepEqual(checkHostedBuild(dir), []),
  );
});

test("check_hosted_build_flags_missing_csp_and_wrong_connect_src", () => {
  // no meta at all (the hash is still correct: it was computed from the meta-less html)
  const bare = `<!doctype html><html><head></head><body><script>${BOOT}</script><script type="module" src="./assets/index-a.js"></script></body></html>`;
  withDist({ "index.html": bare }, (dir) => {
    assert.ok(checkHostedBuild(dir).includes("index.html has no Content-Security-Policy <meta>"), checkHostedBuild(dir).join("\n"));
  });
  // a demo-style connect-src 'none' is not the hosted policy, nor is a wildcard
  for (const bad of ["connect-src 'none'", "connect-src *", "connect-src 'self' http: https: wss:"]) {
    withDist({}, (dir) => {
      const html = readFileSync(path.join(dir, "index.html"), "utf8").replace("connect-src 'self' https: wss:", bad);
      writeFileSync(path.join(dir, "index.html"), html);
      writeFileSync(path.join(dir, "bundle-sha256.txt"), `${bundleHash(dir)}\n`);
      const problems = checkHostedBuild(dir);
      assert.ok(problems.some((p) => p.startsWith("CSP connect-src must be exactly")), `${bad}: ${problems.join(" | ")}`);
    });
  }
});

test("check_hosted_build_flags_a_forbidden_string_and_a_stale_hash", () => {
  for (const [name, snippet] of [
    ["/api/token", "fetch('/api/token')"],
    ["sessionWsProtocols", "var p=sessionWsProtocols;"],
    ["smind-demo", "var c='smind-demo';"],
    ["demoConnect", "demoConnect(u);"],
    ["http:// to a non-loopback host", "var u='http://example.test/x'"],
  ]) {
    withDist({ "assets/index-a.js": `console.log('entry');${snippet}` }, (dir) => {
      const problems = checkHostedBuild(dir);
      assert.ok(problems.some((p) => p.endsWith(`contains ${name === "http:// to a non-loopback host" ? "http:// URL to a non-loopback host" : name}`)), `${name}: ${problems.join(" | ")}`);
    });
  }
  // a stale (or wrong-format) hash file fails even though every other file is fine
  withDist({ "bundle-sha256.txt": "0".repeat(64) }, (dir) => {
    const problems = checkHostedBuild(dir);
    assert.ok(problems.some((p) => p.startsWith("bundle-sha256.txt (") && p.includes("does not match")), problems.join(" | "));
  });
  withDist({ "bundle-sha256.txt": null }, (dir) => {
    assert.ok(checkHostedBuild(dir).includes("bundle-sha256.txt is missing"));
  });
  withDist({ _headers: null }, (dir) => {
    assert.ok(checkHostedBuild(dir).includes("_headers is missing"));
  });
});

test("check_hosted_build_flags_an_oversize_initial_bundle", () => {
  // random bytes written as base64: incompressible, so gzip cannot sneak it under a small budget
  const noise = () => randomBytes(4096).toString("base64");
  withDist({ "assets/index-a.js": `console.log('entry');${noise()}` }, (dir) => {
    const problems = checkHostedBuild(dir, { budget: { initialJsGzip: 100, initialCssGzip: 100 } });
    assert.ok(problems.some((p) => p.startsWith("initial JS is") && p.includes("over the budget")), problems.join(" | "));
    // the same dist, only a few KB, is fine under the real ratchet budget
    assert.deepEqual(checkHostedBuild(dir), []);
  });
  // a lazy chunk index.html never references does not count toward the initial budget
  withDist({ "assets/lazy-b.js": noise() }, (dir) => {
    assert.deepEqual(checkHostedBuild(dir, { budget: { initialJsGzip: 100, initialCssGzip: 100 } }), []);
  });
  // ADR-0064 ratchet pin: BUDGET may only go down, and the numbers are pinned exactly. Lower BUDGET in the same
  // change as this pin; raising either fails here.
  assert.ok(BUDGET.initialJsGzip >= FINAL_BUDGET.initialJsGzip);
  assert.ok(BUDGET.initialCssGzip >= FINAL_BUDGET.initialCssGzip);
  assert.equal(BUDGET.initialJsGzip, 1_290_000);
  assert.equal(BUDGET.initialCssGzip, 54 * 1024);
  assert.deepEqual(FINAL_BUDGET, { initialJsGzip: 1_150_000, initialCssGzip: 35 * 1024 });
});

test("check_hosted_build_production_mode_flags_hosted_code", () => {
  /** A minimal non-hosted dist: index.html plus one JS chunk, no CSP/hash machinery needed. */
  const makeProd = (js = "console.log('app');") => {
    const dir = mkdtempSync(path.join(tmpdir(), "prod-dist-"));
    writeFileSync(path.join(dir, "index.html"), `<!doctype html><html><head><style>${LAYER_ORDER}</style></head><body><script type="module" src="./app.js"></script></body></html>`);
    writeFileSync(path.join(dir, "app.js"), js);
    return dir;
  };
  const clean = makeProd();
  try {
    assert.deepEqual(checkProductionBuild(clean), []);
  } finally {
    rmSync(clean, { recursive: true, force: true });
  }
  // each hosted marker in turn is flagged, naming the marker and the file
  for (const marker of ["pair-disclosure", "relay-pending-command", "pair-unsupported", "bundle-sha256.txt", "installWebRandomSource"]) {
    const dir = makeProd(`var m='${marker}';`);
    try {
      const problems = checkProductionBuild(dir);
      assert.ok(problems.includes(`app.js contains ${marker}`), `${marker}: ${problems.join(" | ")}`);
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  }
  // no index.html: there is no build to check, which is itself a problem
  const empty = mkdtempSync(path.join(tmpdir(), "prod-empty-"));
  try {
    assert.deepEqual(checkProductionBuild(empty), [`${empty}/index.html is missing: no build to check`]);
  } finally {
    rmSync(empty, { recursive: true, force: true });
  }
});

test("check_hosted_build_flags_a_widened_policy_and_a_mismatched_headers_file", () => {
  // script-src widened while connect-src stays right: the old connect-src-only check missed this
  const good = makeDist();
  const html = readFileSync(path.join(good, "index.html"), "utf8");
  rmSync(good, { recursive: true, force: true });
  const widened = html.replace("script-src 'self'", "script-src 'self' 'unsafe-inline'");
  assert.notEqual(widened, html);
  withDist({ "index.html": widened }, (dir) => {
    const problems = checkHostedBuild(dir);
    assert.ok(problems.some((p) => p.includes("not exactly the policy")), problems.join("\n"));
  });
  // a deployed _headers that differs from the generated one (hash still consistent: the hash does not cover it)
  withDist({ "_headers": "/*\n  Content-Security-Policy: default-src *\n" }, (dir) => {
    const problems = checkHostedBuild(dir);
    assert.ok(problems.some((p) => p.includes("_headers is not exactly")), problems.join("\n"));
  });
});

test("layer_order_must_be_the_first_layer_statement_in_the_built_index_html", () => {
  assert.deepEqual(layerOrderErrors(`<head><style>${LAYER_ORDER}</style></head>`), []);
  // The Astryx plugin's own statement before ours reorders the layers: refused.
  assert.equal(layerOrderErrors(`<head><style>@layer reset, astryx-base, astryx-theme, product;</style><style>${LAYER_ORDER}</style></head>`).length, 1);
  assert.equal(layerOrderErrors("<head></head>").length, 1);
  assert.equal(layerOrderErrors(`<!-- @layer a, b; --><head><style>${LAYER_ORDER}</style></head>`).length, 0);
  withDist({}, (dir) => assert.deepEqual(checkHostedBuild(dir).filter((p) => p.includes("@layer")), []));
  withDist({}, (dir) => {
    const reordered = readFileSync(path.join(dir, "index.html"), "utf8").replace("<style>", '<style>@layer reset, astryx-base, astryx-theme, product;</style><style>');
    writeFileSync(path.join(dir, "index.html"), reordered);
    writeFileSync(path.join(dir, "bundle-sha256.txt"), `${bundleHash(dir)}\n`);
    const problems = checkHostedBuild(dir);
    assert.ok(problems.some((p) => p.includes("first @layer statement")), problems.join("\n"));
  });
  withDist({}, (dir) => {
    const stripped = readFileSync(path.join(dir, "index.html"), "utf8").replace(`<style>${LAYER_ORDER}</style>`, "");
    writeFileSync(path.join(dir, "index.html"), stripped);
    writeFileSync(path.join(dir, "bundle-sha256.txt"), `${bundleHash(dir)}\n`);
    assert.ok(checkHostedBuild(dir).includes("index.html declares no cascade layer order"));
  });
  // a production (daemon-embedded) build with the wrong first layer statement is refused too
  withDist({ "index.html": "<html><head><style>@layer reset, astryx-base, astryx-theme, product;</style></head><body></body></html>" }, (dir) => {
    assert.ok(checkProductionBuild(dir).some((p) => p.includes("first @layer statement")));
  });
});
