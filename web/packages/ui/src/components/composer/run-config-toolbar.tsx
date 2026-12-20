import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import { useQuery } from "@tanstack/react-query";

import { useIsMobile } from "@/hooks/use-mobile";
import { isHardGate, liveGate } from "@/lib/provider-gate";
import { Icons } from "@/lib/icons";

import { useObservedModel } from "@/hooks/use-observed-model";
import { useProfilesForWorkspace } from "@/hooks/use-profiles";
import { ProviderModelPicker, type PickerProfileRow } from "@/components/pickers/provider-model-picker";
import { requestClearCooldown } from "@/lib/gate-events";
import { readRunConfigPreference, writeRunConfigPreference } from "@/components/composer/run-config-preference";
import { setSettingsIntent } from "@/lib/settings-intent";
import { buildBrowserProviders, type ProviderHealth } from "@/lib/model-browser";
import { useDaemonConnection, useDaemonConnectionIdentity } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import { useDefaultAgentStore } from "@/stores/default-agent-store";
import { selectProvider } from "@/stores/providers-view-store";
import {
  effectiveMode,
  providerModes,
  supportsAutoAccept,
} from "@/lib/permission-modes";
import { defaultEffortLabel, reasoningLevels, supportsThinking } from "@/lib/thinking-levels";
import { ModeSelect } from "@/components/pickers/mode-select";
import { ThinkingSelect } from "@/components/pickers/thinking-select";
import { AutoAcceptToggle } from "@/components/pickers/auto-accept-toggle";
import { describeProfile } from "@/lib/describe-profile";
import { Button } from "@/components/ui/button";
import type { AgentProfile, ModeInfo, ProviderInfo, ThinkingLevel } from "@/lib/types";

/**
 * The per-run configuration the composer submits with (run-config IA
 * plan): which agent (profile) was picked, if any, and the three fields a
 * pick seeds.
 *
 * `baseAgentId` is sticky once an agent is picked -- it stays set even
 * after a field is hand-edited, so `custom` can mean "these fields have
 * drifted from `baseAgentId`'s stored config" rather than "no agent is
 * associated with this run at all". `custom` is a per-run override only:
 * hand-editing a field never writes back to the stored profile, and
 * `resetToAgent` is what restores `baseAgentId`'s own values.
 */
export interface RunConfigState {
  /** The last-applied agent profile's id, or null when no agent has ever been picked (or "No agent" was explicitly chosen). */
  baseAgentId: string | null;
  /** True once any field has been hand-edited since baseAgentId was applied. */
  custom: boolean;
  provider: string;
  /** One of the provider's own permission mode ids (ADR-0019); "" means the provider's default. */
  permissionMode: string;
  /** ACP providers only: approve every permission prompt. */
  autoAccept: boolean;
  thinkingLevel: ThinkingLevel;
  /** ADR-0025: the requested model id for the selected provider; "" means the provider's default (nothing is sent). Provider-scoped like permissionMode, so a provider switch resets it. */
  model: string;
}

export interface RunConfigContextValue {
  state: RunConfigState;
  actions: {
    /** The combined picker's one action: picking a model under another provider switches provider and model together (mode/autoAccept reset to the new provider's defaults, ADR-0019); under the current provider only the model changes. "" = the provider's default model (ADR-0025). */
    setProviderModel: (provider: string, model: string) => void;
    setPermissionMode: (mode: string) => void;
    setAutoAccept: (autoAccept: boolean) => void;
    setThinkingLevel: (level: ThinkingLevel) => void;
    /** Applies a profile's stored config to the three fields (ADR-0014's client-side seed) and marks it as the base agent. */
    applyProfile: (profileId: string) => void;
    /** The agent menu's "No agent" entry: detaches from baseAgentId without touching the current field values. */
    clearAgent: () => void;
    /** The ↺ control: re-applies baseAgentId's own stored config, discarding any hand-edits. No-op when no agent is applied. */
    resetToAgent: () => void;
    /** Replaces the whole state (the home landing's hand-off); blocks the default-agent seed from overwriting it. */
    applyState: (next: RunConfigState) => void;
    /** Marks this toolbar's composer as the most recently focused target for palette profile picks. */
    markFocused: () => void;
  };
  meta: {
    pickerTrigger: RefObject<HTMLButtonElement | null>;
    profiles: AgentProfile[];
    providers: ProviderInfo[];
    /** provider.list has not settled yet: the combined picker shows loading states instead of the fallback catalog. */
    providersLoading: boolean;
    /** The selected provider's own permission modes (provider.list's catalog). */
    modes: ModeInfo[];
    /** provider.test results by provider id (lazy, see use-provider-health.ts) -- an unhealthy provider is shown disabled with its reason in the combined picker. */
    health: Record<string, ProviderHealth | undefined>;
    /** Fired each time the combined picker opens (the owner fetches provider health lazily). */
    onPickerOpen: (() => void) | undefined;
    /** state.permissionMode resolved against the provider default -- what the run will actually use. */
    effectiveMode: string;
    /** Whether the selected provider takes autoAccept (ACP). */
    supportsAutoAccept: boolean;
    disabled: boolean;
    /** ADR-0016 P3: the chat's own bound provider (chats.Provider, set on its first run and immutable after) -- non-null makes the combined picker offer only that provider, since a stored agent session is provider-native. */
    boundProvider: string | null;
    /** A cross-provider pick staged for the next turn (#1355 item 10): the picker trigger shows it instead of the bound provider's config. */
    stagedSwitch: { provider: string; model: string } | null;
    /** Present on a provider-bound chat: a pick under another provider is handed here (it stages the switch) instead of changing the run config. */
    onSwitchProvider: ((provider: string, model: string) => void) | undefined;
    /** The chat this config belongs to (null before one exists): where the chip looks for the model a default resolved to. */
    chatId: number | null;
    /** Set while a live-switch-capable run is active: the Mode/Auto-accept pills drive it instead of the next run's config. */
    liveRun: LiveRunControls | null;
    /** Workspace policy for picker availability/defaults (issue 1137). */
    workspacePolicy?: { dataClass: string; defaultProfileId: number | null; defaultModel: string; allowProfiles: number[]; denyProfiles: number[]; allowProviders: string[]; denyProviders: string[]; allowModels: string[]; denyModels: string[] } | null;
  };
}

