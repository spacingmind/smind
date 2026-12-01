import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ProviderList } from "@/components/providers/provider-list";
import type { ProviderRowData } from "@/components/providers/provider-row";
import { PROVIDER_SEARCH_THRESHOLD, providerSummary, type ProviderSummaryInput } from "@/lib/provider-list-model";

function row(id: string, label: string, input: Partial<ProviderSummaryInput> = {}, extra: Partial<ProviderRowData> = {}): ProviderRowData {
  const kind = extra.kind ?? "cli";
  return {
    id,
    label,
    kind,
    ...extra,
    summary: providerSummary({
      id,
      label,
      kind,
      usesCliLogin: false,
      accountsCount: 0,
      modelsCount: 0,
      rpcFailed: false,
      cooldownUntil: null,
      ...input,
    }),
  };
}

/** n ready CLI rows, so the list crosses the search threshold at n > PROVIDER_SEARCH_THRESHOLD. */
function many(n: number): ProviderRowData[] {
  return Array.from({ length: n }, (_, i) => row(`agent-${i + 1}`, `Agent ${i + 1}`, { usesCliLogin: true, test: { ok: true, detail: "ok" } }));
}

function follows(before: HTMLElement, after: HTMLElement): boolean {
  return (before.compareDocumentPosition(after) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0;
}

describe("ProviderList", () => {
  it("provider_list_groups_with_counts", () => {
    const rows = [
      row("glm", "GLM", { usesCliLogin: true, test: { ok: true, detail: "ok" } }),
      row("claude-native", "Claude Code", { usesCliLogin: true, test: { ok: true, detail: "ok" } }),
      row("kimi", "Kimi", { kind: "api-key", usesCliLogin: false, accountsCount: 0 }),
      row("opencode", "OpenCode", { test: { ok: false, detail: "boom" } }),
    ];
    const onSelect = vi.fn();
    render(<ProviderList rows={rows} query="" onQueryChange={() => {}} onSelect={onSelect} />);
    expect(screen.getByTestId("provider-list")).toHaveAttribute("aria-label", "Providers");
    expect(screen.getByTestId("provider-group-attention")).toHaveTextContent("Needs attention (1)");
    expect(screen.getByTestId("provider-group-ready")).toHaveTextContent("Ready (2)");
    expect(screen.getByTestId("provider-group-setup")).toHaveTextContent("Not set up (1)");
    expect(follows(screen.getByTestId("provider-group-attention"), screen.getByTestId("provider-group-ready"))).toBe(true);
    expect(follows(screen.getByTestId("provider-group-ready"), screen.getByTestId("provider-group-setup"))).toBe(true);
    for (const id of ["glm", "claude-native", "kimi", "opencode"]) {
      expect(screen.getByTestId(`provider-list-row-${id}`)).toBeInTheDocument();
    }
    fireEvent.click(screen.getByTestId("provider-list-row-kimi"));
    expect(onSelect).toHaveBeenCalledWith("kimi");

    // Empty groups are hidden: with only ready rows there is no Needs attention / Not set up header.
    cleanup();
    render(<ProviderList rows={many(2)} query="" onQueryChange={() => {}} onSelect={() => {}} />);
    expect(screen.getByTestId("provider-group-ready")).toHaveTextContent("Ready (2)");
    expect(screen.queryByTestId("provider-group-attention")).toBeNull();
    expect(screen.queryByTestId("provider-group-setup")).toBeNull();
  });

  it("provider_list_search_no_match_and_clear", () => {
    const rows = many(9);
    const onQueryChange = vi.fn();
    const view = render(<ProviderList rows={rows} query="" onQueryChange={onQueryChange} onSelect={() => {}} />);
    fireEvent.change(screen.getByTestId("providers-search"), { target: { value: "zzz" } });
    expect(onQueryChange).toHaveBeenCalledWith("zzz");
    view.rerender(<ProviderList rows={rows} query="zzz" onQueryChange={onQueryChange} onSelect={() => {}} />);
    expect(screen.getByText("No providers match.")).toBeInTheDocument();
    expect(screen.queryByTestId("provider-group-ready")).toBeNull();
    expect(screen.queryByTestId("provider-list-row-agent-1")).toBeNull();
    // The search row stays in the layout so the page does not jump.
    expect(screen.getByTestId("providers-search")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("providers-search-clear"));
    expect(onQueryChange).toHaveBeenCalledWith("");
  });

  it("provider_list_search_hidden_at_or_below_eight_providers", () => {
    const view = render(<ProviderList rows={many(PROVIDER_SEARCH_THRESHOLD)} query="" onQueryChange={() => {}} onSelect={() => {}} />);
    expect(screen.queryByTestId("providers-search")).toBeNull();
    expect(screen.getByTestId("provider-list-row-agent-1")).toBeInTheDocument();
    view.rerender(<ProviderList rows={many(PROVIDER_SEARCH_THRESHOLD + 1)} query="" onQueryChange={() => {}} onSelect={() => {}} />);
    expect(screen.getByTestId("providers-search")).toHaveAttribute("aria-label", "Search providers");
  });

  it("provider_list_search_filters_by_id_label_and_recipe", () => {
    const rows = [
      ...many(8),
      row("glm", "GLM", { usesCliLogin: true, test: { ok: true, detail: "ok" } }),
      row("my-instance", "My instance", { test: { ok: true, detail: "ok" } }, { recipe: "claude-code-proxy" }),
    ];
    const view = render(<ProviderList rows={rows} query="" onQueryChange={() => {}} onSelect={() => {}} />);
    view.rerender(<ProviderList rows={rows} query="glm" onQueryChange={() => {}} onSelect={() => {}} />);
    expect(screen.getByTestId("provider-list-row-glm")).toBeInTheDocument();
    expect(screen.queryByTestId("provider-list-row-agent-1")).toBeNull();
    view.rerender(<ProviderList rows={rows} query="proxy" onQueryChange={() => {}} onSelect={() => {}} />);
    expect(screen.getByTestId("provider-list-row-my-instance")).toBeInTheDocument();
    expect(screen.queryByTestId("provider-list-row-glm")).toBeNull();
    view.rerender(<ProviderList rows={rows} query="instance" onQueryChange={() => {}} onSelect={() => {}} />);
    expect(screen.getByTestId("provider-list-row-my-instance")).toBeInTheDocument();
  });
});
