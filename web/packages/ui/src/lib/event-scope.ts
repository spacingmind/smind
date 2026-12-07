/** The task a run/git/validation/permission event is about (its `taskId`); null when the payload names none, which callers treat as "may concern anyone". */
export function eventTaskId(payload: unknown): number | null {
  if (typeof payload !== "object" || payload === null) return null;
  const id = (payload as { taskId?: unknown }).taskId;
  return typeof id === "number" ? id : null;
}
