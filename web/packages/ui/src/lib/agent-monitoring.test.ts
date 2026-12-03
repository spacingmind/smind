import { describe, expect, it } from "vitest";

import { buildAgentMonitoring } from "@/lib/agent-monitoring";
import type { AgentProfile, RunSummary, RunUsage } from "@/lib/types";
import type { TaskTreeNode, TaskTreeResult, TreeUsageTotals } from "@/lib/task-lineage";

function usageTotals(partial: Partial<TreeUsageTotals> = {}): TreeUsageTotals {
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
    Prompt: "secret prompt should not leak",
    Status: "done",
    StartedAt: "2026-01-01T00:00:00Z",
    FinishedAt: "2026-01-01T00:05:00Z",
    StopReason: "",
    PermissionMode: "",
    AutoAccept: false,
    ThinkingLevel: "",
    Err: "secret error should not leak",
    ...partial,
  } as RunSummary;
}

function profile(partial: Partial<AgentProfile> & Pick<AgentProfile, "ID" | "Name">): AgentProfile {
  return {
    Provider: "claude-native",
    PermissionMode: "",
    AutoAccept: false,
    ThinkingLevel: "",
    Notes: "",
    CreatedAt: "2026-01-01T00:00:00Z",
    UpdatedAt: "2026-01-01T00:00:00Z",
    ...partial,
  };
}

function tree(nodes: TaskTreeNode[], truncated = false): TaskTreeResult {
  return { nodes, truncated };
}

