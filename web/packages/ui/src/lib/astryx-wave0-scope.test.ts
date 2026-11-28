import { execFileSync } from "node:child_process";
import { describe, expect, it } from "vitest";

const UI = "web/packages/ui/src";
const WRAPPERS = ["button", "input", "switch", "dialog"] as const;

// Export names recorded from origin/develop before the Astryx swap.
const EXPECTED_EXPORTS: Record<(typeof WRAPPERS)[number], string[]> = {
  button: ["Button", "buttonVariants"],
  input: ["Input"],
  switch: ["Switch"],
  dialog: [
    "Dialog",
    "DialogBody",
    "DialogClose",
    "DialogContent",
    "DialogDescription",
    "DialogFooter",
    "DialogHeader",
    "DialogOverlay",
    "DialogPortal",
    "DialogTitle",
    "DialogTrigger",
  ],
};

function git(...args: string[]): string {
  return execFileSync("git", args, { encoding: "utf8" });
}

function exportNames(source: string): string[] {
  const names = new Set<string>();
  for (const m of source.matchAll(/export\s*\{([^}]*)\}/g)) {
    for (const n of m[1].split(",")) {
      const name = n.trim().split(/\s+as\s+/).pop()?.trim();
      if (name) names.add(name);
    }
  }
  for (const m of source.matchAll(/export\s+(?:async\s+)?(?:function|const|class)\s+(\w+)/g)) names.add(m[1]);
  return [...names].sort();
}

function hasBase(): boolean {
  try {
    git("rev-parse", "--verify", "origin/develop");
    return true;
  } catch {
    return false;
  }
}

describe("astryx wave 0 scope", () => {
  it("no_call_site_changed_for_the_four_wrappers", () => {
    const root = git("rev-parse", "--show-toplevel").trim();
    // The recorded list matches what the wrappers export now.
    for (const w of WRAPPERS) {
      const now = exportNames(git("-C", root, "show", `HEAD:${UI}/components/ui/${w}.tsx`));
      expect(now, `${w} exports`).toEqual([...EXPECTED_EXPORTS[w]].sort());
    }

    if (!hasBase()) return; // no origin/develop in this checkout: the diff cannot be taken
    for (const w of WRAPPERS) {
      const before = exportNames(git("-C", root, "show", `origin/develop:${UI}/components/ui/${w}.tsx`));
      expect(before, `${w} exports on develop`).toEqual([...EXPECTED_EXPORTS[w]].sort());
    }

    // Wave 0 also asserted here that no file outside the four wrappers changed. That held for the spike; every
    // later wave changes files on purpose (ADR-0064, Wave 1 onwards), so the diff check is retired and the export
    // guard above stays: the four wrappers keep their public names.
  });
});
