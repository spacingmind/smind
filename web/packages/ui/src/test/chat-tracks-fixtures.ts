import { buildAgentMonitoring } from "@/lib/agent-monitoring";
import {
  childTrack,
  UNAVAILABLE_TRACKS,
  type WorkTrack,
} from "@/lib/chat-tracks";
import type { TaskTreeNode } from "@/lib/task-lineage";
import type { Task } from "@/lib/types";

export const TRACK_TASK: Task = {
  ID: 1,
  WorkspaceID: 1,
  SpaceID: null,
  Title: "Implement search indexing",
  Status: "active",
  WorktreePath: "/fixture/worktree",
  Branch: "fixture/search",
  CreatedAt: "2026-12-04T00:00:00Z",
  UpdatedAt: "2026-12-04T00:00:00Z",
  ArchivedAt: null,
  inPlace: false,
};
const usage = {
  runs: 0,
  inputTokens: null,
  outputTokens: null,
  cacheReadTokens: null,
  cacheWriteTokens: null,
  reasoningTokens: null,
  costUsd: null,
};
export function trackNode(
  id: number,
  state: TaskTreeNode["run"]["state"],
  title: string,
): TaskTreeNode {
  return {
    id,
    parentId: id === 1 ? null : 1,
    workspaceId: 1,
    title,
    depth: id === 1 ? 0 : 1,
    taskStatus: "active",
    tier: "coder",
    childCount: 0,
    run: {
      state,
      runningRunIds: state === "running" ? [`run-${id}`] : [],
      pendingPermissions: state === "waiting_permission" ? 1 : 0,
    },
    counts: { running: 0, waitingPermission: 0, failed: 0, done: 0, idle: 0 },
    usage: { own: usage, subtree: usage, archivedDescendants: 0 },
  };
}
export const TRACK_NODES = [
  trackNode(1, "running", TRACK_TASK.Title),
  trackNode(2, "running", "Index source files"),
  trackNode(3, "running", "Measure query latency"),
  trackNode(4, "error", "Review migration safety"),
  trackNode(5, "waiting_permission", "Verify production fixtures"),
  trackNode(6, "done", "Define search contract"),
];
export function fixtureTracks(populated = false): WorkTrack[] {
  const model = buildAgentMonitoring({
    tree: { nodes: TRACK_NODES, truncated: false },
    profiles: [],
    runs: [],
    now: 0,
  });
  return [
    childTrack(model, 1, "ready"),
    ...(populated
      ? ([
          {
            category: "provider",
            label: "Provider subagents",
            state: "ready",
            summary: "1 done",
            rows: [
              {
                key: "fixture-provider",
                title: "Review index implementation",
                status: "done",
                detail:
                  "Fixture · read-only observed output. Index review complete.",
              },
            ],
          },
          {
            category: "background",
            label: "Background work",
            state: "ready",
            summary: "1 command · 1 watch",
            rows: [
              {
                key: "fixture-job",
                title: "Search benchmark",
                status: "running command",
                detail: "Fixture · wakes this chat on completion",
              },
              {
                key: "fixture-watch",
                title: "Observe CI checks",
                status: "passive watch",
                detail: "Fixture · does not wake this chat",
              },
            ],
          },
          {
            category: "todos",
            label: "Todos",
            state: "ready",
            summary: "1/3 completed",
            rows: [
              {
                key: "fixture-todo",
                title: "Verify ranking stability",
                status: "current",
                detail: "Fixture · explicit structured report",
              },
            ],
          },
        ] as WorkTrack[])
      : UNAVAILABLE_TRACKS),
  ];
}
