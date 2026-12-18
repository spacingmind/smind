// goals.test.ts (#1575): the goals client sends only goal.list and goal.get, reads decisions only for goals that
// have open ones, degrades a malformed answer to an empty list, and the view lines say state, deadline, progress,
// spend and the decisions waiting. The screen is a guarded route reached from the Inbox.

import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { fakeConnection } from './pluginFixtures';
import { fetchGoalRows, GOALS_METHODS } from '../goals/api';
import { goalFacts, progressText, waitingText } from '../goals/view';
import { GOALS_HREF } from '../navigation/routes';

const ROOT = join(__dirname, '..', '..');

describe('goals client', () => {
  it('lists root goals with summaries and the open decisions of goals that have some', async () => {
    const { conn, calls } = fakeConnection((method, params) => {
      if (method === 'goal.list')
        return {
          goals: [
            { id: 1, title: 'Launch the shop', state: 'active', budgetUsd: 100 },
            { id: 2, title: 'Hire a designer', state: 'draft' },
          ],
          summaries: [
            { goalId: 1, spendUsd: 12.5, usedPct: 12.5, level: 'under', openDecisions: 1, criteria: { state: 'fail', value: 40, ranAt: '2026-12-18T00:00:00Z' } },
            { goalId: 2, spendUsd: 0, level: 'under', openDecisions: 0 },
          ],
        };
      if (method === 'goal.get' && (params as { id: number }).id === 1)
        return {
          decisions: [
            { id: 7, goalId: 1, kind: 'plan_approval', question: 'Approve the launch plan?', state: 'open' },
            { id: 6, goalId: 1, kind: 'budget', question: 'Raise the budget?', state: 'answered' },
          ],
        };
      throw new Error(`unexpected ${method}`);
    });
    const rows = await fetchGoalRows(conn);
    expect(rows.map((r) => r.goal.id)).toEqual([1, 2]);
    expect(rows[0].decisions.map((d) => d.id)).toEqual([7]);
    expect(rows[1].decisions).toEqual([]);
    expect(calls[0]).toEqual(['goal.list', { roots: true, summary: true }]);
    expect(calls.filter(([m]) => m === 'goal.get')).toEqual([['goal.get', { id: 1 }]]);
    expect(calls.every(([m]) => (GOALS_METHODS as readonly string[]).includes(m))).toBe(true);

    expect(goalFacts(rows[0])).toBe('Active · No deadline · Progress: Not met, value 40 · $12.50 spent (13% of budget)');
    expect(waitingText(rows[0])).toBe('1 decision waiting on you');
    expect(goalFacts(rows[1])).toBe('Draft · No deadline · Progress: Not measured yet · $0.00 spent');
    expect(waitingText(rows[1])).toBeNull();
  });

  it('a malformed answer reads as no goals, and an older daemon without summaries shows state and deadline only', async () => {
    expect(await fetchGoalRows(fakeConnection(() => null).conn)).toEqual([]);
    const { conn } = fakeConnection(() => ({ goals: [{ id: 3, title: 'Old', state: 'met', deadline: '2027-01-31T12:00:00Z' }] }));
    const [row] = await fetchGoalRows(conn);
    expect(goalFacts(row)).toBe('Met · Due 2027-01-31');
    expect(progressText(undefined)).toBe('Not measured yet');
  });
});

describe('goals route', () => {
  it('is a guarded app route reached from the inbox', () => {
    expect(GOALS_HREF).toBe('/goals');
    const layout = readFileSync(join(ROOT, 'app', '_layout.tsx'), 'utf8');
    expect(layout.slice(layout.indexOf("guard={gate === 'app'}"))).toContain('name="goals"');
    expect(readFileSync(join(ROOT, 'app', 'inbox.tsx'), 'utf8')).toContain('router.push(GOALS_HREF)');
    const screen = readFileSync(join(ROOT, 'src', 'screens', 'GoalsScreen.tsx'), 'utf8');
    expect(screen).not.toMatch(/dangerouslySetInnerHTML|WebView|Linking\.openURL|\beval\s*\(/);
  });
});
