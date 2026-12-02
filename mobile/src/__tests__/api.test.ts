// api.test.ts exercises the screen-facing data functions against a fake
// RelayConnection (the plan's Item 2 Test Scenarios: real-data rendering
// from a harness-backed connection is covered by the integration suite;
// here we cover empty-workspace state, call-failure error state, and
// refresh re-using the one connection with no second admit/handshake --
// the fake records every method that goes out).

import { describe, expect, it } from 'vitest';
import { defaultChatId, fetchOverview, fetchTaskTree, listWorkspaces, revealPermissionHeredoc, revealToolHeredoc, startRunWhenBusy, stopRun } from '../api';
import { CloseableStream, RelayConnection } from '../relay/RelayConnection';
import { PairingOffer } from '../relay/pairing';

const dummyOffer: PairingOffer = {
  daemonId: '',
  publicKey: new Uint8Array(),
  relay: '',
  relayFingerprint: '',
  secret: new Uint8Array(),
  workspaceId: '',
};

/** A RelayConnection whose call() is fully scripted per test, recording traffic. */
function fakeConnection(handler: (method: string, params: unknown) => unknown): { conn: RelayConnection; calls: Array<[string, unknown]> } {
  const calls: Array<[string, unknown]> = [];
  const conn = new RelayConnection(dummyOffer, { close: () => {} }, {} as never);
  (conn as unknown as { call: (m: string, p?: unknown) => Promise<unknown> }).call = (method: string, params?: unknown) => {
    calls.push([method, params]);
    return Promise.resolve().then(() => handler(method, params));
  };
  return { conn, calls };
}

describe('listWorkspaces / fetchOverview', () => {
  it('returns workspaces and the per-workspace spaces+tasks from their wire shapes', async () => {
    const { conn, calls } = fakeConnection((method, params) => {
      switch (method) {
        case 'workspace.list':
          return [{ ID: 3, Path: '/repo', Title: 'main', CreatedAt: '', UpdatedAt: '' }];
        case 'space.list':
          if ((params as { workspaceId: number }).workspaceId !== 3) throw new Error('wrong workspace');
          return [{ ID: 7, WorkspaceID: 3, Title: 'bugs', CreatedAt: '', UpdatedAt: '' }];
        case 'task.list':
          return [
            { ID: 11, WorkspaceID: 3, SpaceID: 7, Title: 'fix crash', Status: 'created', CreatedAt: '', UpdatedAt: '' },
            { ID: 12, WorkspaceID: 3, SpaceID: null, Title: 'scratch', Status: 'running', CreatedAt: '', UpdatedAt: '' },
          ];
        default:
          throw new Error(`unexpected method ${method}`);
      }
    });

    const workspaces = await listWorkspaces(conn);
    expect(workspaces.map((w) => w.Title)).toEqual(['main']);

    const { spaces, tasks } = await fetchOverview(conn, 3);
    expect(spaces.map((s) => s.Title)).toEqual(['bugs']);
    expect(tasks.map((t) => t.SpaceID)).toEqual([7, null]);

    expect(calls.map(([m]) => m)).toEqual(['workspace.list', 'space.list', 'task.list']);
  });

  it('refresh re-fetches over the same connection: a second identical load only adds RPC calls, no reconnect path exists', async () => {
    const { conn, calls } = fakeConnection((method) => {
      switch (method) {
        case 'workspace.list':
          return [{ ID: 3, Path: '/repo', Title: 'main', CreatedAt: '', UpdatedAt: '' }];
        case 'space.list':
          return [];
        case 'task.list':
          return [];
        default:
          throw new Error(`unexpected method ${method}`);
      }
    });

    await listWorkspaces(conn); // the initial load's workspace resolution
    await fetchOverview(conn, 3);
    await fetchOverview(conn, 3); // the refresh
    expect(calls.filter(([m]) => m === 'workspace.list')).toHaveLength(1); // resolved once, kept in screen state
    expect(calls.filter(([m]) => m === 'task.list')).toHaveLength(2); // one per load
    expect(calls.filter(([m]) => m === 'space.list')).toHaveLength(2); // one per load
    // Crucially, all of this went out over the SAME conn instance: the
    // fake has no admit/handshake hooks at all, so any implementation
    // that tried to reconnect here would crash instead of pass.
  });

  it('an empty daemon yields empty lists, not an error (empty-workspace state)', async () => {
    const { conn } = fakeConnection((method) => {
      switch (method) {
        case 'workspace.list':
        case 'space.list':
        case 'task.list':
          return [];
        default:
          throw new Error(`unexpected method ${method}`);
      }
    });
    expect(await listWorkspaces(conn)).toEqual([]);
    expect(await fetchOverview(conn, 1)).toEqual({ spaces: [], tasks: [] });
  });

  it('a failed call rejects with the error the screen shows (error + retry state)', async () => {
    const { conn } = fakeConnection(() => {
      throw new Error('relay: connection is closed');
    });
    await expect(listWorkspaces(conn)).rejects.toThrow('relay: connection is closed');

    // Retry after failure: the connection object stays usable, so a
    // subsequent call can succeed (retry actually retries).
    let fail = true;
    const { conn: conn2, calls } = fakeConnection((method) => {
      if (method !== 'workspace.list') throw new Error(`unexpected method ${method}`);
      if (fail) throw new Error('relay: connection is closed');
      return [];
    });
    await expect(listWorkspaces(conn2)).rejects.toThrow('relay: connection is closed');
    fail = false;
    await expect(listWorkspaces(conn2)).resolves.toEqual([]);
    expect(calls).toHaveLength(2);
  });
});

