import { act } from "react";
import { renderHook, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { mergeAttachments, useRunTimeline } from "@/hooks/use-run-timeline";
import { FakeWsClient } from "@/test/fake-ws-client";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import type { AttachmentMeta, RunAttachResult, RunLogsResult, RunSummary, RunUsage } from "@/lib/types";

function usage(overrides: Partial<RunUsage> = {}): RunUsage {
  return { inputTokens: 100, outputTokens: 20, source: "claude_result", ...overrides };
}

function summary(overrides: Partial<RunSummary> = {}): RunSummary {
  return {
    ID: "run-1",
    TaskID: 1,
    ChatID: 10,
    Provider: "claude-native",
    Prompt: "do the thing",
    Status: "done",
    StartedAt: "2024-01-01T00:00:00Z",
    FinishedAt: "2024-01-01T00:00:05Z",
    StopReason: "end_turn",
    Err: "",
    PermissionMode: "",
    AutoAccept: false,
    ThinkingLevel: "",
    ...overrides,
  };
}

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

describe("useRunTimeline disposition (ADR-0027 D13)", () => {
  it("carries the daemon's needs-continue disposition from run.list and a run.logs backfill", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));

    client.nth("run.list", 0).resolve([summary({ StopReason: "max_turn_requests", Disposition: "needs-continue" })]);
    await flush();
    expect(result.current.runs?.[0]?.disposition).toBe("needs-continue");

    await act(async () => {
      client.nth("run.logs", 0).resolve({ runId: "run-1", status: "done", stopReason: "max_turn_requests", disposition: "needs-continue", events: [] } satisfies RunLogsResult);
    });
    await waitFor(() => expect(result.current.runs?.[0]?.disposition).toBe("needs-continue"));
  });

  it("a normal finish has no disposition", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([summary()]);
    await flush();
    expect(result.current.runs?.[0]?.disposition).toBeUndefined();
  });
});

describe("useRunTimeline usage", () => {
  it("run.list usage seeds the run entry", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));

    client.nth("run.list", 0).resolve([summary({ usage: usage({ inputTokens: 5 }) })]);
    await flush();

    expect(result.current.runs?.[0]?.usage).toEqual(usage({ inputTokens: 5 }));
  });

  it("a live usage event replaces the run's usage instead of adding to it", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));

    client.nth("run.list", 0).resolve([summary({ Status: "running", FinishedAt: null, usage: usage({ inputTokens: 10, outputTokens: 2 }) })]);
    await flush();
    expect(result.current.runs?.[0]?.usage).toEqual(usage({ inputTokens: 10, outputTokens: 2 }));

    await act(async () => {
      client.emit("run.attach", 0, "usage", { usage: usage({ inputTokens: 30, outputTokens: 4 }) });
    });
    expect(result.current.runs?.[0]?.usage).toEqual(usage({ inputTokens: 30, outputTokens: 4 }));

    await act(async () => {
      client.emit("run.attach", 0, "usage", { usage: usage({ inputTokens: 40, outputTokens: 5 }) });
    });
    expect(result.current.runs?.[0]?.usage).toEqual(usage({ inputTokens: 40, outputTokens: 5 }));

    // A usage event still renders no transcript row.
    expect(result.current.runs?.[0]?.items).toHaveLength(0);
  });

  it("the latest usage event of a run.logs backfill wins", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));

    client.nth("run.list", 0).resolve([summary({ usage: usage({ inputTokens: 1 }) })]);
    await flush();

    await act(async () => {
      client.nth("run.logs", 0).resolve({
        runId: "run-1",
        status: "done",
        stopReason: "end_turn",
        events: [
          { type: "usage", usage: usage({ inputTokens: 7, outputTokens: 1 }) },
          { type: "usage", usage: usage({ inputTokens: 9, outputTokens: 2 }) },
        ],
      } satisfies RunLogsResult);
    });

    await waitFor(() => expect(result.current.runs?.[0]?.usage).toEqual(usage({ inputTokens: 9, outputTokens: 2 })));
  });

  it("a run without a usage row has undefined usage", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));

    client.nth("run.list", 0).resolve([summary()]);
    await flush();

    await act(async () => {
      client.nth("run.logs", 0).resolve({ runId: "run-1", status: "done", events: [] } satisfies RunLogsResult);
    });

    await waitFor(() => expect(result.current.runs?.[0]?.items).toHaveLength(0));
    expect(result.current.runs?.[0]?.usage).toBeUndefined();
    expect("usage" in (result.current.runs?.[0] ?? {})).toBe(false);
  });
});

