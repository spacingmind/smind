import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { baseTabForKind, chatTab, fileTab, pluginTab, pluginTabKey, terminalTab } from "@/components/tab-registry";
import { useTaskTabs } from "@/hooks/use-task-tabs";
import { readSplitRatios, rememberSplitRatio } from "@/lib/split-ratios";
import { collectAllPanes, DEFAULT_PANE_ID, findPaneById, findPaneContainingTab, type SplitNode } from "@/lib/split-tree";
import { STORAGE_KEYS } from "@/lib/storage";

afterEach(() => {
  window.localStorage.clear();
});

/** The id of a pane other than the default one, if any exists yet. */
function otherPaneId(root: SplitNode): string | undefined {
  return collectAllPanes(root).find((pane) => pane.id !== DEFAULT_PANE_ID)?.id;
}

/** Task 1's default (and, in these tests, only) chat -- what ensureTaskChats seeds its first tab from. */
const DEFAULT_CHATS = [{ ID: 1, Title: "Chat" }];

describe("useTaskTabs persistence", () => {
  it("restores a task's open tabs and active key across a fresh mount", () => {
    const first = renderHook(() => useTaskTabs());
    act(() => {
      first.result.current.ensureTaskChats(1, DEFAULT_CHATS);
      first.result.current.openTab(1, terminalTab(1, 2));
    });
    expect(findPaneById(first.result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)?.activeKey).toBe(
      "1:terminal:2",
    );

    // A fresh hook instance against the same localStorage, as a reload produces.
    const second = renderHook(() => useTaskTabs());
    const layout = second.result.current.tabsByTask.get(1);
    expect(layout).toBeDefined();
    const primary = findPaneById(layout!.root, DEFAULT_PANE_ID);
    expect(primary?.activeKey).toBe("1:terminal:2");
    expect(primary?.tabs.map((t) => t.key)).toEqual(["1:chat:1", "1:terminal:2"]);
    expect(collectAllPanes(layout!.root)).toHaveLength(1);
  });

  it("persists a close and an activate, not just an open", () => {
    const first = renderHook(() => useTaskTabs());
    act(() => {
      first.result.current.ensureTaskChats(1, DEFAULT_CHATS);
      first.result.current.openTab(1, baseTabForKind(1, "terminal"));
      first.result.current.openTab(1, terminalTab(1, 2));
      first.result.current.activate(1, "1:terminal");
      first.result.current.closeTab(1, "1:terminal:2");
    });

    const second = renderHook(() => useTaskTabs());
    const layout = second.result.current.tabsByTask.get(1)!;
    const primary = findPaneById(layout.root, DEFAULT_PANE_ID)!;
    expect(primary.tabs.map((t) => t.key)).toEqual(["1:chat:1", "1:terminal"]);
    expect(primary.activeKey).toBe("1:terminal");
  });

  it("drops the Files, Diff and file tabs an older build persisted: the right-side panel replaced them (#1222 B)", () => {
    window.localStorage.setItem(
      STORAGE_KEYS.taskTabs,
      JSON.stringify({
        "1": {
          root: {
            kind: "pane",
            pane: {
              id: DEFAULT_PANE_ID,
              tabs: [
                { kind: "chat", key: "1:chat:1", taskId: 1, title: "Chat", closable: true, chatId: 1 },
                { kind: "files", key: "1:files", taskId: 1, title: "Files", closable: true },
                { kind: "diff", key: "1:diff", taskId: 1, title: "Diff", closable: true },
                { kind: "file", key: "1:file:a.ts", taskId: 1, title: "a.ts", closable: true, path: "a.ts" },
                { kind: "terminal", key: "1:terminal", taskId: 1, title: "Terminal", closable: true },
              ],
              activeKey: "1:diff",
            },
          },
          focusedPaneId: DEFAULT_PANE_ID,
        },
      }),
    );

    const { result } = renderHook(() => useTaskTabs());
    const primary = findPaneById(result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)!;
    expect(primary.tabs.map((t) => t.key)).toEqual(["1:chat:1", "1:terminal"]);
    expect(primary.activeKey).toBe("1:chat:1");
  });

  it("keeps two tasks' persisted state independent", () => {
    const first = renderHook(() => useTaskTabs());
    act(() => {
      first.result.current.openTab(1, terminalTab(1, 2));
      first.result.current.openTab(2, terminalTab(2, 2));
    });

    const second = renderHook(() => useTaskTabs());
    expect(findPaneById(second.result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)?.activeKey).toBe(
      "1:terminal:2",
    );
    expect(findPaneById(second.result.current.tabsByTask.get(2)!.root, DEFAULT_PANE_ID)?.activeKey).toBe(
      "2:terminal:2",
    );
  });

  it("a plugin tab round-trips through the persisted layout", () => {
    const panel = { plugin: "acme", id: "usage", title: "Acme usage" };
    const first = renderHook(() => useTaskTabs());
    act(() => {
      first.result.current.openTab(1, pluginTab(1, panel));
    });

    const second = renderHook(() => useTaskTabs());
    const primary = findPaneById(second.result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)!;
    const restored = primary.tabs.find((t) => t.kind === "plugin")!;
    expect(restored).toBeDefined();
    expect(restored.key).toBe(pluginTabKey(1, "acme", "usage"));
    expect(restored.pluginId).toBe("acme");
    expect(restored.panelId).toBe("usage");
    expect(primary.activeKey).toBe(restored.key);
  });

  it("persists a moved-to-a-second-pane tab and its pane", () => {
    const first = renderHook(() => useTaskTabs());
    act(() => {
      first.result.current.ensureTaskChats(1, DEFAULT_CHATS);
      first.result.current.openTab(1, terminalTab(1, 2));
      first.result.current.splitTab(1, "1:terminal:2", DEFAULT_PANE_ID, "right");
    });
    const sidePaneId = otherPaneId(first.result.current.tabsByTask.get(1)!.root)!;

    const second = renderHook(() => useTaskTabs());
    const layout = second.result.current.tabsByTask.get(1)!;
    const primary = findPaneById(layout.root, DEFAULT_PANE_ID)!;
    const side = findPaneById(layout.root, sidePaneId)!;
    expect(primary.tabs.map((t) => t.key)).toEqual(["1:chat:1"]);
    expect(side.tabs.map((t) => t.key)).toEqual(["1:terminal:2"]);
    expect(side.activeKey).toBe("1:terminal:2");
  });

  it("ignores a persisted entry whose tab claims a different taskId than its map key", () => {
    window.localStorage.setItem(
      STORAGE_KEYS.taskTabs,
      JSON.stringify({
        "1": {
          root: {
            kind: "pane",
            pane: {
              id: DEFAULT_PANE_ID,
              tabs: [{ kind: "task", key: "2:task", taskId: 2, title: "Chat", closable: false }],
              activeKey: "2:task",
            },
          },
          focusedPaneId: DEFAULT_PANE_ID,
        },
      }),
    );

    const { result } = renderHook(() => useTaskTabs());
    expect(result.current.tabsByTask.has(1)).toBe(false);
  });

  it("a legacy pre-tree {primary, side} blob has no root key, so normalizeLayout reseeds it to an empty default layout rather than throwing or leaking the old shape", () => {
    window.localStorage.setItem(
      STORAGE_KEYS.taskTabs,
      JSON.stringify({
        "1": {
          primary: {
            tabs: [{ kind: "task", key: "1:task", taskId: 1, title: "Chat", closable: false }],
            activeKey: "1:task",
          },
          side: null,
        },
      }),
    );

    const { result } = renderHook(() => useTaskTabs());
    const layout = result.current.tabsByTask.get(1);
    expect(layout).toBeDefined();
    expect(collectAllPanes(layout!.root)).toHaveLength(1);
    const primary = findPaneById(layout!.root, DEFAULT_PANE_ID)!;
    expect(primary.tabs).toEqual([]);
    expect(primary.activeKey).toBeNull();
  });

  it("falls back to an empty map for malformed storage instead of throwing", () => {
    window.localStorage.setItem(STORAGE_KEYS.taskTabs, "{not json");
    const { result } = renderHook(() => useTaskTabs());
    expect(result.current.tabsByTask.size).toBe(0);
  });

  it("caps the number of persisted tasks rather than growing without bound", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      for (let taskId = 1; taskId <= 55; taskId++) {
        result.current.ensureTaskChats(taskId, [{ ID: taskId, Title: "Chat" }]);
      }
    });

    const stored = JSON.parse(window.localStorage.getItem(STORAGE_KEYS.taskTabs)!) as Record<
      string,
      unknown
    >;
    expect(Object.keys(stored).length).toBeLessThanOrEqual(50);
    // The most recently touched task survived the eviction.
    expect(stored["55"]).toBeDefined();
  });
});

