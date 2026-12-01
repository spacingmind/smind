import { describe, expect, it } from "vitest";

import { appendTimelineEvent } from "@/hooks/use-run-timeline";

describe("user_steer marker", () => {
  it("timeline_user_steer_marker", () => {
    const sent = appendTimelineEvent([], {
      type: "user_steer",
      text: "nudge",
      steerId: "s1",
      steerState: "sent",
      steerSource: "human",
    });
    expect(sent).toEqual([{ kind: "steer", id: "steer-0", text: "You steered", state: "sent" }]);

    const queued = appendTimelineEvent([], { type: "user_steer", text: "nudge", steerState: "queued" });
    expect(queued[0]).toMatchObject({ kind: "steer", text: "You steered — queued instead", state: "queued" });

    const echoed = appendTimelineEvent(sent, { type: "user_steer", steerState: "echoed" });
    expect(echoed).toHaveLength(2);
    expect(echoed[1]).toMatchObject({ kind: "steer", text: "You steered" });
    expect(echoed.every((item) => item.kind !== "assistant" && item.kind !== "unknown")).toBe(true);
  });
});
