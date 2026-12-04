import { act } from "react";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { App } from "@/App";
import { platformBindings, SHORTCUT_BINDINGS } from "@/keyboard/shortcuts";
import { GREETINGS, greetingBucket } from "@/lib/greeting";
import { WsClient } from "@/lib/ws-client";
import { FakeSocket } from "@/test/fake-socket";
import "@/test/query-scheduler";
import { reloadAllPreferenceStores } from "@/stores/create-preference-store";
import { openHoverCard } from "@/test/sidebar-helpers";
import { resetTerminalSessions } from "@/lib/terminal-sessions";
import type { Chat, RunLogsResult, RunSummary, Task, TerminalSessionStatus, Workspace } from "@/lib/types";

// Every test here renders the whole <App> (sidebar, split panes, dnd-kit,
// Radix menus) in jsdom. Measured on the dev machine (10 cores): 0.4-0.8 s
// each when idle, and 4-6.5 s for the drag-to-split / "Item 9" tests (the
// ones that kept timing out on CI) with 20 busy loops competing -- over
// vitest's 5 s default, which is what failed on loaded CI runners. 30 s keeps
// a real hang failing in well under a minute while leaving ~4x headroom over
// the worst loaded run.
vi.setConfig({ testTimeout: 30_000 });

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
  WorktreePath: "/tmp/a",
  Branch: "fix-bug",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
  ArchivedAt: null,
};

const TASK_A: Task = {
  ...TASK,
  ID: 1,
  Title: "Task A",
  Branch: "task-a",
};

const TASK_B: Task = {
  ...TASK,
  ID: 2,
  Title: "Task B",
  Branch: "task-b",
};

const TASK_C: Task = {
  ...TASK,
  ID: 3,
  Title: "Task C",
  Branch: "task-c",
};

const TASK_D: Task = {
  ...TASK,
  ID: 4,
  Title: "Task D",
  Branch: "task-d",
};

const TASK_E: Task = {
  ...TASK,
  ID: 5,
  Title: "Task E",
  Branch: "task-e",
};

const TASK_F: Task = {
  ...TASK,
  ID: 6,
  Title: "Task F",
  Branch: "task-f",
};

/** Flushes pending microtasks, wrapped in `act` so React commits any resulting state updates before the caller asserts -- same helper other component test files use. */
async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

/**
 * Fires the reconnect loop's pending backoff timer, wrapped in `act` --
 * unlike reconnect.test.ts (which asserts on the reconnect module in
 * isolation, so the *only* pending timer is ever its own), a full App
 * render tree has other unrelated pending timers too (React's own
 * scheduler, etc.), so advancing to just "the next" timer can fire one of
 * those instead of the reconnect backoff. Advancing by the full 10s max
 * backoff window fires everything due within it -- safe here because,
 * unlike the backoff-growth test in reconnect.test.ts, every reconnect in
 * this file's tests succeeds on the first attempt, so there's no retry
 * cascade to worry about.
 */
async function advanceReconnectTimer(): Promise<void> {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(10_000);
  });
}

/** Resolves socket's nth pending request for method with result, by inspecting what WsClient actually sent over the wire (App.test.tsx drives real WsClient instances, not FakeWsClient, since it needs genuine new-instance-per-reconnect semantics). */
function respond(socket: FakeSocket, method: string, result: unknown, index = 0): void {
  const matches = socket.sent.filter((e) => e.method === method);
  const env = matches[index];
  if (!env?.id) throw new Error(`no ${method} request #${index} sent yet (have ${matches.length})`);
  socket.emit({ id: env.id, result });
}

/** Resolves every request sent so far for method (later duplicate responses to an already-answered id are ignored by WsClient, so this is safe even as requests accumulate across task switches). */
function respondAll(socket: FakeSocket, method: string, result: unknown): void {
  for (const env of socket.sent.filter((e) => e.method === method)) {
    if (env.id) socket.emit({ id: env.id, result });
  }
}

/**
 * The wire shape of task's sole default chat (ADR-0016 P3: selecting a task
 * now fires chat.list via useTaskChats, and only once it resolves does
 * App.tsx seed the task's default Chat tab -- see chatTabKey/chatTab in
 * tab-registry.tsx). None of this file's tests exercise more than one chat
 * per task, so a single "Chat"-titled row is enough everywhere. The
 * `taskId * 100 + 1` scheme keeps every fixture task's chat id
 * collision-free across the file's several tasks (TASK/TASK_A..TASK_F).
 */
function defaultChatFor(task: Task): Chat {
  return {
    ID: task.ID * 100 + 1,
    TaskID: task.ID,
    Title: "Chat",
    Provider: null,
    AgentSession: null,
    CreatedAt: "2024-01-01T00:00:00Z",
    ArchivedAt: null,
  };
}

/**
 * Resolves task's chat.list with its single default chat -- callers must do
 * this after every task selection (click, keyboard nav, route restore, or
 * palette pick), before touching that task's Chat tab/composer/timeline.
 * Uses respondAll (not an indexed respond), mirroring how this file already
 * resolves run.list per selection: safe because each selection's chat.list
 * is answered before the next selection's is ever sent, so there is never
 * more than one pending chat.list request at a time.
 */
function respondChatList(socket: FakeSocket, task: Task): void {
  respondAll(socket, "chat.list", [defaultChatFor(task)]);
}

/** Drives AppSidebar's workspace.list -> {space.list, task.list} sequence for a single workspace, plus useTaskAttention's initial run.list (empty). */
async function resolveSidebar(socket: FakeSocket, tasks: Task[] = [TASK]): Promise<void> {
  await flush();
  respond(socket, "workspace.list", [WORKSPACE]);
  await flush();
  respond(socket, "space.list", []);
  respond(socket, "task.list", tasks);
  // useTaskAttention fires run.list on connect; an empty run list keeps
  // these tests free of badge noise. TaskDetailPane's own run.list (on
  // selection) gets answered separately via respondAll.
  respond(socket, "run.list", []);
  await flush();
}

/** Clicks task's sidebar row specifically. The app header's title (`app-header-title`) also carries the selected task's title, so plain getByText calls can match it too -- this helper goes through the row. */
function clickTaskRow(task: Task): void {
  fireEvent.click(screen.getAllByText(task.Title)[0]!);
}

/**
 * Opens `label`'s tab via the pane's "+" menu -- the real flow now that
 * only Chat is seeded on first visit (dogfood default-tabs fix; the other
 * three base kinds are one click away instead of pre-opened clutter).
 * Radix's DropdownMenuTrigger opens on pointerdown, same as
 * theme-toggle.test.tsx. The newly opened tab is already active (openTab
 * activates whatever it just opened), so callers don't need a separate
 * focus+click to select it.
 */
async function openBaseTab(label: "Files" | "Diff" | "Terminal"): Promise<void> {
  // Enter, not pointerdown -- Radix's DropdownMenuTrigger opens on either,
  // but under this file's fake timers a bare fireEvent.pointerDown never
  // flips data-state to "open" (unclear why; keyboard activation is
  // reliable and just as real a user path).
  const trigger = screen.getByTestId("tabs-new-tab");
  trigger.focus();
  fireEvent.keyDown(trigger, { key: "Enter" });
  await flush();
  fireEvent.click(screen.getByRole("menuitem", { name: `Open ${label}` }));
  await flush();
}

/**
 * Splits `title`'s tab to the right via the tab strip's own "Split" menu --
 * replaces the old single "Open to the side" button (Item 3's rewrite).
 * Same focus+Enter dance as `openBaseTab` for opening the trigger reliably
 * under this file's fake timers.
 */
async function splitTabRight(title: string): Promise<void> {
  const trigger = screen.getByRole("button", { name: `Split ${title}` });
  trigger.focus();
  fireEvent.keyDown(trigger, { key: "Enter" });
  await flush();
  fireEvent.click(screen.getByTestId("workspace-tab-split-right"));
  await flush();
}

/** Selects task's row, opens its Files tab, expands nothing, and clicks the README.md row -- the file-open flow the tab registry tests build on. */
async function openFileInTask(socket: FakeSocket, task: Task, content: string): Promise<void> {
  clickTaskRow(task);
  await flush();
  respondChatList(socket, task);
  await flush();
  respondAll(socket, "run.list", []);
  await flush();

  await openBaseTab("Files");
  respondAll(socket, "file.list", [{ name: "README.md", isDir: false, size: 1 }]);
  await flush();
  fireEvent.click(screen.getByTestId("file-row"));
  await flush();
  respondAll(socket, "file.read", { content });
  await flush();
}

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
  // Item 3's hash routing writes `window.location.hash`, and jsdom's
  // location survives across tests within a file -- without this, a
  // route left over from an earlier test would hijack the next test's
  // mount via its own initial-pendingRoute read.
  window.location.hash = "";
  // Item 3's tab persistence writes to localStorage keyed by task id, and
  // this file's tests reuse the same TASK_A/TASK_B ids (1/2) across many
  // cases -- without this, an earlier test's opened tab or active-tab
  // choice leaks into a later test's "freshly selected task" assumptions.
  window.localStorage.clear();
  // The session<->tab binding (lib/terminal-sessions.ts, Item 20) lives
  // outside React and outside this file's per-test render tree -- without
  // clearing it, a later test opening a terminal tab for the same task id
  // would see it as already bound to a prior test's session and try to
  // reconnect instead of creating one (same reasoning as
  // terminal-pane.test.tsx's own afterEach).
  resetTerminalSessions();
});