describe("useTaskTabs panes", () => {
  it('openTab with placement "side" creates a second pane and leaves the default pane\'s active tab alone', () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.ensureTaskChats(1, DEFAULT_CHATS);
      result.current.openTab(1, baseTabForKind(1, "diff"));
      result.current.openTab(1, fileTab(1, "a.ts"), "side");
    });

    const layout = result.current.tabsByTask.get(1)!;
    const primary = findPaneById(layout.root, DEFAULT_PANE_ID)!;
    expect(primary.activeKey).toBe("1:diff");
    const sidePaneId = otherPaneId(layout.root)!;
    const side = findPaneById(layout.root, sidePaneId)!;
    expect(side.tabs.map((t) => t.key)).toEqual(["1:file:a.ts"]);
    expect(side.activeKey).toBe("1:file:a.ts");
  });

  it('openTab with placement "prefer" uses an existing second pane', () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.openTab(1, fileTab(1, "a.ts"), "side");
      result.current.openTab(1, fileTab(1, "b.ts"), "prefer");
    });

    const layout = result.current.tabsByTask.get(1)!;
    const primary = findPaneById(layout.root, DEFAULT_PANE_ID)!;
    expect(primary.tabs.some((t) => t.key === "1:file:b.ts")).toBe(false);
    const sidePaneId = otherPaneId(layout.root)!;
    const side = findPaneById(layout.root, sidePaneId)!;
    expect(side.tabs.map((t) => t.key)).toEqual(["1:file:a.ts", "1:file:b.ts"]);
  });

  it('openTab with placement "prefer" falls back to the default pane when there is no other pane', () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.openTab(1, fileTab(1, "a.ts"), "prefer");
    });

    const layout = result.current.tabsByTask.get(1)!;
    expect(collectAllPanes(layout.root)).toHaveLength(1);
    const primary = findPaneById(layout.root, DEFAULT_PANE_ID)!;
    expect(primary.tabs.some((t) => t.key === "1:file:a.ts")).toBe(true);
  });

  it('an implicit "prefer" open never yanks a tab already placed in the default pane', () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.openTab(1, fileTab(1, "a.ts"), "primary");
      result.current.openTab(1, fileTab(1, "z.ts"), "side"); // give the task a second pane
      result.current.openTab(1, fileTab(1, "a.ts"), "prefer");
    });

    const layout = result.current.tabsByTask.get(1)!;
    const primary = findPaneById(layout.root, DEFAULT_PANE_ID)!;
    const sidePaneId = otherPaneId(layout.root)!;
    const side = findPaneById(layout.root, sidePaneId)!;
    // a.ts stays in the default pane -- it was already placed there.
    expect(primary.tabs.some((t) => t.key === "1:file:a.ts")).toBe(true);
    expect(side.tabs.some((t) => t.key === "1:file:a.ts")).toBe(false);
    expect(primary.activeKey).toBe("1:file:a.ts");
  });

  it("moveTab relocates an open tab into an existing pane and activates it there", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.ensureTaskChats(1, DEFAULT_CHATS);
      result.current.openTab(1, baseTabForKind(1, "files"));
      result.current.openTab(1, baseTabForKind(1, "diff"));
      result.current.openTab(1, fileTab(1, "a.ts"), "side"); // creates the second pane
    });
    const sidePaneId = otherPaneId(result.current.tabsByTask.get(1)!.root)!;

    act(() => {
      result.current.moveTab(1, "1:diff", sidePaneId);
    });

    const layout = result.current.tabsByTask.get(1)!;
    const primary = findPaneById(layout.root, DEFAULT_PANE_ID)!;
    const side = findPaneById(layout.root, sidePaneId)!;
    expect(primary.tabs.map((t) => t.key)).toEqual(["1:chat:1", "1:files"]);
    expect(side.tabs.map((t) => t.key)).toEqual(["1:file:a.ts", "1:diff"]);
    expect(side.activeKey).toBe("1:diff");
  });

  it("moving the default pane's active tab activates its neighbor there", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.ensureTaskChats(1, DEFAULT_CHATS);
      result.current.openTab(1, baseTabForKind(1, "files"));
      result.current.openTab(1, baseTabForKind(1, "diff"));
      result.current.openTab(1, baseTabForKind(1, "terminal"));
      result.current.openTab(1, fileTab(1, "a.ts"), "side");
      result.current.activate(1, "1:diff");
    });
    const sidePaneId = otherPaneId(result.current.tabsByTask.get(1)!.root)!;

    act(() => {
      result.current.moveTab(1, "1:diff", sidePaneId);
    });

    const primary = findPaneById(result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)!;
    expect(primary.activeKey).toBe("1:terminal");
  });

  it("splitTab followed by moveTab back to the original pane is the inverse, and removes the now-empty created pane", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.ensureTaskChats(1, DEFAULT_CHATS);
      result.current.openTab(1, baseTabForKind(1, "diff"));
      result.current.splitTab(1, "1:diff", DEFAULT_PANE_ID, "right");
    });
    expect(collectAllPanes(result.current.tabsByTask.get(1)!.root)).toHaveLength(2);

    act(() => {
      result.current.moveTab(1, "1:diff", DEFAULT_PANE_ID);
    });

    const layout = result.current.tabsByTask.get(1)!;
    expect(collectAllPanes(layout.root)).toHaveLength(1);
    expect(findPaneById(layout.root, DEFAULT_PANE_ID)!.tabs.map((t) => t.key)).toContain("1:diff");
  });

  it("closing the last tab in a created second pane removes the pane", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.openTab(1, fileTab(1, "a.ts"), "side");
    });
    const sidePaneId = otherPaneId(result.current.tabsByTask.get(1)!.root)!;

    act(() => {
      result.current.closeTab(1, "1:file:a.ts");
    });

    const layout = result.current.tabsByTask.get(1)!;
    expect(collectAllPanes(layout.root)).toHaveLength(1);
    expect(findPaneById(layout.root, sidePaneId)).toBeNull();
  });

  it("closing one of several tabs in a second pane keeps the pane, active on a neighbor", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.openTab(1, fileTab(1, "a.ts"), "side");
      result.current.openTab(1, fileTab(1, "b.ts"), "side");
    });
    const sidePaneId = otherPaneId(result.current.tabsByTask.get(1)!.root)!;

    act(() => {
      result.current.closeTab(1, "1:file:b.ts");
    });

    const side = findPaneById(result.current.tabsByTask.get(1)!.root, sidePaneId)!;
    expect(side.tabs.map((t) => t.key)).toEqual(["1:file:a.ts"]);
    expect(side.activeKey).toBe("1:file:a.ts");
  });

  it("moveTab is a no-op for a tab that isn't open anywhere", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.ensureTaskChats(1, DEFAULT_CHATS);
      result.current.openTab(1, baseTabForKind(1, "diff"));
    });
    const before = result.current.tabsByTask.get(1);

    act(() => {
      result.current.moveTab(1, "1:file:ghost.ts", DEFAULT_PANE_ID);
    });
    expect(result.current.tabsByTask.get(1)).toBe(before);
  });

  it("moveTab is a no-op for a target pane that doesn't exist", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.ensureTaskChats(1, DEFAULT_CHATS);
      result.current.openTab(1, baseTabForKind(1, "diff"));
    });
    const before = result.current.tabsByTask.get(1);

    act(() => {
      result.current.moveTab(1, "1:diff", "no-such-pane");
    });
    expect(result.current.tabsByTask.get(1)).toBe(before);
  });

  it("activate finds the key in whichever pane holds it", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.openTab(1, fileTab(1, "a.ts"), "side");
      result.current.openTab(1, baseTabForKind(1, "files")); // switch the default pane away from Chat first
      result.current.activate(1, "1:file:a.ts");
    });

    const layout = result.current.tabsByTask.get(1)!;
    const sidePaneId = otherPaneId(layout.root)!;
    expect(findPaneById(layout.root, sidePaneId)?.activeKey).toBe("1:file:a.ts");
    // Activating a tab in the second pane doesn't touch the default pane's own active tab.
    expect(findPaneById(layout.root, DEFAULT_PANE_ID)?.activeKey).toBe("1:files");
  });

  it("splitTab creates a new pane in the requested direction and lands the tab there", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.ensureTaskChats(1, DEFAULT_CHATS);
      result.current.openTab(1, baseTabForKind(1, "diff"));
      result.current.splitTab(1, "1:diff", DEFAULT_PANE_ID, "down");
    });

    const layout = result.current.tabsByTask.get(1)!;
    expect(layout.root.kind).toBe("group");
    if (layout.root.kind !== "group") throw new Error("unreachable");
    expect(layout.root.group.direction).toBe("vertical");

    const sidePaneId = otherPaneId(layout.root)!;
    const side = findPaneById(layout.root, sidePaneId)!;
    expect(side.tabs.map((t) => t.key)).toEqual(["1:diff"]);
    expect(layout.focusedPaneId).toBe(sidePaneId);
    // The tab left the default pane.
    expect(findPaneById(layout.root, DEFAULT_PANE_ID)!.tabs.some((t) => t.key === "1:diff")).toBe(false);
  });

  it("splitTab in \"left\" creates a horizontal group with the new pane before the original (Item 7)", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.ensureTaskChats(1, DEFAULT_CHATS);
      result.current.openTab(1, baseTabForKind(1, "diff"));
      result.current.splitTab(1, "1:diff", DEFAULT_PANE_ID, "left");
    });

    const layout = result.current.tabsByTask.get(1)!;
    expect(layout.root.kind).toBe("group");
    if (layout.root.kind !== "group") throw new Error("unreachable");
    expect(layout.root.group.direction).toBe("horizontal");
    // "left" inserts the new pane before the target -- the default pane is
    // the second child, not the first.
    expect(layout.root.group.children[1]).toMatchObject({ kind: "pane", pane: { id: DEFAULT_PANE_ID } });

    const sidePaneId = otherPaneId(layout.root)!;
    const side = findPaneById(layout.root, sidePaneId)!;
    expect(side.tabs.map((t) => t.key)).toEqual(["1:diff"]);
    expect(layout.focusedPaneId).toBe(sidePaneId);
    expect(findPaneById(layout.root, DEFAULT_PANE_ID)!.tabs.some((t) => t.key === "1:diff")).toBe(false);
  });

  it("splitTab in \"up\" creates a vertical group with the new pane before the original (Item 7)", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.ensureTaskChats(1, DEFAULT_CHATS);
      result.current.openTab(1, baseTabForKind(1, "diff"));
      result.current.splitTab(1, "1:diff", DEFAULT_PANE_ID, "up");
    });

    const layout = result.current.tabsByTask.get(1)!;
    expect(layout.root.kind).toBe("group");
    if (layout.root.kind !== "group") throw new Error("unreachable");
    expect(layout.root.group.direction).toBe("vertical");
    expect(layout.root.group.children[1]).toMatchObject({ kind: "pane", pane: { id: DEFAULT_PANE_ID } });

    const sidePaneId = otherPaneId(layout.root)!;
    const side = findPaneById(layout.root, sidePaneId)!;
    expect(side.tabs.map((t) => t.key)).toEqual(["1:diff"]);
    expect(layout.focusedPaneId).toBe(sidePaneId);
    expect(findPaneById(layout.root, DEFAULT_PANE_ID)!.tabs.some((t) => t.key === "1:diff")).toBe(false);
  });

  it("splitTab is a silent no-op once it would exceed the tree's max depth", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.ensureTaskChats(1, DEFAULT_CHATS);
      result.current.openTab(1, baseTabForKind(1, "diff"));
    });

    // Alternating directions forces each split to nest a new group (a
    // same-direction split reuses the existing group instead), so depth
    // grows by exactly 1 per split: 1 (pane) -> 2 -> 3 -> 4 -> 5 (== MAX_TREE_DEPTH).
    let paneId = DEFAULT_PANE_ID;
    for (const direction of ["right", "down", "right", "down"] as const) {
      act(() => {
        result.current.splitTab(1, "1:diff", paneId, direction);
      });
      const layout = result.current.tabsByTask.get(1)!;
      paneId = findPaneContainingTab(layout.root, "1:diff")!.id;
    }

    const before = result.current.tabsByTask.get(1);
    act(() => {
      result.current.splitTab(1, "1:diff", paneId, "right");
    });
    expect(result.current.tabsByTask.get(1)).toBe(before);
  });

  it("creates a third pane via two splits, each with its own tabs", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.ensureTaskChats(1, DEFAULT_CHATS);
      result.current.openTab(1, baseTabForKind(1, "diff"));
      result.current.openTab(1, baseTabForKind(1, "terminal"));
      result.current.splitTab(1, "1:diff", DEFAULT_PANE_ID, "right");
    });
    const secondPaneId = otherPaneId(result.current.tabsByTask.get(1)!.root)!;

    act(() => {
      result.current.splitTab(1, "1:terminal", DEFAULT_PANE_ID, "down");
    });

    const layout = result.current.tabsByTask.get(1)!;
    const panes = collectAllPanes(layout.root);
    expect(panes).toHaveLength(3);

    const thirdPaneId = panes.map((p) => p.id).find((id) => id !== DEFAULT_PANE_ID && id !== secondPaneId)!;
    expect(findPaneById(layout.root, DEFAULT_PANE_ID)!.tabs.map((t) => t.key)).toEqual(["1:chat:1"]);
    expect(findPaneById(layout.root, secondPaneId)!.tabs.map((t) => t.key)).toEqual(["1:diff"]);
    expect(findPaneById(layout.root, thirdPaneId)!.tabs.map((t) => t.key)).toEqual(["1:terminal"]);
  });

  it("resizeGroup updates a group's sizes, and they hold across a remount", () => {
    const first = renderHook(() => useTaskTabs());
    act(() => {
      first.result.current.ensureTaskChats(1, DEFAULT_CHATS);
      first.result.current.openTab(1, baseTabForKind(1, "diff"));
      first.result.current.splitTab(1, "1:diff", DEFAULT_PANE_ID, "right");
    });
    const layoutAfterSplit = first.result.current.tabsByTask.get(1)!;
    expect(layoutAfterSplit.root.kind).toBe("group");
    if (layoutAfterSplit.root.kind !== "group") throw new Error("unreachable");
    const groupId = layoutAfterSplit.root.group.id;

    act(() => {
      first.result.current.resizeGroup(1, groupId, [0.3, 0.7]);
    });

    const resized = first.result.current.tabsByTask.get(1)!;
    if (resized.root.kind !== "group") throw new Error("unreachable");
    expect(resized.root.group.sizes[0]).toBeCloseTo(0.3);
    expect(resized.root.group.sizes[1]).toBeCloseTo(0.7);

    const second = renderHook(() => useTaskTabs());
    const reloaded = second.result.current.tabsByTask.get(1)!;
    if (reloaded.root.kind !== "group") throw new Error("unreachable");
    expect(reloaded.root.group.sizes[0]).toBeCloseTo(0.3);
    expect(reloaded.root.group.sizes[1]).toBeCloseTo(0.7);
  });
});

