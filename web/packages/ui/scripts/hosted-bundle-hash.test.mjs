// bundleHash: stable across file write order, sensitive to content and path, blind to its own output and _headers.
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";

import { bundleHash } from "./hosted-bundle-hash.mjs";

/** A temp dir with the given files (relative path -> text), written in the order the object lists them. */
function makeDir(files) {
  const dir = mkdtempSync(path.join(tmpdir(), "hosted-hash-"));
  for (const [name, text] of Object.entries(files)) {
    if (text === null) continue;
    mkdirSync(path.dirname(path.join(dir, name)), { recursive: true });
    writeFileSync(path.join(dir, name), text);
  }
  return dir;
}

function withDir(files, fn) {
  const dir = makeDir(files);
  try {
    return fn(dir);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

test("bundle_hash_is_stable_and_order_independent", () => {
  const a = makeDir({ "index.html": "<html></html>", "assets/b.js": "b", "assets/a.js": "a", "assets/a.css": "c" });
  const b = makeDir({ "assets/a.css": "c", "assets/a.js": "a", "index.html": "<html></html>", "assets/b.js": "b" });
  const nested = makeDir({ "z/deep/file.txt": "t", "assets/b.js": "b", "index.html": "<html></html>", "assets/a.js": "a", "assets/a.css": "c" });
  try {
    assert.equal(bundleHash(a), bundleHash(b));
    // the directory listing order (readdir order is filesystem-dependent) must not matter: feed it reversed and shuffled
    const walk = (d) => readdirSync(d, { recursive: true, withFileTypes: true }).filter((e) => e.isFile()).map((e) => path.join(e.parentPath, e.name));
    assert.equal(bundleHash(a, (d) => walk(d).reverse()), bundleHash(a));
    assert.equal(bundleHash(a, (d) => walk(d).sort(() => 0.5 - Math.random())), bundleHash(a));
    assert.match(bundleHash(a), /^[0-9a-f]{64}$/);
    // a different bundle hashes differently
    assert.notEqual(bundleHash(a), bundleHash(nested));
  } finally {
    for (const d of [a, b, nested]) rmSync(d, { recursive: true, force: true });
  }
});

test("bundle_hash_changes_with_content_or_path", () => {
  const base = { "index.html": "<html></html>", "assets/a.js": "export const a = 1;" };
  withDir(base, (dir) => {
    const h0 = bundleHash(dir);
    const content = makeDir({ ...base, "assets/a.js": "export const a = 2;" }); // one byte changed
    const renamed = makeDir({ "index.html": "<html></html>", "assets/b.js": "export const a = 1;" }); // same content, new path
    const moved = makeDir({ "index.html": "<html></html>", "assets/a/a.js": "export const a = 1;" }); // same file, new directory
    try {
      assert.notEqual(bundleHash(content), h0);
      assert.notEqual(bundleHash(renamed), h0);
      assert.notEqual(bundleHash(moved), h0);
    } finally {
      for (const d of [content, renamed, moved]) rmSync(d, { recursive: true, force: true });
    }
  });
});

test("bundle_hash_ignores_its_own_file_and_headers", () => {
  const base = { "index.html": "<html></html>", "assets/a.js": "a" };
  withDir(base, (bare) => {
    const h0 = bundleHash(bare);
    withDir({ ...base, "bundle-sha256.txt": "0000000000000000000000000000000000000000000000000000000000000000\n" }, (withHash) => {
      assert.equal(bundleHash(withHash), h0); // the hash file itself never feeds the hash
      withDir({ ...base, "_headers": "/*\n  X-Content-Type-Options: nosniff\n" }, (withHeaders) => {
        assert.equal(bundleHash(withHeaders), h0); // nor does the deploy routing file
      });
    });
  });
});
