import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";

function Harness({ open }: { open?: boolean }) {
  return (
    <Popover {...(open === undefined ? {} : { open })}>
      <PopoverTrigger>Pick</PopoverTrigger>
      <PopoverContent>
        <button type="button">Inside</button>
      </PopoverContent>
    </Popover>
  );
}

const content = () => document.querySelector('[data-slot="popover-content"]') as HTMLElement | null;
const settle = () =>
  act(async () => {
    await new Promise((r) => setTimeout(r, 300));
  });

describe("popover on Astryx", () => {
  it("popover_opens_closes_and_returns_focus_to_the_trigger", async () => {
    render(<Harness />);
    const trigger = screen.getByRole("button", { name: "Pick" });
    expect(trigger).toHaveAttribute("data-state", "closed");
    expect(content()).toBeNull();

    trigger.focus();
    fireEvent.click(trigger);
    expect(content()).not.toBeNull();
    expect(trigger).toHaveAttribute("aria-expanded", "true");
    // aria-controls names Astryx's layer root, which holds the surface.
    const controlled = document.getElementById(trigger.getAttribute("aria-controls") ?? "");
    expect(controlled).not.toBeNull();
    expect(controlled!.contains(content())).toBe(true);
    // Focus moved into the popover on open.
    expect(content()!.contains(document.activeElement)).toBe(true);

    // Escape closes it and focus returns to the trigger.
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
    await settle();
    expect(content()).toBeNull();
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(document.activeElement).toBe(trigger);
    // The outside press is the browser's native light dismiss (popover=auto), which jsdom lacks: the e2e spec covers it.
  });

  it("popover_surface_keeps_the_old_classes", () => {
    render(<Harness open />);
    const el = content();
    expect(el).not.toBeNull();
    for (const c of ["bg-popover", "border", "shadow-md", "rounded-md", "p-3", "w-72", "pointer-events-auto"]) {
      expect(el!.classList.contains(c), c).toBe(true);
    }
  });

  it("popover_leaves_no_live_region_that_defeats_aria_hidden", () => {
    render(
      <Popover open>
        <PopoverTrigger>Pick</PopoverTrigger>
        <PopoverContent>
          <button type="button">Inside</button>
          <span aria-live="polite" role="status" data-testid="injected-live" />
        </PopoverContent>
      </Popover>,
    );
    expect(screen.getByTestId("injected-live")).not.toHaveAttribute("aria-live");
    expect(screen.getByTestId("injected-live")).not.toHaveAttribute("role", "status");
    expect(content()!.querySelectorAll('[aria-live], [role="status"]')).toHaveLength(0);
    expect(document.querySelectorAll('[aria-live], [role="status"]')).toHaveLength(0);
  });

  it("popover_nested_radix_overlay_portals_into_the_popover", () => {
    render(
      <Popover open>
        <PopoverTrigger>Pick</PopoverTrigger>
        <PopoverContent>
          <Select open value="a">
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="a">Alpha</SelectItem>
            </SelectContent>
          </Select>
        </PopoverContent>
      </Popover>,
    );
    const select = document.querySelector('[data-slot="select-content"]');
    expect(select).not.toBeNull();
    const root = select!.closest('[data-slot="overlay-root"]');
    expect(root).not.toBeNull();
    expect(root!.closest('[data-slot="popover-content"]')).not.toBeNull();
  });
});
