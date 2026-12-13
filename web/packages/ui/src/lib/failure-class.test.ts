import { afterEach, describe, expect, it } from "vitest";
import { useProvidersViewStore } from "@/stores/providers-view-store";
import {
  describeFailureCard,
  failureCountdown,
  HUMAN_ACTION_KINDS,
  isActionableFailure,
  focusSettingsTarget,
  openFailureSettings,
  parseSettingsTarget,
  type FailureAction,
} from "@/lib/failure-class";

const NOW = new Date("2026-11-01T10:00:00Z");

describe("isActionableFailure", () => {
  it("is true for every class the daemon sends except cli_exited", () => {
    for (const k of ["auth_expired", "plan_window_exhausted", "model_not_in_plan", "transient_429", "rate_limited", "context_window_exceeded", "session_budget_exceeded", "too_many_denials", "account_blocked"]) expect(isActionableFailure(k)).toBe(true);
    for (const k of ["cli_exited", "", undefined, "martian"]) expect(isActionableFailure(k)).toBe(false);
  });
});

describe("parseSettingsTarget", () => {
  it("reads settings:providers with an account or a provider", () => {
    expect(parseSettingsTarget("settings:providers?account=7")).toEqual({ sectionId: "providers", accountId: 7 });
    expect(parseSettingsTarget("settings:providers?provider=glm")).toEqual({ sectionId: "providers", provider: "glm" });
    expect(parseSettingsTarget("settings:providers")).toEqual({ sectionId: "providers" });
  });
  it("refuses anything that is not a settings target", () => {
    for (const t of ["profile:9", "https://x", "", undefined, "settings:", "settings:../x"]) expect(parseSettingsTarget(t)).toBeNull();
  });
});

describe("openFailureSettings", () => {
  const seen: CustomEvent[] = [];
  const on = (e: Event) => seen.push(e as CustomEvent);
  afterEach(() => {
    window.removeEventListener("smind:open-settings", on);
    seen.length = 0;
  });
  it("goes through the existing smind:open-settings event", () => {
    window.addEventListener("smind:open-settings", on);
    expect(openFailureSettings({ kind: "sign_in", target: "settings:providers?account=7", label: "Sign in" })).toBe(true);
    expect(seen).toHaveLength(1);
    expect(seen[0].detail).toEqual({ sectionId: "providers", accountId: 7 });
  });
  it("does nothing for an action that is not a settings link", () => {
    window.addEventListener("smind:open-settings", on);
    expect(openFailureSettings({ kind: "retry_now", label: "Retry" })).toBe(false);
    expect(openFailureSettings(undefined)).toBe(false);
    expect(seen).toHaveLength(0);
  });
});

describe("failureCountdown", () => {
  const act = (nextAt: string, attempt = 1, max = 2): FailureAction => ({ kind: "auto_retry", label: "x", attempt, max, nextAt });
  it("counts down to the next automatic retry", () => {
    expect(failureCountdown(act("2026-11-01T10:00:28Z"), NOW)).toBe("Retrying in 28s (1 of 2)");
    expect(failureCountdown(act("2026-11-01T10:01:30Z", 2), NOW)).toBe("Retrying in 1m 30s (2 of 2)");
  });
  it("says now once the time has come, and is null for any other action", () => {
    expect(failureCountdown(act("2026-11-01T09:59:59Z"), NOW)).toBe("Retrying now (1 of 2)");
    expect(failureCountdown({ kind: "retry_now", label: "Retry" }, NOW)).toBeNull();
    expect(failureCountdown(undefined, NOW)).toBeNull();
  });
});