describe("useRunTimeline provenance", () => {
  it("run.list BaseSHA/HeadSHA/Dirty seed the run entry", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));

    client.nth("run.list", 0).resolve([
      summary({ BaseSHA: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", HeadSHA: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Dirty: true }),
    ]);
    await flush();

    expect(result.current.runs?.[0]?.baseSha).toBe("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa");
    expect(result.current.runs?.[0]?.headSha).toBe("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb");
    expect(result.current.runs?.[0]?.dirty).toBe(true);
  });

  it("null/absent provenance fields leave the keys unset", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));

    client.nth("run.list", 0).resolve([summary({ BaseSHA: null, HeadSHA: null, Dirty: null })]);
    await flush();
    await act(async () => {
      client.nth("run.logs", 0).resolve({ runId: "run-1", status: "done", events: [] } satisfies RunLogsResult);
    });

    await waitFor(() => expect(result.current.runs?.[0]?.items).toHaveLength(0));
    const run = result.current.runs?.[0] ?? {};
    expect("baseSha" in run).toBe(false);
    expect("headSha" in run).toBe(false);
    expect("dirty" in run).toBe(false);
  });

  it("the run.logs recovery path (stream failed) fills in head sha and dirty", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([summary({ BaseSHA: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Status: "running", FinishedAt: null })]);
    await flush();

    await act(async () => {
      client.nth("run.attach", 0).reject(new Error("socket dropped"));
    });
    await flush();
    await act(async () => {
      client
        .nth("run.logs", 0)
        .resolve({ runId: "run-1", status: "done", headSha: "dddddddddddddddddddddddddddddddddddddddd", dirty: true, events: [] } satisfies RunLogsResult);
    });

    await waitFor(() => expect(result.current.runs?.[0]?.headSha).toBe("dddddddddddddddddddddddddddddddddddddddd"));
    expect(result.current.runs?.[0]?.baseSha).toBe("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa");
    expect(result.current.runs?.[0]?.dirty).toBe(true);
  });

  it("a run.status event patches only the provenance keys it carries", async () => {
    const client = new FakeWsClient();
    const ev = fakeEvents();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10, ev.events));
    client.nth("run.list", 0).resolve([summary({ BaseSHA: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Status: "running", FinishedAt: null })]);
    await flush();
    await act(async () => {
      client.emit("run.attach", 0, "chunk", { text: "hi" });
    });

    await ev.fire("run.status", { runId: "run-1", taskId: 1, chatId: 10, status: "done", headSha: "cccccccccccccccccccccccccccccccccccccccc", dirty: false });

    expect(result.current.runs?.[0]?.baseSha).toBe("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa");
    expect(result.current.runs?.[0]?.headSha).toBe("cccccccccccccccccccccccccccccccccccccccc");
    expect(result.current.runs?.[0]?.dirty).toBe(false);
  });
});

