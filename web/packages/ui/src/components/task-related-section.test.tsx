import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

import { TaskRelatedSection } from "@/components/task-related-section";
import type { Task, TaskRelation } from "@/lib/types";
import { useRelatedBackStore } from "@/stores/related-back-store";

const SAMPLE_RELATIONS: TaskRelation[] = [
  {
    type: "handoff",
    direction: "incoming",
    taskId: 12,
    taskTitle: "Peer backend relations",
    state: "accepted",
  },
  {
    type: "validates",
    direction: "incoming",
    taskId: 15,
    taskTitle: "Validator run",
    commitSha: "deadbeef1234567890abcdef1234567890abcdef",
    validationId: 7,
    state: "pass",
  },
  {
    type: "continues",
    direction: "outgoing",
    taskId: 9,
    taskTitle: "Earlier attempt",
    state: "active",
  },
  {
    type: "same-issue",
    direction: "peer",
    taskId: 18,
    taskTitle: "UI polish for #1175",
    issueNumber: 1175,
    state: "active",
  },
  {
    type: "same-pr",
    direction: "peer",
    taskId: 21,
    taskTitle: "PR #420 review",
    prNumber: 420,
    state: "open",
  },
  {
    type: "remote",
    direction: "outgoing",
    taskTitle: "Linux runner build",
    hostAlias: "homelab",
    remoteTaskId: "r-99",
    state: "running",
  },
];

const taskOf = (ID: number, Title: string): Task => ({
  inPlace: false,
  ID,
  WorkspaceID: 1,
  SpaceID: null,
  Title,
  Status: "active",
  WorktreePath: null,
  Branch: null,
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
  ArchivedAt: null,
});

describe("TaskRelatedSection Back (UX flow 2)", () => {
  beforeEach(() => useRelatedBackStore.setState({ hops: [] }));

  it("opening a row leaves a hop; the opened task offers Back, which returns and clears it", () => {
    const jump = vi.fn();
    const origin = taskOf(1, "Origin task");
    const { unmount } = render(<TaskRelatedSection relations={SAMPLE_RELATIONS} onJumpToTask={jump} task={origin} />);
    expect(screen.queryByTestId("task-related-back")).toBeNull();
    openPill("validations");
    fireEvent.click(screen.getByTestId("task-related-row"));
    expect(jump).toHaveBeenCalledWith(15);
    unmount();

    // The opened task (15) has its own relations; Back leads to the origin.
    const back = vi.fn();
    render(<TaskRelatedSection relations={SAMPLE_RELATIONS} onJumpToTask={back} task={taskOf(15, "Validator run")} />);
    const button = screen.getByTestId("task-related-back");
    expect(button).toHaveTextContent("Back to Origin task");
    fireEvent.click(button);
    expect(back).toHaveBeenCalledWith(1);
    expect(screen.queryByTestId("task-related-back")).toBeNull();
    expect(useRelatedBackStore.getState().hops).toEqual([]);
  });

  it("is not offered on an unrelated task, and shows even when the opened task has no relations", () => {
    useRelatedBackStore.getState().push({ fromTaskId: 1, fromTitle: "Origin task", toTaskId: 15 });
    const { unmount } = render(<TaskRelatedSection relations={[]} onJumpToTask={vi.fn()} task={taskOf(99, "Other")} />);
    expect(screen.queryByTestId("task-related-section")).toBeNull();
    unmount();
    render(<TaskRelatedSection relations={[]} onJumpToTask={vi.fn()} task={taskOf(15, "Validator run")} />);
    expect(screen.getByTestId("task-related-back")).toBeInTheDocument();
    expect(screen.queryByTestId("task-related-pill")).toBeNull();
  });
});

const openPill = (kind: string) => fireEvent.click(document.querySelector(`[data-testid="task-related-pill"][data-kind="${kind}"]`)!);

