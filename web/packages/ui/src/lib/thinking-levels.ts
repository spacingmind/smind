import { providerRunner, type ServedProvider } from "@/lib/provider-catalog";
import type { ModelInfo, ThinkingLevel } from "@/lib/types";

/**
 * The one thinking-level vocabulary every surface shares (run-config IA
 * plan, mirroring lib/permission-modes.ts's single source for permission
 * modes) -- previously duplicated between run-config-toolbar.tsx and
 * profiles-section.tsx with slightly different id sets.
 *
 * Claude-only (see internal/taskrunner/thinking.go's doc comment): every
 * consuming surface gates this list behind `supportsThinking(provider)`,
 * so it isn't repeated here.
 */
export interface ThinkingLevelInfo {
  id: string;
  label: string;
  help: string;
  /** Set when the row sits under a heading: Claude lists thinking words, then the model's effort ids (issue 1061 AC12). */
  group?: string;
}

export const THINKING_LEVELS: ThinkingLevelInfo[] = [
  { id: "off", label: "Off", help: "No extended thinking -- responds immediately." },
  { id: "standard", label: "Standard", help: "The model adapts how much it thinks to the turn." },
  {
    id: "extended",
    label: "Extended",
    help: "A large fixed thinking budget, for turns that need to reason at length before acting.",
  },
];

/** "" (unset) reads as "Standard" everywhere -- that's already the adaptive default in effect, just via no Option at all (see ThinkingLevelUnspecified's own doc comment on the Go side). An effort id uses its own label (issue 1061 AC12). */
export function thinkingLevelLabel(level: ThinkingLevel): string {
  const id = level || "standard";
  return THINKING_LEVELS.find((t) => t.id === id)?.label ?? effortLabel(id);
}

/**
 * Whether provider has a thinking level at all: a claude-native-runner-only (the base and its instances), pre-run
 * control (internal/taskrunner/thinking.go) -- every other provider takes
 * no thinking option, so the control is omitted rather than disabled.
 */
export function supportsThinking(provider: string, providers?: readonly ServedProvider[]): boolean {
  if (providers?.find((p) => p.id === provider)?.thinking === "hidden") return false;
  return providerRunner(provider, providers) === "claude-native";
}

/** The slice of a provider.list row the reasoning levels read: the runner facts plus the served model catalogue. */
export type ReasoningProvider = ServedProvider & { models?: ModelInfo[] };

const EFFORT_LABELS: Readonly<Record<string, string>> = {
  none: "None",
  minimal: "Minimal",
  low: "Low",
  medium: "Medium",
  high: "High",
  xhigh: "Extra high",
  max: "Max",
  ultra: "Ultra",
};

export function effortLabel(id: string): string {
  return EFFORT_LABELS[id] ?? id.charAt(0).toUpperCase() + id.slice(1);
}

/** The model a run would use: the requested id, else the provider's own default model. An explicit unknown id matches nothing. */
function listedModel(provider: string, model: string, providers?: readonly ReasoningProvider[]): ModelInfo | undefined {
  const models = providers?.find((p) => p.id === provider)?.models;
  return (model ? models?.find((m) => m.id === model) : undefined) ?? (model ? undefined : models?.find((m) => m.default));
}

/** Whether id is the model's own default effort (the row the picker marks "(default)"). */
export function isDefaultEffort(model: Pick<ModelInfo, "defaultEffort"> | undefined, id: string): boolean {
  return !!model && model.defaultEffort === id;
}

/** Effort rows for one model. The catalog already applied the gateway subset (issue 1061 AC10), so this lists whatever the model advertises. */
function effortRows(model: ModelInfo | undefined, group?: string): ThinkingLevelInfo[] {
  return (model?.efforts ?? []).map((e) => ({
    id: e.id,
    label: effortLabel(e.id),
    help: [e.description, isDefaultEffort(model, e.id) ? "(default)" : ""].filter(Boolean).join(" "),
    ...(group ? { group } : {}),
  }));
}

/**
 * The reasoning levels a provider+model offers, i.e. the valid `thinkingLevel` values.
 * Claude (issue 1061 AC12): thinking words, then the selected model's advertised effort ids, grouped.
 * A model that lists none (or an unknown id) keeps the thinking words only. A codex-native model
 * offers its own efforts (`[]` when it lists none or the model is unknown). Every other provider
 * is null (no control at all).
 */
export function reasoningLevels(provider: string, model: string, providers?: readonly ReasoningProvider[]): ThinkingLevelInfo[] | null {
  if (supportsThinking(provider, providers)) {
    const efforts = effortRows(listedModel(provider, model, providers), "Effort");
    if (efforts.length === 0) return THINKING_LEVELS;
    return [...THINKING_LEVELS.map((t) => ({ ...t, group: "Thinking" })), ...efforts];
  }
  if (providerRunner(provider, providers) !== "codex-native") return null;
  return effortRows(listedModel(provider, model, providers));
}

/** The model's default effort as a label, for the "Default (medium)" unset row; "Default" when it names none. */
export function defaultEffortLabel(provider: string, model: string, providers?: readonly ReasoningProvider[]): string {
  const d = listedModel(provider, model, providers)?.defaultEffort;
  return d ? `Default (${effortLabel(d)})` : "Default";
}