describe("useRunTimeline rate-limit failure (ADR-0041)", () => {
  const limited = { FailureKind: "rate_limited", FailureWindow: "5h", FailureResetAt: "2030-01-01T17:35:18Z" };

  it("maps failure fields from run.list, run.logs and run.status and drops empty kinds", async () => {
    const client = new FakeWsClient();
    const ev = fakeEvents();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10, ev.events));

    // run.list: Go-named fields; an empty kind / window and a null reset become undefined.
    client.nth("run.list", 0).resolve([
      summary({ ID: "run-1", Status: "error", ...limited, FailureResetZone: "UTC+8" }),
      summary({ ID: "run-2", Status: "error", FailureKind: "", FailureWindow: "", FailureResetAt: null }),
    ]);
    await flush();
    expect(result.current.runs?.[0]).toMatchObject({ failureKind: "rate_limited", failureWindow: "5h", failureResetAt: "2030-01-01T17:35:18Z", failureResetZone: "UTC+8" });
    expect(result.current.runs?.[1]?.failureResetZone).toBeUndefined();
    expect(result.current.runs?.[1]?.failureKind).toBeUndefined();
    expect(result.current.runs?.[1]?.failureWindow).toBeUndefined();
    expect(result.current.runs?.[1]?.failureResetAt).toBeUndefined();

    // run.logs backfill (lowercase fields): run-1 (limited) and run-2 (empty kind).
    await act(async () => {
      client.nth("run.logs", 0).resolve({ runId: "run-1", status: "error", failureKind: "rate_limited", window: "weekly", resetAt: "2030-01-02T00:00:00Z", events: [] } satisfies RunLogsResult);
      client.nth("run.logs", 1).resolve({ runId: "run-2", status: "error", failureKind: "", events: [] } satisfies RunLogsResult);
    });
    await waitFor(() => expect(result.current.runs?.[0]?.failureWindow).toBe("weekly"));
    expect(result.current.runs?.[0]).toMatchObject({ failureKind: "rate_limited", failureResetAt: "2030-01-02T00:00:00Z" });
    expect(result.current.runs?.[1]?.failureKind).toBeUndefined();

    // run.status for a known run: the event carries the failure; an empty kind patches nothing.
    await ev.fire("run.status", { runId: "run-2", taskId: 1, chatId: 10, status: "error", failureKind: "rate_limited", window: "5h", resetAt: "2030-01-03T00:00:00Z" });
    expect(result.current.runs?.[1]).toMatchObject({ failureKind: "rate_limited", failureWindow: "5h", failureResetAt: "2030-01-03T00:00:00Z" });
    await ev.fire("run.status", { runId: "run-1", taskId: 1, chatId: 10, status: "error", failureKind: "" });
    expect(result.current.runs?.[0]?.failureKind).toBe("rate_limited");
  });
});

describe("useRunTimeline failure action (run failure classes)", () => {
  const sign = { kind: "sign_in", target: "settings:providers?provider=glm", label: "Sign in again to GLM" };

  it("maps the next action from run.list (FailureAction), run.logs and run.status, and replaces it on a terminal answer", async () => {
    const client = new FakeWsClient();
    const ev = fakeEvents();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10, ev.events));
    client.nth("run.list", 0).resolve([
      summary({ ID: "run-1", Status: "error", FailureKind: "auth_expired", FailureAction: sign }),
      summary({ ID: "run-2", Status: "error", FailureKind: "transient_429", FailureAction: null }),
    ]);
    await flush();
    expect(result.current.runs?.[0]?.failureAction).toEqual(sign);
    expect(result.current.runs?.[1]?.failureAction).toBeUndefined();

    await act(async () => {
      client.nth("run.logs", 0).resolve({ runId: "run-1", status: "error", failureKind: "auth_expired", action: { ...sign, label: "Sign in again" }, events: [] } satisfies RunLogsResult);
      client.nth("run.logs", 1).resolve({ runId: "run-2", status: "error", failureKind: "transient_429", events: [] } satisfies RunLogsResult);
    });
    await waitFor(() => expect(result.current.runs?.[0]?.failureAction?.label).toBe("Sign in again"));

    const retry = { kind: "auto_retry", label: "Retrying automatically (1 of 2)", attempt: 1, max: 2, nextAt: "2030-01-01T00:00:30Z" };
    await ev.fire("run.status", { runId: "run-2", taskId: 1, chatId: 10, status: "error", failureKind: "transient_429", action: retry });
    expect(result.current.runs?.[1]?.failureAction).toEqual(retry);
  });
});

