import { act, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { TaskDetailPane } from "@/components/task-detail";
import { FakeWsClient } from "@/test/fake-ws-client";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import type { Chat, Task } from "@/lib/types";

const TASK: Task = {
  inPlace: false,
  ID: 1,
  WorkspaceID: 1,
  SpaceID: null,
  Title: "Task A",
  Status: "active",
  WorktreePath: "/tmp/a",
  Branch: "task-a",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
  ArchivedAt: null,
};
const CHAT: Chat = {
  ID: 10,
  TaskID: TASK.ID,
  Title: "Chat",
  Provider: null,
  AgentSession: null,
  CreatedAt: "2024-01-01T00:00:00Z",
  ArchivedAt: null,
};

describe("task detail validation block", () => {
  it("is absent with no validations", async () => {
    const client = new FakeWsClient();
    render(<TaskDetailPane client={client} task={TASK} chat={CHAT} isDefaultChat />);
    await act(async () => { try { client.nth("run.list", 0).resolve([]); } catch {} });
    await act(async () => { try { client.nth("validation.list", 0).resolve([]); } catch {} });
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.queryByTestId("validation-card")).toBeNull();
  });

  it("is present with a validation", async () => {
    const client = new FakeWsClient();
    render(<TaskDetailPane client={client} task={TASK} chat={CHAT} isDefaultChat />);
    await act(async () => { try { client.nth("run.list", 0).resolve([]); } catch {} });
    await act(async () => {
      try {
        client.nth("validation.list", 0).resolve([
          { id: 1, taskId: 1, contractId: 1, contractVersion: 1, commitSha: "a".repeat(40), status: "pass", mergeReady: true, createdAt: "2024-01-01T00:00:00Z" },
        ]);
      } catch {}
    });
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.getByTestId("validation-card")).toBeTruthy();
  });
});