describe("App", () => {
  it("an initial connect failure shows the disconnected/error state (regression: don't retry silently)", async () => {
    const connect = vi.fn().mockRejectedValue(new Error("no daemon listening"));
    render(<App connect={connect} />);
    await flush();

    expect(screen.getByTestId("app-connection-status")).toHaveTextContent(/^Disconnected/);
    expect(screen.getByRole("alert")).toHaveTextContent("no daemon listening");
    expect(connect).toHaveBeenCalledTimes(1);
  });

  it("the header pill's Retry re-runs connect after an initial failure", async () => {
    const connect = vi.fn().mockRejectedValue(new Error("Failed to fetch"));
    render(<App connect={connect} />);
    await flush();
    expect(screen.getByRole("alert")).toHaveTextContent(/isn't running or isn't reachable/);

    fireEvent.click(screen.getByTestId("app-connection-retry"));
    await flush();
    expect(connect).toHaveBeenCalledTimes(2);
  });

  it("the sidebar's Retry re-runs connect after an initial failure and recovers (UAT B-03)", async () => {
    const socket = new FakeSocket();
    const connect = vi
      .fn()
      .mockRejectedValueOnce(new Error("no daemon listening"))
      .mockResolvedValueOnce(new WsClient(socket));
    render(<App connect={connect} />);
    await flush();
    expect(screen.getByText("Can't reach the daemon")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await flush();
    expect(connect).toHaveBeenCalledTimes(2);
    expect(screen.getByText("Connected to daemon")).toBeInTheDocument();
    expect(screen.queryByText("Can't reach the daemon")).not.toBeInTheDocument();
  });

  it("a failed first connect shows the cause on the sidebar and the home landing (AC1)", async () => {
    const connect = vi.fn().mockRejectedValue(new Error("no daemon listening"));
    render(<App connect={connect} />);
    await flush();

    expect(screen.getByText("Can't reach the daemon")).toBeInTheDocument();
    // The cause shows once, as human copy on the home notice; the raw error is only a tooltip.
    expect(screen.getByRole("alert")).toHaveTextContent("The daemon answered with an error: no daemon listening");
    expect(screen.getByTestId("app-connection-status")).toHaveTextContent(/^Disconnected/);
    expect(screen.getByTestId("app-connection-status")).toHaveAttribute("title", "no daemon listening");
    expect(screen.queryByTestId("sidebar-connection-error")).not.toBeInTheDocument();
    // jsdom is not a desktop build, so the serve hint shows.
    expect(screen.getByText("Start it with smind serve")).toBeInTheDocument();
  });

  it("the home landing's Retry also re-runs the connect, and a later success clears the notice (AC1)", async () => {
    const socket = new FakeSocket();
    const connect = vi
      .fn()
      .mockRejectedValueOnce(new Error("no daemon listening"))
      .mockResolvedValueOnce(new WsClient(socket));
    render(<App connect={connect} />);
    await flush();

    fireEvent.click(screen.getByRole("button", { name: "Retry connection" }));
    await flush();
    expect(connect).toHaveBeenCalledTimes(2);
    expect(screen.getByText("Connected to daemon")).toBeInTheDocument();
    expect(screen.queryByText(/Can't reach the daemon/)).not.toBeInTheDocument();
    expect(screen.queryByText("Start it with smind serve")).not.toBeInTheDocument();
  });

  it("a connect that never settles says the daemon did not answer after 8 s, and Retry restarts the timer (AC1)", async () => {
    const connect = vi.fn().mockImplementation(() => new Promise<WsClient>(() => {}));
    render(<App connect={connect} />);
    await flush();
    expect(screen.getByText("Connecting…")).toBeInTheDocument();
    expect(screen.queryByText("Can't reach the daemon")).not.toBeInTheDocument();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(8_000);
    });
    expect(screen.getByText("Can't reach the daemon")).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("The daemon didn't answer within 8 s.");

    // Retry re-runs the connect effect, so the 8 s timer restarts with it.
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await flush();
    expect(screen.getByText("Connecting…")).toBeInTheDocument();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(8_000);
    });
    expect(screen.getByText("The daemon didn't answer within 8 s.")).toBeInTheDocument();
  });

  it("a late connect success after the 8 s timeout still connects and clears the no-answer state (AC1)", async () => {
    let settle: ((c: WsClient) => void) | undefined;
    const socket = new FakeSocket();
    const connect = vi.fn().mockImplementation(
      () =>
        new Promise<WsClient>((resolve) => {
          settle = resolve;
        }),
    );
    render(<App connect={connect} />);
    await flush();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(8_000);
    });
    expect(screen.getByText("The daemon didn't answer within 8 s.")).toBeInTheDocument();

    await act(async () => {
      settle!(new WsClient(socket));
    });
    await flush();
    expect(screen.getByText("Connected to daemon")).toBeInTheDocument();
    expect(screen.queryByText(/Can't reach the daemon/)).not.toBeInTheDocument();
  });

  it("a connect that resolves before 8 s never shows the no-answer notice (AC1)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await flush();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(8_000);
    });

    expect(screen.getByText("Connected to daemon")).toBeInTheDocument();
    expect(screen.queryByText("The daemon didn't answer within 8 s.")).not.toBeInTheDocument();
    expect(screen.queryByText("Can't reach the daemon")).not.toBeInTheDocument();
  });

  it("an unexpected disconnect updates the header away from 'Connected to daemon', and a successful reconnect brings it back", async () => {
    const socket1 = new FakeSocket();
    const socket2 = new FakeSocket();
    const connect = vi.fn().mockResolvedValueOnce(new WsClient(socket1)).mockResolvedValueOnce(new WsClient(socket2));

    render(<App connect={connect} />);
    await flush();
    expect(screen.getByText("Connected to daemon")).toBeInTheDocument();

    socket1.emitClose();
    await flush();
    expect(screen.queryByText("Connected to daemon")).not.toBeInTheDocument();
    expect(screen.getByText(/reconnecting to daemon/i)).toBeInTheDocument();

    await advanceReconnectTimer();
    await flush();
    expect(connect).toHaveBeenCalledTimes(2);
    expect(screen.getByText("Connected to daemon")).toBeInTheDocument();
  });

  it("after a successful reconnect, AppSidebar re-fetches against the new client (proving it received a different client reference, not the same instance mutated in place)", async () => {
    const socket1 = new FakeSocket();
    const socket2 = new FakeSocket();
    const connect = vi.fn().mockResolvedValueOnce(new WsClient(socket1)).mockResolvedValueOnce(new WsClient(socket2));

    render(<App connect={connect} />);
    await resolveSidebar(socket1);
    expect(screen.getByText("Fix the bug")).toBeInTheDocument();

    expect(socket2.sent.some((e) => e.method === "workspace.list")).toBe(false);

    socket1.emitClose();
    await flush();
    await advanceReconnectTimer();
    await flush();

    // The tree is one query per daemon connection and survives a transport reconnect (no blank sidebar);
    // once the new connection's events.subscribe is answered, useDaemonEvents invalidates it and the
    // sidebar re-reads against the NEW client -- had it been handed back the same WsClient instance, no
    // new workspace.list would ever reach socket2.
    expect(screen.getByText("Fix the bug")).toBeInTheDocument();
    respond(socket2, "events.subscribe", null);
    await flush();
    expect(socket2.sent.some((e) => e.method === "workspace.list")).toBe(true);
    expect(socket1.sent.filter((e) => e.method === "workspace.list")).toHaveLength(1);
  });

  it("a task selected before disconnect remains selected after reconnect (selection state isn't thrown away, only data is refetched)", async () => {
    const socket1 = new FakeSocket();
    const socket2 = new FakeSocket();
    const connect = vi.fn().mockResolvedValueOnce(new WsClient(socket1)).mockResolvedValueOnce(new WsClient(socket2));

    render(<App connect={connect} />);
    await resolveSidebar(socket1);

    const row = screen.getByText("Fix the bug");
    fireEvent.click(row);
    await flush();
    respondChatList(socket1, TASK);
    await flush();

    // TaskDetailPane mounts for the selected task and issues its own
    // run.list against the pre-disconnect client.
    respond(socket1, "run.list", [], 1);
    await flush();
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK.Title);

    socket1.emitClose();
    await flush();
    await advanceReconnectTimer();
    await flush();

    // The reconnect swaps in a genuinely new client, so useTaskChats
    // refetches chat.list against it too (it resets to null on every
    // client change, same as useRunTimeline's own run.list) -- resolve it
    // before the pane can re-render.
    respondChatList(socket2, TASK);
    await flush();
    respond(socket2, "run.list", [], 0);
    await flush();

    // The task is still selected/rendered after reconnect, and its pane
    // re-fetched fresh against the new client rather than being unmounted.
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK.Title);
    expect(socket2.sent.some((e) => e.method === "run.list")).toBe(true);
  });

  it("the same file path opened in task A and task B yields two distinct tabs, both preserved across task switches", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);

    await openFileInTask(socket, TASK_A, "# A");
    expect(screen.getByTestId("file-editor-path")).toHaveTextContent("README.md");
    expect(screen.getByRole("tab", { name: /README\.md/ })).toBeInTheDocument();

    // Switch to task B: fresh default tab set, no leaked file tab...
    clickTaskRow(TASK_B);
    await flush();
    respondChatList(socket, TASK_B);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    expect(screen.queryByRole("tab", { name: /README\.md/ })).not.toBeInTheDocument();

    // ...and the same path opens as B's own independent tab.
    await openFileInTask(socket, TASK_B, "# B");
    expect(screen.getByTestId("file-editor-path")).toHaveTextContent("README.md");

    // Switch back to A: its README.md tab survived, with A's content once
    // its FileEditorPane remounts (per-task scoping, ADR 0004).
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    const readmeTab = screen.getByRole("tab", { name: /README\.md/ });
    readmeTab.focus();
    fireEvent.click(readmeTab);
    await flush();
    respondAll(socket, "file.read", { content: "# A" });
    await flush();
    expect(screen.getByRole("tab", { name: /README\.md/ })).toBeInTheDocument();
  });

  it("closing a file tab removes only that tab, leaving the other open base tabs intact", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    await openFileInTask(socket, TASK_A, "# A");

    fireEvent.click(screen.getByRole("button", { name: "Close README.md" }));
    await flush();

    expect(screen.queryByRole("tab", { name: /README\.md/ })).not.toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Chat" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Files" })).toBeInTheDocument();
  });

  it("a task with an errored run shows an attention dot, and selecting the task clears it", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await flush();
    respond(socket, "workspace.list", [WORKSPACE]);
    await flush();
    respond(socket, "space.list", []);
    respond(socket, "task.list", [TASK_A, TASK_B]);
    await flush();

    const erroredRun: RunSummary = {
      ID: "run-1",
      TaskID: TASK_B.ID,
      ChatID: TASK_B.ID,
      Provider: "glm",
      Prompt: "do it",
      Status: "error",
      StartedAt: "2024-01-01T00:00:00Z",
      FinishedAt: "2024-01-01T00:01:00Z",
      StopReason: "",
      Err: "boom",
      PermissionMode: "", AutoAccept: false,
      ThinkingLevel: "",
    };
    // run.list #0 is useTaskAttention's (fired on connect, before any selection).
    respond(socket, "run.list", [erroredRun]);
    await flush();

    expect(screen.getByTestId("task-attention")).toBeInTheDocument();

    // Selecting the task snapshots its terminal runs as seen -> dot clears.
    clickTaskRow(TASK_B);
    await flush();
    respondChatList(socket, TASK_B);
    await flush();
    // run.list #1 is TaskDetailPane's own fetch for the selected task.
    respond(socket, "run.list", [], 1);
    await flush();

    expect(screen.queryByTestId("task-attention")).not.toBeInTheDocument();
  });

  it("a running run with an unresolved permission request shows an attention dot", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await flush();
    respond(socket, "workspace.list", [WORKSPACE]);
    await flush();
    respond(socket, "space.list", []);
    respond(socket, "task.list", [TASK_A, TASK_B]);
    respond(socket, "run.list", [
      {
        ID: "run-2",
        TaskID: TASK_A.ID,
        ChatID: TASK_A.ID,
        Provider: "glm",
        Prompt: "do it",
        Status: "running",
        StartedAt: "2024-01-01T00:00:00Z",
        FinishedAt: null,
        StopReason: "",
        Err: "",
        PermissionMode: "", AutoAccept: false,
        ThinkingLevel: "",
      } satisfies RunSummary,
    ]);
    await flush();
    respond(socket, "run.logs", {
      runId: "run-2",
      status: "running",
      events: [{ type: "permission_request", requestId: "req-1", summary: "run a command" }],
    });
    await flush();

    // The task now renders twice (the pinned Needs-you section and the tree);
    // either copy's badge proves the attention dot.
    expect(screen.getAllByTestId("task-attention").length).toBeGreaterThan(0);
  });
});

/** Feeds one ADR-0005 notification down the socket (App holds a real WsClient per connection). */
function pushNotification(socket: FakeSocket, topic: string, payload: unknown): void {
  act(() => {
    socket.emit({ event: { topic, seq: 1, payload } } as never);
  });
}

describe("App live events", () => {
  it("a terminal run.status notification badges the task without any refetch", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);

    const sentBefore = socket.sent.length;

    // Live terminal run for unseen task B -> immediate badge, no RPC.
    pushNotification(socket, "run.status", { runId: "run-live", taskId: TASK_B.ID, status: "done" });
    await flush();

    expect(screen.getAllByTestId("task-attention").length).toBeGreaterThan(0);
    expect(socket.sent.length).toBe(sentBefore);
  });

  it("a permission.pending notification badges the task live", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);

    pushNotification(socket, "permission.pending", {
      runId: "run-p",
      taskId: TASK_A.ID,
      requestId: "req-9",
      summary: "run a command",
      options: [],
    });
    await flush();

    expect(screen.getAllByTestId("task-attention").length).toBeGreaterThan(0);
  });

  it("a task.status notification updates the status shown in the sidebar row's hover card live", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    // The lifecycle status moved off the row into its hover card (sidebar-polish S4).
    // TASK_A.Status is "active" from the fetch; the event says "done".
    const card = await openHoverCard(TASK_A.ID);
    expect(within(card).getByTestId("sidebar-task-status")).toHaveTextContent("active");

    pushNotification(socket, "task.status", { taskId: TASK_A.ID, status: "done" });
    await flush();

    expect(within(card).getByTestId("sidebar-task-status")).toHaveTextContent("done");
  });

  it("archiving the selected task moves the selection off it (UAT B-01)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_A.Title);
    const composerA = screen.getByLabelText("Prompt");
    fireEvent.change(composerA, { target: { value: "draft for A" } });

    // {task: store.Task} -- internal/wsapi/events.go taskArchivedPayload,
    // the same shape workspace-tree.ts's "task.archived" case consumes.
    pushNotification(socket, "task.archived", { task: { ...TASK_A, ArchivedAt: "2024-01-02T00:00:00Z" } });
    await flush();

    // TASK_A's pane and composer must be gone: the header names TASK_B and
    // no textarea still carries A's half-typed prompt (the landing's own
    // composer also matches aria-label "Prompt", so the draft -- which
    // only A's composer holds -- is the discriminator).
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_B.Title);
    expect(screen.queryByDisplayValue("draft for A")).not.toBeInTheDocument();
  });

  it("archiving the only task lands on the landing, not on the archived task (UAT B-01)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    fireEvent.change(screen.getByLabelText("Prompt"), { target: { value: "draft for A" } });

    pushNotification(socket, "task.archived", { task: { ...TASK_A, ArchivedAt: "2024-01-02T00:00:00Z" } });
    await flush();

    // No other live task exists, so the landing shows and A's composer
    // (matched by its draft -- the landing has a "Prompt" of its own) is
    // gone.
    expect(screen.getByTestId("home-landing")).toBeInTheDocument();
    expect(screen.queryByDisplayValue("draft for A")).not.toBeInTheDocument();
  });

  it("an empty daemon (every list RPC resolving null) renders the sidebar empty state without throwing", async () => {
    // Regression for the fresh-install crash: workspace.list answered
    // literal null and useWorkspaceTree called .map on it. Backend now
    // guarantees [], but the UI must tolerate any daemon version.
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await flush();
    expect(screen.getByText("Connected to daemon")).toBeInTheDocument();

    respond(socket, "workspace.list", null);
    await flush();
    respond(socket, "run.list", null);
    await flush();

    expect(screen.getByText("Projects")).toBeInTheDocument();
    expect(screen.getByText("Tasks")).toBeInTheDocument();
    expect(screen.getByText("No tasks yet")).toBeInTheDocument();
  });
});

