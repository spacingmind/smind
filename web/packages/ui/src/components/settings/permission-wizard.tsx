import { useState } from "react";

import { SettingsGroup, SettingsRow } from "@/components/settings/settings-layout";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import type { PermissionValue, PermissionsView, WorkspaceModeName } from "@/lib/types";

export interface PermissionDraft {
  preset: string;
  mode: WorkspaceModeName;
  /** Only the scopes the person changed (or all, on a first run). */
  scopes: Record<string, PermissionValue>;
}

const MODE_LABEL: Record<WorkspaceModeName, string> = { supervised: "Supervised", steward: "Steward Mode" };
const MODE_HELP: Record<WorkspaceModeName, string> = {
  supervised: "A request no rule allows waits for you.",
  steward: "The Steward answers asks that stay inside the task worktree. Everything else still goes to you.",
};
const VALUE_LABEL: Record<PermissionValue, string> = { allow: "Allow", ask: "Ask me", deny: "Deny" };

/** Plain titles for the fixed floors; an unknown id falls back to a sentence-cased version of it. */
const FLOOR_TITLE: Record<string, string> = {
  "no-add-all": "Stage named files only",
  "no-force-push": "No force pushes",
  "no-install-state": "Install state is off limits",
  "no-merge": "No merging or releasing",
  "no-secrets": "No secrets in the transcript",
  "money-infra": "Money and infrastructure",
};
export function floorTitle(id: string): string {
  if (FLOOR_TITLE[id]) return FLOOR_TITLE[id];
  const words = id.replace(/[-_]+/g, " ").trim();
  return words.charAt(0).toUpperCase() + words.slice(1);
}

type Step = { kind: "preset" } | { kind: "mode" } | { kind: "scope"; id: string } | { kind: "floors" } | { kind: "summary" };

function Option({ selected, title, hint, onClick, testId }: { selected: boolean; title: string; hint?: string; onClick: () => void; testId: string }) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={selected}
      data-testid={testId}
      onClick={onClick}
      className={cn(
        "flex w-full items-start gap-3 px-4 py-3 text-left transition-colors hover:bg-muted/40",
        selected && "bg-muted/60"
      )}
    >
      <span
        aria-hidden
        className={cn("mt-1 size-3.5 shrink-0 rounded-full border", selected ? "border-foreground bg-foreground" : "border-border")}
      />
      <span className="flex min-w-0 flex-col gap-0.5">
        <span className="text-ui-base text-foreground">{title}</span>
        {hint && <span className="text-ui-sm text-foreground-muted">{hint}</span>}
      </span>
    </button>
  );
}

/**
 * The permission onboarding wizard (#1335): preset, mode, one screen per scope,
 * the fixed floors, then a summary that shows the generated rules. It edits a
 * draft; `onApply` receives only what differs from the current view, so a
 * re-run changes only what the person changed. `rules` is the preview of the
 * draft (the daemon generates it; the UI never invents rules).
 */
