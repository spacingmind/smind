import { useCallback, useRef, useState } from "react";

import { chatTab, chatTabKey, isLegacyTaskTab, PANEL_TAB_KINDS, type TabEntry, type TabKind } from "@/components/tab-registry";
import { prTabTaskId, writePRTabState } from "@/lib/pr-tab-state";
import { readStored, STORAGE_KEYS, writeStored } from "@/lib/storage";
import type { Chat } from "@/lib/types";
import {
  canDismissPaneInLayout,
  closePaneInLayout,
  collectAllPanes,
  collectAllTabs,
  DEFAULT_PANE_ID,
  detachTabFromTree,
  findGroupById,
  findPaneById,
  findPaneContainingTab,
  focusPaneInLayout,
  focusTabInLayout,
  MAX_TREE_DEPTH,
  moveTabToPaneInLayout,
  reorderTabInLayout,
  normalizeLayout,
  resizeSplitInLayout,
  splitPaneEmptyInLayout,
  splitPaneInLayout,
  updatePaneInTree,
  type SplitRatios,
  type TaskLayout,
} from "@/lib/split-tree";

/** Any live pane id in a task's split tree -- widened from the old 2-value union now that a task can have an arbitrary number of panes. */
export type PaneId = string;

/**
 * Where an opened-or-moved tab is allowed to land. `prefer` is the
 * implicit-open case (`audit-workbench.md` §1): use an existing non-default
 * pane if one exists, else the default pane -- but never move a tab
 * already placed somewhere. `{ pane }` (Item 9) names an exact, already-
 * existing pane id -- a discriminated object rather than a 4th bare string
 * literal so it can never collide with the 3 sentinel meanings above, even
 * though today's generated pane ids (`pane-N`/`group-N`) couldn't actually
 * produce the string `"side"` or `"primary"` anyway.
 */
export type TabPlacement = "primary" | "side" | "prefer" | { pane: string };

/** The four directions a movable tab's strip entry can be split in (Item 3/7). */
export type SplitDirection = "left" | "right" | "up" | "down";

/** Kinds "Split" and cross-pane moves apply to -- Chat and Files stay pinned to the default pane (the plan's Item 6 explicitly excludes them). */
const MOVABLE_KINDS: readonly TabKind[] = ["file", "diff", "terminal"];

export function isMovableKind(kind: TabKind): boolean {
  return (MOVABLE_KINDS as readonly string[]).includes(kind);
}

/** Closing a task's PR tab opts the task out of auto-opening it again (G9). Idempotent, so safe inside a state updater. */
function recordClosedTabs(keys: readonly string[]): void {
  for (const key of keys) {
    const taskId = prTabTaskId(key);
    if (taskId !== null) writePRTabState(taskId, "opted-out");
  }
}

/** D3: where the hook reads a workspace's remembered starting ratio and reports a ratio a person just set (the hook knows tasks, not workspaces). */
export interface UseTaskTabsOptions {
  splitRatios?: {
    forTask(taskId: number): SplitRatios | undefined;
    remember(taskId: number, direction: "horizontal" | "vertical", firstFraction: number): void;
  };
}

/** Maps smind's own up/down `SplitDirection` naming to the tree's top/bottom vocabulary (`splitPaneInLayout`'s `position`). */
const SPLIT_DIRECTION_TO_POSITION: Record<SplitDirection, "left" | "right" | "top" | "bottom"> = {
  left: "left",
  right: "right",
  up: "top",
  down: "bottom",
};

/**
 * First visit seeds just the task's default chat -- Files/Diff/Terminal
 * are one "+" click or command-palette entry away (both read
 * defaultTabsForTask/BASE_TAB_KINDS directly) rather than pre-opened
 * clutter. Afterwards the strip is the user's -- a persisted empty default
 * pane (every seeded tab closed) rehydrates as empty, not re-seeded, which
 * is why ensureTaskChats keys off the map rather than off pane emptiness.
 */
/** A layout with one empty default pane -- the fallback for opening a tab (a file, say) before ensureTaskChats has had a chance to seed the task's real default-chat tab (see openTab's own doc comment). */
function emptyLayout(): TaskLayout {
  return { root: { kind: "pane", pane: { id: DEFAULT_PANE_ID, tabs: [], activeKey: null } }, focusedPaneId: DEFAULT_PANE_ID };
}