/**
 * D1 of live-run-composer-and-noise: while a run is live on a provider that
 * supports a live switch (ADR-0019) the Mode and Auto-accept pills show and
 * drive the RUNNING run instead of the next run's config. Absent otherwise.
 */
export interface LiveRunControls {
  /** The running run's provider and id (a live change only syncs the next-run config for the same provider). */
  provider: string;
  runId: string;
  modes: ModeInfo[];
  /** The running run's effective mode id. */
  mode: string;
  autoAccept: boolean;
  showAutoAccept: boolean;
  /** run.setPermissionMode; rejects when the switch fails (the pill surfaces the message). */
  onChange: (change: { modeId?: string; autoAccept?: boolean }) => Promise<void>;
}

const RunConfigContext = createContext<RunConfigContextValue | null>(null);

// Tracks mounted RunConfigToolbar instances and which composer last held focus
// so window-wide palette "Use profile" events apply only to the active composer
// instead of every mounted composer in split-pane layouts (#1567).
let nextToolbarInstanceId = 0;
const mountedToolbars: number[] = [];
const focusedToolbarOrder: number[] = [];

function registerRunConfigToolbar(id: number): () => void {
  if (!mountedToolbars.includes(id)) mountedToolbars.push(id);
  return () => {
    const mIdx = mountedToolbars.indexOf(id);
    if (mIdx !== -1) mountedToolbars.splice(mIdx, 1);
    const fIdx = focusedToolbarOrder.indexOf(id);
    if (fIdx !== -1) focusedToolbarOrder.splice(fIdx, 1);
  };
}

function markRunConfigToolbarFocused(id: number): void {
  if (!mountedToolbars.includes(id)) return;
  const fIdx = focusedToolbarOrder.indexOf(id);
  if (fIdx !== -1) focusedToolbarOrder.splice(fIdx, 1);
  focusedToolbarOrder.push(id);
}

function activeRunConfigToolbarId(): number | null {
  if (focusedToolbarOrder.length > 0) return focusedToolbarOrder[focusedToolbarOrder.length - 1] ?? null;
  if (mountedToolbars.length > 0) return mountedToolbars[mountedToolbars.length - 1] ?? null;
  return null;
}

/** Reads the composer toolbar's shared run config. Only valid inside RunConfigToolbar. */
export function useRunConfig(): RunConfigContextValue {
  const ctx = useContext(RunConfigContext);
  if (!ctx) throw new Error("useRunConfig must be used inside <RunConfigToolbar>");
  return ctx;
}

const EMPTY_HEALTH: Record<string, ProviderHealth | undefined> = {};

const EMPTY_STATE: RunConfigState = { baseAgentId: null, custom: false, provider: "claude-native", permissionMode: "", autoAccept: false, thinkingLevel: "", model: "" };

function effortOptions(state: RunConfigState, providers: ProviderInfo[]) {
  const { provider, model, thinkingLevel } = state;
  const levels = reasoningLevels(provider, model, providers);
  const claude = supportsThinking(provider, providers);
  const fallback = claude ? "standard" : "";
  const label = defaultEffortLabel(provider, model, providers);
  return {
    levels: levels && !claude && levels.length
      ? [{ id: "", label, help: "Use the model's own default reasoning." }, ...levels]
      : levels,
    value: levels?.some((l) => l.id === thinkingLevel) ? thinkingLevel : fallback,
    placeholder: claude ? "Select thinking level" : levels?.length ? label : "Default reasoning",
  };
}

