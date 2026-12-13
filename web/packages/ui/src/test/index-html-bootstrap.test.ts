import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { afterEach, describe, expect, it, vi } from "vitest";

import { THEME_STORAGE_KEY } from "@/lib/theme";

// Deliberately not `new URL("../../index.html", import.meta.url)` -- Vite's
// transform special-cases exactly that syntactic shape (a relative-URL
// asset reference) and rewrites it to a dev-server URL at build time, which
// under vitest's jsdom environment resolves to a bogus
// http://localhost/index.html instead of this file's real path. Resolving
// `import.meta.url` alone, then joining with node:path, isn't pattern-
// matched the same way.
const HERE = dirname(fileURLToPath(import.meta.url));
const INDEX_HTML_PATH = join(HERE, "../../index.html");

/**
 * index.html's pre-paint bootstrap script can't import lib/theme.ts (it
 * has to run before any module graph loads, which is the whole point --
 * see that file's comment), so it's a hand-synced copy of the same
 * decision. This is a cheap tripwire, not full behavioral coverage
 * (lib/theme.test.ts's computeBootstrapIsDark covers the actual
 * decision table): it fails loudly if the inline script's storage key
 * ever drifts from lib/theme.ts's, or if the script disappears entirely.
 */
describe("index.html's pre-paint theme bootstrap", () => {
  const html = readFileSync(INDEX_HTML_PATH, "utf-8");

  it("embeds an inline script that toggles the dark class before main.tsx loads", () => {
    const headEnd = html.indexOf("</head>");
    const mainScript = html.indexOf('src="/src/main.tsx"');
    expect(headEnd).toBeGreaterThan(-1);
    expect(mainScript).toBeGreaterThan(headEnd);
    expect(html).toMatch(/classList\.toggle\(\s*["']dark["']/);
  });

  it("reads the same storage key lib/theme.ts writes to", () => {
    expect(html).toContain(`"${THEME_STORAGE_KEY}"`);
  });

  it("falls back to prefers-color-scheme rather than defaulting to light or dark unconditionally", () => {
    expect(html).toContain("prefers-color-scheme: dark");
  });
});

/** The inline pre-paint script itself, run as the webview runs it before any module loads. */
function runBootstrap(html: string): void {
  const script = /<script>([\s\S]*?)<\/script>/.exec(html.slice(0, html.indexOf("</head>")));
  expect(script, "inline bootstrap script").not.toBeNull();
  new Function(script![1]!)();
}

function stubPrefersDark(dark: boolean): void {
  window.matchMedia = vi.fn((query: string) => ({ matches: dark && query === "(prefers-color-scheme: dark)", media: query })) as unknown as typeof window.matchMedia;
}

// #1057: a stored `smind:theme` decides the first paint of a relaunched window, whatever the OS says.
describe("index.html's pre-paint theme bootstrap, run", () => {
  const html = readFileSync(INDEX_HTML_PATH, "utf-8");
  const root = document.documentElement;
  const originalMatchMedia = window.matchMedia;

  afterEach(() => {
    window.matchMedia = originalMatchMedia;
    window.localStorage.clear();
    root.classList.remove("dark");
    root.removeAttribute("data-theme");
    root.removeAttribute("data-astryx-theme");
  });

  it.each([
    { stored: "light", osDark: true, dark: false },
    { stored: "dark", osDark: false, dark: true },
    { stored: "system", osDark: true, dark: true },
    { stored: null, osDark: false, dark: false },
  ])("stored $stored with the OS dark=$osDark paints dark=$dark", ({ stored, osDark, dark }) => {
    if (stored !== null) window.localStorage.setItem(THEME_STORAGE_KEY, stored);
    root.classList.toggle("dark", !dark); // the opposite of the expected result, so the script must change it
    stubPrefersDark(osDark);
    runBootstrap(html);
    expect(root.classList.contains("dark")).toBe(dark);
    expect(root.getAttribute("data-theme")).toBe(dark ? "dark" : "light");
  });
});
