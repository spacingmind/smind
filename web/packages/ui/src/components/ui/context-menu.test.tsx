import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuSub,
  ContextMenuSubContent,
  ContextMenuSubTrigger,
  ContextMenuTrigger,
} from "@/components/ui/context-menu";

const content = () => document.querySelector('[data-slot="context-menu-content"]') as HTMLElement | null;

describe("context-menu on Astryx", () => {
  it("context_menu_opens_on_right_click_without_wrapper_div_and_runs_items", () => {
    const onRun = vi.fn();
    render(
      <div data-testid="row-parent">
        <ContextMenu>
          <ContextMenuTrigger asChild>
            <button type="button" data-testid="row-trigger">
              Row
            </button>
          </ContextMenuTrigger>
          <ContextMenuContent data-testid="ctx-menu">
            <ContextMenuItem data-testid="ctx-run" onSelect={onRun}>
              Run
            </ContextMenuItem>
            <ContextMenuSeparator />
            <ContextMenuItem disabled data-testid="ctx-disabled">
              Disabled
            </ContextMenuItem>
          </ContextMenuContent>
        </ContextMenu>
      </div>,
    );

    const parent = screen.getByTestId("row-parent");
    const trigger = screen.getByTestId("row-trigger");
    // No extra wrapper div inserted between row-parent and row-trigger.
    expect(trigger.parentElement).toBe(parent);
    expect(content()).toBeNull();

    // Right-click opens the menu and runs the chosen item.
    fireEvent.contextMenu(trigger, { clientX: 40, clientY: 60 });
    expect(screen.getByTestId("ctx-menu")).toBeInTheDocument();
    expect(screen.getByTestId("ctx-disabled")).toHaveAttribute("data-disabled");
    fireEvent.click(screen.getByTestId("ctx-run"));
    expect(onRun).toHaveBeenCalledTimes(1);
    expect(content()).toBeNull();

    // Shift+F10 opens from keyboard.
    trigger.focus();
    fireEvent.keyDown(trigger, { key: "F10", shiftKey: true });
    expect(screen.getByTestId("ctx-menu")).toBeInTheDocument();
  });

  it("context_menu_supports_submenus_escape_and_on_close_auto_focus", () => {
    const onSub = vi.fn();
    const onCloseAutoFocus = vi.fn((e: Event) => {
      e.preventDefault();
    });

    render(
      <ContextMenu>
        <ContextMenuTrigger asChild>
          <button type="button" data-testid="ctx-trigger">
            Tab
          </button>
        </ContextMenuTrigger>
        <ContextMenuContent onCloseAutoFocus={onCloseAutoFocus}>
          <ContextMenuItem data-testid="ctx-rename" onSelect={() => {}}>
            Rename
          </ContextMenuItem>
          <ContextMenuSub>
            <ContextMenuSubTrigger data-testid="ctx-sub-trigger">Split</ContextMenuSubTrigger>
            <ContextMenuSubContent>
              <ContextMenuItem data-testid="ctx-sub-left" onSelect={onSub}>
                Left
              </ContextMenuItem>
            </ContextMenuSubContent>
          </ContextMenuSub>
        </ContextMenuContent>
      </ContextMenu>,
    );

    const trigger = screen.getByTestId("ctx-trigger");
    fireEvent.contextMenu(trigger);

    // Submenu opens on ArrowRight and runs its item.
    const subTrigger = screen.getByTestId("ctx-sub-trigger");
    subTrigger.focus();
    fireEvent.keyDown(subTrigger, { key: "ArrowRight" });
    expect(screen.getByTestId("ctx-sub-left")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("ctx-sub-left"));
    expect(onSub).toHaveBeenCalledTimes(1);
    expect(content()).toBeNull();
    expect(onCloseAutoFocus).toHaveBeenCalled();
    // Because onCloseAutoFocus called preventDefault(), focus must NOT be restored to the trigger.
    expect(document.activeElement).not.toBe(trigger);

    // Reopen and close with Escape.
    fireEvent.contextMenu(trigger);
    expect(content()).not.toBeNull();
    fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" });
    expect(content()).toBeNull();
    expect(document.activeElement).not.toBe(trigger);
  });

  it("context_menu_surface_keeps_the_old_classes_and_leaves_no_live_region", () => {
    render(
      <ContextMenu>
        <ContextMenuTrigger asChild>
          <button type="button" data-testid="ctx-trigger">
            Row
          </button>
        </ContextMenuTrigger>
        <ContextMenuContent>
          <ContextMenuItem>Copy</ContextMenuItem>
          <span aria-live="polite" role="status" data-testid="injected-live" />
        </ContextMenuContent>
      </ContextMenu>,
    );

    fireEvent.contextMenu(screen.getByTestId("ctx-trigger"));
    const el = content();
    expect(el).not.toBeNull();
    for (const c of ["bg-menu", "border", "shadow-md", "rounded-lg", "p-1", "gap-0.5", "pointer-events-auto"]) {
      expect(el!.classList.contains(c), c).toBe(true);
    }
    expect(screen.getByTestId("injected-live")).not.toHaveAttribute("aria-live");
    expect(screen.getByTestId("injected-live")).not.toHaveAttribute("role", "status");
    expect(document.querySelectorAll('[aria-live], [role="status"]')).toHaveLength(0);
  });
});
