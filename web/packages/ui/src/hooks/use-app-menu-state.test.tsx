import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { agentsTab, terminalTab } from "@/components/tab-registry";
import { useAppMenuState } from "@/hooks/use-app-menu-state";
import { useTaskTabs } from "@/hooks/use-task-tabs";
import type { AppMenuStateItem } from "@/lib/app-menu-state";

// The desktop bridge, faked: only `appMenuSetState` is called by the hook. The
// hook reads no OS, so what this test sees is what macOS, Windows and Linux send.
const bridge = vi.hoisted(() => ({
  setState: vi.fn<(items: readonly AppMenuStateItem[]) => Promise<void>>(() => Promise.resolve()),
}));

vi.mock("@/lib/platform", async (orig) => ({
  ...(await orig<typeof import("@/lib/platform")>()),
  isDesktop: true,
  desktop: { appMenuSetState: bridge.setState },
}));

const TASK = 1;
const CHATS = [{ ID: 1, Title: "Chat" }];

/** The real tab store and the hook, wired as App.tsx wires them. */
function renderApp() {
  return renderHook(() => {
    const tabs = useTaskTabs();
    useAppMenuState(tabs.tabsByTask.get(TASK));
    return tabs;
  });
}

function flags(items: readonly AppMenuStateItem[]): Record<string, boolean> {
  return Object.fromEntries(items.map((item) => [item.id, item.enabled]));
}

/** Every snapshot sent so far, as id -> enabled maps. */
function sent(): Record<string, boolean>[] {
  return bridge.setState.mock.calls.map(([items]) => flags(items));
}

const OFF = { "file-new-tab": false, "file-close-tab": false, "view-find": false };
const CHAT = { "file-new-tab": true, "file-close-tab": true, "view-find": true };
const EMPTY_PANE = { "file-new-tab": true, "file-close-tab": false, "view-find": false };
const AGENTS = { "file-new-tab": true, "file-close-tab": true, "view-find": false };

let focused = true;

beforeEach(() => {
  focused = true;
  bridge.setState.mockClear();
  vi.spyOn(document, "hasFocus").mockImplementation(() => focused);
});

afterEach(() => {
  vi.restoreAllMocks();
  window.localStorage.clear();
});

describe("useAppMenuState (issue 1059)", () => {
  it("app_menu_state_follows_tabs_opening_and_closing", () => {
    const app = renderApp();
    // No task layout yet: every stateful item off.
    expect(sent()).toEqual([OFF]);

    // The task's default chat tab opens: New Tab, Close Tab and Find turn on.
    act(() => app.result.current.ensureTaskChats(TASK, CHATS));
    expect(sent()).toEqual([OFF, CHAT]);

    // A non-findable tab becomes active: Find turns off, the rest stay on.
    act(() => app.result.current.openTab(TASK, agentsTab(TASK)));
    expect(sent()).toEqual([OFF, CHAT, AGENTS]);

    // Closing it puts the chat back in front.
    act(() => app.result.current.closeTab(TASK, agentsTab(TASK).key));
    expect(sent()).toEqual([OFF, CHAT, AGENTS, CHAT]);

    // The last tab closes: the pane stays, empty, so only New Tab can run.
    act(() => app.result.current.closeTab(TASK, "1:chat:1"));
    expect(sent()).toEqual([OFF, CHAT, AGENTS, CHAT, EMPTY_PANE]);
  });

  it("app_menu_state_is_sent_on_change_only", () => {
    const app = renderApp();
    act(() => app.result.current.ensureTaskChats(TASK, CHATS));
    expect(sent()).toEqual([OFF, CHAT]);

    // A re-render with the same layout sends nothing.
    app.rerender();
    expect(sent()).toEqual([OFF, CHAT]);

    // A new layout whose snapshot is the same (a second findable, closable tab)
    // sends nothing either.
    act(() => app.result.current.openTab(TASK, terminalTab(TASK, 2)));
    expect(sent()).toEqual([OFF, CHAT]);
    act(() => app.result.current.activate(TASK, "1:chat:1"));
    expect(sent()).toEqual([OFF, CHAT]);
  });

  it("a background window holds its snapshot and restates it on focus", () => {
    const app = renderApp();
    expect(sent()).toEqual([OFF]);

    // The tab opens while another window has focus: nothing is sent, since the
    // menu is app-wide and belongs to the focused window.
    focused = false;
    act(() => app.result.current.ensureTaskChats(TASK, CHATS));
    expect(sent()).toEqual([OFF]);

    // Gaining focus sends this window's current snapshot.
    focused = true;
    act(() => {
      window.dispatchEvent(new Event("focus"));
    });
    expect(sent()).toEqual([OFF, CHAT]);

    // Focus again restates it even though nothing changed (another window may
    // have replaced it in between).
    act(() => {
      window.dispatchEvent(new Event("focus"));
    });
    expect(sent()).toEqual([OFF, CHAT, CHAT]);
  });
});