describe("App keyboard shortcuts", () => {
  /** Ctrl-based combos: jsdom's navigator is not a mac, so `Mod` resolves to Ctrl. */
  function pressCtrl(key: string, code: string, extra: Record<string, unknown> = {}): void {
    fireEvent.keyDown(document, { key, code, ctrlKey: true, ...extra });
  }

  it("the tab-close x activates on Enter and on Space, closing only that tab", async () => {
    for (const key of ["Enter", " "]) {
      const socket = new FakeSocket();
      const connect = vi.fn().mockResolvedValue(new WsClient(socket));
      const view = render(<App connect={connect} />);
      await resolveSidebar(socket, [TASK_A]);
      await openFileInTask(socket, TASK_A, "# A");

      const close = screen.getByRole("button", { name: "Close README.md" });
      expect(close).not.toHaveAttribute("tabindex", "-1");
      close.focus();
      fireEvent.keyDown(close, { key });
      await flush();

      expect(screen.queryByRole("tab", { name: /README\.md/ })).not.toBeInTheDocument();
      for (const name of ["Chat", "Files"]) {
        expect(screen.getByRole("tab", { name })).toBeInTheDocument();
      }
      view.unmount();
    }
  });

  it("Ctrl+W closes the active file tab but leaves a non-closable base tab alone", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    await openFileInTask(socket, TASK_A, "# A");

    await act(async () => {
      pressCtrl("w", "KeyW");
    });
    await flush();
    expect(screen.queryByRole("tab", { name: /README\.md/ })).not.toBeInTheDocument();

    // Chat is active now and isn't closable -- the shortcut matches what
    // the strip offers, rather than being a stronger way to remove a tab.
    await act(async () => {
      pressCtrl("w", "KeyW");
    });
    await flush();
    expect(screen.getByRole("tab", { name: "Chat" })).toBeInTheDocument();
  });

  it("Ctrl+Alt+<digit> activates the tab at that position", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    expect(screen.getByRole("tab", { name: "Chat" })).toHaveAttribute("aria-selected", "true");

    // Strip order after opening Diff via "+" (only Chat is seeded now):
    // Chat, Diff. Opening it also activates it, so switch back to Chat
    // first -- otherwise the assertion below would pass even if the
    // shortcut itself did nothing.
    await openBaseTab("Diff");
    const chatTab = screen.getByRole("tab", { name: "Chat" });
    chatTab.focus();
    fireEvent.click(chatTab);
    await flush();
    expect(screen.getByRole("tab", { name: "Chat" })).toHaveAttribute("aria-selected", "true");

    await act(async () => {
      pressCtrl("2", "Digit2", { altKey: true });
    });
    await flush();
    expect(screen.getByRole("tab", { name: "Diff" })).toHaveAttribute("aria-selected", "true");

    // A digit past the end of the strip is a no-op, not a crash.
    await act(async () => {
      pressCtrl("9", "Digit9", { altKey: true });
    });
    await flush();
    expect(screen.getByRole("tab", { name: "Diff" })).toHaveAttribute("aria-selected", "true");
  });

  it("Ctrl+] and Ctrl+[ step through tasks and wrap at both ends", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    async function step(key: string, code: string, nextTask: Task): Promise<void> {
      await act(async () => {
        pressCtrl(key, code);
      });
      await flush();
      respondChatList(socket, nextTask);
      await flush();
      respondAll(socket, "run.list", []);
      await flush();
    }

    await step("]", "BracketRight", TASK_B);
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_B.Title);

    // Past the end wraps back to the first task.
    await step("]", "BracketRight", TASK_A);
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_A.Title);

    // ...and backwards wraps the other way.
    await step("[", "BracketLeft", TASK_B);
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_B.Title);
  });

  it("Ctrl+B toggles the sidebar through the registry (it moved out of the shadcn primitive's own listener)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);

    const sidebar = document.querySelector("[data-slot='sidebar']")!;
    expect(sidebar).toHaveAttribute("data-state", "expanded");

    await act(async () => {
      pressCtrl("b", "KeyB");
    });
    await flush();
    // One press, one toggle -- a double-toggle here would mean both the
    // registry and the removed primitive listener fired.
    expect(document.querySelector("[data-slot='sidebar']")).toHaveAttribute(
      "data-state",
      "collapsed",
    );

    await act(async () => {
      pressCtrl("b", "KeyB");
    });
    await flush();
    expect(document.querySelector("[data-slot='sidebar']")).toHaveAttribute(
      "data-state",
      "expanded",
    );
  });

  it("Shift+? opens the shortcuts overlay with every binding, not Settings (AC2: the old dialog is back as a read-only overlay)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);

    expect(screen.queryByTestId("settings-screen")).not.toBeInTheDocument();
    await act(async () => {
      fireEvent.keyDown(document, { key: "?", code: "Slash", shiftKey: true });
    });
    await flush();

    const dialog = screen.getByRole("dialog", { name: "Keyboard shortcuts" });
    // jsdom is not a desktop build: the web-only rows render.
    expect(within(dialog).getAllByTestId("shortcut-row")).toHaveLength(
      platformBindings(SHORTCUT_BINDINGS, false, false).length,
    );
    // Read-only: no rebind/reset controls and no Scope column.
    expect(within(dialog).queryByRole("button", { name: /Change shortcut for/ })).not.toBeInTheDocument();
    expect(within(dialog).queryByRole("button", { name: /Record a chord for/ })).not.toBeInTheDocument();

    // "Customize in Settings" closes the overlay and deep-links the rebindable section.
    fireEvent.click(within(dialog).getByRole("button", { name: "Customize in Settings" }));
    await flush();
    expect(screen.queryByRole("dialog", { name: "Keyboard shortcuts" })).not.toBeInTheDocument();
    expect(screen.getByTestId("settings-section-shortcuts")).toBeInTheDocument();
  });

  it("with a task selected, ? opens the overlay over the task view without unmounting it (AC2)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    const paneBefore = screen.getByTestId("primary-pane");
    await act(async () => {
      fireEvent.keyDown(document, { key: "?", code: "Slash", shiftKey: true });
    });
    await flush();

    expect(screen.getByRole("dialog", { name: "Keyboard shortcuts" })).toBeInTheDocument();
    // Same DOM node: the task view stayed mounted underneath the overlay.
    expect(screen.getByTestId("primary-pane")).toBe(paneBefore);
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_A.Title);
  });

  it("? typed into the composer inserts ? and does not open the overlay (AC2)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    const composer = screen.getByLabelText("Prompt");
    composer.focus();
    fireEvent.change(composer, { target: { value: "what?" } });
    fireEvent.keyDown(composer, { key: "?", code: "Slash", shiftKey: true });
    await flush();

    expect(screen.queryByRole("dialog", { name: "Keyboard shortcuts" })).not.toBeInTheDocument();
    expect(screen.getByLabelText("Prompt")).toHaveValue("what?");
  });

  it("Mod+, opens Settings on its default section, not the Shortcuts one a prior 'Customize in Settings' left behind", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);

    await act(async () => {
      fireEvent.keyDown(document, { key: "?", code: "Slash", shiftKey: true });
    });
    await flush();
    fireEvent.click(screen.getByRole("button", { name: "Customize in Settings" }));
    await flush();
    expect(screen.getByTestId("settings-section-shortcuts")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("settings-close-button"));
    await flush();

    await act(async () => {
      pressCtrl(",", "Comma");
    });
    await flush();

    // General is the default section since the run-config IA nav regroup.
    expect(screen.getByTestId("settings-section-general")).toBeInTheDocument();
    expect(screen.queryByTestId("settings-section-shortcuts")).not.toBeInTheDocument();
  });
});

describe("App command palette", () => {
  function openPalette(): void {
    fireEvent.keyDown(document, { key: "k", code: "KeyK", ctrlKey: true });
  }

  function rowTitles(): string[] {
    return screen
      .queryAllByTestId("command-palette-row")
      .map((r) => r.querySelector("span span")?.textContent ?? "");
  }

  it("Ctrl+K opens a palette carrying every shell source: tasks, workspaces, tabs and actions", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);

    await act(async () => {
      openPalette();
    });
    await flush();

    const titles = rowTitles();
    expect(titles).toContain(TASK_A.Title);
    expect(titles).toContain(TASK_B.Title);
    // A workspace lands on its first task; with no task selected there are
    // no tab entries yet, but the sidebar's own registered actions are there.
    expect(titles).toContain(WORKSPACE.Title);
    expect(titles).toContain("New workspace");
    expect(titles).toContain("Settings: Providers");
    expect(titles).toContain("Cycle theme");
  });

  it("a task row's subtitle is its project name, not the branch slug, and the slug still finds it", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [{ ...TASK_A, Branch: "smind/task-slug-xyz" }, TASK_B]);

    await act(async () => {
      openPalette();
    });
    await flush();

    const row = screen.getAllByTestId("command-palette-row").find((r) => r.textContent?.includes(TASK_A.Title));
    expect(row).toBeDefined();
    expect(row).toHaveTextContent(WORKSPACE.Title);
    expect(row).not.toHaveTextContent("smind/task-slug-xyz");

    fireEvent.change(screen.getByTestId("command-palette-input"), { target: { value: "task-slug-xyz" } });
    await flush();
    expect(rowTitles()).toContain(TASK_A.Title);
  });

  it("typing 'open settings' finds the Open settings command first and running it opens Settings (B-04)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);

    await act(async () => {
      openPalette();
    });
    await flush();

    const input = screen.getByTestId("command-palette-input");
    fireEvent.change(input, { target: { value: "open settings" } });
    await flush();
    expect(rowTitles()[0]).toBe("Open settings");

    expect(screen.queryByTestId("settings-screen")).not.toBeInTheDocument();
    await act(async () => {
      fireEvent.keyDown(input, { key: "Enter" });
    });
    await flush();
    expect(screen.getByTestId("settings-screen")).toBeInTheDocument();
  });

  it("running a task entry selects that task", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);

    await act(async () => {
      openPalette();
    });
    await flush();

    const input = screen.getByTestId("command-palette-input");
    fireEvent.change(input, { target: { value: TASK_B.Title } });
    await act(async () => {
      fireEvent.keyDown(input, { key: "Enter" });
    });
    await flush();
    respondChatList(socket, TASK_B);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    expect(screen.queryByTestId("command-palette")).not.toBeInTheDocument();
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_B.Title);
  });

  it("with a task selected, an Open <tab> entry activates that tab", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    expect(screen.getByRole("tab", { name: "Chat" })).toHaveAttribute("aria-selected", "true");

    await act(async () => {
      openPalette();
    });
    await flush();
    const input = screen.getByTestId("command-palette-input");
    fireEvent.change(input, { target: { value: "Open Diff" } });
    await act(async () => {
      fireEvent.keyDown(input, { key: "Enter" });
    });
    await flush();

    expect(screen.getByRole("tab", { name: "Diff" })).toHaveAttribute("aria-selected", "true");
  });

  it("lists the selected task's changed files, and opening one opens its editor tab", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    // ShellCommands' task.files fetch for the newly selected task.
    respondAll(socket, "task.files", {
      files: [{ path: "src/main.go", status: "modified", staged: false }],
    });
    await flush();

    await act(async () => {
      openPalette();
    });
    await flush();
    const input = screen.getByTestId("command-palette-input");
    fireEvent.change(input, { target: { value: "main.go" } });
    expect(rowTitles()).toContain("main.go");

    await act(async () => {
      fireEvent.keyDown(input, { key: "Enter" });
    });
    await flush();
    respondAll(socket, "file.read", { content: "package main" });
    await flush();

    expect(screen.getByRole("tab", { name: /main\.go/ })).toBeInTheDocument();
  });

  it("a task.files failure still leaves the palette usable", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    for (const env of socket.sent.filter((e) => e.method === "task.files")) {
      if (env.id) socket.emit({ id: env.id, error: { message: "no worktree" } });
    }
    await flush();

    await act(async () => {
      openPalette();
    });
    await flush();
    expect(screen.getByTestId("command-palette")).toBeInTheDocument();
    expect(rowTitles()).toContain(TASK_A.Title);
  });

  // ADR-0042 fixtures: one task panel and one sidebar panel from the same plugin.
  const PLUGIN_PANELS = {
    panels: [
      { plugin: "acme", id: "hello", title: "Hello", where: "task", ui: 1 },
      { plugin: "acme", id: "about", title: "About", where: "sidebar", ui: 1 },
    ],
    sidebar: [{ plugin: "acme", id: "about", title: "About", opens: "about" }],
  };

  it("TestSidebarAndPalette_ContributionsRegister: panels land as a sidebar row and palette entries; opening one with a task opens its tab", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    respondAll(socket, "plugin.panels", PLUGIN_PANELS);
    await flush();

    // The sidebar entry (where: "sidebar") is its own row, opening the panel id it names.
    const row = screen.getByTestId("sidebar-plugin-item");
    expect(row).toHaveTextContent("About");
    expect(row).toHaveAttribute("data-plugin", "acme");
    expect(row).toHaveAttribute("data-panel", "about");

    // Every panel, any `where`, is a palette entry under the Plugins group.
    await act(async () => {
      openPalette();
    });
    await flush();
    expect(screen.getAllByTestId("command-palette-group").map((g) => g.textContent)).toContain("Plugins");
    expect(rowTitles()).toContain("Open Hello");
    expect(rowTitles()).toContain("Open About");

    // With a task selected, "Open Hello" opens (and activates) its plugin tab.
    const input = screen.getByTestId("command-palette-input");
    fireEvent.change(input, { target: { value: "Open Hello" } });
    await act(async () => {
      fireEvent.keyDown(input, { key: "Enter" });
    });
    await flush();

    expect(screen.getByRole("tab", { name: "Hello" })).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByTestId("plugin-page")).not.toBeInTheDocument();
  });

  it("TestPluginPanel_NoTask_OpensPage: with no task selected, a palette panel entry opens the full page, and back returns to the shell", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    respondAll(socket, "plugin.panels", PLUGIN_PANELS);
    await flush();

    await act(async () => {
      openPalette();
    });
    await flush();
    const input = screen.getByTestId("command-palette-input");
    fireEvent.change(input, { target: { value: "Open Hello" } });
    await act(async () => {
      fireEvent.keyDown(input, { key: "Enter" });
    });
    await flush();

    expect(screen.getByTestId("plugin-page")).toBeInTheDocument();
    expect(screen.getByTestId("plugin-page-title")).toHaveTextContent("Hello");
    const pane = screen.getByTestId("plugin-panel-pane");
    expect(pane).toHaveAttribute("data-plugin", "acme");
    expect(pane).toHaveAttribute("data-panel", "hello");

    fireEvent.click(screen.getByTestId("plugin-page-back"));
    await flush();
    expect(screen.queryByTestId("plugin-page")).not.toBeInTheDocument();
  });
});

