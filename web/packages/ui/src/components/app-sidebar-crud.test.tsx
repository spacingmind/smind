import { act } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import { afterEach, describe, expect, it, vi } from "vitest";

import { AppSidebar } from "@/components/app-sidebar";
import { requestNewWorkspace } from "@/lib/app-events";
import { SidebarProvider } from "@/components/ui/sidebar";
import { clearToasts, Toaster } from "@/components/ui/toast";
import { FakeWsClient } from "@/test/fake-ws-client";
import { revealSpaceActions, revealTaskActions, revealWorkspaceActions } from "@/test/sidebar-helpers";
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

const CREATED_TASK: Task = {
  ...TASK,
  ID: 43,
  Title: "Brand new task",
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
  spaces: Space[] = [],
  tasks: Task[] = [TASK],
): Promise<void> {
  client.nth("workspace.list", 0).resolve([workspace]);
  await flush();
  client.nth("space.list", 0).resolve(spaces);
  client.nth("task.list", 0).resolve(tasks);
  await flush();
}

/** Resolves the refresh fetch's workspace.list (index 1) with a workspace+tree, then its per-workspace list calls (index 1 each). */
async function resolveRefresh(client: FakeWsClient, workspace: Workspace, spaces: Space[], tasks: Task[]): Promise<void> {
  client.nth("workspace.list", 1).resolve([workspace]);
  await flush();
  await flush();
  client.nth("space.list", 1).resolve(spaces);
  // The tree's re-read: the first active-task list after the initial one (not the Archived view's `archived: true` read).
  const treeLists = client.calls.filter((c) => c.method === "task.list" && !(c.params as { archived?: boolean }).archived);
  treeLists[1].resolve(tasks);
  await flush();
}

function mount(client: FakeWsClient, onSelectTask = vi.fn()) {
  render(
    <SidebarProvider>
      <AppSidebar client={client as never} selectedTaskId={null} onSelectTask={onSelectTask} />
    </SidebarProvider>,
  );
  return onSelectTask;
}

const CHILD: Task = {
  ...TASK,
  ID: 43,
  ParentTaskID: 42,
  Title: "Sub task",
};

async function openTaskMenu(title: string): Promise<void> {
  const menu = await revealTaskActions(title);
  fireEvent.pointerDown(menu, { button: 0, ctrlKey: false });
  await flush();
}

