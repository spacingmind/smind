// Disk cache for the StyleX Babel transform of the Astryx library files (Astryx Wave 2, build-time cache).
//
// Two Vite plugins around the StyleX plugin: `pre` serves a cached transform result on a hit, `post` stores
// the result (and the StyleX rules the transform collected) on a miss. The StyleX unplugin keeps its rules in
// globalThis.__stylex_unplugin_store.rulesById and its CSS collector merges that store, so restoring the rules
// there is enough for byte-identical CSS.
import { createHash } from "node:crypto";
import fs from "node:fs";
import path from "node:path";

const LIB_MARK = "/node_modules/@astryxdesign/";
const JS_LIKE = /\.(?:[cm]?[jt]sx?)$/;

/** Pure: sha256 over the id, the code and the key parts. */
export function cacheKey({ id, code, keyParts }) {
  return createHash("sha256").update(JSON.stringify([id, code, keyParts])).digest("hex");
}

function sharedStore() {
  const g = globalThis;
  g.__stylex_unplugin_store ??= { rulesById: new Map(), version: 0 };
  return g.__stylex_unplugin_store;
}

function validEntry(entry) {
  return entry && typeof entry === "object" && typeof entry.code === "string" && Array.isArray(entry.rules);
}

/**
 * @param {{ cacheDir: string, rootDir?: string, keyParts: unknown }} options
 * @returns {{ pre: import("vite").Plugin, post: import("vite").Plugin, stats: { hits: number, misses: number } }}
 */
export function stylexTransformCache({ cacheDir, rootDir = process.cwd(), keyParts }) {
  const stats = { hits: 0, misses: 0 };
  const pending = new Map(); // id -> { key, hit, rules? }
  let enabled = false;

  const candidate = (id) => {
    if (!enabled || id.includes("\0")) return false;
    const file = id.split("?")[0].replaceAll("\\", "/");
    return file.includes(LIB_MARK) && JS_LIKE.test(file);
  };
  const entryPath = (key) => path.join(cacheDir, `${key}.json`);

  const pre = {
    name: "smind-stylex-cache-pre",
    enforce: "pre",
    configResolved(config) {
      enabled = config.command === "build" && process.env.SMIND_STYLEX_CACHE !== "0";
    },
    buildStart() {
      pending.clear();
    },
    transform(code, id) {
      try {
        if (!candidate(id)) return null;
        const key = cacheKey({ id: path.relative(rootDir, id.split("?")[0]) + (id.includes("?") ? "?" + id.split("?")[1] : ""), code, keyParts });
        const file = entryPath(key);
        let entry = null;
        try {
          entry = JSON.parse(fs.readFileSync(file, "utf8"));
        } catch (err) {
          if (err?.code !== "ENOENT") fs.rmSync(file, { force: true });
        }
        if (entry && !validEntry(entry)) {
          fs.rmSync(file, { force: true });
          entry = null;
        }
        if (!entry) {
          stats.misses++;
          pending.set(id, { key, hit: false });
          return null;
        }
        stats.hits++;
        pending.set(id, { key, hit: true, rules: entry.rules });
        return { code: entry.code, map: null };
      } catch {
        pending.delete(id);
        return null;
      }
    },
  };

  const post = {
    name: "smind-stylex-cache-post",
    enforce: "post",
    transform(code, id) {
      const state = pending.get(id);
      if (!state) return null;
      try {
        const store = sharedStore();
        if (state.hit) {
          // Restored here, not in `pre`: the StyleX plugin clears the shared rules of a module without a StyleX
          // import (which a cached output is), so anything restored before it runs would be dropped.
          if (state.rules.length > 0) {
            store.rulesById.set(id, state.rules);
            store.version++;
          }
        } else {
          const rules = store.rulesById.get(id) ?? [];
          fs.mkdirSync(cacheDir, { recursive: true });
          const final = entryPath(state.key);
          const tmp = `${final}.${process.pid}.${Math.random().toString(36).slice(2)}.tmp`;
          fs.writeFileSync(tmp, JSON.stringify({ code, rules }));
          fs.renameSync(tmp, final);
        }
      } catch {
        // the cache must never fail a build
      }
      pending.delete(id);
      return null;
    },
    closeBundle() {
      if (process.env.SMIND_STYLEX_CACHE_STATS === "1") console.log(`[smind-stylex-cache] hits=${stats.hits} misses=${stats.misses}`);
    },
  };

  return { pre, post, stats };
}
