import { beforeEach, describe, expect, it } from "vitest";

import { parseRunConfigState, readRunConfigPreference, runConfigFromRun, seedForkRunConfig, writeRunConfigPreference } from "@/components/composer/run-config-preference";

const base = { baseAgentId: null, custom: false, provider: "claude-native", permissionMode: "", autoAccept: false, model: "" };

describe("parseRunConfigState thinking levels", () => {
  it("keeps a Claude effort id and rejects a malformed level", () => {
    expect(parseRunConfigState({ ...base, thinkingLevel: "xhigh" })?.thinkingLevel).toBe("xhigh");
    expect(parseRunConfigState({ ...base, thinkingLevel: "max" })?.thinkingLevel).toBe("max");
    expect(parseRunConfigState({ ...base, thinkingLevel: "off" })?.thinkingLevel).toBe("off");
    expect(parseRunConfigState({ ...base, thinkingLevel: "Bad Level" })).toBeNull();
    expect(parseRunConfigState({ ...base, thinkingLevel: "" })?.thinkingLevel).toBe("");
  });
});

describe("seedForkRunConfig (#1728)", () => {
  beforeEach(() => window.localStorage.clear());
  const run = { provider: "claude-native", permissionMode: "acceptEdits", autoAccept: false, thinkingLevel: "high" as const, model: "claude-sonnet-5-5", profileId: 7 };

  it("fork_run_config_runConfigFromRun_copies_every_setting", () => {
    expect(runConfigFromRun(run)).toEqual({
      baseAgentId: "7", custom: false, provider: "claude-native", permissionMode: "acceptEdits", autoAccept: false, thinkingLevel: "high", model: "claude-sonnet-5-5",
    });
    expect(runConfigFromRun({ ...run, profileId: undefined, model: undefined }).baseAgentId).toBeNull();
    expect(runConfigFromRun({ ...run, profileId: 0, model: undefined }).model).toBe("");
  });

  it("fork_run_config_seeds_the_new_chat_and_reads_back", () => {
    seedForkRunConfig(1, 11, run);
    expect(readRunConfigPreference(1, 11, false)).toEqual(runConfigFromRun(run));
    expect(readRunConfigPreference(1, 10, false)).toBeNull();
  });

  it("fork_run_config_keeps_an_existing_config", () => {
    const own = { ...runConfigFromRun(run), model: "own-model" };
    writeRunConfigPreference(1, 11, own);
    seedForkRunConfig(1, 11, run);
    expect(readRunConfigPreference(1, 11, false)?.model).toBe("own-model");
  });

  it("fork_run_config_skips_a_run_with_no_provider", () => {
    seedForkRunConfig(1, 11, { ...run, provider: "" });
    expect(readRunConfigPreference(1, 11, false)).toBeNull();
  });
});
