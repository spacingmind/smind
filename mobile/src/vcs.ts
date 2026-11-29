import type { Task, Workspace } from './api';

export const IN_PLACE_NOTE = "Runs directly in your folder. Changes can't be undone yet.";
export const NO_GIT_FOLDER_NOTE = "This folder isn't a git repository. sMind runs tasks directly in it, and changes can't be undone yet.";

export function workspaceHasGit(workspace: Pick<Workspace, 'vcs'>): boolean {
  return workspace.vcs !== 'none';
}

export function taskHasGit(task: Pick<Task, 'inPlace'>): boolean {
  return task.inPlace !== true;
}

export function newTaskNote(workspace: Pick<Workspace, 'vcs'> | null | undefined): string | null {
  return workspace && !workspaceHasGit(workspace) ? NO_GIT_FOLDER_NOTE : null;
}

export function taskNote(task: Pick<Task, 'inPlace'> | null | undefined): string | null {
  return task && !taskHasGit(task) ? IN_PLACE_NOTE : null;
}
