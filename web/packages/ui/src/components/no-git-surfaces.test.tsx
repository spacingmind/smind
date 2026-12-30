import { act, type ReactNode } from "react";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import { PRPanelPane } from "@/components/pr-panel/pr-panel-pane";
import { WorkspaceScriptsDialog } from "@/components/workspace-scripts-dialog";
import { prDetails } from "@/test/pr-details-fixture";
import { HeaderTaskMenu, HeaderTaskTitle } from "@/components/app-header-task";
import { AppSidebar } from "@/components/app-sidebar";
import { ArchiveTaskDialog, CreateTaskDialog } from "@/components/crud-dialogs";
import { DiffViewerPane } from "@/components/diff-viewer-pane";
import { FileExplorerPane } from "@/components/file-explorer-pane";
import { TaskDetailPane } from "@/components/task-detail";
import { TabsEmptyState } from "@/components/tab-registry";
import { SidebarProvider } from "@/components/ui/sidebar";
import { TooltipProvider } from "@/components/ui/tooltip";
import { RpcError } from "@/lib/ws-client";
import type { Chat, Task, TaskGit, Workspace } from "@/lib/types";
import { FakeWsClient } from "@/test/fake-ws-client";
import { renderWithClientProp as render } from "@/test/render-with-daemon";

const workspace: Workspace = { vcs: "git", ID: 1, Path: "/folder", Title: "Project", RoutingPolicy: "", CreatedAt: "", UpdatedAt: "" };
const task: Task = { inPlace: false, ID: 7, WorkspaceID: 1, SpaceID: null, Title: "Task", Status: "active", WorktreePath: "/folder", Branch: "feature", CreatedAt: "", UpdatedAt: "", ArchivedAt: null };
const chat: Chat = { ID: 10, TaskID: 7, Title: "Chat", Provider: null, AgentSession: null, CreatedAt: "", ArchivedAt: null };
const git: TaskGit = { taskId: 7, pr: { ...prDetails(), headRef: "feature", headSha: "abc", baseRef: "main", fromFork: false, stale: "" }, actions: { push: { enabled: true }, updateFromBase: { enabled: true } }, branch: { name: "feature", owned: true }, diff: { files: 1, insertions: 2, deletions: 1 }, base: { ref: "main", known: true }, untrusted: false, computedAt: "" };
function WithClient({ children }: { client: FakeWsClient; children: ReactNode }) { return <TooltipProvider>{children}</TooltipProvider>; }
async function flush() { await act(async () => { for (let i = 0; i < 10; i++) await Promise.resolve(); }); }
afterEach(() => { cleanup(); localStorage.clear(); });

