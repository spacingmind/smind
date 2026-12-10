import { act } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import { describe, expect, it } from "vitest";

import { AppSidebar } from "@/components/app-sidebar";
import { SidebarProvider } from "@/components/ui/sidebar";
import { FakeWsClient } from "@/test/fake-ws-client";
import { revealSpaceActions, revealWorkspaceActions } from "@/test/sidebar-helpers";
import type { Space, Task, Workspace } from "@/lib/types";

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

const SPACE_A: Space = {
  ID: 10,
  WorkspaceID: 1,
  Title: "Space A",
  EnvData: "",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
};

const CREATED_TASK: Task = { ...TASK, ID: 43, Title: "Brand new task" };

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

async function resolveWorkspaceTree(client: FakeWsClient, spaces: Space[] = [], tasks: Task[] = [TASK]): Promise<void> {
  client.nth("workspace.list", 0).resolve([WORKSPACE]);
  await flush();
  client.nth("space.list", 0).resolve(spaces);
  client.nth("task.list", 0).resolve(tasks);
  await flush();
}

async function resolveRefresh(client: FakeWsClient, spaces: Space[], tasks: Task[]): Promise<void> {
  client.nth("workspace.list", 1).resolve([WORKSPACE]);
  await flush();
  await flush();
  client.nth("space.list", 1).resolve(spaces);
  const treeLists = client.calls.filter((c) => c.method === "task.list" && !(c.params as { archived?: boolean }).archived);
  treeLists[1].resolve(tasks);
  await flush();
}

function mount(client: FakeWsClient) {
  render(
    <SidebarProvider>
      <AppSidebar client={client as never} selectedTaskId={null} />
    </SidebarProvider>,
  );
}

describe("AppSidebar new task (1477)", () => {
  it("without space: created task appears in list", async () => {
    const client = new FakeWsClient();
    mount(client);
    await resolveWorkspaceTree(client, [], [TASK]);
    const menu = await revealWorkspaceActions();
    fireEvent.pointerDown(menu, { button: 0, ctrlKey: false });
    await flush();
    fireEvent.click(await screen.findByText("Add task"));
    fireEvent.change(await screen.findByLabelText("Title"), { target: { value: "Brand new task" } });
    fireEvent.click(screen.getByRole("button", { name: "Create task" }));
    const create = await waitFor(() => client.nth("task.create"));
    await act(async () => { create.resolve({ ...CREATED_TASK, SpaceID: null }); });
    await resolveRefresh(client, [], [TASK, CREATED_TASK]);
    expect(await screen.findByText("Brand new task")).toBeInTheDocument();
  });

  it("with space selected: created task appears in list", async () => {
    const client = new FakeWsClient();
    mount(client);
    await resolveWorkspaceTree(client, [SPACE_A], [TASK]);
    const menu = await revealSpaceActions();
    fireEvent.pointerDown(menu, { button: 0, ctrlKey: false });
    await flush();
    fireEvent.click(await screen.findByText("Add task"));
    fireEvent.change(await screen.findByLabelText("Title"), { target: { value: "Brand new task" } });
    fireEvent.click(screen.getByRole("button", { name: "Create task" }));
    const create = await waitFor(() => client.nth("task.create"));
    expect(create.params).toMatchObject({ workspaceId: 1, spaceId: 10 });
    await act(async () => { create.resolve({ ...CREATED_TASK, SpaceID: 10 }); });
    await resolveRefresh(client, [SPACE_A], [TASK, { ...CREATED_TASK, SpaceID: 10 }]);
    expect(await screen.findByText("Brand new task")).toBeInTheDocument();
  });
});