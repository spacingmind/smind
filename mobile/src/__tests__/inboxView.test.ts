// inboxView.test.ts: grouping, actions per kind, the snooze cap, relative time, the empty state and the a11y strings.

import { describe, expect, it } from 'vitest';
import { ICONS as icons } from '../ui/icons';
import { inboxActions, inboxAnnouncement, inboxBadgeLabel, inboxRow, inboxView, relativeTime, SNOOZE_CAP_MS, snoozeOptions } from '../inbox/view';
import { inboxItem } from './inboxFixtures';

const NOW = Date.parse('2026-10-27T10:30:00Z');
const perm = inboxItem({ key: 'perm:r1:q1', kind: 'permission', attention: 'high', title: 'Allow write?', links: { taskId: 7, permissionRequestId: 'q1', runId: 'r1' } });
const verdict = inboxItem();
const stall = inboxItem({ key: 'stall:9', kind: 'stall', state: 'seen', title: 'Stuck' });
const hostPair = inboxItem({ key: 'host_pair:mac', kind: 'host_pair', taskId: undefined, title: 'Approve mac?', links: { hostId: 'h1' } });
const hostRefused = inboxItem({ key: 'host_refused:mac', kind: 'host_refused', taskId: undefined, title: 'mac refused the link', links: {} });
const hostDown = inboxItem({ key: 'host_down:mac', kind: 'host_down', taskId: undefined, state: 'seen', title: 'mac unreachable', links: { hostId: 'h1' } });

describe('inbox grouping', () => {
  it('groups in the fixed order and names the sections', () => {
    const v = inboxView([stall, verdict, perm], NOW);
    expect(v.kind).toBe('list');
    if (v.kind !== 'list') return;
    expect(v.sections.map((s) => s.title)).toEqual(['Needs you now', 'Validator verdicts', 'Stalled']);
    expect(v.sections[0].rows[0]).toMatchObject({ key: 'perm:r1:q1', tone: 'waiting', unseen: true, taskId: 7 });
    expect(v.sections[1].rows[0].time).toBe('30m ago');
    expect(v.sections[1].rows[0].label).toBe('Passed');
    expect(inboxView([inboxItem({ attention: 'high' })], NOW)).toMatchObject({ sections: [{ rows: [{ label: 'Needs a decision' }] }] });
  });

  it('omits empty groups and shows the empty state for no items', () => {
    const v = inboxView([verdict], NOW);
    expect(v.kind === 'list' && v.sections.map((s) => s.kind)).toEqual(['verdict']);
    expect(inboxView([], NOW)).toMatchObject({ kind: 'empty', title: 'Nothing needs you' });
  });

  it('groups host kinds in order', () => {
    const v = inboxView([perm, hostPair, hostRefused, hostDown, verdict], NOW);
    expect(v.kind).toBe('list');
    if (v.kind !== 'list') return;
    expect(v.sections.map((s) => s.title)).toEqual(['Needs you now', 'Host pairing', 'Hosts refused', 'Hosts unreachable', 'Validator verdicts']);
    expect(v.sections[1].rows[0]).toMatchObject({ hostId: 'h1', icon: 'devices', label: 'Pairing', tone: 'waiting' });
    expect(v.sections[2].rows[0]).toMatchObject({ hostId: null, label: 'Refused', tone: 'warning' });
    expect(v.sections[3].rows[0]).toMatchObject({ hostId: 'h1', label: 'Unreachable', tone: 'neutral' });
  });

  it('uses registry icons', () => {
    const v = inboxView([perm, verdict, stall], NOW);
    const names = v.kind === 'list' ? v.sections.map((s) => s.rows[0].icon) : [];
    expect(names.every((n) => n in icons)).toBe(true);
  });
});

const question = inboxItem({ key: 'ques:r1:q9', kind: 'question', attention: 'high', title: 'Which database?', links: { taskId: 7, runId: 'r1', questionRequestId: 'q9' } });

describe('run failed rows (R3a)', () => {
  // The daemon's run_failed item: a failed run a person must look at (the human-action
  // classes come at high attention); snoozable/resolvable like a stall, and it opens the task.
  const failed = inboxItem({
    key: 'runfail:r-ctx',
    kind: 'run_failed',
    attention: 'high',
    title: 'Context window exceeded',
    summary: "The conversation no longer fits the model's context window.",
    links: { taskId: 7, runId: 'r-ctx' },
  });

  it('renders with its own label and icon instead of the raw kind string', () => {
    const row = inboxRow(failed, NOW);
    expect(row).toMatchObject({ label: 'Run failed', icon: 'warning', tone: 'warning', taskId: 7, unseen: true });
    expect(row.label).not.toBe('run_failed');
  });

  it('sits in "Needs you now" after the questions, snoozable and resolvable like a stall', () => {
    const v = inboxView([failed, stall, question], NOW);
    expect(v.kind).toBe('list');
    if (v.kind !== 'list') return;
    // Sections are per kind: the run_failed group shares the "Needs you now" title with questions.
    expect(v.sections.map((s) => s.title)).toEqual(['Needs you now', 'Needs you now', 'Stalled']);
    expect(v.sections.map((s) => s.kind)).toEqual(['question', 'run_failed', 'stall']);
    expect(v.sections[1].rows.map((r) => r.key)).toEqual(['runfail:r-ctx']);
    expect(inboxActions(failed)).toEqual(['seen', 'snooze', 'resolve', 'open']);
  });

  it('a normal-attention failure is neutral-toned but still snoozable', () => {
    const row = inboxRow(inboxItem({ ...failed, key: 'runfail:r-plan', attention: 'normal' }), NOW);
    expect(row.tone).toBe('neutral');
    expect(row.actions).toContain('snooze');
  });
});

