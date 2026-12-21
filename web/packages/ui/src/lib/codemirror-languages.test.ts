import { language } from "@codemirror/language";
import { EditorState } from "@codemirror/state";
import { describe, expect, it } from "vitest";

import { appHighlightStyle, languageLoaderFor } from "@/lib/codemirror-languages";

describe("codemirror languages (A-04, #1077)", () => {
  it("picks a language by extension, case-insensitively, and nothing for other files", () => {
    for (const p of ["cmd/smind/main.go", "web/App.TSX", "a/b.ts", "x.js", "package.json", "README.md", "ci.yml", "x.yaml", "s.py", "a.css", "i.html", "lib.rs", "C:\\repo\\main.go"]) {
      expect(languageLoaderFor(p), p).not.toBeNull();
    }
    for (const p of ["Makefile", ".gitignore", "go.sum", "image.png", "notes.txt", "dir.d/noext"]) {
      expect(languageLoaderFor(p), p).toBeNull();
    }
  });

  it("loads the grammar the extension names", async () => {
    for (const [p, name] of [["main.go", "go"], ["App.tsx", "typescript"], ["ci.yml", "yaml"], ["lib.rs", "rust"]] as const) {
      const support = await languageLoaderFor(p)!();
      const state = EditorState.create({ doc: "x", extensions: [support] });
      expect(state.facet(language)?.name, p).toBe(name);
    }
  });

  it("colors only from the theme's syntax tokens, never a fixed color", () => {
    const css = appHighlightStyle.module?.getRules() ?? "";
    expect(css).toContain("var(--syntax-keyword)");
    expect(css).not.toMatch(/#[0-9a-f]{3,8}\b|rgb\(/i);
  });
});
