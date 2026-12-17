import { describe, expect, it } from "vitest";

import { goalDecisionLabel, goalDecisionProposesBudget, groupInbox, type InboxItem, type InboxKind } from "@/lib/inbox-types";

describe("groupInbox", () => {
  it("an item with an unknown kind is simply not grouped", () => {
    const item = {
      key: "zzz:1",
      kind: "zzz" as unknown as InboxKind,
      title: "A kind this UI has never heard of",
      summary: "",
      createdAt: "2026-11-01T00:00:00Z",
      state: "new",
      attention: "normal",
      links: {},
    } as InboxItem;
    expect(groupInbox([item])).toEqual([]);
  });

  it("a daily goal digest has its own group after goal decisions", () => {
    const base = { title: "", summary: "", createdAt: "2026-12-16T09:00:00Z", state: "new", attention: "normal", links: {} } as const;
    const groups = groupInbox([
      { ...base, key: "goal_digest:1", kind: "goal_digest" } as InboxItem,
      { ...base, key: "goal_decision:2", kind: "goal_decision" } as InboxItem,
    ]);
    expect(groups.map((g) => [g.kind, g.label])).toEqual([
      ["goal_decision", "Goal decisions"],
      ["goal_digest", "Daily digest"],
    ]);
  });
});

describe("Chief of Staff decisions (#1589)", () => {
  it("labels priority and quota proposals and shows a quota's budget", () => {
    expect(goalDecisionLabel("priority")).toBe("Priority");
    expect(goalDecisionLabel("quota")).toBe("Quota");
    expect(goalDecisionProposesBudget("quota")).toBe(true);
    expect(goalDecisionProposesBudget("budget")).toBe(true);
    expect(goalDecisionProposesBudget("priority")).toBe(false);
  });
});

describe("Standing rules (#1588)", () => {
  it("labels a cancel window decision", () => {
    expect(goalDecisionLabel("cancel_window")).toBe("Runs soon");
    expect(goalDecisionProposesBudget("cancel_window")).toBe(false);
  });
});