describe("AppSidebar tree actions (PR-H11)", () => {
  afterEach(() => {
    clearToasts();
  });

  it("parent task menu offers archive finished and stop all in tree", async () => {
    const client = new FakeWsClient();
    render(
      <SidebarProvider>
        <AppSidebar
          client={client as never}
          selectedTaskId={null}
          onSelectTask={vi.fn()}
          runStatus={new Map([[42, "running" as const], [43, "done" as const]])}
        />
      </SidebarProvider>,
    );
    await resolveWorkspaceTree(client, WORKSPACE, [], [TASK, CHILD]);

    await openTaskMenu("Fix the bug");
    expect(screen.getByTestId("sidebar-task-archive-finished-action")).toBeInTheDocument();
    expect(screen.getByTestId("sidebar-task-stop-tree-action")).toBeInTheDocument();
    fireEvent.pointerDown(document.body, { button: 0, ctrlKey: false });
  });

  it("a task without descendants offers neither archive finished nor a stop beyond its own run", async () => {
    const client = new FakeWsClient();
    render(
      <SidebarProvider>
        <AppSidebar client={client as never} selectedTaskId={null} onSelectTask={vi.fn()} />
      </SidebarProvider>,
    );
    await resolveWorkspaceTree(client, WORKSPACE);

    await openTaskMenu("Fix the bug");
    // The rule: no descendants -> neither entry, regardless of run state.
    expect(screen.queryByTestId("sidebar-task-archive-finished-action")).toBeNull();
    expect(screen.queryByTestId("sidebar-task-stop-tree-action")).toBeNull();
    expect(screen.getByTestId("sidebar-task-archive-action")).toBeInTheDocument();
    fireEvent.pointerDown(document.body, { button: 0, ctrlKey: false });
  });

  it("stop entry is disabled with its reason when nothing runs", async () => {
    const client = new FakeWsClient();
    render(
      <SidebarProvider>
        <AppSidebar
          client={client as never}
          selectedTaskId={null}
          onSelectTask={vi.fn()}
          runStatus={new Map([[43, "done" as const]])}
        />
      </SidebarProvider>,
    );
    await resolveWorkspaceTree(client, WORKSPACE, [], [TASK, CHILD]);

    await openTaskMenu("Fix the bug");
    const stop = screen.getByTestId("sidebar-task-stop-tree-action");
    expect(stop).toHaveAttribute("aria-disabled", "true");
    expect(stop).toHaveTextContent("No running tasks in this tree");
    fireEvent.pointerDown(document.body, { button: 0, ctrlKey: false });
  });

  it("archive finished entry is disabled with its reason when nothing is finished", async () => {
    const client = new FakeWsClient();
    render(
      <SidebarProvider>
        <AppSidebar
          client={client as never}
          selectedTaskId={null}
          onSelectTask={vi.fn()}
          runStatus={new Map([[43, "running" as const]])}
        />
      </SidebarProvider>,
    );
    await resolveWorkspaceTree(client, WORKSPACE, [], [TASK, CHILD]);

    await openTaskMenu("Fix the bug");
    const archive = screen.getByTestId("sidebar-task-archive-finished-action");
    expect(archive).toHaveAttribute("aria-disabled", "true");
    expect(archive).toHaveTextContent("No finished sub-tasks");
    fireEvent.pointerDown(document.body, { button: 0, ctrlKey: false });
  });

  it("choosing an entry opens its dialog", async () => {
    const client = new FakeWsClient();
    render(
      <SidebarProvider>
        <AppSidebar
          client={client as never}
          selectedTaskId={null}
          onSelectTask={vi.fn()}
          runStatus={new Map([[42, "running" as const], [43, "done" as const]])}
        />
      </SidebarProvider>,
    );
    await resolveWorkspaceTree(client, WORKSPACE, [], [TASK, CHILD]);

    await openTaskMenu("Fix the bug");
    fireEvent.click(screen.getByTestId("sidebar-task-stop-tree-action"));
    // The dialog opens once its dry run has landed (no resize while animating in).
    const stopDry = await waitFor(() => client.nth("task.stopTree", 0));
    await act(async () => {
      stopDry.resolve({ dryRun: true, runs: [{ id: 42, title: "Fix the bug", runId: "r1" }], queuedPrompts: 0, stopped: [], failed: [], queuedCancelled: 0 });
    });
    expect(await screen.findByRole("heading", { name: /Stop \d+ running task/ })).toBeInTheDocument();

    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await flush();
    await openTaskMenu("Fix the bug");
    fireEvent.click(screen.getByTestId("sidebar-task-archive-finished-action"));
    const archiveDry = await waitFor(() => client.nth("task.archiveFinished", 0));
    await act(async () => {
      archiveDry.resolve({ dryRun: true, eligible: [{ id: 43, title: "Child" }], archived: [], skipped: [], failed: [], remaining: 0 });
    });
    expect(await screen.findByRole("heading", { name: /Archive \d+ finished sub-task/ })).toBeInTheDocument();
  });
});

