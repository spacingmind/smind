import { act } from "react";
import { fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { TaskDetailPane } from "@/components/task-detail";
import type { Chat, ChatCompaction, Task } from "@/lib/types";
import { FakeWsClient } from "@/test/fake-ws-client";
import { renderWithClientProp as render } from "@/test/render-with-daemon";

afterEach(() => window.localStorage.clear());

const TASK: Task = {
  inPlace: false,
  ID: 1,
  WorkspaceID: 3,
  SpaceID: null,
  Title: "Long chat",
  Status: "active",
  WorktreePath: "/tmp/a",
  Branch: "task-a",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
  ArchivedAt: null,
};
const CHAT: Chat = { ID: 10, TaskID: 1, Title: "Chat", Provider: "claude-native", AgentSession: null, CreatedAt: "2024-01-01T00:00:00Z", ArchivedAt: null };
const COMPACTION: ChatCompaction = {
  id: 7,
  createdAt: "2026-12-07T09:30:00Z",
  actor: "human",
  summary: "1. User: build the parser\n   Assistant: done",
  keptFromRunId: "r9",
  turnsSummarised: 5,
  turnsKept: 3,
  sizeBytes: 3600,
  tokenEstimate: 900,
  omitted: { turns: 5, toolCalls: 12, toolFailures: 2, permissionDecisions: 4 },
  delivered: false,
  active: true,
};

async function flush() {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

describe("chat compaction (#1151)", () => {
  it("compact_action_calls_chat_compact_and_shows_the_banner", async () => {
    const client = new FakeWsClient();
    render(<TaskDetailPane client={client} task={TASK} chat={CHAT} isDefaultChat />);
    expect(screen.queryByTestId("chat-compaction-banner")).toBeNull();

    fireEvent.click(screen.getByTestId("chat-compact-action"));
    fireEvent.change(screen.getByTestId("chat-compact-keep"), { target: { value: "3" } });
    fireEvent.click(screen.getByTestId("chat-compact-confirm"));
    expect(client.nth("chat.compact").params).toEqual({ chatId: 10, keepTurns: 3 });

    await act(async () => client.nth("chat.compact").resolve({ compaction: COMPACTION }));
    await flush();
    expect(screen.queryByTestId("chat-compact-panel")).toBeNull();
    const facts = screen.getByTestId("chat-compaction-facts");
    expect(facts).toHaveTextContent("5 older turns summarised, 3 kept verbatim, about 900 tokens");
    expect(facts).toHaveTextContent("Full history stays stored");
  });

  it("a_refused_compaction_stays_in_the_panel_with_its_reason", async () => {
    const client = new FakeWsClient();
    render(<TaskDetailPane client={client} task={TASK} chat={CHAT} isDefaultChat />);
    fireEvent.click(screen.getByTestId("chat-compact-action"));
    fireEvent.click(screen.getByTestId("chat-compact-confirm"));
    await act(async () => client.nth("chat.compact").reject(new Error("chat.compact: nothing to compact")));
    await flush();
    expect(screen.getByTestId("chat-compact-error")).toHaveTextContent("nothing to compact");
    expect(screen.queryByTestId("chat-compaction-banner")).toBeNull();
  });

  it("summary_and_omission_note_are_shown_on_demand", async () => {
    const client = new FakeWsClient();
    render(<TaskDetailPane client={client} task={TASK} chat={{ ...CHAT, compaction: COMPACTION }} isDefaultChat />);
    expect(screen.queryByTestId("chat-compaction-summary")).toBeNull();
    fireEvent.click(screen.getByTestId("chat-compaction-toggle"));
    expect(client.nth("chat.compactions").params).toEqual({ chatId: 10 });
    expect(screen.getByTestId("chat-compaction-summary")).toHaveTextContent("build the parser");
    expect(screen.getByTestId("chat-compaction-omitted")).toHaveTextContent("12 tool call(s) and their results (2 failed), 4 permission decision(s)");
  });

  it("restore_calls_chat_compactRestore_and_clears_the_banner", async () => {
    const client = new FakeWsClient();
    render(<TaskDetailPane client={client} task={TASK} chat={{ ...CHAT, compaction: COMPACTION }} isDefaultChat />);
    fireEvent.click(screen.getByTestId("chat-compaction-restore"));
    expect(client.nth("chat.compactRestore").params).toEqual({ chatId: 10 });
    await act(async () => client.nth("chat.compactRestore").resolve({ compaction: { ...COMPACTION, active: false, restoredAt: "2026-12-07T09:31:00Z" } }));
    await flush();
    expect(screen.queryByTestId("chat-compaction-banner")).toBeNull();
  });

  it("restore_is_disabled_once_a_run_started_from_the_view", () => {
    render(<TaskDetailPane client={new FakeWsClient()} task={TASK} chat={{ ...CHAT, compaction: { ...COMPACTION, delivered: true } }} isDefaultChat />);
    expect(screen.getByTestId("chat-compaction-restore")).toBeDisabled();
  });
});
