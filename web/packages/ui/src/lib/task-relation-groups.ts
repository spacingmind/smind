import type { TaskRelation } from "@/lib/types";

/** The kinds the task header's Related line groups relations into, one pill each (#1355 item 8). */
export type RelationKind = "validations" | "same-issue" | "handoff" | "continues" | "issue-pr" | "remote";

export const RELATION_KIND_LABEL: Record<RelationKind, string> = {
  validations: "Validations",
  "same-issue": "Same issue",
  handoff: "Handoff",
  continues: "Continues",
  "issue-pr": "Issue/PR",
  remote: "Remote",
};

/** Pill order when nothing is live or failed. */
const KIND_ORDER: RelationKind[] = ["validations", "same-issue", "handoff", "continues", "issue-pr", "remote"];

export type RelationUrgency = "fail" | "live" | "done" | "none";

export function relationUrgency(state?: string): RelationUrgency {
  const s = (state ?? "").toLowerCase();
  if (s === "fail" || s === "rejected" || s === "blocked" || s === "error") return "fail";
  if (s === "running" || s === "pending" || s === "open" || s === "active" || s === "reopen_request" || s === "dependency_request") return "live";
  if (s === "pass" || s === "accepted" || s === "done" || s === "merged" || s === "delivered") return "done";
  return "none";
}

const URGENCY_RANK: Record<RelationUrgency, number> = { fail: 0, live: 0, none: 1, done: 2 };

export function relationKind(rel: Pick<TaskRelation, "type">): RelationKind {
  switch (rel.type) {
    case "validates":
      return "validations";
    case "same-issue":
      return "same-issue";
    case "handoff":
      return "handoff";
    case "continues":
      return "continues";
    case "same-pr":
      return "issue-pr";
    case "remote":
      return "remote";
  }
}

/** One panel row: a relation, or a linked GitHub issue (no task, opens the issue-centred view). */
export interface RelationRow {
  key: string;
  kind: RelationKind;
  relation?: TaskRelation;
  issueNumber?: number;
  archived: boolean;
  state?: string;
  urgency: RelationUrgency;
}

export interface RelationGroup {
  kind: RelationKind;
  label: string;
  /** Live and failed rows first, then the rest, then done; stable within a rank. Archived rows are not in `active`. */
  active: RelationRow[];
  archived: RelationRow[];
  /** Status segments of the active rows, e.g. `["4 pass", "1 fail"]`; empty when no row carries a state. */
  segments: string[];
  /** The group has a live or failed row: its pill sorts first and is tinted. */
  attention: boolean;
}

function relationRowKey(rel: TaskRelation, idx: number): string {
  return `${rel.type}-${rel.direction}-${rel.taskId ?? rel.remoteTaskId ?? idx}-${rel.validationId ?? rel.runId ?? rel.issueNumber ?? rel.prNumber ?? idx}`;
}

function segmentsOf(rows: RelationRow[]): string[] {
  const counts = new Map<string, { n: number; rank: number }>();
  for (const row of rows) {
    const state = row.state?.toLowerCase();
    if (!state) continue;
    const entry = counts.get(state) ?? { n: 0, rank: URGENCY_RANK[row.urgency] };
    entry.n += 1;
    counts.set(state, entry);
  }
  return [...counts.entries()]
    .sort((a, b) => a[1].rank - b[1].rank || b[1].n - a[1].n)
    .map(([state, { n }]) => `${n} ${state}`);
}

/** Groups relations and linked issues into the Related line's pills: ordered attention-first, empty groups dropped. */
export function groupRelations(relations: ReadonlyArray<TaskRelation>, issueNumbers: ReadonlyArray<number> = []): RelationGroup[] {
  const rows: RelationRow[] = [
    ...issueNumbers.map(
      (num): RelationRow => ({ key: `issue-${num}`, kind: "issue-pr", issueNumber: num, archived: false, urgency: "none" }),
    ),
    ...relations.map(
      (rel, idx): RelationRow => ({
        key: relationRowKey(rel, idx),
        kind: relationKind(rel),
        relation: rel,
        archived: !!rel.archived,
        state: rel.state,
        urgency: relationUrgency(rel.state),
      }),
    ),
  ];
  const groups: RelationGroup[] = [];
  for (const kind of KIND_ORDER) {
    const own = rows.filter((r) => r.kind === kind);
    if (own.length === 0) continue;
    const byUrgency = (a: RelationRow, b: RelationRow) => URGENCY_RANK[a.urgency] - URGENCY_RANK[b.urgency];
    const active = own.filter((r) => !r.archived).sort(byUrgency);
    groups.push({
      kind,
      label: RELATION_KIND_LABEL[kind],
      active,
      archived: own.filter((r) => r.archived),
      segments: segmentsOf(active),
      attention: active.some((r) => r.urgency === "fail" || r.urgency === "live"),
    });
  }
  // Attention first, then groups with something visible, then archived-only ones; stable within each.
  const rank = (g: RelationGroup) => (g.attention ? 0 : g.active.length > 0 ? 1 : 2);
  return groups.sort((a, b) => rank(a) - rank(b));
}
