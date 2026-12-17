// view.ts turns inbox.list into what the Inbox screen draws, as plain data, so grouping, actions and the snooze cap
// are unit-testable without rendering. Titles and summaries are daemon-provided: drawn through <Text>, never
// interpreted. A permission can only be ANSWERED: it never gets Snooze or Resolve.

import { IconName } from '../ui/icons';
import { axisLabel, axisStatusLabel, ChipTone, isPartialAxes } from '../steward/view';
import { InboxItem, InboxKind } from './types';

export const INBOX_EMPTY_TITLE = 'Nothing needs you';
export const INBOX_EMPTY_TEXT = 'Permission requests, pairing requests, host links, steward reviews, validator verdicts and stalled tasks show up here.';

/** waiting: a permission asks for you; warning: a verdict that needs a decision (never a success tint); neutral: the rest. */
export type InboxTone = 'waiting' | 'warning' | 'neutral';
export type InboxAction = 'seen' | 'snooze' | 'resolve' | 'open' | 'hosts' | 'cancel';

export const SNOOZE_CAP_MS = 24 * 60 * 60 * 1000;
/** Kept just under the daemon's 24 h limit so a slightly fast phone clock is never refused. */
const SNOOZE_SAFETY_MS = 60 * 1000;

export interface SnoozeOption {
  id: '1h' | '4h' | 'tomorrow';
  label: string;
  until: string;
}

/** One axis chip of a review row: "<label>: <text>" drawn as icon + text. */
export interface InboxAxisChip {
  axis: string;
  label: string;
  text: string;
  tone: ChipTone;
  icon: IconName;
}

export interface InboxRowView {
  key: string;
  kind: InboxKind;
  taskId: number | null;
  hostId: string | null;
  reviewId: number | null;
  icon: IconName;
  label: string;
  title: string;
  summary: string;
  time: string;
  tone: InboxTone;
  unseen: boolean;
  actions: InboxAction[];
  axes: InboxAxisChip[];
  partial: boolean;
}

export interface InboxSection {
  kind: InboxKind;
  title: string;
  rows: InboxRowView[];
}

export type InboxView = { kind: 'empty'; title: string; text: string } | { kind: 'list'; sections: InboxSection[] };

const KIND_META: Record<InboxKind, { icon: IconName; label: string; section: string }> = {
  permission: { icon: 'lock', label: 'Permission', section: 'Needs you now' },
  question: { icon: 'info', label: 'Question', section: 'Needs you now' },
  host_pair: { icon: 'devices', label: 'Pairing', section: 'Host pairing' },
  host_refused: { icon: 'warning', label: 'Refused', section: 'Hosts refused' },
  host_down: { icon: 'link', label: 'Unreachable', section: 'Hosts unreachable' },
  review: { icon: 'file', label: 'Review', section: 'Steward reviews' },
  verdict: { icon: 'check', label: 'Verdict', section: 'Validator verdicts' },
  stall: { icon: 'warning', label: 'Stalled', section: 'Stalled' },
  run_failed: { icon: 'warning', label: 'Run failed', section: 'Needs you now' },
  goal_decision: { icon: 'info', label: 'Goal decision', section: 'Goal decisions' },
};
/** Host rows come right after permissions: a pairing waits on this human, refusals need a look, a down link can wait. Reviews come before verdicts. */
const KIND_ORDER: InboxKind[] = ['permission', 'question', 'run_failed', 'goal_decision', 'host_pair', 'host_refused', 'host_down', 'review', 'verdict', 'stall'];
const HOST_KINDS: readonly InboxKind[] = ['host_pair', 'host_refused', 'host_down'];

/** "just now", "5m ago", "3h ago", "2d ago" from an RFC 3339 instant; unparseable input is shown as it came. */
export function relativeTime(iso: string, now: number): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return iso;
  const s = Math.max(0, Math.floor((now - t) / 1000));
  if (s < 60) return 'just now';
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

/** A goal_decision row about a call a standing rule holds in its cancel window (#1588): the phone can cancel it. */
export function isCancelWindow(item: Pick<InboxItem, 'kind' | 'subKind'>): boolean {
  return item.kind === 'goal_decision' && item.subKind === 'cancel_window';
}

/** Row actions: Cancel first on a held call; Mark seen only while unseen; Snooze/Resolve never for a permission or a question (or a "perm:"/"ques:" key); Open always. Host rows open the Hosts screen instead of a task. */
export function inboxActions(item: Pick<InboxItem, 'key' | 'kind' | 'state' | 'taskId' | 'links' | 'subKind'>): InboxAction[] {
  const out: InboxAction[] = [];
  if (isCancelWindow(item)) out.push('cancel');
  if (item.state === 'new') out.push('seen');
  const answerOnly = item.kind === 'permission' || item.kind === 'question' || item.key.startsWith('perm:') || item.key.startsWith('ques:');
  if (!answerOnly) out.push('snooze', 'resolve');
  if (HOST_KINDS.includes(item.kind)) out.push('hosts');
  if ((item.taskId ?? item.links.taskId) !== undefined) out.push('open');
  return out;
}

