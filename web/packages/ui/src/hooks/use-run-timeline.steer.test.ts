import { describe, expect, it } from "vitest";

import { appendTimelineEvent, buildTimeline } from "@/hooks/use-run-timeline";
import type { RunLogEvent } from "@/lib/types";

describe("user_steer marker", () => {
  it("timeline_user_steer_marker", () => {
    const sent = appendTimelineEvent([], {
      type: "user_steer",
      text: "nudge",
      steerId: "s1",
      steerState: "sent",
      steerSource: "human",
    });
    expect(sent).toEqual([{ kind: "steer", id: "steer-0", text: "You steered", state: "sent", steerId: "s1" }]);

    const queued = appendTimelineEvent([], { type: "user_steer", text: "nudge", steerState: "queued" });
    expect(queued[0]).toMatchObject({ kind: "steer", text: "You steered — queued instead", state: "queued" });

    const echoed = appendTimelineEvent(sent, { type: "user_steer", steerState: "echoed" });
    expect(echoed).toHaveLength(2);
    expect(echoed[1]).toMatchObject({ kind: "steer", text: "You steered" });
    expect(echoed.every((item) => item.kind !== "assistant" && item.kind !== "unknown")).toBe(true);
  });
});

describe("user_steer rows are keyed by steerId (#1727)", () => {
  it("timeline_steer_one_row_per_steer_id", () => {
    const sent = appendTimelineEvent([], { type: "user_steer", text: "nudge", steerId: "s1", steerState: "sent" });
    const echoed = appendTimelineEvent(sent, { type: "user_steer", text: "nudge", steerId: "s1", steerState: "echoed" });
    expect(echoed).toEqual([{ kind: "steer", id: "steer-0", text: "You steered", state: "echoed", steerId: "s1" }]);
  });

  it("timeline_steer_update_in_place_to_queued", () => {
    let items = appendTimelineEvent([], { type: "user_steer", text: "nudge", steerId: "s1", steerState: "sent" });
    items = appendTimelineEvent(items, { type: "chunk", text: "working" });
    items = appendTimelineEvent(items, { type: "user_steer", text: "nudge", steerId: "s1", steerState: "queued" });
    expect(items).toHaveLength(2);
    expect(items[0]).toEqual({
      kind: "steer",
      id: "steer-0",
      text: "You steered — queued instead",
      state: "queued",
      steerId: "s1",
    });
  });

  it("timeline_steer_failed_is_not_shown_as_delivered", () => {
    let items = appendTimelineEvent([], { type: "user_steer", steerId: "s1", steerState: "sent" });
    items = appendTimelineEvent(items, { type: "user_steer", steerId: "s1", steerState: "failed" });
    expect(items).toEqual([{ kind: "steer", id: "steer-0", text: "You steered — not delivered", state: "failed", steerId: "s1" }]);
  });

  it("timeline_steer_distinct_ids_stay_separate", () => {
    let items = appendTimelineEvent([], { type: "user_steer", steerId: "s1", steerState: "sent" });
    items = appendTimelineEvent(items, { type: "user_steer", steerId: "s2", steerState: "sent" });
    expect(items.map((i) => i.kind)).toEqual(["steer", "steer"]);
  });

  it("timeline_steer_reload_matches_live", () => {
    const events = [
      { type: "user_steer", text: "nudge", steerId: "s1", steerState: "sent" },
      { type: "user_steer", text: "nudge", steerId: "s1", steerState: "echoed" },
    ] as RunLogEvent[];
    expect(buildTimeline(events)).toHaveLength(1);
  });
});
