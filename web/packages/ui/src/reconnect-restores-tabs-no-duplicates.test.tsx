import { act } from "react";
import { render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { App } from "@/App";
import { agentsTab, baseTabForKind, chatTab } from "@/components/tab-registry";
import { CLIENT_VIEW_SAVE_DELAY_MS } from "@/hooks/use-client-view-sync";
import { writePendingClientView } from "@/lib/client-view";
import { rightPanel } from "@/lib/right-panel";
import { STORAGE_KEYS } from "@/lib/storage";
import { resetTerminalSessions } from "@/lib/terminal-sessions";
import type { Chat, Task, Workspace } from "@/lib/types";
import { WsClient } from "@/lib/ws-client";
import { FakeSocket } from "@/test/fake-socket";
import "@/test/query-scheduler";

// #1143: a reconnecting client restores its open task, tabs and panes from the view the daemon keeps for it, and
// never ends up with a tab twice -- not when the local copy and the daemon's copy both hold it, not when the stored
// layout itself repeats it, and not across a second reconnect.

vi.setConfig({ testTimeout: 30_000 });

const WORKSPACE: Workspace = {
  vcs: "git",
  ID: 1,
  Path: "/tmp/ws",
  Title: "My Workspace",
  RoutingPolicy: "",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
};

const TASK: Task = {
  inPlace: false,
  ID: 42,
  WorkspaceID: 1,
  SpaceID: null,
  Title: "Fix the bug",
  Status: "active",
  WorktreePath: "/tmp/a",
  Branch: "fix-bug",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
  ArchivedAt: null,
};

const CHAT: Chat = { ID: 4201, TaskID: 42, Title: "Chat", Provider: null, AgentSession: null, CreatedAt: "2024-01-01T00:00:00Z", ArchivedAt: null };
const chat = chatTab(TASK.ID, CHAT);
const terminal = baseTabForKind(TASK.ID, "terminal");

/** The view the daemon kept: Chat on the left, Terminal split to the right -- with both tabs repeated, as a stale copy might hold them. */
const STORED_VIEW = {
  v: 1,
  workspaceId: WORKSPACE.ID,
  taskId: TASK.ID,
  tasks: {
    [String(TASK.ID)]: {
      root: {
        kind: "group",
        group: {
          id: "group-9",
          direction: "horizontal",
          sizes: [0.35, 0.65],
          children: [
            { kind: "pane", pane: { id: "primary", tabs: [chat, chat, terminal], activeKey: chat.key } },
            { kind: "pane", pane: { id: "pane-9", tabs: [terminal, chat], activeKey: terminal.key } },
          ],
        },
      },
      focusedPaneId: "pane-9",
    },
  },
};

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 10; i++) await Promise.resolve();
  });
}

function respondAll(socket: FakeSocket, method: string, result: unknown): void {
  for (const env of socket.sent.filter((e) => e.method === method)) {
    if (env.id) socket.emit({ id: env.id, result });
  }
}

/** The connect-time reads: the sidebar's tree, the attention run.list, and the stored view. */
async function answerConnect(socket: FakeSocket): Promise<void> {
  await flush();
  respondAll(socket, "workspace.list", [WORKSPACE]);
  await flush();
  respondAll(socket, "space.list", []);
  respondAll(socket, "task.list", [TASK]);
  respondAll(socket, "run.list", []);
  await flush();
  respondAll(socket, "client.view.get", { view: STORED_VIEW, updatedAt: "2026-12-01T00:00:00Z" });
  await flush();
  respondAll(socket, "chat.list", [CHAT]);
  await flush();
  respondAll(socket, "run.list", []);
  await flush();
}

function panes(): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>("[data-pane-id]"));
}

function expectRestoredOnce(): void {
  expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK.Title);
  expect(panes()).toHaveLength(2);
  expect(screen.getAllByRole("tab", { name: /Terminal/ })).toHaveLength(1);
  expect(screen.getAllByRole("tab", { name: "Chat" })).toHaveLength(1);
}

beforeEach(() => {
  vi.useFakeTimers();
  // The local copy (an older layout: just the Chat tab) is replaced by the daemon's, not merged into it.
  window.localStorage.setItem(
    STORAGE_KEYS.taskTabs,
    JSON.stringify({ [String(TASK.ID)]: { root: { kind: "pane", pane: { id: "primary", tabs: [chat], activeKey: chat.key } }, focusedPaneId: "primary" } }),
  );
});

afterEach(() => {
  vi.useRealTimers();
  window.location.hash = "";
  window.localStorage.clear();
  window.sessionStorage.clear();
  resetTerminalSessions();
  rightPanel.resetForTests();
});