/** waiting: a permission, a question or a pairing asks for you; warning: a refusal or a verdict that needs a decision (never a success tint); neutral: the rest. */
function rowTone(item: Pick<InboxItem, 'kind' | 'attention'>): InboxTone {
  if (item.kind === 'permission' || item.kind === 'question' || item.kind === 'host_pair') return 'waiting';
  if (item.kind === 'host_refused') return 'warning';
  if (item.kind === 'host_down') return 'neutral';
  return item.attention === 'high' ? 'warning' : 'neutral';
}

/** An item axis as the shared helpers read it: the wire's `reason` is the pass's blocked reason, a missing status is read from the verdict. */
function itemAxis(a: NonNullable<InboxItem['axes']>[number]): { status: string; seatVerdict?: string; blockedReason?: string } {
  return { status: a.status ?? (a.verdict ? 'done' : 'pending'), seatVerdict: a.verdict, blockedReason: a.reason };
}

function axisChips(item: InboxItem): InboxAxisChip[] {
  if (!Array.isArray(item.axes)) return [];
  return item.axes.map((a) => {
    const chip = axisStatusLabel(itemAxis(a));
    return { axis: a.axis, label: axisLabel(a.axis), text: chip.text, tone: chip.tone, icon: chip.icon };
  });
}

export function inboxRow(item: InboxItem, now: number): InboxRowView {
  // An unknown kind (a daemon newer than this app) still renders: it never throws.
  const meta = KIND_META[item.kind] ?? { icon: 'info' as IconName, label: String(item.kind), section: String(item.kind) };
  return {
    key: item.key,
    kind: item.kind,
    taskId: item.taskId ?? item.links?.taskId ?? null,
    hostId: item.links?.hostId ?? null,
    reviewId: item.links?.reviewId ?? null,
    // A verdict that needs a decision (fail, blocked, scope violation) must not wear the green check of a pass.
    icon: item.kind === 'verdict' && item.attention === 'high' ? 'warning' : meta.icon,
    label: item.kind === 'verdict' ? (item.attention === 'high' ? 'Needs a decision' : 'Passed') : isCancelWindow(item) ? 'Runs soon' : meta.label,
    title: item.title,
    summary: item.summary,
    time: relativeTime(item.createdAt, now),
    tone: rowTone(item),
    unseen: item.state === 'new',
    actions: inboxActions({ ...item, links: item.links ?? {} }),
    axes: axisChips(item),
    partial: Array.isArray(item.axes) && isPartialAxes(item.axes.map(itemAxis)),
  };
}

/** The list grouped by kind in a fixed order; the daemon's order (attention, newest first) is kept inside a group. */
export function inboxView(items: InboxItem[], now: number): InboxView {
  const sections: InboxSection[] = [];
  for (const kind of KIND_ORDER) {
    const rows = items.filter((i) => i.kind === kind).map((i) => inboxRow(i, now));
    if (rows.length > 0) sections.push({ kind, title: KIND_META[kind].section, rows });
  }
  if (sections.length === 0) return { kind: 'empty', title: INBOX_EMPTY_TITLE, text: INBOX_EMPTY_TEXT };
  return { kind: 'list', sections };
}

/** 1 h, 4 h and "until tomorrow" (09:00 local), every one of them capped below 24 h from `now`. */
export function snoozeOptions(now: Date): SnoozeOption[] {
  const cap = now.getTime() + SNOOZE_CAP_MS - SNOOZE_SAFETY_MS;
  const at = (ms: number) => new Date(Math.min(ms, cap)).toISOString();
  const tomorrow = new Date(now);
  tomorrow.setDate(tomorrow.getDate() + 1);
  tomorrow.setHours(9, 0, 0, 0);
  return [
    { id: '1h', label: 'Snooze for 1 hour', until: at(now.getTime() + 3600_000) },
    { id: '4h', label: 'Snooze for 4 hours', until: at(now.getTime() + 4 * 3600_000) },
    { id: 'tomorrow', label: 'Snooze until tomorrow', until: at(tomorrow.getTime()) },
  ];
}

/** The badge's accessibility label. */
export function inboxBadgeLabel(unseen: number): string {
  if (unseen <= 0) return 'Inbox, nothing new';
  return `Inbox, ${unseen} new ${unseen === 1 ? 'item' : 'items'}`;
}

/** The polite announcement when the unseen count changes; null when there is nothing to say (first load, decrease to the same). */
export function inboxAnnouncement(prev: number | null, next: number): string | null {
  if (prev === null || next === prev) return null;
  if (next === 0) return 'Inbox is clear';
  return `${next} new inbox ${next === 1 ? 'item' : 'items'}`;
}