describe("focusPane", () => {
  it("moves focus to another pane and persists it", () => {
    const first = renderHook(() => useTaskTabs());
    act(() => {
      first.result.current.openTab(1, fileTab(1, "a.ts"));
      first.result.current.splitTab(1, "1:file:a.ts", DEFAULT_PANE_ID, "right");
    });
    const sidePaneId = otherPaneId(first.result.current.tabsByTask.get(1)!.root)!;
    // splitTab already focuses the freshly created pane -- refocus the
    // default one so this test actually exercises focusPane's own move.
    act(() => first.result.current.focusPane(1, DEFAULT_PANE_ID));
    expect(first.result.current.tabsByTask.get(1)!.focusedPaneId).toBe(DEFAULT_PANE_ID);

    act(() => first.result.current.focusPane(1, sidePaneId));
    expect(first.result.current.tabsByTask.get(1)!.focusedPaneId).toBe(sidePaneId);

    const second = renderHook(() => useTaskTabs());
    expect(second.result.current.tabsByTask.get(1)!.focusedPaneId).toBe(sidePaneId);
  });

  it("is a no-op for an unknown pane id", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => result.current.openTab(1, fileTab(1, "a.ts")));
    const before = result.current.tabsByTask.get(1);
    act(() => result.current.focusPane(1, "does-not-exist"));
    expect(result.current.tabsByTask.get(1)).toBe(before);
  });
});

