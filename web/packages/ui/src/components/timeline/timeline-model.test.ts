import { describe, expect, it } from "vitest";

import { appendTimelineEvent, buildTimeline, latestMcpServers, type TimelineItem, type TimelineToolCallItem } from "@/hooks/use-run-timeline";
import { formatElapsed, timelineToText } from "@/components/timeline/timeline-text";
import type { RunLogEvent } from "@/lib/types";

function toolItem(items: TimelineItem[], toolCallId: string): TimelineToolCallItem {
  const found = items.find((i) => i.kind === "tool_call" && i.toolCallId === toolCallId);
  if (!found || found.kind !== "tool_call") throw new Error(`no tool call ${toolCallId}`);
  return found;
}

describe("appendTimelineEvent", () => {
  it("coalesces consecutive same-role text into one item and splits on a role change", () => {
    const items = buildTimeline([
      { type: "chunk", text: "hello " },
      { type: "chunk", text: "world" },
      { type: "thinking", text: "hmm" },
      { type: "chunk", text: "back" },
    ]);

    expect(items.map((i) => i.kind)).toEqual(["assistant", "thinking", "assistant"]);
    expect(items[0]).toMatchObject({ kind: "assistant", text: "hello world" });
    expect(items[2]).toMatchObject({ kind: "assistant", text: "back" });
  });

  it("shows a session note streamed live the way run.logs shows it after a reload (#1722)", () => {
    // run.attach and run.logs both send a session note as a chunk that is its own blockquote paragraph.
    const events: RunLogEvent[] = [
      { type: "chunk", text: "\n\n> glm does not support resuming a session\n\n" },
      { type: "chunk", text: "Here is the answer." },
    ];
    const live = events.reduce<TimelineItem[]>((items, e) => appendTimelineEvent(items, e), []);

    expect(live).toEqual(buildTimeline(events));
    expect(live).toHaveLength(1);
    expect(live[0]).toMatchObject({ kind: "assistant", text: "\n\n> glm does not support resuming a session\n\nHere is the answer." });
  });

  it("keeps every untouched item's object identity when appending", () => {
    const before = buildTimeline([
      { type: "chunk", text: "one" },
      { type: "thinking", text: "two" },
      { type: "chunk", text: "three" },
    ]);
    const after = appendTimelineEvent(before, { type: "chunk", text: " more" });

    // This identity guarantee is what makes TimelineRow's memo actually
    // skip work -- without it every row re-renders on every chunk.
    expect(after[0]).toBe(before[0]);
    expect(after[1]).toBe(before[1]);
    expect(after[2]).not.toBe(before[2]);
    expect(after[2]).toMatchObject({ text: "three more" });
    // The id is assigned once and survives the append.
    expect(after[2]!.id).toBe(before[2]!.id);
  });

  it("merges a tool call by toolCallId rather than replacing it", () => {
    let items = buildTimeline([
      { type: "tool_call", toolCallId: "t1", toolName: "Bash", title: "echo hi", status: "running", input: { command: "echo hi" } },
    ]);
    expect(items).toHaveLength(1);

    // The completion event carries status/result only -- ACP's
    // tool_call_update is a partial update (ADR 0008).
    items = appendTimelineEvent(items, { type: "tool_call", toolCallId: "t1", status: "success", result: { output: "hi" } });

    expect(items).toHaveLength(1);
    const call = toolItem(items, "t1");
    expect(call.status).toBe("success");
    expect(call.result).toEqual({ output: "hi" });
    // Identity fields survive the partial update.
    expect(call.toolName).toBe("Bash");
    expect(call.title).toBe("echo hi");
    expect(call.input).toEqual({ command: "echo hi" });
  });

  it("treats an ACP tool_call with no status as running", () => {
    const items = buildTimeline([{ type: "tool_call", toolCallId: "t1", toolName: "execute" }]);
    expect(toolItem(items, "t1").status).toBe("running");
  });

  it("does not throw on malformed or unknown events", () => {
    const malformed: RunLogEvent[] = [
      { type: "chunk" }, // no text
      { type: "chunk", text: "" }, // empty text
      { type: "tool_call" }, // no toolCallId
      { type: "done", stopReason: "end_turn" },
      { type: "permission_request", requestId: "r1", summary: "s", options: [] },
      { type: "todo_list", text: "future event kind" },
    ];

    const items = buildTimeline(malformed);
    // Only the unrecognised type becomes a row; the rest are ignored (or,
    // for "permission_request", handled elsewhere -- see RunEntry.pendingPermission).
    expect(items).toEqual([{ kind: "unknown", id: "unknown-0", eventType: "todo_list" }]);
  });

  it("does not throw on a malformed permission_resolved event, and still records it", () => {
    const items = buildTimeline([{ type: "permission_resolved" }]);

    expect(items).toEqual([{ kind: "permission", id: "permission-0", requestId: "", optionId: "", reason: undefined }]);
  });

  it("adds no row for a per-turn 'usage' event (ADR-0020)", () => {
    const items = buildTimeline([
      { type: "chunk", text: "hi" },
      { type: "usage", usage: { source: "claude_result", inputTokens: 10 } } as unknown as RunLogEvent,
      { type: "done", stopReason: "end_turn" },
    ]);

    expect(items.map((i) => i.kind)).not.toContain("unknown");
  });

  it("renders a 'raw' event ((removed 2026-12-09, see git history)) as a fallback row, keeping its ACP kind", () => {
    // The daemon forwards an ACP session-update kind it doesn't recognize
    // (e.g. "plan") as a "raw" wire event instead of dropping it. The wire
    // `type` is always the generic "raw" -- not informative on its own --
    // so the fallback row keeps the event's own `kind`/`payload` fields
    // too, letting the renderer show "plan" instead of "raw".
    const items = buildTimeline([{ type: "raw", kind: "plan", payload: { sessionUpdate: "plan" } } as RunLogEvent]);
    expect(items).toEqual([
      { kind: "unknown", id: "unknown-0", eventType: "raw", rawKind: "plan", rawPayload: { sessionUpdate: "plan" } },
    ]);
  });

  it("benign ACP session updates produce no timeline item", () => {
    const kinds = ["available_commands_update", "session_info_update", "current_mode_update", "config_option_update", "usage_update"];
    const items = buildTimeline([
      { type: "chunk", text: "hi" } as RunLogEvent,
      ...kinds.map((kind) => ({ type: "raw", kind, payload: { sessionUpdate: kind } }) as RunLogEvent),
    ]);
    expect(items.map((i) => i.kind)).toEqual(["assistant"]);
  });

  it("a plan raw event still produces an unknown row", () => {
    const items = buildTimeline([
      { type: "raw", kind: "available_commands_update", payload: {} } as RunLogEvent,
      { type: "raw", kind: "plan", payload: { sessionUpdate: "plan" } } as RunLogEvent,
    ]);
    expect(items).toEqual([
      { kind: "unknown", id: "unknown-0", eventType: "raw", rawKind: "plan", rawPayload: { sessionUpdate: "plan" } },
    ]);
  });

  describe("permission_resolved", () => {
    it.each(["human", "auto_accept", "auto_safe", "timeout"] as const)("records reason %s as its own permission item", (reason) => {
      const items = buildTimeline([{ type: "permission_resolved", requestId: "r1", optionId: "allow-1", reason }]);

      expect(items).toEqual([{ kind: "permission", id: "permission-0", requestId: "r1", optionId: "allow-1", reason }]);
    });

    it("records no reason at all for an older server payload that never sent one", () => {
      const items = buildTimeline([{ type: "permission_resolved", requestId: "r1", optionId: "allow-1" }]);

      expect(items).toEqual([{ kind: "permission", id: "permission-0", requestId: "r1", optionId: "allow-1", reason: undefined }]);
    });

    it("records a reason this build has never heard of as-is, rather than dropping it", () => {
      const items = buildTimeline([{ type: "permission_resolved", requestId: "r1", optionId: "allow-1", reason: "some_future_reason" }]);

      expect(items).toEqual([{ kind: "permission", id: "permission-0", requestId: "r1", optionId: "allow-1", reason: "some_future_reason" }]);
    });

    it("does not disturb earlier items' identity", () => {
      const before = buildTimeline([{ type: "chunk", text: "hello" }]);
      const after = appendTimelineEvent(before, { type: "permission_resolved", requestId: "r1", optionId: "allow-1", reason: "human" });

      expect(after[0]).toBe(before[0]);
      expect(after).toHaveLength(2);
      expect(after[1]).toMatchObject({ kind: "permission", reason: "human" });
    });
  });


  it("appendTimelineEvent ignores mcp_servers", () => {
    const before = buildTimeline([{ type: "chunk", text: "hello" }]);
    const after = appendTimelineEvent(before, {
      type: "mcp_servers",
      mcpServers: [{ name: "github", transport: "stdio", status: "active" }],
    });

    // The event folds into RunEntry.mcpServers instead (see use-run-timeline);
    // it must not become a transcript row, not even an "unknown" placeholder.
    expect(after).toBe(before);
  });

  it("latestMcpServers returns the last event's list", () => {
    const first = [{ name: "a", transport: "stdio" as const, status: "active" as const }];
    const last = [{ name: "b", transport: "http" as const, status: "failed" as const, reason: "failed_to_start" as const }];
    const events = [
      { type: "chunk", text: "hi" },
      { type: "mcp_servers", mcpServers: first },
      { type: "mcp_servers", mcpServers: last },
    ];

    expect(latestMcpServers(events)).toBe(last);
    expect(latestMcpServers([{ type: "mcp_servers" }])).toBeUndefined();
    expect(latestMcpServers([{ type: "chunk", text: "none" }])).toBeUndefined();
  });

  it("folds 2000 chunk events into one item in linear time", () => {
    const events: RunLogEvent[] = Array.from({ length: 2000 }, (_, i) => ({ type: "chunk", text: `line ${i}\n` }));

    const started = performance.now();
    const items = buildTimeline(events);
    const elapsed = performance.now() - started;

    expect(items).toHaveLength(1);
    // Generous headroom: the point is to catch a quadratic regression
    // (2000 events copying a 2000-item array each time), not to benchmark.
    expect(elapsed).toBeLessThan(1000);
  });
});

describe("timelineToText", () => {
  it("renders the turn as readable plain text with tool calls as one-line markers", () => {
    const items = buildTimeline([
      { type: "user", text: "ignored" }, // not a wire type -> unknown row
      { type: "thinking", text: "let me look" },
      { type: "chunk", text: "Here is the answer." },
      { type: "tool_call", toolCallId: "t1", toolName: "Bash", title: "go test", status: "success" },
    ]);

    expect(timelineToText("run the tests", items)).toBe(
      ["> run the tests", "", "[unrecognised event: user]", "[thinking] let me look", "Here is the answer.", "[tool] Bash: go test (success)", ""].join("\n"),
    );
  });
});

describe("formatElapsed", () => {
  it("renders sub-minute durations in seconds and longer ones in minutes", () => {
    expect(formatElapsed("2024-01-01T00:00:00Z", "2024-01-01T00:00:01.400Z")).toBe("1.4s");
    expect(formatElapsed("2024-01-01T00:00:00Z", "2024-01-01T00:02:07Z")).toBe("2m 07s");
  });

  it("returns null rather than NaN for an unparseable timestamp", () => {
    expect(formatElapsed("not a date", "2024-01-01T00:00:00Z")).toBeNull();
  });
});
