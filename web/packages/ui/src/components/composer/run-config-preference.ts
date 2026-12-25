import type { RunConfigState } from "@/components/composer/run-config-toolbar";
import type { ThinkingLevel } from "@/lib/types";

/** localStorage key for one chat's run-config toolbar state (ADR-0016 P3: `smind:run-config:${taskId}:${chatId}`, replacing the old per-task-only key) -- same per-key shape as use-composer-draft.ts's draftStorageKey (docs/design.md §9). */
export function runConfigStorageKey(taskId: number, chatId: number): string {
  return `smind:run-config:${taskId}:${chatId}`;
}

/** The pre-ADR-0016 per-task-only key, read once to migrate a task's default chat onto the new per-chat key (see readRunConfigPreference). */
function legacyRunConfigStorageKey(taskId: number): string {
  return `smind:run-config:${taskId}`;
}

/** A stored level matches the daemon's syntax check (empty, or a lowercase token). Which ids a model lists is decided when the control renders, so an effort pin survives a reload (issue 1061 AC12). */
function isStoredThinkingLevel(value: unknown): value is ThinkingLevel {
  if (typeof value !== "string" || value.length > 32) return false;
  return value === "" || /^[a-z][a-z0-9_.-]*$/.test(value);
}

/**
 * Validates a stored value, migrating the pre-ADR-0019 shape on the way:
 * a legacy `approvalPolicy` (manual/auto-safe/full-access) is dropped, and
 * the state loads with the provider's own default mode ("") and
 * autoAccept off -- never mapped, since a stale choice can only narrow
 * back to asking a human, never widen (W2). Any other invalid field still
 * rejects the whole value.
 */
export function parseRunConfigState(value: unknown): RunConfigState | null {
  if (typeof value !== "object" || value === null) return null;
  const v = value as Record<string, unknown>;
  const legacy = "approvalPolicy" in v;
  const valid =
    (v.baseAgentId === null || typeof v.baseAgentId === "string") &&
    typeof v.custom === "boolean" &&
    typeof v.provider === "string" &&
    v.provider !== "" &&
    isStoredThinkingLevel(v.thinkingLevel) &&
    (legacy || (typeof v.permissionMode === "string" && typeof v.autoAccept === "boolean"));
  if (!valid) return null;
  return {
    baseAgentId: v.baseAgentId as string | null,
    custom: v.custom as boolean,
    provider: v.provider as string,
    permissionMode: legacy ? "" : (v.permissionMode as string),
    autoAccept: legacy ? false : (v.autoAccept as boolean),
    thinkingLevel: v.thinkingLevel as ThinkingLevel,
    // Absent in state persisted before ADR-0025 -> the provider default.
    model: typeof v.model === "string" ? v.model : "",
  };
}

function readKey(key: string): RunConfigState | null {
  try {
    const raw = window.localStorage.getItem(key);
    if (raw === null) return null;
    const parsed: unknown = JSON.parse(raw);
    return parseRunConfigState(parsed);
  } catch {
    return null;
  }
}

/**
 * Reads chatId's persisted run-config, or null if unset/corrupt/thrown/no
 * chat -- run-config-toolbar.tsx falls back to EMPTY_STATE (or the ★
 * default agent) in that case, never a crash.
 *
 * isDefaultChat migrates the pre-ADR-0016 per-task-only key (plan's P3
 * AC2: "migrate the old per-task key into the default chat"): only the
 * task's default chat ever falls back to it, since every other chat is
 * new and never had a legacy key to inherit.
 */
export function readRunConfigPreference(
  taskId: number | null,
  chatId: number | null,
  isDefaultChat: boolean,
): RunConfigState | null {
  if (taskId === null || chatId === null || typeof window === "undefined") return null;
  const own = readKey(runConfigStorageKey(taskId, chatId));
  if (own) return own;
  return isDefaultChat ? readKey(legacyRunConfigStorageKey(taskId)) : null;
}

/** Best-effort persistence -- a write failure never stops the toolbar applying the change for the rest of the session. */
export function writeRunConfigPreference(taskId: number | null, chatId: number | null, state: RunConfigState): void {
  if (taskId === null || chatId === null || typeof window === "undefined") return;
  try {
    window.localStorage.setItem(runConfigStorageKey(taskId, chatId), JSON.stringify(state));
  } catch {
    // Best-effort only.
  }
}

/** The run settings a turn carries, as `RunEntry` and run.list's rows report them. */
export interface RunSettingsSource {
  provider: string;
  permissionMode: string;
  autoAccept: boolean;
  thinkingLevel: ThinkingLevel;
  model?: string;
  profileId?: number;
}

/**
 * The composer state that reproduces a finished turn's settings: its provider, model, thinking level,
 * permission mode, auto-accept and the agent it launched with. A send is only ever tagged with that
 * agent while every field still equals the profile's (lib/run-profile.ts), and that held when this
 * turn was sent, so `custom: false` is accurate.
 */
export function runConfigFromRun(run: RunSettingsSource): RunConfigState {
  return {
    baseAgentId: run.profileId ? String(run.profileId) : null,
    custom: false,
    provider: run.provider,
    permissionMode: run.permissionMode,
    autoAccept: run.autoAccept,
    thinkingLevel: run.thinkingLevel,
    model: run.model ?? "",
  };
}

/**
 * A new fork starts with the settings of the turn it was forked at (#1728): the fork is a new chat with
 * no stored run config, so without this it would fall back to the provider's or the workspace's default
 * model. Never overwrites a config the chat already has.
 */
export function seedForkRunConfig(taskId: number, chatId: number, run: RunSettingsSource): void {
  if (!run.provider || readRunConfigPreference(taskId, chatId, false) !== null) return;
  writeRunConfigPreference(taskId, chatId, runConfigFromRun(run));
}
