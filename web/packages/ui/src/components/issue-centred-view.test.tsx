import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import { ConnectedIssueCentredView, IssueCentredView } from "@/components/issue-centred-view";
import type { Task } from "@/lib/types";
import type { WsClientLike } from "@/lib/ws-client";

function makeTask(overrides: Partial<Task> & { ID: number; Title: string }): Task {
  return {
    inPlace: false,
    WorkspaceID: 4,
    SpaceID: null,
    Status: "active",
    WorktreePath: "/tmp/wt",
    Branch: "smind/task-1175",
    CreatedAt: "2026-12-06T00:00:00Z",
    UpdatedAt: "2026-12-06T01:00:00Z",
    ArchivedAt: null,
    ...overrides,
  };
}

const SAMPLE_TASKS: Task[] = [
  makeTask({
    ID: 101,
    Title: "Backend task relations (#1175)",
    Branch: "smind/task-1175-backend",
    PRNumber: 420,
    PRRepo: "spacingmind/smind",
    prSummary: {
      number: 420,
      repo: "spacingmind/smind",
      url: "https://github.com/spacingmind/smind/pull/420",
      title: "feat: task relations (#1175)",
      state: "open",
    },
    validations: [
      {
        id: 55,
        taskId: 101,
        validatorTaskId: 103,
        validatorProfile: "validator-codex",
        commitSha: "abcdef1234567890abcdef1234567890abcdef12",
        status: "pass",
        ciState: "success",
      },
    ],
    relations: [
      {
        type: "same-issue",
        direction: "peer",
        taskId: 102,
        taskTitle: "UI issue view (#1175)",
        issueNumber: 1175,
        state: "active",
      },
    ],
  }),
  makeTask({
    ID: 102,
    Title: "UI issue view (#1175)",
    Branch: "smind/task-1175-ui",
    PRNumber: 421,
    PRRepo: "spacingmind/smind",
    prSummary: {
      number: 421,
      repo: "spacingmind/smind",
      url: "https://github.com/spacingmind/smind/pull/421",
      title: "feat(ui): issue-centred view (#1175)",
      state: "open",
    },
    validations: [
      {
        id: 56,
        taskId: 102,
        validatorProfile: "validator",
        commitSha: "1234567890abcdef1234567890abcdef12345678",
        status: "running",
      },
    ],
  }),
];

describe("IssueCentredView", () => {
  it("lists every task, validation and PR for the issue and supports jumping to tasks", () => {
    const onBack = vi.fn();
    const onJumpToTask = vi.fn();

    render(
      <IssueCentredView
        issueNumber={1175}
        workspaceTitle="smind (Mac)"
        tasks={SAMPLE_TASKS}
        onBack={onBack}
        onJumpToTask={onJumpToTask}
      />,
    );

    expect(screen.getByTestId("issue-view-title")).toHaveTextContent("Issue #1175");
    expect(screen.getByTestId("issue-view-counts")).toHaveTextContent("2 tasks");
    expect(screen.getByTestId("issue-view-counts")).toHaveTextContent("2 validations");
    expect(screen.getByTestId("issue-view-counts")).toHaveTextContent("2 PRs");

    // Tasks
    expect(screen.getAllByTestId("issue-view-task-row")).toHaveLength(2);
    expect(screen.getAllByText("Backend task relations (#1175)").length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText("UI issue view (#1175)").length).toBeGreaterThanOrEqual(1);

    // Validations
    const valRows = screen.getAllByTestId("issue-view-validation-row");
    expect(valRows).toHaveLength(2);
    expect(screen.getByText("abcdef1")).toBeInTheDocument();
    expect(screen.getByText("validator-codex")).toBeInTheDocument();
    expect(screen.getByText("pass")).toBeInTheDocument();
    expect(screen.getByText("running")).toBeInTheDocument();

    // PRs
    const prRows = screen.getAllByTestId("issue-view-pr-row");
    expect(prRows).toHaveLength(2);
    expect(screen.getByText("#420")).toBeInTheDocument();
    expect(screen.getByText("feat: task relations (#1175)")).toBeInTheDocument();
    expect(screen.getByText("#421")).toBeInTheDocument();

    // Navigation callbacks
    fireEvent.click(screen.getByTestId("issue-view-back"));
    expect(onBack).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getAllByTestId("issue-view-open-task")[0]!);
    expect(onJumpToTask).toHaveBeenCalledWith(101);
  });

  it("loads tasks from task.list with issueNumber via ConnectedIssueCentredView", async () => {
    const call = vi.fn().mockResolvedValue(SAMPLE_TASKS);
    const client = { call } as unknown as WsClientLike;
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });

    render(
      <QueryClientProvider client={qc}>
        <ConnectedIssueCentredView
          client={client}
          workspaceId={4}
          workspaceTitle="smind (Mac)"
          issueNumber={1175}
          onBack={vi.fn()}
          onJumpToTask={vi.fn()}
        />
      </QueryClientProvider>,
    );

    expect(await screen.findByText("feat: task relations (#1175)")).toBeInTheDocument();
    expect(call).toHaveBeenCalledWith("task.list", { workspaceId: 4, issueNumber: 1175 });
  });
});
