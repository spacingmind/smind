// providerCatalog.ts is M6's pure selection logic over provider.list's
// catalog: what a new-task form starts with, how model/mode follow the
// chosen provider, and what actually goes on the wire (unchanged model/mode
// are omitted so the daemon default applies). Kept pure -- no react-native
// import -- so vitest covers it against plain data (the followUpPrompt
// discipline). Mirrors Paseo's provider-selection/preferences shape.

import { ModeInfo, ModelInfo, ProviderInfo } from './api';
import { gateSuffix, isHardGate, PLUGIN_ENABLE_HINT, PLUGIN_SECRET_HINT, selectionGate } from './providerGate';

export interface NewTaskSelection {
  provider: string;
  model: string; // '' = "daemon default"
  mode: string; // '' = "daemon default"
  effort: string; // '' = the model's own default reasoning effort; never remembered
}

/** The last selection, per provider (session-only, newTaskPrefs owns storing it). */
export interface RememberedSelection {
  provider?: string;
  byProvider?: Record<string, { model?: string; mode?: string }>;
}

/** The provider's remembered entry, else nothing. */
function rememberedFor(remembered: RememberedSelection | undefined, providerId: string): { model?: string; mode?: string } {
  return remembered?.byProvider?.[providerId] ?? {};
}

/** The remembered model if the provider still lists it, else the catalog's default-flagged model, else ''. */
function resolveModel(p: ProviderInfo, remembered: RememberedSelection | undefined): string {
  const r = rememberedFor(remembered, p.id).model;
  if (r && p.models?.some((m) => m.id === r)) return r;
  return p.models?.find((m) => m.default)?.id ?? '';
}

/** The remembered mode if the provider still lists it, else defaultMode, else ''. */
function resolveMode(p: ProviderInfo, remembered: RememberedSelection | undefined): string {
  const r = rememberedFor(remembered, p.id).mode;
  if (r && p.modes?.some((m) => m.id === r)) return r;
  return p.defaultMode ?? '';
}

/**
 * The selection a form starts with: the remembered provider if it is still
 * in the catalog, else the first provider; model/mode per that provider
 * (remembered else defaults). null for an empty catalog.
 */
export function defaultSelection(providers: ProviderInfo[], remembered?: RememberedSelection, now: number = Date.now()): NewTaskSelection | null {
  if (providers.length === 0) return null;
  // A hard-gated provider (signed out, cooling down...) is not a starting point while another one can run; if every
  // provider is gated the first still opens the form and the notice explains.
  const open = (p: ProviderInfo) => !isHardGate(selectionGate(p, '', now));
  const rememberedOk = remembered?.provider ? providers.find((p) => p.id === remembered.provider && open(p)) : undefined;
  const id = rememberedOk?.id ?? (providers.find(open) ?? providers[0]).id;
  return selectProvider(providers, id, remembered);
}

/** Switching provider unless it is hard-gated: then the current selection stays (the picker never lands on a provider that cannot run). */
export function selectProviderChecked(
  providers: ProviderInfo[],
  providerId: string,
  current: NewTaskSelection,
  remembered?: RememberedSelection,
  now: number = Date.now(),
): NewTaskSelection {
  const p = providers.find((x) => x.id === providerId);
  if (p && isHardGate(selectionGate(p, '', now))) return current;
  const next = selectProvider(providers, providerId, remembered);
  return { ...next, effort: keepEffort(p, next.model, current.effort) };
}

/** Choosing a model unless it is hard-gated: then the current selection stays. */
export function selectModelChecked(p: ProviderInfo | undefined, current: NewTaskSelection, modelId: string, now: number = Date.now()): NewTaskSelection {
  if (modelId && isHardGate(selectionGate(p, modelId, now))) return current;
  return { ...current, model: modelId, effort: keepEffort(p, modelId, current.effort) };
}

