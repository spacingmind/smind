import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

import { TaskRelatedSection } from "@/components/task-related-section";
import type { TaskRelation } from "@/lib/types";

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

describe("TaskRelatedSection", () => {
  it("renders every relation type with its state and jumps to the target task on click", () => {
    const onJumpToTask = vi.fn();
    const onOpenIssue = vi.fn();

    render(
      <TaskRelatedSection
        relations={SAMPLE_RELATIONS}
        issueNumbers={[1175]}
        onJumpToTask={onJumpToTask}
        onOpenIssue={onOpenIssue}
      />,
    );

    expect(screen.getByTestId("task-related-section")).toBeInTheDocument();

    const chips = screen.getAllByTestId("task-related-chip");
    expect(chips).toHaveLength(6);

    // Handoff chip
    expect(screen.getByText("Handoff from")).toBeInTheDocument();
    expect(screen.getByText("Peer backend relations")).toBeInTheDocument();
    expect(screen.getByText("accepted")).toBeInTheDocument();

    // Validates chip includes commit short SHA and verdict state
    expect(screen.getByText("Validated by")).toBeInTheDocument();
    expect(screen.getByText("deadbee")).toBeInTheDocument();
    expect(screen.getByText("pass")).toBeInTheDocument();

    // Continues, same-issue, same-pr, remote
    expect(screen.getByText("Continues")).toBeInTheDocument();
    expect(screen.getByText("Same issue #1175")).toBeInTheDocument();
    expect(screen.getByText("Same PR #420")).toBeInTheDocument();
    expect(screen.getByText("Remote")).toBeInTheDocument();
    expect(screen.getByText("Linux runner build")).toBeInTheDocument();

    // Clicking a local relation chip jumps to that task
    fireEvent.click(screen.getByText("Peer backend relations").closest("button")!);
    expect(onJumpToTask).toHaveBeenCalledWith(12);

    fireEvent.click(screen.getByText("UI polish for #1175").closest("button")!);
    expect(onJumpToTask).toHaveBeenCalledWith(18);

    // Remote relation is read-only (not a button)
    const remoteChip = screen.getByText("Linux runner build").closest("[data-testid='task-related-chip']");
    expect(remoteChip?.tagName).toBe("SPAN");
    expect(remoteChip).toHaveAttribute("data-readonly", "true");

    // Clicking the issue chip opens the issue-centred view
    fireEvent.click(screen.getByTestId("task-related-issue-chip"));
    expect(onOpenIssue).toHaveBeenCalledWith(1175);
  });

  it("renders nothing when a task has no relations and no linked issues", () => {
    const { container } = render(<TaskRelatedSection relations={[]} issueNumbers={[]} />);
    expect(container.firstChild).toBeNull();
  });
});
