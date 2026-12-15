import { restoreLayout } from "@/hooks/use-task-tabs";
import { windowKey } from "@/lib/right-panel";
import type { TaskLayout } from "@/lib/split-tree";
import { STORAGE_KEYS } from "@/lib/storage";

/**
 * The view the daemon keeps for this client (#1143): the open workspace and task, and each task's tabs, panes, focused
 * pane and split sizes. `client.view.set` stores it, `client.view.get` hands it back on reconnect. The daemon keys it
 * by the connection (a relay device's verified id) or, on a direct connection, by `clientId()`, plus the window label,
 * and returns it with deleted tasks and workspaces already removed.
 */
export interface ClientView {
  v: 1;
  workspaceId: number | null;
  taskId: number | null;
  tasks: Record<string, TaskLayout>;
}

export interface ClientViewGetResult {
  view: ClientView | null;
  updatedAt?: string;
}

/** Tasks one stored view names at most: the most recently opened, the open task always among them. The daemon refuses more than 50. */
export const MAX_CLIENT_VIEW_TASKS = 20;

const CLIENT_ID_RE = /^[A-Za-z0-9._:-]{1,64}$/;

function randomId(): string {
  const c = (globalThis as { crypto?: Crypto }).crypto;
  if (c && typeof c.randomUUID === "function") return c.randomUUID();
  const bytes = new Uint8Array(16);
  if (c && typeof c.getRandomValues === "function") c.getRandomValues(bytes);
  else for (let i = 0; i < bytes.length; i++) bytes[i] = Math.floor(Math.random() * 256);
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}

let memoryId: string | null = null;

/** This browser's random client id, made once and kept in localStorage (in memory when storage is unavailable). */
export function clientId(): string {
  try {
    const stored = window.localStorage.getItem(STORAGE_KEYS.clientId);
    if (stored && CLIENT_ID_RE.test(stored)) return stored;
    const id = randomId();
    window.localStorage.setItem(STORAGE_KEYS.clientId, id);
    return id;
  } catch {
    memoryId ??= randomId();
    return memoryId;
  }
}

/** The params naming this client and window on both client.view.* calls. */
export function clientViewParams(): { clientId: string; window: string } {
  const label = windowKey();
  return { clientId: clientId(), window: CLIENT_ID_RE.test(label) ? label : "main" };
}

function pendingClientViewKey(): string {
  return `${STORAGE_KEYS.pendingClientView}:${clientViewParams().window}`;
}

/**
 * Reads an unsaved ClientView written to sessionStorage before the last reload (#1565). Scoped to this browser
 * tab/window so a fresh tab or another device still restores from the daemon as usual.
 */
export function readPendingClientView(): ClientView | null {
  if (typeof window === "undefined") return null;
  try {
    const raw = window.sessionStorage.getItem(pendingClientViewKey());
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<ClientView> | null;
    if (!parsed || parsed.v !== 1 || typeof parsed.tasks !== "object" || parsed.tasks === null || Array.isArray(parsed.tasks)) {
      return null;
    }
    return parsed as ClientView;
  } catch {
    return null;
  }
}

/** Persists or clears the unsaved ClientView JSON in sessionStorage. */
export function writePendingClientView(json: string | null): void {
  if (typeof window === "undefined") return;
  try {
    if (json === null) window.sessionStorage.removeItem(pendingClientViewKey());
    else window.sessionStorage.setItem(pendingClientViewKey(), json);
  } catch {
    // Best-effort: storage may be disabled.
  }
}

/**
 * The view to store: the open task and its workspace, and the layouts of at most MAX_CLIENT_VIEW_TASKS live tasks (the
 * most recently added to the map, which is the order useTaskTabs keeps, plus the open task). `liveTaskIds` is the
 * tree's task set; a task outside it is not stored.
 */
export function buildClientView(
  tabsByTask: ReadonlyMap<number, TaskLayout>,
  selected: { workspaceId: number; taskId: number } | null,
  liveTaskIds: ReadonlySet<number>,
): ClientView {
  const live = [...tabsByTask.keys()].filter((id) => liveTaskIds.has(id));
  let keep = live.slice(-MAX_CLIENT_VIEW_TASKS);
  if (selected && live.includes(selected.taskId) && !keep.includes(selected.taskId)) {
    keep = [...keep.slice(1), selected.taskId];
  }
  const tasks: Record<string, TaskLayout> = {};
  for (const id of keep) tasks[String(id)] = tabsByTask.get(id)!;
  const open = selected && liveTaskIds.has(selected.taskId) ? selected : null;
  return { v: 1, workspaceId: open?.workspaceId ?? null, taskId: open?.taskId ?? null, tasks };
}

/**
 * The layouts a stored view restores: each made safe by restoreLayout (no tab twice, no tab of another task), and only
 * for tasks the tree still holds -- a task of a deleted workspace is dropped even if an older daemon returned it.
 */
export function layoutsFromClientView(view: unknown, liveTaskIds: ReadonlySet<number>): Map<number, TaskLayout> {
  const out = new Map<number, TaskLayout>();
  const tasks = (view as { tasks?: unknown } | null)?.tasks;
  if (!tasks || typeof tasks !== "object" || Array.isArray(tasks)) return out;
  for (const [key, raw] of Object.entries(tasks as Record<string, unknown>)) {
    const taskId = Number(key);
    if (!Number.isInteger(taskId) || !liveTaskIds.has(taskId)) continue;
    const layout = restoreLayout(taskId, raw);
    if (layout) out.set(taskId, layout);
  }
  return out;
}

/** The view's open task, when the tree still holds it. */
export function openTaskOfClientView(view: unknown, liveTaskIds: ReadonlySet<number>): number | null {
  const taskId = (view as { taskId?: unknown } | null)?.taskId;
  return typeof taskId === "number" && liveTaskIds.has(taskId) ? taskId : null;
}
