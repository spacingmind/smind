// routes.ts builds and parses the task-detail route (ADR-0036 decision 4):
// route params are strings, so the id is parsed once here.

// `title` is only a display hint for the header (a deep link can carry any text); nothing trusts it.
// `chat` (PR 1b AC18) picks the task screen's chat; absent = the default chat, exactly today's behaviour.
export type TaskRouteParams = { id: string; title: string; chat?: string };

export function taskHref(task: { ID: number; Title: string }, chatId?: number): { pathname: '/task/[id]'; params: TaskRouteParams } {
  const params: TaskRouteParams = { id: String(task.ID), title: task.Title };
  if (chatId !== undefined) params.chat = String(chatId);
  return { pathname: '/task/[id]', params };
}

type Param = string | string[] | undefined;

function first(p: Param): string | undefined {
  return Array.isArray(p) ? p[0] : p;
}

export function parseTaskParams(params: { id?: Param; title?: Param; chat?: Param }): { ok: true; id: number; title: string; chat?: number } | { ok: false } {
  const rawId = first(params.id);
  if (rawId === undefined || !/^\d+$/.test(rawId)) return { ok: false };
  const id = Number(rawId);
  if (!Number.isSafeInteger(id) || id <= 0) return { ok: false };
  const title = first(params.title);
  // The chat param is optional: anything not a positive safe integer is ignored (the default chat loads), never a refusal.
  const rawChat = first(params.chat);
  const chat = rawChat !== undefined && /^\d+$/.test(rawChat) ? Number(rawChat) : undefined;
  const chatId = chat !== undefined && Number.isSafeInteger(chat) && chat > 0 ? chat : undefined;
  return { ok: true, id, title: title ? title : `Task ${id}`, ...(chatId !== undefined ? { chat: chatId } : {}) };
}

/**
 * The task screen's header title straight from the route params, so the header is right on the first
 * frame of the push (a screen-level `Stack.Screen` only applies after the screen has rendered).
 */
export function taskHeaderTitle(params: { id?: Param; title?: Param } | undefined): string {
  const parsed = parseTaskParams(params ?? {});
  return parsed.ok ? parsed.title : 'Task';
}

// The create-a-task form's route (a const, no logic).
export const NEW_TASK_HREF = '/new-task' as const;

// The read-only plugin screens (ADR-0042 PA.5): the list, and one plugin's detail by id.
export const PLUGINS_HREF = '/plugins' as const;

export function pluginHref(id: string): { pathname: '/plugin/[id]'; params: { id: string } } {
  return { pathname: '/plugin/[id]', params: { id } };
}

/** The plugin id from route params; an id is a route string only, so anything empty is refused. */
export function parsePluginParams(params: { id?: Param }): { ok: true; id: string } | { ok: false } {
  const id = first(params.id);
  return id !== undefined && id.trim() !== '' && id.length <= 128 ? { ok: true, id } : { ok: false };
}

/** One plugin panel's route (ADR-0042 section 5): the plugin and its plugin-local panel id. */
export function pluginPanelHref(pluginId: string, panelId: string): { pathname: '/plugin-panel'; params: { plugin: string; panel: string } } {
  return { pathname: '/plugin-panel', params: { plugin: pluginId, panel: panelId } };
}

/** The plugin and panel ids from route params; both are route strings only, so anything empty or overlong is refused. */
export function parsePluginPanelParams(params: { plugin?: Param; panel?: Param }): { ok: true; plugin: string; panel: string } | { ok: false } {
  const plugin = first(params.plugin);
  const panel = first(params.panel);
  const ok = (p: string | undefined): p is string => p !== undefined && p.trim() !== '' && p.length <= 128;
  return ok(plugin) && ok(panel) ? { ok: true, plugin, panel } : { ok: false };
}

// The read-only automation screens (ADR-0044 section 10): the list, and one automation's run history by numeric id.
export const AUTOMATIONS_HREF = '/automations' as const;

export function automationHref(id: number): { pathname: '/automation/[id]'; params: { id: string } } {
  return { pathname: '/automation/[id]', params: { id: String(id) } };
}

export function parseAutomationParams(params: { id?: Param }): { ok: true; id: number } | { ok: false } {
  const raw = first(params.id);
  if (raw === undefined || !/^\d+$/.test(raw)) return { ok: false };
  const id = Number(raw);
  return Number.isSafeInteger(id) && id > 0 ? { ok: true, id } : { ok: false };
}

// The Human inbox (ADR-0045 section 5).
export const INBOX_HREF = '/inbox' as const;

// The permission policy screen (ADR-0049): one static page, no params.
export const POLICY_HREF = '/policy' as const;

// The auto-enqueue switches (#1647): one static page, no params.
export const AUTO_ENQUEUE_HREF = '/auto-enqueue' as const;

// The goals list (#1575): one static, read-only page, no params.
export const GOALS_HREF = '/goals' as const;

// The saved grants screen ("allow always in this project" decisions): one static page, no params.
export const GRANTS_HREF = '/grants' as const;

// The read-only steward review (S3b): one review by id; `task` (optional) is the review's task id.
export function reviewHref(reviewId: number, taskId?: number | null): { pathname: '/review/[id]'; params: { id: string; task?: string } } {
  const params: { id: string; task?: string } = { id: String(reviewId) };
  if (typeof taskId === 'number') params.task = String(taskId);
  return { pathname: '/review/[id]', params };
}

/** The review id (and optional task id) from route params; a bad task degrades to null, a bad id is refused. */
export function parseReviewParams(params: { id?: Param; task?: Param }): { ok: true; id: number; taskId: number | null } | { ok: false } {
  const raw = first(params.id);
  if (raw === undefined || !/^\d+$/.test(raw)) return { ok: false };
  const id = Number(raw);
  if (!Number.isSafeInteger(id) || id <= 0) return { ok: false };
  const rawTask = first(params.task);
  if (rawTask === undefined || !/^\d+$/.test(rawTask)) return { ok: true, id, taskId: null };
  const taskId = Number(rawTask);
  return Number.isSafeInteger(taskId) && taskId > 0 ? { ok: true, id, taskId } : { ok: true, id, taskId: null };
}

// The read-only Hosts screen (ADR-0048 F1c); `focus` (a hostId) opens that pending host's approval panel.
export const HOSTS_HREF = '/hosts' as const;

// The Appearance settings screen (issue #1163): one static page, no params, opened from the Connection sheet.
export const APPEARANCE_HREF = '/appearance' as const;
