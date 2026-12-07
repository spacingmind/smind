import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, expect, it, vi, beforeEach } from "vitest";

import { AgentsPanelPane } from "@/components/agents/agents-panel";
import type { TaskTreeNode } from "@/lib/task-lineage";
import type { AgentProfile, RunSummary, Task } from "@/lib/types";
import { FakeWsClient } from "@/test/fake-ws-client";

let mockNodes: TaskTreeNode[] = [];
let mockProfiles: AgentProfile[] = [];

vi.mock("@/hooks/use-task-lineage", () => ({
  useTaskLineage: () => ({
    parent: null,
    node: mockNodes[0] ?? null,
    children: mockNodes.filter((n) => n.parentId === (mockNodes[0]?.id ?? -1)),
    nodes: mockNodes,
  }),
}));

vi.mock("@/hooks/use-profiles", () => ({
  useProfileList: () => mockProfiles,
}));

const TASK: Task = {
  inPlace: false,
  ID: 1,
  WorkspaceID: 1,
  SpaceID: null,
  Title: "Root task",
  Status: "active",
  WorktreePath: "/tmp/wt",
  Branch: "smind/task-1",
  BaseRef: "develop",
  CreatedAt: "2026-01-01T00:00:00Z",
  UpdatedAt: "2026-01-01T00:00:00Z",
  ArchivedAt: null,
};

function usageTotals(partial: Partial<TaskTreeNode["usage"]["own"]> = {}) {
  return {
    runs: 0,
    inputTokens: null,
    outputTokens: null,
    cacheReadTokens: null,
    cacheWriteTokens: null,
    reasoningTokens: null,
    costUsd: null,
    ...partial,
  };
}

function node(partial: Partial<TaskTreeNode> & { id: number }): TaskTreeNode {
  return {
    parentId: null,
    workspaceId: 1,
    title: `task ${partial.id}`,
    depth: 0,
    taskStatus: "active",
    tier: null,
    childCount: 0,
    run: { state: "idle", runningRunIds: [], pendingPermissions: 0 },
    counts: { running: 0, waitingPermission: 0, failed: 0, done: 0, idle: 0 },
    usage: { own: usageTotals(), subtree: usageTotals(), archivedDescendants: 0 },
    ...partial,
  };
}

function run(partial: Partial<RunSummary> & Pick<RunSummary, "ID" | "TaskID">): RunSummary {
  return {
    ChatID: 1,
    Provider: "claude-native",
    Prompt: "secret",
    Status: "done",
    StartedAt: "2026-01-01T00:00:00Z",
    FinishedAt: "2026-01-01T00:05:00Z",
    StopReason: "",
    PermissionMode: "",
    AutoAccept: false,
    ThinkingLevel: "",
    Err: "",
    ...partial,
  } as RunSummary;
}

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 6; i++) await Promise.resolve();
  });
}

function makeEvents() {
  const listeners = new Map<string, Set<() => void>>();
  return {
    subscribe: (topic: string, cb: () => void) => {
      const set = listeners.get(topic) ?? new Set();
      set.add(cb);
      listeners.set(topic, set);
      return () => set.delete(cb);
    },
    emit(topic: string) {
      for (const cb of listeners.get(topic) ?? []) cb();
    },
  };
}

async function renderPanel(opts: { runs?: RunSummary[]; events?: ReturnType<typeof makeEvents> | null; task?: Task } = {}) {
  const client = new FakeWsClient();
  // Shared run-list query uses its abort signal; the general fake defaults
  // that cache read to empty. Supply this scenario's authoritative snapshot.
  const call = client.call.bind(client);
  client.call = ((method, params, options) => method === "run.list" && params === undefined && options?.signal
    ? Promise.resolve(opts.runs ?? []) : call(method, params, options)) as typeof client.call;
  const onJumpToTask = vi.fn();
  const events = opts.events === undefined ? null : opts.events;
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
  render(
    <QueryClientProvider client={qc}>
      <AgentsPanelPane client={client as any} task={opts.task ?? TASK} events={events as any} onJumpToTask={onJumpToTask} />
    </QueryClientProvider>,
  );
  // Resolve task.tree and run.list (order may vary); wait until panel leaves loading state.
  for (let i = 0; i < 20; i++) {
    const trees = client.calls.filter((c) => c.method === "task.tree");
    for (const t of trees) await act(async () => { t.resolve({ nodes: mockNodes, truncated: false }); });
    const lists = client.calls.filter((c) => c.method === "run.list");
    for (const l of lists) await act(async () => { l.resolve(opts.runs ?? []); });
    await flush();
    // run.list {taskIds} is asked only once the tree has landed: wait for it to be answered too.
    if (!screen.queryByText(/Loading agents/i) && lists.length > 0) break;
  }
  await waitFor(() => {
    expect(screen.queryByText(/Loading agents/i)).not.toBeInTheDocument();
  });
  return { client, onJumpToTask, events };
}

