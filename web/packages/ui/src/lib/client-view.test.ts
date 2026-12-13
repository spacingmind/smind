import { afterEach, describe, expect, it } from "vitest";

import { baseTabForKind, chatTab } from "@/components/tab-registry";
import { buildClientView, clientId, layoutsFromClientView, MAX_CLIENT_VIEW_TASKS, openTaskOfClientView } from "@/lib/client-view";
import type { TaskLayout } from "@/lib/split-tree";
import { STORAGE_KEYS } from "@/lib/storage";

function layout(taskId: number): TaskLayout {
  const tab = chatTab(taskId, { ID: taskId * 100, Title: "Chat" });
  return { root: { kind: "pane", pane: { id: "primary", tabs: [tab], activeKey: tab.key } }, focusedPaneId: "primary" };
}

afterEach(() => window.localStorage.clear());

describe("client view (#1143)", () => {
  it("keeps one random client id per browser", () => {
    const id = clientId();
    expect(id).toMatch(/^[A-Za-z0-9._:-]{1,64}$/);
    expect(clientId()).toBe(id);
    expect(window.localStorage.getItem(STORAGE_KEYS.clientId)).toBe(id);
  });

  it("stores at most MAX_CLIENT_VIEW_TASKS live tasks, the open one always among them", () => {
    const map = new Map<number, TaskLayout>();
    for (let id = 1; id <= MAX_CLIENT_VIEW_TASKS + 10; id++) map.set(id, layout(id));
    const live = new Set(map.keys());
    live.delete(MAX_CLIENT_VIEW_TASKS + 10);
    const view = buildClientView(map, { workspaceId: 7, taskId: 1 }, live);
    const ids = Object.keys(view.tasks).map(Number);
    expect(ids).toHaveLength(MAX_CLIENT_VIEW_TASKS);
    expect(ids).toContain(1);
    expect(ids).not.toContain(MAX_CLIENT_VIEW_TASKS + 10);
    expect(view).toMatchObject({ v: 1, workspaceId: 7, taskId: 1 });
    expect(buildClientView(map, { workspaceId: 7, taskId: 999 }, live)).toMatchObject({ workspaceId: null, taskId: null });
  });

  it("restores only live tasks, each tab once, and refuses a tab of another task", () => {
    const own = layout(1);
    const term = baseTabForKind(1, "terminal");
    const repeated = {
      root: {
        kind: "group",
        group: {
          id: "group-1",
          direction: "vertical",
          sizes: [0.5, 0.5],
          children: [
            { kind: "pane", pane: { id: "primary", tabs: [...(own.root.kind === "pane" ? own.root.pane.tabs : []), term], activeKey: term.key } },
            { kind: "pane", pane: { id: "pane-2", tabs: [term], activeKey: term.key } },
          ],
        },
      },
      focusedPaneId: "pane-2",
    };
    const view = { v: 1, workspaceId: 1, taskId: 3, tasks: { "1": repeated, "2": layout(99), "3": layout(3), "4": layout(4) } };
    const live = new Set([1, 2, 3]);
    const out = layoutsFromClientView(view, live);
    expect([...out.keys()].sort()).toEqual([1, 3]);
    const keys = JSON.stringify(out.get(1)).match(/"key":"1:terminal"/g);
    expect(keys).toHaveLength(1);
    expect(openTaskOfClientView(view, live)).toBe(3);
    expect(openTaskOfClientView(view, new Set([1]))).toBeNull();
    expect(layoutsFromClientView(null, live).size).toBe(0);
  });
});