describe("reconnect restores tabs with no duplicates (#1143)", () => {
  it("restores the open task, its panes and tabs from the daemon, each tab once, and keeps them once across a reconnect", async () => {
    const socket1 = new FakeSocket();
    const socket2 = new FakeSocket();
    const connect = vi.fn().mockResolvedValueOnce(new WsClient(socket1)).mockResolvedValueOnce(new WsClient(socket2));
    render(<App connect={connect} />);
    await answerConnect(socket1);

    const get = socket1.sent.find((e) => e.method === "client.view.get");
    expect(get?.params).toMatchObject({ window: "main" });
    expect((get?.params as { clientId: string }).clientId).toMatch(/^[A-Za-z0-9._:-]{1,64}$/);
    expectRestoredOnce();

    // The restored (de-duplicated) layout goes back to the daemon once the layout settles.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(CLIENT_VIEW_SAVE_DELAY_MS + 50);
    });
    const set = socket1.lastSent("client.view.set");
    expect(set).toBeDefined();
    const sent = (set!.params as { view: typeof STORED_VIEW }).view;
    expect(sent.taskId).toBe(TASK.ID);
    expect(JSON.stringify(sent.tasks[String(TASK.ID)]).match(/"key":"42:terminal"/g)).toHaveLength(1);
    socket1.emit({ id: set!.id, result: { updatedAt: "2026-12-01T00:00:01Z" } });
    await flush();

    // Drop and reconnect: the new connection reads the view again and restores over the same state -- still once each.
    socket1.emitClose();
    await flush();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10_000);
    });
    await flush();
    await answerConnect(socket2);
    expect(socket2.sent.some((e) => e.method === "client.view.get")).toBe(true);
    expectRestoredOnce();
  });

  it("an older daemon without client.view.* keeps the local layout as before", async () => {
    const socket = new FakeSocket();
    render(<App connect={vi.fn().mockResolvedValue(new WsClient(socket))} />);
    await flush();
    respondAll(socket, "workspace.list", [WORKSPACE]);
    await flush();
    respondAll(socket, "space.list", []);
    respondAll(socket, "task.list", [TASK]);
    respondAll(socket, "run.list", []);
    await flush();
    const get = socket.sent.find((e) => e.method === "client.view.get");
    socket.emit({ id: get!.id, error: { code: "method_not_found", message: "unknown method" } } as never);
    await flush();
    // Nothing is restored (no task opens by itself) and nothing is written.
    expect(screen.getByTestId("home-landing")).toBeInTheDocument();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(CLIENT_VIEW_SAVE_DELAY_MS + 50);
    });
    expect(socket.sent.some((e) => e.method === "client.view.set")).toBe(false);
  });

  it("keeps an unsaved local tab reorder across a reload before client.view.set settles (#1565)", async () => {
    const agents = agentsTab(TASK.ID);
    const staleDaemonView = {
      v: 1,
      workspaceId: WORKSPACE.ID,
      taskId: TASK.ID,
      tasks: {
        [String(TASK.ID)]: {
          root: { kind: "pane", pane: { id: "primary", tabs: [chat, agents, terminal], activeKey: terminal.key } },
          focusedPaneId: "primary",
        },
      },
    };
    const reorderedLayout = {
      root: { kind: "pane", pane: { id: "primary", tabs: [chat, terminal, agents], activeKey: terminal.key } },
      focusedPaneId: "primary",
    };
    window.localStorage.setItem(STORAGE_KEYS.taskTabs, JSON.stringify({ [String(TASK.ID)]: reorderedLayout }));
    writePendingClientView(
      JSON.stringify({
        v: 1,
        workspaceId: WORKSPACE.ID,
        taskId: TASK.ID,
        tasks: { [String(TASK.ID)]: reorderedLayout },
      }),
    );

    const socket = new FakeSocket();
    render(<App connect={vi.fn().mockResolvedValue(new WsClient(socket))} />);
    await flush();
    respondAll(socket, "workspace.list", [WORKSPACE]);
    await flush();
    respondAll(socket, "space.list", []);
    respondAll(socket, "task.list", [TASK]);
    respondAll(socket, "run.list", []);
    await flush();
    respondAll(socket, "client.view.get", { view: staleDaemonView, updatedAt: "2026-12-01T00:00:00Z" });
    await flush();
    respondAll(socket, "chat.list", [CHAT]);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    // The stale daemon order must not clobber the locally reordered tabs.
    const tabKinds = Array.from(document.querySelectorAll<HTMLElement>('[data-testid="tab-scroller"] [role="tab"]')).map((el) =>
      (el.getAttribute("data-testid") ?? "").replace("workspace-tab-", ""),
    );
    expect(tabKinds).toEqual(["chat", "terminal", "agents"]);

    // Once the debounce settles, the newer local order is flushed to the daemon and sessionStorage is cleared.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(CLIENT_VIEW_SAVE_DELAY_MS + 50);
    });
    const set = socket.lastSent("client.view.set");
    expect(set).toBeDefined();
    const sent = (set!.params as { view: typeof staleDaemonView }).view;
    expect(sent.tasks[String(TASK.ID)].root.pane.tabs.map((t: { kind: string }) => t.kind)).toEqual(["chat", "terminal", "agents"]);
    socket.emit({ id: set!.id, result: { updatedAt: "2026-12-01T00:00:02Z" } });
    await flush();
    expect(window.sessionStorage.length).toBe(0);
  });
});
