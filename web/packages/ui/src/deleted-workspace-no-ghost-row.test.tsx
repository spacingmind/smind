import { act } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { App } from "@/App";
import { chatTab } from "@/components/tab-registry";
import { rightPanel } from "@/lib/right-panel";
import { STORAGE_KEYS } from "@/lib/storage";
import { resetTerminalSessions } from "@/lib/terminal-sessions";
import type { Chat, Task, Workspace } from "@/lib/types";
import { WsClient } from "@/lib/ws-client";
import { FakeSocket } from "@/test/fake-socket";
import "@/test/query-scheduler";

// #1143: a workspace deleted on the daemon -- by this client or by another one -- disappears from every client: its
// sidebar row, its open task (pane, header, URL) and its tasks' stored layouts, and a later restore cannot bring any
// of it back as a ghost row.

vi.setConfig({ testTimeout: 30_000 });

function workspace(id: number, title: string): Workspace {
  return { vcs: "git", ID: id, Path: `/tmp/ws${id}`, Title: title, RoutingPolicy: "", CreatedAt: "2024-01-01T00:00:00Z", UpdatedAt: "2024-01-01T00:00:00Z" };
}

function task(id: number, workspaceId: number, title: string): Task {
  return {
    inPlace: false,
    ID: id,
    WorkspaceID: workspaceId,
    SpaceID: null,
    Title: title,
    Status: "active",
    WorktreePath: `/tmp/t${id}`,
    Branch: `b${id}`,
    CreatedAt: "2024-01-01T00:00:00Z",
    UpdatedAt: "2024-01-01T00:00:00Z",
    ArchivedAt: null,
  };
}

const DOOMED = workspace(1, "Doomed project");
const KEPT = workspace(2, "Kept project");
const DOOMED_TASK = task(11, DOOMED.ID, "Doomed task");
const KEPT_TASK = task(22, KEPT.ID, "Kept task");

function chatOf(t: Task): Chat {
  return { ID: t.ID * 100 + 1, TaskID: t.ID, Title: "Chat", Provider: null, AgentSession: null, CreatedAt: "2024-01-01T00:00:00Z", ArchivedAt: null };
}

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 10; i++) await Promise.resolve();
  });
}

/** Answers every pending request for method, the result chosen per request from its params. */
function respondEach(socket: FakeSocket, method: string, result: (params: Record<string, unknown>) => unknown): void {
  for (const env of socket.sent.filter((e) => e.method === method)) {
    if (env.id) socket.emit({ id: env.id, result: result((env.params ?? {}) as Record<string, unknown>) });
  }
}

function push(socket: FakeSocket, topic: string, payload: unknown): void {
  act(() => {
    socket.emit({ event: { topic, seq: 1, payload } } as never);
  });
}

async function answerTree(socket: FakeSocket, workspaces: Workspace[], tasks: Task[]): Promise<void> {
  await flush();
  respondEach(socket, "workspace.list", () => workspaces);
  await flush();
  respondEach(socket, "space.list", () => []);
  respondEach(socket, "task.list", (p) => tasks.filter((t) => t.WorkspaceID === p.workspaceId));
  respondEach(socket, "run.list", () => []);
  await flush();
}

async function openTask(socket: FakeSocket, t: Task): Promise<void> {
  fireEvent.click(screen.getAllByText(t.Title)[0]!);
  await flush();
  respondEach(socket, "chat.list", (p) => (p.taskId === t.ID ? [chatOf(t)] : []));
  await flush();
  respondEach(socket, "run.list", () => []);
  await flush();
}

function workspaceRow(id: number): Element | null {
  return document.querySelector(`[data-testid="sidebar-workspace-row"][data-workspace-id="${id}"]`);
}

function storedTaskIds(): string[] {
  return Object.keys(JSON.parse(window.localStorage.getItem(STORAGE_KEYS.taskTabs) ?? "{}") as object);
}

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
  window.location.hash = "";
  window.localStorage.clear();
  resetTerminalSessions();
  rightPanel.resetForTests();
});

describe("a deleted workspace leaves no ghost row (#1143)", () => {
  it("another client deleting the open task's workspace removes its row, its open task and its stored tabs here", async () => {
    const socket = new FakeSocket();
    render(<App connect={vi.fn().mockResolvedValue(new WsClient(socket))} />);
    await answerTree(socket, [DOOMED, KEPT], [DOOMED_TASK, KEPT_TASK]);
    respondEach(socket, "client.view.get", () => ({ view: null }));
    await flush();
    await openTask(socket, DOOMED_TASK);
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(DOOMED_TASK.Title);
    expect(workspaceRow(DOOMED.ID)).not.toBeNull();
    expect(storedTaskIds()).toContain(String(DOOMED_TASK.ID));
    expect(window.location.hash).toContain(`/task/${DOOMED_TASK.ID}`);

    // {id} -- internal/wsapi/events.go workspaceDeletedPayload, published to every connected client.
    push(socket, "workspace.deleted", { id: DOOMED.ID });
    await flush();

    expect(workspaceRow(DOOMED.ID)).toBeNull();
    expect(workspaceRow(KEPT.ID)).not.toBeNull();
    expect(screen.queryByText(DOOMED.Title)).not.toBeInTheDocument();
    expect(screen.queryByText(DOOMED_TASK.Title)).not.toBeInTheDocument();
    expect(screen.getByTestId("home-landing")).toBeInTheDocument();
    expect(window.location.hash).toBe("");
    expect(storedTaskIds()).not.toContain(String(DOOMED_TASK.ID));
  });

  it("a stored view naming a workspace deleted while this client was away restores nothing of it", async () => {
    const socket = new FakeSocket();
    render(<App connect={vi.fn().mockResolvedValue(new WsClient(socket))} />);
    // The daemon no longer has the doomed workspace; an older or stale view still names it and its task.
    await answerTree(socket, [KEPT], [KEPT_TASK]);
    const doomedChat = chatTab(DOOMED_TASK.ID, chatOf(DOOMED_TASK));
    respondEach(socket, "client.view.get", () => ({
      view: {
        v: 1,
        workspaceId: DOOMED.ID,
        taskId: DOOMED_TASK.ID,
        tasks: { [String(DOOMED_TASK.ID)]: { root: { kind: "pane", pane: { id: "primary", tabs: [doomedChat], activeKey: doomedChat.key } }, focusedPaneId: "primary" } },
      },
    }));
    await flush();

    expect(workspaceRow(DOOMED.ID)).toBeNull();
    expect(screen.queryByText(DOOMED.Title)).not.toBeInTheDocument();
    expect(screen.queryByText(DOOMED_TASK.Title)).not.toBeInTheDocument();
    expect(screen.queryByText(/not found/i)).not.toBeInTheDocument();
    expect(screen.getByTestId("home-landing")).toBeInTheDocument();
    expect(storedTaskIds()).not.toContain(String(DOOMED_TASK.ID));
  });
});