/** Provider picker options: label, with " — <reason>" for a live gate (the native Picker cannot disable one item on iOS). */
export function providerOptions(providers: ProviderInfo[], now: number = Date.now()): Array<{ value: string; label: string }> {
  return providers.map((p) => ({ value: p.id, label: providerLabel(p) + gateSuffix(selectionGate(p, '', now)) }));
}

/** Switching provider re-resolves model+mode for that provider (remembered else defaults). */
export function selectProvider(providers: ProviderInfo[], providerId: string, remembered?: RememberedSelection): NewTaskSelection {
  const p = providers.find((x) => x.id === providerId);
  if (!p) return { provider: providerId, model: '', mode: '', effort: '' };
  return { provider: p.id, model: resolveModel(p, remembered), mode: resolveMode(p, remembered), effort: '' };
}

/**
 * The offline catalog (ADR-0042 AC31): the four built-ins, used only while provider.list has not answered or failed,
 * so the new-task form is never empty because one fetch was lost. The daemon's own list is the single source once it
 * answers (instances and providers.custom entries included) and is never merged with this one.
 */
export const FALLBACK_PROVIDERS: ProviderInfo[] = [
  { id: 'claude-native', label: 'Claude Code', runner: 'claude-native' },
  { id: 'codex-native', label: 'Codex', runner: 'codex-native' },
  { id: 'glm', label: 'GLM', runner: 'acp' },
  { id: 'kimi', label: 'Kimi', runner: 'acp' },
];

/** The daemon's catalog when it gave one (null = the fetch failed, [] = it listed nothing), else the offline fallback. */
export function catalogOrFallback(served: ProviderInfo[] | null): ProviderInfo[] {
  return served !== null && served.length > 0 ? served : FALLBACK_PROVIDERS;
}

/** Catalog label (or id), with plugin ownership when present. */
export function providerLabel(p: ProviderInfo): string {
  const label = p.label ?? p.id;
  return p.plugin ? `${label} · plugin ${p.plugin}` : label;
}

/**
 * The read-only provider note (recipe / unverified / key state) for the
 * new-task form: null when there is nothing to say. Reads only recipe,
 * unverified and the secrets' set/fingerprint -- a secret's value never
 * reaches the UI (the daemon only sends a fingerprint anyway).
 */
export function providerNote(p: ProviderInfo | undefined): string | null {
  if (!p) return null;
  if (p.plugin) {
    const inactive = p.inactive || p.pluginState || p.gate?.reason === 'plugin_unavailable';
    const state = p.pluginState === 'global_off' ? 'Plugins are off' : inactive ? 'Plugin disabled' : 'Active';
    const slots = (p.secretSlots ?? []).map((slot) => {
      const label = slot.label ? `${slot.label} (${slot.name})` : slot.name;
      const set = p.secrets?.some((secret) => secret.name === slot.name && secret.set);
      return `${label} · ${slot.required ? 'Required' : 'Optional'} · ${set ? 'Set' : 'Not set'}`;
    });
    return [state, ...slots, ...(inactive ? [PLUGIN_ENABLE_HINT] : []), ...(slots.length ? [PLUGIN_SECRET_HINT] : [])].join('\n');
  }
  const secrets = p.secrets ?? [];
  if (!p.recipe && !p.unverified && secrets.length === 0) return null;
  const parts: string[] = [];
  if (p.recipe) parts.push(`Recipe ${p.recipe}`);
  if (p.unverified) parts.push('Unverified');
  if (secrets.length > 0) {
    if (secrets.every((s) => s.set)) {
      const single = secrets.length === 1 ? secrets[0] : undefined;
      parts.push(single?.fingerprint ? `Key set (…${single.fingerprint})` : 'Key set');
    } else {
      parts.push('Key not set');
    }
  }
  return parts.join(' · ');
}

/** First option is the synthetic Default ('' = daemon default), then the catalog's models. */
export function modelOptions(p: ProviderInfo | undefined, now: number = Date.now()): Array<{ value: string; label: string }> {
  return [
    { value: '', label: 'Default' },
    ...(p?.models ?? []).map((m: ModelInfo) => ({ value: m.id, label: m.label + gateSuffix(p?.modelGates?.[m.id] ? selectionGate(p, m.id, now) : undefined) })),
  ];
}