describe("useRunTimeline failover lineage (ADR-0041 F2)", () => {
  it("maps profileId/failoverOf from run.list and run.logs, and fallbackProfileId from run.logs", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([
      summary({ ID: "run-1", Status: "error", FailureKind: "rate_limited", ProfileID: 7 }),
      summary({ ID: "run-2", ProfileID: 8, FailoverOf: "run-1" }),
      summary({ ID: "run-3" }),
    ]);
    await flush();
    expect(result.current.runs?.[0]).toMatchObject({ profileId: 7 });
    expect(result.current.runs?.[0]?.failoverOf).toBeUndefined();
    expect(result.current.runs?.[1]).toMatchObject({ profileId: 8, failoverOf: "run-1" });
    expect(result.current.runs?.[2]?.profileId).toBeUndefined();

    await act(async () => {
      client.nth("run.logs", 0).resolve({ runId: "run-1", status: "error", failureKind: "rate_limited", profileId: 7, fallbackProfileId: 9, events: [] } satisfies RunLogsResult);
      client.nth("run.logs", 1).resolve({ runId: "run-2", status: "done", events: [] } satisfies RunLogsResult);
      client.nth("run.logs", 2).resolve({ runId: "run-3", status: "done", events: [] } satisfies RunLogsResult);
    });
    await waitFor(() => expect(result.current.runs?.[0]?.fallbackProfileId).toBe(9));
    expect(result.current.runs?.[0]).toMatchObject({ profileId: 7 });
    // A log without lineage keys never clears the list-seeded value.
    expect(result.current.runs?.[1]).toMatchObject({ profileId: 8, failoverOf: "run-1" });
    expect(result.current.runs?.[1]?.fallbackProfileId).toBeUndefined();
  });
});

function fakeEvents() {
  const listeners = new Map<string, Set<(payload: unknown) => void>>();
  const events: DaemonEvents = {
    subscribe(topic, listener) {
      const set = listeners.get(topic) ?? new Set();
      set.add(listener);
      listeners.set(topic, set);
      return () => set.delete(listener);
    },
  };
  const fire = async (topic: string, payload: unknown) => {
    await act(async () => {
      for (const l of listeners.get(topic) ?? []) l(payload);
    });
  };
  return { events, fire };
}

const runStatus = (runId: string, chatId = 10) => ({ runId, taskId: 1, chatId, status: "running" });
const permPending = (runId: string, chatId = 10, requestId = "req-1") => ({
  runId,
  taskId: 1,
  chatId,
  requestId,
  summary: "run ls",
  options: [],
});
const attaches = (client: FakeWsClient) => client.calls.filter((c) => c.method === "run.attach");
const running = (id: string) => summary({ ID: id, Status: "running", FinishedAt: null });

