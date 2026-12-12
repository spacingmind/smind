/**
 * The task a daemon event is about: `taskId` on run/git/validation/permission
 * payloads, `task.ID` on task.created/updated/archived payloads, or `id` on
 * task.deleted. Null when the payload names none, which callers treat as
 * "may concern anyone".
 */
export function eventTaskId(payload: unknown): number | null {
  if (typeof payload !== "object" || payload === null) return null;
  const p = payload as { taskId?: unknown; id?: unknown; task?: { ID?: unknown } | null };
  if (typeof p.taskId === "number") return p.taskId;
  if (typeof p.task === "object" && p.task !== null && typeof p.task.ID === "number") return p.task.ID;
  if (typeof p.id === "number") return p.id;
  return null;
}

/**
 * The parent task named on a task lifecycle event (`task.ParentTaskID` or
 * `parentTaskId`), so a newly created child still wakes its parent's tree.
 */
export function eventParentTaskId(payload: unknown): number | null {
  if (typeof payload !== "object" || payload === null) return null;
  const p = payload as { parentTaskId?: unknown; task?: { ParentTaskID?: unknown } | null };
  if (typeof p.parentTaskId === "number") return p.parentTaskId;
  if (typeof p.task === "object" && p.task !== null && typeof p.task.ParentTaskID === "number") return p.task.ParentTaskID;
  return null;
}
