import { act, render, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, expect, it, vi } from "vitest";

import { TaskBudgetControl } from "@/components/task-budget-control";
import { useAgentMonitoring } from "@/hooks/use-agent-monitoring";
import { useTaskRelations } from "@/hooks/use-task-relations";
import { TRACK_NODES } from "@/test/chat-tracks-fixtures";
import { FakeWsClient } from "@/test/fake-ws-client";
import "@/test/query-scheduler";

vi.mock("@/hooks/use-profiles", () => ({ useProfileList: () => [] }));

function setup() {
  const client = new FakeWsClient();
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
  const listeners = new Map<string, Set<(p: unknown) => void>>();
  const events = {
    subscribe(topic: string, cb: (p: unknown) => void) {
      if (!listeners.has(topic)) listeners.set(topic, new Set());
      listeners.get(topic)!.add(cb);
      return () => listeners.get(topic)!.delete(cb);
    },
  };
  // Debounce timers are created inside the listeners: fake them from the first emit, advance them in settle().
  const emit = (topic: string, payload?: unknown) => {
    if (!vi.isFakeTimers()) vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    return act(() => listeners.get(topic)?.forEach((cb) => cb(payload)));
  };
  const wrapper = ({ children }: { children: React.ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>;
  return { client, events, emit, wrapper };
}
const count = (c: FakeWsClient, m: string) => c.calls.filter((x) => x.method === m).length;
const settle = async () => {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(400);
  });
  vi.useRealTimers();
};

describe("event refetch scoping (#1370)", () => {
  it("monitoring_ignores_other_tasks_and_dedupes_double_mount", async () => {
    const { client, events, emit, wrapper } = setup();
    renderHook(() => useAgentMonitoring(client, 1, events), { wrapper });
    renderHook(() => useAgentMonitoring(client, 1, events), { wrapper });
    const first = await waitFor(() => client.nth("task.tree", 0));
    await act(async () => first.resolve({ nodes: TRACK_NODES, truncated: false }));
    expect(count(client, "task.tree")).toBe(1);

    emit("run.status", { taskId: 9999, status: "running" });
    emit("permission.pending", { taskId: 9999 });
    await settle();
    expect(count(client, "task.tree")).toBe(1);

    emit("run.status", { taskId: 2, status: "running" });
    emit("run.status", { taskId: 1, status: "running" });
    await settle();
    expect(count(client, "task.tree")).toBe(2);
  });

  it("monitoring_task_tree_call_carries_an_abort_signal", async () => {
    const { client, events, wrapper } = setup();
    renderHook(() => useAgentMonitoring(client, 1, events), { wrapper });
    const call = await waitFor(() => client.nth("task.tree", 0));
    expect((call as { options?: { signal?: AbortSignal } }).options?.signal).toBeInstanceOf(AbortSignal);
  });

  it("relations_refetch_only_for_the_shown_task", async () => {
    const { client, events, emit, wrapper } = setup();
    renderHook(() => useTaskRelations(client, 5, events), { wrapper });
    const first = await waitFor(() => client.nth("task.get", 0));
    await act(async () => first.resolve({ ID: 5 }));
    emit("task.git", { taskId: 6 });
    emit("run.status", { taskId: 6 });
    emit("validation.updated", { taskId: 6 });
    await settle();
    expect(count(client, "task.get")).toBe(1);
    emit("task.git", { taskId: 5 });
    emit("task.git", { taskId: 5 });
    await settle();
    expect(count(client, "task.get")).toBe(2);
  });

  it("run_list_is_filtered_to_the_shown_tree_and_refetched_once_per_burst", async () => {
    const { client, events, emit, wrapper } = setup();
    renderHook(() => useAgentMonitoring(client, 1, events), { wrapper });
    const tree = await waitFor(() => client.nth("task.tree", 0));
    // No run.list before the tree is known: it cannot be filtered yet.
    expect(count(client, "run.list")).toBe(0);
    await act(async () => tree.resolve({ nodes: TRACK_NODES, truncated: false }));
    const first = await waitFor(() => client.nth("run.list", 0));
    expect(first.params).toEqual({ taskIds: TRACK_NODES.map((n) => n.id).sort((a, b) => a - b) });
    await act(async () => first.resolve([]));

    emit("run.status", { taskId: 9999, status: "running" });
    await settle();
    expect(count(client, "run.list")).toBe(1);

    emit("run.status", { taskId: 1, status: "running" });
    emit("run.status", { taskId: 2, status: "running" });
    await settle();
    expect(count(client, "run.list")).toBe(2);
  });

  it("budget_control_shares_the_relations_query_with_no_per_event_refetch", async () => {
    const { client, events, emit, wrapper } = setup();
    const root = { ID: 5, WorkspaceID: 1, SpaceID: null, Title: "r", Status: "active", WorktreePath: null, Branch: null, inPlace: false, CreatedAt: "", UpdatedAt: "", ArchivedAt: null };
    function Both() {
      useTaskRelations(client, 5, events);
      return <TaskBudgetControl task={root as never} client={client as never} />;
    }
    render(<Both />, { wrapper });
    const first = await waitFor(() => client.nth("task.get", 0));
    await act(async () => first.resolve({ ...root, budgetUsd: 10, budgetSpentUsd: 1 }));
    // Header + relations hook = ONE task.get.
    expect(count(client, "task.get")).toBe(1);
    emit("run.status", { taskId: 6, status: "running" });
    emit("task.git", { taskId: 6 });
    await settle();
    expect(count(client, "task.get")).toBe(1);
  });
});