describe('queue wire wrappers (ADR-0021 §9)', () => {
  it('startRunWhenBusy sends whenBusy and returns started for {runId}', async () => {
    const { conn, calls } = fakeConnection((m) => {
      if (m === 'run.start') return { runId: 'r1' };
      throw new Error(`unexpected method ${m}`);
    });
    const result = await startRunWhenBusy(conn, { taskId: 42, provider: 'glm', prompt: 'hi', whenBusy: 'queue' });
    expect(result).toEqual({ kind: 'started', runId: 'r1' });
    expect(calls).toEqual([['run.start', { taskId: 42, provider: 'glm', prompt: 'hi', whenBusy: 'queue' }]]);
  });

  it('startRunWhenBusy returns steered before treating runId as a new run', async () => {
    const { conn } = fakeConnection((m) => {
      if (m === 'run.start') return { steered: true, runId: 'r1', steerId: 's1' };
      throw new Error(`unexpected method ${m}`);
    });
    const result = await startRunWhenBusy(conn, { taskId: 42, provider: 'claude-native', prompt: 'nudge', whenBusy: 'steer' });
    expect(result).toEqual({ kind: 'steered', runId: 'r1', steerId: 's1' });
  });

  it('startRunWhenBusy returns queued for {queued, queueItemId}', async () => {
    const { conn } = fakeConnection((m) => {
      if (m === 'run.start') return { queued: true, queueItemId: 9 };
      throw new Error(`unexpected method ${m}`);
    });
    const result = await startRunWhenBusy(conn, { taskId: 42, provider: 'glm', prompt: 'hi', whenBusy: 'interrupt' });
    expect(result).toEqual({ kind: 'queued', queueItemId: 9 });
  });

  it('startRunWhenBusy omits chatId when none is given', async () => {
    const { conn, calls } = fakeConnection((m) => {
      if (m === 'run.start') return { runId: 'r1' };
      throw new Error(`unexpected method ${m}`);
    });
    await startRunWhenBusy(conn, { taskId: 1, provider: 'glm', prompt: 'x', whenBusy: 'queue' });
    expect(calls[0][1]).not.toHaveProperty('chatId');
    await startRunWhenBusy(conn, { taskId: 1, chatId: 5, provider: 'glm', prompt: 'x', whenBusy: 'queue' });
    expect(calls[1][1]).toMatchObject({ chatId: 5 });
  });

  it('defaultChatId returns the first chat of chat.list including archived', async () => {
    const { conn, calls } = fakeConnection((m) => {
      if (m === 'chat.list') return [{ ID: 3 }, { ID: 4 }];
      throw new Error(`unexpected method ${m}`);
    });
    expect(await defaultChatId(conn, 7)).toBe(3);
    expect(calls).toEqual([['chat.list', { taskId: 7, includeArchived: true }]]);
  });

  it('defaultChatId throws when the task has no chat', async () => {
    const { conn } = fakeConnection((m) => {
      if (m === 'chat.list') return [];
      throw new Error(`unexpected method ${m}`);
    });
    await expect(defaultChatId(conn, 7)).rejects.toThrow('task has no chat');
  });
});

describe('stopRun (run.stop wrapper)', () => {
  it('stopRun sends run.stop with the run id', async () => {
    const { conn, calls } = fakeConnection((m) => {
      if (m === 'run.stop') return {};
      throw new Error(`unexpected method ${m}`);
    });
    await stopRun(conn, 'run-1');
    expect(calls).toEqual([['run.stop', { runId: 'run-1' }]]);
  });

  it('stopRun rejects with the daemon\'s error', async () => {
    const { conn } = fakeConnection(() => {
      throw new Error('run not found');
    });
    await expect(stopRun(conn, 'run-x')).rejects.toThrow('run not found');
  });
});

describe('api: heredoc reveal RPCs', () => {
  it('revealPermissionHeredoc sends permission.revealHeredoc {permissionId, index} and returns the result', async () => {
    const body = { index: 1, bytes: 42, text: 'echo hi', redacted: true, truncated: false };
    const { conn, calls } = fakeConnection((m) => {
      if (m === 'permission.revealHeredoc') return body;
      throw new Error(`unexpected method ${m}`);
    });
    await expect(revealPermissionHeredoc(conn, 'perm-9', 1)).resolves.toEqual(body);
    expect(calls).toEqual([['permission.revealHeredoc', { permissionId: 'perm-9', index: 1 }]]);
  });

  it('revealToolHeredoc sends run.revealToolHeredoc {runId, toolCallId, index} and returns the result', async () => {
    const body = { index: 0, bytes: 120, text: 'SECRET=***', redacted: true, truncated: true };
    const { conn, calls } = fakeConnection((m) => {
      if (m === 'run.revealToolHeredoc') return body;
      throw new Error(`unexpected method ${m}`);
    });
    await expect(revealToolHeredoc(conn, 'run-7', 'call-3', 0)).resolves.toEqual(body);
    expect(calls).toEqual([['run.revealToolHeredoc', { runId: 'run-7', toolCallId: 'call-3', index: 0 }]]);
  });
});

describe('api: fetchTaskTree', () => {
  it('api: fetchTaskTree sends task.tree {taskId} and returns the typed result', async () => {
    const node = { id: 5, parentId: null, workspaceId: 1, title: 'root', depth: 0, taskStatus: 'running', tier: 'supervisor', childCount: 0 };
    const { conn, calls } = fakeConnection(() => ({ nodes: [node], truncated: true }));
    const result = await fetchTaskTree(conn, 5);
    expect(calls).toEqual([['task.tree', { taskId: 5 }]]);
    expect(result.truncated).toBe(true);
    expect(result.nodes.map((n) => n.id)).toEqual([5]);
  });

  it('tolerates a missing nodes array', async () => {
    const { conn } = fakeConnection(() => ({}));
    expect(await fetchTaskTree(conn, 1)).toEqual({ nodes: [], truncated: false });
  });
});
