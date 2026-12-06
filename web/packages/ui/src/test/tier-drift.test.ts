// Tier drift guard (#1240): a unit test (*.test.ts[x]) must not start a
// process or open a listener. Name such a file *.int.test.ts[x] so it runs in
// the "integration" vitest project instead.
import { readdirSync, readFileSync, statSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";

const SRC = path.resolve(__dirname, "..");
const FORBIDDEN =
  /from\s+["'](?:node:)?(?:child_process|net|http|https|http2|dgram|worker_threads)["']|from\s+["']ws["']|from\s+["'](?:@playwright\/test|playwright)["']|require\(["'](?:node:)?(?:child_process|net|http)["']\)/;

function walk(dir: string, out: string[] = []): string[] {
  for (const name of readdirSync(dir)) {
    const full = path.join(dir, name);
    if (statSync(full).isDirectory()) {
      if (name !== "node_modules") walk(full, out);
    } else if (/\.test\.tsx?$/.test(name)) {
      out.push(full);
    }
  }
  return out;
}

describe("test tiers", () => {
  it("Tier_UnitSpawningProcess_Fails: unit tests do not start a process or a listener", () => {
    const offenders = walk(SRC)
      .filter((f) => !/\.int\.test\.tsx?$/.test(f))
      .filter((f) => !f.endsWith("tier-drift.test.ts"))
      .filter((f) => FORBIDDEN.test(readFileSync(f, "utf8")))
      .map((f) => path.relative(SRC, f));
    expect(
      offenders,
      "rename these to *.int.test.ts[x] (the integration vitest project): they spawn a process or open a listener",
    ).toEqual([]);
  });

  it("every integration file is named *.int.test.ts[x]", () => {
    const bad = walk(SRC).filter((f) => /\.int\./.test(path.basename(f)) && !/\.int\.test\.tsx?$/.test(f));
    expect(bad).toEqual([]);
  });
});