describe('agent question rows (ADR-0055)', () => {
  it('sorts with permissions in "Needs you now", is waiting-toned and never snoozable or resolvable', () => {
    const v = inboxView([stall, question, perm], NOW);
    expect(v.kind).toBe('list');
    if (v.kind !== 'list') return;
    expect(v.sections[0].title).toBe('Needs you now');
    expect(v.sections.map((s) => s.kind)).toEqual(['permission', 'question', 'stall']);
    expect(v.sections[1].rows[0]).toMatchObject({ key: 'ques:r1:q9', label: 'Question', tone: 'waiting', taskId: 7, unseen: true });
    expect(inboxActions(question)).toEqual(['seen', 'open']);
    expect(inboxActions({ ...question, kind: 'verdict' })).not.toContain('snooze'); // a ques: key is enough on its own
    expect(inboxActions({ ...question, kind: 'verdict' })).not.toContain('resolve');
  });
});

describe('inbox actions', () => {
  it('never offers snooze or resolve for a permission', () => {
    expect(inboxActions(perm)).toEqual(['seen', 'open']);
    expect(inboxActions({ ...perm, kind: 'verdict' })).not.toContain('snooze'); // a perm: key is enough on its own
    expect(inboxActions({ ...perm, kind: 'verdict' })).not.toContain('resolve');
  });
  it('offers snooze and resolve for verdict and stall; seen only while new', () => {
    expect(inboxActions(verdict)).toEqual(['seen', 'snooze', 'resolve', 'open']);
    expect(inboxActions(stall)).toEqual(['snooze', 'resolve', 'open']);
  });
  it('host rows have the hosts action and snooze/resolve but never open (they have no task)', () => {
    expect(inboxActions(hostPair)).toEqual(['seen', 'snooze', 'resolve', 'hosts']);
    expect(inboxActions(hostRefused)).toEqual(['seen', 'snooze', 'resolve', 'hosts']);
    expect(inboxActions(hostDown)).toEqual(['snooze', 'resolve', 'hosts']);
    for (const item of [hostPair, hostRefused, hostDown]) expect(inboxActions(item)).not.toContain('open');
  });
});

describe('snooze options', () => {
  it('are 1h, 4h and tomorrow, all within 24h', () => {
    for (const hour of [0, 3, 9, 10, 23]) {
      const now = new Date(2026, 9, 27, hour, 15);
      const opts = snoozeOptions(now);
      expect(opts.map((o) => o.id)).toEqual(['1h', '4h', 'tomorrow']);
      for (const o of opts) {
        const d = Date.parse(o.until) - now.getTime();
        expect(d).toBeGreaterThan(0);
        expect(d).toBeLessThanOrEqual(SNOOZE_CAP_MS);
      }
    }
    const now = new Date(2026, 9, 27, 10, 0);
    const [h1, h4] = snoozeOptions(now);
    expect(Date.parse(h1.until) - now.getTime()).toBe(3600_000);
    expect(Date.parse(h4.until) - now.getTime()).toBe(4 * 3600_000);
  });
});

describe('time and accessibility text', () => {
  it('relative time', () => {
    expect(relativeTime('2026-10-27T10:30:00Z', NOW)).toBe('just now');
    expect(relativeTime('2026-10-27T07:30:00Z', NOW)).toBe('3h ago');
    expect(relativeTime('2026-10-25T10:30:00Z', NOW)).toBe('2d ago');
    expect(relativeTime('nope', NOW)).toBe('nope');
  });
  it('badge label and polite announcement', () => {
    expect(inboxBadgeLabel(0)).toBe('Inbox, nothing new');
    expect(inboxBadgeLabel(1)).toBe('Inbox, 1 new item');
    expect(inboxBadgeLabel(3)).toBe('Inbox, 3 new items');
    expect(inboxAnnouncement(null, 3)).toBeNull();
    expect(inboxAnnouncement(3, 3)).toBeNull();
    expect(inboxAnnouncement(0, 2)).toBe('2 new inbox items');
    expect(inboxAnnouncement(2, 0)).toBe('Inbox is clear');
  });

  it('a verdict that needs a decision does not use the pass check icon', () => {
    const v = inboxView([inboxItem({ key: 'verdict:1', kind: 'verdict', attention: 'high' }), inboxItem({ key: 'verdict:2', kind: 'verdict', attention: 'normal' })], NOW);
    const rows = v.kind === 'list' ? v.sections[0].rows : [];
    expect(rows.map((r) => r.icon)).toEqual(['warning', 'check']);
  });

  it('tones: a permission is waiting, a verdict that needs a decision is warning (never a success tint), the rest neutral', () => {
    const v = inboxView(
      [
        inboxItem({ key: 'perm:1', kind: 'permission', attention: 'high' }),
        inboxItem({ key: 'verdict:1', kind: 'verdict', attention: 'high' }),
        inboxItem({ key: 'verdict:2', kind: 'verdict', attention: 'normal' }),
        inboxItem({ key: 'stall:1:1', kind: 'stall', attention: 'normal' }),
      ],
      NOW,
    );
    const tones = v.kind === 'list' ? v.sections.flatMap((s) => s.rows.map((r) => r.tone)) : [];
    expect(tones).toEqual(['waiting', 'warning', 'neutral', 'neutral']);
  });
});