function seedState(taskId: number, defaultChat: Pick<Chat, "ID" | "Title">): TaskLayout {
  const tab = chatTab(taskId, defaultChat);
  return {
    root: { kind: "pane", pane: { id: DEFAULT_PANE_ID, tabs: [tab], activeKey: tab.key } },
    focusedPaneId: DEFAULT_PANE_ID,
  };
}

/**
 * Replaces every legacy `kind: "task"` tab in layout (ADR-0016's migration,
 * plan's P3 AC1: "an old `${taskId}:task` tab maps to the default chat's
 * tab") with a chat tab for defaultChat, preserving the tab's position and
 * whether it was the active tab in its pane. A no-op layout (nothing
 * legacy left) returns the same object identity so callers can skip the
 * write when nothing changed.
 */
function migrateLegacyTaskTabs(layout: TaskLayout, taskId: number, defaultChat: Pick<Chat, "ID" | "Title">): TaskLayout {
  let changed = false;
  let root = layout.root;
  const migrated = chatTab(taskId, defaultChat);
  for (const pane of collectAllPanes(layout.root)) {
    const legacyKey = pane.tabs.find((t) => isLegacyTaskTab(t))?.key;
    if (!legacyKey) continue;
    changed = true;
    root = updatePaneInTree(root, {
      paneId: pane.id,
      updater: (p) => ({
        ...p,
        tabs: p.tabs.map((t) => (t.key === legacyKey ? migrated : t)),
        activeKey: p.activeKey === legacyKey ? migrated.key : p.activeKey,
      }),
    });
  }
  return changed ? { ...layout, root } : layout;
}

// Mints ids for newly-created split/group nodes. Doesn't need to survive
// reload -- ids are only minted on new splits, never regenerated for
// existing panes read back from storage.
let nextNodeId = 0;
function createNodeId(prefix: "pane" | "group"): string {
  nextNodeId += 1;
  return `${prefix}-${nextNodeId}`;
}

// --- Persistence (Item 3: "today every open file tab is lost"; the
// pane-split-tree plan extends the same mechanism to an arbitrary tree of
// panes instead of a fixed primary/side pair) --------------------------
//
// The map is JSON-object-keyed by task id (JSON has no numeric object
// keys) and round-tripped through `lib/storage.ts`, so a reload restores
// every task's open tabs, which pane each is in, and which was active in
// each -- not just what the sidebar shows.

/**
 * Tasks kept in storage at once. Eviction is oldest-inserted-first, not a
 * true LRU (that would need every read to reorder, not only every write) --
 * an approximation good enough for "don't grow without bound" without the
 * bookkeeping a precise one would need.
 */
const MAX_PERSISTED_TASKS = 50;

/** Drops the Files/Diff/file tabs an older build persisted: the right-side panel replaced them (issue 1222 B). Same identity when there is none. */
function dropPanelTabs(layout: TaskLayout): TaskLayout {
  let root = layout.root;
  let changed = false;
  for (const pane of collectAllPanes(layout.root)) {
    if (!pane.tabs.some((t) => PANEL_TAB_KINDS.has(t.kind))) continue;
    changed = true;
    root = updatePaneInTree(root, {
      paneId: pane.id,
      updater: (p) => {
        const tabs = p.tabs.filter((t) => !PANEL_TAB_KINDS.has(t.kind));
        return { ...p, tabs, activeKey: tabs.some((t) => t.key === p.activeKey) ? p.activeKey : (tabs[0]?.key ?? null) };
      },
    });
  }
  return changed ? { ...layout, root } : layout;
}

/**
 * Keeps the first occurrence of each tab key across the whole tree (a pane's own list is already de-duplicated by
 * normalizeLayout): a layout restored from storage or from the daemon (#1143) never shows one tab twice. Same identity
 * when nothing repeats.
 */
