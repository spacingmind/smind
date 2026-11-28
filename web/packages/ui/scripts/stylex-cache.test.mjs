import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { cacheKey } from "./stylex-cache.mjs";

const uiDir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const cacheDir = path.resolve(uiDir, "../../node_modules/.cache/smind-stylex");

function build(outDir, env = {}) {
  return execFileSync("npx", ["--no-install", "vite", "build", "--outDir", outDir, "--emptyOutDir"], {
    cwd: uiDir,
    env: { ...process.env, SMIND_STYLEX_CACHE_STATS: "1", ...env },
    encoding: "utf8",
    timeout: 240_000,
  });
}

function files(dir, base = dir) {
  return fs.readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = path.join(dir, e.name);
    return e.isDirectory() ? files(p, base) : [path.relative(base, p)];
  }).sort();
}

function assertSameOutput(a, b) {
  const fa = files(a);
  assert.deepEqual(fa, files(b));
  assert.ok(fa.some((f) => f.endsWith(".css")) && fa.some((f) => f.endsWith(".js")));
  for (const f of fa) assert.ok(fs.readFileSync(path.join(a, f)).equals(fs.readFileSync(path.join(b, f))), `${f} differs`);
}

const tmp = () => fs.mkdtempSync(path.join(os.tmpdir(), "smind-stylex-cache-"));

test("stylex_cache_hit_equals_a_cold_build_byte_for_byte", { timeout: 600_000 }, () => {
  const root = tmp();
  try {
    build(path.join(root, "cold"), { SMIND_STYLEX_CACHE: "0" });
    build(path.join(root, "fill")); // fills the cache (or hits an existing one)
    const out = build(path.join(root, "warm"));
    assert.match(out, /hits=[1-9]\d* misses=0/);
    assertSameOutput(path.join(root, "cold"), path.join(root, "warm"));
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
});

test("stylex_cache_key_changes_with_versions_options_and_content", () => {
  const base = { id: "node_modules/@astryxdesign/core/src/a.tsx", code: "const a = 1;", keyParts: { versions: { "@astryxdesign/core": "0.7.1" }, options: "abc", mode: "production", command: "build" } };
  const k = cacheKey(base);
  assert.equal(k, cacheKey(structuredClone(base)));
  assert.notEqual(k, cacheKey({ ...base, code: "const a = 2;" }));
  assert.notEqual(k, cacheKey({ ...base, id: "node_modules/@astryxdesign/core/src/b.tsx" }));
  assert.notEqual(k, cacheKey({ ...base, keyParts: { ...base.keyParts, versions: { "@astryxdesign/core": "0.7.2" } } }));
  assert.notEqual(k, cacheKey({ ...base, keyParts: { ...base.keyParts, options: "abd" } }));
  assert.notEqual(k, cacheKey({ ...base, keyParts: { ...base.keyParts, mode: "demo" } }));
  assert.notEqual(k, cacheKey({ ...base, keyParts: { ...base.keyParts, command: "serve" } }));
});

test("stylex_cache_falls_back_when_corrupt", { timeout: 600_000 }, () => {
  const root = tmp();
  try {
    build(path.join(root, "cold"), { SMIND_STYLEX_CACHE: "0" });
    build(path.join(root, "fill"));
    const entries = fs.readdirSync(cacheDir).filter((f) => f.endsWith(".json"));
    assert.ok(entries.length > 0);
    // corrupt a real entry (the one holding the most rules) and one with valid JSON but missing fields
    const sorted = entries.map((f) => [f, fs.statSync(path.join(cacheDir, f)).size]).sort((a, b) => b[1] - a[1]);
    const garbage = sorted[0][0];
    const partial = sorted[1][0];
    fs.writeFileSync(path.join(cacheDir, garbage), "{ not json");
    fs.writeFileSync(path.join(cacheDir, partial), JSON.stringify({ code: 1 }));
    build(path.join(root, "after"));
    assertSameOutput(path.join(root, "cold"), path.join(root, "after"));
    for (const f of [garbage, partial]) {
      const entry = JSON.parse(fs.readFileSync(path.join(cacheDir, f), "utf8"));
      assert.equal(typeof entry.code, "string");
      assert.ok(Array.isArray(entry.rules));
    }
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
});