function blocked(provider: string, model: string, providers: ProviderInfo[], health: RunConfigContextValue["meta"]["health"], policy: RunConfigContextValue["meta"]["workspacePolicy"]) {
  const info = providers.find((p) => p.id === provider);
  const now = Date.now();
  return health[provider]?.ok === false || isHardGate(liveGate(info?.gate, now)) ||
    isHardGate(liveGate(info?.modelGates?.[model], now)) ||
    policy?.denyProviders?.includes(provider) || (!!policy?.allowProviders?.length && !policy.allowProviders.includes(provider)) ||
    policy?.denyModels?.includes(model) || (!!model && !!policy?.allowModels?.length && !policy.allowModels.includes(model));
}

/** The initial state for chatId: its own persisted run-config if there is one (falling back to the task's legacy pre-ADR-0016 key for its default chat), else EMPTY_STATE -- the ★ default agent (if any) is seeded separately, once profiles have loaded (see the effect below), since it can't be looked up before profile.list answers. */
function initialStateFor(taskId: number | null, chatId: number | null, isDefaultChat: boolean, initialState: RunConfigState | null = null): RunConfigState {
  return readRunConfigPreference(taskId, chatId, isDefaultChat) ?? initialState ?? EMPTY_STATE;
}

/**
 * The composer's run-config toolbar (run-config IA plan): one compound
 * component -- `RunConfigToolbar.Agent`, `.Provider`, `.Mode`,
 * `.Thinking` -- sharing a single context that holds
 * `{baseAgentId, custom, provider, permissionMode, autoAccept, thinkingLevel}`. The
 * provider is the only place state lives; the parts are pure readers
 * (vercel composition-patterns' state-context-interface / state-decouple-
 * implementation).
 *
 * The state is persisted per task (docs/design.md §9's mechanism, same
 * per-task-key shape as use-composer-draft.ts) so the task header's
 * run-config pill (task-detail.tsx) reflects durable config, not just
 * whatever happens to be in memory -- reloading the page or reopening a
 * closed tab keeps the same picked agent / hand-edits.
 *
 * GLM/Kimi's live ACP run-config options render in this same row (they
 * arrive only once a session is live; the composer mounts them as extra
 * children between the Thinking part and the send controls).
 */