describe("closePane", () => {
  it("removes a non-last pane and its tabs, refocusing a sibling", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.openTab(1, fileTab(1, "a.ts"));
      result.current.splitTab(1, "1:file:a.ts", DEFAULT_PANE_ID, "right");
    });
    const sidePaneId = otherPaneId(result.current.tabsByTask.get(1)!.root)!;

    act(() => result.current.closePane(1, sidePaneId));

    const layout = result.current.tabsByTask.get(1)!;
    expect(collectAllPanes(layout.root)).toHaveLength(1);
    expect(findPaneById(layout.root, sidePaneId)).toBeNull();
    expect(layout.focusedPaneId).toBe(DEFAULT_PANE_ID);
  });

  it("never removes the tree's last remaining pane", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => result.current.openTab(1, fileTab(1, "a.ts")));
    const before = result.current.tabsByTask.get(1);

    act(() => result.current.closePane(1, DEFAULT_PANE_ID));

    expect(result.current.tabsByTask.get(1)).toBe(before);
  });
});

describe("splitPaneEmpty", () => {
  it("creates a new, tab-less pane and focuses it, without touching the source pane's tabs", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.ensureTaskChats(1, DEFAULT_CHATS);
      result.current.openTab(1, fileTab(1, "a.ts"));
    });

    act(() => result.current.splitPaneEmpty(1, DEFAULT_PANE_ID, "right"));

    const layout = result.current.tabsByTask.get(1)!;
    const panes = collectAllPanes(layout.root);
    expect(panes).toHaveLength(2);
    const newPaneId = otherPaneId(layout.root)!;
    expect(findPaneById(layout.root, newPaneId)!.tabs).toEqual([]);
    expect(findPaneById(layout.root, DEFAULT_PANE_ID)!.tabs.map((t) => t.key)).toEqual([
      "1:chat:1",
      "1:file:a.ts",
    ]);
    expect(layout.focusedPaneId).toBe(newPaneId);
  });

  it("is a no-op past the max tree depth", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => result.current.openTab(1, fileTab(1, "a.ts")));
    // Alternating direction forces genuine nesting each time (a same-
    // direction split just adds a sibling to the same flat group instead),
    // so this reaches MAX_TREE_DEPTH's 5 levels in 4 splits.
    const directions: Array<"right" | "down"> = ["right", "down", "right", "down"];
    for (const direction of directions) {
      act(() => result.current.splitPaneEmpty(1, DEFAULT_PANE_ID, direction));
    }
    const depthBefore = collectAllPanes(result.current.tabsByTask.get(1)!.root).length;
    expect(depthBefore).toBe(5);
    const before = result.current.tabsByTask.get(1);

    act(() => result.current.splitPaneEmpty(1, DEFAULT_PANE_ID, "right"));

    expect(result.current.tabsByTask.get(1)).toBe(before);
    expect(collectAllPanes(result.current.tabsByTask.get(1)!.root)).toHaveLength(depthBefore);
  });
});