it("no_git_surfaces_for_an_in_place_task", async () => {
  for (const inPlace of [false, true]) {
    const t = { ...task, inPlace }; // Deliberately retain stale branch metadata.
    const client = new FakeWsClient();
    render(<WithClient client={client}><HeaderTaskTitle task={t} /><HeaderTaskMenu task={t} client={client as never} localPathActions={null} />
      <TaskDetailPane client={client as never} task={t} chat={chat} isDefaultChat onOpenDiffTab={() => {}} />
      <DiffViewerPane client={client} task={t} /><FileExplorerPane client={client} task={t} />
      <PRPanelPane taskId={t.ID} task={t} focused />
      <TabsEmptyState task={t} onOpen={() => {}} />
    </WithClient>);
    await flush();
    for (const c of client.calls.filter(c => c.method === "task.git")) c.resolve(git);
    client.nth("file.list").resolve([{ name: "readme.md", isDir: false, size: 10 }]);
    for (const c of client.calls.filter(c => c.method === "task.files")) c.resolve({ files: [{ path: "readme.md", status: "modified", staged: false }] });
    await flush();
    await act(async () => { screen.getByTestId("app-header-title").focus(); });
    await screen.findByTestId("app-header-task-card");
    expect(!!screen.queryByTestId("app-header-task-branch")).toBe(!inPlace);
    expect(!!screen.queryByTestId("composer-diff-stat")).toBe(!inPlace);
    expect(screen.queryAllByTestId("pr-chip").length > 0).toBe(!inPlace);
    expect(!!screen.queryByTestId("pr-panel")).toBe(!inPlace);
    expect(screen.queryAllByTestId("file-status-marker").length > 0).toBe(!inPlace);
    fireEvent.contextMenu(screen.getByTestId("file-row"));
    await screen.findByTestId("file-row-menu");
    expect(!!screen.queryByTestId("file-menu-reveal-in-diff")).toBe(!inPlace);
    fireEvent.keyDown(screen.getByTestId("file-row-menu"), { key: "Escape" });
    await flush();
    expect(!!screen.queryByTestId("commit-bar")).toBe(!inPlace);
    expect(!!screen.queryByTestId("git-actions")).toBe(!inPlace);
    expect(!!screen.queryByTestId("diff-viewer-pane")).toBe(!inPlace);
    // Files and Changes live in the right-side panel now, so the empty state no longer offers an "Open Diff" tab (issue 1222 B).
    expect(screen.queryByRole("button", { name: "Open Diff" })).not.toBeInTheDocument();
    expect(screen.queryAllByTestId("in-place-notice")).toHaveLength(inPlace ? 1 : 0);
    if (inPlace) {
      expect(screen.getByTestId("in-place-notice")).toHaveTextContent("Runs directly in your folder. Changes can't be undone yet.");
      expect(client.calls.filter(c => /task\.(git|files|diff)$/.test(c.method))).toEqual([]);
    } else {
      expect(client.calls.some(c => c.method === "task.files")).toBe(true);
      expect(client.calls.some(c => c.method === "task.diff")).toBe(true);
    }
    fireEvent.blur(screen.getByTestId("app-header-title"));
    fireEvent.pointerDown(screen.getByTestId("app-header-task-menu"), { button: 0, ctrlKey: false });
    await screen.findByTestId("app-header-task-menu-content");
    await flush();
    expect(!!screen.queryByTestId("app-header-copy-branch")).toBe(!inPlace);
    expect(!!screen.queryByTestId("sync-menu-push")).toBe(!inPlace);
    cleanup();

    const archiveClient = new FakeWsClient();
    render(<ArchiveTaskDialog client={archiveClient as never} task={t} open onOpenChange={() => {}} onArchived={() => {}} />);
    await flush();
    expect(archiveClient.calls.some(c => c.method === "task.archivePreview")).toBe(!inPlace);
    expect(!!screen.queryByText(/Uncommitted work is checkpointed/)).toBe(!inPlace);
    cleanup();

    const sidebarClient = new FakeWsClient();
    render(<SidebarProvider><AppSidebar client={sidebarClient as never} /></SidebarProvider>);
    sidebarClient.nth("workspace.list").resolve([{ ...workspace, vcs: inPlace ? "none" : "git" }]);
    await flush();
    sidebarClient.nth("space.list").resolve([]);
    sidebarClient.nth("task.list").resolve([t]);
    await flush();
    for (const c of sidebarClient.calls.filter(c => c.method === "task.gitList")) c.resolve({ items: [git] });
    await flush();
    expect(!!screen.queryByTestId("sidebar-task-diffstat")).toBe(!inPlace);
    expect(sidebarClient.calls.some(c => c.method === "task.gitList")).toBe(!inPlace);
    cleanup();
  }
});

it("new_task_hides_start_from_without_git", async () => {
  for (const vcs of ["none", "git"] as const) {
    for (const parent of [undefined, task]) {
      const client = new FakeWsClient();
      render(<CreateTaskDialog client={client as never} workspace={{ ...workspace, vcs }} spaces={[]} parent={parent} open onOpenChange={() => {}} onCreated={() => {}} />);
      await flush();
      expect(!!screen.queryByTestId(parent ? "stack-base" : "start-from")).toBe(vcs === "git");
      expect(client.calls.some(c => c.method === "workspace.branches")).toBe(vcs === "git");
      fireEvent.change(screen.getByTestId("dialog-new-task-title-input"), { target: { value: "New" } });
      fireEvent.click(screen.getByTestId("dialog-new-task-submit"));
      await flush();
      if (vcs === "none") {
        const params = client.nth("task.create").params as Record<string, unknown>;
        for (const key of ["baseRef", "branch", "prNumber"]) expect(params).not.toHaveProperty(key);
      }
      cleanup();
    }
  }
});

it("not_tracked_is_quiet", async () => {
  const client = new FakeWsClient();
  render(<DiffViewerPane client={client} task={task} />);
  await flush();
  for (const c of client.calls.filter(c => ["task.files", "task.diff"].includes(c.method))) c.reject(new RpcError("This folder is not tracked with git.", "not_tracked"));
  await flush();
  expect(screen.queryByText("This folder is not tracked with git.")).toBeNull();
});

it("workspace_without_git_has_no_default_base_control", async () => {
  for (const vcs of ["none", "git"] as const) {
    const client = new FakeWsClient();
    render(<WorkspaceScriptsDialog client={client} workspace={{ ...workspace, vcs }} open onOpenChange={() => {}} onSaved={() => {}} />);
    await flush();
    client.nth("workspace.get").resolve({ ...workspace, vcs, SetupScript: "", TeardownScript: "" });
    for (const c of client.calls.filter(c => c.method === "workspace.defaultBase")) c.resolve({ ref: "main", detected: true, override: "" });
    await flush();
    expect(!!screen.queryByTestId("workspace-default-base")).toBe(vcs === "git");
    if (vcs === "git") await screen.findByTestId("auto-enqueue-panel");
    else expect(screen.queryByTestId("auto-enqueue-panel")).toBeNull();
    expect(client.calls.some(c => c.method === "workspace.defaultBase")).toBe(vcs === "git");
    cleanup();
  }
});
