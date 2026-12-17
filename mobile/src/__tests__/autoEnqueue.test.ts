// autoEnqueue.test.ts (#1647): the auto-enqueue client sends only its three RPCs, lists git workspaces only,
// degrades a malformed answer to the daemon default, and the note says on/off/default and the branch.

import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { fakeConnection } from './pluginFixtures';
import { AUTO_ENQUEUE_METHODS, fetchAutoEnqueue, fetchGitWorkspaces, setAutoEnqueue } from '../autoEnqueue/api';
import { autoEnqueueNote } from '../autoEnqueue/view';
import { AUTO_ENQUEUE_HREF } from '../navigation/routes';

const ROOT = join(__dirname, '..', '..');
const ws = (ID: number, vcs?: 'git' | 'none') => ({ ID, Path: `/p${ID}`, Title: `W${ID}`, CreatedAt: '', UpdatedAt: '', ...(vcs ? { vcs } : {}) });

describe('auto-enqueue client', () => {
  it('lists git workspaces only and sends only its methods', async () => {
    const { conn, calls } = fakeConnection((method, params) => {
      if (method === 'workspace.list') return [ws(1, 'git'), ws(2, 'none'), ws(3)];
      if (method === 'workspace.autoEnqueue.get') return { setting: { workspaceId: 1, enabled: true, set: false }, default: true, integrationBranch: 'develop' };
      if (method === 'workspace.autoEnqueue.set') return { setting: { workspaceId: 1, enabled: (params as { enabled: boolean }).enabled, set: true }, default: true };
      throw new Error(`unexpected ${method}`);
    });
    expect((await fetchGitWorkspaces(conn)).map((w) => w.ID)).toEqual([1, 3]);
    expect(await fetchAutoEnqueue(conn, 1)).toEqual({ setting: { workspaceId: 1, enabled: true, set: false }, default: true, integrationBranch: 'develop' });
    expect((await setAutoEnqueue(conn, 1, false)).setting).toEqual({ workspaceId: 1, enabled: false, set: true });
    expect(calls).toContainEqual(['workspace.autoEnqueue.set', { workspaceId: 1, enabled: false }]);
    expect(calls.every(([m]) => (AUTO_ENQUEUE_METHODS as readonly string[]).includes(m))).toBe(true);
  });

  it('a malformed answer reads as the daemon default', async () => {
    const { conn } = fakeConnection(() => null);
    expect(await fetchAutoEnqueue(conn, 4)).toEqual({ setting: { workspaceId: 4, enabled: true, set: false }, default: true });
    expect(await fetchGitWorkspaces(conn)).toEqual([]);
  });
});

describe('auto-enqueue note', () => {
  it('says on, off, default and the integration branch', () => {
    expect(autoEnqueueNote({ setting: { workspaceId: 1, enabled: true, set: false }, default: true, integrationBranch: 'develop' })).toBe(
      'On (default). A validated pull request into develop is queued by itself.',
    );
    expect(autoEnqueueNote({ setting: { workspaceId: 1, enabled: true, set: true }, default: true })).toBe('On. A validated pull request is queued by itself.');
    expect(autoEnqueueNote({ setting: { workspaceId: 1, enabled: false, set: true }, default: true })).toBe('Off. Pull requests wait for you to queue them.');
  });
});

describe('auto-enqueue route', () => {
  it('is a guarded app route reached from the inbox', () => {
    expect(AUTO_ENQUEUE_HREF).toBe('/auto-enqueue');
    const layout = readFileSync(join(ROOT, 'app', '_layout.tsx'), 'utf8');
    expect(layout.slice(layout.indexOf("guard={gate === 'app'}"))).toContain('name="auto-enqueue"');
    expect(readFileSync(join(ROOT, 'app', 'inbox.tsx'), 'utf8')).toContain('router.push(AUTO_ENQUEUE_HREF)');
    const screen = readFileSync(join(ROOT, 'src', 'screens', 'AutoEnqueueScreen.tsx'), 'utf8');
    expect(screen).not.toMatch(/dangerouslySetInnerHTML|WebView|Linking\.openURL|\beval\s*\(/);
  });
});
