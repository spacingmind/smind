// checkHostedBuild over tiny synthetic dists: a good dist passes; a missing/weak CSP, a forbidden string, a stale
// hash and an oversize bundle are each flagged.
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";

import { SIZE_BUDGET_BYTES, checkHostedBuild } from "./check-hosted-build.mjs";
import { bundleHash } from "./hosted-bundle-hash.mjs";
import { cspMetaTag, headersFile, inlineScriptHashes } from "./hosted-csp.mjs";

const BOOT = "(function(){var x=1;})();";

/** Writes a minimal but valid hosted dist into a temp dir; `over` replaces files by relative path. */
function makeDist(over = {}) {
  const dir = mkdtempSync(path.join(tmpdir(), "hosted-dist-"));
  const bareHtml = `<!doctype html><html><head></head><body><script>${BOOT}</script><script type="module" crossorigin src="./assets/index-a.js"></script><link rel="stylesheet" href="./assets/index-a.css"></body></html>`;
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

test("check_hosted_build_flags_an_oversize_bundle", () => {
  const noise = () => Array.from({ length: 4000 }, (_, i) => `v${i}=${Math.random()};`).join("");
  withDist({ "assets/index-a.js": noise() }, (dir) => {
    const problems = checkHostedBuild(dir, { budget: 100 });
    assert.ok(problems.some((p) => p.startsWith("JS+CSS is") && p.includes("over the budget")), problems.join(" | "));
    assert.deepEqual(checkHostedBuild(dir, { budget: SIZE_BUDGET_BYTES }), []);
  });
  // the budget honors HOSTED_SIZE_BUDGET_BYTES when set
  process.env.HOSTED_SIZE_BUDGET_BYTES = "100";
  try {
    withDist({ "assets/index-a.js": noise() }, (dir) => {
      assert.ok(checkHostedBuild(dir).some((p) => p.startsWith("JS+CSS is")), "the env budget must apply");
    });
    withDist({}, (dir) => assert.deepEqual(checkHostedBuild(dir), []));
  } finally {
    delete process.env.HOSTED_SIZE_BUDGET_BYTES;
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