describe("moveTabToNextPane", () => {
  it("cycles a tab through 3 panes and wraps back to the first", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.openTab(1, fileTab(1, "a.ts"));
      result.current.splitTab(1, "1:file:a.ts", DEFAULT_PANE_ID, "right");
    });
    const layoutAfterSplit = result.current.tabsByTask.get(1)!;
    const secondPaneId = otherPaneId(layoutAfterSplit.root)!;
    act(() => result.current.splitPaneEmpty(1, secondPaneId, "right"));
    const thirdPaneId = collectAllPanes(result.current.tabsByTask.get(1)!.root)
      .map((p) => p.id)
      .find((id) => id !== DEFAULT_PANE_ID && id !== secondPaneId)!;

    // "1:file:a.ts" is in secondPaneId (splitTab carried it there).
    act(() => result.current.moveTabToNextPane(1, "1:file:a.ts", secondPaneId));
    let layout = result.current.tabsByTask.get(1)!;
    expect(findPaneContainingTab(layout.root, "1:file:a.ts")?.id).toBe(thirdPaneId);

    act(() => result.current.moveTabToNextPane(1, "1:file:a.ts", thirdPaneId));
    layout = result.current.tabsByTask.get(1)!;
    expect(findPaneContainingTab(layout.root, "1:file:a.ts")?.id).toBe(DEFAULT_PANE_ID);
  });

  it("is a no-op with only one pane", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => result.current.openTab(1, fileTab(1, "a.ts")));
    const before = result.current.tabsByTask.get(1);
    act(() => result.current.moveTabToNextPane(1, "1:file:a.ts", DEFAULT_PANE_ID));
    expect(result.current.tabsByTask.get(1)).toBe(before);
  });
});

