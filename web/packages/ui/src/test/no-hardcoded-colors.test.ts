import { readdirSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { describe, expect, it } from "vitest";

// See index-html-bootstrap.test.ts's comment: `new URL("..", import.meta.url)`
// is a syntactic shape Vite special-cases (asset-URL rewriting), which
// misresolves under vitest's jsdom environment -- join a plain path instead.
const SRC_DIR = join(dirname(fileURLToPath(import.meta.url)), "..");

// Tailwind's palette-color utilities (bg-red-500, text-emerald-600, ...) --
// the exact kind of ad hoc color the status/status-dot tokens exist to
// replace (see docs/design.md §1's rule and index.css's Item 1 addition).
const PALETTE_COLOR_UTILITY =
  /\b(?:bg|text|border|fill|stroke|ring|from|to|via|decoration|outline|caret|accent)-(red|green|blue|yellow|amber|emerald|zinc|slate|gray|neutral|orange|purple|violet|sky|teal|cyan|rose|pink|indigo|lime|fuchsia)-\d{2,3}\b/;

const HEX_OR_OKLCH_COLOR = /#[0-9a-fA-F]{3,8}\b|oklch\(/;

/**
 * Blank out `//` and block comments (so an issue reference like `#1260` in
 * prose is not read as a hex color) while keeping string literals intact, so
 * `"#abc"` and `'#a1b2c3'` are still caught.
 */
export function stripComments(src: string): string {
  let out = "";
  let i = 0;
  while (i < src.length) {
    const c = src[i];
    const n = src[i + 1];
    if (c === '"' || c === "'" || c === "`") {
      let j = i + 1;
      while (j < src.length && src[j] !== c) j += src[j] === "\\" ? 2 : 1;
      out += src.slice(i, j + 1);
      i = j + 1;
    } else if (c === "/" && n === "/") {
      while (i < src.length && src[i] !== "\n") i++;
    } else if (c === "/" && n === "*") {
      const end = src.indexOf("*/", i + 2);
      i = end === -1 ? src.length : end + 2;
    } else {
      out += c;
      i++;
    }
  }
  return out;
}

function listFiles(dir: string): string[] {
  const out: string[] = [];
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === "node_modules" || entry.name.startsWith(".")) continue;
    const full = join(dir, entry.name);
    if (entry.isDirectory()) {
      out.push(...listFiles(full));
    } else if (/\.(tsx?|css)$/.test(entry.name)) {
      out.push(full);
    }
  }
  return out;
}

/**
 * Item 1's acceptance criterion: no component hardcodes a color outside
 * index.css. A grep-based test, per the plan's own suggestion -- cheap,
 * and it's exactly the kind of regression a code reviewer's eye
 * eventually misses on a large diff (this test itself caught several
 * pre-existing instances -- amber/emerald banners and dots -- while
 * landing Item 1; see docs/design.md's Decisions).
 */
describe("no component hardcodes a color outside index.css", () => {
  // ADR-0064: the Astryx theme source holds colour literals by design; it is
  // the one place (besides index.css) they may live. The accent swatch map
  // is the same kind of canonical token definition (issue #1156), and so are
  // the built-in terminal palettes (issue #1159).
  const THEME_SOURCES = [
    join(SRC_DIR, "theme", "smind-theme.ts"),
    join(SRC_DIR, "theme", "smind-theme.css"),
    join(SRC_DIR, "lib", "accent.ts"),
    // The built-in terminal palettes (#1159), kept in step with index.css by lib/terminal-appearance.test.ts.
    join(SRC_DIR, "lib", "terminal-palettes.ts"),
  ];
  const files = listFiles(SRC_DIR).filter((f) => !THEME_SOURCES.includes(f) && !f.endsWith("index.css") && !f.endsWith(".test.ts") && !f.endsWith(".test.tsx"));

  it("no .ts/.tsx file uses a Tailwind palette-color utility class", () => {
    const offenders = files
      .filter((f) => /\.tsx?$/.test(f))
      .filter((f) => PALETTE_COLOR_UTILITY.test(readFileSync(f, "utf-8")));
    expect(offenders).toEqual([]);
  });

  it("no .ts/.tsx file hardcodes a hex or oklch color literal", () => {
    const offenders = files
      .filter((f) => /\.tsx?$/.test(f))
      .filter((f) => HEX_OR_OKLCH_COLOR.test(stripComments(readFileSync(f, "utf-8"))));
    expect(offenders).toEqual([]);
  });
});

describe("no-hardcoded-colors guard comment handling", () => {
  it("NoHardcodedColors_IgnoresIssueRefInComment", () => {
    const src = "// fixes #1260\n/** banner (#1260) */\nconst a = 1; /* #abc123 */\n";
    expect(HEX_OR_OKLCH_COLOR.test(stripComments(src))).toBe(false);
  });

  it("NoHardcodedColors_StillCatchesHexInString", () => {
    for (const src of [
      'const a = "#abc";',
      "const a = '#a1b2c3';",
      'const s = { color: "#fff" };',
      'const c = "oklch(0.5 0 0)"; // #1260',
      'const u = "http://x"; const c = "#abc";',
    ]) {
      expect(HEX_OR_OKLCH_COLOR.test(stripComments(src)), src).toBe(true);
    }
  });
});