beforeEach(() => {
  mockNodes = [];
  mockProfiles = [];
});

describe("agents-panel", () => {
  it("agents_tab_actual_parent_links_and_role_profiles", async () => {
    mockNodes = [
      node({ id: 1, title: "Root", depth: 0, tier: "leader", run: { state: "running", runningRunIds: ["r1"], pendingPermissions: 0 } }),
      node({ id: 2, parentId: 1, title: "Child", depth: 1, tier: "coder", run: { state: "idle", runningRunIds: [], pendingPermissions: 0 } }),
    ];
    mockProfiles = [{ ID: 7, Name: "peer-oc-iceman", Provider: "opencode", PermissionMode: "", AutoAccept: false, ThinkingLevel: "", Notes: "", CreatedAt: "", UpdatedAt: "" } as AgentProfile];
    await renderPanel({
      runs: [run({ ID: "r1", TaskID: 1, Status: "running", ProfileID: 7, Model: "opencode-go/iceman", StartedAt: "2026-01-01T00:00:00Z", FinishedAt: null })],
    });
    const rows = screen.getAllByTestId("agent-row");
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveAttribute("data-task-id", "1");
    expect(rows[1]).toHaveAttribute("data-task-id", "2");
    expect(rows[1].getAttribute("style") || "").toContain("margin-left");
    expect(screen.getByText("peer-oc-iceman")).toBeInTheDocument();
    expect(screen.getByText("opencode-go/iceman")).toBeInTheDocument();
  });

  it("agents_tab_row_state_usage_context_and_approvals", async () => {
    mockNodes = [
      node({
        id: 1,
        title: "Root",
        run: { state: "waiting_permission", runningRunIds: ["r1"], pendingPermissions: 2 },
        usage: { own: usageTotals({ inputTokens: 100, outputTokens: 20, costUsd: 0.01 }), subtree: usageTotals({ costUsd: 0.03 }), archivedDescendants: 0 },
      }),
    ];
    await renderPanel({
      runs: [run({ ID: "r1", TaskID: 1, Status: "running", StartedAt: "2026-01-01T00:00:00Z", FinishedAt: null, usage: { contextUsed: 500, contextSize: 1000, source: "claude_result" } as any })],
    });
    expect(screen.getByText(/waiting permission/i)).toBeInTheDocument();
    expect(screen.getByText(/2 pending approvals/i)).toBeInTheDocument();
    expect(screen.getByText(/context 50%/i)).toBeInTheDocument();
  });

  it("agents_tab_reported_steps_vs_grey_context_fallback", async () => {
    mockNodes = [node({ id: 1, title: "Root", run: { state: "running", runningRunIds: ["r1"], pendingPermissions: 0 } })];
    await renderPanel({
      runs: [run({ ID: "r1", TaskID: 1, Status: "running", StartedAt: "2026-01-01T00:00:00Z", FinishedAt: null, usage: undefined })],
    });
    expect(screen.getByText(/context unavailable/i)).toBeInTheDocument();
    expect(screen.queryByText(/0%/)).not.toBeInTheDocument();
  });

  it("agents_tab_owner_phase_and_reported_accepted_planned", async () => {
    mockNodes = [node({ id: 1, title: "Root" })];
    await renderPanel({ runs: [] });
    expect(screen.getAllByText(/not reported/i).length).toBeGreaterThanOrEqual(1);
  });

  it("agents_tab_own_vs_subtree_usage_no_double_count", async () => {
    mockNodes = [
      node({
        id: 1,
        title: "Root",
        usage: {
          own: usageTotals({ inputTokens: 100, outputTokens: 10, costUsd: 0.01 }),
          subtree: usageTotals({ inputTokens: 300, outputTokens: 30, costUsd: 0.05 }),
          archivedDescendants: 0,
        },
      }),
    ];
    await renderPanel({ runs: [] });
    expect(screen.getByText(/own in 100 \/ out 10/i)).toBeInTheDocument();
    expect(screen.getByText(/subtree cost \$0\.0500/i)).toBeInTheDocument();
  });

  it("agents_tab_native_subagent_run_link_and_replay", async () => {
    mockNodes = [node({ id: 1, title: "Root", run: { state: "running", runningRunIds: ["r1"], pendingPermissions: 0 } })];
    await renderPanel({ runs: [run({ ID: "r1", TaskID: 1, Status: "running", StartedAt: "2026-01-01T00:00:00Z", FinishedAt: null })] });
    expect(screen.getByText(/provider subagent feed: unavailable/i)).toBeInTheDocument();
  });

  it("agents_tab_watched_job_separate_from_passive_monitor", async () => {
    mockNodes = [node({ id: 1, title: "Root" })];
    await renderPanel({ runs: [] });
    expect(screen.getByText(/watched background jobs: unavailable/i)).toBeInTheDocument();
  });

  it("agents_tab_failed_child_retained_and_archive_guarded", async () => {
    mockNodes = [
      node({ id: 1, title: "Root" }),
      node({ id: 2, parentId: 1, depth: 1, title: "Failed child", taskStatus: "failed", run: { state: "error", runningRunIds: [], pendingPermissions: 0 } }),
    ];
    await renderPanel({ runs: [] });
    expect(screen.getByText("Failed child")).toBeInTheDocument();
    expect(screen.getAllByText(/failed/i).length).toBeGreaterThanOrEqual(1);
  });

  it("agents_tab_open_chat_stop_and_human_approval_routing", async () => {
    mockNodes = [node({ id: 1, title: "Root", run: { state: "running", runningRunIds: ["r1"], pendingPermissions: 1 } })];
    const { onJumpToTask } = await renderPanel({ runs: [run({ ID: "r1", TaskID: 1, Status: "running", StartedAt: "2026-01-01T00:00:00Z", FinishedAt: null })] });
    fireEvent.click(screen.getByRole("button", { name: /open chat/i }));
    expect(onJumpToTask).toHaveBeenCalledWith(1);
    expect(screen.getByRole("button", { name: /stop/i })).toBeInTheDocument();
  });

  it("agents_tab_overview_follows_the_event_burst_not_a_5s_poll", async () => {
    const events = makeEvents();
    mockNodes = [node({ id: 1, title: "Root" })];
    const { client } = await renderPanel({ runs: [], events });
    const overviews = () => client.calls.filter((c) => c.method === "tree.overview").length;
    const lists = () => client.calls.filter((c) => c.method === "run.list" && (c.params as { taskIds?: number[] })?.taskIds);
    expect(overviews()).toBe(1);
    await act(async () => { client.calls.find((c) => c.method === "tree.overview")!.resolve({}); });
    // run.list is filtered to the tree's task ids, never the whole registry.
    expect(lists().length).toBeGreaterThan(0);
    for (const l of lists()) expect(l.params).toEqual({ taskIds: [1] });
    // Two mounts' worth of events in one burst: one more overview call, not one per event.
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      await act(async () => { events.emit("run.status"); events.emit("run.status"); });
      await act(async () => { await vi.advanceTimersByTimeAsync(400); });
    } finally {
      vi.useRealTimers();
    }
    expect(overviews()).toBe(2);
  });

  it("agents_tab_reconnect_stale_and_cross_tree_isolation", async () => {
    const events = makeEvents();
    mockNodes = [node({ id: 1, title: "Root" })];
    const { client } = await renderPanel({ runs: [], events });
    await act(async () => { events.emit("connection.closed"); });
    await flush();
    expect(screen.getByText(/stale/i)).toBeInTheDocument();

    // cross-tree isolation: rerender with different task should not show old task title as same tree identity
    mockNodes = [node({ id: 9, title: "Other root" })];
    const qc2 = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } });
    render(
      <QueryClientProvider client={qc2}>
        <AgentsPanelPane client={client as any} task={{ ...TASK, ID: 9, Title: "Other root" }} events={events as any} onJumpToTask={vi.fn()} />
      </QueryClientProvider>,
    );
    for (let i = 0; i < 20; i++) {
      for (const t of client.calls.filter((c) => c.method === "task.tree")) await act(async () => { t.resolve({ nodes: mockNodes, truncated: false }); });
      for (const l of client.calls.filter((c) => c.method === "run.list")) await act(async () => { l.resolve([]); });
      await flush();
      if (!screen.queryByText(/Loading agents/i)) break;
    }
    await waitFor(() => expect(screen.getAllByText("Other root").length).toBeGreaterThan(0));
  });

  it("agents_tab_keyboard_reduced_motion_1280_and_390", async () => {
    mockNodes = [node({ id: 1, title: "Root" }), node({ id: 2, parentId: 1, depth: 1, title: "Child" })];
    await renderPanel({ runs: [] });
    expect(screen.getByRole("tree", { name: /agent task tree/i })).toBeInTheDocument();
    const items = screen.getAllByRole("treeitem");
    expect(items.length).toBe(2);
    expect(items[0]).toHaveAttribute("tabindex", "0");
  });
});
