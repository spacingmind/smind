// permissionRequests.ts is Milestone 3 Item 2's approve/deny logic, kept
// out of the component so it can be unit-tested against a fake connection
// (the same discipline as api.ts/followUpPrompt.ts). PermissionBoard
// tracks every permission_request this screen has seen, keyed by
// requestId and fed from ALL three delivery paths -- run.logs history,
// the initial run's attach, and any follow-up run's attach -- because a
// request can be resolved from anywhere (this device's tap, the web UI,
// an auto-accept/timeout), and the one source of truth is the event
// stream: a permission_resolved event always overwrites optimistic
// local state. respondToPermission is the tap flow: resolve optimistically
// first (buttons disable immediately, like a sent message in a chat
// app), then run.respondPermission, rolling back only if the RPC itself
// rejects AND no authoritative resolution landed in the meantime.

import { respondPermission } from './api';
import { answerPermissionAlways } from './grants/api';
import type { GrantOffer } from './grants/types';
import { RelayConnection } from './relay/RelayConnection';

/** One option of a permission_request (handlers.go's permissionOptionParams). */
export interface PermissionOption {
  id: string;
  label: string;
  kind: string;
}

/** Wire form of a git/gh approval rule carried on PermissionDetail (internal/taskrunner/gitrules_detail.go). */
export interface GitRule {
  id: string;
  class: 'always-ask' | 'commit' | 'unparsed-git';
  label: string;
  command: string;
  remote?: string;
  branch?: string;
  perCall: boolean;
  stagedFiles?: string[];
  stagedTruncated?: boolean;
  note?: string;
}

/** The structured "what is this about" block of a permission request; the mobile subset of the web's detail map. */
export interface PermissionDetail {
  kind?: string;
  command?: string;
  truncated?: boolean;
  /** Heredoc bodies elided from `command`: each `<<TAG [heredoc N bytes]` marker has an index here, revealed on demand. */
  heredocs?: { index: number; bytes: number }[];
  /** The policy engine's footprint: the matched rule, its why, and the normalised command it judged. */
  policy?: { ruleId?: string; why?: string; normalized?: string; action?: string };
  /** Present only on a request the daemon offers as "always allow in this project" (never in the demo, never for a git rule). */
  grant?: GrantOffer;
  /** Present on a git-rule request; such a request is per call and never offers a grant (the daemon never sends both). */
  gitRule?: GitRule;
}

/** The wire params of a permission_request event/log-entry. */
export interface PermissionRequestParams {
  requestId: string;
  summary: string;
  options: PermissionOption[];
  detail?: PermissionDetail;
}

/** The wire params of a permission_resolved event/log-entry. */
export interface PermissionResolvedParams {
  requestId: string;
  optionId: string;
  reason?: string;
}

/** One tracked request's renderable state. */
export interface PermissionRequestState {
  /** The run this request belongs to -- where run.respondPermission must land. */
  runId: string;
  requestId: string;
  summary: string;
  options: PermissionOption[];
  detail?: PermissionDetail;
  status: 'pending' | 'resolved';
  /** Set when status is resolved: which option won, and whether by this device's own tap or by an authoritative event. */
  resolvedWith?: { optionId: string; by: 'tap' | 'event'; /** An event's own reason (human, timeout, policy_allow, ...): what resolved it, which `by` cannot say once the event overwrote a tap. */ reason?: string };
  /** Inline error from a failed run.respondPermission (cleared on the next attempt or resolution). */
  error: string | null;
}

export class PermissionBoard {
  /** Called after every state change; the screen re-reads list(). */
  onChange: () => void = () => {};

  private requests = new Map<string, PermissionRequestState>();

  /** A permission_request from history or a live attach. A duplicate (attach backfill after the screen already saw it) changes nothing. */
  requestReceived(runId: string, params: PermissionRequestParams): void {
    if (this.requests.has(params.requestId)) return;
    this.requests.set(params.requestId, {
      runId,
      requestId: params.requestId,
      summary: params.summary,
      options: params.options ?? [],
      detail: params.detail,
      status: 'pending',
      error: null,
    });
    this.onChange();
  }

  /** A permission_resolved from history or a live attach -- authoritative over any optimistic state, whatever resolved it. */
  resolvedEvent(params: PermissionResolvedParams): void {
    const req = this.requests.get(params.requestId);
    if (!req) return;
    req.status = 'resolved';
    req.resolvedWith = { optionId: params.optionId, by: 'event', ...(params.reason ? { reason: params.reason } : {}) };
    req.error = null;
    this.onChange();
  }

  /** Folds a run.logs history batch in order: a request+resolved pair lands directly resolved, never interactive. */
  applyLogEvents(runId: string, events: unknown[]): void {
    for (const ev of events as Array<{ type?: string } & PermissionRequestParams & PermissionResolvedParams>) {
      if (ev.type === 'permission_request') this.requestReceived(runId, ev);
      else if (ev.type === 'permission_resolved') this.resolvedEvent(ev);
    }
  }

  /** This device's tap: resolve optimistically. Ignored if already resolved (an event beat the tap to it). */
  choose(requestId: string, optionId: string): void {
    const req = this.requests.get(requestId);
    if (!req || req.status === 'resolved') return;
    req.status = 'resolved';
    req.resolvedWith = { optionId, by: 'tap' };
    req.error = null;
    this.onChange();
  }

