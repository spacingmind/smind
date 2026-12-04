import type {
  AgentMonitoringResult,
  AgentTaskRow,
} from "@/lib/agent-monitoring";

export type TrackCategory = "children" | "provider" | "background" | "todos";
export type FeedState =
  | "unsupported"
  | "not-reported"
  | "loading"
  | "stale"
  | "error"
  | "empty"
  | "ready";
/** Presentation values, not a provider wire schema. Only children have a live producer. */
export interface TrackDetailRow {
  key: string;
  title: string;
  status: string;
  detail?: string;
  task?: AgentTaskRow;
}
export interface WorkTrack {
  category: TrackCategory;
  label: string;
  state: FeedState;
  summary: string;
  rows: TrackDetailRow[];
}
export const TRACK_LABELS: Record<TrackCategory, string> = {
  children: "Child tasks",
  provider: "Provider subagents",
  background: "Background work",
  todos: "Todos",
};
export const UNAVAILABLE_TRACKS: WorkTrack[] = (
  ["provider", "background", "todos"] as const
).map((category) => ({
  category,
  label: TRACK_LABELS[category],
  state: "unsupported",
  summary: "Unsupported",
  rows: [],
}));
export function childState(row: AgentTaskRow): string {
  if (row.node.run.state === "error") return "failed";
  if (row.node.run.state === "waiting_permission") return "waiting permission";
  if (
    row.node.run.state === "done" &&
    row.node.run.disposition === "needs-continue"
  )
    return "needs continue";
  return row.node.run.state;
}
export function childTrack(
  model: AgentMonitoringResult | null,
  taskId: number,
  state: FeedState,
): WorkTrack {
  const rows = (model?.rows ?? [])
    .filter((row) => row.node.id !== taskId)
    .map((row) => ({
      key: row.key,
      title: row.node.title || `Task ${row.node.id}`,
      status: childState(row),
      task: row,
    }));
  const counts = new Map<string, number>();
  for (const row of rows)
    counts.set(row.status, (counts.get(row.status) ?? 0) + 1);
  const summary = [...counts]
    .map(([status, count]) => `${count} ${status}`)
    .join(" · ");
  return {
    category: "children",
    label: TRACK_LABELS.children,
    state: state === "ready" && rows.length === 0 ? "empty" : state,
    summary:
      (summary || (state === "ready" ? "0" : state.replace("-", " "))) +
      (model?.truncated ? " · partial tree" : ""),
    rows,
  };
}
