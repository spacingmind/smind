import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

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
    expect(screen.getByTestId("in-place-notice")).toHaveTextContent("No worktree: this task does not change the repo.");
  });
});
