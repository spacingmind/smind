// The wire shapes the mobile Goals screen reads (#1575): goal.list {roots, summary} and the decisions of goal.get.

export type GoalState = 'draft' | 'active' | 'paused' | 'met' | 'missed' | 'stopped';

export interface Goal {
  id: number;
  parentId?: number;
  title: string;
  /** RFC 3339. */
  deadline?: string;
  budgetUsd?: number;
  state: GoalState;
}

/** The newest run of a goal's criteria (#1576). */
export interface GoalCriteriaResult {
  state: string;
  value?: number;
  /** RFC 3339. */
  ranAt: string;
}

/** What goal.list {summary: true} adds per goal. */
export interface GoalSummary {
  goalId: number;
  spendUsd: number;
  usedPct?: number;
  criteria?: GoalCriteriaResult;
  openDecisions: number;
}

/** A question about a goal only the Human answers; an open one waits in the Inbox. */
export interface GoalDecision {
  id: number;
  goalId: number;
  kind: string;
  question: string;
  state: string;
}

/** One row of the screen: a root goal, its summary (absent from an older daemon) and its open decisions. */
export interface GoalRow {
  goal: Goal;
  summary?: GoalSummary;
  decisions: GoalDecision[];
}
