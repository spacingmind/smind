import { act } from "react";
import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { TaskDetailPane } from "@/components/task-detail";
import type { Chat, RunCarry, RunSummary, Task } from "@/lib/types";
import { FakeWsClient } from "@/test/fake-ws-client";
import { renderWithClientProp as render } from "@/test/render-with-daemon";

const TASK: Task = { inPlace: false, ID: 1, WorkspaceID: 1, SpaceID: null, Title: "T", Status: "active", WorktreePath: "/tmp/a", Branch: "t", CreatedAt: "2024-01-01T00:00:00Z", UpdatedAt: "2024-01-01T00:00:00Z", ArchivedAt: null };
const CHAT: Chat = { ID: 10, TaskID: 1, Title: "Chat", Provider: "glm", AgentSession: null, CreatedAt: "2024-01-01T00:00:00Z", ArchivedAt: null };

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 5; i++) await Promise.resolve();
  });
}

function summary(id: string, provider: string, carry: RunCarry | undefined, minute: number): RunSummary {
  return {
    ID: id,
    TaskID: 1,
    ChatID: CHAT.ID,
    Provider: provider,
    Prompt: `prompt ${id}`,
    Status: "done",
    StartedAt: `2024-01-01T00:0${minute}:00Z`,
    FinishedAt: `2024-01-01T00:0${minute}:05Z`,
    StopReason: "end_turn",
    Err: "",
    PermissionMode: "",
    AutoAccept: false,
    ThinkingLevel: "",
    ...(carry ? { carry } : {}),
  };
}

describe("TaskDetailPane provider boundaries (#1147)", () => {
  it("marks only the turns that start on another provider, in timeline order", async () => {
    const client = new FakeWsClient();
    render(<TaskDetailPane client={client} task={TASK} chat={CHAT} isDefaultChat />);
    client.nth("run.list", 0).resolve([
      summary("run-1", "claude-native", "none", 1),
      summary("run-2", "claude-native", "native", 2),
      summary("run-3", "glm", "summary", 3),
      summary("run-4", "glm", "native", 4),
    ]);
    await flush();
    for (let i = 0; i < 4; i++) {
      const call = client.nth("run.logs", i);
      call.resolve({ runId: (call.params as { runId: string }).runId, status: "done", stopReason: "end_turn", err: "", events: [] });
    }
    await flush();

    const boundaries = screen.getAllByTestId("provider-boundary");
    expect(boundaries.map((b) => b.getAttribute("data-run-id"))).toEqual(["run-3"]);
    expect(boundaries[0]).toHaveAttribute("data-carry", "summary");
    expect(screen.getByTestId("provider-boundary-divider")).toHaveAccessibleName(/^Continued on .+ · earlier turns carried as a summary$/);
    // The marker sits between the last claude-native turn and the first glm turn.
    const order = Array.from(document.querySelectorAll("[data-testid='run-entry'], [data-testid='provider-boundary']")).map(
      (el) => `${el.getAttribute("data-testid")}:${el.getAttribute("data-run-id")}`,
    );
    expect(order).toEqual(["run-entry:run-1", "run-entry:run-2", "provider-boundary:run-3", "run-entry:run-3", "run-entry:run-4"]);
    // Nothing is fetched until the summary is opened.
    expect(client.calls.filter((c) => c.method === "run.carriedSummary")).toEqual([]);
  });

  it("loads daemon boundaries and rewinds to a boundary in place (#1295)", async () => {
    const client = new FakeWsClient();
    render(<TaskDetailPane client={client} task={TASK} chat={CHAT} isDefaultChat />);
    client.nth("run.list", 0).resolve([
      summary("run-1", "claude-native", "none", 1),
      summary("run-2", "glm", "summary", 2),
      summary("run-3", "glm", "native", 3),
    ]);
    await flush();
    for (let i = 0; i < 3; i++) {
      const call = client.nth("run.logs", i);
      call.resolve({ runId: (call.params as { runId: string }).runId, status: "done", stopReason: "end_turn", err: "", events: [] });
    }
    const boundaryCalls = client.calls.filter((c) => c.method === "chat.boundaries");
    boundaryCalls[boundaryCalls.length - 1].resolve({
      items: [
        {
          id: 9,
          chatId: CHAT.ID,
          fromProvider: "claude-native",
          toProvider: "glm",
          beforeRunId: "run-1",
          afterRunId: "run-2",
          reason: "fallback",
          carryMode: "summary",
          createdAt: "2024-01-01T00:02:00Z",
        },
      ],
    });
    await flush();

    expect(screen.getByTestId("provider-boundary-divider")).toHaveAccessibleName(/^Continued on .+ \(fallback\) · earlier turns carried as a summary$/);
    const rewindBtn = screen.getByTestId("provider-boundary-rewind");
    fireEvent.click(rewindBtn);
    await flush();

    const rewindCall = client.nth("chat.rewind", 0);
    expect(rewindCall.params).toEqual({ chatId: CHAT.ID, boundaryId: 9 });
    rewindCall.resolve({
      boundary: {
        id: 9,
        chatId: CHAT.ID,
        fromProvider: "claude-native",
        toProvider: "glm",
        beforeRunId: "run-1",
        afterRunId: "run-2",
        reason: "fallback",
        carryMode: "summary",
        createdAt: "2024-01-01T00:02:00Z",
        rewoundAt: "2024-01-01T00:05:00Z",
      },
      retiredRunIds: ["run-2", "run-3"],
      restoredProvider: "claude-native",
      resumedHandle: true,
      chat: { ...CHAT, Provider: "claude-native" },
    });
    await flush();

    const remaining = Array.from(document.querySelectorAll("[data-testid='run-entry']")).map((el) => el.getAttribute("data-run-id"));
    expect(remaining).toEqual(["run-1"]);
    expect(screen.queryByTestId("provider-boundary")).toBeNull();
  });
});