describe("App routing", () => {
  /** Simulates the browser firing hashchange for a URL edit or back/forward -- jsdom's own auto-fire timing under fake timers isn't something a test should depend on. */
  function navigateHash(hash: string): void {
    window.location.hash = hash;
    window.dispatchEvent(new Event("hashchange"));
  }

  it("mounting at a task URL selects that task and its active tab", async () => {
    window.location.hash = `#/workspace/${WORKSPACE.ID}/task/${TASK_B.ID}/diff`;
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);
    // The restore effect's own selectTask -> TaskDetailPane mount fetch.
    respondChatList(socket, TASK_B);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    // The route's tab is "diff", so Radix's own unmount-inactive-content
    // behavior means the Chat pane (and its task-title heading) isn't
    // rendered at all -- the sidebar's own active-row marker is what
    // stands in for "this task got selected" here.
    expect(
      document.querySelector(`[data-testid="sidebar-task-row"][data-task-id="${TASK_B.ID}"]`),
    ).toHaveAttribute("data-active", "true");
    expect(screen.getByRole("tab", { name: "Diff" })).toHaveAttribute("aria-selected", "true");
  });

  it("mounting at the short task URL (a task window's first URL) selects that task", async () => {
    window.location.hash = `#/task/${TASK_B.ID}`;
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);
    respondChatList(socket, TASK_B);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    expect(
      document.querySelector(`[data-testid="sidebar-task-row"][data-task-id="${TASK_B.ID}"]`),
    ).toHaveAttribute("data-active", "true");
    // The task was not left half-selected by an unknown route kind: no "Task not found".
    expect(screen.queryByTestId("task-not-found")).toBeNull();
  });

  it("selecting a task updates the URL, and switching tabs updates it again", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    const defaultChatId = defaultChatFor(TASK_A).ID;
    expect(window.location.hash).toBe(
      `#/workspace/${WORKSPACE.ID}/task/${TASK_A.ID}/chat/${defaultChatId}`,
    );

    // Diff isn't seeded any more (dogfood default-tabs fix); opening it
    // via "+" already updates the URL once...
    await openBaseTab("Diff");
    expect(window.location.hash).toBe(`#/workspace/${WORKSPACE.ID}/task/${TASK_A.ID}/diff`);

    // ...switching back to Chat and forward to Diff again proves it's the
    // click, not just the open, that drives the URL.
    const chatTab = screen.getByRole("tab", { name: "Chat" });
    chatTab.focus();
    fireEvent.click(chatTab);
    await flush();
    expect(window.location.hash).toBe(
      `#/workspace/${WORKSPACE.ID}/task/${TASK_A.ID}/chat/${defaultChatId}`,
    );

    const diffTab = screen.getByRole("tab", { name: "Diff" });
    diffTab.focus();
    fireEvent.click(diffTab);
    await flush();
    expect(window.location.hash).toBe(`#/workspace/${WORKSPACE.ID}/task/${TASK_A.ID}/diff`);
  });

  it("a file tab's URL round-trips its path", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    await openFileInTask(socket, TASK_A, "# A");

    expect(window.location.hash).toBe(
      `#/workspace/${WORKSPACE.ID}/task/${TASK_A.ID}/file/README.md`,
    );
  });

  it("back (a hashchange to an earlier URL) re-selects that task", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    const taskAHash = window.location.hash;

    clickTaskRow(TASK_B);
    await flush();
    respondChatList(socket, TASK_B);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_B.Title);

    await act(async () => {
      navigateHash(taskAHash);
    });
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_A.Title);
  });

  it("a URL naming a task task.list doesn't return lands on the not-found state without throwing", async () => {
    window.location.hash = `#/workspace/${WORKSPACE.ID}/task/999/chat/1`;
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    expect(() => render(<App connect={connect} />)).not.toThrow();
    await resolveSidebar(socket, [TASK_A]);
    await flush();

    expect(screen.getByTestId("task-not-found")).toBeInTheDocument();
  });

  it("mounting at a task URL that doesn't exist shows the not-found state and clears the stale hash (UAT B-02)", async () => {
    window.location.hash = `#/workspace/${WORKSPACE.ID}/task/99999/chat/1`;
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    await flush();

    const notFound = screen.getByTestId("task-not-found");
    expect(notFound).toHaveTextContent("Task 99999 not found");
    expect(window.location.hash).not.toContain("99999");
    fireEvent.click(within(notFound).getByRole("button", { name: /back/i }));
    await flush();
    expect(screen.queryByTestId("task-not-found")).not.toBeInTheDocument();
    expect(screen.getByTestId("home-landing")).toBeInTheDocument();
  });

  it("changing the hash to a nonexistent task while one is selected clears the selection (UAT B-02)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_A.Title);

    await act(async () => {
      navigateHash(`#/workspace/${WORKSPACE.ID}/task/99999/chat/1`);
    });
    await flush();

    expect(screen.getByTestId("task-not-found")).toHaveTextContent("Task 99999 not found");
    expect(screen.queryByText(TASK_A.Title, { selector: '[data-testid="app-header-title"]' })).not.toBeInTheDocument();
    expect(window.location.hash).not.toContain("99999");
  });

  it("shows the landing when no task is selected", async () => {
    window.location.hash = "";
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    await flush();

    expect(screen.getByTestId("home-landing")).toBeInTheDocument();
    expect(GREETINGS[greetingBucket(new Date().getHours())]).toContain(screen.getByRole("heading", { level: 1 }).textContent);
  });

  it("opening two file tabs, remounting the app, restores both and the active one", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    const first = render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    // Files isn't seeded any more (dogfood default-tabs fix) -- open it
    // once via "+"; picking a.md switches the active tab away from Files
    // (Radix unmounts the inactive pane), so Files has to be reselected
    // before the second pick -- refetching file.list each time, same as a
    // real remount.
    await openBaseTab("Files");
    respondAll(socket, "file.list", [
      { name: "a.md", isDir: false, size: 1 },
      { name: "b.md", isDir: false, size: 1 },
    ]);
    await flush();
    fireEvent.click(document.querySelector(`[data-testid="file-row"][data-path="a.md"]`)!);
    await flush();
    respondAll(socket, "file.read", { content: "# a.md" });
    await flush();

    // Radix activates a tab on mousedown (or on focus, in its default
    // "automatic" mode) -- not on click.
    const filesTab = screen.getByRole("tab", { name: "Files" });
    fireEvent.mouseDown(filesTab, { button: 0 });
    await flush();
    respondAll(socket, "file.list", [
      { name: "a.md", isDir: false, size: 1 },
      { name: "b.md", isDir: false, size: 1 },
    ]);
    await flush();
    fireEvent.click(document.querySelector(`[data-testid="file-row"][data-path="b.md"]`)!);
    await flush();
    respondAll(socket, "file.read", { content: "# b.md" });
    await flush();
    expect(screen.getByRole("tab", { name: /b\.md/ })).toHaveAttribute("aria-selected", "true");
    first.unmount();

    // A fresh mount, socket and connect -- as a real reload produces --
    // against the same localStorage and location.hash.
    const socket2 = new FakeSocket();
    const connect2 = vi.fn().mockResolvedValue(new WsClient(socket2));
    render(<App connect={connect2} />);
    await resolveSidebar(socket2, [TASK_A]);
    respondChatList(socket2, TASK_A);
    await flush();
    respondAll(socket2, "run.list", []);
    await flush();
    respondAll(socket2, "file.read", { content: "# b.md" });
    await flush();

    expect(screen.getByRole("tab", { name: /a\.md/ })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /b\.md/ })).toHaveAttribute("aria-selected", "true");
  });
});

describe("App composer focus after creating a task (UAT A-11)", () => {
  const CREATED: Task = { ...TASK, ID: 7, Title: "Brand new", Branch: "brand-new" };

  async function createViaDialog(socket: FakeSocket): Promise<void> {
    fireEvent.mouseEnter(screen.getByTestId("sidebar-workspace-row").parentElement!);
    await flush();
    fireEvent.pointerDown(screen.getByTestId("sidebar-workspace-actions-trigger"), { button: 0, ctrlKey: false });
    await flush();
    fireEvent.click(screen.getByText("Add task"));
    await flush();
    fireEvent.change(screen.getByLabelText("Title"), { target: { value: "Brand new" } });
    fireEvent.click(screen.getByRole("button", { name: "Create task" }));
    await flush();
    respond(socket, "task.create", CREATED);
    await flush();
    respondAll(socket, "task.list", [TASK_A, CREATED]);
    respondChatList(socket, CREATED);
    await flush();
    respondAll(socket, "run.list", []);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(500);
    });
  }

  it("focuses the Prompt textarea once the task pane mounts after the dialog closes", async () => {
    const socket = new FakeSocket();
    render(<App connect={vi.fn().mockResolvedValue(new WsClient(socket))} />);
    await resolveSidebar(socket, [TASK_A]);
    await createViaDialog(socket);

    expect(screen.getByLabelText("Prompt")).toHaveFocus();
  });

  it("does not move focus to the composer when a sidebar task row is merely clicked", async () => {
    const socket = new FakeSocket();
    render(<App connect={vi.fn().mockResolvedValue(new WsClient(socket))} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(500);
    });

    expect(screen.getByLabelText("Prompt")).not.toHaveFocus();
  });
});

describe("App sidebar resize", () => {
  afterEach(() => {
    window.localStorage.clear();
  });

  it("renders a drag handle between the sidebar and the content", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);

    expect(screen.getByTestId("sidebar-resize-handle")).toBeInTheDocument();
  });

  it("toggling the sidebar retargets the panel's width var and keeps the transition (no handle on the icon rail)", async () => {
    // jsdom never lays anything out, so assert the contract the CSS
    // transition relies on: the panel flips `data-collapsed` (which swaps
    // its width from --sidebar-width to --sidebar-width-icon) and keeps the
    // ease-out width transition class; the handle only exists when open.
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    const { container } = render(<App connect={connect} />);
    await resolveSidebar(socket);

    const panel = container.querySelector('[data-slot="sidebar-panel"]') as HTMLElement;
    const sidebar = document.querySelector('[data-slot="sidebar"]');
    expect(sidebar).toHaveAttribute("data-state", "expanded");
    expect(panel).not.toHaveAttribute("data-collapsed");
    expect(panel.className).toContain("w-[min(var(--sidebar-width),50%)]");
    expect(panel.className).toContain("transition-[width]");
    expect(panel.className).toContain("duration-200");
    expect(panel.className).toContain("ease-out");
    expect(panel.className).toContain("motion-reduce:transition-none");
    expect(panel.className).toContain("data-[collapsed]:w-(--sidebar-width-icon)");
    expect(screen.getByTestId("sidebar-resize-handle")).toBeInTheDocument();

    await act(async () => {
      fireEvent.keyDown(document, { key: "b", code: "KeyB", ctrlKey: true });
    });
    await flush();

    expect(sidebar).toHaveAttribute("data-state", "collapsed");
    expect(panel).toHaveAttribute("data-collapsed");
    expect(screen.queryByTestId("sidebar-resize-handle")).not.toBeInTheDocument();

    await act(async () => {
      fireEvent.keyDown(document, { key: "b", code: "KeyB", ctrlKey: true });
    });
    await flush();

    expect(sidebar).toHaveAttribute("data-state", "expanded");
    expect(panel).not.toHaveAttribute("data-collapsed");
    expect(screen.getByTestId("sidebar-resize-handle")).toBeInTheDocument();
  });

  it("dragging the handle commits the width once on release, and a release below the snap width collapses without losing the width", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    const { container } = render(<App connect={connect} />);
    await resolveSidebar(socket);

    const wrapper = container.querySelector('[data-slot="sidebar-wrapper"]') as HTMLElement;
    const handle = screen.getByTestId("sidebar-resize-handle");
    expect(handle).toHaveAttribute("aria-valuenow", "256");

    fireEvent.pointerDown(handle, { button: 0, clientX: 256, pointerId: 1 });
    fireEvent.pointerUp(handle, { clientX: 320, pointerId: 1 });
    expect(handle).toHaveAttribute("aria-valuenow", "320");
    expect(wrapper.style.getPropertyValue("--sidebar-width")).toBe("320px");
    expect(window.localStorage.getItem("smind:sidebar-width")).toBe("320");

    fireEvent.pointerDown(handle, { button: 0, clientX: 320, pointerId: 1 });
    fireEvent.pointerUp(handle, { clientX: 100, pointerId: 1 });
    expect(document.querySelector('[data-slot="sidebar"]')).toHaveAttribute("data-state", "collapsed");
    expect(wrapper.style.getPropertyValue("--sidebar-width")).toBe("320px");
    expect(window.localStorage.getItem("smind:sidebar-width")).toBe("320");
  });

  it("a fresh mount reads the sidebar width back from persistence (simulating a reload after a previous resize)", async () => {
    // Simulates "the user dragged the sidebar to 300px, then reloaded" --
    // useSidebarWidth (see its own dedicated test for the clamp/persist
    // logic in isolation) reads this back instead of the default on mount.
    window.localStorage.setItem("smind:sidebar-width", "300");
    reloadAllPreferenceStores(); // the width is a store now: re-read what a "previous session" left in storage

    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    const { container } = render(<App connect={connect} />);
    await resolveSidebar(socket);

    const wrapper = container.querySelector('[data-slot="sidebar-wrapper"]') as HTMLElement | null;
    expect(wrapper).not.toBeNull();
    expect(wrapper!.style.getPropertyValue("--sidebar-width")).toBe("300px");
  });

  it("a persisted width past the max bound still clamps on read-back, never rendering wider than SIDEBAR_MAX_WIDTH", async () => {
    window.localStorage.setItem("smind:sidebar-width", "999999");
    reloadAllPreferenceStores();

    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    const { container } = render(<App connect={connect} />);
    await resolveSidebar(socket);

    const wrapper = container.querySelector('[data-slot="sidebar-wrapper"]') as HTMLElement | null;
    expect(wrapper!.style.getPropertyValue("--sidebar-width")).toBe("512px");
  });
});

describe("App quick-open (Item 18)", () => {
  it("Ctrl+P opens quick-open for the selected task, and Enter opens the chosen file as a tab", async () => {
    vi.stubGlobal("navigator", { ...navigator, platform: "Linux x86_64" });
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);

    clickTaskRow(TASK);
    await flush();
    respondChatList(socket, TASK);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    fireEvent.keyDown(document, { key: "p", ctrlKey: true });
    await flush();

    expect(screen.getByTestId("quick-open")).toBeInTheDocument();
    respond(socket, "task.searchIndex", { paths: ["README.md", "src/main.go"] });
    await flush();

    fireEvent.change(screen.getByTestId("quick-open-input"), { target: { value: "main" } });
    await flush();
    fireEvent.keyDown(screen.getByTestId("quick-open-input"), { key: "Enter" });
    await flush();

    expect(screen.queryByTestId("quick-open")).not.toBeInTheDocument();
    expect(screen.getByRole("tab", { name: /main\.go/ })).toBeInTheDocument();

    vi.unstubAllGlobals();
  });

  it("does not open before any task is selected", async () => {
    vi.stubGlobal("navigator", { ...navigator, platform: "Linux x86_64" });
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);

    fireEvent.keyDown(document, { key: "p", ctrlKey: true });
    await flush();

    expect(screen.queryByTestId("quick-open")).not.toBeInTheDocument();

    vi.unstubAllGlobals();
  });
});

