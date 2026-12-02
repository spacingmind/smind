import { describe, expect, it } from "vitest";

import { parseRunConfigState } from "@/components/composer/run-config-preference";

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