describe("useRunTimeline live adoption", () => {
  async function setup() {
    const client = new FakeWsClient();
    const ev = fakeEvents();
    const hook = renderHook(() => useRunTimeline(client, 1, 10, ev.events));
    client.nth("run.list", 0).resolve([]);
    await flush();
    return { client, ev, result: hook.result };
  }

  it("adopts a run started outside the UI on run.status and attaches once", async () => {
    const { client, ev, result } = await setup();

    await ev.fire("run.status", runStatus("cli-1"));
    client.nth("run.list", 1).resolve([running("cli-1")]);
    await flush();

    expect(result.current.runs?.map((r) => r.id)).toEqual(["cli-1"]);
    expect(attaches(client)).toHaveLength(1);
  });

  it("adopts a run on permission.pending when no run.status was seen, and shows its pending permission", async () => {
    const { client, ev, result } = await setup();

    await ev.fire("permission.pending", permPending("cli-1"));
    client.nth("run.list", 1).resolve([running("cli-1")]);
    await flush();
    await act(async () => {
      client.emit("run.attach", 0, "permission_request", { requestId: "req-1", summary: "run ls", options: [] });
    });

    expect(result.current.runs?.map((r) => r.id)).toEqual(["cli-1"]);
    expect(result.current.runs?.[0]?.pendingPermission?.requestId).toBe("req-1");
    expect(attaches(client)).toHaveLength(1);
  });

  it("a live Deny lands a permission row annotated with the reject option's kind", async () => {
    const { client, ev, result } = await setup();

    await ev.fire("run.status", runStatus("cli-1"));
    client.nth("run.list", 1).resolve([running("cli-1")]);
    await flush();
    await act(async () => {
      client.emit("run.attach", 0, "permission_request", {
        requestId: "req-1",
        summary: "run ls",
        options: [
          { id: "allow", label: "Allow", kind: "allow_once" },
          { id: "deny", label: "Deny", kind: "reject_once" },
        ],
      });
    });
    await act(async () => {
      client.emit("run.attach", 0, "permission_resolved", { requestId: "req-1", optionId: "deny", reason: "human" });
    });

    const item = result.current.runs?.[0]?.items.find((i) => i.kind === "permission");
    expect(item).toMatchObject({ kind: "permission", optionId: "deny", optionKind: "reject_once", reason: "human" });
  });

  it("permission.pending for a known run does not touch its pendingPermission", async () => {
    const { client, ev, result } = await setup();

    await ev.fire("run.status", runStatus("cli-1"));
    client.nth("run.list", 1).resolve([running("cli-1")]);
    await flush();
    await act(async () => {
      client.emit("run.attach", 0, "permission_request", { requestId: "req-1", summary: "run ls", options: [] });
    });
    await act(async () => {
      client.emit("run.attach", 0, "permission_resolved", { requestId: "req-1", reason: "user" });
    });
    expect(result.current.runs?.[0]?.pendingPermission).toBeUndefined();

    await ev.fire("permission.pending", permPending("cli-1"));
    await flush();

    expect(result.current.runs?.[0]?.pendingPermission).toBeUndefined();
    expect(client.calls.filter((c) => c.method === "run.list")).toHaveLength(2);
    expect(attaches(client)).toHaveLength(1);
  });

  it("run.status + permission.pending burst for one run yields one entry and one run.attach", async () => {
    const { client, ev, result } = await setup();

    await ev.fire("run.status", runStatus("cli-1"));
    await ev.fire("permission.pending", permPending("cli-1"));
    await ev.fire("run.status", runStatus("cli-1"));
    client.nth("run.list", 1).resolve([running("cli-1")]);
    await flush();
    await ev.fire("permission.pending", permPending("cli-1"));
    await flush();

    expect(result.current.runs).toHaveLength(1);
    expect(attaches(client)).toHaveLength(1);
  });

  it("run.start response racing an adoption does not duplicate", async () => {
    const { client, ev, result } = await setup();

    let submitted: Promise<unknown> = Promise.resolve();
    await act(async () => {
      submitted = result.current.submitPrompt("claude-native", "hi");
    });
    await ev.fire("run.status", runStatus("r-9"));
    client.nth("run.list", 1).resolve([running("r-9")]);
    await flush();
    await act(async () => {
      client.nth("run.start", 0).resolve({ runId: "r-9" });
      await submitted;
    });
    await flush();

    expect(result.current.runs?.filter((r) => r.id === "r-9")).toHaveLength(1);
    expect(attaches(client)).toHaveLength(1);
  });

  it("events for another chat are ignored", async () => {
    const { client, ev, result } = await setup();

    await ev.fire("run.status", runStatus("other-1", 99));
    await ev.fire("permission.pending", permPending("other-1", 99));
    await flush();

    expect(client.calls.filter((c) => c.method === "run.list")).toHaveLength(1);
    expect(result.current.runs).toEqual([]);
  });
});

