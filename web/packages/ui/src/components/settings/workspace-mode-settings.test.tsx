import { screen, waitFor, fireEvent, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { listSettingsSections } from "@/components/settings/settings-registry";
import "@/components/settings/workspace-mode-section";
import { browserDaemon } from "@/test/browser-test-client";
import { renderWithDaemon } from "@/test/render-with-daemon";
import type { WorkspaceModeView } from "@/lib/types";

const PRESETS: WorkspaceModeView["presets"] = [
  { name: "solo", title: "Solo", description: "One lead seat works toward your goal.", mode: "supervised" },
  { name: "team", title: "Team", description: "You are the supervisor.", mode: "supervised" },
  { name: "managed", title: "Managed", description: "A standing Supervisor plans and merges by rule.", mode: "steward" },
];

function renderSection(handler: (method: string, params: unknown) => unknown) {
  const d = browserDaemon(handler);
  const base = d.client.call.bind(d.client);
  (d.client as any).call = async (method: string, params?: unknown) => {
    if (method.startsWith("workspace.mode.")) {
      d.calls.push({ method, params });
      return handler(method, params);
    }
    return base(method, params);
  };
  const section = listSettingsSections().find((s) => s.id === "workspace-mode");
  if (!section) throw new Error("workspace-mode section did not register");
  renderWithDaemon(<>{section.render({ client: d.client as never, events: null })}</>, d);
  return d;
}

describe("workspace mode settings", () => {
  it("registers in Safety & usage", () => {
    const s = listSettingsSections().find((x) => x.id === "workspace-mode");
    expect(s?.label).toBe("Workspace mode");
    expect(s?.groupLabel).toBe("Safety & usage");
  });

  it("shows the presets with their descriptions, switches the mode and applies a preset", async () => {
    let view: WorkspaceModeView = { workspaceId: 1, mode: "supervised", preset: "", mergeRule: "human", presets: PRESETS, decisions: [] };
    const d = renderSection((method, params: any) => {
      if (method === "workspace.mode.set") view = { ...view, mode: params.mode };
      if (method === "workspace.mode.applyPreset") {
        const p = PRESETS.find((x) => x.name === params.preset)!;
        view = { ...view, preset: p.name, mode: p.mode, applied: { missing: ["a supervisor profile"] } };
      }
      return view;
    });
    await waitFor(() => expect(screen.getByTestId("workspace-mode-preset-managed")).toBeInTheDocument());
    expect(screen.getByText("A standing Supervisor plans and merges by rule.")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("workspace-mode-steward"));
    await waitFor(() => expect(d.calls.some((c) => c.method === "workspace.mode.set" && (c.params as any).mode === "steward")).toBe(true));
    fireEvent.click(screen.getByTestId("workspace-mode-preset-team"));
    await waitFor(() => expect(d.calls.some((c) => c.method === "workspace.mode.applyPreset" && (c.params as any).preset === "team")).toBe(true));
    await waitFor(() => expect(screen.getByTestId("workspace-mode-note")).toHaveTextContent("a supervisor profile"));
  });

  it("groups a lone Steward decision under a section heading", async () => {
    const view: WorkspaceModeView = {
      workspaceId: 1, mode: "steward", preset: "", mergeRule: "human", presets: PRESETS,
      decisions: [{ requestId: "q1", taskId: 3, at: "2026-12-07T09:00:00Z", decision: "allow", tool: "Bash", target: "go test ./...", reason: "inside the worktree", overridden: false }],
    };
    renderSection(() => view);
    await waitFor(() => expect(screen.getByTestId("workspace-mode-decisions")).toBeInTheDocument());
    const group = screen.getByTestId("workspace-mode-decisions");
    expect(within(group).getByRole("heading", { name: "Recent Steward decisions" })).toBeInTheDocument();
    expect(within(group).getByText("Allowed: go test ./...")).toBeInTheDocument();
  });

  it("lists Steward decisions in Steward Mode and overrides one", async () => {
    let view: WorkspaceModeView = {
      workspaceId: 1, mode: "steward", preset: "", mergeRule: "human", presets: PRESETS,
      decisions: [{ requestId: "q1", taskId: 3, at: "2026-12-07T09:00:00Z", decision: "allow", tool: "Bash", target: "go test ./...", reason: "inside the worktree", overridden: false }],
    };
    const d = renderSection((method) => {
      if (method === "workspace.mode.override") view = { ...view, decisions: [{ ...view.decisions[0], overridden: true }] };
      return view;
    });
    await waitFor(() => expect(screen.getByTestId("workspace-mode-override-q1")).toBeInTheDocument());
    expect(screen.getByText("Allowed: go test ./...")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("workspace-mode-override-q1"));
    await waitFor(() => expect(d.calls.some((c) => c.method === "workspace.mode.override" && (c.params as any).requestId === "q1")).toBe(true));
    await waitFor(() => expect(screen.queryByTestId("workspace-mode-override-q1")).not.toBeInTheDocument());
  });
});
