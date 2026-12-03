import { RpcError } from "@/lib/ws-client";
import type { Task, Workspace } from "@/lib/types";

export function workspaceHasGit(workspace: Pick<Workspace, "vcs">): boolean {
  return workspace.vcs !== "none";
}

export function taskHasGit(task: Pick<Partial<Task>, "inPlace" | "worktreeMode">): boolean {
  return !task.inPlace && task.worktreeMode !== "none";
}

/** A stale git read can race a workspace refresh; it needs no error banner. */
export function isNotTracked(error: unknown): boolean {
  return error instanceof RpcError && error.code === "not_tracked";
}
