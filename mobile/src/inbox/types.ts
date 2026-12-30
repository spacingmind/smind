// Wire shapes of the inbox.* RPCs (ADR-0045 section 5): the daemon's derived Human inbox. Every string is
// daemon-provided and only ever drawn as plain <Text>.

export type InboxKind = 'permission' | 'question' | 'host_pair' | 'host_down' | 'host_refused' | 'verdict' | 'stall' | 'run_failed' | 'goal_decision';
export type InboxState = 'new' | 'seen' | 'snoozed' | 'resolved';
export type InboxAttention = 'high' | 'normal';

export interface InboxLinks {
  taskId?: number;
  runId?: string;
  permissionRequestId?: string;
  /** The agent question a question row is about (ADR-0055). */
  questionRequestId?: string;
  validationId?: number;
  /** The host a host_* row is about (fleet links, ADR-0048 S9). */
  hostId?: string;
  /** The goal and the decision a goal_decision row is about (#1579). */
  goalId?: number;
  goalDecisionId?: number;
}

export interface InboxItem {
  key: string;
  kind: InboxKind;
  taskId?: number;
  title: string;
  summary: string;
  /** RFC 3339. */
  createdAt: string;
  state: InboxState;
  snoozedUntil?: string;
  attention: InboxAttention;
  links: InboxLinks;
  /**
   * A goal_decision row's kind (cancel_window, draft_approval, ...). The phone answers one kind only: it cancels a call
   * a standing rule holds in its cancel window (#1588).
   */
  subKind?: string;
}

export interface InboxCount {
  total: number;
  unseen: number;
  byKind: Partial<Record<InboxKind, number>>;
}

export const INBOX_CHANGED_TOPIC = 'inbox.changed';
