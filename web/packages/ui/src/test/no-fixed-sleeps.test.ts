import { readdirSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

// See index-html-bootstrap.test.ts's comment: `new URL("..", import.meta.url)`
// is a syntactic shape Vite special-cases (asset-URL rewriting), which
// misresolves under vitest's jsdom environment -- join a plain path instead.
const SRC_DIR = join(dirname(fileURLToPath(import.meta.url)), "..");
const BASELINE_PATH = join(dirname(fileURLToPath(import.meta.url)), "fixed-sleep-baseline.txt");

function listTestFiles(dir: string): string[] {
  const out: string[] = [];
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === "node_modules" || entry.name.startsWith(".")) continue;
    const full = join(dir, entry.name);
    if (entry.isDirectory()) out.push(...listTestFiles(full));
    else if (/\.test\.(ts|tsx)$/.test(entry.name)) out.push(full);
  }
  return out;
}

function stripComments(src: string): string {
  // Remove block comments then line comments. Good enough for this guard.
  return src.replace(/\/\*[\s\S]*?\*\//g, "").replace(/\/\/.*$/gm, "");
}

/**
 * Counts fixed-delay waits in a test file: a setTimeout call whose delay
 * argument is a numeric literal > 0 (e.g. setTimeout(r, 50), setTimeout(fn, 1000)).
 * These are wall-clock guesses that flake under CI load. Prefer fake timers
 * (vi.useFakeTimers + advanceTimersByTimeAsync) or an awaited condition
 * (findBy / waitFor with an explicit condition). A 0ms delay is a macrotask
 * yield, not a timing guess, so it is not counted.
 */
function countFixedSleeps(src: string): number {
  const code = stripComments(src);
  let n = 0;
  // Matches setTimeout(<anything>, <number>) where number > 0.
  const re = /\bsetTimeout\s*\([^,()]+,\s*(\d+(?:\.\d+)?)\s*\)/g;
  for (const m of code.matchAll(re)) {
    const ms = Number(m[1]);
    if (ms > 0) n++;
  }
  // Also count sleep/delay helpers called with a numeric literal > 0.
  const re2 = /\b(?:sleep|delay)\s*\(\s*(\d+(?:\.\d+)?)\s*\)/g;
  for (const m of code.matchAll(re2)) {
    const ms = Number(m[1]);
    if (ms > 0) n++;
  }
  return n;
}

function relPath(abs: string): string {
  return abs.slice(SRC_DIR.length + 1).replaceAll("\\", "/");
}

function readBaseline(): Map<string, number> {
  const out = new Map<string, number>();
  const text = readFileSync(BASELINE_PATH, "utf-8");
  for (const line of text.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith("#")) continue;
    const idx = trimmed.lastIndexOf(" ");
    if (idx < 0) throw new Error(`bad baseline line: ${trimmed}`);
    const file = trimmed.slice(0, idx);
    const count = Number(trimmed.slice(idx + 1));
    if (!Number.isInteger(count) || count < 0) throw new Error(`bad baseline count: ${trimmed}`);
    out.set(file, count);
  }
  return out;
}

describe("no new fixed-delay waits in UI tests (timing flake guard)", () => {
  it("TestNoNewFixedSleepsInTimingTests: fixed-delay waits do not grow beyond the baseline", () => {
    const baseline = readBaseline();
    const files = listTestFiles(SRC_DIR).filter((f) => !f.endsWith("/test/no-fixed-sleeps.test.ts"));
    const actual = new Map<string, number>();
    for (const f of files) {
      const n = countFixedSleeps(readFileSync(f, "utf-8"));
      if (n > 0) actual.set(relPath(f), n);
    }

    const problems: string[] = [];
    for (const [file, count] of actual) {
      const base = baseline.get(file);
      if (base === undefined) {
        problems.push(`${file}: ${count} fixed-delay wait(s) (new file; baseline it or remove the waits)`);
      } else if (count > base) {
        problems.push(`${file}: ${count} fixed-delay wait(s) > baseline ${base} (remove the wait or justify with a baseline update)`);
      }
    }
    // Ratchet down: if someone fixed sleeps, force the baseline to shrink.
    for (const [file, base] of baseline) {
      const count = actual.get(file) ?? 0;
      if (count < base) {
        problems.push(`${file}: ${count} fixed-delay wait(s) < baseline ${base} (shrink the baseline)`);
      }
    }

    expect(problems).toEqual([]);
  });
});