describe("App splits (Item 6)", () => {
  it("the \"Split\" menu lists all 4 directions (Item 7)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    await openBaseTab("Diff");

    const trigger = screen.getByRole("button", { name: "Split Diff" });
    trigger.focus();
    fireEvent.keyDown(trigger, { key: "Enter" });
    await flush();

    expect(screen.getByTestId("workspace-tab-split-left")).toBeInTheDocument();
    expect(screen.getByTestId("workspace-tab-split-right")).toBeInTheDocument();
    expect(screen.getByTestId("workspace-tab-split-up")).toBeInTheDocument();
    expect(screen.getByTestId("workspace-tab-split-down")).toBeInTheDocument();
  });

  it("the file explorer's \"Open to side\" action opens directly into a new side pane -- a genuinely different placement than the row's own \"prefer\" click", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    // No side pane yet -- proves this isn't just "prefer" collapsing to
    // primary because none exists.
    expect(screen.queryByTestId("side-pane")).not.toBeInTheDocument();

    await openBaseTab("Files");
    respondAll(socket, "file.list", [{ name: "README.md", isDir: false, size: 1 }]);
    await flush();

    fireEvent.contextMenu(screen.getByTestId("file-row"));
    fireEvent.click(screen.getByTestId("file-menu-open-to-side"));
    await flush();
    respondAll(socket, "file.read", { content: "# A" });
    await flush();

    const sidePane = screen.getByTestId("side-pane");
    expect(within(sidePane).getByRole("tab", { name: /README\.md/ })).toBeInTheDocument();
    expect(screen.getByTestId("file-editor-path")).toHaveTextContent("README.md");

    // Primary keeps its own tabs -- the file did not also land there.
    const primaryPane = screen.getByTestId("primary-pane");
    expect(within(primaryPane).queryByRole("tab", { name: /README\.md/ })).not.toBeInTheDocument();
  });

  it("a tool-call's file click-through prefers an already-open side pane over primary", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    // TaskDetailPane mounts for "Chat" (the default active tab) and fires
    // its own run.list here; left unanswered on purpose -- switching to
    // Files below unmounts it before it resolves, which use-run-timeline's
    // own cancellation guard already covers, and a fresh one is fetched
    // once Chat is reactivated below.

    await openBaseTab("Files");
    respondAll(socket, "file.list", [{ name: "README.md", isDir: false, size: 1 }]);
    await flush();
    fireEvent.contextMenu(screen.getByTestId("file-row"));
    fireEvent.click(screen.getByTestId("file-menu-open-to-side"));
    await flush();
    respondAll(socket, "file.read", { content: "# A" });
    await flush();

    // Back to Chat -- a fresh TaskDetailPane mount, with a run carrying a
    // file-naming tool call.
    const chatTab = screen.getByRole("tab", { name: "Chat" });
    chatTab.focus();
    fireEvent.click(chatTab);
    await flush();

    const doneRun: RunSummary = {
      ID: "run-1",
      TaskID: TASK_A.ID,
      ChatID: TASK_A.ID,
      Provider: "claude-native",
      Prompt: "read the file",
      Status: "done",
      StartedAt: "2024-01-01T00:00:00Z",
      FinishedAt: "2024-01-01T00:00:05Z",
      StopReason: "end_turn",
      Err: "",
      PermissionMode: "", AutoAccept: false,
      ThinkingLevel: "",
    };
    // run.list #0 is useTaskAttention's (on connect); #1 is the first,
    // abandoned "Chat" mount; the composer chip's shared run-list read is one more, so answer them all.
    respondAll(socket, "run.list", [doneRun]);
    await flush();

    const logs: RunLogsResult = {
      runId: "run-1",
      status: "done",
      stopReason: "end_turn",
      events: [
        {
          type: "tool_call",
          toolCallId: "t1",
          toolName: "Read",
          status: "success",
          input: { file_path: "/tmp/a/internal/a.go" },
        },
      ],
    };
    respond(socket, "run.logs", logs);
    await flush();

    fireEvent.click(screen.getByTestId("tool-call-open-path"));
    await flush();
    respondAll(socket, "file.read", { content: "package internal" });
    await flush();

    const sidePane = screen.getByTestId("side-pane");
    expect(within(sidePane).getByRole("tab", { name: /a\.go/ })).toBeInTheDocument();
    expect(within(sidePane).getByRole("tab", { name: /README\.md/ })).toBeInTheDocument();

    const primaryPane = screen.getByTestId("primary-pane");
    expect(within(primaryPane).queryByRole("tab", { name: /a\.go/ })).not.toBeInTheDocument();
  });

  it("moving a terminal tab to the side pane detaches without stopping it -- no terminal.close, no second terminal.create -- the App-level scenario Item 6's side-dock commit (59617f8) promised in a follow-up commit that was never written", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    // Terminal isn't seeded any more (dogfood default-tabs fix); opening
    // it force-mounts (Item 20) independent of which tab ends up active.
    await openBaseTab("Terminal");

    respond(socket, "terminal.list", []);
    await flush();
    respond(socket, "terminal.create", { terminalId: "term-1" });
    await flush();
    respond(socket, "terminal.attach", { terminalId: "term-1" });
    await flush();

    expect(socket.sent.filter((e) => e.method === "terminal.create")).toHaveLength(1);

    await splitTabRight("Terminal");

    // The pane remounts fresh in the side dock's own <Tabs> root, which
    // re-runs TerminalPane's list-then-attach effect exactly like a
    // reconnect: it must find its own still-running session and reattach
    // to it, never spawn a fresh one.
    const relistedSessions: TerminalSessionStatus[] = [
      { ID: "term-1", TaskID: TASK_A.ID, StartedAt: "2024-01-01T00:00:00Z", Status: "running", ClosedAt: null },
    ];
    respond(socket, "terminal.list", relistedSessions, 1);
    await flush();
    respond(socket, "terminal.attach", { terminalId: "term-1" }, 1);
    await flush();

    expect(socket.sent.some((e) => e.method === "terminal.close")).toBe(false);
    expect(socket.sent.filter((e) => e.method === "terminal.create")).toHaveLength(1);

    const sidePane = screen.getByTestId("side-pane");
    expect(within(sidePane).getByRole("tab", { name: "Terminal" })).toBeInTheDocument();
  });

  it("splitting twice creates a third pane, each retaining its own independent tab state (Item 4)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    // TASK_B, not TASK_A -- this opens a fresh terminal tab and expects a
    // genuine terminal.create, which a taskId=1 terminal tab (TASK_A's)
    // wouldn't get if an earlier test in this file already bound
    // "1:terminal" to a session id (lib/terminal-sessions.ts's bindings
    // map isn't reset between tests in this file).
    await resolveSidebar(socket, [TASK_B]);

    clickTaskRow(TASK_B);
    await flush();
    respondChatList(socket, TASK_B);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    // First split: Diff moves out of the default pane into a second pane.
    await openBaseTab("Diff");
    await splitTabRight("Diff");

    const primaryPane = screen.getByTestId("primary-pane");

    // Second split, from the default pane again: open Terminal there,
    // then split it into its own (third) pane.
    const newTabTrigger = within(primaryPane).getByTestId("tabs-new-tab");
    newTabTrigger.focus();
    fireEvent.keyDown(newTabTrigger, { key: "Enter" });
    await flush();
    fireEvent.click(screen.getByRole("menuitem", { name: "Open Terminal" }));
    await flush();
    respond(socket, "terminal.list", []);
    await flush();
    respond(socket, "terminal.create", { terminalId: "term-1" });
    await flush();
    respond(socket, "terminal.attach", { terminalId: "term-1" });
    await flush();

    const splitTerminalTrigger = within(primaryPane).getByRole("button", { name: "Split Terminal" });
    splitTerminalTrigger.focus();
    fireEvent.keyDown(splitTerminalTrigger, { key: "Enter" });
    await flush();
    fireEvent.click(screen.getByTestId("workspace-tab-split-down"));
    await flush();

    // The second split wraps the default pane's own tree position in a new
    // group (a pane converting to a group at that spot), so its Tabs root
    // remounts fresh -- re-query it rather than reuse the pre-split node.
    const finalPrimaryPane = screen.getByTestId("primary-pane");

    // Three independent panes now exist -- the fixed primary-pane/side-pane
    // testids only tell the common 0-or-1-split case apart, so the third
    // pane is targeted via data-pane-id instead.
    const allPanes = Array.from(document.querySelectorAll("[data-pane-id]"));
    expect(allPanes).toHaveLength(3);

    const diffPane = allPanes.find((el) => within(el as HTMLElement).queryByRole("tab", { name: "Diff" }));
    const terminalPane = allPanes.find((el) => within(el as HTMLElement).queryByRole("tab", { name: "Terminal" }));
    expect(diffPane).toBeDefined();
    expect(terminalPane).toBeDefined();
    expect(diffPane).not.toBe(terminalPane);
    expect(diffPane).not.toBe(finalPrimaryPane);
    expect(terminalPane).not.toBe(finalPrimaryPane);

    // Each pane really is independent -- neither Diff nor Terminal leaked
    // back into the default pane, which kept only Chat.
    expect(within(finalPrimaryPane).getByRole("tab", { name: "Chat" })).toBeInTheDocument();
    expect(within(finalPrimaryPane).queryByRole("tab", { name: "Diff" })).not.toBeInTheDocument();
    expect(within(finalPrimaryPane).queryByRole("tab", { name: "Terminal" })).not.toBeInTheDocument();
  });

  it("with 3 panes open, each pane's own \"+\" -> \"Open Files\" lands the new tab in that exact pane, not whichever non-default pane the old \"side\" sentinel would have picked first (Item 9)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_C]);

    clickTaskRow(TASK_C);
    await flush();
    respondChatList(socket, TASK_C);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    // Same 2-splits-deep fixture shape as Item 4's 3-pane test: Diff moves
    // into a second pane (splitRight), then Terminal moves into a third
    // (splitDown from the default pane again).
    await openBaseTab("Diff");
    await splitTabRight("Diff");

    const primaryPane = screen.getByTestId("primary-pane");
    const newTabTrigger = within(primaryPane).getByTestId("tabs-new-tab");
    newTabTrigger.focus();
    fireEvent.keyDown(newTabTrigger, { key: "Enter" });
    await flush();
    fireEvent.click(screen.getByRole("menuitem", { name: "Open Terminal" }));
    await flush();
    respond(socket, "terminal.list", []);
    await flush();
    respond(socket, "terminal.create", { terminalId: "term-1" });
    await flush();
    respond(socket, "terminal.attach", { terminalId: "term-1" });
    await flush();

    const splitTerminalTrigger = within(primaryPane).getByRole("button", { name: "Split Terminal" });
    splitTerminalTrigger.focus();
    fireEvent.keyDown(splitTerminalTrigger, { key: "Enter" });
    await flush();
    fireEvent.click(screen.getByTestId("workspace-tab-split-down"));
    await flush();

    const finalPrimaryPane = screen.getByTestId("primary-pane");
    const allPanes = Array.from(document.querySelectorAll("[data-pane-id]"));
    expect(allPanes).toHaveLength(3);
    const diffPane = allPanes.find((el) => within(el as HTMLElement).queryByRole("tab", { name: "Diff" }))!;
    const terminalPane = allPanes.find((el) => within(el as HTMLElement).queryByRole("tab", { name: "Terminal" }))!;
    expect(diffPane).toBeDefined();
    expect(terminalPane).toBeDefined();

    // Files hasn't been opened anywhere yet -- open it from the Diff
    // pane's own "+", which under the old "side" sentinel would have
    // landed in whichever non-default pane collectAllPanes lists first
    // (the terminal pane, per this tree's DFS order), not necessarily the
    // one whose "+" was actually clicked.
    const diffPaneNewTabTrigger = within(diffPane as HTMLElement).getByTestId("tabs-new-tab");
    diffPaneNewTabTrigger.focus();
    fireEvent.keyDown(diffPaneNewTabTrigger, { key: "Enter" });
    await flush();
    fireEvent.click(screen.getByRole("menuitem", { name: "Open Files" }));
    await flush();
    respondAll(socket, "file.list", []);
    await flush();

    expect(within(diffPane as HTMLElement).getByRole("tab", { name: "Files" })).toBeInTheDocument();
    expect(within(terminalPane as HTMLElement).queryByRole("tab", { name: "Files" })).not.toBeInTheDocument();
    expect(within(finalPrimaryPane).queryByRole("tab", { name: "Files" })).not.toBeInTheDocument();
  });
});

