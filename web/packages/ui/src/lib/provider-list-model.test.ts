import { describe, expect, it } from "vitest";

import {
  buildProviderGroups,
  matchesProviderQuery,
  providerSummary,
  PROVIDER_SEARCH_THRESHOLD,
  type ProviderSummaryInput,
} from "@/lib/provider-list-model";

const NOW = Date.parse("2026-12-01T12:00:00Z");

function input(over: Partial<ProviderSummaryInput> = {}): ProviderSummaryInput {
  return {
    id: "glm",
    label: "GLM",
    kind: "cli",
    usesCliLogin: true,
    accountsCount: 0,
    modelsCount: 0,
    test: undefined,
    rpcFailed: false,
    cooldownUntil: null,
    now: NOW,
    ...over,
  };
}

describe("provider-list-model", () => {
  it("provider_summary_precedence_table", () => {
    // cooling down outranks not installed, not signed in, error and ready
    expect(
      providerSummary(input({ test: { ok: false, detail: "executable file not found in $PATH" }, cooldownUntil: NOW + 60_000 }))
        .state,
    ).toBe("cooldown");
    // not installed outranks not signed in, error and ready
    expect(
      providerSummary(input({ test: { ok: false, detail: "executable file not found in $PATH" }, accountsCount: 0 })).state,
    ).toBe("not_installed");
    expect(providerSummary(input({ test: { ok: false, detail: "glm: binary not found on PATH" } })).state).toBe("not_installed");
    // a missing config directory alone is NOT "not installed" (the CLI may be installed): it is an error with its own text
    expect(providerSummary(input({ test: { ok: false, detail: "codex home: /x/.codex [directory does not exist]" } }))).toMatchObject({
      state: "error",
      text: "Not set up",
    });
    // not signed in outranks error and ready (the test answer itself says it)
    expect(providerSummary(input({ test: { ok: false, detail: "codex is not signed in" } }))).toMatchObject({
      state: "not_signed_in",
      text: "Not signed in",
    });
    // and without a test, a credential provider with no account is not signed in
    expect(providerSummary(input({ id: "kimi", label: "Kimi", kind: "api-key", usesCliLogin: false }))).toMatchObject({
      state: "not_signed_in",
      group: "setup",
    });
    // a failing test with any other detail is the error line
    expect(providerSummary(input({ test: { ok: false, detail: "glm: node is too old, needs >= 20" } }))).toMatchObject({
      state: "error",
      text: "glm: node is too old, needs >= 20",
      group: "attention",
    });
    // a failed RPC is never ready and always an error
    expect(providerSummary(input({ test: { ok: true, detail: "ok" }, rpcFailed: true }))).toMatchObject({
      state: "error",
      status: "Couldn't check",
      group: "attention",
    });
    // checking comes before ready only when no test answer exists yet
    expect(providerSummary(input({}))).toMatchObject({ state: "checking", text: "Checking…", group: "setup" });
    // ready
    expect(providerSummary(input({ test: { ok: true, detail: "ok" } }))).toMatchObject({
      state: "ready",
      status: "Ready",
      text: "Ready · CLI login",
      tone: "success",
      group: "ready",
    });
    expect(providerSummary(input({ test: { ok: true, detail: "ok" }, accountsCount: 2 })).text).toBe(
      "Ready · CLI login · 2 accounts",
    );
    expect(
      providerSummary(
        input({
          id: "kimi",
          label: "Kimi",
          kind: "api-key",
          usesCliLogin: false,
          accountsCount: 1,
          modelsCount: 11,
          test: { ok: true, detail: "ok" },
        }),
      ).text,
    ).toBe("Ready · 1 account · 11 models");
    // an expired cooldown is not a cooldown
    expect(providerSummary(input({ cooldownUntil: NOW - 1_000, test: { ok: true, detail: "ok" } })).state).toBe("ready");
  });

  it("build_provider_groups_counts_and_hides_empty", () => {
    const groups = buildProviderGroups([1, 2, 3, 4], (n) => (n === 1 ? "attention" : n === 2 ? "ready" : "setup"));
    expect(groups.map((g) => [g.id, g.label, g.count])).toEqual([
      ["attention", "Needs attention", 1],
      ["ready", "Ready", 1],
      ["setup", "Not set up", 2],
    ]);
    // empty groups are hidden, the order is fixed
    expect(buildProviderGroups([5, 6], () => "setup")).toEqual([{ id: "setup", label: "Not set up", count: 2, items: [5, 6] }]);
    expect(buildProviderGroups([], () => "ready")).toEqual([]);
  });

  it("provider_search_matches_id_label_recipe", () => {
    const row = { id: "zai-glm", label: "GLM Coding Plan", recipe: "zai-glm" };
    expect(matchesProviderQuery(row, "glm")).toBe(true);
    expect(matchesProviderQuery(row, "ZAI")).toBe(true);
    expect(matchesProviderQuery(row, "coding plan")).toBe(true);
    expect(matchesProviderQuery(row, "  ")).toBe(true);
    expect(matchesProviderQuery(row, "kimi")).toBe(false);
    expect(PROVIDER_SEARCH_THRESHOLD).toBe(8);
  });
});
