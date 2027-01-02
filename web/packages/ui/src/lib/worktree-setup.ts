import type {
  DevScript,
  Task,
  Workspace,
  WorkspaceAutoEnqueue,
  WorkspaceDefaultBase,
  WorkspaceReadiness,
  WorkspaceWithScripts,
} from "@/lib/types";
import type { WsClientLike } from "@/lib/ws-client";

/** Loads a workspace including its setup/teardown script text (workspace.get is the only method that returns it, ADR-0024). */
export function getWorkspaceScripts(client: WsClientLike, workspaceId: number): Promise<WorkspaceWithScripts> {
  return client.call<WorkspaceWithScripts>("workspace.get", { id: workspaceId });
}

/** Saves the scripts; an empty string clears one (workspace.setScripts keeps a script only when its key is omitted). */
export function setWorkspaceScripts(
  client: WsClientLike,
  workspaceId: number,
  scripts: { setupScript: string; teardownScript: string; devScripts: DevScript[] },
): Promise<Workspace> {
  return client.call<Workspace>("workspace.setScripts", { workspaceId, ...scripts });
}

/** Loads the workspace's effective default base branch (ADR-0039): the stored override, or the auto-detected ref when none. */
export function getWorkspaceDefaultBase(client: WsClientLike, workspaceId: number): Promise<WorkspaceDefaultBase> {
  return client.call<WorkspaceDefaultBase>("workspace.defaultBase", { workspaceId });
}

/** Sets/clears the default base override ("" clears, back to auto-detect); resolves with the state after the change. */
export function setWorkspaceDefaultBase(
  client: WsClientLike,
  workspaceId: number,
  branch: string,
): Promise<WorkspaceDefaultBase> {
  return client.call<WorkspaceDefaultBase>("workspace.setDefaultBase", { workspaceId, branch });
}

/** Re-runs the workspace's setup script on a finished task; resolves with the task, already back in "running". */
export function retryTaskSetup(client: WsClientLike, taskId: number): Promise<Task> {
  return client.call<Task>("task.retrySetup", { id: taskId });
}

/** Runs the static agent-readiness check of the workspace's repo (workspace.readiness; read-only, recomputed each call). */
export function getWorkspaceReadiness(client: WsClientLike, workspaceId: number): Promise<WorkspaceReadiness> {
  return client.call<WorkspaceReadiness>("workspace.readiness", { workspaceId });
}

/** Reads whether the daemon queues this workspace's validated pull requests by itself (#1420). */
export function getWorkspaceAutoEnqueue(client: WsClientLike, workspaceId: number): Promise<WorkspaceAutoEnqueue> {
  return client.call<WorkspaceAutoEnqueue>("workspace.autoEnqueue.get", { workspaceId });
}

/** Turns auto-enqueue on or off for one workspace (#1647); the daemon refuses agents. */
export function setWorkspaceAutoEnqueue(
  client: WsClientLike,
  workspaceId: number,
  enabled: boolean,
): Promise<WorkspaceAutoEnqueue> {
  return client.call<WorkspaceAutoEnqueue>("workspace.autoEnqueue.set", { workspaceId, enabled });
}
