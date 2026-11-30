import { expect, it, vi } from 'vitest';
import { createTask, getTask } from '../api';
import type { Task } from '../api';
import type { RelayConnection } from '../relay/RelayConnection';
import { IN_PLACE_NOTE, NO_GIT_FOLDER_NOTE, newTaskNote, taskHasGit, taskNote, workspaceHasGit } from '../vcs';

function fakeConnection(result: unknown = {}) {
  const call = vi.fn(async () => result);
  return { conn: { call } as unknown as RelayConnection, call };
}

it('workspaceHasGit and taskHasGit default to git', () => {
  expect(workspaceHasGit({ vcs: 'none' })).toBe(false);
  expect(workspaceHasGit({ vcs: 'git' })).toBe(true);
  expect(workspaceHasGit({})).toBe(true);
  expect(taskHasGit({ inPlace: true })).toBe(false);
  expect(taskHasGit({ inPlace: false })).toBe(true);
  expect(taskHasGit({})).toBe(true);
});

it('createTask drops the start mode for a folder without git', async () => {
  const { conn, call } = fakeConnection();
  await createTask(conn, { workspaceId: 3, title: 'Task', start: { kind: 'branch', name: 'x' }, vcs: 'none' });
  expect(call).toHaveBeenCalledExactlyOnceWith('task.create', { workspaceId: 3, title: 'Task' });
});

it('createTask keeps the start mode for a git workspace', async () => {
  const { conn, call } = fakeConnection();
  for (const vcs of ['git', undefined] as const) {
    await createTask(conn, { workspaceId: 3, title: 'Task', start: { kind: 'branch', name: 'x' }, vcs });
  }
  expect(call).toHaveBeenCalledTimes(2);
  expect(call).toHaveBeenNthCalledWith(1, 'task.create', { workspaceId: 3, title: 'Task', branch: 'x' });
  expect(call).toHaveBeenNthCalledWith(2, 'task.create', { workspaceId: 3, title: 'Task', branch: 'x' });
});

it('new task note only for a workspace without git', () => {
  expect(newTaskNote({ vcs: 'none' })).toBe(NO_GIT_FOLDER_NOTE);
  expect(newTaskNote({ vcs: 'git' })).toBeNull();
  expect(newTaskNote({})).toBeNull();
});

it('task note only for an in place task', () => {
  expect(taskNote({ inPlace: true })).toBe(IN_PLACE_NOTE);
  expect(taskNote({ inPlace: false })).toBeNull();
  expect(taskNote({})).toBeNull();
  expect(taskNote(null)).toBeNull();
  expect(taskNote(undefined)).toBeNull();
});

it('getTask calls task get', async () => {
  const result: Task = { ID: 7, WorkspaceID: 3, SpaceID: null, Title: 'Task', Status: 'created', CreatedAt: '', UpdatedAt: '', inPlace: true };
  const { conn, call } = fakeConnection(result);
  const task: Task = await getTask(conn, 7);
  expect(call).toHaveBeenCalledExactlyOnceWith('task.get', { id: 7 });
  expect(task).toBe(result);
});
