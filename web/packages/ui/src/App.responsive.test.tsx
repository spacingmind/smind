// Item 21 (ui-redesign-parity.md): the compact/narrow shell layout.
//
// A separate file from App.test.tsx rather than another describe block in
// it -- these tests mutate `window.innerWidth` and `window.matchMedia`
// globals across a render, and Vitest gives each test *file* its own jsdom
// environment by default (no `isolate: false` in vitest.config.ts), so
// keeping that mutation local to its own file rules out any chance of it
// leaking into App.test.tsx's already-passing (desktop-width) assertions.
import { act } from "react";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { App } from "@/App";
import "@/test/query-scheduler";
import { WsClient } from "@/lib/ws-client";
import { FakeSocket } from "@/test/fake-socket";
import { rightPanel } from "@/lib/right-panel";
import type { Chat, Task, Workspace } from "@/lib/types";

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

/** Flushes pending microtasks, wrapped in `act` -- same helper App.test.tsx uses. */
async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

function respond(socket: FakeSocket, method: string, result: unknown, index = 0): void {
  const matches = socket.sent.filter((e) => e.method === method);
  const env = matches[index];
  if (!env?.id) throw new Error(`no ${method} request #${index} sent yet (have ${matches.length})`);
  socket.emit({ id: env.id, result });
}

function respondAll(socket: FakeSocket, method: string, result: unknown): void {
  for (const env of socket.sent.filter((e) => e.method === method)) {
    if (env.id) socket.emit({ id: env.id, result });
  }
}

/** The wire shape of TASK's sole default chat (ADR-0016 P3) -- see App.test.tsx's own defaultChatFor for the full rationale; this file only ever selects one task, so a single fixed chat suffices. */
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

/** Resolves task's chat.list -- selecting a task now fires this via useTaskChats, and only once it resolves does App.tsx seed the task's default Chat tab. See App.test.tsx's own respondChatList for the full rationale. */
function respondChatList(socket: FakeSocket, task: Task): void {
  respondAll(socket, "chat.list", [defaultChatFor(task)]);
}

async function resolveSidebar(socket: FakeSocket): Promise<void> {
  await flush();
  respond(socket, "workspace.list", [WORKSPACE]);
  await flush();
  respond(socket, "space.list", []);
  respond(socket, "task.list", [TASK]);
  respond(socket, "run.list", []);
  await flush();
}

function clickTaskRow(task: Task): void {
  fireEvent.click(screen.getAllByText(task.Title)[0]!);
}

/**
 * Opens Terminal's tab via the pane's "+" menu -- only Chat is seeded on first
 * visit now (dogfood default-tabs fix), same helper App.test.tsx defines.
 * Enter, not pointerdown -- see that file's comment on why pointerdown
 * never flips the trigger's data-state under this file's fake timers too.
 */
async function openTerminalTab(): Promise<void> {
  const trigger = screen.getByTestId("tabs-new-tab");
  trigger.focus();
  fireEvent.keyDown(trigger, { key: "Enter" });
  await flush();
  fireEvent.click(screen.getByRole("menuitem", { name: "Open Terminal" }));
  await flush();
}

/**
 * Splits Terminal's tab to the right via the tab strip's own "Split" menu --
 * replaces the old single "Open to the side" button (Item 3's rewrite),
 * same helper App.test.tsx defines.
 */
async function splitTerminalTabRight(): Promise<void> {
  const trigger = screen.getByRole("button", { name: "Split Terminal" });
  trigger.focus();
  fireEvent.keyDown(trigger, { key: "Enter" });
  await flush();
  fireEvent.click(screen.getByTestId("workspace-tab-split-right"));
  await flush();
}

/**
 * A controllable `window.innerWidth` + `matchMedia` stub so a test can
 * simulate crossing `hooks/use-mobile.ts`'s 768px breakpoint after mount
 * -- the same "stub matchMedia, then fire its change listener" shape
 * `use-theme.test.tsx` already established for `prefers-color-scheme`,
 * keyed on width instead. `useIsMobile()`'s own effect reads
 * `window.innerWidth` directly (not `matches`) both on mount and inside
 * the 'change' handler, so the stub's `matches` value only has to be
 * internally consistent, never asserted on directly.
 */