describe("describeFailureCard", () => {
  const base = { failureWindow: undefined, failureResetAt: undefined, failureResetInferred: undefined };
  it("auth_expired: signed out, a Sign in control, no retry", () => {
    const v = describeFailureCard({ ...base, failureKind: "auth_expired", failureAction: { kind: "sign_in", target: "settings:providers?provider=glm", label: "Sign in again to GLM" } }, NOW);
    expect(v).toMatchObject({ tone: "danger", control: "sign_in", controlLabel: "Sign in" });
    expect(v?.message).toContain("signed out");
  });
  it("model_not_in_plan names the models the plan allows when known", () => {
    const v = describeFailureCard({ ...base, failureKind: "model_not_in_plan", failureAction: { kind: "pick_model", label: "Pick another model", models: ["sonnet", "haiku"] } }, NOW);
    expect(v).toMatchObject({ tone: "danger", control: null });
    expect(v?.message).toContain("not in your plan");
    expect(v?.hint).toContain("sonnet, haiku");
  });
  it("transient_429 retrying shows the countdown, spent has no card control; both are warning, never a quota sentence", () => {
    const retrying = describeFailureCard({ ...base, failureKind: "transient_429", failureAction: { kind: "auto_retry", label: "x", attempt: 1, max: 2, nextAt: "2026-11-01T10:00:30Z" } }, NOW);
    expect(retrying).toMatchObject({ tone: "warning", control: null, countdown: "Retrying in 30s (1 of 2)" });
    // Spent: the footer owns Retry (latest run only), so the card carries no second one.
    const spent = describeFailureCard({ ...base, failureKind: "transient_429", failureAction: { kind: "retry_now", label: "Retry" } }, NOW);
    expect(spent).toMatchObject({ tone: "warning", control: null, controlLabel: null, countdown: null });
    expect(retrying?.message).not.toMatch(/quota|plan/i);
  });
  it("plan_window_exhausted and the residual are the existing rate-limit view (no card of their own)", () => {
    expect(describeFailureCard({ ...base, failureKind: "plan_window_exhausted" }, NOW)).toBeNull();
    expect(describeFailureCard({ ...base, failureKind: "rate_limited" }, NOW)).toBeNull();
    expect(describeFailureCard({ ...base, failureKind: undefined }, NOW)).toBeNull();
  });

  const HUMAN_FIX: [string, FailureAction][] = [
    ["context_window_exceeded", { kind: "new_chat", target: "chat:new", label: "Start a fresh chat for this task" }],
    ["session_budget_exceeded", { kind: "raise_budget", label: "Raise the session budget in the provider's settings, or start a fresh chat" }],
    ["too_many_denials", { kind: "review_policy", target: "settings:permission-policy", label: "Review the permission policy" }],
    ["account_blocked", { kind: "switch_profile", target: "profile:1", label: "Switch to the fallback profile" }],
    ["gateway_auto_unavailable", { kind: "use_default_mode", label: "Use default or acceptEdits" }],
    ["memory_limit", { kind: "raise_memory_limit", label: "Raise runs.memoryMax in config.yaml, or ask for work that needs less memory" }],
  ];

  it.each(HUMAN_FIX)("%s: the daemon's summary as the sentence, never a retry", (_kind, action) => {
    const v = describeFailureCard({ ...base, failureKind: _kind, failureAction: { ...action, summary: "Daemon sentence." } }, NOW);
    expect(v).toMatchObject({ tone: "danger", message: "Daemon sentence.", countdown: null });
  });

  it.each(HUMAN_FIX)("%s: the fallback sentence when the daemon sent no summary (an older daemon)", (kind, action) => {
    const v = describeFailureCard({ ...base, failureKind: kind, failureAction: action }, NOW);
    expect(v?.message.length).toBeGreaterThan(0);
    expect(v?.message).not.toBe("Daemon sentence.");
  });

  it("the hint never repeats the control's own words: a static reason for a fresh chat, the label where there is no control, nothing for the policy", () => {
    expect(describeFailureCard({ ...base, failureKind: "context_window_exceeded", failureAction: HUMAN_FIX[0][1] }, NOW)).toMatchObject({ hint: "Earlier turns stay in this chat." });
    expect(describeFailureCard({ ...base, failureKind: "session_budget_exceeded", failureAction: HUMAN_FIX[1][1] }, NOW)).toMatchObject({ hint: HUMAN_FIX[1][1].label });
    expect(describeFailureCard({ ...base, failureKind: "too_many_denials", failureAction: HUMAN_FIX[2][1] }, NOW)).toMatchObject({ hint: null });
  });

  it("context_window_exceeded offers Start a fresh chat; session_budget_exceeded only the label; too_many_denials the policy link", () => {
    expect(describeFailureCard({ ...base, failureKind: "context_window_exceeded", failureAction: HUMAN_FIX[0][1] }, NOW)).toMatchObject({ control: "new_chat", controlLabel: "Start a fresh chat" });
    expect(describeFailureCard({ ...base, failureKind: "session_budget_exceeded", failureAction: HUMAN_FIX[1][1] }, NOW)).toMatchObject({ control: null, controlLabel: null });
    expect(describeFailureCard({ ...base, failureKind: "too_many_denials", failureAction: HUMAN_FIX[2][1] }, NOW)).toMatchObject({ control: "review_policy", controlLabel: "Review the permission policy" });
  });

  it("cli_exited has a readable card with no control (the footer keeps its Continue)", () => {
    const v = describeFailureCard({ ...base, failureKind: "cli_exited", failureAction: { kind: "continue", label: "Continue the run" } }, NOW);
    expect(v).toMatchObject({ tone: "warning", hint: null, countdown: null, control: null, controlLabel: null });
    expect(v?.message).toBe("The agent stopped before finishing; its session is saved, so you can continue where it left off.");
  });

  it("account_blocked_is_in_the_web_failure_tables", () => {
    // C5a D3: a human-fix class, never retried or failed over; the card mirrors the session budget (the action label is the hint).
    expect(HUMAN_ACTION_KINDS.has("account_blocked")).toBe(true);
    expect(isActionableFailure("account_blocked")).toBe(true);
    const v = describeFailureCard({ ...base, failureKind: "account_blocked", failureAction: HUMAN_FIX[3][1] }, NOW);
    expect(v).toMatchObject({
      tone: "danger",
      message: "The provider rejected this account's use under its plan terms.",
      hint: "Switch to the fallback profile",
      countdown: null,
      control: null,
      controlLabel: null,
    });
  });
});


describe("focusSettingsTarget", () => {
  afterEach(() => useProvidersViewStore.getState().reset());
  it("selects the provider on the Providers page so the deep link lands on the broken login", () => {
    focusSettingsTarget({ sectionId: "providers", provider: "glm" });
    expect(useProvidersViewStore.getState().selectedProviderId).toBe("glm");
  });
  it("leaves the page alone for another section, or when no provider is named", () => {
    focusSettingsTarget({ sectionId: "agents", provider: "glm" });
    focusSettingsTarget({ sectionId: "providers", accountId: 7 });
    focusSettingsTarget(undefined);
    expect(useProvidersViewStore.getState().selectedProviderId).toBeNull();
  });
});