describe("App pane focus and pane/tab keyboard actions (Item 6)", () => {
  /** Every pane's outer wrapper, keyed by its data-pane-id. */
  function panesById(): Record<string, HTMLElement> {
    const result: Record<string, HTMLElement> = {};
    for (const el of Array.from(document.querySelectorAll<HTMLElement>("[data-pane-id]"))) {
      result[el.dataset.paneId!] = el;
    }
    return result;
  }

  /** The pane id currently carrying the visible focused-pane ring, or null if there's only one pane (no ring shown). */
  function focusedPaneId(): string | null {
    const focused = screen.queryByTestId("pane-focused");
    return focused?.querySelector("[data-pane-id]")?.getAttribute("data-pane-id") ?? null;
  }

  async function press(key: string, code: string, extra: Record<string, unknown> = {}): Promise<void> {
    await act(async () => {
      fireEvent.keyDown(document, { key, code, ctrlKey: true, ...extra });
    });
    await flush();
  }

  /** Splits Diff to the right of the primary pane, returning [primaryPaneId, sidePaneId]. Mirrors the file's existing splitTabRight flow. */
  async function splitDiffToSide(): Promise<[string, string]> {
    await openBaseTab("Diff");
    await splitTabRight("Diff");
    const ids = Object.keys(panesById());
    const side = ids.find((id) => id !== "primary")!;
    return ["primary", side];
  }

  it("Mod+Shift+ArrowLeft/Right moves the focused-pane ring between panes", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    const [primaryId, sideId] = await splitDiffToSide();
    // Splitting a tab off focuses the pane it landed in (use-task-tabs.ts).
    expect(focusedPaneId()).toBe(sideId);

    await press("ArrowLeft", "ArrowLeft", { shiftKey: true });
    expect(focusedPaneId()).toBe(primaryId);

    await press("ArrowRight", "ArrowRight", { shiftKey: true });
    expect(focusedPaneId()).toBe(sideId);
  });

  it("tab.jump (Mod+Alt+<digit>) targets whichever pane is currently focused, not always the default one", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    // Primary ends up [Chat, Files]; splitting Diff off leaves it there and
    // carries only Diff into a fresh side pane.
    await openBaseTab("Files");
    const [primaryId, sideId] = await splitDiffToSide();

    // Give the side pane a second tab too, so "position 1" and "position
    // 2" mean something different in each pane.
    const sidePaneNewTab = within(panesById()[sideId]!).getByTestId("tabs-new-tab");
    sidePaneNewTab.focus();
    fireEvent.keyDown(sidePaneNewTab, { key: "Enter" });
    await flush();
    fireEvent.click(screen.getByRole("menuitem", { name: "Open Terminal" }));
    await flush();
    respondAll(socket, "terminal.list", []);
    await flush();

    // Side is focused (the split above landed there); Mod+Alt+2 there
    // means "the side pane's 2nd tab" -- Terminal, not Files.
    expect(focusedPaneId()).toBe(sideId);
    await press("2", "Digit2", { altKey: true });
    expect(within(panesById()[sideId]!).getByRole("tab", { name: "Terminal" })).toHaveAttribute(
      "aria-selected",
      "true",
    );

    // Move focus to primary; the same Mod+Alt+2 now means primary's 2nd
    // tab -- Files.
    await press("ArrowLeft", "ArrowLeft", { shiftKey: true });
    expect(focusedPaneId()).toBe(primaryId);
    await press("2", "Digit2", { altKey: true });
    expect(within(panesById()[primaryId]!).getByRole("tab", { name: "Files" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });

  it("the default pane-focus combo does not fire from inside the composer textarea -- it's the browser's own text-selection key there", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    const [, sideId] = await splitDiffToSide();
    expect(focusedPaneId()).toBe(sideId);

    const composer = screen.getByLabelText("Prompt");
    composer.focus();
    await act(async () => {
      fireEvent.keyDown(composer, { key: "ArrowLeft", code: "ArrowLeft", ctrlKey: true, shiftKey: true });
    });
    await flush();

    // Focus never moved off the side pane -- Ctrl+Shift+ArrowLeft stayed
    // the composer's own word-select key.
    expect(focusedPaneId()).toBe(sideId);
  });

  it("a rebound pane-focus combo does fire from inside the composer textarea", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    const [primaryId, sideId] = await splitDiffToSide();
    expect(focusedPaneId()).toBe(sideId);

    // Rebind pane.focus.left away from its default -- the whole point of
    // `editableWhenRebound` is that a combo the user picked on purpose
    // isn't stuck with the default's text-field exemption.
    fireEvent.keyDown(document, { key: "?", code: "Slash", shiftKey: true });
    await flush();
    fireEvent.click(screen.getByRole("button", { name: "Customize in Settings" }));
    await flush();
    expect(screen.getByTestId("settings-section-shortcuts")).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText("Change shortcut for Focus pane left"));
    fireEvent.keyDown(window, { key: "h", code: "KeyH", altKey: true, shiftKey: true });
    fireEvent.click(screen.getByTestId("settings-close-button"));
    await flush();

    const composer = screen.getByLabelText("Prompt");
    composer.focus();
    await act(async () => {
      fireEvent.keyDown(composer, { key: "h", code: "KeyH", altKey: true, shiftKey: true });
    });
    await flush();

    expect(focusedPaneId()).toBe(primaryId);
  });

  it("Mod+\\ splits the focused pane right with a fresh, empty pane", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    expect(Object.keys(panesById())).toHaveLength(1);
    await press("\\", "Backslash");
    expect(Object.keys(panesById())).toHaveLength(2);
    // The new pane carries no tabs and is now the one focused.
    const newPaneId = Object.keys(panesById()).find((id) => id !== "primary")!;
    expect(focusedPaneId()).toBe(newPaneId);
    expect(within(panesById()[newPaneId]!).getByTestId("tabs-empty-state")).toBeInTheDocument();
  });

  it("Mod+Shift+W closes the focused pane but never the tree's last one", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    const [primaryId, sideId] = await splitDiffToSide();
    expect(focusedPaneId()).toBe(sideId);

    await press("w", "KeyW", { shiftKey: true });
    expect(Object.keys(panesById())).toEqual([primaryId]);

    // One pane left -- closing again is a no-op, not a crash.
    await press("w", "KeyW", { shiftKey: true });
    expect(Object.keys(panesById())).toEqual([primaryId]);
  });

  it("Alt+Shift+T opens the focused pane's own new-tab menu", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    await act(async () => {
      fireEvent.keyDown(document, { key: "T", code: "KeyT", altKey: true, shiftKey: true });
    });
    await flush();

    expect(screen.getByRole("menuitem", { name: "Open Files" })).toBeInTheDocument();
  });

  it("Alt+Shift+] and Alt+Shift+[ cycle the focused pane's tabs and wrap", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    await openBaseTab("Diff");
    // Strip order: Chat, Diff -- Diff is active (openBaseTab activates it).
    expect(screen.getByRole("tab", { name: "Diff" })).toHaveAttribute("aria-selected", "true");

    await act(async () => {
      fireEvent.keyDown(document, { key: "]", code: "BracketRight", altKey: true, shiftKey: true });
    });
    await flush();
    // Past the end wraps back to the first tab.
    expect(screen.getByRole("tab", { name: "Chat" })).toHaveAttribute("aria-selected", "true");

    await act(async () => {
      fireEvent.keyDown(document, { key: "[", code: "BracketLeft", altKey: true, shiftKey: true });
    });
    await flush();
    expect(screen.getByRole("tab", { name: "Diff" })).toHaveAttribute("aria-selected", "true");
  });

  it("Mod+Shift+M moves the focused pane's active tab to the next pane", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    const [primaryId, sideId] = await splitDiffToSide();
    const sidePane = panesById()[sideId]!;
    expect(within(sidePane).getByRole("tab", { name: "Diff" })).toBeInTheDocument();
    expect(focusedPaneId()).toBe(sideId);

    await press("m", "KeyM", { shiftKey: true });

    // The side pane had only that one tab, so moving it away collapses the
    // now-empty pane back into the tree -- same as closing its last tab
    // would (detachTabFromTree's preserveEmptyPaneId only protects a
    // tree's sole remaining pane, not an ordinary sibling).
    const panesAfter = panesById();
    expect(Object.keys(panesAfter)).toEqual([primaryId]);
    expect(within(panesAfter[primaryId]!).getByRole("tab", { name: "Diff" })).toBeInTheDocument();
  });

  it("Mod+, opens Settings", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);

    expect(screen.queryByTestId("settings-screen")).not.toBeInTheDocument();
    await press(",", "Comma");
    expect(screen.getByTestId("settings-screen")).toBeInTheDocument();
  });

  it("Alt+<digit> jumps to the Nth task in the sidebar, distinct from Ctrl+Alt+<digit>'s tab-position jump", async () => {
    // Not Mod+<digit>: Ctrl/Cmd+1-9 is the browser's own tab-switching
    // shortcut and the page never reliably sees it (see the binding's own
    // comment in keyboard/shortcuts.ts).
    async function pressAlt(key: string, code: string): Promise<void> {
      await act(async () => {
        fireEvent.keyDown(document, { key, code, altKey: true });
      });
      await flush();
    }

    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B, TASK_C]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    await pressAlt("2", "Digit2");
    await flush();
    respondChatList(socket, TASK_B);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_B.Title);

    await pressAlt("3", "Digit3");
    await flush();
    respondChatList(socket, TASK_C);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_C.Title);
  });
});

describe("App tab context menu (Item 6)", () => {
  async function openFileTabNamed(socket: FakeSocket, name: string): Promise<void> {
    await openBaseTab("Files");
    respondAll(socket, "file.list", [{ name, isDir: false, size: 1 }]);
    await flush();
    fireEvent.click(screen.getByTestId("file-row"));
    await flush();
    respondAll(socket, "file.read", { content: "hello" });
    await flush();
  }

  async function openTerminal(socket: FakeSocket): Promise<void> {
    await openBaseTab("Terminal");
    respond(socket, "terminal.list", []);
    await flush();
    respond(socket, "terminal.create", { terminalId: "term-1" });
    await flush();
    respond(socket, "terminal.attach", { terminalId: "term-1" });
    await flush();
  }

  function openMenuFor(title: string) {
    fireEvent.contextMenu(screen.getByRole("tab", { name: new RegExp(title) }));
  }

  it("shows Copy path (not Rename) on a file tab, and Rename (not Copy path) on a terminal tab", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    await openFileTabNamed(socket, "README.md");
    openMenuFor("README.md");
    expect(screen.getByTestId("workspace-tab-menu-copy-path")).toBeInTheDocument();
    expect(screen.queryByTestId("workspace-tab-menu-rename")).not.toBeInTheDocument();
    fireEvent.keyDown(document, { key: "Escape" });

    await openTerminal(socket);
    openMenuFor("Terminal");
    expect(screen.getByTestId("workspace-tab-menu-rename")).toBeInTheDocument();
    expect(screen.queryByTestId("workspace-tab-menu-copy-path")).not.toBeInTheDocument();
  });

  it("copies a file tab's path to the clipboard", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    try {
      const socket = new FakeSocket();
      const connect = vi.fn().mockResolvedValue(new WsClient(socket));
      render(<App connect={connect} />);
      await resolveSidebar(socket, [TASK_A]);
      clickTaskRow(TASK_A);
      await flush();
      respondChatList(socket, TASK_A);
      await flush();
      respondAll(socket, "run.list", []);
      await flush();
      await openFileTabNamed(socket, "README.md");

      openMenuFor("README.md");
      fireEvent.click(screen.getByTestId("workspace-tab-menu-copy-path"));

      expect(writeText).toHaveBeenCalledWith("README.md");
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("renames a terminal tab on Enter, and leaves it alone on Escape", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    await openTerminal(socket);

    openMenuFor("Terminal");
    fireEvent.click(screen.getByTestId("workspace-tab-menu-rename"));

    const input = screen.getByTestId("workspace-tab-rename-input");
    fireEvent.change(input, { target: { value: "build" } });
    fireEvent.keyDown(input, { key: "Enter" });
    fireEvent.blur(input);
    await flush();

    expect(screen.getByRole("tab", { name: /build/ })).toBeInTheDocument();

    openMenuFor("build");
    fireEvent.click(screen.getByTestId("workspace-tab-menu-rename"));
    const secondInput = screen.getByTestId("workspace-tab-rename-input");
    fireEvent.change(secondInput, { target: { value: "should not stick" } });
    fireEvent.keyDown(secondInput, { key: "Escape" });
    await flush();

    expect(screen.getByRole("tab", { name: /build/ })).toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: /should not stick/ })).not.toBeInTheDocument();
  });

  it("Close others / Close to the left / Close to the right target only the clicked tab's pane", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    // Strip order: Chat, Files, Diff, Terminal.
    await openBaseTab("Files");
    await openBaseTab("Diff");
    await openTerminal(socket);

    openMenuFor("Diff");
    fireEvent.click(screen.getByTestId("workspace-tab-menu-close-left"));
    await flush();
    expect(screen.queryByRole("tab", { name: "Chat" })).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Files" })).not.toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Diff" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Terminal" })).toBeInTheDocument();

    openMenuFor("Diff");
    fireEvent.click(screen.getByTestId("workspace-tab-menu-close-others"));
    await flush();
    expect(screen.getByRole("tab", { name: "Diff" })).toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Terminal" })).not.toBeInTheDocument();
  });

  it("still offers the existing split entries alongside the new items", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    await openBaseTab("Diff");

    openMenuFor("Diff");

    expect(screen.getByTestId("workspace-tab-menu-split-left")).toBeInTheDocument();
    expect(screen.getByTestId("workspace-tab-menu-split-right")).toBeInTheDocument();
    expect(screen.getByTestId("workspace-tab-menu-split-up")).toBeInTheDocument();
    expect(screen.getByTestId("workspace-tab-menu-split-down")).toBeInTheDocument();
  });
});

describe("App pane focus vs. web-find's per-pane focus-within (rebase interop)", () => {
  it("Mod+F opens Find only in the pane that actually has DOM focus (Chat vs. a split-off Terminal), unaffected by the split-tree click-to-focus-pane handler", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    // Terminal, opened in primary alongside Chat, then split into its own
    // pane -- Chat stays behind in primary.
    await openBaseTab("Terminal");
    respond(socket, "terminal.list", []);
    await flush();
    respond(socket, "terminal.create", { terminalId: "term-1" });
    await flush();
    respond(socket, "terminal.attach", { terminalId: "term-1" });
    await flush();
    await splitTabRight("Terminal");

    const panes = Object.fromEntries(
      Array.from(document.querySelectorAll<HTMLElement>("[data-pane-id]")).map((el) => [
        el.dataset.paneId!,
        el,
      ]),
    );
    const paneIds = Object.keys(panes);
    expect(paneIds).toHaveLength(2);
    const sideId = paneIds.find((id) => id !== "primary")!;
    // Chat's find-focus wrapper (task-detail.tsx) is still in primary.
    expect(within(panes.primary!).getByTestId("run-log-scroll")).toBeInTheDocument();
    expect(within(panes[sideId]!).getByTestId("terminal-container")).toBeInTheDocument();

    // Nothing focused yet -- Mod+F opens Find nowhere.
    fireEvent.keyDown(document, { key: "f", code: "KeyF", ctrlKey: true });
    expect(screen.queryByTestId("find-bar")).not.toBeInTheDocument();

    // A click (App.tsx's split-tree focus handler is onPointerDownCapture,
    // never stopPropagation/preventDefault-ing) followed by the DOM focus
    // a real click into the terminal would cause -- proving the two focus
    // concepts (the split-tree's `focusedPaneId`, and web-find's own
    // usePaneFocusWithin) don't fight each other over the same click.
    fireEvent.pointerDown(panes[sideId]!);
    fireEvent.focus(within(panes[sideId]!).getByTestId("terminal-container"));
    fireEvent.keyDown(document, { key: "f", code: "KeyF", ctrlKey: true });

    expect(within(panes[sideId]!).getByTestId("find-bar")).toBeInTheDocument();
    expect(within(panes.primary!).queryByTestId("find-bar")).not.toBeInTheDocument();

    // Switching DOM focus to primary's Chat moves which pane's Find claims
    // Mod+F next, independent of the split-tree's own focused pane (which
    // the click above already moved to the side pane, and which
    // tab.close/tab.jump/etc. still target).
    fireEvent.pointerDown(panes.primary!);
    fireEvent.focus(within(panes.primary!).getByTestId("run-log-scroll"));
    fireEvent.keyDown(document, { key: "f", code: "KeyF", ctrlKey: true });

    expect(within(panes.primary!).getByTestId("find-bar")).toBeInTheDocument();
  });
});

