import { html } from "diff2html";
import { describe, expect, it } from "vitest";

import { diffSideLines, filePathForElement, parseHunkHeader, resolveDiffLine } from "@/lib/diff-lines";

const DIFF = `diff --git a/file.txt b/file.txt
index a29bdeb..0226208 100644
--- a/file.txt
+++ b/file.txt
@@ -1,2 +1,2 @@
 line1
-old line
+line2 added
`;

/** Renders DIFF with diff2html for real and returns the container, so these assertions are against the library's actual markup rather than a hand-written fixture of it. */
function renderDiff(outputFormat: "line-by-line" | "side-by-side"): HTMLElement {
  const el = document.createElement("div");
  el.innerHTML = html(DIFF, { outputFormat, drawFileList: false });
  document.body.appendChild(el);
  return el;
}

function lineElements(root: HTMLElement): Element[] {
  return [...root.querySelectorAll(".d2h-code-line-ctn")];
}

describe("resolveDiffLine", () => {
  it("reads the new-side line number from unified output", () => {
    const root = renderDiff("line-by-line");
    const added = lineElements(root).find((el) => el.textContent?.includes("line2 added"))!;

    expect(resolveDiffLine(added)).toEqual({ side: "new", line: 2, text: "line2 added" });
  });

  it("reads the old-side line number for a deletion", () => {
    const root = renderDiff("line-by-line");
    const removed = lineElements(root).find((el) => el.textContent?.includes("old line"))!;

    expect(resolveDiffLine(removed)).toEqual({ side: "old", line: 2, text: "old line" });
  });

  it("reads side-by-side output's bare-text line numbers too", () => {
    const root = renderDiff("side-by-side");
    const added = lineElements(root).find((el) => el.textContent?.includes("line2 added"))!;

    expect(resolveDiffLine(added)).toEqual({ side: "new", line: 2, text: "line2 added" });
  });

  it("reads a context line in side-by-side's left table as an old-side line, so an old-side range can include it", () => {
    const root = renderDiff("side-by-side");
    const [left, right] = [...root.querySelectorAll(".d2h-file-side-diff")];
    const leftCtx = lineElements(left as HTMLElement).find((el) => el.textContent === "line1")!;
    const rightCtx = lineElements(right as HTMLElement).find((el) => el.textContent === "line1")!;

    expect(resolveDiffLine(leftCtx)).toEqual({ side: "old", line: 1, text: "line1" });
    expect(resolveDiffLine(rightCtx)).toEqual({ side: "new", line: 1, text: "line1" });
  });

  it("returns null for a hunk header, and for anything outside a row", () => {
    const root = renderDiff("line-by-line");
    const hunk = [...root.querySelectorAll(".d2h-code-line")].find((el) => el.textContent?.includes("@@"))!;

    expect(resolveDiffLine(hunk)).toBeNull();
    expect(resolveDiffLine(root)).toBeNull();
    expect(resolveDiffLine(null)).toBeNull();
  });
});

describe("filePathForElement", () => {
  it("recovers the file a row belongs to from diff2html's own header", () => {
    const root = renderDiff("line-by-line");
    const added = lineElements(root).find((el) => el.textContent?.includes("line2 added"))!;

    expect(filePathForElement(added)).toBe("file.txt");
  });

  it("returns null outside any file wrapper", () => {
    expect(filePathForElement(document.body)).toBeNull();
  });
});

describe("parseHunkHeader", () => {
  it("reads the new-side range", () => {
    expect(parseHunkHeader("@@ -10,3 +12,9 @@ func x()")).toEqual({ line: 12, endLine: 20 });
    expect(parseHunkHeader("@@ -1 +1 @@")).toEqual({ line: 1 });
    expect(parseHunkHeader("@@ -5,2 +4,0 @@")).toEqual({});
    expect(parseHunkHeader("not a header")).toBeNull();
  });
});

describe("diffSideLines", () => {
  const TWO_HUNKS = `diff --git a/a.ts b/a.ts
--- a/a.ts
+++ b/a.ts
@@ -1,4 +1,5 @@
 one
-two
+TWO
+two and a half
 three
 four
@@ -20,2 +21,2 @@
-twenty
+TWENTY
 twenty-one
\\ No newline at end of file
`;

  it("reads one side's lines by that side's own numbers: context and - lines old, context and + lines new", () => {
    expect(diffSideLines(TWO_HUNKS, "old", 1, 3)).toEqual([
      { line: 1, text: "one" },
      { line: 2, text: "two" },
      { line: 3, text: "three" },
    ]);
    expect(diffSideLines(TWO_HUNKS, "new", 2, 4)).toEqual([
      { line: 2, text: "TWO" },
      { line: 3, text: "two and a half" },
      { line: 4, text: "three" },
    ]);
    expect(diffSideLines(TWO_HUNKS, "new", 21, 22)).toEqual([
      { line: 21, text: "TWENTY" },
      { line: 22, text: "twenty-one" },
    ]);
  });

  it("returns null for a range that is not wholly in the diff (it spans the gap between hunks) or is not a range", () => {
    expect(diffSideLines(TWO_HUNKS, "new", 4, 21)).toBeNull();
    expect(diffSideLines(TWO_HUNKS, "old", 3, 1)).toBeNull();
    expect(diffSideLines(TWO_HUNKS, "old", 0, 1)).toBeNull();
  });
});