describe("TaskRelatedSection", () => {
  it("groups every relation type into one pill each on a single non-wrapping line", () => {
    render(<TaskRelatedSection relations={SAMPLE_RELATIONS} issueNumbers={[1175]} />);
    const section = screen.getByTestId("task-related-section");
    expect(section.className).toContain("flex-nowrap");
    expect(section.className).toContain("overflow-x-auto");
    const kinds = screen.getAllByTestId("task-related-pill").map((p) => p.getAttribute("data-kind"));
    // Live groups first (kind order within them), then the settled ones.
    expect(kinds).toEqual(["same-issue", "continues", "issue-pr", "remote", "validations", "handoff"]);
    expect(screen.queryByTestId("task-related-row")).toBeNull();
  });

  it("shows counts per kind and status segments", () => {
    const many: TaskRelation[] = [
      ...[1, 2, 3, 4].map((id): TaskRelation => ({ type: "validates", direction: "incoming", taskId: id, taskTitle: `v${id}`, state: "pass" })),
      { type: "validates", direction: "incoming", taskId: 5, taskTitle: "v5", state: "fail" },
      { type: "same-issue", direction: "peer", taskId: 6, taskTitle: "s", issueNumber: 1137 },
      { type: "same-issue", direction: "peer", taskId: 7, taskTitle: "s2", issueNumber: 1137 },
    ];
    render(<TaskRelatedSection relations={many} />);
    const summaries = Object.fromEntries(
      screen.getAllByTestId("task-related-pill").map((p) => [p.getAttribute("data-kind"), p.querySelector("[data-testid=task-related-pill-summary]")!.textContent]),
    );
    expect(summaries).toEqual({ validations: "1 fail · 4 pass", "same-issue": "2" });
    // The failed validation makes Validations the first pill.
    expect(screen.getAllByTestId("task-related-pill")[0]).toHaveAttribute("data-kind", "validations");
  });

  it("a pill opens a panel of rows; a row jumps to its task and closes the panel", () => {
    const onJumpToTask = vi.fn();
    render(<TaskRelatedSection relations={SAMPLE_RELATIONS} issueNumbers={[1175]} onJumpToTask={onJumpToTask} />);
    openPill("validations");
    const panel = screen.getByTestId("task-related-panel");
    expect(panel).toHaveAttribute("data-kind", "validations");
    expect(screen.getByText("Validator run")).toBeInTheDocument();
    expect(screen.getByText("deadbee")).toBeInTheDocument();
    expect(screen.getByTestId("task-related-state")).toHaveTextContent("pass");
    fireEvent.click(screen.getByTestId("task-related-row"));
    expect(onJumpToTask).toHaveBeenCalledWith(15);
    expect(screen.queryByTestId("task-related-panel")).toBeNull();
  });

  it("the Issue/PR panel lists the linked issue and opens the issue-centred view", () => {
    const onOpenIssue = vi.fn();
    render(<TaskRelatedSection relations={SAMPLE_RELATIONS} issueNumbers={[1175]} onOpenIssue={onOpenIssue} />);
    openPill("issue-pr");
    fireEvent.click(screen.getByText("Issue #1175").closest("button")!);
    expect(onOpenIssue).toHaveBeenCalledWith(1175);
  });

  it("remote rows are read-only", () => {
    render(<TaskRelatedSection relations={SAMPLE_RELATIONS} onJumpToTask={vi.fn()} />);
    openPill("remote");
    const row = screen.getByTestId("task-related-row");
    expect(row.tagName).toBe("SPAN");
    expect(row).toHaveAttribute("data-readonly", "true");
  });

  it("hides archived relations until the panel's toggle is switched on", () => {
    const rels: TaskRelation[] = [
      { type: "validates", direction: "incoming", taskId: 1, taskTitle: "fresh", state: "pass" },
      { type: "validates", direction: "incoming", taskId: 2, taskTitle: "old one", state: "pass", archived: true },
      { type: "validates", direction: "incoming", taskId: 3, taskTitle: "old two", state: "fail", archived: true },
    ];
    render(<TaskRelatedSection relations={rels} onJumpToTask={vi.fn()} />);
    expect(screen.getByTestId("task-related-pill-summary")).toHaveTextContent("1 pass");
    openPill("validations");
    expect(screen.queryByText("old one")).toBeNull();
    const toggle = screen.getByTestId("task-related-archived-toggle");
    expect(toggle).toHaveTextContent("Show archived (2)");
    fireEvent.click(toggle);
    expect(screen.getByText("old one")).toBeInTheDocument();
    expect(screen.getByText("old two")).toBeInTheDocument();
    expect(screen.getAllByText(/archived/).length).toBeGreaterThan(0);
    // Archived rows stay read-only.
    expect(screen.getByText("old one").closest("[data-testid=task-related-row]")).toHaveAttribute("data-readonly", "true");
  });

  it("twelve relations still render one pill row, not twelve chips", () => {
    const twelve: TaskRelation[] = Array.from({ length: 12 }, (_, i) => ({
      type: i < 10 ? "validates" : "same-issue",
      direction: "incoming",
      taskId: i + 1,
      taskTitle: `t${i}`,
      state: "pass",
    }));
    render(<TaskRelatedSection relations={twelve} />);
    expect(screen.getAllByTestId("task-related-pill")).toHaveLength(2);
    expect(screen.queryByTestId("task-related-chip")).toBeNull();
  });

  it("renders nothing when a task has no relations and no linked issues", () => {
    const { container } = render(<TaskRelatedSection relations={[]} issueNumbers={[]} />);
    expect(container.firstChild).toBeNull();
  });
});