function stubViewportWidth(initialWidth: number) {
  Object.defineProperty(window, "innerWidth", { writable: true, configurable: true, value: initialWidth });
  const listeners = new Set<() => void>();
  window.matchMedia = vi.fn().mockImplementation(
    (query: string) =>
      ({
        matches: window.innerWidth < 768,
        media: query,
        onchange: null,
        addEventListener: (_: string, cb: () => void) => listeners.add(cb),
        removeEventListener: (_: string, cb: () => void) => listeners.delete(cb),
        // xterm's CoreBrowserService (mounted by the force-mounted terminal
        // tab -- see App.tsx's PaneTabStrip) still calls the deprecated
        // addListener/removeListener pair; setup.ts's own default stub
        // carries these no-ops too, for the same reason.
        addListener: () => {},
        removeListener: () => {},
        dispatchEvent: () => false,
      }) as unknown as MediaQueryList,
  );
  return {
    resize(width: number) {
      Object.defineProperty(window, "innerWidth", { writable: true, configurable: true, value: width });
      listeners.forEach((cb) => cb());
    },
  };
}

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
  window.location.hash = "";
  window.localStorage.clear();
  rightPanel.resetForTests();
  // Restores jsdom's own default (1024) so a leftover override can't reach
  // a later test in this same file via the shared jsdom window.
  Object.defineProperty(window, "innerWidth", { writable: true, configurable: true, value: 1024 });
});

describe("App compact layout (Item 21)", () => {
  it("below the breakpoint, the sidebar has no resize handle -- it's a drawer, not a fixed column", async () => {
    stubViewportWidth(375);
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    const { container } = render(<App connect={connect} />);
    await resolveSidebar(socket);

    expect(screen.queryByTestId("sidebar-resize-handle")).not.toBeInTheDocument();
    // The compact branch renders a plain flex column: no sidebar panel at
    // all (the sidebar is a Sheet), and no react-resizable-panels group.
    expect(container.querySelector('[data-slot="sidebar-panel"]')).toBeNull();
    expect(container.querySelector('[data-slot="resizable-panel-group"]')).toBeNull();
  });

  it("below the breakpoint, opening the sidebar renders it as an overlay rather than reflowing the content area", async () => {
    stubViewportWidth(375);
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);

    expect(document.querySelector('[data-mobile="true"]')).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Toggle Sidebar" }));
    await flush();

    // shadcn's Sidebar primitive renders its mobile branch as a Sheet
    // (Radix Dialog) once useIsMobile() is true -- it portals to
    // document.body rather than taking a column out of the shell's own
    // flex layout, which is what "graceful, not squeezed" means here.
    expect(document.querySelector('[data-mobile="true"]')).not.toBeNull();
    // The main content area is unaffected: still exactly one connection
    // status header, not duplicated or displaced.
    expect(screen.getAllByTestId("app-connection-status")).toHaveLength(1);
  });

  it("below the breakpoint, picking a task (even the selected one) dismisses the sidebar sheet", async () => {
    stubViewportWidth(375);
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);

    for (const round of [1, 2]) {
      fireEvent.click(screen.getByRole("button", { name: "Toggle Sidebar" }));
      await flush();
      expect(document.querySelector('[data-mobile="true"]'), `sheet open before pick #${round}`).not.toBeNull();

      // Scoped to the sheet: once selected, the title is in the header too.
      fireEvent.click(within(document.querySelector('[data-mobile="true"]') as HTMLElement).getByText(TASK.Title));
      await flush();
      if (round === 1) {
        respondChatList(socket, TASK);
        await flush();
        respondAll(socket, "run.list", []);
        await flush();
      }
      // The Sheet unmounts its content once closed (Radix presence, no timers under jsdom).
      await act(async () => {
        await vi.advanceTimersByTimeAsync(400);
      });
      expect(document.querySelector('[data-mobile="true"]'), `sheet closed after pick #${round}`).toBeNull();
    }
  });

  it("at/above the breakpoint (regression), the sidebar keeps its resize handle", async () => {
    stubViewportWidth(1024);
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);

    expect(screen.getByTestId("sidebar-resize-handle")).toBeInTheDocument();
  });

  it("the split tree (Item 6) doesn't apply below the breakpoint even with an existing split, and reappears above it (graceful, not lossy)", async () => {
    const viewport = stubViewportWidth(1024);
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    const { container } = render(<App connect={connect} />);
    await resolveSidebar(socket);

    clickTaskRow(TASK);
    await flush();
    respondChatList(socket, TASK);
    await flush();
    respondAll(socket, "run.list", []);
    await flush();

    // Terminal isn't seeded (dogfood default-tabs fix) -- open it, then
    // split it (a movable kind) into a second pane, at desktop width.
    await openTerminalTab();
    await splitTerminalTabRight();

    // The sidebar's own handle is a plain separator (data-slot
    // "sidebar-resize-handle"), so any react-resizable-panels handle is the
    // task-pane split's.
    const splitHandle = () => container.querySelector('[data-slot="resizable-handle"]');
    expect(splitHandle()).toBeInTheDocument();

    // Resize down: the split stops rendering, and so does the "split"
    // affordance (there's nowhere for it to open a second pane) -- but
    // the second pane's own tab isn't discarded from state, just not shown.
    act(() => viewport.resize(375));
    await flush();

    expect(splitHandle()).not.toBeInTheDocument();
    expect(screen.queryByTestId("workspace-tab-split")).not.toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Terminal" })).toBeInTheDocument();

    // Resize back up: the split reappears with the same tab, proving the
    // degrade was purely presentational.
    act(() => viewport.resize(1024));
    await flush();

    expect(splitHandle()).toBeInTheDocument();
  });
});