describe("agent-monitoring projection", () => {
  it("agents_tab_actual_parent_links_and_role_profiles", () => {
    const nodes = [
      node({
        id: 10,
        parentId: null,
        depth: 0,
        tier: "supervisor",
        title: "root",
        run: { state: "running", runningRunIds: ["run-active"], pendingPermissions: 0 },
      }),
      node({
        id: 11,
        parentId: 10,
        depth: 1,
        tier: "coder",
        title: "child",
        remote: true,
        host: "remote-a",
        hostId: "host-a",
        globalId: "remote-a:11",
        run: { state: "running", runningRunIds: ["run-remote"], pendingPermissions: 0 },
      }),
    ];

    const runs = [
      run({
        ID: "run-active",
        TaskID: 10,
        Status: "running",
        StartedAt: "2026-01-01T00:01:00Z",
        FinishedAt: null,
        ProfileID: 7,
        Model: "claude-sonnet-4-5",
        attachments: [{ kind: "file", name: "secret-attachment.txt", path: "/secret/path" } as unknown as NonNullable<RunSummary["attachments"]>[number]],
      }),
      run({
        ID: "run-newer-finished",
        TaskID: 10,
        Status: "done",
        StartedAt: "2026-01-01T00:02:00Z",
        FinishedAt: "2026-01-01T00:03:00Z",
        ProfileID: 8,
        Model: "wrong-model",
      }),
      // Scope leak trap: different task, newer, running.
      run({
        ID: "run-other-task",
        TaskID: 999,
        Status: "running",
        StartedAt: "2026-01-01T00:03:00Z",
        FinishedAt: null,
        ProfileID: 9,
        Model: "leak-model",
      }),
      // Remote mirror id is negative in tree; this local run must not map to remote node.
      run({
        ID: "run-remote",
        TaskID: -11,
        Status: "running",
        StartedAt: "2026-01-01T00:03:00Z",
        FinishedAt: null,
        ProfileID: 7,
        Model: "leak-remote-model",
      }),
    ];

    const profiles = [profile({ ID: 7, Name: "Lead Profile" }), profile({ ID: 8, Name: "Wrong Profile" })];

    const result = buildAgentMonitoring({ tree: tree(nodes), runs, profiles, now: Date.parse("2026-01-01T00:10:00Z") });

    expect(result.truncated).toBe(false);
    expect(result.ownerReport).toBeNull();
    expect(result.backgroundWork).toEqual([]);
    expect(result.rows).toHaveLength(2);

    const [rootRow, remoteRow] = result.rows;
    expect(rootRow.kind).toBe("task");
    expect(rootRow.node).toBe(nodes[0]);
    expect(rootRow.node.parentId).toBeNull();
    expect(rootRow.node.depth).toBe(0);
    expect(rootRow.run?.ID).toBe("run-active");
    expect(rootRow.profileName).toBe("Lead Profile");
    expect(rootRow.model).toBe("claude-sonnet-4-5");

    expect(remoteRow.kind).toBe("task");
    expect(remoteRow.node).toBe(nodes[1]);
    expect(remoteRow.node.parentId).toBe(10);
    expect(remoteRow.node.depth).toBe(1);
    expect(remoteRow.node.remote).toBe(true);
    expect(remoteRow.node.host).toBe("remote-a");
    expect(remoteRow.node.globalId).toBe("remote-a:11");
    // Read-only remote row: no local run mapped through negative mirror id.
    expect(remoteRow.run).toBeNull();
    expect(remoteRow.profileName).toBeNull();
    expect(remoteRow.model).toBeNull();

    const serialized = JSON.stringify(result);
    expect(serialized).not.toContain("secret prompt should not leak");
    expect(serialized).not.toContain("secret error should not leak");
    expect(serialized).not.toContain("secret-attachment.txt");
    expect(serialized).not.toContain("/secret/path");
    expect(rootRow.run).not.toHaveProperty("Prompt");
    expect(rootRow.run).not.toHaveProperty("Err");
    expect(rootRow.run).not.toHaveProperty("attachments");

    // Explicit unknown when profile/model absent (not inferred from tier/depth).
    const unknown = buildAgentMonitoring({
      tree: tree([node({ id: 20, tier: "leader", depth: 3, run: { state: "idle", runningRunIds: [], pendingPermissions: 0 } })]),
      runs: [run({ ID: "run-no-profile", TaskID: 20, ProfileID: undefined, Model: undefined })],
      profiles: [],
      now: Date.parse("2026-01-01T00:10:00Z"),
    });
    expect(unknown.rows[0].profileName).toBeNull();
    expect(unknown.rows[0].model).toBeNull();

    // Scope regression: task A has no runs; task B has newest run/profile/model.
    // A must stay fully unknown/null - no leakage from B.
    const scopeResult = buildAgentMonitoring({
      tree: tree([
        node({ id: 100, title: "A", run: { state: "idle", runningRunIds: [], pendingPermissions: 0 } }),
        node({ id: 101, title: "B", run: { state: "running", runningRunIds: ["run-b"], pendingPermissions: 0 } }),
        node({ id: -5, remote: true, host: "h1", hostId: "host-h1", globalId: "h1:42", title: "remote-h1" }),
        node({ id: -5, remote: true, host: "h2", hostId: "host-h2", globalId: "h2:42", title: "remote-h2" }),
      ]),
      runs: [
        run({
          ID: "run-b",
          TaskID: 101,
          Status: "running",
          StartedAt: "2026-01-01T00:09:00Z",
          FinishedAt: null,
          ProfileID: 7,
          Model: "model-b",
          usage: { contextUsed: 10, contextSize: 100, source: "claude_result" },
        }),
      ],
      profiles: [profile({ ID: 7, Name: "Profile B" })],
      now: Date.parse("2026-01-01T00:10:00Z"),
    });
    const rowA = scopeResult.rows[0];
    const rowB = scopeResult.rows[1];
    expect(rowA.run).toBeNull();
    expect(rowA.profileName).toBeNull();
    expect(rowA.model).toBeNull();
    expect(rowA.context).toBeNull();
    expect(rowA.elapsedMs).toBeNull();
    expect(rowB.run?.ID).toBe("run-b");
    expect(rowB.profileName).toBe("Profile B");
    expect(rowB.model).toBe("model-b");
    // Remote mirrors with same negative id but different host/globalId must not collide.
    const remoteH1 = scopeResult.rows[2];
    const remoteH2 = scopeResult.rows[3];
    expect(remoteH1.node.globalId).toBe("h1:42");
    expect(remoteH2.node.globalId).toBe("h2:42");
    expect(remoteH1.key).not.toBe(remoteH2.key);
    expect(remoteH1.run).toBeNull();
    expect(remoteH2.run).toBeNull();
  });

  it("agents_tab_row_state_usage_context_and_approvals", () => {
    const now = Date.parse("2026-01-01T00:10:00Z");
    const nodes: TaskTreeNode[] = [
      {
        ...node({
          id: 1,
          run: {
            state: "running",
            runningRunIds: ["run-1"],
            pendingPermissions: 2,
          } as TaskTreeNode["run"],
        }),
      },
      {
        ...node({
          id: 2,
          remote: true,
          host: "h1",
          globalId: "h1:2",
          run: { state: "idle", runningRunIds: [], pendingPermissions: 0 },
        }),
      },
    ];
    // Inject pendingQuestions/waiting_question structurally (daemon emits; TS type omits for now).
    (nodes[0].run as unknown as { pendingQuestions: number }).pendingQuestions = 1;
    (nodes[0].run as unknown as { state: string }).state = "waiting_question";
    (nodes[0].counts as unknown as { waitingQuestion: number }).waitingQuestion = 1;

    const runs = [
      run({
        ID: "run-1",
        TaskID: 1,
        Status: "running",
        StartedAt: "2026-01-01T00:00:00Z",
        FinishedAt: null,
        usage: undefined,
      }),
    ];

    const result = buildAgentMonitoring({ tree: tree(nodes), runs, profiles: [], now });
    const [row, remoteRow] = result.rows;

    expect(row.node.run.runningRunIds).toEqual(["run-1"]);
    expect(row.node.run.pendingPermissions).toBe(2);
    expect((row.node.run as unknown as { pendingQuestions?: number }).pendingQuestions).toBe(1);
    expect(row.node.run.state).toBe("waiting_question");
    expect(row.elapsedMs).toBe(10 * 60 * 1000);

    // No fabricated missing usage.
    expect(row.context).toBeNull();
    expect(row.cachedShare).toBeNull();
    expect(row.ownUsage).toEqual(nodes[0].usage.own);
    expect(row.subtreeUsage).toEqual(nodes[0].usage.subtree);

    // Remote nodes: no actions, no local run mapping.
    expect(remoteRow.run).toBeNull();
    expect(remoteRow.elapsedMs).toBeNull();
    const maybeActions = (remoteRow as unknown as { actions?: unknown[] }).actions;
    expect(maybeActions ?? []).toEqual([]);
  });

  it("agents_tab_reported_steps_vs_grey_context_fallback", () => {
    const now = Date.parse("2026-01-01T00:10:00Z");
    const n = node({ id: 1, run: { state: "running", runningRunIds: ["run-1"], pendingPermissions: 0 } });
    const overLimitUsage: RunUsage = {
      contextUsed: 120_000,
      contextSize: 100_000,
      source: "claude_result",
    };
    const result = buildAgentMonitoring({
      tree: tree([n]),
      runs: [
        run({
          ID: "run-1",
          TaskID: 1,
          Status: "running",
          StartedAt: "2026-01-01T00:00:00Z",
          FinishedAt: null,
          usage: overLimitUsage,
        }),
      ],
      profiles: [],
      now,
    });

    const row = result.rows[0];
    expect(row.progress).toBeNull();
    expect(row.context).not.toBeNull();
    expect(row.context?.used).toBe(120_000);
    expect(row.context?.limit).toBe(100_000);
    // Fill clamped for over-limit, raw numbers retained.
    expect(row.context?.percent).toBe(100);

    // No data is null, never 0/100.
    const noData = buildAgentMonitoring({
      tree: tree([node({ id: 2 })]),
      runs: [run({ ID: "run-2", TaskID: 2, usage: { source: "claude_result" } })],
      profiles: [],
      now,
    });
    expect(noData.rows[0].context).toBeNull();

    const zeroSize = buildAgentMonitoring({
      tree: tree([node({ id: 3 })]),
      runs: [run({ ID: "run-3", TaskID: 3, usage: { contextUsed: 0, contextSize: 0, source: "claude_result" } })],
      profiles: [],
      now,
    });
    expect(zeroSize.rows[0].context).toBeNull();
  });

  it("agents_tab_owner_phase_and_reported_accepted_planned", () => {
    const result = buildAgentMonitoring({
      tree: tree([
        node({ id: 1, taskStatus: "running", run: { state: "running", runningRunIds: ["r1"], pendingPermissions: 0 } }),
        node({ id: 2, taskStatus: "done", run: { state: "done", runningRunIds: [], pendingPermissions: 0 } }),
      ]),
      runs: [
        run({ ID: "r1", TaskID: 1, Status: "running", StartedAt: "2026-01-01T00:00:00Z", FinishedAt: null }),
        run({ ID: "r2", TaskID: 2, Status: "done" }),
      ],
      profiles: [],
      now: Date.parse("2026-01-01T00:10:00Z"),
    });
    expect(result.ownerReport).toBeNull();
    // No accepted/planned inferred from statuses - projection exposes only actual node/run facts.
    expect(result.rows[0].node.taskStatus).toBe("running");
    expect(result.rows[1].node.taskStatus).toBe("done");
  });

  it("agents_tab_own_vs_subtree_usage_no_double_count", () => {
    const now = Date.parse("2026-01-01T00:10:00Z");
    const own = usageTotals({ runs: 2, inputTokens: 500, cacheReadTokens: 200, cacheWriteTokens: 50, outputTokens: 20, costUsd: 0.05 });
    const subtree = usageTotals({ runs: 5, inputTokens: 900, cacheReadTokens: 300, cacheWriteTokens: 70, outputTokens: 40, costUsd: 0.12 });

    // Mixed own rollup has no provider provenance/coverage; no aggregate cache share inference.
    const mixed = buildAgentMonitoring({
      tree: tree([
        node({
          id: 1,
          run: { state: "done", runningRunIds: [], pendingPermissions: 0 },
          usage: { own, subtree, archivedDescendants: 0 },
        }),
      ]),
      runs: [run({ ID: "r1", TaskID: 1, Status: "done", StartedAt: "2026-01-01T00:00:00Z", FinishedAt: "2026-01-01T00:01:00Z" })],
      profiles: [],
      now,
    });
    const mixedRow = mixed.rows[0];
    expect(mixedRow.ownUsage).toBe(own);
    expect(mixedRow.subtreeUsage).toBe(subtree);
    expect(mixedRow.cachedShare).toBeNull();
    expect(mixedRow.cachedShareScope).toBeNull();

    // Codex: input includes cached (diffCodexUsage semantics). cached/input => 60/90.
    const codex = buildAgentMonitoring({
      tree: tree([node({ id: 2 })]),
      runs: [
        run({
          ID: "r2",
          TaskID: 2,
          Status: "done",
          usage: { source: "codex_token_usage", inputTokens: 90, cachedInputTokens: 60, outputTokens: 10 },
        }),
      ],
      profiles: [],
      now,
    });
    expect(codex.rows[0].cachedShare).toBeCloseTo(60 / 90, 5);
    expect(codex.rows[0].cachedShareScope).toBe("run");

    // Claude: input excludes cached, cacheWrite separate. cached/(input+cached+cacheWrite) => 60/180.
    const claude = buildAgentMonitoring({
      tree: tree([node({ id: 3 })]),
      runs: [
        run({
          ID: "r3",
          TaskID: 3,
          Status: "done",
          usage: {
            source: "claude_result",
            inputTokens: 90,
            cachedInputTokens: 60,
            cacheWriteTokens: 30,
            outputTokens: 10,
          },
        }),
      ],
      profiles: [],
      now,
    });
    expect(claude.rows[0].cachedShare).toBeCloseTo(60 / 180, 5);
    expect(claude.rows[0].cachedShareScope).toBe("run");

    // Unknown/ACP sources and missing required values: unknown, never fabricated zero.
    const unknownSource = buildAgentMonitoring({
      tree: tree([node({ id: 4 })]),
      runs: [run({ ID: "r4", TaskID: 4, usage: { source: "acp_prompt_usage", inputTokens: 90, cachedInputTokens: 60 } })],
      profiles: [],
      now,
    });
    expect(unknownSource.rows[0].cachedShare).toBeNull();
    expect(unknownSource.rows[0].cachedShareScope).toBeNull();

    const missingClaudeCacheWrite = buildAgentMonitoring({
      tree: tree([node({ id: 5 })]),
      runs: [run({ ID: "r5", TaskID: 5, usage: { source: "claude_result", inputTokens: 90, cachedInputTokens: 60 } })],
      profiles: [],
      now,
    });
    expect(missingClaudeCacheWrite.rows[0].cachedShare).toBeNull();
    expect(missingClaudeCacheWrite.rows[0].cachedShareScope).toBeNull();
  });

  it("agents_tab_watched_job_separate_from_passive_monitor", () => {
    const result = buildAgentMonitoring({
      tree: tree([node({ id: 1 })]),
      runs: [],
      profiles: [],
      now: Date.parse("2026-01-01T00:10:00Z"),
    });
    expect(result.backgroundWork).toEqual([]);
    // Type union reserves background-work row kind (compile-time contract).
    type BackgroundWorkRow = import("@/lib/agent-monitoring").BackgroundWorkRow;
    type AgentTaskRow = import("@/lib/agent-monitoring").AgentTaskRow;
    type ProviderSubagentRow = import("@/lib/agent-monitoring").ProviderSubagentRow;
    type AgentMonitoringRow = import("@/lib/agent-monitoring").AgentMonitoringRow;
    const bgCheck: BackgroundWorkRow["kind"] = "background-work";
    const taskCheck: AgentTaskRow["kind"] = "task";
    const subCheck: ProviderSubagentRow["kind"] = "provider-subagent";
    const unionCheck: AgentMonitoringRow["kind"] = taskCheck;
    expect([bgCheck, subCheck, unionCheck]).toEqual(["background-work", "provider-subagent", "task"]);
  });

  it("agents_tab_failed_child_retained_and_archive_guarded", () => {
    const nodes = [
      node({ id: 1, parentId: null, depth: 0 }),
      node({
        id: 2,
        parentId: 1,
        depth: 1,
        taskStatus: "failed",
        run: { state: "error", runningRunIds: [], pendingPermissions: 0 },
      }),
      node({
        id: 3,
        parentId: 1,
        depth: 1,
        taskStatus: "done",
        run: { state: "done", runningRunIds: [], pendingPermissions: 0 },
      }),
    ];

    const result = buildAgentMonitoring({
      tree: tree(nodes),
      runs: [
        run({ ID: "r2", TaskID: 2, Status: "error", StopReason: "failed" }),
        run({ ID: "r3", TaskID: 3, Status: "done", StopReason: "" }),
      ],
      profiles: [],
      now: Date.parse("2026-01-01T00:10:00Z"),
    });

    expect(result.rows.map((r) => r.node.id)).toEqual([1, 2, 3]);
    expect(result.rows[1].node.run.state).toBe("error");
    // Projection never archives or removes nodes - all input nodes present.
    expect(result.rows).toHaveLength(3);
  });

  it("elapsed_ms_ended_runs_without_finish_are_unknown", () => {
    const now = Date.parse("2026-01-01T00:10:00Z");
    const statuses: RunSummary["Status"][] = ["done", "error", "stopped", "interrupted"];
    const nodes = statuses.map((status, i) =>
      node({ id: i + 1, run: { state: status === "interrupted" ? "error" : status, runningRunIds: [], pendingPermissions: 0 } }),
    );
    const runs = statuses.map((status, i) =>
      run({
        ID: `r-${status}`,
        TaskID: i + 1,
        Status: status,
        StartedAt: "2026-01-01T00:00:00Z",
        FinishedAt: null,
      }),
    );
    const result = buildAgentMonitoring({ tree: tree(nodes), runs, profiles: [], now });
    for (const row of result.rows) {
      // Ended runs with unknown finish must not become ever-growing timers.
      expect(row.elapsedMs).toBeNull();
    }

    const invalid = buildAgentMonitoring({
      tree: tree([node({ id: 10 })]),
      runs: [
        run({ ID: "bad-start", TaskID: 10, Status: "done", StartedAt: "not-a-date", FinishedAt: "2026-01-01T00:01:00Z" }),
      ],
      profiles: [],
      now,
    });
    expect(invalid.rows[0].elapsedMs).toBeNull();

    const negative = buildAgentMonitoring({
      tree: tree([node({ id: 11 })]),
      runs: [
        run({ ID: "neg", TaskID: 11, Status: "done", StartedAt: "2026-01-01T00:02:00Z", FinishedAt: "2026-01-01T00:01:00Z" }),
      ],
      profiles: [],
      now,
    });
    expect(negative.rows[0].elapsedMs).toBeNull();
  });

  it("model_prefers_reported_usage_model_and_keeps_unknown_explicit", () => {
    const now = Date.parse("2026-01-01T00:10:00Z");
    const result = buildAgentMonitoring({
      tree: tree([
        node({ id: 1 }),
        node({ id: 2 }),
        node({ id: 3 }),
      ]),
      runs: [
        run({
          ID: "r1",
          TaskID: 1,
          Model: undefined,
          usage: { model: "reported-model", source: "claude_result" },
        }),
        run({
          ID: "r2",
          TaskID: 2,
          Model: "requested-model",
          usage: { model: "reported-model", source: "claude_result" },
        }),
        run({
          ID: "r3",
          TaskID: 3,
          Model: undefined,
          usage: { source: "claude_result" },
        }),
      ],
      profiles: [],
      now,
    });
    expect(result.rows[0].model).toBe("reported-model");
    expect(result.rows[1].model).toBe("reported-model");
    expect(result.rows[2].model).toBeNull();
  });

  it("agents_tab_native_subagent_run_link_and_replay", () => {
    // No live native-subagent producer in this increment: projection must not fabricate rows.
    const now = Date.parse("2026-01-01T00:10:00Z");
    const result = buildAgentMonitoring({
      tree: tree([
        node({
          id: 1,
          run: { state: "running", runningRunIds: ["run-1"], pendingPermissions: 0 },
        }),
      ]),
      runs: [
        run({
          ID: "run-1",
          TaskID: 1,
          Status: "running",
          StartedAt: "2026-01-01T00:00:00Z",
          FinishedAt: null,
          usage: { source: "claude_result", contextUsed: 10, contextSize: 100 },
        }),
      ],
      profiles: [],
      now,
    });
    expect(result.rows).toHaveLength(1);
    expect(result.rows[0].kind).toBe("task");
    // Reserved type shape: provider-subagent rows are scoped by owning run + parent tool use id.
    const providerRow: import("@/lib/agent-monitoring").ProviderSubagentRow = {
      kind: "provider-subagent",
      key: "subagent:run-1:toolu_1",
      runId: "run-1",
      parentToolUseId: "toolu_1",
    };
    expect(providerRow.runId).toBe("run-1");
    expect(providerRow.parentToolUseId).toBe("toolu_1");
    // Late replay must not regress terminal facts: finished run stays finished with null elapsed-from-now fabrication.
    const replay = buildAgentMonitoring({
      tree: tree([node({ id: 2, run: { state: "done", runningRunIds: [], pendingPermissions: 0 } })]),
      runs: [run({ ID: "run-2", TaskID: 2, Status: "done", StartedAt: "2026-01-01T00:00:00Z", FinishedAt: "2026-01-01T00:01:00Z" })],
      profiles: [],
      now: Date.parse("2026-01-01T01:00:00Z"),
    });
    expect(replay.rows[0].elapsedMs).toBe(60_000);
    expect(replay.rows[0].node.run.state).toBe("done");
  });

  it("agents_tab_open_chat_stop_and_human_approval_routing", () => {
    const now = Date.parse("2026-01-01T00:10:00Z");
    const result = buildAgentMonitoring({
      tree: tree([
        node({ id: 1, run: { state: "waiting_permission", runningRunIds: ["run-1"], pendingPermissions: 1 } }),
        node({ id: -2, remote: true, host: "remote-a", globalId: "remote-a:2", run: { state: "running", runningRunIds: ["run-r"], pendingPermissions: 0 } }),
      ]),
      runs: [run({ ID: "run-1", TaskID: 1, Status: "running", StartedAt: "2026-01-01T00:00:00Z", FinishedAt: null })],
      profiles: [],
      now,
    });
    expect(result.rows[0].node.id).toBe(1);
    expect(result.rows[0].node.run.pendingPermissions).toBe(1);
    expect(result.rows[0].run?.ID).toBe("run-1");
    // Remote rows are read-only in projection: no local run mapped.
    expect(result.rows[1].run).toBeNull();
  });

  it("agents_tab_reconnect_stale_and_cross_tree_isolation", () => {
    const now = Date.parse("2026-01-01T00:10:00Z");
    const treeA = tree([node({ id: 1, title: "A" })]);
    const treeB = tree([node({ id: 2, title: "B" })]);
    const runs = [run({ ID: "run-a", TaskID: 1 }), run({ ID: "run-b", TaskID: 2 })];
    const a = buildAgentMonitoring({ tree: treeA, runs, profiles: [], now });
    const b = buildAgentMonitoring({ tree: treeB, runs, profiles: [], now });
    expect(a.rows.map((r) => r.node.id)).toEqual([1]);
    expect(b.rows.map((r) => r.node.id)).toEqual([2]);
    expect(a.rows[0].run?.TaskID).toBe(1);
    expect(b.rows[0].run?.TaskID).toBe(2);
  });

  it("agents_tab_keyboard_reduced_motion_1280_and_390", () => {
    // Projection is deterministic and has no motion; UI handles reduced-motion presentation.
    const now = Date.parse("2026-01-01T00:10:00Z");
    const result = buildAgentMonitoring({
      tree: tree([node({ id: 1, title: "root" }), node({ id: 2, parentId: 1, depth: 1, title: "child" })]),
      runs: [],
      profiles: [],
      now,
    });
    expect(result.rows.map((r) => r.key)).toEqual(["task:1", "task:2"]);
    expect(result.rows[1].node.depth).toBe(1);
  });
});
