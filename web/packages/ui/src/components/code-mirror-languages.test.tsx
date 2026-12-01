import { ensureSyntaxTree, language } from "@codemirror/language";
import { EditorState } from "@codemirror/state";
import { render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { CodeMirrorEditor, editorViewRegistry, languageExtensionForPath } from "@/components/code-mirror-editor";

/** One tiny document per language: enough for its parser to produce a tree. */
const SAMPLES: Array<[path: string, doc: string]> = [
  ["src/main.ts", "const n: number = 1\n"],
  ["src/App.tsx", "export const A = () => <p>hi</p>\n"],
  ["src/index.js", "export const n = 1\n"],
  ["package.json", '{"name": "smind"}\n'],
  ["README.md", "# Title\n\nText\n"],
  ["styles.css", "a { color: red }\n"],
  ["index.html", "<p>hi</p>\n"],
  ["cmd/main.go", "package main\n"],
];

describe("CodeMirror language detection (UAT A-04)", () => {
  it.each(SAMPLES)("loads a parser for %s and parses the document", async (path, doc) => {
    const extension = await languageExtensionForPath(path);
    expect(extension, `${path} should get a language extension`).not.toBeNull();
    const state = EditorState.create({ doc, extensions: [extension!] });
    const tree = ensureSyntaxTree(state, state.doc.length, 2_000);
    expect(tree, `${path} syntax tree`).not.toBeNull();
    // A parsed document has a root with children; a plain-text view has none.
    expect(tree!.children.length, `${path} parsed nodes`).toBeGreaterThan(0);
  });

  it("returns null for a file with no known language", async () => {
    expect(await languageExtensionForPath("notes.txt")).toBeNull();
    expect(await languageExtensionForPath("Makefile")).toBeNull();
  });

  it("finds the extension at the end of a path, not in a directory name", async () => {
    // A directory called `x.ts` must not make a `.txt` file TypeScript.
    expect(await languageExtensionForPath("/repo/x.ts/notes.txt")).toBeNull();
    expect(await languageExtensionForPath("/repo/x.txt/main.ts")).not.toBeNull();
  });

  it("wires the lazy parser into a mounted editor", async () => {
    const onChange = vi.fn();
    render(<CodeMirrorEditor value="const n = 1" onChange={onChange} onSave={vi.fn()} languagePath="src/a.ts" testId="lazy-lang-editor" />);
    const container = screen.getByTestId("lazy-lang-editor");
    await waitFor(() => {
      const view = editorViewRegistry.get(container);
      expect(view).toBeDefined();
      expect(view!.state.facet(language)).not.toBeNull();
    });
  });
});