// The pointer-driven drag tests render the whole App and replay a dnd-kit
// drag; on GitHub runners they run right at vitest's 5s default and time out
// intermittently, and a timed-out test keeps running and fails the next ones
// in the file. Give this block headroom instead of letting it flake.
describe("App drag-to-split (Item 8)", { timeout: 20_000 }, () => {
  interface StubRect {
    left: number;
    top: number;
    width: number;
    height: number;
  }

  // jsdom never lays anything out, so getBoundingClientRect is always a
  // zero rect by default -- every drop would resolve to the same (0,0)-
  // relative position without this. Keyed by element identity (a WeakMap,
  // same idea as resizable.test.tsx's testid-keyed stub) since the Item 8
  // droppable pane wrapper has no testid of its own -- callers grab the
  // actual DOM node via `within(...).getByTestId(...)`.parentElement and
  // register its rect directly.
  const rectByElement = new WeakMap<Element, StubRect>();
  let originalGetBoundingClientRect: typeof Element.prototype.getBoundingClientRect;

  beforeEach(() => {
    originalGetBoundingClientRect = Element.prototype.getBoundingClientRect;
    Element.prototype.getBoundingClientRect = function (this: Element) {
      const r = rectByElement.get(this) ?? { left: 0, top: 0, width: 0, height: 0 };
      return {
        x: r.left,
        y: r.top,
        width: r.width,
        height: r.height,
        top: r.top,
        left: r.left,
        right: r.left + r.width,
        bottom: r.top + r.height,
        toJSON: () => {},
      } as DOMRect;
    };
  });

  afterEach(() => {
    Element.prototype.getBoundingClientRect = originalGetBoundingClientRect;
  });

  function stubRect(el: Element, rect: StubRect): void {
    rectByElement.set(el, rect);
  }

  /**
   * Simulates a dnd-kit PointerSensor drag from scratch: pointerdown on
   * the draggable element (dnd-kit's activator handler requires
   * `isPrimary`/`button: 0`), then two pointermoves dispatched on
   * `document` -- PointerSensor attaches its move/end listeners there,
   * not on the node itself, once a drag is pending. The first move
   * crosses the 8px activation-distance threshold and only *starts* the
   * drag (dnd-kit's own AbstractPointerSensor doesn't forward that
   * event's coordinates as a position update, it just flips `activated`);
   * the second move is what actually delivers `target` as the drag's
   * live position, recomputing `active.rect.current.translated`. A final
   * pointerup at `target` ends the drag. Choosing `tabCenter` to be the
   * dragged element's own stubbed center means the translated rect's
   * center lands exactly on `target` with no extra offset arithmetic at
   * each call site (translated = initialRect shifted by target-tabCenter,
   * and initialRect's own center is tabCenter).
   */
  async function dragTabTo(
    tabElement: Element,
    tabCenter: { x: number; y: number },
    target: { x: number; y: number },
  ): Promise<void> {
    fireEvent.pointerDown(tabElement, {
      pointerId: 1,
      isPrimary: true,
      button: 0,
      clientX: tabCenter.x,
      clientY: tabCenter.y,
    });
    fireEvent.pointerMove(document, { pointerId: 1, clientX: tabCenter.x + 20, clientY: tabCenter.y });
    fireEvent.pointerMove(document, { pointerId: 1, clientX: target.x, clientY: target.y });
    fireEvent.pointerUp(document, { pointerId: 1, clientX: target.x, clientY: target.y });
    // dnd-kit's PointerSensor suppresses the stray "click" that would
    // otherwise fire right after a drag (it adds a capture-phase
    // document-level stopPropagation listener on drag start) and removes
    // it via `setTimeout(..., 50)`, not synchronously on drag end --
    // without advancing past that window here, the listener leaks into
    // whatever runs next (the test's own later assertions' events, or the
    // next test entirely) and silently swallows every click in the
    // document until it expires. This file runs under fake timers (the
    // top-level `beforeEach`'s `vi.useFakeTimers()`), so it's advanced
    // explicitly rather than waited on in real wall-clock time -- same
    // pattern as this file's own `advanceReconnectTimer`.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(60);
    });
  }

  /**
   * `task` with Diff split into its own side pane and Terminal left in
   * primary -- two draggable, movable tabs in two distinct panes, the
   * fixture every test below drags between. Each test passes its own
   * task (TASK_D/E/F) rather than sharing one: `lib/terminal-sessions.ts`
   * binds a session to `${taskId}:terminal` for the process lifetime of
   * this test file, so a second test reusing the same task id would skip
   * the `terminal.create` round-trip this setup waits on.
   */
  async function setUpTwoPanes(socket: FakeSocket, task: Task): Promise<void> {
    await resolveSidebar(socket, [task]);
    clickTaskRow(task);
    await flush();
    respondChatList(socket, task);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    await openBaseTab("Diff");
    await splitTabRight("Diff");

    const primaryPane = screen.getByTestId("primary-pane");
    const newTabTrigger = within(primaryPane).getByTestId("tabs-new-tab");
    newTabTrigger.focus();
    fireEvent.keyDown(newTabTrigger, { key: "Enter" });
    await flush();
    fireEvent.click(screen.getByRole("menuitem", { name: "Open Terminal" }));
    await flush();
    respond(socket, "terminal.list", []);
    await flush();
    respond(socket, "terminal.create", { terminalId: "term-1" });
    await flush();
    respond(socket, "terminal.attach", { terminalId: "term-1" });
    await flush();
  }

  /** Registers stubbed rects for both panes' droppable wrappers (side-by-side, 400x300 each) and for `terminalTab` (the tab every test drags), returning nothing -- callers then call `dragTabTo`. */
  function stubTwoPaneRects(primaryPane: HTMLElement, sidePane: HTMLElement, terminalTab: HTMLElement): void {
    const dragHandle = (terminalTab.closest("[data-tab-key]") as HTMLElement | null) ?? terminalTab;
    stubRect(primaryPane.parentElement!, { left: 0, top: 0, width: 400, height: 300 });
    stubRect(sidePane.parentElement!, { left: 400, top: 0, width: 400, height: 300 });
    stubRect(dragHandle, { left: 50, top: 10, width: 60, height: 20 });
  }

  it("dropping a movable tab on another pane's left-edge zone splits it left", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await setUpTwoPanes(socket, TASK_D);

    const primaryPane = screen.getByTestId("primary-pane");
    const sidePane = screen.getByTestId("side-pane");
    const terminalTab = within(primaryPane).getByRole("tab", { name: "Terminal" });
    stubTwoPaneRects(primaryPane, sidePane, terminalTab);

    // x=430 is 30px (7.5%) into the side pane's left edge -- well inside
    // its 15% (60px) edge threshold.
    await dragTabTo(terminalTab, { x: 80, y: 20 }, { x: 430, y: 150 });
    await flush();

    const allPanes = Array.from(document.querySelectorAll("[data-pane-id]"));
    expect(allPanes).toHaveLength(3);
    const terminalPane = allPanes.find((el) => within(el as HTMLElement).queryByRole("tab", { name: "Terminal" }));
    expect(terminalPane).toBeDefined();
    expect(within(screen.getByTestId("primary-pane")).queryByRole("tab", { name: "Terminal" })).not.toBeInTheDocument();
  });

  it("dropping on a pane's center zone moves the tab there instead of splitting", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await setUpTwoPanes(socket, TASK_E);

    const primaryPane = screen.getByTestId("primary-pane");
    const sidePane = screen.getByTestId("side-pane");
    const terminalTab = within(primaryPane).getByRole("tab", { name: "Terminal" });
    stubTwoPaneRects(primaryPane, sidePane, terminalTab);

    // (600, 150) is the side pane's own center -- well inside its 40% center band.
    await dragTabTo(terminalTab, { x: 80, y: 20 }, { x: 600, y: 150 });
    await flush();

    expect(document.querySelectorAll("[data-pane-id]")).toHaveLength(2);
    expect(within(screen.getByTestId("side-pane")).getByRole("tab", { name: "Terminal" })).toBeInTheDocument();
    expect(within(screen.getByTestId("primary-pane")).queryByRole("tab", { name: "Terminal" })).not.toBeInTheDocument();
  });

  it("releasing outside every pane's droppable zone is a no-op", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await setUpTwoPanes(socket, TASK_F);

    const primaryPane = screen.getByTestId("primary-pane");
    const sidePane = screen.getByTestId("side-pane");
    const terminalTab = within(primaryPane).getByRole("tab", { name: "Terminal" });
    stubTwoPaneRects(primaryPane, sidePane, terminalTab);

    await dragTabTo(terminalTab, { x: 80, y: 20 }, { x: 5000, y: 5000 });
    await flush();

    expect(document.querySelectorAll("[data-pane-id]")).toHaveLength(2);
    expect(within(screen.getByTestId("primary-pane")).getByRole("tab", { name: "Terminal" })).toBeInTheDocument();
  });
});

describe("App settings view (dogfood Item 4)", () => {
  it("opening settings is a modal over the workspace: the shell and content region stay visible and live, the task pane stays mounted", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);
    clickTaskRow(TASK);
    await flush();
    respondChatList(socket, TASK);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    const paneBefore = screen.getByTestId("primary-pane");
    const shell = screen.getByTestId("app-shell");
    const region = screen.getByTestId("content-region");
    expect(screen.queryByTestId("settings-screen")).not.toBeInTheDocument();
    expect(region).not.toHaveAttribute("inert");

    fireEvent.click(screen.getByTestId("sidebar-settings-button"));
    await flush();
    const settings = screen.getByTestId("settings-screen");
    expect(settings).toBeInTheDocument();
    // Same DOM node: the task pane (and any live chat stream in it) was not unmounted, only hidden and made unreachable.
    expect(paneBefore.isConnected).toBe(true);
    // Settings is a modal dialog on top: the workspace is neither hidden nor inert underneath.
    expect(region).not.toHaveAttribute("inert");
    expect(region).not.toHaveClass("invisible");
    expect(shell).not.toHaveAttribute("inert");
    expect(shell).not.toHaveClass("invisible");
    expect(screen.getByTestId("settings-dialog").contains(settings)).toBe(true);
    expect(shell.contains(settings)).toBe(false);
    expect(region.contains(settings)).toBe(false);

    fireEvent.click(screen.getByTestId("settings-close-button"));
    await flush();
    expect(screen.queryByTestId("settings-screen")).not.toBeInTheDocument();
    expect(screen.getByTestId("primary-pane")).toBe(paneBefore);
    expect(region).not.toHaveAttribute("inert");
    expect(region).not.toHaveClass("invisible");
  });

  it("a click on a task in the sidebar leaves the open page and selects the task", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);
    fireEvent.click(screen.getByTestId("sidebar-settings-button"));
    await flush();
    expect(screen.getByTestId("settings-screen")).toBeInTheDocument();
    clickTaskRow(TASK);
    await flush();
    expect(screen.queryByTestId("settings-screen")).not.toBeInTheDocument();
    expect(screen.getByTestId("content-region")).not.toHaveAttribute("inert");
  });

  it("below the mobile breakpoint Settings is still a modal over the shell (shell not hidden or inert)", async () => {
    const realWidth = window.innerWidth;
    const realMatchMedia = window.matchMedia;
    window.innerWidth = 500;
    window.matchMedia = ((query: string) => ({ matches: /max-width/.test(query), media: query, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, dispatchEvent: () => false, onchange: null })) as typeof window.matchMedia;
    try {
      const socket = new FakeSocket();
      const connect = vi.fn().mockResolvedValue(new WsClient(socket));
      render(<App connect={connect} />);
      await resolveSidebar(socket);
      const shell = screen.getByTestId("app-shell");
      // The compact layout keeps its sidebar in a sheet: open Settings through the palette-free route the App exposes.
      fireEvent.keyDown(document.body, { key: ",", ctrlKey: true });
      await flush();
      expect(screen.getByTestId("settings-screen")).toBeInTheDocument();
      // Settings is a modal at every size (a full-bleed sheet here): it never hides or inerts the shell.
      expect(screen.getByTestId("settings-dialog")).toBeInTheDocument();
      expect(shell).not.toHaveAttribute("inert");
      expect(shell).not.toHaveClass("invisible");
      expect(shell.contains(screen.getByTestId("settings-screen"))).toBe(false);
    } finally {
      window.innerWidth = realWidth;
      window.matchMedia = realMatchMedia;
    }
  });

  it("Back restores the previous task/tab and sidebar state", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);
    clickTaskRow(TASK_B);
    await flush();
    respondChatList(socket, TASK_B);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    await openBaseTab("Files");
    const sidebar = document.querySelector("[data-slot='sidebar']")!;
    await act(async () => {
      fireEvent.keyDown(document, { key: "b", code: "KeyB", ctrlKey: true });
    });
    await flush();
    expect(sidebar).toHaveAttribute("data-state", "collapsed");

    fireEvent.click(screen.getByTestId("sidebar-settings-button"));
    await flush();
    expect(screen.getByTestId("settings-screen")).toBeInTheDocument();
    // The sidebar toggle shortcut does not reach the hidden shell.
    await act(async () => {
      fireEvent.keyDown(document, { key: "b", code: "KeyB", ctrlKey: true });
    });
    await flush();
    expect(sidebar).toHaveAttribute("data-state", "collapsed");

    fireEvent.click(screen.getByTestId("settings-close-button"));
    await flush();
    expect(sidebar).toHaveAttribute("data-state", "collapsed");
    expect(screen.getByRole("tab", { name: "Files", selected: true })).toBeInTheDocument();
  });

  it("shell shortcuts are inert while settings is open: task.next does not change the selection", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_A.Title);

    fireEvent.click(screen.getByTestId("sidebar-settings-button"));
    await flush();
    const chatListsBefore = socket.sent.filter((e) => e.method === "chat.list").length;

    // Mod+] (task.next) and Alt+Shift+] (tab.next) would both act on the hidden shell.
    const keyEvent = new KeyboardEvent("keydown", { key: "]", code: "BracketRight", ctrlKey: true, bubbles: true, cancelable: true });
    await act(async () => {
      document.dispatchEvent(keyEvent);
      fireEvent.keyDown(document, { key: "]", code: "BracketRight", altKey: true, shiftKey: true });
    });
    await flush();
    expect(keyEvent.defaultPrevented).toBe(false);
    expect(socket.sent.filter((e) => e.method === "chat.list").length).toBe(chatListsBefore);

    fireEvent.click(screen.getByTestId("settings-close-button"));
    await flush();
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_A.Title);
    expect(screen.getByTestId("app-header-title")).not.toHaveTextContent(TASK_B.Title);

    // Back in the workspace the same shortcut works again.
    await act(async () => {
      fireEvent.keyDown(document, { key: "]", code: "BracketRight", ctrlKey: true });
    });
    await flush();
    respondChatList(socket, TASK_B);
    await flush();
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_B.Title);
  });

  it("settings-safe shortcuts still work over settings: Shift+? opens the overlay above Settings (AC2)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);

    fireEvent.click(screen.getByTestId("sidebar-settings-button"));
    await flush();
    expect(screen.getByTestId("settings-section-general")).toBeInTheDocument();

    await act(async () => {
      fireEvent.keyDown(document, { key: "?", code: "Slash", shiftKey: true });
    });
    await flush();
    expect(screen.getByRole("dialog", { name: "Keyboard shortcuts" })).toBeInTheDocument();
    // Settings stays open underneath; the overlay did not navigate away.
    expect(screen.getByTestId("settings-screen")).toBeInTheDocument();
    expect(screen.getByTestId("settings-section-general")).toBeInTheDocument();
  });

  it("a command-palette task pick while in settings leaves settings", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A, TASK_B]);

    fireEvent.click(screen.getByTestId("sidebar-settings-button"));
    await flush();
    expect(screen.getByTestId("settings-screen")).toBeInTheDocument();

    await act(async () => {
      fireEvent.keyDown(document, { key: "k", code: "KeyK", ctrlKey: true });
    });
    await flush();
    const input = screen.getByTestId("command-palette-input");
    fireEvent.change(input, { target: { value: TASK_B.Title } });
    await act(async () => {
      fireEvent.keyDown(input, { key: "Enter" });
    });
    await flush();
    respondChatList(socket, TASK_B);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    expect(screen.queryByTestId("settings-screen")).not.toBeInTheDocument();
    expect(screen.getByTestId("app-header-title")).toHaveTextContent(TASK_B.Title);
  });

  it("Escape from the settings screen returns to the task view", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);

    fireEvent.click(screen.getByTestId("sidebar-settings-button"));
    await flush();
    expect(screen.getByTestId("settings-screen")).toBeInTheDocument();

    await act(async () => {
      fireEvent.keyDown(document, { key: "Escape" });
    });
    await flush();
    expect(screen.queryByTestId("settings-screen")).not.toBeInTheDocument();
  });

  it("the settings view shows with no task selected too (from the empty state)", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, []);

    fireEvent.click(screen.getByTestId("sidebar-settings-button"));
    await flush();
    expect(screen.getByTestId("settings-screen")).toBeInTheDocument();
  });
});