function dedupeTabsAcrossPanes(layout: TaskLayout): TaskLayout {
  const seen = new Set<string>();
  let root = layout.root;
  let changed = false;
  for (const pane of collectAllPanes(layout.root)) {
    const keep = pane.tabs.filter((t) => !seen.has(t.key));
    for (const t of keep) seen.add(t.key);
    if (keep.length === pane.tabs.length) continue;
    changed = true;
    root = updatePaneInTree(root, {
      paneId: pane.id,
      updater: (p) => ({ ...p, tabs: keep, activeKey: keep.some((t) => t.key === p.activeKey) ? p.activeKey : (keep[0]?.key ?? null) }),
    });
  }
  return changed ? { ...layout, root } : layout;
}

/**
 * One task's stored layout made safe to show: normalized, without the panel tabs an older build kept, without a tab
 * repeated across panes, or null when a tab claims another task (a stale or hand-edited blob: the task reseeds on its
 * next visit). Used for the local copy and for the copy the daemon keeps per client (#1143).
 */
export function restoreLayout(taskId: number, raw: unknown): TaskLayout | null {
  const layout = dedupeTabsAcrossPanes(dropPanelTabs(normalizeLayout(raw)));
  if (collectAllTabs(layout.root).some((t) => t.taskId !== taskId)) return null;
  return layout;
}

function readPersisted(): Map<number, TaskLayout> {
  const raw = readStored(
    STORAGE_KEYS.taskTabs,
    {},
    (v): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v),
  );
  const map = new Map<number, TaskLayout>();
  for (const [key, value] of Object.entries(raw)) {
    const taskId = Number(key);
    if (!Number.isFinite(taskId)) continue;
    // Same cross-task-leakage guard as before the tree: a hand-edited or
    // stale-build blob whose tabs claim a different taskId than the map
    // key degrades this one task to reseed-on-next-visit.
    const layout = restoreLayout(taskId, value);
    if (layout) map.set(taskId, layout);
  }
  return map;
}

function writePersisted(map: Map<number, TaskLayout>): void {
  const obj: Record<string, TaskLayout> = {};
  for (const [taskId, layout] of map) obj[String(taskId)] = layout;
  writeStored(STORAGE_KEYS.taskTabs, obj);
}

/** Drops the oldest-inserted entries once the map exceeds the cap. */
function evictOverflow(map: Map<number, TaskLayout>): Map<number, TaskLayout> {
  if (map.size <= MAX_PERSISTED_TASKS) return map;
  const next = new Map(map);
  const overflow = next.size - MAX_PERSISTED_TASKS;
  const oldest = [...next.keys()].slice(0, overflow);
  for (const taskId of oldest) next.delete(taskId);
  return next;
}

/**
 * Per-task tab state for App.tsx's registry-driven tab strip (ADR 0004)
 * plus an arbitrary split tree of panes (pane-split-tree plan): a Map
 * keyed by task id, persisted to `localStorage` (Item 3). Every setter is
 * an updater over the previous Map and returns `prev` unchanged when the
 * requested change is already in effect, so redundant calls don't cause
 * extra renders or extra writes.
 *
 * Moving a tab between panes is a plain data move -- remove the entry
 * from one pane's array, append it to the other's -- not a remount
 * dance. The pane component underneath (TerminalPane, FileEditorPane,
 * ...) *does* fully unmount from one `<Tabs>` root and mount fresh in
 * the other, since each pane is a separate Radix Tabs tree; that is
 * exactly the same "switching tabs unmounts inactive content" contract
 * every pane already tolerates (ADR 0004), and every pane's own
 * detach-not-stop mount effect (attach-if-exists, else create) already
 * makes that safe -- see `terminal-pane.tsx`'s `terminal.list` ->
 * `attach`-or-`create` logic, which is what actually satisfies "moving a
 * tab must not stop a run or close a terminal session", not anything
 * this hook does.
 */
