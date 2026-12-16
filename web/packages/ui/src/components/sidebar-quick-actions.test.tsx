import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { SidebarQuickActions } from "@/components/sidebar-quick-actions";

function renderQuickActions(
  props: Partial<{ onNewWorkspace: () => void; onSearch: () => void; onAutomations: () => void; searchShortcut?: string | null }> = {},
) {
  return render(
    <SidebarQuickActions onNewWorkspace={() => {}} onSearch={() => {}} onAutomations={() => {}} {...props} />,
  );
}

describe("SidebarQuickActions", () => {
  it("renders New workspace, Search and Automations", () => {
    renderQuickActions();
    expect(screen.getByRole("button", { name: "New workspace" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Search" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Automations" })).toBeInTheDocument();
  });

  it("rows grow to a 36px hit area below sm (B-07; structural, jsdom has no layout)", () => {
    renderQuickActions();
    for (const id of ["sidebar-quick-new-workspace", "sidebar-quick-search", "sidebar-quick-automations"]) {
      expect(screen.getByTestId(id).className).toContain("max-sm:min-h-9");
    }
  });

  it("shows Goals only when it has a handler (#1575)", () => {
    const { unmount } = renderQuickActions();
    expect(screen.queryByRole("button", { name: "Goals" })).toBeNull();
    unmount();
    const onGoals = vi.fn();
    render(<SidebarQuickActions onNewWorkspace={() => {}} onSearch={() => {}} onAutomations={() => {}} onGoals={onGoals} />);
    fireEvent.click(screen.getByRole("button", { name: "Goals" }));
    expect(onGoals).toHaveBeenCalledTimes(1);
  });

  it("Search shows the palette shortcut", () => {
    renderQuickActions({ searchShortcut: "⌘K" });
    expect(screen.getByText("⌘K")).toBeInTheDocument();

    const { container } = renderQuickActions();
    expect(container.querySelector("kbd")).toBeNull();
  });

  it("rows call their handlers", () => {
    const onNewWorkspace = vi.fn();
    const onSearch = vi.fn();
    const onAutomations = vi.fn();
    renderQuickActions({ onNewWorkspace, onSearch, onAutomations });
    fireEvent.click(screen.getByRole("button", { name: "New workspace" }));
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    fireEvent.click(screen.getByRole("button", { name: "Automations" }));
    expect(onNewWorkspace).toHaveBeenCalledTimes(1);
    expect(onSearch).toHaveBeenCalledTimes(1);
    expect(onAutomations).toHaveBeenCalledTimes(1);
  });
});