describe("closeOtherTabs / closeTabsToLeft / closeTabsToRight", () => {
  function openThree(result: { current: ReturnType<typeof useTaskTabs> }) {
    result.current.ensureTaskChats(1, DEFAULT_CHATS);
    result.current.openTab(1, fileTab(1, "a.ts"));
    result.current.openTab(1, fileTab(1, "b.ts"));
    result.current.openTab(1, fileTab(1, "c.ts"));
    // Strip order: Chat, a.ts, b.ts, c.ts.
  }

  it("closeOtherTabs closes every closable tab but the given one", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => openThree(result));

    act(() => result.current.closeOtherTabs(1, "1:file:b.ts"));

    const primary = findPaneById(result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)!;
    expect(primary.tabs.map((t) => t.key)).toEqual(["1:file:b.ts"]);
    expect(primary.activeKey).toBe("1:file:b.ts");
  });

  it("closeTabsToLeft closes only what precedes the given tab", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => openThree(result));

    act(() => result.current.closeTabsToLeft(1, "1:file:c.ts"));

    const primary = findPaneById(result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)!;
    expect(primary.tabs.map((t) => t.key)).toEqual(["1:file:c.ts"]);
  });

  it("closeTabsToLeft is a no-op for the first tab in its pane", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => openThree(result));
    const before = result.current.tabsByTask.get(1);

    act(() => result.current.closeTabsToLeft(1, "1:chat:1"));

    expect(result.current.tabsByTask.get(1)).toBe(before);
  });

  it("closeTabsToRight closes only what follows the given tab", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => openThree(result));

    act(() => result.current.closeTabsToRight(1, "1:file:a.ts"));

    const primary = findPaneById(result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)!;
    expect(primary.tabs.map((t) => t.key)).toEqual(["1:chat:1", "1:file:a.ts"]);
  });

  it("closeTabsToRight is a no-op for the last tab in its pane", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => openThree(result));
    const before = result.current.tabsByTask.get(1);

    act(() => result.current.closeTabsToRight(1, "1:file:c.ts"));

    expect(result.current.tabsByTask.get(1)).toBe(before);
  });

  it("only ever touches the pane the given tab is in, leaving another pane's tabs alone", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => {
      result.current.ensureTaskChats(1, DEFAULT_CHATS);
      result.current.openTab(1, fileTab(1, "a.ts"));
      result.current.splitTab(1, "1:file:a.ts", DEFAULT_PANE_ID, "right");
    });
    const sidePaneId = otherPaneId(result.current.tabsByTask.get(1)!.root)!;
    act(() => result.current.openTab(1, baseTabForKind(1, "diff"), { pane: sidePaneId }));

    act(() => result.current.closeOtherTabs(1, "1:chat:1"));

    const layout = result.current.tabsByTask.get(1)!;
    expect(findPaneById(layout.root, DEFAULT_PANE_ID)!.tabs.map((t) => t.key)).toEqual(["1:chat:1"]);
    expect(findPaneById(layout.root, sidePaneId)!.tabs.map((t) => t.key)).toEqual([
      "1:file:a.ts",
      "1:diff",
    ]);
  });
});