describe("AppSidebar CRUD", () => {
  afterEach(() => {
    clearToasts();
  });


  it("renders the first-run guide with a New workspace button when there are no workspaces", async () => {
    const client = new FakeWsClient();
    mount(client);

    client.nth("workspace.list").resolve([]);
    await flush();

    expect(await screen.findByText("Projects")).toBeInTheDocument();
    expect(screen.getByText("Tasks")).toBeInTheDocument();
    expect(screen.getByText("No tasks yet")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "New workspace" })).toBeInTheDocument();
  });

  it("empty sidebar shows Projects and Tasks sections", async () => {
    const client = new FakeWsClient();
    mount(client);
    client.nth("workspace.list").resolve([]);
    await flush();

    expect(await screen.findByText("Projects")).toBeInTheDocument();
    expect(screen.getByText("Tasks")).toBeInTheDocument();
    expect(screen.getByText("No projects yet")).toBeInTheDocument();
    expect(screen.getByText("No tasks yet")).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("sidebar-empty-new-workspace-button"));
    expect(await screen.findByRole("button", { name: "Add project" })).toBeInTheDocument();
  });

  it("new workspace event opens the create workspace dialog", async () => {
    const client = new FakeWsClient();
    mount(client);
    client.nth("workspace.list").resolve([]);
    await flush();

    act(() => requestNewWorkspace());

    expect(await screen.findByRole("button", { name: "Add project" })).toBeInTheDocument();
  });

  it("create-workspace dialog requires a path and shows a hint, without calling the RPC", async () => {
    const client = new FakeWsClient();
    mount(client);
    client.nth("workspace.list").resolve([]);
    await flush();

    fireEvent.click(await screen.findByRole("button", { name: "New workspace" }));
    fireEvent.click(await screen.findByRole("button", { name: "Add project" }));
    await flush();

    expect(await screen.findByText("Path is required.")).toBeInTheDocument();
    expect(client.calls.filter((c) => c.method === "workspace.create")).toHaveLength(0);
  });

  it("create-workspace submits workspace.create and refreshes the tree on success", async () => {
    const client = new FakeWsClient();
    mount(client);
    client.nth("workspace.list", 0).resolve([]);
    await flush();

    fireEvent.click(await screen.findByRole("button", { name: "New workspace" }));
    fireEvent.change(await screen.findByLabelText("Path"), { target: { value: "/tmp/repo" } });
    fireEvent.click(screen.getByRole("button", { name: "Add project" }));

    const create = await waitFor(() => client.nth("workspace.create"));
    expect(create.params).toEqual({ path: "/tmp/repo", clientId: expect.any(String) });

    await act(async () => {
      create.resolve({ ...WORKSPACE, Path: "/tmp/repo", Title: "" });
    });
    // The initial tree had no workspaces, so this is the first workspace ever
    // shown: its space.list/task.list calls are index 0, not 1 (resolveRefresh
    // assumes a pre-existing workspace already triggered index-0 calls).
    client.nth("workspace.list", 1).resolve([{ ...WORKSPACE, Path: "/tmp/repo", Title: "" }]);
    await flush();
    await flush();
    client.nth("space.list", 0).resolve([]);
    client.nth("task.list", 0).resolve([]);
    await flush();

    expect(await screen.findByText("/tmp/repo")).toBeInTheDocument();
  });

  it("Browse… opens the folder picker; selecting a folder there fills the Path input", async () => {
    const client = new FakeWsClient();
    mount(client);
    client.nth("workspace.list", 0).resolve([]);
    await flush();

    fireEvent.click(await screen.findByRole("button", { name: "New workspace" }));
    fireEvent.click(await screen.findByRole("button", { name: "Browse…" }));

    const list = await waitFor(() => client.nth("fs.listDir"));
    expect(list.params).toBeUndefined();
    await act(async () => {
      list.resolve({
        path: "/home/dev",
        parent: "/home",
        entries: [{ name: "repo", path: "/home/dev/repo", isGitRepo: true }],
      });
    });
    await flush();

    fireEvent.click(await screen.findByText("repo"));
    const nav = await waitFor(() => client.nth("fs.listDir", 1));
    expect(nav.params).toEqual({ path: "/home/dev/repo" });
    await act(async () => {
      nav.resolve({ path: "/home/dev/repo", parent: "/home/dev", entries: [] });
    });
    await flush();

    fireEvent.click(await screen.findByRole("button", { name: "Use this folder" }));
    await flush();

    expect(await screen.findByLabelText("Path")).toHaveValue("/home/dev/repo");
    // Selecting a folder only fills the field -- it must not itself submit
    // the create form.
    expect(client.calls.filter((c) => c.method === "workspace.create")).toHaveLength(0);
  });

  it("create-workspace surfaces the daemon's error inline (e.g. not a git repo)", async () => {
    const client = new FakeWsClient();
    mount(client);
    client.nth("workspace.list", 0).resolve([]);
    await flush();

    fireEvent.click(await screen.findByRole("button", { name: "New workspace" }));
    fireEvent.change(await screen.findByLabelText("Path"), { target: { value: "/tmp/repo" } });
    fireEvent.click(screen.getByRole("button", { name: "Add project" }));

    const create = await waitFor(() => client.nth("workspace.create"));
    await act(async () => {
      create.reject(new Error("workspace.create: not a git repository"));
    });
    await flush();

    // The daemon's label is dropped: the person reads one sentence.
    expect(await screen.findByText("Not a git repository.")).toBeInTheDocument();
  });

  it("workspace row menu offers Add task and Add space; Add space calls space.create and refreshes", async () => {
    const client = new FakeWsClient();
    mount(client);
    await resolveWorkspaceTree(client, WORKSPACE);

    const menu = await revealWorkspaceActions();
    fireEvent.pointerDown(menu, { button: 0, ctrlKey: false });
    await flush();
    fireEvent.click(await screen.findByText("Add space"));

    fireEvent.change(await screen.findByLabelText("Title"), { target: { value: "New Space" } });
    fireEvent.click(screen.getByRole("button", { name: "Create space" }));

    const create = await waitFor(() => client.nth("space.create"));
    expect(create.params).toEqual({ workspaceId: 1, title: "New Space" });

    await act(async () => {
      create.resolve(SPACE_A);
    });
    await resolveRefresh(client, WORKSPACE, [SPACE_A], [TASK]);

    expect(await screen.findByText("Space A")).toBeInTheDocument();
  });

  it("Add task from workspace level calls task.create without spaceId, selects the new task, and refreshes", async () => {
    const client = new FakeWsClient();
    const onSelectTask = mount(client, vi.fn());
    await resolveWorkspaceTree(client, WORKSPACE);

    const menu = await revealWorkspaceActions();
    fireEvent.pointerDown(menu, { button: 0, ctrlKey: false });
    await flush();
    fireEvent.click(await screen.findByText("Add task"));

    fireEvent.change(await screen.findByLabelText("Title"), { target: { value: "Brand new task" } });
    fireEvent.click(screen.getByRole("button", { name: "Create task" }));

    const create = await waitFor(() => client.nth("task.create"));
    expect(create.params).toEqual({ workspaceId: 1, title: "Brand new task" });

    await act(async () => {
      create.resolve(CREATED_TASK);
    });
    expect(onSelectTask).toHaveBeenCalledWith(CREATED_TASK);
    await resolveRefresh(client, WORKSPACE, [], [TASK, CREATED_TASK]);

    expect(await screen.findByText("Brand new task")).toBeInTheDocument();
  });

  it("task row action opens the archive confirm; confirming calls task.archive and refreshes", async () => {
    const client = new FakeWsClient();
    mount(client);
    await resolveWorkspaceTree(client, WORKSPACE);

    const taskMenu = await revealTaskActions("Fix the bug");
    fireEvent.pointerDown(taskMenu, { button: 0, ctrlKey: false });
    await flush();
    fireEvent.click(await screen.findByText("Archive task"));

    // Confirm copy mentions checkpointing, per the spec.
    expect(await screen.findByText(/checkpointed to the task branch/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Archive" }));

    const archive = await waitFor(() => client.nth("task.archive"));
    expect(archive.params).toEqual({ id: 42, taskId: 42 });

    await act(async () => {
      archive.resolve(TASK);
    });
    await resolveRefresh(client, WORKSPACE, [], []);

    await waitFor(() => expect(screen.queryByText("Fix the bug")).not.toBeInTheDocument());
  });

  it("task row action offers Move to space, listing other spaces plus Ungrouped, excluding the task's own location", async () => {
    const client = new FakeWsClient();
    mount(client);
    // Fix the bug (id 42) lives in Space A; Space B is the only other target,
    // plus Ungrouped -- Space A itself must not appear (no self-move).
    const taskInSpaceA: Task = { ...TASK, SpaceID: SPACE_A.ID };
    const spaceB: Space = { ...SPACE_A, ID: 11, Title: "Space B" };
    await resolveWorkspaceTree(client, WORKSPACE, [SPACE_A, spaceB], [taskInSpaceA]);

    const taskMenu = await revealTaskActions("Fix the bug");
    fireEvent.pointerDown(taskMenu, { button: 0, ctrlKey: false });
    await flush();
    const moveTrigger = await screen.findByTestId("sidebar-task-move-action");
    fireEvent.pointerMove(moveTrigger, { pointerType: "mouse" });
    fireEvent.keyDown(moveTrigger, { key: "ArrowRight" });
    await flush();
    const targetEls = await screen.findAllByTestId("sidebar-task-move-target");
    expect(targetEls.map((el) => el.textContent)).toEqual(["Ungrouped", "Space B"]);
  });

  it("selecting a Move to space target calls task.move with the chosen spaceId and refreshes", async () => {
    const client = new FakeWsClient();
    mount(client);
    await resolveWorkspaceTree(client, WORKSPACE, [SPACE_A], [TASK]);

    const taskMenu = await revealTaskActions("Fix the bug");
    fireEvent.pointerDown(taskMenu, { button: 0, ctrlKey: false });
    await flush();
    const moveTrigger = await screen.findByTestId("sidebar-task-move-action");
    fireEvent.pointerMove(moveTrigger, { pointerType: "mouse" });
    fireEvent.keyDown(moveTrigger, { key: "ArrowRight" });
    await flush();
    fireEvent.click(await screen.findByRole("menuitem", { name: "Space A" }));

    const move = await waitFor(() => client.nth("task.move"));
    expect(move.params).toEqual({ id: 42, spaceId: SPACE_A.ID });

    await act(async () => {
      move.resolve(undefined);
    });
    await resolveRefresh(client, WORKSPACE, [SPACE_A], [{ ...TASK, SpaceID: SPACE_A.ID }]);
  });

  it("a failed task.move surfaces a toast and leaves the task where it was", async () => {
    const client = new FakeWsClient();
    render(
      <SidebarProvider>
        <Toaster />
        <AppSidebar client={client as never} selectedTaskId={null} />
      </SidebarProvider>,
    );
    await resolveWorkspaceTree(client, WORKSPACE, [SPACE_A], [TASK]);

    const taskMenu = await revealTaskActions("Fix the bug");
    fireEvent.pointerDown(taskMenu, { button: 0, ctrlKey: false });
    await flush();
    const moveTrigger = await screen.findByTestId("sidebar-task-move-action");
    fireEvent.pointerMove(moveTrigger, { pointerType: "mouse" });
    fireEvent.keyDown(moveTrigger, { key: "ArrowRight" });
    await flush();
    fireEvent.click(await screen.findByRole("menuitem", { name: "Space A" }));

    const move = await waitFor(() => client.nth("task.move"));
    await act(async () => {
      move.reject(new Error("space not found"));
    });

    expect(await screen.findByText("space not found")).toBeInTheDocument();
    // Still shown as ungrouped -- no refresh call happened after the error.
    expect(() => client.nth("task.move", 1)).toThrow();
    expect(() => client.nth("workspace.list", 1)).toThrow();
  });

  it("Move to space is hidden entirely for an already-ungrouped task with no spaces to move into", async () => {
    const client = new FakeWsClient();
    mount(client);
    await resolveWorkspaceTree(client, WORKSPACE, [], [TASK]);

    const taskMenu = await revealTaskActions("Fix the bug");
    fireEvent.pointerDown(taskMenu, { button: 0, ctrlKey: false });
    await flush();

    expect(await screen.findByText("Archive task")).toBeInTheDocument();
    expect(screen.queryByTestId("sidebar-task-move-action")).not.toBeInTheDocument();
  });

  it("workspace row menu offers Delete workspace; confirming shows counts, calls workspace.delete, and refreshes", async () => {
    const client = new FakeWsClient();
    mount(client);
    await resolveWorkspaceTree(client, WORKSPACE, [SPACE_A], [TASK]);

    const menu = await revealWorkspaceActions();
    fireEvent.pointerDown(menu, { button: 0, ctrlKey: false });
    await flush();
    fireEvent.click(await screen.findByText("Delete workspace"));

    // 1 space (Space A) and 1 task (TASK, ungrouped since its SpaceID is null).
    expect(await screen.findByText(/1 space and 1 task/i)).toBeInTheDocument();
    expect(screen.getByText(/files on disk are untouched/i)).toBeInTheDocument();
    expect(screen.getByText(/checkpointed to its branch/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Delete" }));

    const del = await waitFor(() => client.nth("workspace.delete"));
    expect(del.params).toEqual({ id: 1 });

    await act(async () => {
      del.resolve({ tasksRemoved: 1, spacesRemoved: 1 });
    });
    await resolveRefresh(client, WORKSPACE, [], []);

    expect(client.calls.filter((c) => c.method === "workspace.delete")).toHaveLength(1);
  });

  it("workspace row menu closes without an exit animation when an item opens a dialog (no fade overlap)", async () => {
    const client = new FakeWsClient();
    mount(client);
    await resolveWorkspaceTree(client, WORKSPACE, [SPACE_A], [TASK]);

    const trigger = await revealWorkspaceActions();
    fireEvent.pointerDown(trigger, { button: 0, ctrlKey: false });
    await flush();
    const content = await screen.findByRole("menu");
    expect(content.className).not.toContain("animate-none");

    fireEvent.click(await screen.findByText("Delete workspace"));
    await flush();

    // The dialog is up, and the menu that opened it was told to skip its
    // fade-out (MENU_CLOSE_INSTANT) so it cannot ghost through the overlay.
    expect(await screen.findByText("Delete workspace?")).toBeInTheDocument();
    expect(content.className).toContain("animate-none");
  });

  it("Delete workspace confirm: cancel calls no RPC", async () => {
    const client = new FakeWsClient();
    mount(client);
    await resolveWorkspaceTree(client, WORKSPACE);

    const menu = await revealWorkspaceActions();
    fireEvent.pointerDown(menu, { button: 0, ctrlKey: false });
    await flush();
    fireEvent.click(await screen.findByText("Delete workspace"));

    expect(await screen.findByText("Delete workspace?")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await flush();

    expect(screen.queryByText("Delete workspace?")).not.toBeInTheDocument();
    expect(client.calls.filter((c) => c.method === "workspace.delete")).toHaveLength(0);
  });

  it("space row menu offers Delete space; confirming shows the task count, calls space.delete, and refreshes", async () => {
    const client = new FakeWsClient();
    mount(client);
    await resolveWorkspaceTree(client, WORKSPACE, [SPACE_A], [TASK]);

    fireEvent.pointerDown(await revealSpaceActions(), { button: 0, ctrlKey: false });
    await flush();
    fireEvent.click(await screen.findByText("Delete space"));

    expect(await screen.findByText("Delete space?")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Delete" }));

    const del = await waitFor(() => client.nth("space.delete"));
    expect(del.params).toEqual({ id: 10 });

    await act(async () => {
      del.resolve({ tasksRemoved: 0, spacesRemoved: 1 });
    });
    await resolveRefresh(client, WORKSPACE, [], []);

    expect(client.calls.filter((c) => c.method === "space.delete")).toHaveLength(1);
  });

  it("Delete space confirm: cancel calls no RPC", async () => {
    const client = new FakeWsClient();
    mount(client);
    await resolveWorkspaceTree(client, WORKSPACE, [SPACE_A], [TASK]);

    fireEvent.pointerDown(await revealSpaceActions(), { button: 0, ctrlKey: false });
    await flush();
    fireEvent.click(await screen.findByText("Delete space"));

    expect(await screen.findByText("Delete space?")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await flush();

    expect(screen.queryByText("Delete space?")).not.toBeInTheDocument();
    expect(client.calls.filter((c) => c.method === "space.delete")).toHaveLength(0);
  });
});

describe("AppSidebar New sub-task", () => {
  it("sidebar task menu offers New sub-task and opens the dialog with the parent", async () => {
    const client = new FakeWsClient();
    mount(client);
    await resolveWorkspaceTree(client, WORKSPACE, [], [TASK]);

    await openTaskMenu("Fix the bug");
    fireEvent.click(screen.getByTestId("sidebar-task-new-subtask-action"));
    await flush();
    expect(await screen.findByText("New sub-task")).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Parent branch (fix-bug)" })).toHaveAttribute("aria-checked", "true");
  });
});
