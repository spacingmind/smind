import type { TabKind } from "@/components/tab-registry";
import { collectAllPanes, type TaskLayout } from "@/lib/split-tree";

/**
 * The native app-menu items whose enabled flag follows the open task (issue 1059).
 * The ids are the Rust menu item ids, not action names. Anything else
 * (Quit, Hide, zoom, …) is not in this snapshot, so the page cannot disable it.
 */
export const APP_MENU_STATE_IDS = ["file-new-tab", "file-close-tab", "view-find"] as const;

export type AppMenuStateId = (typeof APP_MENU_STATE_IDS)[number];

export interface AppMenuStateItem {
  id: AppMenuStateId;
  enabled: boolean;
}

/** Panes whose active tab mounts a Find bar (chat, the file editor, the terminal). */
const FINDABLE: ReadonlySet<TabKind> = new Set(["chat", "file", "terminal"]);

/**
 * The enable/disable snapshot for the native app menu, from the open task's
 * layout. No pane: every item off. New Tab needs a focused pane. Close Tab
 * needs that pane's active tab to be closable. Find needs any visible pane
 * whose active tab is a chat, a file or a terminal.
 */
export function appMenuState(layout: TaskLayout | null | undefined): AppMenuStateItem[] {
  const panes = layout ? collectAllPanes(layout.root) : [];
  const focused = panes.find((pane) => pane.id === layout?.focusedPaneId) ?? null;
  const active = focused?.tabs.find((tab) => tab.key === focused.activeKey) ?? null;
  const findable = panes.some((pane) => {
    const tab = pane.tabs.find((entry) => entry.key === pane.activeKey);
    return tab != null && FINDABLE.has(tab.kind);
  });
  return [
    { id: "file-new-tab", enabled: focused != null },
    { id: "file-close-tab", enabled: active?.closable === true },
    { id: "view-find", enabled: findable },
  ];
}

/** Stable key for "send only when the snapshot changed". */
export function appMenuStateKey(items: readonly AppMenuStateItem[]): string {
  return items.map((item) => `${item.id}:${item.enabled ? 1 : 0}`).join(",");
}

/**
 * Whether to send `snapshot`. Unfocused windows do not send: the menu is
 * app-wide and only the focused window's state applies. A focused window
 * sends when the key differs from the last one it sent, or when `force` is
 * set (the window just gained focus and must restate its snapshot).
 */
export function appMenuSendDecision(
  lastSentKey: string | null,
  snapshot: readonly AppMenuStateItem[],
  opts: { focused: boolean; force: boolean },
): { key: string; send: boolean } {
  const key = appMenuStateKey(snapshot);
  if (!opts.focused) return { key: lastSentKey ?? "", send: false };
  if (!opts.force && lastSentKey === key) return { key, send: false };
  return { key, send: true };
}