/** The catalog's modes; auto-approves ones say so. A disabled mode stays listed with its reason and is not selectable (#1061 AC16). No synthetic Default: defaultMode is preselected. */
export function modeOptions(p: ProviderInfo | undefined): Array<{ value: string; label: string; enabled?: boolean }> {
  return (p?.modes ?? []).map((m: ModeInfo) => {
    const label = m.autoApproves ? `${m.label} (auto-approves)` : m.label;
    if (!m.disabled) return { value: m.id, label };
    return { value: m.id, label: m.disabledReason ? `${label} — ${m.disabledReason}` : label, enabled: false };
  });
}

const EFFORT_LABELS: Record<string, string> = {
  none: 'None',
  minimal: 'Minimal',
  low: 'Low',
  medium: 'Medium',
  high: 'High',
  xhigh: 'Extra high',
  max: 'Max',
  ultra: 'Ultra',
};

function effortLabel(id: string): string {
  return EFFORT_LABELS[id] ?? id.charAt(0).toUpperCase() + id.slice(1);
}

/** The model's listed reasoning efforts ('' modelId = the provider's default model). */
function modelEfforts(p: ProviderInfo | undefined, modelId: string): { efforts: NonNullable<ModelInfo['efforts']>; defaultEffort?: string } {
  const m = modelId ? p?.models?.find((x) => x.id === modelId) : p?.models?.find((x) => x.default);
  return { efforts: m?.efforts ?? [], defaultEffort: m?.defaultEffort };
}

const CLAUDE_THINKING_WORDS = ['off', 'standard', 'extended'] as const;

/** Claude (the built-in and its instances). Hidden thinking omits the control, matching the web composer. */
function claudeFamily(p: ProviderInfo): boolean {
  return p.runner === 'claude-native' || p.extends === 'claude-native' || p.id === 'claude-native';
}

/**
 * Codex: empty when the model lists no efforts; else a Default row (named after defaultEffort) then one row per effort.
 * Claude: a Default row, the thinking words, then the model's advertised effort ids (the catalog already applied the gateway subset, #1061 AC12).
 */
export function effortOptions(p: ProviderInfo | undefined, modelId: string): Array<{ value: string; label: string }> {
  const { efforts, defaultEffort } = modelEfforts(p, modelId);
  if (p && claudeFamily(p)) {
    if (p.thinking === 'hidden') return [];
    return [
      { value: '', label: 'Default' },
      ...CLAUDE_THINKING_WORDS.map((id) => ({ value: id, label: effortLabel(id) })),
      ...efforts.map((e) => ({ value: e.id, label: effortLabel(e.id) })),
    ];
  }
  if (efforts.length === 0) return [];
  return [
    { value: '', label: defaultEffort ? `Default (${effortLabel(defaultEffort)})` : 'Default' },
    ...efforts.map((e) => ({ value: e.id, label: effortLabel(e.id) })),
  ];
}

/** The current effort if the provider/model still lists it, else '' (the daemon would drop a stale level). */
function keepEffort(p: ProviderInfo | undefined, modelId: string, effort: string): string {
  return effort !== '' && effortOptions(p, modelId).some((o) => o.value === effort) ? effort : '';
}

/** What goes on the wire: '' and the daemon's default mode are omitted (undefined), so the default applies. */
export function wireModelMode(p: ProviderInfo | undefined, sel: NewTaskSelection): { model?: string; permissionMode?: string; thinkingLevel?: string } {
  const out: { model?: string; permissionMode?: string; thinkingLevel?: string } = {};
  if (sel.model) out.model = sel.model;
  if (sel.mode && sel.mode !== p?.defaultMode) out.permissionMode = sel.mode;
  const effort = keepEffort(p, sel.model, sel.effort);
  if (effort) out.thinkingLevel = effort;
  return out;
}
