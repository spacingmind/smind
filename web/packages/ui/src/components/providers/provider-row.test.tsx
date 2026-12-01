import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ProviderRow, type ProviderRowData } from "@/components/providers/provider-row";
import { providerSummary, type ProviderSummaryInput } from "@/lib/provider-list-model";

function summary(over: Partial<ProviderSummaryInput> = {}) {
  return providerSummary({
    id: "glm",
    label: "GLM",
    kind: "cli",
    usesCliLogin: true,
    accountsCount: 0,
    modelsCount: 0,
    rpcFailed: false,
    cooldownUntil: null,
    ...over,
  });
}

function dotStatus(id: string): string | null {
  return screen.getByTestId(`provider-list-row-${id}`).querySelector("[data-slot=status-dot]")?.getAttribute("data-status") ?? null;
}

describe("ProviderRow", () => {
  it("provider_row_ready_summary", () => {
    const item: ProviderRowData = {
      id: "claude-native",
      label: "Claude Code",
      kind: "cli",
      summary: summary({
        id: "claude-native",
        label: "Claude Code",
        kind: "cli",
        usesCliLogin: true,
        accountsCount: 2,
        modelsCount: 4,
        test: { ok: true, detail: "ok" },
      }),
    };
    render(<ProviderRow item={item} onSelect={() => {}} />);
    const line = screen.getByTestId("provider-summary-claude-native");
    expect(line).toHaveTextContent("Ready");
    expect(line).toHaveTextContent("CLI login");
    expect(line).toHaveTextContent("2 accounts");
    expect(screen.getByTestId("provider-list-row-claude-native")).toHaveTextContent("Ready");
    expect(dotStatus("claude-native")).toBe("success");
  });

  it("provider_row_not_installed", () => {
    const item: ProviderRowData = {
      id: "claude-native",
      label: "Claude Code",
      kind: "cli",
      summary: summary({ test: { ok: false, detail: "claude executable file not found in $PATH" } }),
    };
    render(<ProviderRow item={item} onSelect={() => {}} />);
    expect(screen.getByTestId("provider-summary-claude-native")).toHaveTextContent("Not installed");
    expect(screen.getByTestId("provider-list-row-claude-native")).toHaveTextContent("Not installed");
    expect(dotStatus("claude-native")).toBe("neutral");
  });

  it("provider_row_not_signed_in", () => {
    const item: ProviderRowData = {
      id: "kimi",
      label: "Kimi",
      kind: "api-key",
      summary: summary({ id: "kimi", label: "Kimi", kind: "api-key", usesCliLogin: false, accountsCount: 0 }),
    };
    render(<ProviderRow item={item} onSelect={() => {}} />);
    expect(screen.getByTestId("provider-summary-kimi")).toHaveTextContent("Not signed in");
    expect(screen.getByTestId("provider-list-row-kimi")).toHaveTextContent("Not signed in");
    expect(dotStatus("kimi")).toBe("neutral");
  });

  it("provider_row_error", () => {
    const item: ProviderRowData = {
      id: "glm",
      label: "GLM",
      kind: "cli",
      summary: summary({ test: { ok: false, detail: "boom" } }),
    };
    render(<ProviderRow item={item} onSelect={() => {}} />);
    expect(screen.getByTestId("provider-summary-glm")).toHaveTextContent("boom");
    expect(screen.getByTestId("provider-list-row-glm")).toHaveTextContent("Error");
    expect(dotStatus("glm")).toBe("danger");
  });

  it("provider_row_cooling_down", () => {
    const now = 1_700_000_000_000;
    const item: ProviderRowData = {
      id: "glm",
      label: "GLM",
      kind: "cli",
      summary: summary({ cooldownUntil: now + 5 * 60_000, now }),
    };
    render(<ProviderRow item={item} onSelect={() => {}} />);
    expect(screen.getByTestId("provider-summary-glm")).toHaveTextContent(/^Cooling down until /);
    expect(screen.getByTestId("provider-list-row-glm")).toHaveTextContent("Cooling down");
    expect(dotStatus("glm")).toBe("warning");
  });

  it("provider_row_recipe_and_instance_tags", () => {
    const item: ProviderRowData = {
      id: "my-instance",
      label: "My instance",
      kind: "cli",
      recipe: "claude-code-proxy",
      unverified: true,
      extendsLabel: "Claude Code",
      summary: summary({ id: "my-instance", label: "My instance" }),
    };
    render(<ProviderRow item={item} onSelect={() => {}} />);
    expect(screen.getByTestId("provider-tag-recipe-my-instance")).toHaveTextContent("recipe");
    expect(screen.getByTestId("provider-tag-unverified-my-instance")).toHaveTextContent("unverified");
    expect(screen.getByTestId("provider-tag-instance-my-instance")).toHaveTextContent("Instance of Claude Code");
    const plain: ProviderRowData = { id: "glm", label: "GLM", kind: "cli", summary: summary() };
    render(<ProviderRow item={plain} onSelect={() => {}} />);
    expect(screen.queryByTestId("provider-tag-recipe-glm")).toBeNull();
    expect(screen.queryByTestId("provider-tag-unverified-glm")).toBeNull();
    expect(screen.queryByTestId("provider-tag-instance-glm")).toBeNull();
  });

  it("provider_row_accessible_name_contains_label_and_state", () => {
    const item: ProviderRowData = {
      id: "claude-native",
      label: "Claude Code",
      kind: "cli",
      summary: summary({
        id: "claude-native",
        label: "Claude Code",
        kind: "cli",
        usesCliLogin: true,
        accountsCount: 2,
        test: { ok: true, detail: "ok" },
      }),
    };
    render(<ProviderRow item={item} onSelect={() => {}} />);
    const button = screen.getByRole("button");
    expect(button).toHaveAccessibleName(/Claude Code/);
    expect(button).toHaveAccessibleName(/CLI login/);
    expect(button).toHaveAccessibleName(/2 accounts/);
    expect(button).toHaveAccessibleName(/Ready/);
  });

  it("provider_row_click_selects_provider", () => {
    const onSelect = vi.fn();
    const item: ProviderRowData = { id: "glm", label: "GLM", kind: "cli", summary: summary() };
    render(<ProviderRow item={item} onSelect={onSelect} />);
    fireEvent.click(screen.getByTestId("provider-list-row-glm"));
    expect(onSelect).toHaveBeenCalledWith("glm");
  });
});