export function RunConfigToolbar({
  taskId,
  chatId,
  isDefaultChat = false,
  boundProvider = null,
  profiles: inputProfiles,
  providers,
  providersLoading = false,
  initialState = null,
  disabled = false,
  providerHealth = EMPTY_HEALTH,
  onPickerOpen,
  onChange,
  liveRun = null,
  workspaceId = null,
  stagedSwitch = null,
  onSwitchProvider,
  focusScopeRef,
  children,
}: {
  /** Keys the per-task legacy-migration lookup only now (ADR-0016 P3 moved the actual persisted state to the chat) -- still needed alongside chatId to form the storage key. null renders with EMPTY_STATE and persists nothing. */
  taskId: number | null;
  /** Keys the per-chat persisted state and the ★ default-agent seed (a chat with no persisted state yet starts from it). null renders with EMPTY_STATE and persists nothing. */
  chatId: number | null;
  /** Whether chatId is taskId's default (oldest) chat -- the only one that migrates the pre-ADR-0016 per-task-only persisted key (see readRunConfigPreference). */
  isDefaultChat?: boolean;
  /** Used only when nothing is persisted for chatId (before EMPTY_STATE); also stops the ★ default agent from overriding it. */
  initialState?: RunConfigState | null;
  /** The chat's own bound provider (chats.Provider), once its first run has set one -- forces state.provider to match and makes the Provider select read-only (ADR-0016 P3). null (not yet bound) leaves the provider freely selectable, as today. */
  boundProvider?: string | null;
  profiles: AgentProfile[];
  providers: ProviderInfo[];
  /** provider.list has not settled yet (see meta.providersLoading). */
  providersLoading?: boolean;
  disabled?: boolean;
  /** provider.test results by provider id; absent/untested providers are enabled. */
  providerHealth?: Record<string, ProviderHealth | undefined>;
  /** Fired each time the combined model picker opens. */
  onPickerOpen?: () => void;
  /**
   * Fires whenever the shared state changes, with the full context value
   * (state + actions) -- the composer submits a run from `state` and lets
   * its textarea's Shift+Tab approval cycle write back through `actions`,
   * without re-implementing either where the keydown lives.
   */
  onChange?: (value: RunConfigContextValue) => void;
  /** The running run's mode controls (see LiveRunControls); null/absent edits the next run's config. */
  liveRun?: LiveRunControls | null;
  /** Workspace for policy availability/defaults (issue 1137). */
  workspaceId?: number | null;
  /** The staged cross-provider switch the picker trigger should show (composer-owned state). */
  stagedSwitch?: { provider: string; model: string } | null;
  /** Called for a pick under a provider other than the chat's bound one. */
  onSwitchProvider?: (provider: string, model: string) => void;
  /** Enclosing composer container (e.g. its <form>) whose focus/pointer events mark this toolbar as the palette target. */
  focusScopeRef?: RefObject<HTMLElement | null>;
  /** The row's parts in layout order, plus any live ACP option controls. */
  children?: ReactNode;
}) {
  const pickerTrigger = useRef<HTMLButtonElement>(null);
  const instanceIdRef = useRef<number | null>(null);
  if (instanceIdRef.current === null) instanceIdRef.current = ++nextToolbarInstanceId;
  const instanceId = instanceIdRef.current;

  const markFocused = useCallback(() => {
    markRunConfigToolbarFocused(instanceId);
  }, [instanceId]);

  useEffect(() => {
    const unregister = registerRunConfigToolbar(instanceId);
    const scope = focusScopeRef?.current ?? null;
    const pane = scope?.closest<HTMLElement>("[data-pane-id]") ?? null;
    const target = pane ?? scope;
    if (target) {
      if (
        (document.activeElement && target.contains(document.activeElement)) ||
        pane?.parentElement?.dataset.testid === "pane-focused"
      ) {
        markRunConfigToolbarFocused(instanceId);
      }
      const onActivate = () => markRunConfigToolbarFocused(instanceId);
      target.addEventListener("focusin", onActivate, true);
      target.addEventListener("pointerdown", onActivate, true);
      return () => {
        target.removeEventListener("focusin", onActivate, true);
        target.removeEventListener("pointerdown", onActivate, true);
        unregister();
      };
    }
    return unregister;
  }, [instanceId, focusScopeRef]);

  const [state, setState] = useState<RunConfigState>(() => initialStateFor(taskId, chatId, isDefaultChat, initialState));

  // Render-phase "adjust state when a prop changes" (same pattern as
  // use-composer-draft.ts's taskId handling): reads the new chat's
  // persisted run-config during the same render that saw the new id, so a
  // chat switch never paints one frame of the previous chat's config.
  // The storage key is the (taskId, chatId) pair (run-config-preference.ts),
  // so "did the selection change" must compare both -- chatId alone would
  // miss a same-chatId-different-task switch (the toolbar's own chatId prop
  // is never reused across tasks in production, since chat ids are globally
  // unique, but standalone tests that pin a fixed chatId across a taskId
  // rerender depend on this being right too).
  const lastSelection = useRef<{ taskId: number | null; chatId: number | null }>({ taskId, chatId });
  const hadPersisted = useRef<boolean>(readRunConfigPreference(taskId, chatId, isDefaultChat) !== null);
  const seededFromDefault = useRef(initialState !== null && !hadPersisted.current);
  const scopedProfiles = useProfilesForWorkspace(workspaceId);
  const profiles = useMemo(() => {
    if (!scopedProfiles.data) return inputProfiles;
    const byId = new Map(scopedProfiles.data.map((p) => [p.ID, p]));
    return inputProfiles.map((p) => {
      const s = byId.get(p.ID);
      return s ? { ...p, available: s.available, reason: s.reason } : p;
    });
  }, [inputProfiles, scopedProfiles.data]);
  const { client: wsClient } = useDaemonConnection();
  const workspacePolicy = useQuery({
    queryKey: queryKeys.workspacePolicy(workspaceId ?? 0),
    enabled: wsClient !== null && !!workspaceId,
    staleTime: 30_000,
    queryFn: async () => {
      if (!wsClient || !workspaceId) throw new Error("no daemon connection");
      return wsClient.call<NonNullable<RunConfigContextValue["meta"]["workspacePolicy"]>>("workspace.policy.get", { workspaceId });
    },
  });
  if (lastSelection.current.taskId !== taskId || lastSelection.current.chatId !== chatId) {
    lastSelection.current = { taskId, chatId };
    hadPersisted.current = readRunConfigPreference(taskId, chatId, isDefaultChat) !== null;
    seededFromDefault.current = false;
    setState(initialStateFor(taskId, chatId, isDefaultChat, initialState));
  }

  const applyProfileFields = useCallback((prev: RunConfigState, p: AgentProfile): RunConfigState => {
    const model = p.Model ?? "";
    if (p.available === false || (boundProvider && boundProvider !== p.Provider) ||
        blocked(p.Provider, model, providers, providerHealth, workspacePolicy.data)) return prev;
    const levels = reasoningLevels(p.Provider, model, providers);
    return {
      baseAgentId: String(p.ID), custom: false, provider: p.Provider, model,
      permissionMode: p.PermissionMode, autoAccept: p.AutoAccept,
      thinkingLevel: levels?.some((l) => l.id === p.ThinkingLevel) ? p.ThinkingLevel : "",
    };
  }, [boundProvider, providers, providerHealth, workspacePolicy.data]);

  // A bound provider overrides whatever the persisted/hand-picked state
  // says the moment it's known (or changes) -- a chat's provider is
  // immutable after its first run, so the toolbar must never show (or let
  // the user pick) anything else, regardless of what was seeded above.
  useEffect(() => {
    if (!boundProvider) return;
    setState((prev) => (prev.provider === boundProvider ? prev : { ...prev, provider: boundProvider, permissionMode: "", autoAccept: false, model: "", thinkingLevel: "", baseAgentId: null, custom: false }));
  }, [boundProvider, chatId]);

  // Workspace policy default (issue 1137) takes priority over the global ★ default.
  useEffect(() => {
    if (hadPersisted.current || seededFromDefault.current) return;
    const pol = workspacePolicy.data;
    if (!pol) return;
    if (pol.defaultProfileId) {
      if (profiles.length === 0) return;
      const p = profiles.find((c) => c.ID === pol.defaultProfileId);
      if (!p) return;
      seededFromDefault.current = true;
      setState((prev) => applyProfileFields(prev, p));
      return;
    }
    if (pol.defaultModel) {
      seededFromDefault.current = true;
      setState((prev) => ({ ...prev, model: pol.defaultModel }));
    }
  }, [workspacePolicy.data, profiles, applyProfileFields]);

  // The ★ default agent (Settings -> Agents): a task that has never had a
  // run-config persisted for it starts from whichever profile is marked
  // default, once profiles have actually loaded (profile.list is async --
  // an empty `profiles` on the first render just means "not answered yet",
  // not "no default"). Fires at most once per task: seededFromDefault
  // guards against re-seeding after the user has since hand-picked "No
  // agent" or a different agent.
  useEffect(() => {
    if (hadPersisted.current || seededFromDefault.current) return;
    const pol = workspacePolicy.data;
    if (pol?.defaultProfileId || pol?.defaultModel) return;
    const defaultAgentId = useDefaultAgentStore.getState().value;
    if (!defaultAgentId) return;
    const p = profiles.find((candidate) => String(candidate.ID) === defaultAgentId);
    if (!p) return;
    seededFromDefault.current = true;
    setState((prev) => applyProfileFields(prev, p));
  }, [profiles, workspacePolicy.data, applyProfileFields]);

  const applyProfile = useCallback(
    (profileId: string) => {
      const p = profiles.find((candidate) => String(candidate.ID) === profileId);
      if (!p || disabled || stagedSwitch) return;
      seededFromDefault.current = true;
      setState((prev) => applyProfileFields(prev, p));
    },
    [profiles, disabled, stagedSwitch, applyProfileFields],
  );

  const clearAgent = useCallback(() => {
    seededFromDefault.current = true;
    setState((prev) => ({ ...prev, baseAgentId: null, custom: false }));
  }, []);

  const applyState = useCallback((next: RunConfigState) => {
    seededFromDefault.current = true;
    setState(next);
  }, []);

  const resetToAgent = useCallback(() => {
    if (state.baseAgentId) applyProfile(state.baseAgentId);
  }, [state.baseAgentId, applyProfile]);

  const setField = useCallback(
    (patch: Partial<Pick<RunConfigState, "provider" | "permissionMode" | "autoAccept" | "thinkingLevel" | "model">>) => {
      setState((prev) => ({ ...prev, ...patch, custom: prev.baseAgentId !== null ? true : prev.custom }));
    },
    [],
  );
  // Modes (W1) and models (ADR-0025) are provider-scoped: switching provider
  // resets to the new provider's own default mode and turns autoAccept off,
  // and the model is the one picked alongside it, so a model id never leaks
  // into a provider that lacks it. Same-provider picks keep the mode.
  // A reasoning level is provider+model scoped too (a codex model lists its own efforts): one the new
  // pick does not list is dropped, so the daemon is never sent a level the model lacks.
  const setProviderModel = useCallback((provider: string, model: string) => {
    if (disabled || (boundProvider && boundProvider !== provider) ||
        blocked(provider, model, providers, providerHealth, workspacePolicy.data)) return;
    setState((prev) => {
      const patch =
        provider === prev.provider ? { model } : { provider, permissionMode: "", autoAccept: false, model };
      const levels = reasoningLevels(provider, model, providers);
      const thinkingLevel = levels?.some((l) => l.id === prev.thinkingLevel) ? prev.thinkingLevel : "";
      return { ...prev, ...patch, thinkingLevel, custom: prev.baseAgentId !== null ? true : prev.custom };
    });
  }, [providers, boundProvider, disabled, providerHealth, workspacePolicy.data]);
  const setPermissionMode = useCallback((permissionMode: string) => setField({ permissionMode }), [setField]);
  const setAutoAccept = useCallback((autoAccept: boolean) => setField({ autoAccept }), [setField]);
  const setThinkingLevel = useCallback((thinkingLevel: ThinkingLevel) => {
    if (disabled || stagedSwitch || (boundProvider && state.provider !== boundProvider) ||
        blocked(state.provider, state.model, providers, providerHealth, workspacePolicy.data)) return;
    if (effortOptions(state, providers).levels?.some((l) => l.id === thinkingLevel)) setField({ thinkingLevel });
  }, [disabled, stagedSwitch, boundProvider, state, providers, providerHealth, workspacePolicy.data, setField]);

  useEffect(() => {
    const scope = focusScopeRef?.current;
    const active = () => !disabled && activeRunConfigToolbarId() === instanceId &&
      !scope?.closest('[hidden], [inert]') && scope?.checkVisibility?.() !== false;
    const onUseAgent = (event: Event) => {
      if (!active()) return;
      const profile = (event as CustomEvent<AgentProfile>).detail;
      if (profile) applyProfile(String(profile.ID));
    };
    const run = (action: string) => {
      if (action === "model") {
        pickerTrigger.current?.focus();
        pickerTrigger.current?.click();
      } else if (action === "effort") {
        const { levels, value } = effortOptions(state, providers);
        if (!levels?.length) return;
        const next = (levels.findIndex((l) => l.id === value) + 1) % levels.length;
        setThinkingLevel(levels[next]!.id);
      }
    };
    const onCommand = (event: Event) => {
      if (!active()) return;
      const action = (event as CustomEvent<string>).detail;
      // Let the palette release its focus trap before opening another surface.
      if (action === "model") requestAnimationFrame(() => { if (active()) run(action); });
      else run(action);
    };
    const onKey = (event: KeyboardEvent) => {
      if (!active() || event.defaultPrevented || event.isComposing || event.repeat || event.shiftKey || event.metaKey ||
          event.getModifierState("AltGraph") ||
          !event.ctrlKey || !event.altKey || !(event.target instanceof HTMLElement) ||
          !event.target.matches("textarea, button") || event.target.closest('[role="dialog"], [role="search"], [inert], [hidden]') ||
          document.querySelector('[aria-modal="true"], [role="dialog"][data-state="open"]')) return;
      const key = (event.code || event.key).replace(/^Key/, "").toLowerCase();
      if (key !== "m" && key !== "e") return;
      event.preventDefault();
      run(key === "m" ? "model" : "effort");
    };
    scope?.addEventListener("keydown", onKey);
    window.addEventListener("smind:use-agent", onUseAgent);
    window.addEventListener("smind:composer-picker", onCommand);
    return () => {
      scope?.removeEventListener("keydown", onKey);
      window.removeEventListener("smind:use-agent", onUseAgent);
      window.removeEventListener("smind:composer-picker", onCommand);
    };
  }, [instanceId, focusScopeRef, disabled, applyProfile, state, providers, setThinkingLevel]);

  const value = useMemo<RunConfigContextValue>(() => {
    return {
      state,
      actions: { setProviderModel, setPermissionMode, setAutoAccept, setThinkingLevel, applyProfile, clearAgent, resetToAgent, applyState, markFocused },
      meta: {
        pickerTrigger,
        profiles,
        providers,
        providersLoading,
        modes: providerModes(providers, state.provider),
        health: providerHealth,
        onPickerOpen,
        effectiveMode: effectiveMode(providers, state.provider, state.permissionMode),
        supportsAutoAccept: supportsAutoAccept(providers, state.provider),
        disabled,
        boundProvider,
        stagedSwitch,
        onSwitchProvider,
        chatId,
        liveRun,
        workspacePolicy: workspacePolicy.data ?? null,
      },
    };
  }, [chatId, state, setProviderModel, setPermissionMode, setAutoAccept, setThinkingLevel, applyProfile, clearAgent, resetToAgent, applyState, markFocused, profiles, providers, providersLoading, disabled, boundProvider, stagedSwitch, onSwitchProvider, providerHealth, onPickerOpen, liveRun, workspacePolicy.data]);

  useEffect(() => {
    onChange?.(value);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [onChange, value]);

  // Persists on every state change (docs/design.md §9) -- taskId or chatId
  // === null (no chat selected) writes nothing, matching
  // use-composer-draft.ts's own no-op-when-null contract.
  useEffect(() => {
    writeRunConfigPreference(taskId, chatId, state);
  }, [taskId, chatId, state]);

  return <RunConfigContext.Provider value={value}>{children}</RunConfigContext.Provider>;
}

/**
 * The one combined provider + model selector (Paseo's combined-model-selector;
 * (removed 2026-12-09, see git history)) -- it replaced the
 * separate Agent, Provider and Model controls. Profiles ("agents") are the
 * pinned root section of its popover, so applying, detaching and managing them
 * works as before; the reset-to-agent button stays beside the trigger while
 * the run config has drifted from the applied profile.
 */
/** `showLabel` keeps a pill's label visible below sm (the home composer's chips); the task composer leaves it off. */
function RunConfigToolbarModelPicker({ showLabel = false }: { showLabel?: boolean } = {}) {
  const { state, actions, meta } = useRunConfig();
  const browserProviders = useMemo(() => {
    const base = buildBrowserProviders(meta.providers, meta.health, { loading: meta.providersLoading });
    const pol = meta.workspacePolicy;
    if (!pol) return base;
    const denyP = new Set(pol.denyProviders ?? []);
    const allowP = new Set(pol.allowProviders ?? []);
    const denyM = new Set(pol.denyModels ?? []);
    const allowM = new Set(pol.allowModels ?? []);
    return base.map((prov) => {
      const providerDenied = denyP.has(prov.id) || (allowP.size > 0 && !allowP.has(prov.id));
      const reason = providerDenied ? `Provider "${prov.id}" is not allowed by workspace policy` : undefined;
      const modelSelection = prov.modelSelection.kind === "models"
        ? {
            ...prov.modelSelection,
            rows: prov.modelSelection.rows.map((r) => {
              const modelDenied = denyM.has(r.modelId) || (allowM.size > 0 && r.modelId !== "" && !allowM.has(r.modelId));
              const rReason = reason || (modelDenied ? `Model "${r.modelId}" is not allowed by workspace policy` : undefined);
              return rReason ? { ...r, unavailableReason: rReason } : r;
            }),
          }
        : prov.modelSelection;
      return reason ? { ...prov, unavailableReason: reason, modelSelection } : { ...prov, modelSelection };
    });
  }, [meta.providers, meta.health, meta.providersLoading, meta.workspacePolicy]);
  const profileRows = useMemo<PickerProfileRow[]>(
    () =>
      meta.profiles.map((p) => ({
        id: String(p.ID),
        name: p.Name,
        summary: describeProfile(p, meta.providers),
        provider: p.Provider,
        model: p.Model ?? "",
        notes: p.Notes || undefined,
        owner: p.owner ?? undefined,
        unavailableReason: meta.boundProvider && meta.boundProvider !== p.Provider ? "Profile uses another provider"
          : meta.stagedSwitch ? "Clear the staged switch to apply a profile"
          : p.available === false ? p.reason || "Unavailable by workspace policy" : undefined,
      })),
    [meta.profiles, meta.providers, meta.boundProvider, meta.stagedSwitch],
  );
  // No chat yet (the home landing): nothing to resolve, and no extra run.list.
  const observedModel = useObservedModel(meta.chatId, state.provider, state.model === "" && meta.chatId !== null);
  const baseAgent = state.baseAgentId ? meta.profiles.find((p) => String(p.ID) === state.baseAgentId) : undefined;
  // The "shown first" model shortlist is kept per daemon (issue 1130): the connection identity the query cache is keyed
  // on. While the desktop build has not resolved its connection yet the shortlist stays off rather than landing under a
  // placeholder key.
  const daemonIdentity = useDaemonConnectionIdentity();
  const shortlistScope = daemonIdentity === "desktop:pending" ? null : daemonIdentity;
  const effort = effortOptions(state, meta.providers);
  const openSettings = (sectionId: string) => window.dispatchEvent(new CustomEvent("smind:open-settings", { detail: { sectionId } }));

  return (
    <div
      className="flex shrink-0 items-center"
      onFocusCapture={actions.markFocused}
      onPointerDownCapture={actions.markFocused}
    >
      <ProviderModelPicker
        composer={{
          trigger: meta.pickerTrigger,
          effort: meta.stagedSwitch ? [] : effort.levels ?? [],
          value: effort.value,
          select: actions.setThinkingLevel,
          reset: baseAgent && !meta.stagedSwitch ? actions.resetToAgent : undefined,
        }}
        providers={browserProviders}
        selectedProvider={meta.stagedSwitch?.provider ?? state.provider}
        selectedModel={meta.stagedSwitch ? meta.stagedSwitch.model : state.model}
        observedModel={meta.stagedSwitch ? undefined : observedModel}
        boundProvider={meta.onSwitchProvider ? null : meta.boundProvider}
        boundNotice={meta.onSwitchProvider ? null : undefined}
        disabled={meta.disabled}
        showLabel={showLabel}
        profileRows={profileRows}
        baseAgentId={state.baseAgentId}
        custom={state.custom}
        onSelect={(provider, model) => {
          if (blocked(provider, model, meta.providers, meta.health, meta.workspacePolicy)) return;
          // A provider-bound chat's other providers stage a switch for the next turn; the bound provider's models change the run config.
          if (meta.onSwitchProvider && meta.boundProvider && provider !== meta.boundProvider) {
            meta.onSwitchProvider(provider, model);
            return;
          }
          // Picking under the bound provider drops any staged switch (the handler clears it), then changes the model.
          if (meta.stagedSwitch) meta.onSwitchProvider?.(provider, model);
          actions.setProviderModel(provider, model);
        }}
        onApplyProfile={actions.applyProfile}
        onClearAgent={actions.clearAgent}
        currentConfig={meta.stagedSwitch ? undefined : { permissionMode: state.permissionMode, autoAccept: state.autoAccept, thinkingLevel: effort.levels?.some((level) => level.id === state.thinkingLevel) ? state.thinkingLevel : "" }}
        onManageAgents={() => openSettings("agents")}
        onCreateProfile={(seed) => {
          setSettingsIntent({ kind: "newProfile", seed });
          openSettings("agents");
        }}
        onEditProfile={(profileId) => {
          setSettingsIntent({ kind: "editProfile", id: Number(profileId) });
          openSettings("agents");
        }}
        onOpenProviderSettings={(providerId) => {
          selectProvider(providerId);
          openSettings("providers");
        }}
        onClearCooldown={requestClearCooldown}
        onOpen={meta.onPickerOpen}
        shortlistScope={shortlistScope}
      />
      {state.custom && (
        <Button
          type="button"
          variant="ghost"
          size="icon-xs"
          aria-label={`Reset to ${baseAgent?.Name ?? "profile"} defaults`}
          title={`Reset to ${baseAgent?.Name ?? "profile"}'s saved config`}
          data-testid="composer-agent-reset"
          disabled={meta.disabled || !!meta.stagedSwitch}
          onClick={() => actions.resetToAgent()}
        >
          <Icons.reset aria-hidden />
        </Button>
      )}
    </div>
  );
}

/**
 * The provider's own permission modes (ADR-0019), straight from
 * provider.list -- labels and help text are the provider's words. For an
 * ACP provider an Auto-accept toggle sits beside it (Paseo's auto_accept:
 * approve every prompt), never switched on by default.
 */
function RunConfigToolbarMode({ showLabel = false }: { showLabel?: boolean } = {}) {
  const { state, actions, meta } = useRunConfig();
  const live = meta.liveRun;
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const modes = live ? live.modes : meta.modes;
  const modeId = live ? live.mode : meta.effectiveMode;
  const autoAccept = live ? live.autoAccept : state.autoAccept;
  const showAutoAccept = live ? live.showAutoAccept : meta.supportsAutoAccept;
  const current = modes.find((m) => m.id === modeId);
  // The mode auto-approves (or ACP Auto-accept is on) -- the pill warns
  // (ShieldAlert + warning colour) without changing any mode semantics.
  const dangerous = current?.autoApproves === true || autoAccept;
  const disabled = meta.disabled;

  // The run ended (or another one started) with a switch still failing: its message is stale.
  const liveRunId = live?.runId;
  useEffect(() => setError(null), [liveRunId]);

  // Live: the RPC switches the running session; a failure is shown inline.
  async function changeLive(liveRun: LiveRunControls, change: { modeId?: string; autoAccept?: boolean }) {
    if (pending) return;
    setPending(true);
    try {
      await liveRun.onChange(change);
      setError(null);
      // The session mode sticks: the next prompt (a queued follow-up, or the run after this
      // one) must go out with what the pill shows now, not the config this run started with.
      if (liveRun.provider === state.provider) {
        if (change.modeId !== undefined) actions.setPermissionMode(change.modeId);
        if (change.autoAccept !== undefined) actions.setAutoAccept(change.autoAccept);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setPending(false);
    }
  }
  const pickMode = (v: string) => {
    if (!v || v === modeId) return;
    if (live) void changeLive(live, { modeId: v });
    else actions.setPermissionMode(v);
  };
  const toggleAutoAccept = () => {
    if (live) void changeLive(live, { autoAccept: !autoAccept });
    else actions.setAutoAccept(!autoAccept);
  };
  return (
    <>
      <ModeSelect modes={modes} value={modeId} onChange={pickMode} disabled={disabled} dangerous={dangerous} variant="pill" showLabel={showLabel} />
      {showAutoAccept && (
        <AutoAcceptToggle checked={autoAccept} onChange={toggleAutoAccept} disabled={disabled} pending={pending} variant="pill" showLabel={showLabel} />
      )}
      {error && (
        <span data-testid="permission-mode-error" role="alert" className="px-1 text-ui-sm text-destructive">
          {error}
        </span>
      )}
    </>
  );
}

function RunConfigToolbarThinking({ showLabel = false }: { showLabel?: boolean } = {}) {
  const { state, actions, meta } = useRunConfig();
  const mobile = useIsMobile();
  const { levels, value, placeholder } = effortOptions(state, meta.providers);
  if (mobile || levels === null) return null;
  return (
    <ThinkingSelect
      label={supportsThinking(state.provider, meta.providers) ? undefined : "Reasoning level"}
      levels={levels}
      value={value}
      onChange={actions.setThinkingLevel}
      disabled={meta.disabled || !!meta.stagedSwitch || levels.length === 0}
      variant="pill"
      showLabel={showLabel}
      placeholder={placeholder}
    />
  );
}

RunConfigToolbar.ModelPicker = RunConfigToolbarModelPicker;
RunConfigToolbar.Mode = RunConfigToolbarMode;

RunConfigToolbar.Thinking = RunConfigToolbarThinking;
