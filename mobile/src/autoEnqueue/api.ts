// api.ts is the auto-enqueue client surface of the mobile app (#1420, #1647): list the workspaces, read each
// one's setting and turn it on or off. The daemon refuses agents on the write; a paired phone is the Human.

import { listWorkspaces, Workspace } from '../api';
import { RelayConnection } from '../relay/RelayConnection';
import { WorkspaceAutoEnqueue } from './types';

/** Every RPC this module may send. */
export const AUTO_ENQUEUE_METHODS = ['workspace.list', 'workspace.autoEnqueue.get', 'workspace.autoEnqueue.set'] as const;

/** The workspaces that can have pull requests: a folder with no git (vcs "none") has nothing to queue. */
export async function fetchGitWorkspaces(conn: RelayConnection): Promise<Workspace[]> {
  const list = await listWorkspaces(conn);
  return Array.isArray(list) ? list.filter((w) => w.vcs !== 'none') : [];
}

export async function fetchAutoEnqueue(conn: RelayConnection, workspaceId: number): Promise<WorkspaceAutoEnqueue> {
  return normalize(await conn.call('workspace.autoEnqueue.get', { workspaceId }), workspaceId);
}

export async function setAutoEnqueue(conn: RelayConnection, workspaceId: number, enabled: boolean): Promise<WorkspaceAutoEnqueue> {
  return normalize(await conn.call('workspace.autoEnqueue.set', { workspaceId, enabled }), workspaceId);
}

/** A malformed answer reads as the daemon default (on), never as a crash. */
function normalize(raw: unknown, workspaceId: number): WorkspaceAutoEnqueue {
  const res = (raw ?? {}) as Partial<WorkspaceAutoEnqueue>;
  const fallback = typeof res.default === 'boolean' ? res.default : true;
  const s = res.setting;
  return {
    setting: {
      workspaceId,
      enabled: typeof s?.enabled === 'boolean' ? s.enabled : fallback,
      set: s?.set === true,
      ...(typeof s?.updatedBy === 'string' ? { updatedBy: s.updatedBy } : {}),
      ...(typeof s?.updatedAt === 'string' ? { updatedAt: s.updatedAt } : {}),
    },
    default: fallback,
    ...(typeof res.integrationBranch === 'string' && res.integrationBranch !== '' ? { integrationBranch: res.integrationBranch } : {}),
  };
}
