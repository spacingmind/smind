import type { Task, Workspace } from "@/lib/types";

export function workspaceHasGit(workspace: Pick<Workspace, "vcs">): boolean {
  return workspace.vcs !== "none";
}

export function taskHasGit(task: Pick<Task, "inPlace">): boolean {
  return !task.inPlace;
}
