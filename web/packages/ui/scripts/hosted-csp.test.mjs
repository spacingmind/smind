// The hosted CSP: TLS-only connections, no unsafe script sources, no third-party host, hashed inline scripts.
import { createHash } from "node:crypto";
import assert from "node:assert/strict";
import { test } from "node:test";

import { cspDirectives, cspMetaTag, cspString, headersFile, inlineScriptHashes } from "./hosted-csp.mjs";

const sha = (text) => `'sha256-${createHash("sha256").update(text, "utf8").digest("base64")}'`;

test("hosted_csp_allows_only_https_and_wss_connections", () => {
  for (const [text, name] of [
    [cspString([], { frameAncestors: false }), "meta policy"],
    [cspString(["'sha256-AAAA'"], { frameAncestors: true }), "header policy with hashes"],
    [headersFile([]), "_headers file"],
  ]) {
    const connect = /(?:^|;\s*)connect-src ([^;]*)/.exec(text)?.[1] ?? "";
    assert.ok(connect.includes("https:") && connect.includes("wss:"), `${name}: connect-src must allow https: and wss: (got "${connect}")`);
    assert.ok(!connect.includes("http:"), `${name}: connect-src must not allow plaintext http: (got "${connect}")`);
    assert.ok(!connect.includes("ws:"), `${name}: connect-src must not allow plaintext ws: (got "${connect}")`);
    assert.ok(!connect.includes("*"), `${name}: connect-src must not contain a wildcard (got "${connect}")`);
  }
  // the hosted policy is not the demo's (connect-src 'none') and not a wildcard
  assert.equal(cspString([], { frameAncestors: false }).includes("connect-src 'none'"), false);
  assert.equal(cspString([], { frameAncestors: false }).includes("connect-src *"), false);
});

test("hosted_csp_has_no_unsafe_eval_and_no_analytics_hosts", () => {
  for (const [flagAncestors, name] of [[false, "the meta policy"], [true, "the header policy"]]) {
    const d = cspDirectives([], { frameAncestors: flagAncestors });
    const text = cspString([], { frameAncestors: flagAncestors });
    assert.ok(!text.includes("'unsafe-eval'"), `${name}: no 'unsafe-eval'`);
    for (const [directive, value] of d) {
      // no third-party host in any directive: only CSP source expressions ('self', hashes, schemes, data:, blob:) are allowed
      assert.equal(value.match(/[a-z0-9-]+\.(?:com|net|org|io|dev|app|co)\b/i), null, `${name}: ${directive} ${value} must not name a third-party host`);
      assert.ok(!/analytics|insights|telemetry|beacon/i.test(value), `${name}: ${directive} ${value} must not name an analytics host`);
    }
    const scriptSrc = d.find(([k]) => k === "script-src")[1];
    assert.ok(!scriptSrc.includes("'unsafe-eval'") && !scriptSrc.includes("'unsafe-inline'"), `${name}: script-src must not allow 'unsafe-eval' or 'unsafe-inline'`);
    assert.equal(d.find(([k]) => k === "default-src")[1], "'none'");
    assert.equal(d.find(([k]) => k === "style-src")[1], "'self' 'unsafe-inline'");
  }
  assert.ok(!cspMetaTag(["'sha256-AAAA'"]).includes("'unsafe-eval'"));
  assert.ok(headersFile([]).includes("frame-ancestors 'none'"));
});

test("hosted_csp_hashes_inline_scripts", () => {
  const html = `<html><head></head><body><script>console.log(1)</script><script type="module" src="./a.js"></script><script>console.log(2)</script><script src="./b.js"></script></body></html>`;
  // only the two inline classic scripts, in document order; module and src scripts are ignored
  assert.deepEqual(inlineScriptHashes(html), [sha("console.log(1)"), sha("console.log(2)")]);
  assert.deepEqual(inlineScriptHashes("<p>no scripts</p>"), []);
  // the meta lists every hash, so editing an inline script without shipping a new hash fails check-hosted-build
  const hashes = inlineScriptHashes(html);
  const meta = cspMetaTag(hashes);
  for (const h of hashes) assert.ok(meta.includes(h), `meta must include ${h}`);
  assert.ok(!meta.includes(sha("console.log(3)")));
});
