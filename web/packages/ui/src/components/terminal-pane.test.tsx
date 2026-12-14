import { act } from "react";
import { render, screen, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { FakeWsClient } from "@/test/fake-ws-client";
import { TerminalPane, type TerminalHandle } from "@/components/terminal-pane";
import {
  boundTerminalId,
  resetTerminalSessions,
  unbindTerminal,
  useTerminalActivity,
} from "@/lib/terminal-sessions";
import { DEFAULT_TERMINAL_SCROLLBACK, TERMINAL_SCROLLBACK_STORAGE_KEY } from "@/lib/terminal-prefs";
import type { Task, TerminalSessionStatus } from "@/lib/types";

// The session<->tab binding this component now consults
// (lib/terminal-sessions.ts, Item 20) lives outside React, so it survives
// across this file's many render() calls unless cleared -- otherwise a
// later test's "first mount for this task" would spuriously see the
// previous test's tab as already bound to a session.
afterEach(() => {
  resetTerminalSessions();
});

const TASK_A: Task = { inPlace: false,
  ID: 1,
  WorkspaceID: 1,
  SpaceID: null,
  Title: "Task A",
  Status: "active",
  WorktreePath: "/tmp/a",
  Branch: "task-a",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
  ArchivedAt: null,
};

const TASK_B: Task = { ...TASK_A, ID: 2, Title: "Task B", Branch: "task-b" };

function sessionStatus(overrides: Partial<TerminalSessionStatus> = {}): TerminalSessionStatus {
  return {
    ID: "term-1",
    TaskID: TASK_A.ID,
    StartedAt: "2024-01-01T00:00:00Z",
    Status: "running",
    ClosedAt: null,
    ...overrides,
  };
}

/**
 * A fake implementing TerminalHandle's surface, recording every call and
 * exposing emitData/emitResize to drive the callbacks TerminalPane
 * subscribes via onData/onResize -- the terminal-widget-boundary
 * counterpart to FakeWsClient, for exactly the reason TerminalHandle's own
 * doc comment gives: a real xterm.js instance needs browser canvas/layout
 * APIs jsdom doesn't implement, so these tests exercise TerminalPane's own
 * wiring logic (terminal.list/create/attach/write/resize, detach-on-unmount)
 * against this fake instead.
 */
class FakeTerminalHandle implements TerminalHandle {
  opened: HTMLElement | null = null;
  disposed = false;
  fitCalls = 0;
  focusCalls = 0;
  writes: (string | Uint8Array)[] = [];
  /** Unset by default (like a handle that can't report its size); a test assigns it to exercise the send-size-on-attach path. */
  size?: () => { cols: number; rows: number };
  /** Test-only: flips to true to mimic the shell switching to application cursor mode. */
  appCursor = false;
  private dataCallback: ((data: string) => void) | null = null;
  private resizeCallback: ((size: { cols: number; rows: number }) => void) | null = null;
  private selection = "";
  private selectionCallback: (() => void) | null = null;

  focus(): void {
    this.focusCalls++;
  }

  applicationCursorKeys(): boolean {
    return this.appCursor;
  }

  getSelection(): string {
    return this.selection;
  }

  onSelectionChange(callback: () => void): { dispose(): void } {
    this.selectionCallback = callback;
    return { dispose: () => (this.selectionCallback = null) };
  }

  /** Test-only: simulates the user selecting text, firing onSelectionChange the way xterm.js does. */
  setSelection(text: string): void {
    this.selection = text;
    this.selectionCallback?.();
  }

  open(container: HTMLElement): void {
    this.opened = container;
  }

  onData(callback: (data: string) => void): { dispose(): void } {
    this.dataCallback = callback;
    return { dispose: () => (this.dataCallback = null) };
  }

  onResize(callback: (size: { cols: number; rows: number }) => void): { dispose(): void } {
    this.resizeCallback = callback;
    return { dispose: () => (this.resizeCallback = null) };
  }

  write(data: string | Uint8Array): void {
    this.writes.push(data);
  }

  fit(): void {
    this.fitCalls++;
  }

  dispose(): void {
    this.disposed = true;
  }

  emitData(data: string): void {
    this.dataCallback?.(data);
  }

  emitResize(cols: number, rows: number): void {
    this.resizeCallback?.({ cols, rows });
  }
}

/**
 * A minimal ResizeObserver stub -- jsdom doesn't implement the real thing
 * (see terminal-pane.tsx's own early-return for why), so the resize-
 * debounce test below installs this on `global` for its own duration and
 * drives it manually via `trigger()`, standing in for however many layout
 * ticks a real browser would deliver during a drag.
 */
class FakeResizeObserver {
  static instances: FakeResizeObserver[] = [];
  constructor(private readonly callback: ResizeObserverCallback) {
    FakeResizeObserver.instances.push(this);
  }
  observe(): void {}
  unobserve(): void {}
  disconnect(): void {}
  trigger(): void {
    this.callback([], this as unknown as ResizeObserver);
  }
}

/** Flushes pending microtasks, wrapped in `act` so React commits any resulting state updates before the caller asserts -- same helper as task-detail.test.tsx. */
async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

function base64Of(text: string): string {
  return btoa(text);
}

describe("TerminalPane", () => {
  it("mounting opens the terminal handle and calls terminal.list, then terminal.create then terminal.attach when no session exists yet", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
    await flush();

    expect(fake.opened).toBe(screen.getByTestId("terminal-container"));

    const listCall = client.nth("terminal.list", 0);
    expect(listCall.params).toEqual({ taskId: TASK_A.ID });

    // terminal.create must not be issued before terminal.list resolves.
    expect(client.calls.some((c) => c.method === "terminal.create")).toBe(false);

    listCall.resolve([]);
    await flush();

    const createCall = client.nth("terminal.create", 0);
    expect(createCall.params).toEqual({ taskId: TASK_A.ID });
    expect(client.calls.some((c) => c.method === "terminal.attach")).toBe(false);

    createCall.resolve({ terminalId: "term-1" });
    await flush();

    const attachCall = client.nth("terminal.attach", 0);
    expect(attachCall.params).toEqual({ terminalId: "term-1" });
    // Running terminal: no status line at all -- the tab strip shows the title.
    expect(screen.queryByTestId("terminal-status")).not.toBeInTheDocument();
  });

  it("insets the terminal from the pane edges without padding the fit host", async () => {
    const client = new FakeWsClient();
    render(<TerminalPane client={client} task={TASK_A} createTerminal={() => new FakeTerminalHandle()} />);
    await flush();
    const host = screen.getByTestId("terminal-container");
    const wrapper = screen.getByTestId("terminal-inset");
    expect(host.parentElement).toBe(wrapper);
    expect(wrapper.className).toContain("p-2");
    expect(wrapper.className).toContain("bg-panel");
    expect(host.className).not.toMatch(/(^|\s)p[xytrbl]?-/);
  });

  it("touch control row renders after the terminal", async () => {
    const client = new FakeWsClient();
    render(<TerminalPane client={client} task={TASK_A} createTerminal={() => new FakeTerminalHandle()} />);
    await flush();
    const host = screen.getByTestId("terminal-container");
    const row = screen.getByTestId("terminal-touch-actions");
    expect(host.compareDocumentPosition(row) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(host.closest('[class*="flex-col"]')?.lastElementChild).toBe(row);
  });

  it("lifts the touch row above the on-screen keyboard", async () => {
    const listeners: Record<string, () => void> = {};
    const vv = {
      height: 500,
      offsetTop: 0,
      addEventListener: (type: string, fn: () => void) => {
        listeners[type] = fn;
      },
      removeEventListener: () => {},
    };
    const originalHeight = window.innerHeight;
    Object.defineProperty(window, "visualViewport", { configurable: true, value: vv });
    window.innerHeight = 800;
    try {
      const client = new FakeWsClient();
      render(<TerminalPane client={client} task={TASK_A} createTerminal={() => new FakeTerminalHandle()} />);
      await flush();
      const row = screen.getByTestId("terminal-touch-actions");
      expect(row.style.marginBottom).toBe("300px");

      vv.height = 800;
      act(() => listeners.resize());
      expect(["0px", ""]).toContain(row.style.marginBottom);
      // jsdom may drop env() values; only assert it when kept.
      if (row.style.paddingBottom) expect(row.style.paddingBottom).toContain("safe-area-inset-bottom");
    } finally {
      Object.defineProperty(window, "visualViewport", { configurable: true, value: undefined });
      window.innerHeight = originalHeight;
    }
  });

  it("shows no header row while a terminal is running", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
    await flush();
    client.nth("terminal.list", 0).resolve([]);
    await flush();
    client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
    await flush();

    expect(screen.queryByTestId("terminal-status")).not.toBeInTheDocument();
    expect(document.querySelector('[data-slot="pane-header"]')).toBeNull();
  });

  it("focuses the terminal when its tab is in front, and again when it is re-activated; not while behind", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    const { rerender } = render(<TerminalPane client={client} task={TASK_A} active={false} createTerminal={() => fake} />);
    await flush();
    expect(fake.focusCalls).toBe(0);

    rerender(<TerminalPane client={client} task={TASK_A} active createTerminal={() => fake} />);
    await flush();
    expect(fake.focusCalls).toBe(1);

    rerender(<TerminalPane client={client} task={TASK_A} active={false} createTerminal={() => fake} />);
    rerender(<TerminalPane client={client} task={TASK_A} active createTerminal={() => fake} />);
    await flush();
    expect(fake.focusCalls).toBe(2);
  });

  it("focuses a terminal that mounts already in front", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
    await flush();
    expect(fake.focusCalls).toBe(1);
  });

  it("writes incoming base64-encoded 'data' events into the terminal handle, decoded to bytes", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
    await flush();
    client.nth("terminal.list", 0).resolve([]);
    await flush();
    client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
    await flush();

    client.emit("terminal.attach", 0, "data", { data: base64Of("hello ") });
    await flush();
    client.emit("terminal.attach", 0, "data", { data: base64Of("world") });
    await flush();

    expect(fake.writes).toHaveLength(2);
    const decoded = fake.writes.map((w) => new TextDecoder().decode(w as Uint8Array)).join("");
    expect(decoded).toBe("hello world");
  });

  it("forwards keystrokes (the terminal handle's onData) via terminal.write", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
    await flush();
    client.nth("terminal.list", 0).resolve([]);
    await flush();
    client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
    await flush();

    fake.emitData("echo hi\n");
    await flush();

    const writeCall = client.nth("terminal.write", 0);
    expect(writeCall.params).toEqual({ terminalId: "term-1", data: "echo hi\n" });
  });

  it("forwards the terminal handle's own resize (onResize) via terminal.resize", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
    await flush();
    client.nth("terminal.list", 0).resolve([]);
    await flush();
    client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
    await flush();

    fake.emitResize(120, 40);
    await flush();

    const resizeCall = client.nth("terminal.resize", 0);
    expect(resizeCall.params).toEqual({ terminalId: "term-1", cols: 120, rows: 40 });
  });

  it("sends the terminal's already-fitted size via terminal.resize on attach, before terminal.attach", async () => {
    // The mount-time fit() resizes the widget before any session id
    // exists, so its onResize is dropped; without this the PTY would sit
    // at its 80x24 default until the container next resizes.
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    fake.size = () => ({ cols: 132, rows: 43 });
    render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
    await flush();
    client.nth("terminal.list", 0).resolve([]);
    await flush();
    client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
    await flush();

    expect(client.nth("terminal.resize", 0).params).toEqual({ terminalId: "term-1", cols: 132, rows: 43 });
    const methods = client.calls.map((c) => c.method);
    expect(methods.indexOf("terminal.resize")).toBeLessThan(methods.indexOf("terminal.attach"));
  });

  it("debounces rapid container resize observations into a single fit() call", async () => {
    vi.useFakeTimers();
    const originalResizeObserver = global.ResizeObserver;
    global.ResizeObserver = FakeResizeObserver as unknown as typeof ResizeObserver;
    FakeResizeObserver.instances = [];

    try {
      const client = new FakeWsClient();
      const fake = new FakeTerminalHandle();
      render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);

      // The key bar observes its own width too; a tick reaches every observer, like in a browser.
      expect(FakeResizeObserver.instances.length).toBeGreaterThan(0);
      const observer = { trigger: () => FakeResizeObserver.instances.forEach((o) => o.trigger()) };
      const fitCallsAtMount = fake.fitCalls;

      // Three observation ticks in quick succession -- what a continuous
      // pane-resize drag looks like -- must settle into exactly one fit(),
      // not one per tick.
      act(() => observer.trigger());
      act(() => observer.trigger());
      act(() => observer.trigger());
      expect(fake.fitCalls).toBe(fitCallsAtMount);

      act(() => {
        vi.advanceTimersByTime(99);
      });
      expect(fake.fitCalls).toBe(fitCallsAtMount);

      act(() => {
        vi.advanceTimersByTime(1);
      });
      expect(fake.fitCalls).toBe(fitCallsAtMount + 1);
    } finally {
      global.ResizeObserver = originalResizeObserver;
      vi.useRealTimers();
    }
  });

  it("aborts (does not close) an actively streaming terminal.attach on unmount, and disposes the terminal handle", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    const { unmount } = render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
    await flush();
    client.nth("terminal.list", 0).resolve([]);
    await flush();
    client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
    await flush();

    const attachCall = client.nth("terminal.attach", 0);
    expect(attachCall.options?.signal?.aborted).toBeFalsy();

    unmount();

    expect(attachCall.options?.signal?.aborted).toBe(true);
    expect(client.calls.some((c) => c.method === "terminal.close")).toBe(false);
    expect(fake.disposed).toBe(true);
  });

  it("surfaces a terminal.list failure as an error message", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
    await flush();

    client.nth("terminal.list", 0).reject(new Error("daemon unreachable"));
    await flush();

    expect(screen.getByTestId("terminal-error")).toHaveTextContent("daemon unreachable");
  });

  it("surfaces a terminal.create failure as an error message", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
    await flush();
    client.nth("terminal.list", 0).resolve([]);
    await flush();

    client.nth("terminal.create", 0).reject(new Error("no worktree"));
    await flush();

    expect(screen.getByTestId("terminal-error")).toHaveTextContent("no worktree");
  });

  it("switching tasks detaches the previous task's attach and starts a fresh terminal.list/create/attach for the new task", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    const stableFactory = () => fake;
    const { rerender } = render(<TerminalPane client={client} task={TASK_A} createTerminal={stableFactory} />);
    await flush();
    client.nth("terminal.list", 0).resolve([]);
    await flush();
    client.nth("terminal.create", 0).resolve({ terminalId: "term-a" });
    await flush();
    const attachA = client.nth("terminal.attach", 0);
    expect(attachA.options?.signal?.aborted).toBeFalsy();

    rerender(<TerminalPane client={client} task={TASK_B} createTerminal={stableFactory} />);
    await flush();

    expect(attachA.options?.signal?.aborted).toBe(true);
    expect(client.calls.some((c) => c.method === "terminal.close")).toBe(false);

    const listB = client.nth("terminal.list", 1);
    expect(listB.params).toEqual({ taskId: TASK_B.ID });
    listB.resolve([]);
    await flush();

    const createB = client.nth("terminal.create", 1);
    expect(createB.params).toEqual({ taskId: TASK_B.ID });
    createB.resolve({ terminalId: "term-b" });
    await flush();

    const attachB = client.nth("terminal.attach", 1);
    expect(attachB.params).toEqual({ terminalId: "term-b" });
  });

  it("renders with no client without crashing, and never calls terminal.list/terminal.create", async () => {
    const fake = new FakeTerminalHandle();
    render(<TerminalPane client={null} task={TASK_A} createTerminal={() => fake} />);
    await flush();

    expect(screen.getByTestId("terminal-status")).toHaveTextContent("starting terminal");
    expect(fake.opened).not.toBeNull();
  });

  describe("reconnect resync", () => {
    it("given a new post-reconnect client, re-issues terminal.list and re-attaches to the same still-running id instead of a fresh terminal.create", async () => {
      const client1 = new FakeWsClient();
      const fake = new FakeTerminalHandle();
      const { rerender } = render(<TerminalPane client={client1} task={TASK_A} createTerminal={() => fake} />);
      await flush();
      client1.nth("terminal.list", 0).resolve([]);
      await flush();
      client1.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
      await flush();
      expect(client1.nth("terminal.attach", 0).params).toEqual({ terminalId: "term-1" });

      // App.tsx swaps in a genuinely new WsClient instance after a
      // successful reconnect -- task.ID is unchanged, only the client
      // reference changed.
      const client2 = new FakeWsClient();
      rerender(<TerminalPane client={client2} task={TASK_A} createTerminal={() => fake} />);
      await flush();

      const listCall = client2.nth("terminal.list", 0);
      expect(listCall.params).toEqual({ taskId: TASK_A.ID });
      listCall.resolve([sessionStatus({ ID: "term-1", Status: "running" })]);
      await flush();

      // Re-attaches to the same id -- never a fresh terminal.create.
      expect(client2.calls.some((c) => c.method === "terminal.create")).toBe(false);
      const reattach = client2.nth("terminal.attach", 0);
      expect(reattach.params).toEqual({ terminalId: "term-1" });
      expect(screen.queryByTestId("terminal-status")).not.toBeInTheDocument();
    });

    it("given a session that comes back status: interrupted post-reconnect, renders the distinct 'session ended: daemon restarted' state, not a generic error", async () => {
      const client1 = new FakeWsClient();
      const fake = new FakeTerminalHandle();
      const { rerender } = render(<TerminalPane client={client1} task={TASK_A} createTerminal={() => fake} />);
      await flush();
      client1.nth("terminal.list", 0).resolve([]);
      await flush();
      client1.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
      await flush();

      const client2 = new FakeWsClient();
      rerender(<TerminalPane client={client2} task={TASK_A} createTerminal={() => fake} />);
      await flush();

      client2.nth("terminal.list", 0).resolve([sessionStatus({ ID: "term-1", Status: "interrupted" })]);
      await flush();

      // DT3-B: the retained scrollback of the interrupted session is now
      // replayed through terminal.attach (never adopted -- no create, no
      // binding); the pane still renders the distinct interrupted state.
      expect(client2.nth("terminal.attach", 0).params).toEqual({ terminalId: "term-1" });
      expect(client2.calls.some((c) => c.method === "terminal.create")).toBe(false);
      expect(screen.getByTestId("terminal-ended")).toHaveTextContent("session ended: daemon restarted");
      expect(screen.queryByTestId("terminal-error")).not.toBeInTheDocument();
      expect(screen.getByTestId("terminal-status")).toHaveTextContent("interrupted");
    });

    it("shows a connection-lost banner while connectionStatus is 'reconnecting', without discarding the existing terminal output", async () => {
      const client = new FakeWsClient();
      const fake = new FakeTerminalHandle();
      const stableFactory = () => fake;
      const { rerender } = render(
        <TerminalPane client={client} task={TASK_A} connectionStatus="connected" createTerminal={stableFactory} />,
      );
      await flush();
      client.nth("terminal.list", 0).resolve([]);
      await flush();
      client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
      await flush();

      expect(screen.queryByTestId("connection-banner")).not.toBeInTheDocument();

      rerender(<TerminalPane client={client} task={TASK_A} connectionStatus="reconnecting" createTerminal={stableFactory} />);
      await flush();

      expect(screen.getByTestId("connection-banner")).toBeInTheDocument();
      // The terminal widget itself (and its already-rendered output) stays
      // mounted -- only a banner is added, nothing is torn down.
      expect(fake.disposed).toBe(false);
    });

    it("reconnect with two running sessions for the task lands on previousId's exact session, not just whichever is first in the list", async () => {
      const client1 = new FakeWsClient();
      const fake = new FakeTerminalHandle();
      const { rerender } = render(<TerminalPane client={client1} task={TASK_A} createTerminal={() => fake} />);
      await flush();
      client1.nth("terminal.list", 0).resolve([]);
      await flush();
      client1.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
      await flush();
      expect(client1.nth("terminal.attach", 0).params).toEqual({ terminalId: "term-1" });

      const client2 = new FakeWsClient();
      rerender(<TerminalPane client={client2} task={TASK_A} createTerminal={() => fake} />);
      await flush();

      // Another tab's session for the same task happens to be running too,
      // and is listed *before* this pane's own session -- picking "the
      // first running entry" would silently swap this pane onto it.
      client2.nth("terminal.list", 0).resolve([
        sessionStatus({ ID: "term-other-tab", Status: "running" }),
        sessionStatus({ ID: "term-1", Status: "running" }),
      ]);
      await flush();

      expect(client2.calls.some((c) => c.method === "terminal.create")).toBe(false);
      const reattach = client2.nth("terminal.attach", 0);
      expect(reattach.params).toEqual({ terminalId: "term-1" });
      expect(screen.queryByTestId("terminal-status")).not.toBeInTheDocument();
    });

    it("a session closed with its tab (binding cleared), then a later reconnect, creates a fresh terminal instead of getting stuck showing 'session closed'", async () => {
      const client1 = new FakeWsClient();
      const fake = new FakeTerminalHandle();
      const stableFactory = () => fake;
      const { rerender } = render(<TerminalPane client={client1} task={TASK_A} createTerminal={stableFactory} />);
      await flush();
      client1.nth("terminal.list", 0).resolve([]);
      await flush();
      client1.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
      await flush();

      // Closing the terminal's *tab* is what ends a session now: the
      // reaper calls terminal.close and clears the tab's binding, leaving
      // exactly this state behind for the next mount/reconnect.
      unbindTerminal(`${TASK_A.ID}:terminal`);

      const client2 = new FakeWsClient();
      rerender(<TerminalPane client={client2} task={TASK_A} createTerminal={stableFactory} />);
      await flush();

      const listCall = client2.nth("terminal.list", 0);
      expect(listCall.params).toEqual({ taskId: TASK_A.ID });
      // The daemon still remembers the now-closed session.
      listCall.resolve([sessionStatus({ ID: "term-1", Status: "closed" })]);
      await flush();

      // Must call terminal.create for a fresh session, not get stuck on
      // the old (already-closed-by-us) id showing "session closed"
      // forever.
      const createCall = client2.nth("terminal.create", 0);
      expect(createCall.params).toEqual({ taskId: TASK_A.ID });
      expect(screen.queryByTestId("terminal-ended")).not.toBeInTheDocument();

      createCall.resolve({ terminalId: "term-2" });
      await flush();
      expect(client2.nth("terminal.attach", 0).params).toEqual({ terminalId: "term-2" });
      expect(screen.queryByTestId("terminal-status")).not.toBeInTheDocument();
    });
  });
});

