import { screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { listSettingsSections } from "@/components/settings/settings-registry";
import "@/components/settings/workspace-agent-context-section";
import { browserDaemon } from "@/test/browser-test-client";
import { renderWithDaemon } from "@/test/render-with-daemon";
import type { WorkspaceAgentContext, WorkspaceAgentContextView } from "@/lib/types";

const DEFAULTS: WorkspaceAgentContext = { snapshot: false, git: true, tree: true, commands: true, byteCap: 1536, notes: "" };

function view(context: WorkspaceAgentContext, preview: string): WorkspaceAgentContextView {
  return { workspaceId: 1, context, preview, snapshot: "", maxNotesBytes: 4096, minByteCap: 256, maxByteCap: 8192, previewDir: "/work" };
}

function previewFor(c: WorkspaceAgentContext): string {
  let s = c.snapshot ? "[Workspace snapshot taken when this chat started]\nBranch: main\n[End of workspace snapshot]\n" : "";
  if (c.notes) s += `[Workspace notes from the Human]\n${c.notes}\n[End of workspace notes]\n`;
  return s;
}

function renderSection(handler: (method: string, params: any) => unknown) {
  const d = browserDaemon(handler);
  const base = d.client.call.bind(d.client);
  (d.client as any).call = async (method: string, params?: unknown) => {
    if (method.startsWith("workspace.agentContext.")) {
      d.calls.push({ method, params });
      return handler(method, params);
    }
    return base(method, params);
  };
  const section = listSettingsSections().find((s) => s.id === "workspace-agent-context");
  if (!section) throw new Error("workspace-agent-context section did not register");
  renderWithDaemon(<>{section.render({ client: d.client as never, events: null })}</>, d);
  return d;
}

describe("workspace agent context settings", () => {
  it("registers in Agents", () => {
    const s = listSettingsSections().find((x) => x.id === "workspace-agent-context");
    expect(s?.label).toBe("Agent context");
    expect(s?.groupLabel).toBe("Agents");
  });

  it("shows the daemon's preview, previews a draft and saves notes", async () => {
    let stored = DEFAULTS;
    const d = renderSection((method, params) => {
      if (method === "workspace.agentContext.get") {
        const c = params.draft ?? stored;
        return view(c, previewFor(c));
      }
      if (method === "workspace.agentContext.set") {
        stored = params.context;
        return view(stored, previewFor(stored));
      }
      return undefined;
    });
    await waitFor(() => expect(screen.getByTestId("agent-context-preview-empty")).toBeInTheDocument());

    fireEvent.click(screen.getByTestId("agent-context-snapshot-switch"));
    fireEvent.change(screen.getByTestId("agent-context-notes"), { target: { value: "Run task test before you finish." } });
    await waitFor(() => expect(screen.getByTestId("agent-context-preview")).toHaveTextContent("Run task test before you finish."));
    expect(screen.getByTestId("agent-context-preview")).toHaveTextContent("Workspace snapshot taken when this chat started");
    expect(d.calls.some((c) => c.method === "workspace.agentContext.get" && (c.params as any).draft?.snapshot === true)).toBe(true);
    expect(d.calls.some((c) => c.method === "workspace.agentContext.set")).toBe(false);

    fireEvent.click(screen.getByTestId("agent-context-save"));
    await waitFor(() => expect(stored.notes).toBe("Run task test before you finish."));
    expect(stored.snapshot).toBe(true);
  });

  it("blocks saving notes over the cap and shows a save error", async () => {
    const d = renderSection((method) => {
      if (method === "workspace.agentContext.set") throw new Error("only the Human can change agent notes");
      return view(DEFAULTS, "");
    });
    await waitFor(() => expect(screen.getByTestId("agent-context-notes")).toBeInTheDocument());

    fireEvent.change(screen.getByTestId("agent-context-notes"), { target: { value: "x".repeat(4097) } });
    expect(screen.getByTestId("agent-context-notes-over")).toHaveTextContent("4097 bytes");
    expect(screen.getByTestId("agent-context-save")).toBeDisabled();

    fireEvent.change(screen.getByTestId("agent-context-notes"), { target: { value: "short" } });
    fireEvent.click(screen.getByTestId("agent-context-save"));
    await waitFor(() => expect(screen.getByTestId("agent-context-save-error")).toHaveTextContent("only the Human"));
    expect(d.calls.some((c) => c.method === "workspace.agentContext.set")).toBe(true);
  });
});