describe("useRunTimeline agent questions (ADR-0055)", () => {
  const questionRequest = (requestId = "q-req-1") => ({
    requestId,
    request: {
      source: "agent",
      questions: [{ id: "q1", header: "Deploy", text: "Which environment should I deploy to?", kind: "single" as const, options: [{ id: "prod", label: "Prod" }] }],
    },
  });

  async function setup() {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([summary({ Status: "running", FinishedAt: null })]);
    await flush();
    return { client, result };
  }

  it("a live question_request sets pendingQuestion and renders no row", async () => {
    const { client, result } = await setup();

    await act(async () => {
      client.emit("run.attach", 0, "question_request", questionRequest());
    });

    expect(result.current.runs?.[0]?.pendingQuestion).toMatchObject({ requestId: "q-req-1" });
    expect(result.current.runs?.[0]?.pendingQuestion?.request.questions).toHaveLength(1);
    expect(result.current.runs?.[0]?.items).toHaveLength(0);
  });

  it("question_resolved clears the pending question and lands one question item with the summary and the human answer", async () => {
    const { client, result } = await setup();

    await act(async () => {
      client.emit("run.attach", 0, "question_request", questionRequest());
    });
    await act(async () => {
      client.emit("run.attach", 0, "question_resolved", {
        requestId: "q-req-1",
        reason: "human",
        answer: { action: "answer", answers: [{ questionId: "q1", optionIds: ["prod"] }] },
      });
    });

    expect(result.current.runs?.[0]?.pendingQuestion).toBeUndefined();
    const item = result.current.runs?.[0]?.items.find((i) => i.kind === "question");
    expect(item).toMatchObject({ requestId: "q-req-1", reason: "human", summary: "Agent asked: Which environment should I deploy to?" });
    expect(item && "answers" in item ? item.answers : undefined).toEqual({ action: "answer", answers: [{ questionId: "q1", optionIds: ["prod"] }] });
    expect(result.current.runs?.[0]?.items).toHaveLength(1);
  });

  it("a backfill replay that ends unresolved keeps the question pending", async () => {
    const { client, result } = await setup();

    // The attach backfill replays the run's persisted events through the
    // same callback a live event uses; a request nobody answered is the
    // last question event in it.
    await act(async () => {
      client.emit("run.attach", 0, "chunk", { text: "working…" });
      client.emit("run.attach", 0, "question_request", questionRequest());
    });

    expect(result.current.runs?.[0]?.pendingQuestion?.requestId).toBe("q-req-1");
    expect(result.current.runs?.[0]?.items).toHaveLength(1); // the chunk only
  });

  it("a backfill replay whose request was resolved leaves nothing pending", async () => {
    const { client, result } = await setup();

    await act(async () => {
      client.emit("run.attach", 0, "question_request", questionRequest());
      client.emit("run.attach", 0, "question_resolved", { requestId: "q-req-1", reason: "timeout" });
    });

    expect(result.current.runs?.[0]?.pendingQuestion).toBeUndefined();
    const item = result.current.runs?.[0]?.items.find((i) => i.kind === "question");
    expect(item).toMatchObject({ reason: "timeout" });
    expect(item && "answers" in item ? item.answers : undefined).toBeUndefined();
  });

  it("a resolution for a different requestId does not clear the pending question", async () => {
    const { client, result } = await setup();

    await act(async () => {
      client.emit("run.attach", 0, "question_request", questionRequest("q-req-1"));
      client.emit("run.attach", 0, "question_resolved", { requestId: "q-req-other", reason: "timeout" });
    });

    expect(result.current.runs?.[0]?.pendingQuestion?.requestId).toBe("q-req-1");
  });

  it("answerQuestion sends run.answerQuestion with the built answer", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([]);
    await flush();

    let answered!: Promise<void>;
    await act(async () => {
      answered = result.current.answerQuestion("run-1", "q-req-1", {
        action: "answer",
        answers: [{ questionId: "q1", optionIds: ["prod"] }],
        note: "go",
      });
      await Promise.resolve();
    });
    expect(client.nth("run.answerQuestion", 0).params).toEqual({
      runId: "run-1",
      requestId: "q-req-1",
      action: "answer",
      answers: [{ questionId: "q1", optionIds: ["prod"] }],
      note: "go",
    });
    await act(async () => {
      client.nth("run.answerQuestion", 0).resolve(undefined);
      await answered;
    });

    await act(async () => {
      answered = result.current.answerQuestion("run-1", "q-req-1", { action: "decline" });
      await Promise.resolve();
    });
    expect(client.nth("run.answerQuestion", 1).params).toEqual({ runId: "run-1", requestId: "q-req-1", action: "decline" });
    await act(async () => {
      client.nth("run.answerQuestion", 1).resolve(undefined);
      await answered;
    });
  });
});

