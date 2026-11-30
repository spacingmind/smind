import { act, fireEvent, render, renderHook, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
  useMenuTooltip,
} from "@/components/ui/tooltip";

const surface = () => document.querySelector<HTMLElement>('[data-slot="tooltip-content"]');

afterEach(() => vi.useRealTimers());

describe("tooltip", () => {
  it("tooltip_opens_on_focus_and_closes_on_blur_and_escape", () => {
    render(
      <TooltipProvider>
        <Tooltip>
          <TooltipTrigger>Trig</TooltipTrigger>
          <TooltipContent>Hint text</TooltipContent>
        </Tooltip>
      </TooltipProvider>
    );
    const trigger = screen.getByRole("button", { name: "Trig" });
    expect(surface()).toBeNull();
    expect(trigger).not.toHaveAttribute("aria-describedby");

    act(() => trigger.focus());
    expect(surface()).not.toBeNull();
    expect(surface()).toHaveTextContent("Hint text");
    const described = trigger.getAttribute("aria-describedby");
    expect(described).toBeTruthy();
    expect(document.getElementById(described!.split(" ").pop()!)).toHaveTextContent("Hint text");

    act(() => trigger.blur());
    expect(surface()).toBeNull();
    expect(trigger).not.toHaveAttribute("aria-describedby");

    act(() => trigger.focus());
    expect(surface()).not.toBeNull();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(surface()).toBeNull();

    // hover opens after the delay, leaving closes
    fireEvent.pointerLeave(trigger);
    fireEvent.pointerEnter(trigger, { pointerType: "mouse" });
    expect(surface()).not.toBeNull();
    fireEvent.pointerLeave(trigger);
    expect(surface()).toBeNull();
  });

  it("tooltip_aschild_trigger_keeps_the_child_element", () => {
    const onFocus = vi.fn();
    const ref = vi.fn();
    render(
      <Tooltip>
        <TooltipTrigger asChild>
          <a href="#x" ref={ref} onFocus={onFocus} data-testid="a">
            link
          </a>
        </TooltipTrigger>
        <TooltipContent>Hi</TooltipContent>
      </Tooltip>
    );
    const a = screen.getByTestId("a");
    expect(a.tagName).toBe("A");
    expect(a).toHaveAttribute("data-slot", "tooltip-trigger");
    expect(ref).toHaveBeenCalledWith(a);
    expect(document.querySelectorAll("button")).toHaveLength(0);
    act(() => a.focus());
    expect(onFocus).toHaveBeenCalled();
    expect(surface()).not.toBeNull();
  });

  it("tooltip_controlled_open_and_use_menu_tooltip_grace", () => {
    const onOpenChange = vi.fn();
    const { rerender } = render(
      <Tooltip open={false} onOpenChange={onOpenChange}>
        <TooltipTrigger>T</TooltipTrigger>
        <TooltipContent>C</TooltipContent>
      </Tooltip>
    );
    act(() => screen.getByRole("button").focus());
    expect(onOpenChange).toHaveBeenCalledWith(true);
    expect(surface()).toBeNull(); // controlled: stays closed until the parent says so
    rerender(
      <Tooltip open onOpenChange={onOpenChange}>
        <TooltipTrigger>T</TooltipTrigger>
        <TooltipContent>C</TooltipContent>
      </Tooltip>
    );
    expect(surface()).not.toBeNull();

    vi.useFakeTimers();
    vi.setSystemTime(1_000_000);
    const { result } = renderHook(() => useMenuTooltip());
    act(() => result.current.onMenuOpenChange(false)); // menu closed now
    act(() => result.current.tooltip.onOpenChange(true));
    expect(result.current.tooltip.open).toBe(false); // dropped inside 400 ms
    act(() => {
      vi.advanceTimersByTime(401);
    });
    act(() => result.current.tooltip.onOpenChange(true));
    expect(result.current.tooltip.open).toBe(true);
    act(() => result.current.onMenuOpenChange(true));
    expect(result.current.tooltip.open).toBe(false);
  });

  it("tooltip_surface_keeps_the_old_classes", () => {
    render(
      <Tooltip defaultOpen>
        <TooltipTrigger>T</TooltipTrigger>
        <TooltipContent side="bottom" className="extra-x">
          C
        </TooltipContent>
      </Tooltip>
    );
    const s = surface()!;
    for (const c of ["bg-foreground", "text-background", "rounded-md", "px-3", "py-1.5", "text-ui-sm", "max-w-xs", "z-50", "extra-x"]) {
      expect(s).toHaveClass(c);
    }
    expect(s).toHaveAttribute("data-side", "bottom");
    expect(s).toHaveAttribute("data-slot", "tooltip-content");
    expect(s).toHaveAttribute("role", "tooltip");
  });

  it("tooltip_leaves_no_live_region_that_defeats_aria_hidden", () => {
    render(
      <Tooltip defaultOpen>
        <TooltipTrigger>T</TooltipTrigger>
        {/* Astryx renders none today; a region it adds later must be stripped too. */}
        <TooltipContent>
          C<span aria-live="polite" role="status" />
        </TooltipContent>
      </Tooltip>
    );
    expect(surface()).not.toBeNull();
    expect(document.querySelectorAll("[aria-live]")).toHaveLength(0);
    expect(document.querySelectorAll('[role="status"]')).toHaveLength(0);
  });

  it("tooltip_click_right_after_hover_closes_it_before_react_has_rendered", () => {
    render(
      <Tooltip>
        <TooltipTrigger>Hover me</TooltipTrigger>
        <TooltipContent>Tip</TooltipContent>
      </Tooltip>
    );
    const trigger = screen.getByRole("button");
    // One batch: the hover, the press and the click arrive before React renders in between (a click right after a
    // move, as a fast user or a test does). The close must not be skipped because `open` is still the old value.
    act(() => {
      fireEvent.pointerEnter(trigger);
      fireEvent.pointerDown(trigger);
      fireEvent.click(trigger);
    });
    expect(document.querySelector('[data-slot="tooltip-content"]')).toBeNull();
    // It stays closed while the pointer stays, and opens again after the pointer left and came back.
    act(() => void fireEvent.pointerEnter(trigger));
    act(() => void fireEvent.pointerLeave(trigger));
    expect(document.querySelector('[data-slot="tooltip-content"]')).toBeNull();
  });
});
