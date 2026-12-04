import {
  act,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { describe, expect, it, vi } from "vitest";
import { ChatTracks, TrackRows, WorkRail } from "@/components/chat-tracks";
import { AgentsPanelPane } from "@/components/agents/agents-panel";
import {
  useAgentMonitoring,
  useAgentTrackFocus,
} from "@/hooks/use-agent-monitoring";
import { useTaskTabs } from "@/hooks/use-task-tabs";
import { chatTab } from "@/components/tab-registry";
import { childTrack, UNAVAILABLE_TRACKS } from "@/lib/chat-tracks";
import { buildAgentMonitoring } from "@/lib/agent-monitoring";
import { queryKeys } from "@/lib/query-keys";
import {
  TRACK_NODES,
  TRACK_TASK,
  fixtureTracks,
  trackNode,
} from "@/test/chat-tracks-fixtures";
import { FakeWsClient } from "@/test/fake-ws-client";
import "@/test/query-scheduler";

vi.mock("@/hooks/use-profiles", () => ({ useProfileList: () => [] }));
function setup() {
  const client = new FakeWsClient();
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  const listeners = new Map<string, Set<(payload: unknown) => void>>();
  const events = {
    subscribe(topic: string, callback: (payload: unknown) => void) {
      if (!listeners.has(topic)) listeners.set(topic, new Set());
      listeners.get(topic)!.add(callback);
      return () => {
        listeners.get(topic)!.delete(callback);
      };
    },
  };
  const emit = (topic: string) =>
    act(() => {
      listeners.get(topic)?.forEach((cb) => cb(undefined));
    });
  const wrapper = ({ children }: { children: React.ReactNode }) => (
    <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  );
  return { client, qc, wrapper, events, emit };
}
async function resolveTree(client: FakeWsClient, nodes = TRACK_NODES, nth = 0) {
  const call = await waitFor(() => client.nth("task.tree", nth));
  await act(async () => call.resolve({ nodes, truncated: false }));
}
const projected = () =>
  buildAgentMonitoring({
    tree: { nodes: TRACK_NODES, truncated: false },
    profiles: [],
    runs: [],
    now: 0,
  });

describe("chat tracks", () => {
  it("chat_tracks_mixed_running_failed_counts", () => {
    const track = childTrack(projected(), 1, "ready");
    expect(track.summary).toBe(
      "2 running · 1 failed · 1 waiting permission · 1 done",
    );
    render(<TrackRows track={track} />);
    expect(screen.getByText("Review migration safety")).toBeVisible();
    expect(screen.getByText("failed")).toBeVisible();
  });
  it("chat_tracks_failed_child_survives_parent_read", async () => {
    const { client, wrapper, events, emit } = setup();
    const hook = renderHook(() => useAgentMonitoring(client, 1, events), {
      wrapper,
    });
    await resolveTree(client);
    const before = childTrack(hook.result.current.model, 1, "ready");
    emit("task.updated");
    await resolveTree(client, TRACK_NODES, 1);
    expect(childTrack(hook.result.current.model, 1, "ready")).toEqual(before);
    expect(before.rows.find((r) => r.key === "task:4")?.status).toBe("failed");
    expect(client.calls.some((c) => /read|archive|stop/.test(c.method))).toBe(
      false,
    );
  });
  it("chat_tracks_unsupported_is_not_zero", () => {
    render(<WorkRail tracks={fixtureTracks()} />);
    expect(
      within(screen.getByRole("navigation")).getAllByRole("button"),
    ).toHaveLength(2);
    fireEvent.click(
      screen.getByRole("button", { name: "Other feeds · not reported" }),
    );
    expect(screen.getAllByText("Unsupported")).toHaveLength(3);
    for (const feed of UNAVAILABLE_TRACKS) {
      expect(feed.summary).toBe("Unsupported");
      expect(feed.rows).toEqual([]);
    }
    expect(screen.queryByText(/Provider subagents · 0/)).toBeNull();
    expect(childTrack(null, 1, "loading").summary).toBe("loading");
    expect(childTrack(projected(), 1, "error").rows).toHaveLength(5);
  });
  it("chat_tracks_open_tab_and_close_preserve_child", () => {
    const tabs = renderHook(() => useTaskTabs());
    const onOpenTask = vi.fn((id: number) => {
      act(() =>
        tabs.result.current.openTab(
          id,
          chatTab(id, { ID: 20, Title: "Child chat" }),
        ),
      );
    });
    const snapshot = structuredClone(TRACK_NODES[1]);
    render(<TrackRows track={fixtureTracks()[0]!} onOpenTask={onOpenTask} />);
    fireEvent.click(
      screen.getAllByRole("button", { name: "Open in own tab" })[0]!,
    );
    expect(onOpenTask).toHaveBeenCalledWith(2);
    expect(tabs.result.current.tabsByTask.has(2)).toBe(true);
    act(() => tabs.result.current.closeTab(2, "2:chat:20"));
    expect(TRACK_NODES[1]).toEqual(snapshot);
    expect(TRACK_NODES[1]?.parentId).toBe(1);
  });
  it("chat_tracks_archive_reuses_dry_run_and_keeps_busy_work", async () => {
    const { client, wrapper } = setup();
    render(
      <ChatTracks
        client={client}
        task={TRACK_TASK}
        chatId={10}
        disconnected={false}
      />,
      { wrapper },
    );
    await resolveTree(client);
    fireEvent.click(
      await screen.findByRole("button", { name: /Child tasks · 2 running/ }),
    );
    fireEvent.click(screen.getByRole("button", { name: "Archive finished" }));
    const dry = await waitFor(() => client.nth("task.archiveFinished", 0));
    expect(dry.params).toEqual({ taskId: 1, dryRun: true });
    await act(async () =>
      dry.resolve({
        dryRun: true,
        eligible: [{ id: 6, title: "Define search contract" }],
        archived: [],
        skipped: [
          {
            id: 2,
            title: "Index source files",
            reason: "running, queued or pending work",
          },
        ],
        failed: [],
        remaining: 0,
      }),
    );
    expect(
      await screen.findByTestId("archive-finished-kept"),
    ).toHaveTextContent("running, queued or pending work");
    fireEvent.click(screen.getByTestId("dialog-archive-finished-confirm"));
    const confirm = await waitFor(() => client.nth("task.archiveFinished", 1));
    expect(confirm.params).toEqual({ taskId: 1, ids: [6] });
    await act(async () =>
      confirm.resolve({
        dryRun: false,
        eligible: [],
        archived: [],
        skipped: [],
        failed: [
          {
            id: 6,
            title: "Define search contract",
            error: "checkpoint failed",
          },
        ],
        remaining: 0,
      }),
    );
    expect(
      await screen.findByTestId("archive-finished-failures"),
    ).toHaveTextContent("checkpoint failed");
    expect(screen.getByTestId("archive-finished-kept")).toHaveTextContent("Index source files");
    fireEvent.click(screen.getByTestId("dialog-archive-finished-confirm"));
    const retry = await waitFor(() => client.nth("task.archiveFinished", 2));
    await act(async () => retry.resolve({ dryRun: false, eligible: [], archived: [], skipped: [{ id: 6, title: "Define search contract", reason: "pending work arrived after preview" }], failed: [], remaining: 0 }));
    expect(screen.getByTestId("archive-finished-kept")).toHaveTextContent("Define search contract — pending work arrived after preview");
    expect(screen.getByTestId("dialog-archive-finished-confirm")).toBeVisible();
    expect(client.calls.some((c) => c.method === "run.stop")).toBe(false);
  });
  it("chat_tracks_provider_child_output_not_duplicated", () => {
    render(
      <>
        <article aria-label="Parent transcript">Parent final answer</article>
        <WorkRail tracks={fixtureTracks(true)} />
      </>,
    );
    expect(screen.queryByText(/Index review complete/)).toBeNull();
    fireEvent.click(
      screen.getByRole("button", { name: "Provider subagents · 1 done" }),
    );
    expect(screen.getAllByText(/Index review complete/)).toHaveLength(1);
    expect(screen.getByRole("article")).not.toHaveTextContent(
      "Index review complete",
    );
    expect(
      screen.queryByRole("button", { name: /Stop|Open in own tab/ }),
    ).toBeNull();
  });
  it("chat_tracks_completed_child_stays_completed_after_reconnect", async () => {
    const { client, wrapper, events, emit } = setup();
    const hook = renderHook(() => useAgentMonitoring(client, 1, events), {
      wrapper,
    });
    await resolveTree(client);
    emit("connection.closed");
    expect(hook.result.current.stale).toBe(true);
    expect(
      childTrack(hook.result.current.model, 1, "stale").rows.at(-1)?.status,
    ).toBe("done");
    emit("connection.ready");
    await resolveTree(client, TRACK_NODES, 1);
    expect(
      childTrack(hook.result.current.model, 1, "ready").rows.at(-1)?.status,
    ).toBe("done");
  });
  it("chat_tracks_passive_watch_distinct_from_wake_job", () => {
    render(<TrackRows track={fixtureTracks(true)[2]!} />);
    expect(screen.getByText("passive watch")).toBeVisible();
    expect(screen.getByText("Fixture · does not wake this chat")).toBeVisible();
    expect(screen.getByText("running command")).toBeVisible();
    expect(
      screen.getByText("Fixture · wakes this chat on completion"),
    ).toBeVisible();
    expect(screen.queryByRole("button", { name: "Stop" })).toBeNull();
  });
  it("chat_tracks_late_snapshot_and_cross_task_isolation", async () => {
    const { client, wrapper, events, emit, qc } = setup();
    const hook = renderHook(
      ({ id }) => useAgentMonitoring(client, id, events),
      { wrapper, initialProps: { id: 1 } },
    );
    await resolveTree(client);
    emit("run.status");
    const old = await waitFor(() => client.nth("task.tree", 1));
    emit("run.status");
    await resolveTree(
      client,
      [TRACK_NODES[0]!, trackNode(2, "done", "Newer completion")],
      2,
    );
    await act(async () =>
      old.resolve({ nodes: TRACK_NODES, truncated: false }),
    );
    expect(hook.result.current.model?.rows.at(-1)?.node.title).toBe(
      "Newer completion",
    );
    hook.rerender({ id: 90 });
    expect(hook.result.current.model).toBeNull();
    await resolveTree(client, [trackNode(90, "idle", "Another task")], 3);
    expect(hook.result.current.model?.rows.map((r) => r.node.id)).toEqual([90]);
    expect(qc.getQueryData(queryKeys.taskTree(1))).toMatchObject({
      nodes: [expect.anything(), { title: "Newer completion" }],
    });
    act(() => hook.result.current.refresh());
    const failed = await waitFor(() => client.nth("task.tree", 4));
    await act(async () => failed.reject(new Error("Snapshot unavailable")));
    await waitFor(() => expect(hook.result.current.error?.message).toBe("Snapshot unavailable"));
    expect(hook.result.current.model?.rows[0]?.node.title).toBe("Another task");
    act(() => hook.result.current.refresh());
    await resolveTree(client, [trackNode(90, "done", "Recovered task")], 5);
    await waitFor(() => expect(hook.result.current.error).toBeNull());
    expect(hook.result.current.model?.rows[0]?.node.title).toBe("Recovered task");
  });
  it("chat_tracks_agents_tab_shared_data_and_navigation", async () => {
    const { client, wrapper, qc } = setup();
    qc.setQueryData(queryKeys.taskTree(1), {
      nodes: TRACK_NODES,
      truncated: false,
    });
    qc.setQueryData(queryKeys.runList(), []);
    const focus = renderHook(() => useAgentTrackFocus(1), { wrapper });
    const open = vi.fn();
    const view = render(
      <ChatTracks
        client={client}
        task={TRACK_TASK}
        chatId={10}
        disconnected={false}
        onOpenAgents={open}
      />,
      { wrapper },
    );
    fireEvent.click(
      screen.getByRole("button", { name: /Child tasks · 2 running/ }),
    );
    fireEvent.click(screen.getByRole("button", { name: "View in Agents" }));
    expect(open).toHaveBeenCalledWith("children");
    view.unmount();
    render(
      <AgentsPanelPane
        client={client}
        task={TRACK_TASK}
        events={null}
        onJumpToTask={vi.fn()}
      />,
      { wrapper },
    );
    expect(screen.getByTestId("agents-child-summary")).toHaveTextContent(
      fixtureTracks()[0]!.summary,
    );
    await act(async () => {
      focus.result.current[1]("provider");
    });
    expect(
      screen.getByRole("button", { name: "Provider subagents" }),
    ).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByText("Unsupported")).toBeVisible();
    expect(screen.queryByTestId("agent-row")).toBeNull();
  });
  it("chat_tracks_optional_step_vs_context_resource_gauge", () => {
    const model = projected();
    model.rows[1]!.context = { used: 25000, limit: 100000, percent: 25 };
    render(<TrackRows track={childTrack(model, 1, "ready")} />);
    expect(
      screen.getByText("Step: not reported · Context resource use 25%"),
    ).toBeVisible();
    expect(screen.queryByText(/25% complete/)).toBeNull();
    expect(fixtureTracks(true)[3]!.summary).toBe("1/3 completed");
  });
});
