import { act } from "react";
import { describe, expect, it } from "vitest";

import { cadenceLabel, describeWatchError, nextPollLabel, prWatchPhase, usePrWatch, usePrWatchActions, watchingSummary } from "@/lib/pr-watch";
import { prWatch, PrWatchDaemon } from "@/test/pr-watch-fixtures";
import { renderHookWithDaemon } from "@/test/render-with-daemon";
import { RpcError } from "@/lib/ws-client";

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 10; i++) await Promise.resolve();
  });
}

describe("pr-watch helpers", () => {
  it("names the phase from the watch status", () => {
    expect(prWatchPhase(undefined)).toBe("off");
    expect(prWatchPhase(prWatch())).toBe("watching");
    expect(prWatchPhase(prWatch({ status: "completed" }))).toBe("completed");
    expect(prWatchPhase(prWatch({ status: "ended" }))).toBe("ended");
  });

  it("words the cadence and the next poll", () => {
    const now = Date.parse("2026-12-08T10:00:00Z");
    expect(cadenceLabel(5)).toBe("every 5 min");
    expect(cadenceLabel(60)).toBe("every hour");
    expect(cadenceLabel(0)).toBe("");
    expect(nextPollLabel({ nextPollAt: "2026-12-08T10:03:00Z" }, now)).toBe("next check in 3 min");
    expect(nextPollLabel({ nextPollAt: "2026-12-08T09:59:00Z" }, now)).toBe("next check shortly");
    expect(nextPollLabel({}, now)).toBe("");
    expect(watchingSummary(prWatch({ nextPollAt: "2026-12-08T10:03:00Z" }), now)).toBe("Watching · every 5 min · next check in 3 min");
  });

  it("words the refusals", () => {
    expect(describeWatchError(new RpcError("pr.watch: 20 PR watches are already active; unwatch one first", "conflict"))).toMatch(/limit is 20/);
    expect(describeWatchError(new RpcError("pr.watch: task has no pull request", "invalid_params"))).toBe("task has no pull request");
  });
});

describe("pr-watch hooks", () => {
  it("reads pr.watches for the task and refetches on watch.pr", async () => {
    const d = new PrWatchDaemon();
    d.watches.set(5, prWatch());
    const { result } = renderHookWithDaemon(() => usePrWatch(5), d, { initialProps: null });
    await flush();
    expect(result.current.data?.watch?.prNumber).toBe(42);
    expect(d.callsOf("pr.watches")).toHaveLength(1);
    d.watches.set(5, prWatch({ status: "completed" }));
    await act(async () => d.emit("watch.pr", { watchId: 1, taskId: 5, prNumber: 42, events: [{ id: "e1", event: "merged", headSha: "abc" }] }));
    await flush();
    expect(d.callsOf("pr.watches")).toHaveLength(2);
    expect(result.current.data?.watch?.status).toBe("completed");
  });

  it("watch and unwatch call the RPCs, refetch, and keep a refusal as text", async () => {
    const d = new PrWatchDaemon();
    const { result } = renderHookWithDaemon(() => ({ q: usePrWatch(5), a: usePrWatchActions(5) }), d, { initialProps: null });
    await flush();
    expect(result.current.q.data?.watch).toBeUndefined();
    await act(async () => {
      await result.current.a.watch();
    });
    await flush();
    expect(d.callsOf("pr.watch")).toEqual([{ method: "pr.watch", params: { taskId: 5 } }]);
    expect(result.current.q.data?.watch?.status).toBe("active");
    await act(async () => {
      await result.current.a.unwatch();
    });
    await flush();
    expect(result.current.q.data?.watch?.status).toBe("ended");
    d.watchError = new RpcError("pr.watch: 20 PR watches are already active; unwatch one first", "conflict");
    await act(async () => {
      await result.current.a.watch();
    });
    expect(result.current.a.error).toMatch(/limit is 20/);
  });
});
