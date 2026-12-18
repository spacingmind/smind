// api.ts is the goals client surface of the mobile app (#1575): read-only. It lists the root goals with their
// summaries and reads the open decisions of the goals that have some. Decisions are answered in the Inbox.

import { RelayConnection } from '../relay/RelayConnection';
import { Goal, GoalDecision, GoalRow, GoalSummary } from './types';

/** Every RPC this module may send. */
export const GOALS_METHODS = ['goal.list', 'goal.get'] as const;

export async function fetchGoalRows(conn: RelayConnection): Promise<GoalRow[]> {
  const raw = (await conn.call('goal.list', { roots: true, summary: true })) as { goals?: Goal[]; summaries?: GoalSummary[] } | null;
  const goals = raw && Array.isArray(raw.goals) ? raw.goals : [];
  const summaries = new Map((raw && Array.isArray(raw.summaries) ? raw.summaries : []).map((s) => [s.goalId, s]));
  return Promise.all(
    goals.map(async (goal): Promise<GoalRow> => {
      const summary = summaries.get(goal.id);
      if (!summary || summary.openDecisions <= 0) return { goal, summary, decisions: [] };
      const detail = (await conn.call('goal.get', { id: goal.id })) as { decisions?: GoalDecision[] } | null;
      const decisions = (detail && Array.isArray(detail.decisions) ? detail.decisions : []).filter((d) => d.state === 'open');
      return { goal, summary, decisions };
    }),
  );
}