describe('steward review rows', () => {
  it('review row model', () => {
    const item = inboxItem({ key: 'review:21', kind: 'review', links: { taskId: 7, reviewId: 21 }, summary: 'PR #812 at 3fa9c1e', attention: 'high' });
    const row = inboxRow(item, NOW);
    expect(row.label).toBe('Review');
    expect(row.icon).toBe('file');
    expect(row.reviewId).toBe(21);
    expect(row.taskId).toBe(7);
    expect(row.tone).toBe('warning');
    expect(row.summary).toBe('PR #812 at 3fa9c1e'); // no verdict prefix: the card adds it, not the row
    for (const a of ['snooze', 'resolve', 'open']) expect(row.actions).toContain(a);

    const v = inboxView([item, verdict], NOW);
    expect(v.kind).toBe('list');
    if (v.kind !== 'list') return;
    expect(v.sections.map((s) => s.title)).toEqual(['Steward reviews', 'Validator verdicts']);
    expect(v.sections[0].rows.map((r) => r.key)).toEqual(['review:21']);
    expect(v.sections[1].rows.map((r) => r.key)).toEqual(['verdict:1']);

    const future = inboxRow(inboxItem({ key: 'future:1', kind: 'future_kind' as never, title: 'Later' }), NOW);
    expect(future.label).toBe('future_kind');
    expect(future.icon).toBe('info');
  });
});

describe('review rows with axes', () => {
  const review = (over = {}) => inboxItem({ key: 'review:5', kind: 'review', links: { taskId: 7, reviewId: 5 }, ...over });

  it('inbox row carries one chip per axis', () => {
    const row = inboxRow(
      review({ axes: [{ axis: 'standards', verdict: 'ACCEPTED' }, { axis: 'spec', status: 'skipped', reason: 'no_spec' }, { axis: 'novel' }] }),
      NOW,
    );
    expect(row.axes).toEqual([
      { axis: 'standards', label: 'Standards', text: 'Accepted', tone: 'success', icon: 'check' },
      { axis: 'spec', label: 'Spec', text: 'Skipped · no spec available', tone: 'neutral', icon: 'info' },
      { axis: 'novel', label: 'novel', text: 'Pending', tone: 'neutral', icon: 'info' },
    ]);
    expect(row.partial).toBe(false);
  });

  it('inbox row of a partial review is partial', () => {
    const row = inboxRow(review({ axes: [{ axis: 'standards', verdict: 'ACCEPTED' }, { axis: 'spec', status: 'blocked', reason: 'not_run' }] }), NOW);
    expect(row.partial).toBe(true);
    expect(row.axes[1]).toMatchObject({ text: 'Not run', tone: 'neutral' });
    expect(inboxRow(review({ axes: [{ axis: 'spec', status: 'blocked', reason: 'timeout' }] }), NOW).partial).toBe(false);
  });

  it('inbox row without axes is unchanged', () => {
    expect(inboxRow(review(), NOW)).toEqual({
      key: 'review:5',
      kind: 'review',
      taskId: 7,
      hostId: null,
      reviewId: 5,
      icon: 'file',
      label: 'Review',
      title: 'Fix login',
      summary: 'Validator passed',
      time: '30m ago',
      tone: 'neutral',
      unseen: true,
      actions: ['seen', 'snooze', 'resolve', 'open'],
      axes: [],
      partial: false,
    });
  });

  it('a call a standing rule holds can be cancelled from the phone (#1588)', () => {
    const held = inboxItem({ key: 'goal_decision:9', kind: 'goal_decision', subKind: 'cancel_window', taskId: undefined, attention: 'high', links: { goalId: 1, goalDecisionId: 9 } });
    expect(inboxActions(held)).toEqual(['cancel', 'seen', 'snooze', 'resolve']);
    expect(inboxActions({ ...held, subKind: 'draft_approval' })).not.toContain('cancel');
    const v = inboxView([held], NOW);
    expect(v.kind === 'list' && v.sections.map((s) => s.title)).toEqual(['Goal decisions']);
    expect(v.kind === 'list' && v.sections[0].rows[0].label).toBe('Runs soon');
  });
});
