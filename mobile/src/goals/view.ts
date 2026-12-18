// view.ts turns a goal row into the lines the Goals screen draws (plain data, no UI).

import { GoalCriteriaResult, GoalRow, GoalState } from './types';

export const GOALS_INTRO = 'The goals you set for the company. Decisions waiting on you are answered in the Inbox.';

const STATE: Record<GoalState, string> = { draft: 'Draft', active: 'Active', paused: 'Paused', met: 'Met', missed: 'Missed', stopped: 'Stopped' };

export function stateText(state: GoalState): string {
  return STATE[state] ?? state;
}

export function deadlineText(deadline?: string): string {
  if (!deadline) return 'No deadline';
  const d = new Date(deadline);
  if (Number.isNaN(d.getTime())) return deadline;
  return `Due ${d.toISOString().slice(0, 10)}`;
}

const CRITERIA: Record<string, string> = { pass: 'Met', fail: 'Not met', inconclusive: 'Inconclusive' };

export function progressText(r?: GoalCriteriaResult): string {
  if (!r) return 'Not measured yet';
  const value = r.value == null ? '' : `, value ${r.value}`;
  return `${CRITERIA[r.state] ?? r.state}${value}`;
}

export function spendText(row: GoalRow): string | null {
  if (!row.summary) return null;
  const usd = `$${row.summary.spendUsd.toFixed(2)} spent`;
  if (row.summary.usedPct != null) return `${usd} (${Math.round(row.summary.usedPct)}% of budget)`;
  if (row.goal.budgetUsd != null) return `${usd} of $${row.goal.budgetUsd.toFixed(2)}`;
  return usd;
}

/** The facts line under a goal's title: state, deadline, progress and spend. */
export function goalFacts(row: GoalRow): string {
  const parts = [stateText(row.goal.state), deadlineText(row.goal.deadline)];
  if (row.summary) parts.push(`Progress: ${progressText(row.summary.criteria)}`);
  const spend = spendText(row);
  if (spend) parts.push(spend);
  return parts.join(' · ');
}

export function waitingText(row: GoalRow): string | null {
  const n = row.summary?.openDecisions ?? row.decisions.length;
  if (n <= 0) return null;
  return `${n} ${n === 1 ? 'decision' : 'decisions'} waiting on you`;
}