export function PermissionWizard({
  view,
  rules,
  busy,
  onDraftChange,
  onApply,
  onCancel,
}: {
  view: PermissionsView;
  rules: string;
  busy: boolean;
  onDraftChange: (d: PermissionDraft) => void;
  onApply: (d: PermissionDraft) => void;
  onCancel: () => void;
}) {
  const [i, setI] = useState(0);
  const [preset, setPreset] = useState(view.preset);
  const [mode, setMode] = useState<WorkspaceModeName>(view.mode);
  const [scopes, setScopes] = useState<Record<string, PermissionValue>>({});

  const steps: Step[] = [
    { kind: "preset" },
    { kind: "mode" },
    ...view.scopes.map((s): Step => ({ kind: "scope", id: s.id })),
    { kind: "floors" },
    { kind: "summary" },
  ];
  const step = steps[i];
  const draft = (over: Partial<PermissionDraft> = {}): PermissionDraft => ({ preset, mode, scopes, ...over });
  // What a scope resolves to under the draft: the person's pick, the stored answer, else the mode's default.
  const valueOf = (id: string): PermissionValue => {
    const s = view.scopes.find((x) => x.id === id)!;
    return scopes[id] ?? (s.stored ? s.value : s.defaults[mode]);
  };
  const pickScope = (id: string, v: PermissionValue) => {
    const next = { ...scopes, [id]: v };
    setScopes(next);
    onDraftChange(draft({ scopes: next }));
  };
  const pickPreset = (name: string) => {
    const p = view.presets.find((x) => x.name === name);
    const m = p?.mode ?? mode;
    setPreset(name);
    setMode(m);
    onDraftChange(draft({ preset: name, mode: m }));
  };
  const pickMode = (m: WorkspaceModeName) => {
    setMode(m);
    onDraftChange(draft({ mode: m }));
  };
  // Apply sends every scope the person saw on a first run, and only changes on a re-run.
  const payload = (): PermissionDraft => {
    const out: Record<string, PermissionValue> = {};
    for (const s of view.scopes) {
      const v = valueOf(s.id);
      if (!view.configured || v !== s.value) out[s.id] = v;
    }
    return { preset, mode, scopes: out };
  };

  return (
    <div className="flex min-w-0 flex-col gap-4" data-testid="permission-wizard" data-step={step.kind === "scope" ? `scope-${step.id}` : step.kind}>
      <p className="text-ui-sm text-foreground-muted" data-testid="permission-wizard-progress">
        Step {i + 1} of {steps.length}
      </p>

      {step.kind === "preset" && (
        <SettingsGroup title="How do you work?">
          <div role="radiogroup" aria-label="Preset" className="[&>*+*]:border-t [&>*+*]:border-border">
            {view.presets.map((p) => (
              <Option key={p.name} selected={preset === p.name} title={p.title} hint={p.description} onClick={() => pickPreset(p.name)} testId={`permission-preset-${p.name}`} />
            ))}
          </div>
        </SettingsGroup>
      )}

      {step.kind === "mode" && (
        <SettingsGroup title="Who answers what no rule allows?">
          <div role="radiogroup" aria-label="Mode" className="[&>*+*]:border-t [&>*+*]:border-border">
            {(["supervised", "steward"] as const).map((m) => (
              <Option key={m} selected={mode === m} title={MODE_LABEL[m]} hint={MODE_HELP[m]} onClick={() => pickMode(m)} testId={`permission-mode-${m}`} />
            ))}
          </div>
        </SettingsGroup>
      )}

      {step.kind === "scope" &&
        (() => {
          const s = view.scopes.find((x) => x.id === step.id)!;
          const rec = s.defaults[mode];
          return (
            <SettingsGroup title={s.title} description={s.covers}>
              <div role="radiogroup" aria-label={s.title} className="[&>*+*]:border-t [&>*+*]:border-border">
                {s.values.map((v) => (
                  <Option
                    key={v}
                    selected={valueOf(s.id) === v}
                    title={VALUE_LABEL[v]}
                    hint={v === rec ? "Recommended" : undefined}
                    onClick={() => pickScope(s.id, v)}
                    testId={`permission-scope-${s.id}-${v}`}
                  />
                ))}
              </div>
            </SettingsGroup>
          );
        })()}

      {step.kind === "floors" && (
        <SettingsGroup
          title="Always on, not editable"
          description="These hold in every mode and whatever you chose above. Money and infrastructure stay with you."
          testId="permission-floors"
        >
          {view.floors.map((f) => (
            <SettingsRow key={f.id} label={floorTitle(f.id)} description={`${f.level === "human-only" ? "Human only" : "Denied"}: ${f.covers}`} />
          ))}
        </SettingsGroup>
      )}

      {step.kind === "summary" && (
        <div className="flex min-w-0 flex-col gap-3" data-testid="permission-summary">
          <SettingsGroup
            title="Review"
            description={`${MODE_LABEL[mode]}${preset ? `, ${view.presets.find((p) => p.name === preset)?.title ?? preset} preset` : ""}`}
          >
            {view.scopes.map((s) => (
              <SettingsRow
                key={s.id}
                label={s.title}
                className="flex-row items-center justify-between gap-3 py-2"
                control={<span className="text-ui-sm text-foreground-muted" data-testid={`permission-summary-${s.id}`}>{VALUE_LABEL[valueOf(s.id)]}</span>}
              />
            ))}
          </SettingsGroup>
          <details className="rounded-lg border border-border px-4 py-2">
            <summary className="cursor-pointer text-ui-sm text-foreground-muted">Generated rules</summary>
            <pre className="mt-2 max-h-72 overflow-auto whitespace-pre-wrap break-words text-ui-xs text-foreground" data-testid="permission-rules">{rules}</pre>
          </details>
        </div>
      )}

      <div className="flex items-center justify-between gap-2">
        <Button variant="ghost" onClick={i === 0 ? onCancel : () => setI(i - 1)} disabled={busy} data-testid="permission-back">
          {i === 0 ? "Cancel" : "Back"}
        </Button>
        {step.kind === "summary" ? (
          <Button onClick={() => onApply(payload())} disabled={busy} data-testid="permission-apply">
            Apply
          </Button>
        ) : (
          <Button onClick={() => setI(i + 1)} disabled={step.kind === "preset" && !preset} data-testid="permission-next">
            Next
          </Button>
        )}
      </div>
    </div>
  );
}