describe("renameTab", () => {
  it("overrides a tab's displayed title", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => result.current.openTab(1, baseTabForKind(1, "terminal")));

    act(() => result.current.renameTab(1, "1:terminal", "build"));

    const primary = findPaneById(result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)!;
    expect(primary.tabs.find((t) => t.key === "1:terminal")?.title).toBe("build");
  });

  it("trims whitespace and ignores a blank title instead of clearing it", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => result.current.openTab(1, baseTabForKind(1, "terminal")));
    act(() => result.current.renameTab(1, "1:terminal", "  build  "));
    expect(
      findPaneById(result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)!.tabs.find(
        (t) => t.key === "1:terminal",
      )?.title,
    ).toBe("build");

    act(() => result.current.renameTab(1, "1:terminal", "   "));
    expect(
      findPaneById(result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)!.tabs.find(
        (t) => t.key === "1:terminal",
      )?.title,
    ).toBe("build");
  });

  it("persists the renamed title across a remount", () => {
    const first = renderHook(() => useTaskTabs());
    act(() => first.result.current.openTab(1, baseTabForKind(1, "terminal")));
    act(() => first.result.current.renameTab(1, "1:terminal", "build"));

    const second = renderHook(() => useTaskTabs());
    const primary = findPaneById(second.result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)!;
    expect(primary.tabs.find((t) => t.key === "1:terminal")?.title).toBe("build");
  });

  it("is a no-op for a tab that isn't open anywhere", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => result.current.openTab(1, fileTab(1, "a.ts")));
    const before = result.current.tabsByTask.get(1);

    act(() => result.current.renameTab(1, "1:terminal", "build"));

    expect(result.current.tabsByTask.get(1)).toBe(before);
  });
});

describe("ensureTaskChats", () => {
  it("seeds a task with no layout yet from its default (first) chat", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => result.current.ensureTaskChats(1, [{ ID: 7, Title: "Second brain" }]));

    const primary = findPaneById(result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)!;
    expect(primary.tabs).toEqual([chatTab(1, { ID: 7, Title: "Second brain" })]);
    expect(primary.activeKey).toBe("1:chat:7");
  });

  it("is a no-op for a task that already has a layout with no legacy tab in it", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => result.current.ensureTaskChats(1, DEFAULT_CHATS));
    const before = result.current.tabsByTask.get(1);

    act(() => result.current.ensureTaskChats(1, DEFAULT_CHATS));

    expect(result.current.tabsByTask.get(1)).toBe(before);
  });

  it("migrates a persisted pre-ADR-0016 `${taskId}:task` tab onto the default chat's tab (plan's P3 AC1)", () => {
    window.localStorage.setItem(
      STORAGE_KEYS.taskTabs,
      JSON.stringify({
        "1": {
          root: {
            kind: "pane",
            pane: {
              id: DEFAULT_PANE_ID,
              tabs: [
                { kind: "task", key: "1:task", taskId: 1, title: "Chat", closable: true },
                { kind: "terminal", key: "1:terminal", taskId: 1, title: "Terminal", closable: true },
              ],
              activeKey: "1:task",
            },
          },
          focusedPaneId: DEFAULT_PANE_ID,
        },
      }),
    );

    const { result } = renderHook(() => useTaskTabs());
    act(() => result.current.ensureTaskChats(1, DEFAULT_CHATS));

    const primary = findPaneById(result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)!;
    expect(primary.tabs.map((t) => t.key)).toEqual(["1:chat:1", "1:terminal"]);
    expect(primary.tabs[0]).toEqual(chatTab(1, DEFAULT_CHATS[0]!));
    expect(primary.activeKey).toBe("1:chat:1");
  });

  it("running it again after the migration is a no-op", () => {
    window.localStorage.setItem(
      STORAGE_KEYS.taskTabs,
      JSON.stringify({
        "1": {
          root: {
            kind: "pane",
            pane: {
              id: DEFAULT_PANE_ID,
              tabs: [{ kind: "task", key: "1:task", taskId: 1, title: "Chat", closable: true }],
              activeKey: "1:task",
            },
          },
          focusedPaneId: DEFAULT_PANE_ID,
        },
      }),
    );

    const { result } = renderHook(() => useTaskTabs());
    act(() => result.current.ensureTaskChats(1, DEFAULT_CHATS));
    const migrated = result.current.tabsByTask.get(1);

    act(() => result.current.ensureTaskChats(1, DEFAULT_CHATS));

    expect(result.current.tabsByTask.get(1)).toBe(migrated);
  });
});

describe("updateChatTabTitle", () => {
  it("updates an open chat tab's title", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => result.current.ensureTaskChats(1, DEFAULT_CHATS));

    act(() => result.current.updateChatTabTitle(1, 1, "Renamed"));

    const primary = findPaneById(result.current.tabsByTask.get(1)!.root, DEFAULT_PANE_ID)!;
    expect(primary.tabs.find((t) => t.key === "1:chat:1")?.title).toBe("Renamed");
  });

  it("is a no-op for a chat that isn't open anywhere", () => {
    const { result } = renderHook(() => useTaskTabs());
    act(() => result.current.ensureTaskChats(1, DEFAULT_CHATS));
    const before = result.current.tabsByTask.get(1);

    act(() => result.current.updateChatTabTitle(1, 999, "Renamed"));

    expect(result.current.tabsByTask.get(1)).toBe(before);
  });
});