describe("App chat column (dogfood Item 2)", () => {
  it("the chat tab's timeline scrolls inside a centered max-width column, while the Files pane stays full-width", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);
    clickTaskRow(TASK);
    await flush();
    respondChatList(socket, TASK);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    const column = screen.getByTestId("run-log-column");
    expect(column.className).toContain("mx-auto");
    expect(column.className).toContain("max-w-3xl");

    await openBaseTab("Files");
    respondAll(socket, "file.list", []);
    await flush();

    const explorer = screen.getByTestId("file-explorer-pane");
    expect(explorer.className).not.toContain("max-w");
  });
});

describe("App plan usage modal (ADR-0028 PR-D1)", () => {
  // jsdom's window is never focused; a real viewer's is, and the start fetch waits for an active window.
  const windowSpies: { mockRestore: () => void }[] = [];
  beforeEach(() => {
    windowSpies.push(
      vi.spyOn(document, "visibilityState", "get").mockImplementation(() => "visible"),
      vi.spyOn(document, "hasFocus").mockImplementation(() => true),
    );
  });
  afterEach(() => {
    for (const spy of windowSpies.splice(0)) spy.mockRestore();
  });

  const USAGE_RESULT = {
    enabled: true,
    ttlSeconds: 300,
    reports: [
      {
        accountId: 1,
        key: "anthropic-1",
        provider: "anthropic",
        displayName: "Claude",
        credentialType: "oauth",
        stale: false,
        nextRefreshAt: null,
        refreshBlocked: null,
        inFlight: false,
        lastError: null,
        report: {
          v: 2,
          status: "available",
          planLabel: "max",
          windows: [{ id: "five_hour", label: "5-hour", shortLabel: "5h", usedPct: 31, remainingPct: 69, summary: true }],
          fetchedAt: "2026-10-12T11:57:00Z",
        },
      },
    ],
  };

  function usageRequests(socket: FakeSocket): { method?: string; params?: { mode?: string } }[] {
    return socket.sent.filter((e) => e.method === "account.usage") as { method?: string; params?: { mode?: string } }[];
  }

  async function runUsageCommand(): Promise<void> {
    await act(async () => {
      fireEvent.keyDown(document, { key: "k", code: "KeyK", ctrlKey: true });
    });
    await flush();
    const input = screen.getByTestId("command-palette-input");
    fireEvent.change(input, { target: { value: "usage: open" } });
    await act(async () => {
      fireEvent.keyDown(input, { key: "Enter" });
    });
    await flush();
  }

  it("command_palette_opens_usage_modal", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    const hashBefore = window.location.hash;
    // The app start sent exactly one plan-usage request, a touch (ADR-0028 amendment 2026-11-27),
    // before any surface that shows usage opens.
    expect(usageRequests(socket)).toHaveLength(1);
    expect(usageRequests(socket)[0]?.params?.mode).toBe("touch");
    respondAll(socket, "account.usage", USAGE_RESULT);
    await flush();
    expect(screen.queryByTestId("usage-modal")).not.toBeInTheDocument();

    await runUsageCommand();
    expect(screen.getByTestId("usage-modal")).toBeInTheDocument();
    await flush();
    expect(within(screen.getByTestId("usage-modal")).getByTestId("usage-report-1")).toBeInTheDocument();

    // No route change, and the modal's own touch is skipped inside the TTL: still the one request, never a refresh.
    expect(window.location.hash).toBe(hashBefore);
    expect(usageRequests(socket)).toHaveLength(1);
    expect(usageRequests(socket).every((e) => e.params?.mode === "touch")).toBe(true);
    expect(usageRequests(socket).some((e) => e.params?.mode === "refresh")).toBe(false);

    // Escape closes it and unmounts it.
    fireEvent.keyDown(screen.getByTestId("usage-modal"), { key: "Escape" });
    await flush();
    expect(screen.queryByTestId("usage-modal")).not.toBeInTheDocument();
  });

  it("modal_opens_above_settings_screen", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    fireEvent.click(screen.getByTestId("sidebar-settings-button"));
    await flush();
    expect(screen.getByTestId("settings-screen")).toBeInTheDocument();

    await runUsageCommand();
    const modal = screen.getByTestId("usage-modal");
    expect(modal).toBeInTheDocument();
    // Settings stays open underneath, and the modal is not inside it (a Radix portal, above its z-40).
    expect(screen.getByTestId("settings-screen")).toBeInTheDocument();
    expect(screen.getByTestId("settings-screen").contains(modal)).toBe(false);

    fireEvent.keyDown(modal, { key: "Escape" });
    await flush();
    expect(screen.queryByTestId("usage-modal")).not.toBeInTheDocument();
    expect(screen.getByTestId("settings-screen")).toBeInTheDocument();
  });
});

describe("App tab strip (app-header-and-tabs TB)", () => {
  async function setup(): Promise<FakeSocket> {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    return socket;
  }

  it("TB-AC1 tab list carries no box classes and active tab has the pill", async () => {
    await setup();
    await openBaseTab("Diff");

    const list = within(screen.getByTestId("primary-pane")).getByRole("tablist");
    expect(list).toHaveAttribute("data-variant", "flat");
    const classes = list.className.split(/\s+/);
    expect(classes).not.toContain("bg-muted");
    expect(classes).not.toContain("p-[3px]");
    expect(classes).not.toContain("border");
    expect(classes).toContain("bg-transparent");
    expect(classes).toContain("p-0");

    const active = within(list).getByRole("tab", { selected: true });
    expect(active.className).toContain("aria-selected:bg-selected");
    expect(active.className).toContain("hover:bg-hover");
  });

  it("TB-AC2 close is in the DOM for every closable tab and only revealed on hover/focus/active", async () => {
    await setup();
    await openBaseTab("Diff");

    const pane = screen.getByTestId("primary-pane");
    const tabs = within(pane).getAllByRole("tab");
    const closes = within(pane).getAllByTestId("workspace-tab-close");
    expect(closes).toHaveLength(tabs.length);
    for (const tab of tabs) expect(tab.closest("div[data-tab-key]")?.className.split(/\s+/)).toContain("group/tab");
    for (const close of closes) {
      // The reveal rule lives on the floating wrapper the split/close share: hidden it is
      // transparent AND inert (a tap on the invisible x must not close the tab), and the
      // same three conditions that show it make it clickable again.
      const wrapper = close.closest('[data-testid="workspace-tab-affordances"]')!;
      const cls = wrapper.className.split(/\s+/);
      expect(cls).toContain("opacity-0");
      expect(cls).toContain("pointer-events-none");
      for (const condition of ["group-hover/tab", "group-focus-within/tab", "group-has-[[aria-selected=true]]/tab"]) {
        expect(cls).toContain(`${condition}:opacity-100`);
        expect(cls).toContain(`${condition}:pointer-events-auto`);
      }
      expect(wrapper.className).toContain("absolute");
    }

    const before = within(pane).getAllByRole("tab").length;
    fireEvent.click(within(pane).getByRole("button", { name: "Close Diff" }));
    await flush();
    expect(within(pane).getAllByRole("tab")).toHaveLength(before - 1);
    fireEvent.click(within(pane).getAllByTestId("workspace-tab-close")[0]);
    await flush();
    expect(within(pane).queryAllByRole("tab")).toHaveLength(before - 2);
  });

  it("TB-AC3 plus button is the next sibling after the tab scroller in the same row", async () => {
    await setup();
    const scroller = screen.getByTestId("tab-scroller");
    // The scroller sits in a relative wrapper (it carries the edge fades) that is the row's child; with no overflow nothing
    // (no overflow menu) sits between the wrapper and "+".
    const wrapper = scroller.parentElement!;
    expect(wrapper.nextElementSibling).toBe(screen.getByTestId("tabs-new-tab"));
    expect(wrapper.parentElement).toBe(screen.getByTestId("tabs-new-tab").parentElement);
    expect(wrapper.className).toContain("flex-initial");
    expect(wrapper.className).toContain("min-w-0");
    expect(scroller.className).toContain("min-w-0");
    expect(screen.getByTestId("tabs-new-tab").className).toContain("shrink-0");
  });

  it("TB-AC4 terminal tab icon is Terminal (data-icon=terminal)", async () => {
    await setup();
    await openBaseTab("Terminal");
    const tab = within(screen.getByTestId("primary-pane")).getByTestId("workspace-tab-terminal");
    const icon = within(tab).getByTestId("tab-icon");
    expect(icon).toHaveAttribute("data-icon", "terminal");
    expect(icon.getAttribute("class")).toContain("lucide-terminal");
    expect(icon.getAttribute("class")).not.toContain("square-terminal");
  });

  it("TB-AC5 the active tab is revealed in the strip on activeKey change (with clear space for the edge fade)", async () => {
    await setup();
    const scroller = screen.getByTestId("tab-scroller");
    // jsdom has no layout: a 250px-wide viewport onto a 1000px strip, tabs laid out 100px apart from the strip's left edge.
    Object.defineProperty(scroller, "clientWidth", { configurable: true, get: () => 250 });
    Object.defineProperty(scroller, "scrollWidth", { configurable: true, get: () => 1000 });
    const rectOf = HTMLElement.prototype.getBoundingClientRect;
    HTMLElement.prototype.getBoundingClientRect = function (this: HTMLElement) {
      if (this === scroller) return { left: 0, right: 250, top: 0, bottom: 28, width: 250, height: 28, x: 0, y: 0, toJSON() {} } as DOMRect;
      if (this.getAttribute("role") === "tab") {
        const left = 900 - scroller.scrollLeft;
        return { left, right: left + 100, top: 0, bottom: 28, width: 100, height: 28, x: left, y: 0, toJSON() {} } as DOMRect;
      }
      return rectOf.call(this);
    };
    try {
      await openBaseTab("Diff");
      // The tab sits at 900..1000 of a 1000px strip seen through 250px: scrolled to the end (max 750), not left under the fade.
      expect(scroller.scrollLeft).toBe(750);
    } finally {
      HTMLElement.prototype.getBoundingClientRect = rectOf;
    }
  });

  it("TB-AC7 single pane frame has no border/rounded; two panes keep rounded-lg border", async () => {
    await setup();
    await openBaseTab("Diff");

    const frame = (): HTMLElement => screen.getByTestId("primary-pane").parentElement as HTMLElement;
    expect(frame().className).not.toContain("rounded-lg");
    expect(frame().className.split(/\s+/)).not.toContain("border");
    expect(frame().className).toContain("bg-panel");

    await splitTabRight("Diff");
    expect(frame().className).toContain("rounded-lg");
    expect(frame().className.split(/\s+/)).toContain("border");
    const side = screen.getByTestId("side-pane").parentElement as HTMLElement;
    expect(side.className).toContain("rounded-lg");
  });
});

describe("App header shell (app-header-and-tabs AH)", () => {
  it("AH-AC1 content panel holds header and panes", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    const panel = screen.getByTestId("app-content-panel");
    expect(within(panel).getByTestId("app-header")).toBeInTheDocument();
    expect(within(panel).getByTestId("app-main-content")).toBeInTheDocument();
    expect(panel.className).toContain("rounded-tl-xl");
    expect(panel.className).toContain("bg-panel");
    // The header is the panel's first row, above the panes.
    expect(panel.firstElementChild).toBe(screen.getByTestId("app-header"));
  });

  it("AH-AC9 the toggle lives in the sidebar strip while expanded and in the header once collapsed, never both", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    const toggles = () => ({
      sidebar: within(screen.getByTestId("sidebar-expanded-header")).queryAllByRole("button", { name: "Toggle Sidebar" }),
      header: within(screen.getByTestId("app-header")).queryAllByRole("button", { name: "Toggle Sidebar" }),
    });
    expect(toggles().sidebar).toHaveLength(1);
    expect(toggles().header).toHaveLength(0);

    fireEvent.click(toggles().sidebar[0]!);
    await flush();
    expect(toggles().sidebar).toHaveLength(0);
    expect(toggles().header).toHaveLength(1);

    fireEvent.click(toggles().header[0]!);
    await flush();
    expect(toggles().sidebar).toHaveLength(1);
    expect(toggles().header).toHaveLength(0);
  });

  it("AH-AC8 via the shell: the connection text stays in the DOM as sr-only status while connected", async () => {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);

    const status = within(screen.getByTestId("app-header")).getByRole("status");
    expect(status).toHaveClass("sr-only");
    expect(status).toHaveTextContent("Connected to daemon");
  });
});

describe("App tab affordances (UAT PR1)", () => {
  /** Selects TASK_A with its chat resolved -- the shared setup of the two UAT fixes below. */
  async function setupSelectedTask(): Promise<FakeSocket> {
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket, [TASK_A]);
    clickTaskRow(TASK_A);
    await flush();
    respondChatList(socket, TASK_A);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();
    return socket;
  }

  /** The titles of every open tab in the primary pane whose text starts with prefix. */
  function tabTitlesStartingWith(prefix: string): string[] {
    return within(screen.getByTestId("primary-pane"))
      .getAllByRole("tab")
      .map((tab) => tab.textContent ?? "")
      .filter((text) => text.startsWith(prefix));
  }

  it("clicking the diff chip opens the Diff tab when it is not open (UAT A-03)", async () => {
    const socket = await setupSelectedTask();
    // The chip's numbers come from the task's shared git state (useTaskGit's task.git read).
    respondAll(socket, "task.git", {
      taskId: TASK_A.ID,
      untrusted: false,
      computedAt: "2026-10-31T00:00:00Z",
      diff: { files: 2, insertions: 10, deletions: 3 },
    });
    await flush();

    expect(screen.queryByRole("tab", { name: "Diff" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Open diff/ }));
    await flush();

    const diffTab = within(screen.getByTestId("primary-pane")).getByRole("tab", { name: "Diff" });
    expect(diffTab).toHaveAttribute("aria-selected", "true");
  });

  it("the header terminal button opens exactly one Terminal tab and a second click opens no more (UAT A-02)", async () => {
    await setupSelectedTask();

    fireEvent.click(screen.getByTestId("app-header-terminal"));
    await flush();
    expect(tabTitlesStartingWith("Terminal")).toEqual(["Terminal"]);

    fireEvent.click(screen.getByTestId("app-header-terminal"));
    await flush();
    expect(tabTitlesStartingWith("Terminal")).toEqual(["Terminal"]);
  });
});
