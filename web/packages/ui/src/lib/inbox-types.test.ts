import { describe, expect, it } from "vitest";

import {
  canSnoozeOrResolve,
  goalDecisionLabel,
  goalDecisionProposesBudget,
  groupInbox,
  INBOX_GROUPS,
  INBOX_KINDS,
  isKnownInboxKind,
  type InboxItem,
  type InboxKind,
} from "@/lib/inbox-types";

describe("groupInbox", () => {
  it("an item with an unknown kind falls into an Other group, last, instead of disappearing (#1733)", () => {
    const base = { title: "", summary: "", createdAt: "2026-11-01T00:00:00Z", state: "new", attention: "normal", links: {} } as const;
    const future = { ...base, key: "zzz:1", kind: "zzz" as unknown as InboxKind, title: "A kind this UI has never heard of" } as InboxItem;
    const groups = groupInbox([future, { ...base, key: "pr:2", kind: "pr" } as InboxItem]);
    expect(groups.map((g) => [g.kind, g.label, g.items.map((i) => i.key)])).toEqual([
      ["pr", "Pull requests", ["pr:2"]],
      ["other", "Other", ["zzz:1"]],
    ]);
    expect(isKnownInboxKind("zzz")).toBe(false);
    expect(canSnoozeOrResolve(future)).toBe(true);
  });

  it("every kind has exactly one group, and no group is listed for a kind that does not exist", () => {
    expect(INBOX_GROUPS.map((g) => g.kind).sort()).toEqual([...INBOX_KINDS].sort());
  });

  it("every kind of the daemon is shown (the five the page used to drop included)", () => {
    const base = { title: "", summary: "", createdAt: "2026-12-25T00:00:00Z", state: "new", attention: "normal", links: {} } as const;
    const items = INBOX_KINDS.map((kind) => ({ ...base, key: `${kind}:1`, kind }) as InboxItem);
    const groups = groupInbox(items);
    expect(groups.flatMap((g) => g.items.map((i) => i.kind)).sort()).toEqual([...INBOX_KINDS].sort());
    expect(groups.some((g) => g.kind === "other")).toBe(false);
    for (const kind of ["run_interrupted", "merge_ready", "line_stop", "connectivity_down", "host_pressure"] as const) {
      expect(groups.find((g) => g.kind === kind)?.items).toHaveLength(1);
    }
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

describe("plugin notices (#1426)", () => {
  it("a plugin notice has its own group, last, and can be resolved", () => {
    const base = { title: "", summary: "", createdAt: "2026-12-17T09:00:00Z", state: "new", attention: "normal", links: {} } as const;
    const notice = { ...base, key: "plugin_notice:1", kind: "plugin_notice", links: { pluginId: "deploy-on-merge" } } as InboxItem;
    const groups = groupInbox([notice, { ...base, key: "pr:2", kind: "pr" } as InboxItem]);
    expect(groups.map((g) => [g.kind, g.label])).toEqual([
      ["pr", "Pull requests"],
      ["plugin_notice", "Plugin notices"],
    ]);
    expect(canSnoozeOrResolve(notice)).toBe(true);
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