describe("split ratios per workspace (D3)", () => {
  /** Two workspaces: tasks 1 and 2 in workspace 10, task 3 in workspace 20; the same wiring App.tsx uses. */
  const WORKSPACE_OF: Record<number, number> = { 1: 10, 2: 10, 3: 20 };
  const options = {
    splitRatios: {
      forTask: (taskId: number) => readSplitRatios(WORKSPACE_OF[taskId]!),
      remember: (taskId: number, direction: "horizontal" | "vertical", first: number) => rememberSplitRatio(WORKSPACE_OF[taskId]!, direction, first),
    },
  };
  const seed = (hook: ReturnType<typeof renderHook<ReturnType<typeof useTaskTabs>, unknown>>, taskId: number) => {
    act(() => {
      hook.result.current.ensureTaskChats(taskId, [{ ID: taskId, Title: "Chat" }]);
      hook.result.current.openTab(taskId, fileTab(taskId, "a.ts"));
    });
  };
  const splitRight = (hook: ReturnType<typeof renderHook<ReturnType<typeof useTaskTabs>, unknown>>, taskId: number) =>
    act(() => hook.result.current.splitTab(taskId, `${taskId}:file:a.ts`, DEFAULT_PANE_ID, "right"));
  const rootSizes = (hook: ReturnType<typeof renderHook<ReturnType<typeof useTaskTabs>, unknown>>, taskId: number): number[] => {
    const root = hook.result.current.tabsByTask.get(taskId)!.root;
    return root.kind === "group" ? root.group.sizes : [];
  };
  const rootGroupId = (hook: ReturnType<typeof renderHook<ReturnType<typeof useTaskTabs>, unknown>>, taskId: number): string => {
    const root = hook.result.current.tabsByTask.get(taskId)!.root;
    return root.kind === "group" ? root.group.id : "";
  };

  it("a person's resize in one task is the next split's starting ratio in the same workspace, and only there", () => {
    const hook = renderHook(() => useTaskTabs(options));
    seed(hook, 1);
    splitRight(hook, 1);
    expect(rootSizes(hook, 1)).toEqual([0.5, 0.5]); // nothing remembered yet
    act(() => hook.result.current.resizeGroup(1, rootGroupId(hook, 1), [0.7, 0.3]));
    expect(readSplitRatios(10)).toEqual({ horizontal: 0.7 });

    // another task of the same workspace starts at 70/30; a task of another workspace stays 50/50
    seed(hook, 2);
    splitRight(hook, 2);
    expect(rootSizes(hook, 2)[0]).toBeCloseTo(0.7);
    seed(hook, 3);
    splitRight(hook, 3);
    expect(rootSizes(hook, 3)).toEqual([0.5, 0.5]);
  });

  it("existing-task-layout-is-not-changed-by-a-remembered-ratio: task 1's own layout keeps what its person set", () => {
    const hook = renderHook(() => useTaskTabs(options));
    seed(hook, 1);
    splitRight(hook, 1);
    act(() => hook.result.current.resizeGroup(1, rootGroupId(hook, 1), [0.8, 0.2]));
    seed(hook, 2);
    act(() => hook.result.current.resizeGroup(1, rootGroupId(hook, 1), [0.6, 0.4])); // later change
    expect(rootSizes(hook, 1)[0]).toBeCloseTo(0.6);
    expect(readSplitRatios(10)).toEqual({ horizontal: 0.6 }); // the latest set value is the one remembered
    const reloaded = renderHook(() => useTaskTabs(options));
    expect((reloaded.result.current.tabsByTask.get(1)!.root as { kind: "group"; group: { sizes: number[] } }).group.sizes[0]).toBeCloseTo(0.6);
  });

  it("only-a-two-pane-resize-is-remembered: a three-pane group's handle does not write a ratio", () => {
    const hook = renderHook(() => useTaskTabs(options));
    seed(hook, 1);
    splitRight(hook, 1);
    const paneId = otherPaneId(hook.result.current.tabsByTask.get(1)!.root)!;
    act(() => hook.result.current.openTab(1, fileTab(1, "b.ts"), { pane: paneId }));
    act(() => hook.result.current.splitTab(1, "1:file:b.ts", paneId, "right")); // a third pane in the same group
    const root = hook.result.current.tabsByTask.get(1)!.root;
    expect(root.kind === "group" && root.group.children.length).toBe(3);
    act(() => hook.result.current.resizeGroup(1, rootGroupId(hook, 1), [0.5, 0.3, 0.2]));
    expect(readSplitRatios(10)).toBeUndefined();
  });

  it("a vertical group remembers its own direction and a palette split (an empty pane) uses it", () => {
    const hook = renderHook(() => useTaskTabs(options));
    seed(hook, 1);
    act(() => hook.result.current.splitTab(1, "1:file:a.ts", DEFAULT_PANE_ID, "down"));
    act(() => hook.result.current.resizeGroup(1, rootGroupId(hook, 1), [0.35, 0.65]));
    expect(readSplitRatios(10)).toEqual({ vertical: 0.35 });
    seed(hook, 2);
    act(() => hook.result.current.splitPaneEmpty(2, DEFAULT_PANE_ID, "down"));
    expect(rootSizes(hook, 2)[0]).toBeCloseTo(0.35);
    seed(hook, 3);
    act(() => hook.result.current.splitPaneEmpty(3, DEFAULT_PANE_ID, "right")); // horizontal: not remembered in this workspace
    expect(rootSizes(hook, 3)).toEqual([0.5, 0.5]);
  });

  it("without the option the hook behaves exactly as before (50/50, nothing written)", () => {
    const hook = renderHook(() => useTaskTabs());
    seed(hook, 1);
    splitRight(hook, 1);
    act(() => hook.result.current.resizeGroup(1, rootGroupId(hook, 1), [0.7, 0.3]));
    expect(window.localStorage.getItem("smind:split-ratios")).toBeNull();
    expect(rootSizes(hook, 1)[0]).toBeCloseTo(0.7);
  });
});
