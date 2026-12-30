import { act } from "react";
import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { AppSidebar } from "@/components/app-sidebar";
import { SettingsScreen } from "@/components/settings/settings-screen";
import { SidebarProvider } from "@/components/ui/sidebar";
import { PaletteProvider } from "@/palette/palette-provider";
import { FakeWsClient } from "@/test/fake-ws-client";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import type { CallOptions, EventFunc } from "@/lib/ws-client";

/** A daemon that answers `tools.list` from `on`; with `on` null it is too old to know the method. */
class ToolsClient extends FakeWsClient {
  constructor(public on: string[] | null) {
    super();
  }

  override callStream<T = unknown>(method: string, params?: unknown, onEvent?: EventFunc, options?: CallOptions): Promise<T> {
    if (method === "tools.list" && this.on) {
      const sets = ["goals", "automations", "memory"].map((id) => ({ id, enabled: this.on!.includes(id) }));
      return Promise.resolve({ sets } as T);
    }
    return super.callStream<T>(method, params, onEvent, options);
  }
}

async function renderSidebar(client: ToolsClient): Promise<void> {
  render(
    <PaletteProvider>
      <SidebarProvider>
        <AppSidebar client={client as never} selectedTaskId={null} onSelectTask={() => {}} onOpenGoals={() => {}} />
      </SidebarProvider>
    </PaletteProvider>,
  );
  await act(async () => client.nth("workspace.list").resolve([{ ID: 1, Path: "/ws", Title: "ws", vcs: "git" }]));
  await act(async () => {
    client.nth("space.list").resolve([]);
    client.nth("task.list").resolve([]);
  });
}

describe("entries of a tool set that is off", () => {
  it("leaves the sidebar row out, and shows it as soon as its set is turned on", async () => {
    const client = new ToolsClient(["automations"]);
    await renderSidebar(client);
    // One set on: its row shows once the answer is in, so the other's absence means something.
    expect(await screen.findByTestId("sidebar-quick-automations")).toBeInTheDocument();
    expect(screen.queryByTestId("sidebar-quick-goals")).toBeNull();

    client.on = ["automations", "goals"];
    act(() => client.pushNotification("config.updated", { key: "tools.goals" }));
    expect(await screen.findByTestId("sidebar-quick-goals")).toBeInTheDocument();
  });

  it("re-reads the sets when the person comes back to the window", async () => {
    const client = new ToolsClient(["automations"]);
    await renderSidebar(client);
    expect(await screen.findByTestId("sidebar-quick-automations")).toBeInTheDocument();

    client.on = ["automations", "goals"]; // `smind tools enable goals` in a terminal
    act(() => void document.dispatchEvent(new Event("visibilitychange", { bubbles: true })));
    expect(await screen.findByTestId("sidebar-quick-goals")).toBeInTheDocument();
  });

  it("shows everything on a daemon without tools.list", async () => {
    await renderSidebar(new ToolsClient(null));
    expect(await screen.findByTestId("sidebar-quick-goals")).toBeInTheDocument();
    expect(screen.getByTestId("sidebar-quick-automations")).toBeInTheDocument();
  });

  it("leaves a settings section out of the list", async () => {
    render(<SettingsScreen client={new ToolsClient(["memory"]) as never} onNavigateBack={() => {}} />);
    expect(await screen.findByTestId("settings-nav-memory")).toBeInTheDocument();
    expect(screen.getByTestId("settings-nav-tools")).toBeInTheDocument();
    expect(screen.queryByTestId("settings-nav-automations")).toBeNull();
  });

  it("still opens an off section from a direct link", async () => {
    render(<SettingsScreen client={new ToolsClient([]) as never} onNavigateBack={() => {}} initialSectionId="memory" />);
    expect(await screen.findByTestId("settings-page-title")).toHaveTextContent("Memory");
    expect(screen.getByTestId("settings-nav-memory")).toHaveAttribute("aria-current", "true");
  });
});
