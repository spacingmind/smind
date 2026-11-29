import * as React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger, useMenuTooltip } from "@/components/ui/tooltip";
import { ignoreSelect, reachableDisabledProps } from "@/lib/menu-item-disabled";

const content = () => document.querySelector('[data-slot="dropdown-menu-content"]') as HTMLElement | null;

describe("dropdown-menu on Astryx", () => {
  it("dropdown_menu_opens_navigates_with_arrows_typeahead_and_closes_on_escape", () => {
    const onBeta = vi.fn();
    render(
      <DropdownMenu>
        <DropdownMenuTrigger>Actions</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuLabel>Section</DropdownMenuLabel>
          <DropdownMenuItem onSelect={() => {}}>Alpha</DropdownMenuItem>
          <DropdownMenuItem onSelect={onBeta}>Beta</DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem role="menuitemradio" aria-checked="true" onSelect={() => {}}>
            Gamma
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>,
    );

    const trigger = screen.getByRole("button", { name: "Actions" });
    expect(trigger).toHaveAttribute("aria-haspopup", "menu");
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(content()).toBeNull();

    // Keyboard open focuses the first item.
    trigger.focus();
    fireEvent.keyDown(trigger, { key: "ArrowDown" });
    expect(content()).not.toBeNull();
    expect(trigger).toHaveAttribute("aria-expanded", "true");

    const alpha = screen.getByRole("menuitem", { name: "Alpha" });
    const beta = screen.getByRole("menuitem", { name: "Beta" });
    const gamma = screen.getByRole("menuitemradio", { name: "Gamma" });
    expect(gamma).toHaveAttribute("aria-checked", "true");
    expect(document.activeElement).toBe(alpha);

    // ArrowDown moves to Beta.
    fireEvent.keyDown(alpha, { key: "ArrowDown" });
    expect(document.activeElement).toBe(beta);

    // Typeahead "g" jumps to Gamma.
    fireEvent.keyDown(beta, { key: "g" });
    expect(document.activeElement).toBe(gamma);

    // Escape closes the menu and returns focus to the trigger.
    fireEvent.keyDown(gamma, { key: "Escape" });
    expect(content()).toBeNull();
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(document.activeElement).toBe(trigger);

    // Reopen and activate Beta via Enter.
    fireEvent.keyDown(trigger, { key: "Enter" });
    const alpha2 = screen.getByRole("menuitem", { name: "Alpha" });
    fireEvent.keyDown(alpha2, { key: "ArrowDown" });
    const beta2 = screen.getByRole("menuitem", { name: "Beta" });
    expect(document.activeElement).toBe(beta2);
    fireEvent.keyDown(beta2, { key: "Enter" });
    expect(onBeta).toHaveBeenCalledTimes(1);
    expect(content()).toBeNull();
  });

  it("dropdown_menu_supports_submenus_disabled_and_reachable_disabled_items", () => {
    const onDisabled = vi.fn();
    const onSub = vi.fn();
    render(
      <DropdownMenu open>
        <DropdownMenuTrigger>Actions</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem disabled onSelect={onDisabled} data-testid="plain-disabled">
            Disabled
          </DropdownMenuItem>
          <DropdownMenuItem
            data-testid="reachable-disabled"
            {...reachableDisabledProps("reason-id")}
            onSelect={ignoreSelect}
          >
            Archive
            <span id="reason-id">still running</span>
          </DropdownMenuItem>
          <DropdownMenuSub>
            <DropdownMenuSubTrigger data-testid="sub-trigger">More</DropdownMenuSubTrigger>
            <DropdownMenuSubContent>
              <DropdownMenuItem data-testid="sub-item" onSelect={onSub}>
                Nested
              </DropdownMenuItem>
            </DropdownMenuSubContent>
          </DropdownMenuSub>
        </DropdownMenuContent>
      </DropdownMenu>,
    );

    const disabledItem = screen.getByTestId("plain-disabled");
    expect(disabledItem).toHaveAttribute("data-disabled");
    fireEvent.click(disabledItem);
    expect(onDisabled).not.toHaveBeenCalled();

    const reachable = screen.getByTestId("reachable-disabled");
    expect(reachable).toHaveAttribute("aria-disabled", "true");
    expect(reachable).toHaveAttribute("aria-describedby", "reason-id");
    fireEvent.click(reachable);
    // ignoreSelect calls preventDefault so the menu stays open.
    expect(content()).not.toBeNull();

    // Submenu trigger exists and opens its flyout on ArrowRight.
    const subTrigger = screen.getByTestId("sub-trigger");
    subTrigger.focus();
    fireEvent.keyDown(subTrigger, { key: "ArrowRight" });
    const subItem = screen.getByTestId("sub-item");
    expect(subItem).toBeInTheDocument();
    fireEvent.click(subItem);
    expect(onSub).toHaveBeenCalledTimes(1);
  });

  it("dropdown_menu_respects_on_close_auto_focus_and_use_menu_tooltip_grace", () => {
    vi.useFakeTimers();
    try {
      const altFocusRef = React.createRef<HTMLButtonElement>();
      function Harness() {
        const tip = useMenuTooltip();
        return (
          <TooltipProvider delayDuration={0}>
            <button ref={altFocusRef} type="button">
              Other
            </button>
            <DropdownMenu onOpenChange={tip.onMenuOpenChange}>
              <Tooltip {...tip.tooltip}>
                <TooltipTrigger asChild>
                  <DropdownMenuTrigger asChild>
                    <button type="button" data-testid="menu-btn">
                      Menu
                    </button>
                  </DropdownMenuTrigger>
                </TooltipTrigger>
                <TooltipContent>Menu tip</TooltipContent>
              </Tooltip>
              <DropdownMenuContent
                onCloseAutoFocus={(e) => {
                  e.preventDefault();
                  altFocusRef.current?.focus();
                }}
              >
                <DropdownMenuItem onSelect={() => {}}>Pick</DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </TooltipProvider>
        );
      }

      render(<Harness />);
      const btn = screen.getByTestId("menu-btn");
      fireEvent.pointerDown(btn, { button: 0 });
      expect(screen.queryByRole("tooltip")).toBeNull();

      fireEvent.click(screen.getByRole("menuitem", { name: "Pick" }));
      expect(content()).toBeNull();
      // onCloseAutoFocus redirected focus to Other instead of the trigger.
      expect(document.activeElement).toBe(altFocusRef.current);

      // Focus returning to the trigger within the 400ms grace window must not pop the tooltip.
      fireEvent.focus(btn);
      expect(document.querySelector('[data-slot="tooltip-content"]')).toBeNull();

      // After 400ms, focusing the trigger opens the tooltip again.
      act(() => {
        vi.advanceTimersByTime(450);
      });
      fireEvent.blur(btn);
      fireEvent.focus(btn);
      expect(document.querySelector('[data-slot="tooltip-content"]')).not.toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("dropdown_menu_surface_keeps_the_old_classes_and_leaves_no_live_region", () => {
    render(
      <DropdownMenu open>
        <DropdownMenuTrigger>Actions</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem>One</DropdownMenuItem>
          <span aria-live="polite" role="status" data-testid="injected-live" />
        </DropdownMenuContent>
      </DropdownMenu>,
    );

    const el = content();
    expect(el).not.toBeNull();
    for (const c of ["bg-menu", "border", "shadow-md", "rounded-lg", "p-1", "gap-0.5", "pointer-events-auto"]) {
      expect(el!.classList.contains(c), c).toBe(true);
    }
    expect(screen.getByTestId("injected-live")).not.toHaveAttribute("aria-live");
    expect(screen.getByTestId("injected-live")).not.toHaveAttribute("role", "status");
    expect(document.querySelectorAll('[aria-live], [role="status"]')).toHaveLength(0);
  });

  it("dropdown_menu_nested_overlay_portals_into_the_menu", () => {
    render(
      <DropdownMenu open>
        <DropdownMenuTrigger>Actions</DropdownMenuTrigger>
        <DropdownMenuContent>
          <Select open value="a">
            <SelectTrigger>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="a">Alpha</SelectItem>
            </SelectContent>
          </Select>
        </DropdownMenuContent>
      </DropdownMenu>,
    );

    const select = document.querySelector('[data-slot="select-content"]');
    expect(select).not.toBeNull();
    const root = select!.closest('[data-slot="overlay-root"]');
    expect(root).not.toBeNull();
    expect(root!.closest('[data-slot="dropdown-menu-content"]')).not.toBeNull();
  });
});
