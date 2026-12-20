/**
 * The one way this app persists a UI preference.
 *
 * Item 3's criterion is that sidebar width, open tabs and (later) pane
 * sizes all use the same mechanism rather than three hand-rolled
 * `try { localStorage } catch {}` blocks that each decide differently what
 * to do on a parse failure. Every caller gets the same three guarantees:
 *
 * - Reads never throw. Storage being unavailable (private browsing,
 *   disabled, quota), holding malformed JSON, or holding well-formed JSON
 *   of the wrong shape all produce the fallback. A layout preference must
 *   never be able to take down the app.
 * - Writes are best-effort. A failed write leaves the value applying for
 *   the rest of the session.
 * - Shapes are validated on read, not trusted. A stale build's payload is
 *   the normal case after a deploy, not an exotic one.
 *
 * Keys are namespaced `smind:` -- the daemon serves the UI from whatever
 * origin the user reached it on, which may be shared with something else.
 */

/** Every key this app persists under. One list, so a key collision is visible. */
export const STORAGE_KEYS = {
  sidebarWidth: "smind:sidebar-width",
  theme: "smind:theme",
  shortcutOverrides: "smind:shortcut-overrides",
  taskTabs: "smind:task-tabs",
  /** Per task, whether its PR tab was auto-opened or closed by the user (G9); see lib/pr-tab-state.ts. */
  prTabState: "smind:pr-tab-state",
  sidePaneWidth: "smind:side-pane-width",
  pinnedTasks: "smind:pinned-tasks",
  unreadTasks: "smind:unread-tasks",
  sidebarGroupMode: "smind:sidebar-group-mode",
  /** Whether the sidebar lists only tasks an automation started. */
  sidebarAutomationFilter: "smind:sidebar-automation-filter",
  /** The sidebar's "Only workspaces added here" filter (issue 1142); see lib/sidebar-preferences.ts. */
  sidebarHideOtherClients: "smind:sidebar-hide-other-clients",
  /** Whether the task header offers the "Set budget" chip (Settings > General > Features); off by default. */
  taskBudgets: "smind:task-budgets",
  collapsedTasks: "smind.sidebar.collapsedTasks",
  /** Collapsed workspace/space/Pinned/status-group ids (sidebar-polish S8); see lib/sidebar-preferences.ts. */
  collapsedSidebarNodes: "smind:sidebar-collapsed-nodes",
  notificationSound: "smind:notification-sound",
  /** Plan-usage display preferences (ADR-0028); see lib/account-usage/preferences.ts. */
  usage: "smind:usage-preferences",
  /** The editor the header's open-in-editor pill opens with (an `editors_list` id). */
  preferredEditor: "smind:preferred-editor",
  /** Per connection, the daemon/app version pair whose "daemon is older" notice was dismissed; see lib/daemon-version.ts. */
  dismissedDaemonNotices: "smind:dismissed-daemon-notices",
  /** Interface mode (ADR-0049): the bare string "office", anything else reads as coding; see lib/interface-mode.ts. */
  interfaceMode: "smind:interface-mode",
  /** Per workspace, the starting ratio of a new split per direction (D3); see lib/split-ratios.ts. */
  splitRatios: "smind:split-ratios",
  /** The right-side Files/Changes panel (issue 1222 B): open, width and active tab, one entry per window label; see lib/right-panel.ts. */
  rightPanel: "smind:right-panel",
  /** Ambient quota notices the person dismissed (ADR-0059 F); see lib/quota-notice-store.ts. */
  dismissedQuotaNotices: "smind:dismissed-quota-notices",
  /** This browser's random id, naming its stored view on a direct connection (#1143); see lib/client-view.ts. */
  clientId: "smind:client-id",
  /** Unsaved client view kept in sessionStorage across a quick reload so stale daemon state cannot clobber it (#1565); see lib/client-view.ts. */
  pendingClientView: "smind:pending-client-view",
  /** The host a new sub-task runs on by default: a connected host's id, "" for this host (issue 1142); see hooks/use-host-targets.ts. */
  newTaskHost: "smind:new-task-host",
  /** Per daemon and provider, the model ids the picker shows first (issue 1130); see lib/model-shortlist.ts. Display only. */
  modelShortlist: "smind:model-shortlist",
} as const;

/**
 * Reads and validates a JSON value, falling back on anything unexpected.
 *
 * `validate` is a type guard, not a schema: it should check the parts the
 * caller actually reads. Returning the *parsed* value (rather than a
 * merge with the fallback) keeps "what got stored" and "what got read"
 * the same thing, which is what makes a round-trip test meaningful.
 */
export function readStored<T>(key: string, fallback: T, validate: (value: unknown) => value is T): T {
  if (typeof window === "undefined") return fallback;
  try {
    const raw = window.localStorage.getItem(key);
    if (raw === null) return fallback;
    const parsed: unknown = JSON.parse(raw);
    return validate(parsed) ? parsed : fallback;
  } catch {
    return fallback;
  }
}

/** Writes a JSON value. Pass `undefined` to remove the key. */
export function writeStored(key: string, value: unknown): void {
  if (typeof window === "undefined") return;
  try {
    if (value === undefined) window.localStorage.removeItem(key);
    else window.localStorage.setItem(key, JSON.stringify(value));
  } catch {
    // Best-effort only -- see this file's doc comment.
  }
}
