// The hosted bundle's content hash: what bundle-sha256.txt ships and check-hosted-build verifies, so the deployed
// bytes are exactly the bytes the guard approved. Pure function, no Vite dependency.
import { createHash } from "node:crypto";
import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";

/** Files the hash must not cover: its own output and the deploy routing file. */
const SKIPPED = new Set(["bundle-sha256.txt", "_headers"]);

function listFiles(dir) {
  const out = [];
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name);
    if (e.isDirectory()) out.push(...listFiles(p));
    else out.push(p);
  }
  return out;
}

/**
 * sha256 over every file under dir except `bundle-sha256.txt` and `_headers`, files sorted by their posix relative
 * path, hashing `<path>\0<sha256 of content>\n` lines. Returns lowercase hex.
 */
export function bundleHash(dir, lister = listFiles) {
  const files = lister(dir)
    .filter((f) => !SKIPPED.has(path.relative(dir, f).split(path.sep).join("/")))
    .map((f) => path.relative(dir, f).split(path.sep).join("/"))
    .sort();
  const h = createHash("sha256");
  for (const rel of files) {
    h.update(`${rel}\0${createHash("sha256").update(readFileSync(path.join(dir, rel))).digest("hex")}\n`);
  }
  return h.digest("hex");
}