describe("App compact header (app-header-and-tabs)", () => {
  async function mountCompactWithTask(): Promise<void> {
    // The compact sidebar is a closed sheet, so select the task at desktop
    // width first and then shrink to the phone width.
    const viewport = stubViewportWidth(1024);
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);
    clickTaskRow(TASK);
    await flush();
    respondChatList(socket, TASK);
    await flush();
    act(() => viewport.resize(390));
    await flush();
  }

  it("AH-AC9 compact: the header hosts the sidebar toggle", async () => {
    stubViewportWidth(390);
    const socket = new FakeSocket();
    const connect = vi.fn().mockResolvedValue(new WsClient(socket));
    render(<App connect={connect} />);
    await resolveSidebar(socket);

    const header = screen.getByTestId("app-header");
    expect(within(header).getAllByRole("button", { name: "Toggle Sidebar" })).toHaveLength(1);
    expect(screen.getAllByRole("button", { name: "Toggle Sidebar" })).toHaveLength(1);
  });

  it("AH-AC13 compact header shows toggle, title, task menu and terminal; editor pill is container-hidden", async () => {
    await mountCompactWithTask();
    const header = screen.getByTestId("app-header");
    expect(header.className).toContain("@container/app-header");
    expect(within(header).getByRole("button", { name: "Toggle Sidebar" })).toBeInTheDocument();
    expect(within(header).getByTestId("app-header-title")).toHaveTextContent("Fix the bug");
    expect(within(header).getByTestId("app-header-title").querySelector(".truncate")).not.toBeNull();
    expect(within(header).getByTestId("app-header-task-menu")).toBeInTheDocument();
    expect(within(header).getByTestId("app-header-terminal")).toBeInTheDocument();

    // The header's keyboard icon is gone (ui-cleanup-b1 H2): `?` opens the overlay.
    expect(within(header).queryByTestId("app-header-help")).not.toBeInTheDocument();
    // Never rendered at all in a browser build (no local editors).
    expect(within(header).queryByTestId("open-in-editor")).not.toBeInTheDocument();
    // The terminal button is not behind the container query.
    expect(within(header).getByTestId("app-header-terminal").className).not.toContain("hidden");
  });
});

describe("App right panel responsive (issue 1222 B)", () => {
  async function selectTaskAt(width: number): Promise<{ resize: (w: number) => void }> {
    const viewport = stubViewportWidth(1024);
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
    act(() => viewport.resize(width));
    await flush();
    return viewport;
  }

  it("RightPanel_390_FullScreenSheet", async () => {
    const viewport = await selectTaskAt(390);

    act(() => rightPanel.show("files"));
    await flush();
    expect(screen.getByTestId("right-panel-sheet")).toBeInTheDocument();
    const close = screen.getByTestId("right-panel-close");
    expect(close).toBeVisible();

    fireEvent.click(close);
    await flush();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(500);
    });
    expect(rightPanel.get().open).toBe(false);
    expect(screen.queryByTestId("right-panel-sheet")).not.toBeInTheDocument();

    // At desktop width the same call docks an aside instead of a sheet.
    act(() => viewport.resize(1280));
    await flush();
    act(() => rightPanel.show("files"));
    await flush();
    expect(screen.queryByTestId("right-panel-sheet")).not.toBeInTheDocument();
    expect(screen.getByTestId("right-panel")).toHaveAttribute("data-state", "open");
    expect(screen.getByTestId("right-panel").tagName).toBe("ASIDE");
  });
});
