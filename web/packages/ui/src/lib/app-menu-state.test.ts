import { describe, expect, it } from "vitest";

import type { TabEntry, TabKind } from "@/components/tab-registry";
import {
  appMenuSendDecision,
  appMenuState,
  type AppMenuStateItem,
} from "@/lib/app-menu-state";
import type { SplitNode, SplitPane, TaskLayout } from "@/lib/split-tree";

function tab(kind: TabKind, closable = true): TabEntry {
  return { kind, key: `${kind}-tab`, taskId: 1, title: kind, closable };
}

function pane(id: string, entry: TabEntry | null): SplitPane {
  return {
    id,
    activeKey: entry?.key ?? null,
    tabs: entry ? [entry] : [],
  };
}

function layout(focusedId: string | null, panes: SplitPane[]): TaskLayout {
  const root: SplitNode =
    panes.length === 1
      ? { kind: "pane", pane: panes[0]! }
      : {
          kind: "group",
          group: {
            id: "g",
            direction: "horizontal",
            children: panes.map((item) => ({ kind: "pane" as const, pane: item })),
            sizes: panes.map(() => 1 / panes.length),
          },
        };
  return { root, focusedPaneId: focusedId };
}

function flags(items: AppMenuStateItem[]): Record<string, boolean> {
  return Object.fromEntries(items.map((item) => [item.id, item.enabled]));
}

describe("app menu state", () => {
  it("app_menu_state_snapshot", () => {
    const rows: [string, TaskLayout | null, Record<string, boolean>][] = [
      ["no task", null, { "file-new-tab": false, "file-close-tab": false, "view-find": false }],
      [
        "focused empty pane",
        layout("p", [pane("p", null)]),
        { "file-new-tab": true, "file-close-tab": false, "view-find": false },
      ],
      [
        "focused files tab",
        layout("p", [pane("p", tab("files"))]),
        { "file-new-tab": true, "file-close-tab": true, "view-find": false },
      ],
      [
        "focused chat",
        layout("p", [pane("p", tab("chat"))]),
        { "file-new-tab": true, "file-close-tab": true, "view-find": true },
      ],
      [
        "focused file editor",
        layout("p", [pane("p", tab("file"))]),
        { "file-new-tab": true, "file-close-tab": true, "view-find": true },
      ],
      [
        "focused terminal",
        layout("p", [pane("p", tab("terminal"))]),
        { "file-new-tab": true, "file-close-tab": true, "view-find": true },
      ],
      [
        "active tab is not closable",
        layout("p", [pane("p", tab("chat", false))]),
        { "file-new-tab": true, "file-close-tab": false, "view-find": true },
      ],
      [
        "findable pane is visible but not focused",
        layout("files", [pane("files", tab("files")), pane("term", tab("terminal"))]),
        { "file-new-tab": true, "file-close-tab": true, "view-find": true },
      ],
      [
        "no focused pane",
        layout(null, [pane("term", tab("terminal"))]),
        { "file-new-tab": false, "file-close-tab": false, "view-find": true },
      ],
    ];
    for (const [name, input, want] of rows) {
      expect(flags(appMenuState(input)), name).toEqual(want);
    }
  });

  it("app_menu_state_is_sent_on_change_only", () => {
    const off = appMenuState(null);
    const on = appMenuState(layout("p", [pane("p", tab("chat"))]));

    const first = appMenuSendDecision(null, off, { focused: true, force: false });
    expect(first.send).toBe(true);

    const again = appMenuSendDecision(first.key, off, { focused: true, force: false });
    expect(again.send).toBe(false);
    expect(again.key).toBe(first.key);

    const changed = appMenuSendDecision(first.key, on, { focused: true, force: false });
    expect(changed.send).toBe(true);
    expect(changed.key).not.toBe(first.key);

    const sameAgain = appMenuSendDecision(changed.key, on, { focused: true, force: false });
    expect(sameAgain.send).toBe(false);

    // Gaining focus restates the snapshot even when the key matches.
    const restated = appMenuSendDecision(changed.key, on, { focused: true, force: true });
    expect(restated.send).toBe(true);

    // A background window does not send, and does not advance the last-sent key.
    const hidden = appMenuSendDecision(first.key, on, { focused: false, force: false });
    expect(hidden.send).toBe(false);
    expect(hidden.key).toBe(first.key);
    const hiddenForce = appMenuSendDecision(first.key, on, { focused: false, force: true });
    expect(hiddenForce.send).toBe(false);
  });
});
