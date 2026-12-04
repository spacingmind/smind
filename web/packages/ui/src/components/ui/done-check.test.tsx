import { readFileSync } from "node:fs";
import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { DoneCheck } from "./done-check";

const css = readFileSync("src/index.css", "utf8");
const RULE = '[data-slot="done-check"] path';

function block(start: number): string {
  let depth = 0;
  for (let i = css.indexOf("{", start); i < css.length; i++) {
    if (css[i] === "{") depth++;
    if (css[i] === "}" && --depth === 0) return css.slice(start, i + 1);
  }
  throw new Error("unterminated block");
}

describe("DoneCheck", () => {
  it("done_check_draws_in_500ms_and_ends_drawn", () => {
    const rule = css.match(/^\[data-slot="done-check"\] path\s*\{([^}]*)\}/m);
    expect(rule, "base rule").not.toBeNull();
    const m = rule![1]!.match(/animation:\s*([^;]+);/);
    expect(m, "animation").not.toBeNull();
    expect(m![1]!.trim()).toBe("smind-done-check-draw 500ms cubic-bezier(0.25, 0.46, 0.45, 0.94) both");
    const kf = block(css.indexOf("@keyframes smind-done-check-draw"));
    expect(kf).toMatch(/from\s*\{\s*stroke-dashoffset:\s*1;\s*\}/);
    expect(kf).toMatch(/to\s*\{\s*stroke-dashoffset:\s*0;\s*\}/);
  });

  it("done_check_is_hidden_from_assistive_tech", () => {
    const { container } = render(<DoneCheck />);
    const svg = container.querySelector("svg")!;
    expect(svg.getAttribute("aria-hidden")).toBe("true");
    expect(screen.queryByRole("img")).toBeNull();
    expect(svg.querySelector("title")).toBeNull();
  });

  it("done_check_is_static_under_reduced_motion", () => {
    const mediaStart = css.indexOf("@media (prefers-reduced-motion: reduce) {");
    expect(mediaStart).toBeGreaterThanOrEqual(0);
    const media = block(mediaStart);
    expect(media).toContain(RULE);
    expect(media).toMatch(/animation:\s*none;/);
    expect(css).toMatch(/html\[data-reduced-motion="true"\]\s+\[data-slot="done-check"\]\s+path/);
  });
});
