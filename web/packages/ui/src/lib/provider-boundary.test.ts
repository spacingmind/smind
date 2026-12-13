import { describe, expect, it } from "vitest";

import { carryLabel, providerBoundaryAt, providerBoundaryText } from "@/lib/provider-boundary";

describe("providerBoundaryAt (#1147)", () => {
  const runs = [
    { provider: "claude-native", carry: "none" as const },
    { provider: "claude-native", carry: "native" as const },
    { provider: "glm", carry: "summary" as const },
    { provider: "glm", carry: "native" as const },
    { provider: "kimi" },
  ];

  it("chat_provider_boundary_no_marker_same_provider: no boundary on the first turn or a same-provider turn", () => {
    expect(providerBoundaryAt(runs, 0)).toBeNull();
    expect(providerBoundaryAt(runs, 1)).toBeNull();
    expect(providerBoundaryAt(runs, 3)).toBeNull();
    expect(providerBoundaryAt(runs, 9)).toBeNull();
  });

  it("names the new provider and its carry mode at a change", () => {
    expect(providerBoundaryAt(runs, 2)).toEqual({ provider: "glm", carry: "summary" });
    // Not recorded yet (a live run before its first run.status): the provider alone.
    expect(providerBoundaryAt(runs, 4)).toEqual({ provider: "kimi" });
  });

  it("words each carry mode, and leaves an unrecorded one out", () => {
    expect(providerBoundaryText("GLM", "native")).toBe("Continued on GLM · resumed its own session");
    expect(providerBoundaryText("GLM", "summary")).toBe("Continued on GLM · earlier turns carried as a summary");
    expect(providerBoundaryText("GLM", "none")).toBe("Continued on GLM · earlier turns not carried");
    expect(providerBoundaryText("GLM", undefined)).toBe("Continued on GLM");
    expect(carryLabel(undefined)).toBeNull();
  });
});