describe("useRunTimeline attachments (ADR-0038)", () => {
  const preview: AttachmentMeta = { id: "1", kind: "image", name: "a.png", mimeType: "image/png", size: 4, previewUrl: "blob:local" };
  const stored: AttachmentMeta = { id: "1", kind: "image", name: "a.png", mimeType: "image/png", size: 4, width: 2, height: 2 };

  it("run.list attachments seed the entry (a reload shows them)", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([summary({ attachments: [stored] })]);
    await flush();
    expect(result.current.runs?.[0]?.attachments).toEqual([stored]);
  });

  it("sends attachments only when non-empty and echoes the previews optimistically", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([]);
    await flush();
    const req = [{ kind: "image" as const, name: "a.png", mimeType: "image/png", data: "AAAA" }];
    let submitted!: Promise<unknown>;
    await act(async () => {
      submitted = result.current.submitPrompt("claude-native", "hi", undefined, undefined, "queue", undefined, req, [preview]);
    });
    expect(client.nth("run.start", 0).params).toMatchObject({ attachments: req });
    await act(async () => {
      client.nth("run.start", 0).resolve({ runId: "run-2" });
      await submitted;
    });
    expect(result.current.runs?.[0]?.attachments).toEqual([preview]);

    await act(async () => {
      void result.current.submitPrompt("claude-native", "plain");
    });
    expect(client.nth("run.start", 1).params).not.toHaveProperty("attachments");
  });

  it("sends profileId only when defined (ADR-0041 S2w)", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([]);
    await flush();
    await act(async () => {
      void result.current.submitPrompt("claude-native", "as profile", undefined, undefined, "queue", undefined, undefined, undefined, 7);
    });
    expect(client.nth("run.start", 0).params).toMatchObject({ profileId: 7 });
    await act(async () => {
      void result.current.submitPrompt("claude-native", "plain");
    });
    expect(client.nth("run.start", 1).params).not.toHaveProperty("profileId");
  });

  it("mergeAttachments keeps the local thumbnail when the daemon's metadata arrives", () => {
    expect(mergeAttachments([preview], [stored])).toEqual([{ ...stored, previewUrl: "blob:local" }]);
    expect(mergeAttachments([preview], undefined)).toEqual([preview]);
    expect(mergeAttachments(undefined, [stored])).toEqual([stored]);
    expect(mergeAttachments([{ ...preview, id: "2" }], [stored])).toEqual([stored]);
  });
});