  /** A failed run.respondPermission: roll the optimistic resolution back -- unless an authoritative event already resolved the request (e.g. a timeout fired before the tap's RPC landed), in which case the event wins and the failure is moot. */
  chooseFailed(requestId: string, optionId: string, message: string): void {
    const req = this.requests.get(requestId);
    if (!req || req.status !== 'resolved' || req.resolvedWith?.by !== 'tap' || req.resolvedWith.optionId !== optionId) return;
    req.status = 'pending';
    req.resolvedWith = undefined;
    req.error = message;
    this.onChange();
  }

  /** All tracked requests, in arrival order. */
  list(): PermissionRequestState[] {
    return [...this.requests.values()];
  }
}

/**
 * Routes one live attach event (from the initial run's or any follow-up
 * run's run.attach) into the board. Returns true if the event was a
 * permission event (permission events render through the board, never as
 * timeline text lines).
 */
export function feedPermissionEvent(board: PermissionBoard, runId: string, event: string, params: unknown): boolean {
  if (event === 'permission_request') {
    board.requestReceived(runId, params as PermissionRequestParams);
    return true;
  }
  if (event === 'permission_resolved') {
    board.resolvedEvent(params as PermissionResolvedParams);
    return true;
  }
  return false;
}

/** The daemon's cap on a deny reason, in runes (characters) -- one constant for the field and the counter. */
export const DENY_REASON_MAX = 500;
/** From this many runes the "used / max" counter is shown under the reason field. */
export const DENY_REASON_COUNTER_FROM = 400;

/** The number of characters (runes) in text, counted the way the daemon does -- not UTF-16 units. */
export function runeCount(text: string): number {
  return Array.from(text).length;
}

/** Cuts text to at most max runes, never splitting a surrogate pair (an emoji is one character). */
export function clampRunes(text: string, max = DENY_REASON_MAX): string {
  return Array.from(text).slice(0, max).join('');
}

/** The counter state under the reason field: hidden until DENY_REASON_COUNTER_FROM runes, flagged at the cap. */
export function denyReasonCounter(text: string): { shown: boolean; used: number; max: number; atLimit: boolean } {
  const used = runeCount(text);
  return { shown: used >= DENY_REASON_COUNTER_FROM, used, max: DENY_REASON_MAX, atLimit: used >= DENY_REASON_MAX };
}

/**
 * The deny reason as run.respondPermission takes it: the trimmed text,
 * cut at the daemon's cap (clampRunes); undefined when blank (in which
 * case no `reason` key goes out at all).
 */
export function denyReasonParam(text: string): string | undefined {
  const trimmed = text.trim();
  return trimmed.length === 0 ? undefined : clampRunes(trimmed);
}

/**
 * The permission card's tap dispatch: only a reject-kind option carries
 * the deny reason (denyReasonParam of the field's text -- undefined when
 * blank); every other kind calls back with exactly the two old arguments.
 */
export function dispatchPermissionTap(
  onRespond: (requestId: string, optionId: string, reason?: string) => void,
  requestId: string,
  optionId: string,
  kind: string,
  reasonText: string,
): void {
  if (kind.startsWith('reject')) onRespond(requestId, optionId, denyReasonParam(reasonText));
  else onRespond(requestId, optionId);
}

/**
 * The tap flow: optimistically resolve (so the UI disables immediately),
 * then run.respondPermission against the request's own run. A rejection
 * rolls back via chooseFailed -- which is a no-op if a permission_resolved
 * event already landed authoritatively. The error surfaces inline through
 * the board's state, so nothing is rethrown.
 */
export async function respondToPermission(
  conn: RelayConnection,
  board: PermissionBoard,
  requestId: string,
  optionId: string,
  reason?: string,
): Promise<void> {
  const req = board.list().find((r) => r.requestId === requestId);
  if (!req || req.status !== 'pending') return;
  board.choose(requestId, optionId);
  try {
    await respondPermission(conn, req.runId, requestId, optionId, reason);
  } catch (e) {
    board.chooseFailed(requestId, optionId, e instanceof Error ? e.message : String(e));
  }
}

/**
 * The scoped tap: allow this request with its single-allow option and save it as a project grant. Optimistic like
 * respondToPermission (the card resolves at once) and rolled back the same way when the daemon refuses (a runner
 * without its opt-in, a request that was not offered, one already answered): the refusal shows inline.
 */
export async function respondToPermissionAlways(
  conn: RelayConnection,
  board: PermissionBoard,
  requestId: string,
  allowProjectCode: boolean,
): Promise<void> {
  const req = board.list().find((r) => r.requestId === requestId);
  if (!req || req.status !== 'pending') return;
  const allow = req.options.find((o) => o.kind === 'allow_once');
  if (!allow || !req.detail?.grant || req.detail.gitRule) return;
  board.choose(requestId, allow.id);
  try {
    await answerPermissionAlways(conn, req.runId, requestId, allow.id, allowProjectCode);
  } catch (e) {
    board.chooseFailed(requestId, allow.id, e instanceof Error ? e.message : String(e));
  }
}
