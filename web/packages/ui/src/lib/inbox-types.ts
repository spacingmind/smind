/** Wire shapes and pure helpers of the Human inbox (`inbox.*`, ADR-0045 section 5). */

import type { FailureAction } from "@/lib/failure-class";

export type InboxKind =
  | "permission"
  | "question"
  | "goal_decision"
  | "goal_digest"
  | "run_failed"
  | "handoff_blocked"
  | "steward_decision"
  | "review"
  | "verdict"
  | "stall"
  | "host_pair"
  | "host_down"
  | "host_refused"
  | "pr"
  | "plugin_notice";
export type InboxState = "new" | "seen" | "snoozed" | "resolved";
export type GoalDecisionKind = "plan_approval" | "budget" | "stalled" | "draft_approval" | "regressed" | "priority" | "quota" | "cancel_window";

export interface InboxItem {
  validatorProfile?: string;
  key: string;
  kind: InboxKind;
  taskId?: number;
  title: string;
  summary: string;
  createdAt: string;
  state: InboxState;
  snoozedUntil?: string;
  attention: "high" | "normal";
  /** A run_failed item's next action (the daemon-built failure action); absent for every other kind. */
  action?: FailureAction;
  /** A review item's passes (two-axis reviews only): the pass's seat verdict when done, and its status. */
  axes?: { axis: string; verdict?: string; status?: string; reason?: string }[];
  /** A goal_decision item's sub-kind (plan_approval, budget, stalled, draft_approval, regressed, priority, quota, cancel_window), question, fixed options and proposed budget. */
  subKind?: GoalDecisionKind;
  question?: string;
  options?: { id: string; label: string }[];
  budgetUsd?: number;
  /** A goal_digest item's lines, one per goal: what moved, what it spent, and the inbox keys of its open decisions. */
  digest?: { goalId: number; title: string; moved?: string[]; spentUsd: number; waiting: number; drafts: number; decisionKeys?: string[] }[];
  links: {
    taskId?: number;
    runId?: string;
    permissionRequestId?: string;
    questionRequestId?: string;
    validationId?: number;
    reviewId?: number;
    hostId?: string;
    watchId?: number;
    prNumber?: number;
    goalId?: number;
    goalDecisionId?: number;
    /** A plugin_notice item's plugin: the notice is text only and carries no action. */
    pluginId?: string;
  };
}

export interface InboxCounts {
  total: number;
  unseen: number;
  byKind: Partial<Record<InboxKind, number>>;
}

/** The groups of the page, in display order. */
export const INBOX_GROUPS: { kind: InboxKind; label: string }[] = [
  { kind: "permission", label: "Needs you now" },
  { kind: "question", label: "Questions" },
  { kind: "goal_decision", label: "Goal decisions" },
  { kind: "goal_digest", label: "Daily digest" },
  { kind: "run_failed", label: "Runs that need you" },
  { kind: "handoff_blocked", label: "Blocked tasks" },
  { kind: "steward_decision", label: "Steward decisions" },
  { kind: "host_pair", label: "Host pairing" },
  { kind: "host_refused", label: "Hosts refused" },
  { kind: "host_down", label: "Hosts unreachable" },
  { kind: "review", label: "Steward reviews" },
  { kind: "verdict", label: "Validator verdicts" },
  { kind: "stall", label: "Stalled" },
  { kind: "pr", label: "Pull requests" },
  { kind: "plugin_notice", label: "Plugin notices" },
];

export function groupInbox(items: InboxItem[]): { kind: InboxKind; label: string; items: InboxItem[] }[] {
  return INBOX_GROUPS.map((g) => ({ ...g, items: items.filter((i) => i.kind === g.kind) })).filter((g) => g.items.length > 0);
}

/**
 * A permission or an agent question can only be answered: no snooze, no resolve (the daemon refuses both). A goal decision
 * is answered too: resolving it would hide a question the goal waits on.
 */
export function canSnoozeOrResolve(item: Pick<InboxItem, "kind">): boolean {
  return item.kind !== "permission" && item.kind !== "question" && item.kind !== "goal_decision";
}

/** Whether a goal decision carries a proposed budget (budget and quota, #1589). */
export function goalDecisionProposesBudget(kind: GoalDecisionKind | undefined): boolean {
  return kind === "budget" || kind === "quota";
}

/** The pill of a goal decision: what it is about. */
export function goalDecisionLabel(kind: GoalDecisionKind | undefined): string {
  if (kind === "plan_approval") return "Plan";
  if (kind === "budget") return "Budget";
  if (kind === "stalled") return "Goal stalled";
  if (kind === "draft_approval") return "Draft";
  if (kind === "regressed") return "Goal regressed";
  if (kind === "priority") return "Priority";
  if (kind === "quota") return "Quota";
  if (kind === "cancel_window") return "Runs soon";
  return "Goal decision";
}

export const SNOOZE_OPTIONS: { id: string; label: string; ms: number }[] = [
  { id: "1h", label: "1 hour", ms: 60 * 60_000 },
  { id: "4h", label: "4 hours", ms: 4 * 60 * 60_000 },
  { id: "tomorrow", label: "Tomorrow (24 hours)", ms: 24 * 60 * 60_000 - 60_000 },
];

/** RFC 3339 instant `ms` from `now`, kept under the daemon's 24 hour cap. */
export function snoozeUntil(ms: number, now: number = Date.now()): string {
  return new Date(now + Math.min(ms, 24 * 60 * 60_000 - 1000)).toISOString();
}

/** "3 need you" / "Nothing needs you": the polite live-region text for the badge. */
export function inboxAnnouncement(unseen: number): string {
  if (unseen <= 0) return "Inbox is clear";
  return unseen === 1 ? "1 item needs you" : `${unseen} items need you`;
}
