import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { FakeWsClient } from "@/test/fake-ws-client";
import { DiffViewerPane } from "@/components/diff-viewer-pane";
import { TabsEmptyState } from "@/components/tab-registry";
import { PRPanelPane } from "@/components/pr-panel/pr-panel-pane";
import { HeaderTaskTitle } from "@/components/app-header-task";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import type { Task } from "@/lib/types";

const TASK: Task = {
  inPlace: false,
  worktreeMode: "none",
  ID: 7,
  WorkspaceID: 1,
  SpaceID: null,
  Title: "Coordination",
  Status: "created",
  WorktreePath: "/tmp/scratch/7",
  Branch: null,
  CreatedAt: "2026-10-11T00:00:00Z",
  UpdatedAt: "2026-10-11T00:00:00Z",
  ArchivedAt: null,
};

describe("no-worktree task panel", () => {
  it("shows no-worktree notice instead of git branch", async () => {
    render(<HeaderTaskTitle task={TASK} />);
    fireEvent.focus(screen.getByTestId("app-header-title"));
    expect(await screen.findByTestId("in-place-notice-card")).toHaveTextContent("No worktree: this task does not change the repo.");
    expect(screen.queryByTestId("app-header-task-branch")).not.toBeInTheDocument();
  });
});

it("replaces Changes content and hides the Changes tab, branch, PR and push actions", () => {
  const client = new FakeWsClient();
  render(<>
    <DiffViewerPane task={TASK} client={client} />
    <TabsEmptyState task={TASK} onOpen={() => {}} />
    <PRPanelPane taskId={TASK.ID} task={TASK} focused />
  </>);
  expect(screen.getByTestId("no-worktree-panel")).toHaveTextContent("No worktree: this task does not change the repo.");
  expect(screen.queryByRole("button", { name: "Open Diff" })).not.toBeInTheDocument();
  expect(screen.queryByTestId("pr-panel")).not.toBeInTheDocument();
  expect(client.calls.some(c => /task\.(git|diff|files)$/.test(c.method))).toBe(false);
});
