import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { afterEach, describe, expect, it } from "vitest";

import {
  DEFAULT_LAYOUT_PREFERENCES,
  LAYOUT_PREFERENCES_STORAGE_KEY,
  applyLayoutPreferences,
  readStoredLayoutPreferences,
  writeStoredLayoutPreferences,
} from "@/lib/layout-density";

const INDEX_CSS = readFileSync(resolve(__dirname, "../index.css"), "utf8");
/** The #1158 block: from its comment to the closing brace of the compact-metadata rule that ends it. */
const LAYOUT_END = 'html[data-transcript-density="compact"] [data-transcript-meta="routine"]';
const LAYOUT_BLOCK = INDEX_CSS.slice(
  INDEX_CSS.indexOf("Density, UI zoom and transcript density (#1158"),
  INDEX_CSS.indexOf("}", INDEX_CSS.indexOf(LAYOUT_END)) + 1,
);

afterEach(() => {
  window.localStorage.clear();
  const root = document.documentElement;
  delete root.dataset.density;
  delete root.dataset.transcriptDensity;
  delete root.dataset.uiZoom;
  root.style.cssText = "";
});

describe("layout preferences storage", () => {
  it("defaults when nothing, junk or an invalid field is stored, one field at a time", () => {
    expect(readStoredLayoutPreferences()).toEqual(DEFAULT_LAYOUT_PREFERENCES);
    window.localStorage.setItem(LAYOUT_PREFERENCES_STORAGE_KEY, "{");
    expect(readStoredLayoutPreferences()).toEqual(DEFAULT_LAYOUT_PREFERENCES);
    window.localStorage.setItem(LAYOUT_PREFERENCES_STORAGE_KEY, JSON.stringify({ density: "compact", zoom: 333, transcript: "tiny" }));
    expect(readStoredLayoutPreferences()).toEqual({ density: "compact", zoom: 100, transcript: "comfortable" });
  });

  it("appearance_density_persists_per_device: what is written is what is read back", () => {
    writeStoredLayoutPreferences({ density: "spacious", zoom: 110, transcript: "compact" });
    expect(readStoredLayoutPreferences()).toEqual({ density: "spacious", zoom: 110, transcript: "compact" });
  });
});

describe("applyLayoutPreferences", () => {
  it("puts density, transcript density and zoom on <html>; 100% zoom leaves no zoom behind", () => {
    const root = document.documentElement;
    applyLayoutPreferences({ density: "compact", zoom: 125, transcript: "spacious" });
    expect(root.dataset.density).toBe("compact");
    expect(root.dataset.transcriptDensity).toBe("spacious");
    expect(root.dataset.uiZoom).toBe("125");
    expect(root.style.getPropertyValue("--ui-zoom")).toBe("1.25");
    applyLayoutPreferences({ density: "comfortable", zoom: 100, transcript: "comfortable" });
    expect(root.dataset.uiZoom).toBeUndefined();
    expect(root.style.getPropertyValue("--ui-zoom")).toBe("");
  });

  it("leaves zoom alone when told to (the desktop app's View menu owns zoom)", () => {
    applyLayoutPreferences({ density: "compact", zoom: 125, transcript: "compact" }, { applyZoom: false });
    expect(document.documentElement.dataset.uiZoom).toBeUndefined();
    expect(document.documentElement.style.getPropertyValue("--ui-zoom")).toBe("");
    expect(document.documentElement.dataset.density).toBe("compact");
  });
});

describe("index.css layout rules", () => {
  it("appearance_density_compact_comfortable_spacious: compact and spacious rescale the one spacing token", () => {
    expect(LAYOUT_BLOCK).toMatch(/html\[data-density="compact"\] \{\s*--spacing: 0\.21875rem;/);
    expect(LAYOUT_BLOCK).toMatch(/html\[data-density="spacious"\] \{\s*--spacing: 0\.28125rem;/);
  });

  it("appearance_zoom_scales_interface: zoom multiplies the root font size and both px type scales", () => {
    expect(INDEX_CSS).toMatch(/html \{\s*font-size: calc\(16px \* var\(--font-scale-interface\) \* var\(--ui-zoom, 1\)\);/);
    expect(LAYOUT_BLOCK).toMatch(/--ui-font-size: calc\(14px \* var\(--ui-zoom, 1\)\);/);
    expect(LAYOUT_BLOCK).toMatch(/--content-size: calc\(15px \* var\(--font-scale-content, 1\) \* var\(--ui-zoom, 1\)\);/);
  });

  it("appearance_transcript_density_compact: compact tightens spacing, widens bubbles and hides routine metadata", () => {
    expect(LAYOUT_BLOCK).toMatch(/html\[data-transcript-density="compact"\] \{[^}]*--transcript-bubble-max: 95%;/);
    expect(LAYOUT_BLOCK).toMatch(/html\[data-transcript-density="compact"\] \[data-transcript-meta="routine"\] \{\s*display: none;/);
  });

  it("appearance_density_does_not_break_mobile_breakpoint: no breakpoint or media query depends on density or zoom", () => {
    expect(LAYOUT_BLOCK.length).toBeGreaterThan(200);
    expect(LAYOUT_BLOCK).not.toMatch(/@media|--breakpoint/);
    // Tailwind's breakpoints stay its own rem-based media queries, which a root font-size change does not move.
    expect(INDEX_CSS).not.toMatch(/--breakpoint-[a-z0-9]+:/);
  });
});
