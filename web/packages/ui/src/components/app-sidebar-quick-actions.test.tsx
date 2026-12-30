import { act, fireEvent, screen } from "@testing-library/react";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import { describe, expect, it, vi } from "vitest";

import { AppSidebar } from "@/components/app-sidebar";
import { PaletteProvider, usePalette } from "@/palette/palette-provider";
import { SidebarProvider } from "@/components/ui/sidebar";
import { FakeWsClient } from "@/test/fake-ws-client";
import type { Task, Workspace } from "@/lib/types";

const WORKSPACE: Workspace = { vcs: "git",
  ID: 1,
  Path: "/tmp/ws",
  Title: "My Workspace",
  RoutingPolicy: "",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
};

const TASK: Task = { inPlace: false,
  ID: 42,
  WorkspaceID: 1,
  SpaceID: null,
  Title: "Fix the bug",
  Status: "active",
  WorktreePath: null,
  Branch: "fix-bug",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
  ArchivedAt: null,
};

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

async function resolveWorkspaceTree(
  client: FakeWsClient,
  workspace: Workspace,
  tasks: Task[] = [TASK],
): Promise<void> {
  client.nth("workspace.list", 0).resolve([workspace]);
  await flush();
  client.nth("space.list", 0).resolve([]);
  client.nth("task.list", 0).resolve(tasks);
  await flush();
}

/** Displays the palette context's open flag, so a test can see the sidebar opened it. */
function PaletteOpenProbe() {
  const { open } = usePalette();
  return <span data-testid="palette-open">{String(open)}</span>;
}

function mount(client: FakeWsClient, onOpenSettings = vi.fn(), paletteProbe = false, onOpenAutomations = vi.fn()) {
  return render(
    <PaletteProvider>
      <SidebarProvider>
        <AppSidebar
          client={client as never}
          selectedTaskId={null}
          onSelectTask={vi.fn()}
          onOpenSettings={onOpenSettings}
          onOpenAutomations={onOpenAutomations}
        />
        {paletteProbe && <PaletteOpenProbe />}
      </SidebarProvider>
    </PaletteProvider>,
  );
}

describe("AppSidebar quick actions", () => {
  it("New workspace opens the Add project dialog", async () => {
    const client = new FakeWsClient();
    const onOpenSettings = vi.fn();
    const onOpenAutomations = vi.fn();
    mount(client, onOpenSettings, false, onOpenAutomations);
    await resolveWorkspaceTree(client, WORKSPACE);

    expect(screen.queryByTestId("sidebar-quick-new-task")).toBeNull();
    fireEvent.click(screen.getByTestId("sidebar-quick-new-workspace"));
    expect(await screen.findByLabelText("Path")).toBeInTheDocument();

    fireEvent.click(await screen.findByTestId("sidebar-quick-automations"));
    expect(onOpenAutomations).toHaveBeenCalledTimes(1);
    expect(onOpenSettings).not.toHaveBeenCalled();
  });

  it("quick actions are absent with no workspaces", async () => {
    const client = new FakeWsClient();
    mount(client);
    client.nth("workspace.list", 0).resolve([]);
    await flush();

    expect(screen.queryByTestId("sidebar-quick-actions")).toBeNull();
  });

  it("tree header reads Task list", async () => {
    const client = new FakeWsClient();
    mount(client);
    await resolveWorkspaceTree(client, WORKSPACE);

    expect(screen.getByText("Task list")).toBeInTheDocument();
    expect(screen.queryByText("Workspaces")).toBeNull();
  });
});