describe("useRunTimeline history source (ADR-0053)", () => {
  it("run timeline shows a truncated history notice: run.logs truncated:true flags the run", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([summary()]);
    await flush();
    await act(async () => {
      client.nth("run.logs", 0).resolve({ runId: "run-1", status: "done", truncated: true, events: [{ type: "chunk", text: "tail" }] } satisfies RunLogsResult);
    });
    await waitFor(() => expect(result.current.runs?.[0]?.truncated).toBe(true));
  });

  it("an attach terminal result that names a skeleton history carries its reason onto the run", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([summary({ Status: "running", FinishedAt: null })]);
    await flush();

    await act(async () => {
      client.nth("run.attach", 0).resolve({
        runId: "run-1",
        stopReason: "end_turn",
        historySource: "skeleton",
        skeletonReason: "rebuild_not_requested",
        canLoadFull: true,
      } satisfies RunAttachResult);
    });

    await waitFor(() => expect(result.current.runs?.[0]?.history).toEqual({ source: "skeleton", reason: "rebuild_not_requested", canLoadFull: true }));
  });

  it("loadFullHistory asks for detail full, replaces the items and records the rebuild", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([summary()]);
    await flush();
    await act(async () => {
      client.nth("run.logs", 0).resolve({ runId: "run-1", status: "done", historySource: "skeleton", skeletonReason: "rebuild_not_requested", canLoadFull: true, events: [{ type: "chunk", text: "trimmed" }] } satisfies RunLogsResult);
    });
    await waitFor(() => expect(result.current.runs?.[0]?.history?.source).toBe("skeleton"));
    expect(result.current.runs?.[0]?.items).toHaveLength(1);

    let done!: Promise<void>;
    await act(async () => {
      done = result.current.loadFullHistory("run-1");
      await Promise.resolve();
    });
    expect(result.current.runs?.[0]?.history?.loading).toBe(true);
    const full = client.nth("run.logs", 1);
    expect(full.params).toEqual({ runId: "run-1", detail: "full" });

    await act(async () => {
      full.resolve({ runId: "run-1", status: "done", historySource: "rebuilt", events: [{ type: "chunk", text: "the whole answer" }] } satisfies RunLogsResult);
      await done;
    });

    await waitFor(() => expect(result.current.runs?.[0]?.history).toEqual({ source: "rebuilt", loading: false }));
    expect(result.current.runs?.[0]?.items).toEqual([{ kind: "assistant", id: "assistant-0", text: "the whole answer" }]);
  });

  it("an ACP run (loadStartsAgent) sends confirmStart on the full request and carries the flag from the attach/logs result", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([summary()]);
    await flush();
    await act(async () => {
      client.nth("run.logs", 0).resolve({ runId: "run-1", status: "done", historySource: "skeleton", skeletonReason: "rebuild_not_requested", canLoadFull: true, loadStartsAgent: true, events: [] } satisfies RunLogsResult);
    });
    await waitFor(() => expect(result.current.runs?.[0]?.history).toEqual({ source: "skeleton", reason: "rebuild_not_requested", canLoadFull: true, loadStartsAgent: true }));

    let done!: Promise<void>;
    await act(async () => {
      done = result.current.loadFullHistory("run-1");
      await Promise.resolve();
    });
    expect(client.nth("run.logs", 1).params).toEqual({ runId: "run-1", detail: "full", confirmStart: true });
    await act(async () => {
      client.nth("run.logs", 1).reject(new Error("socket dropped"));
      await done;
    });
    // A failure keeps the button, and the next click still confirms first.
    await waitFor(() => expect(result.current.runs?.[0]?.history).toEqual({ source: "skeleton", reason: "rebuild_failed", canLoadFull: true, loadStartsAgent: true, loading: false }));
  });

  it("a degraded full-history answer stays a skeleton with the daemon's reason", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([summary()]);
    await flush();
    await act(async () => {
      client.nth("run.logs", 0).resolve({ runId: "run-1", status: "done", historySource: "skeleton", skeletonReason: "rebuild_not_requested", canLoadFull: true, events: [] } satisfies RunLogsResult);
    });
    await waitFor(() => expect(result.current.runs?.[0]?.history?.source).toBe("skeleton"));

    let done!: Promise<void>;
    await act(async () => {
      done = result.current.loadFullHistory("run-1");
      await Promise.resolve();
    });
    await act(async () => {
      client.nth("run.logs", 1).resolve({ runId: "run-1", status: "done", historySource: "skeleton", skeletonReason: "native_session_in_use", events: [] } satisfies RunLogsResult);
      await done;
    });

    await waitFor(() => expect(result.current.runs?.[0]?.history).toEqual({ source: "skeleton", reason: "native_session_in_use", loading: false }));
  });

  it("a failed full-history call surfaces rebuild_failed and keeps the button available", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([summary()]);
    await flush();
    await act(async () => {
      client.nth("run.logs", 0).resolve({ runId: "run-1", status: "done", historySource: "skeleton", skeletonReason: "rebuild_not_requested", canLoadFull: true, events: [] } satisfies RunLogsResult);
    });
    await waitFor(() => expect(result.current.runs?.[0]?.history?.source).toBe("skeleton"));

    let done!: Promise<void>;
    await act(async () => {
      done = result.current.loadFullHistory("run-1");
      await Promise.resolve();
    });
    await act(async () => {
      client.nth("run.logs", 1).reject(new Error("socket dropped"));
      await done;
    });

    await waitFor(() => expect(result.current.runs?.[0]?.history).toEqual({ source: "skeleton", reason: "rebuild_failed", canLoadFull: true, loading: false }));
  });

  it("a backfill without historySource leaves history undefined", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([summary()]);
    await flush();
    await act(async () => {
      client.nth("run.logs", 0).resolve({ runId: "run-1", status: "done", stopReason: "end_turn", events: [{ type: "chunk", text: "hi" }] } satisfies RunLogsResult);
    });

    await waitFor(() => expect(result.current.runs?.[0]?.items).toHaveLength(1));
    expect(result.current.runs?.[0]?.history).toBeUndefined();
    expect("history" in (result.current.runs?.[0] ?? {})).toBe(false);
  });
});
