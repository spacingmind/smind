import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { AddProviderMenu } from "@/components/providers/add-provider-menu";

const content = () => document.querySelector('[data-slot="dropdown-menu-content"]') as HTMLElement | null;

describe("AddProviderMenu", () => {
  it("add_provider_menu_entries_open_dialogs", () => {
    const onOpen = vi.fn();
    render(<AddProviderMenu onOpen={onOpen} />);

    // One trigger, not three buttons.
    expect(screen.getAllByRole("button", { name: "Add provider" })).toHaveLength(1);
    const trigger = screen.getByTestId("providers-add-menu");
    expect(trigger).toHaveAttribute("aria-haspopup", "menu");
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(content()).toBeNull();

    // Clicking it opens the menu with exactly the three entries.
    fireEvent.click(trigger);
    expect(content()).not.toBeNull();
    expect(trigger).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("providers-add-account")).toHaveTextContent("Connect an account");
    expect(screen.getByTestId("providers-add-instance")).toHaveTextContent("Add an instance");
    expect(screen.getByTestId("providers-add-recipe")).toHaveTextContent("Add from a recipe");
    expect(document.querySelectorAll('[data-slot="dropdown-menu-item"]')).toHaveLength(3);

    // Each entry closes the menu and fires onOpen with its kind.
    fireEvent.click(screen.getByTestId("providers-add-account"));
    expect(onOpen).toHaveBeenCalledWith("account");
    expect(content()).toBeNull();

    fireEvent.click(trigger);
    fireEvent.click(screen.getByTestId("providers-add-instance"));
    expect(onOpen).toHaveBeenCalledWith("instance");
    expect(content()).toBeNull();

    fireEvent.click(trigger);
    fireEvent.click(screen.getByTestId("providers-add-recipe"));
    expect(onOpen).toHaveBeenCalledWith("recipe");
    expect(onOpen).toHaveBeenCalledTimes(3);
  });
});