describe("TerminalPane copy/paste (Item 20)", () => {
  it("disables Copy until something is selected, and enables it once it is", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
    await flush();
    client.nth("terminal.list", 0).resolve([]);
    await flush();
    client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
    await flush();

    expect(screen.getByTestId("terminal-copy")).toBeDisabled();

    fake.setSelection("selected text");
    await flush();
    expect(screen.getByTestId("terminal-copy")).toBeEnabled();
  });

  it("copies the current selection to the clipboard", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
    try {
      const client = new FakeWsClient();
      const fake = new FakeTerminalHandle();
      render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
      await flush();
      client.nth("terminal.list", 0).resolve([]);
      await flush();
      client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
      await flush();

      fake.setSelection("hello world");
      await flush();
      fireEvent.click(screen.getByTestId("terminal-copy"));
      await flush();

      expect(writeText).toHaveBeenCalledWith("hello world");
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("pastes clipboard text via terminal.write, not into the local buffer", async () => {
    const readText = vi.fn().mockResolvedValue("pasted!");
    vi.stubGlobal("navigator", { ...navigator, clipboard: { readText } });
    try {
      const client = new FakeWsClient();
      const fake = new FakeTerminalHandle();
      render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
      await flush();
      client.nth("terminal.list", 0).resolve([]);
      await flush();
      client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
      await flush();

      fireEvent.click(screen.getByTestId("terminal-paste"));
      await flush();

      const writeCall = client.nth("terminal.write", 0);
      expect(writeCall.params).toEqual({ terminalId: "term-1", data: "pasted!" });
      // Never written straight into the emulator's own buffer -- the PTY
      // echoes, so a local write would double it.
      expect(fake.writes).toEqual([]);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("surfaces a paste failure without touching the terminal content", async () => {
    const readText = vi.fn().mockRejectedValue(new Error("clipboard denied"));
    vi.stubGlobal("navigator", { ...navigator, clipboard: { readText } });
    try {
      const client = new FakeWsClient();
      const fake = new FakeTerminalHandle();
      render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
      await flush();
      client.nth("terminal.list", 0).resolve([]);
      await flush();
      client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
      await flush();

      fireEvent.click(screen.getByTestId("terminal-paste"));
      await flush();

      expect(screen.getByTestId("terminal-paste-error")).toHaveTextContent("clipboard denied");
    } finally {
      vi.unstubAllGlobals();
    }
  });
});

describe("TerminalPane scrollback (Item 20)", () => {
  afterEach(() => {
    window.localStorage.clear();
  });

  it("creates the terminal with the persisted scrollback size, defaulting when nothing is stored", async () => {
    const client = new FakeWsClient();
    let capturedOptions: { scrollback: number } | undefined;
    const fake = new FakeTerminalHandle();
    render(
      <TerminalPane
        client={client}
        task={TASK_A}
        createTerminal={(options) => {
          capturedOptions = options;
          return fake;
        }}
      />,
    );
    await flush();

    expect(capturedOptions).toMatchObject({ scrollback: DEFAULT_TERMINAL_SCROLLBACK });
  });

  it("honors a scrollback size persisted by the settings screen (Item 13's eventual home for this)", async () => {
    window.localStorage.setItem(TERMINAL_SCROLLBACK_STORAGE_KEY, "5000");

    const client = new FakeWsClient();
    let capturedOptions: { scrollback: number } | undefined;
    const fake = new FakeTerminalHandle();
    render(
      <TerminalPane
        client={client}
        task={TASK_A}
        createTerminal={(options) => {
          capturedOptions = options;
          return fake;
        }}
      />,
    );
    await flush();

    expect(capturedOptions).toMatchObject({ scrollback: 5000 });
  });
});

describe("TerminalPane multiple terminals per task (Item 20)", () => {
  it("two terminal tabs create two distinct sessions, not the same one", async () => {
    const clientA = new FakeWsClient();
    const fakeA = new FakeTerminalHandle();
    render(
      <TerminalPane client={clientA} task={TASK_A} tabKey={`${TASK_A.ID}:terminal`} createTerminal={() => fakeA} />,
    );
    await flush();
    clientA.nth("terminal.list", 0).resolve([]);
    await flush();
    clientA.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
    await flush();

    const clientB = new FakeWsClient();
    const fakeB = new FakeTerminalHandle();
    render(
      <TerminalPane client={clientB} task={TASK_A} tabKey={`${TASK_A.ID}:terminal:2`} createTerminal={() => fakeB} />,
    );
    await flush();
    // Both sessions are running server-side, term-1 already bound to the
    // first tab -- the second tab must not adopt it.
    clientB.nth("terminal.list", 0).resolve([sessionStatus({ ID: "term-1", Status: "running" })]);
    await flush();

    const createCall = clientB.nth("terminal.create", 0);
    expect(createCall.params).toEqual({ taskId: TASK_A.ID });
    createCall.resolve({ terminalId: "term-2" });
    await flush();

    // Both panes are running sessions: no status lines, no cross-binding.
    expect(boundTerminalId(`${TASK_A.ID}:terminal`)).toBe("term-1");
    expect(boundTerminalId(`${TASK_A.ID}:terminal:2`)).toBe("term-2");
    expect(screen.queryAllByTestId("terminal-status")).toHaveLength(0);
  });

  it("switching between two terminal tabs detaches rather than closes either session", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    const { unmount } = render(
      <TerminalPane client={client} task={TASK_A} tabKey={`${TASK_A.ID}:terminal`} createTerminal={() => fake} />,
    );
    await flush();
    client.nth("terminal.list", 0).resolve([]);
    await flush();
    client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
    await flush();

    // Switching tabs unmounts this pane (App.tsx's Tabs) -- the same
    // detach path an ordinary task switch takes.
    unmount();
    await flush();

    expect(client.calls.filter((c) => c.method === "terminal.close")).toHaveLength(0);
    expect(fake.disposed).toBe(true);
  });
});

describe("useTerminalActivity (Item 20)", () => {
  it("marks a tab whose pane received data while inactive, and clears it when the pane becomes active", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    const tabKey = `${TASK_A.ID}:terminal:2`;

    function Marker() {
      const busy = useTerminalActivity(tabKey);
      return <span data-testid="marker">{busy ? "busy" : "idle"}</span>;
    }

    const { rerender } = render(
      <>
        <Marker />
        <TerminalPane client={client} task={TASK_A} tabKey={tabKey} active={false} createTerminal={() => fake} />
      </>,
    );
    await flush();
    client.nth("terminal.list", 0).resolve([]);
    await flush();
    client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
    await flush();

    expect(screen.getByTestId("marker")).toHaveTextContent("idle");

    client.emit("terminal.attach", 0, "data", { data: base64Of("output") });
    await flush();
    expect(screen.getByTestId("marker")).toHaveTextContent("busy");

    rerender(
      <>
        <Marker />
        <TerminalPane client={client} task={TASK_A} tabKey={tabKey} active createTerminal={() => fake} />
      </>,
    );
    await flush();

    expect(screen.getByTestId("marker")).toHaveTextContent("idle");
  });

  it("does not mark the tab for data received while it's already active", async () => {
    const client = new FakeWsClient();
    const fake = new FakeTerminalHandle();
    const tabKey = `${TASK_A.ID}:terminal`;

    function Marker() {
      const busy = useTerminalActivity(tabKey);
      return <span data-testid="marker">{busy ? "busy" : "idle"}</span>;
    }

    render(
      <>
        <Marker />
        <TerminalPane client={client} task={TASK_A} tabKey={tabKey} active createTerminal={() => fake} />
      </>,
    );
    await flush();
    client.nth("terminal.list", 0).resolve([]);
    await flush();
    client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
    await flush();

    client.emit("terminal.attach", 0, "data", { data: base64Of("output") });
    await flush();

    expect(screen.getByTestId("marker")).toHaveTextContent("idle");
  });
});

describe("TerminalPane touch key bar", () => {
  async function mount(fake = new FakeTerminalHandle()) {
    const client = new FakeWsClient();
    render(<TerminalPane client={client} task={TASK_A} createTerminal={() => fake} />);
    await flush();
    client.nth("terminal.list", 0).resolve([]);
    await flush();
    client.nth("terminal.create", 0).resolve({ terminalId: "term-1" });
    await flush();
    return { client, fake };
  }

  function writes(client: FakeWsClient): string[] {
    return client.calls
      .filter((c) => c.method === "terminal.write")
      .map((c) => (c.params as { data: string }).data);
  }

  it("Esc key writes ESC", async () => {
    const { client } = await mount();
    fireEvent.click(screen.getByTestId("terminal-key-esc"));
    expect(writes(client)).toEqual(["\x1b"]);
  });

  it("Tab key writes HT", async () => {
    const { client } = await mount();
    fireEvent.click(screen.getByTestId("terminal-key-tab"));
    expect(writes(client)).toEqual(["\t"]);
  });

  it("Enter key writes CR", async () => {
    const { client } = await mount();
    fireEvent.click(screen.getByTestId("terminal-key-enter"));
    expect(writes(client)).toEqual(["\r"]);
  });

  it("arrow keys write CSI A/B/C/D", async () => {
    const { client } = await mount();
    for (const id of ["up", "down", "right", "left"]) fireEvent.click(screen.getByTestId(`terminal-key-${id}`));
    expect(writes(client)).toEqual(["\x1b[A", "\x1b[B", "\x1b[C", "\x1b[D"]);
  });

  it("arrow keys write SS3 when the terminal is in application cursor mode", async () => {
    const fake = new FakeTerminalHandle();
    fake.appCursor = true;
    const { client } = await mount(fake);
    fireEvent.click(screen.getByTestId("terminal-key-up"));
    expect(writes(client)).toEqual(["\x1bOA"]);
  });

  it("sticky modifier applies to the next key", async () => {
    const { client } = await mount();
    fireEvent.click(screen.getByTestId("terminal-key-ctrl"));
    expect(screen.getByTestId("terminal-key-ctrl")).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(screen.getByTestId("terminal-key-up"));
    expect(writes(client)).toEqual(["\x1b[1;5A"]);
  });

  it("sticky modifier clears after one key", async () => {
    const { client } = await mount();
    fireEvent.click(screen.getByTestId("terminal-key-ctrl"));
    fireEvent.click(screen.getByTestId("terminal-key-up"));
    fireEvent.click(screen.getByTestId("terminal-key-up"));
    expect(writes(client)).toEqual(["\x1b[1;5A", "\x1b[A"]);
    expect(screen.getByTestId("terminal-key-ctrl")).toHaveAttribute("aria-pressed", "false");
  });

  it("tapping a modifier twice disarms it", async () => {
    const { client } = await mount();
    fireEvent.click(screen.getByTestId("terminal-key-ctrl"));
    fireEvent.click(screen.getByTestId("terminal-key-ctrl"));
    expect(screen.getByTestId("terminal-key-ctrl")).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(screen.getByTestId("terminal-key-up"));
    expect(writes(client)).toEqual(["\x1b[A"]);
  });

  it("an armed Ctrl turns the next typed c into ETX", async () => {
    const { client, fake } = await mount();
    fireEvent.click(screen.getByTestId("terminal-key-ctrl"));
    act(() => fake.emitData("c"));
    act(() => fake.emitData("c"));
    expect(writes(client)).toEqual(["\x03", "c"]);
    expect(screen.getByTestId("terminal-key-ctrl")).toHaveAttribute("aria-pressed", "false");
  });

  it("a bar key refocuses the terminal", async () => {
    const { fake } = await mount();
    const before = fake.focusCalls;
    fireEvent.click(screen.getByTestId("terminal-key-esc"));
    expect(fake.focusCalls).toBeGreaterThan(before);
  });
});
