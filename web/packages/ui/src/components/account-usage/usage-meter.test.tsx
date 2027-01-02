import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { UsageMeter } from "@/components/account-usage/usage-meter";

function fillOf(container: HTMLElement): HTMLElement {
  return container.querySelector<HTMLElement>("[data-slot=usage-meter-fill]")!;
}

describe("UsageMeter", () => {
  it("clamps out-of-range and non-finite percents", () => {
    expect(fillOf(render(<UsageMeter percent={140} tone="ok" />).container).style.width).toBe("100%");
    expect(fillOf(render(<UsageMeter percent={-3} tone="ok" />).container).style.width).toBe("0%");
    expect(fillOf(render(<UsageMeter percent={Number.NaN} tone="ok" />).container).style.width).toBe("0%");
  });
});
