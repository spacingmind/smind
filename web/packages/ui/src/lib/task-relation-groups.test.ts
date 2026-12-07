import { describe, expect, it } from "vitest";

import { groupRelations } from "@/lib/task-relation-groups";
import type { TaskRelation } from "@/lib/types";

const v = (id: number, state: string, archived = false): TaskRelation => ({
  type: "validates",
  direction: "incoming",
  taskId: id,
  taskTitle: `validate ${id}`,
  state,
  archived,
});

describe("groupRelations", () => {
  it("counts per kind with status segments, failed first", () => {
    const groups = groupRelations([v(1, "pass"), v(2, "pass"), v(3, "pass"), v(4, "pass"), v(5, "fail")]);
    expect(groups).toHaveLength(1);
    expect(groups[0]).toMatchObject({ kind: "validations", label: "Validations", segments: ["1 fail", "4 pass"], attention: true });
    expect(groups[0]!.active.map((r) => r.relation!.taskId)).toEqual([5, 1, 2, 3, 4]);
  });

  it("hides archived rows from the pill and keeps them for the panel", () => {
    const [g] = groupRelations([v(1, "pass"), v(2, "pass", true), v(3, "fail", true)]);
    expect(g!.active).toHaveLength(1);
    expect(g!.archived).toHaveLength(2);
    expect(g!.segments).toEqual(["1 pass"]);
    expect(g!.attention).toBe(false);
  });

  it("puts a group with a live or failed row first, archived-only last", () => {
    const groups = groupRelations(
      [
        v(1, "pass"),
        { type: "continues", direction: "outgoing", taskId: 9, taskTitle: "old", state: "running" },
        { type: "continues", direction: "outgoing", taskId: 8, taskTitle: "older", state: "weird" },
        { type: "continues", direction: "outgoing", taskId: 7, taskTitle: "oldest", state: "pass" },
        { type: "continues", direction: "outgoing", taskId: 6, taskTitle: "x", state: "fail" },
        { type: "handoff", direction: "incoming", taskId: 2, taskTitle: "h", state: "accepted", archived: true },
      ],
      [1137],
    );
    expect(groups.map((g) => g.kind)).toEqual(["continues", "validations", "issue-pr", "handoff"]);
    // Rows and segments inside a group are urgency-first: live/fail, then unknown, then done.
    const continues = groups.find((g) => g.kind === "continues")!;
    expect(continues.active.map((r) => r.relation!.taskId)).toEqual([9, 6, 8, 7]);
    expect(continues.active.map((r) => r.urgency)).toEqual(["live", "fail", "none", "done"]);
    expect(continues.segments).toEqual(["1 running", "1 fail", "1 weird", "1 pass"]);
  });

  it("folds linked issues and same-PR relations into Issue/PR", () => {
    const groups = groupRelations([{ type: "same-pr", direction: "peer", taskId: 3, taskTitle: "pr", prNumber: 4 }], [7]);
    expect(groups).toHaveLength(1);
    expect(groups[0]).toMatchObject({ kind: "issue-pr", label: "Issue/PR" });
    expect(groups[0]!.active.map((r) => r.issueNumber ?? r.relation!.prNumber)).toEqual([7, 4]);
  });

  it("returns no groups for nothing", () => {
    expect(groupRelations([], [])).toEqual([]);
  });
});