export function useTaskTabs(options: UseTaskTabsOptions = {}) {
  // Read through a ref so the callbacks below stay referentially stable whatever the caller passes.
  const optionsRef = useRef(options);
  optionsRef.current = options;
  const [tabsByTask, setTabsByTaskState] = useState<Map<number, TaskLayout>>(() => readPersisted());

  const setTabsByTask = useCallback(
    (updater: (prev: Map<number, TaskLayout>) => Map<number, TaskLayout>): void => {
      setTabsByTaskState((prev) => {
        const updated = updater(prev);
        if (updated === prev) return prev;
        const next = evictOverflow(updated);
        writePersisted(next);
        return next;
      });
    },
    [],
  );

/**
   * Seeds taskId's default tab set (its default chat) if it has no layout
   * yet, or migrates a persisted pre-ADR-0016 `${taskId}:task` tab to the
   * same default chat if it does -- a no-op for a task that already has a
   * layout with no legacy tab in it. `chats` is taskId's own chats
   * (`chat.list`, oldest -- the default chat -- first); callers only invoke
   * this once that list has actually loaded (App.tsx's useTaskChats), so
   * `chats[0]` is always defined here.
   */
  const ensureTaskChats = useCallback(
    (taskId: number, chats: readonly Pick<Chat, "ID" | "Title">[]): void => {
      const defaultChat = chats[0];
      if (!defaultChat) return;
      setTabsByTask((prev) => {
        const existing = prev.get(taskId);
        if (!existing) {
          const next = new Map(prev);
          next.set(taskId, seedState(taskId, defaultChat));
          return next;
        }
        const migrated = migrateLegacyTaskTabs(existing, taskId, defaultChat);
        if (migrated === existing) return prev;
        const next = new Map(prev);
        next.set(taskId, migrated);
        return next;
      });
    },
    [setTabsByTask],
  );

  /** Updates chatId's tab title wherever it's open (a no-op if it isn't) -- keeps a tab's label in sync with a chat.rename that happened elsewhere (another tab, another connection) once the chat.updated event carries the new title back. */
  const updateChatTabTitle = useCallback(
    (taskId: number, chatId: number, title: string): void => {
      const trimmed = title.trim();
      if (!trimmed) return;
      const key = chatTabKey(taskId, chatId);
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const pane = findPaneContainingTab(layout.root, key);
        if (!pane) return prev;
        const root = updatePaneInTree(layout.root, {
          paneId: pane.id,
          updater: (p) => ({ ...p, tabs: p.tabs.map((t) => (t.key === key ? { ...t, title: trimmed } : t)) }),
        });
        const next = new Map(prev);
        next.set(taskId, { ...layout, root });
        return next;
      });
    },
    [setTabsByTask],
  );

  /**
   * Opens entry in taskId's layout. If its key is already open (in any
   * pane), this only focuses/activates it there -- `placement` never
   * yanks a tab the user (or a previous call) already placed. For a
   * genuinely new tab, `placement` decides where: `"primary"` always
   * lands in the default pane; `"side"`/`"prefer"` land in an existing
   * non-default pane if one exists, else `"prefer"` falls back to the
   * default pane (never creates a split implicitly) while `"side"`
   * explicitly creates one. `background` adds the tab without activating it
   * or moving the focused pane (the PR tab's auto-open must not take focus
   * from the chat the user is in).
   */
  const openTab = useCallback(
    (taskId: number, entry: TabEntry, placement: TabPlacement = "primary", options?: { background?: boolean }): void => {
      setTabsByTask((prev) => {
        // The empty-layout fallback only applies when the task has *no*
        // entry at all (never selected, or selected before its chats
        // finished loading -- ensureTaskChats seeds the real default-chat
        // tab once they have). A task whose tabs were all closed has an
        // entry with an empty default pane, which rehydrates as empty --
        // reopening from the empty state must not resurrect a seed set
        // around the reopened tab.
        const layout = prev.get(taskId) ?? emptyLayout();

        if (findPaneContainingTab(layout.root, entry.key)) {
          const focused = focusTabInLayout({ layout, tabKey: entry.key });
          if (!focused) return prev;
          const next = new Map(prev);
          next.set(taskId, focused);
          return next;
        }

        let targetLayout = layout;
        let targetPaneId = DEFAULT_PANE_ID;

        if (typeof placement === "object") {
          targetPaneId = placement.pane;
        } else if (placement === "side" || placement === "prefer") {
          const existingOtherPane = collectAllPanes(layout.root).find((pane) => pane.id !== DEFAULT_PANE_ID);
          if (existingOtherPane) {
            targetPaneId = existingOtherPane.id;
          } else if (placement === "side") {
            const split = splitPaneEmptyInLayout({
              layout,
              targetPaneId: DEFAULT_PANE_ID,
              position: "right",
              createNodeId,
              maxTreeDepth: MAX_TREE_DEPTH,
              ratios: optionsRef.current.splitRatios?.forTask(taskId),
            });
            if (split) {
              targetLayout = split.layout;
              targetPaneId = split.paneId;
            }
          }
        }

        const nextRoot = updatePaneInTree(targetLayout.root, {
          paneId: targetPaneId,
          updater: (pane) => ({
            ...pane,
            tabs: [...pane.tabs, entry],
            activeKey: options?.background && pane.activeKey !== null ? pane.activeKey : entry.key,
          }),
        });
        const next = new Map(prev);
        next.set(taskId, { root: nextRoot, focusedPaneId: options?.background ? targetLayout.focusedPaneId : targetPaneId });
        return next;
      });
    },
    [setTabsByTask],
  );

  /**
   * Removes the tab with key from wherever it is, collapsing its pane
   * into a sibling once empty -- unless it's the tree's sole pane, which
   * is left in place with zero tabs.
   */
  const closeTab = useCallback(
    (taskId: number, key: string): void => {
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const pane = findPaneContainingTab(layout.root, key);
        if (!pane) return prev;
        recordClosedTabs([key]);
        const isSolePane = collectAllPanes(layout.root).length === 1;
        const { root } = detachTabFromTree(layout.root, {
          tabKey: key,
          preserveEmptyPaneId: isSolePane ? pane.id : null,
        });
        const focusedPaneId = findPaneById(root, layout.focusedPaneId)
          ? layout.focusedPaneId
          : (collectAllPanes(root)[0]?.id ?? null);
        const next = new Map(prev);
        next.set(taskId, { root, focusedPaneId });
        return next;
      });
    },
    [setTabsByTask],
  );

  /** Closes every one of `keys` in turn, recomputing the sole-pane/preserve-empty guard fresh before each -- the same rule `closeTab` applies to a single key. */
  function closeManyFromLayout(layout: TaskLayout, keys: readonly string[]): TaskLayout {
    recordClosedTabs(keys);
    let root = layout.root;
    for (const key of keys) {
      const pane = findPaneContainingTab(root, key);
      if (!pane) continue;
      const isSolePane = collectAllPanes(root).length === 1;
      root = detachTabFromTree(root, { tabKey: key, preserveEmptyPaneId: isSolePane ? pane.id : null }).root;
    }
    const focusedPaneId = findPaneById(root, layout.focusedPaneId)
      ? layout.focusedPaneId
      : (collectAllPanes(root)[0]?.id ?? null);
    return { root, focusedPaneId };
  }

  /** Closes every closable tab in key's pane except key itself -- the tab context menu's "Close others" (Item 6). */
  const closeOtherTabs = useCallback(
    (taskId: number, key: string): void => {
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const pane = findPaneContainingTab(layout.root, key);
        if (!pane) return prev;
        const targets = pane.tabs.filter((t) => t.key !== key && t.closable).map((t) => t.key);
        if (targets.length === 0) return prev;
        const next = new Map(prev);
        next.set(taskId, closeManyFromLayout(layout, targets));
        return next;
      });
    },
    [setTabsByTask],
  );

  /** Closes every closable tab to the left of key within its own pane -- "Close to the left". */
  const closeTabsToLeft = useCallback(
    (taskId: number, key: string): void => {
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const pane = findPaneContainingTab(layout.root, key);
        if (!pane) return prev;
        const index = pane.tabs.findIndex((t) => t.key === key);
        if (index <= 0) return prev;
        const targets = pane.tabs.slice(0, index).filter((t) => t.closable).map((t) => t.key);
        if (targets.length === 0) return prev;
        const next = new Map(prev);
        next.set(taskId, closeManyFromLayout(layout, targets));
        return next;
      });
    },
    [setTabsByTask],
  );

  /** Closes every closable tab to the right of key within its own pane -- "Close to the right". */
  const closeTabsToRight = useCallback(
    (taskId: number, key: string): void => {
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const pane = findPaneContainingTab(layout.root, key);
        if (!pane) return prev;
        const index = pane.tabs.findIndex((t) => t.key === key);
        if (index === -1) return prev;
        const targets = pane.tabs.slice(index + 1).filter((t) => t.closable).map((t) => t.key);
        if (targets.length === 0) return prev;
        const next = new Map(prev);
        next.set(taskId, closeManyFromLayout(layout, targets));
        return next;
      });
    },
    [setTabsByTask],
  );

  /** Overrides key's displayed title -- the tab context menu's "Rename" (terminal tabs only, App.tsx). A blank title is a no-op rather than clearing it to empty. */
  const renameTab = useCallback(
    (taskId: number, key: string, title: string): void => {
      const trimmed = title.trim();
      if (!trimmed) return;
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const pane = findPaneContainingTab(layout.root, key);
        if (!pane) return prev;
        const root = updatePaneInTree(layout.root, {
          paneId: pane.id,
          updater: (p) => ({ ...p, tabs: p.tabs.map((t) => (t.key === key ? { ...t, title: trimmed } : t)) }),
        });
        const next = new Map(prev);
        next.set(taskId, { ...layout, root });
        return next;
      });
    },
    [setTabsByTask],
  );

  /** Makes key the active tab of whichever pane it's open in (a no-op if it isn't open anywhere). */
  const activate = useCallback(
    (taskId: number, key: string): void => {
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const focused = focusTabInLayout({ layout, tabKey: key });
        if (!focused) return prev;
        const next = new Map(prev);
        next.set(taskId, focused);
        return next;
      });
    },
    [setTabsByTask],
  );

  /**
   * Explicitly relocates an already-open tab to `target` -- any live pane
   * id, not just the old primary/side pair. A no-op if the tab is already
   * there, or isn't open anywhere (nothing to move).
   */
  const moveTab = useCallback(
    (taskId: number, key: string, target: PaneId): void => {
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const moved = moveTabToPaneInLayout({ layout, tabKey: key, toPaneId: target });
        if (!moved) return prev;
        const next = new Map(prev);
        next.set(taskId, moved);
        return next;
      });
    },
    [setTabsByTask],
  );

  /** Moves a tab to another slot of its own pane (`toIndex` is the insertion slot in the current order). A no-op when nothing would change. */
  const reorderTab = useCallback(
    (taskId: number, key: string, paneId: PaneId, toIndex: number): void => {
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const reordered = reorderTabInLayout({ layout, paneId, tabKey: key, toIndex });
        if (!reordered) return prev;
        const next = new Map(prev);
        next.set(taskId, reordered);
        return next;
      });
    },
    [setTabsByTask],
  );

  /** Splits targetPaneId in `direction`, carrying `key`'s tab into the freshly created pane. A no-op past `MAX_TREE_DEPTH`, or if the tab/pane can't be found. */
  const splitTab = useCallback(
    (taskId: number, key: string, targetPaneId: string, direction: SplitDirection): void => {
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const result = splitPaneInLayout({
          layout,
          tabKey: key,
          targetPaneId,
          position: SPLIT_DIRECTION_TO_POSITION[direction],
          createNodeId,
          maxTreeDepth: MAX_TREE_DEPTH,
          ratios: optionsRef.current.splitRatios?.forTask(taskId),
        });
        if (!result) return prev; // depth cap hit, or tab/pane not found -- silent no-op, per the plan's Item 3 Acceptance Criteria
        const next = new Map(prev);
        next.set(taskId, result.layout);
        return next;
      });
    },
    [setTabsByTask],
  );

  /** Persists a resize handle drag's new sizes for the group with `groupId`. */
  const resizeGroup = useCallback(
    (taskId: number, groupId: string, sizes: number[]): void => {
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const resized = resizeSplitInLayout({ layout, groupId, sizes });
        // D3: a person's resize of a two-pane group is the workspace's next starting ratio for that direction. Idempotent, so safe inside a state updater.
        const group = findGroupById(resized.root, groupId);
        const first = group?.sizes[0];
        if (group && group.children.length === 2 && first !== undefined) optionsRef.current.splitRatios?.remember(taskId, group.direction, first);
        const next = new Map(prev);
        next.set(taskId, resized);
        return next;
      });
    },
    [setTabsByTask],
  );

  /** Moves keyboard/tab-action focus to paneId -- a no-op if it's already focused or doesn't exist. */
  const focusPane = useCallback(
    (taskId: number, paneId: string): void => {
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const focused = focusPaneInLayout({ layout, paneId });
        if (!focused) return prev;
        const next = new Map(prev);
        next.set(taskId, focused);
        return next;
      });
    },
    [setTabsByTask],
  );

  /** Removes paneId outright, tabs and all -- a no-op for the tree's last remaining pane (canDismissPaneInLayout). */
  const closePane = useCallback(
    (taskId: number, paneId: string): void => {
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout || !canDismissPaneInLayout(layout, paneId)) return prev;
        const closed = closePaneInLayout({ layout, paneId });
        if (!closed) return prev;
        recordClosedTabs((findPaneById(layout.root, paneId)?.tabs ?? []).map((t) => t.key));
        const next = new Map(prev);
        next.set(taskId, closed);
        return next;
      });
    },
    [setTabsByTask],
  );

  /** Splits targetPaneId in `direction` with a fresh, tab-less pane -- the keyboard/palette split action, which (unlike splitTab) has no particular tab to carry across. A no-op past `MAX_TREE_DEPTH`. */
  const splitPaneEmpty = useCallback(
    (taskId: number, targetPaneId: string, direction: SplitDirection): void => {
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const result = splitPaneEmptyInLayout({
          layout,
          targetPaneId,
          position: SPLIT_DIRECTION_TO_POSITION[direction],
          createNodeId,
          maxTreeDepth: MAX_TREE_DEPTH,
          ratios: optionsRef.current.splitRatios?.forTask(taskId),
        });
        if (!result) return prev;
        const next = new Map(prev);
        next.set(taskId, result.layout);
        return next;
      });
    },
    [setTabsByTask],
  );

  /**
   * Moves key's tab from fromPaneId into whichever pane follows it in tree
   * order (wrapping past the last back to the first) -- the keyboard
   * action's "next pane", not a specific direction. A no-op with only one
   * pane in the tree.
   */
  const moveTabToNextPane = useCallback(
    (taskId: number, key: string, fromPaneId: string): void => {
      setTabsByTask((prev) => {
        const layout = prev.get(taskId);
        if (!layout) return prev;
        const panes = collectAllPanes(layout.root);
        if (panes.length < 2) return prev;
        const fromIndex = panes.findIndex((pane) => pane.id === fromPaneId);
        if (fromIndex === -1) return prev;
        const toPaneId = panes[(fromIndex + 1) % panes.length]!.id;
        const moved = moveTabToPaneInLayout({ layout, tabKey: key, toPaneId });
        if (!moved) return prev;
        const next = new Map(prev);
        next.set(taskId, moved);
        return next;
      });
    },
    [setTabsByTask],
  );

  /**
   * Replaces the named tasks' layouts wholesale with ones restored from the daemon (#1143) -- a replace, never a merge,
   * so a reconnect cannot add a second copy of a tab already open. Other tasks are left alone; an unchanged layout
   * writes nothing.
   */
  const replaceLayouts = useCallback(
    (layouts: ReadonlyMap<number, TaskLayout>): void => {
      setTabsByTask((prev) => {
        let next: Map<number, TaskLayout> | null = null;
        for (const [taskId, layout] of layouts) {
          const existing = prev.get(taskId);
          if (existing && JSON.stringify(existing) === JSON.stringify(layout)) continue;
          next ??= new Map(prev);
          next.set(taskId, layout);
        }
        return next ?? prev;
      });
    },
    [setTabsByTask],
  );

  /** Forgets the named tasks' layouts (their workspace was deleted, #1143). */
  const dropTasks = useCallback(
    (taskIds: Iterable<number>): void => {
      setTabsByTask((prev) => {
        let next: Map<number, TaskLayout> | null = null;
        for (const taskId of taskIds) {
          if (!prev.has(taskId)) continue;
          next ??= new Map(prev);
          next.delete(taskId);
        }
        return next ?? prev;
      });
    },
    [setTabsByTask],
  );

  return {
    tabsByTask,
    replaceLayouts,
    dropTasks,
    ensureTaskChats,
    updateChatTabTitle,
    openTab,
    closeTab,
    activate,
    moveTab,
    reorderTab,
    splitTab,
    resizeGroup,
    focusPane,
    closePane,
    splitPaneEmpty,
    moveTabToNextPane,
    closeOtherTabs,
    closeTabsToLeft,
    closeTabsToRight,
    renameTab,
  };
}
