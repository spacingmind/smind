import { useMemo, useRef, useState, type FormEvent } from "react";

import { Field, GroupTitle } from "@/components/settings/profile-contract-fields";
import { Checkbox } from "@/components/ui/checkbox";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { FormError } from "@/components/ui/form-error";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useAutomationActions } from "@/hooks/use-automations";
import { useProfileList } from "@/hooks/use-profiles";
import { useWorkspaceTree } from "@/hooks/use-workspace-tree";
import { formatLocal, formatUtc } from "@/lib/automation-format";
import type { AutomationDef, AutomationRails, AutomationSignalKind, AutomationSignalSpec, AutomationTemplate, AutomationView } from "@/lib/automation-types";
import { nextCronRuns } from "@/lib/cron-next";

/** The scalar signal fields a template may reference (internal/automation scalarFields). Signal text is data, never instructions. */
export const SIGNAL_PLACEHOLDERS = ["repo", "workflow", "branch", "headSha", "runId", "runUrl", "conclusion", "event", "scheduledAt", "firedAt", "catchup"] as const;

/** The documented defaults (internal/automation WithDefaults), shown beside the rails they apply to. */
export const RAIL_DEFAULTS = { maxRunsPerHour: 2, dedupeCi: 1440, dedupeCron: 0, pauseAfterFailures: 3, budgetUsd: 3, maxRunMinutes: 45 } as const;

const MODES = ["default", "acceptEdits", "plan"] as const;
const CONCLUSIONS = ["failure", "cancelled", "timed_out"] as const;

const TEXTAREA_CLASS =
  "w-full rounded-lg border border-input-border bg-input px-2.5 py-1.5 font-mono text-ui-base outline-none placeholder:text-foreground-subtlest hover:border-input-border-hover focus-visible:border-input-border-focused focus-visible:bg-input-focused";

interface FormState {
  name: string;
  workspaceId: string;
  profileId: string;
  model: string;
  mode: string;
  kind: AutomationSignalKind;
  cron: string;
  workflow: string;
  branch: string;
  conclusions: string[];
  titleTemplate: string;
  promptTemplate: string;
  maxRunsPerHour: string;
  dedupe: string;
  pauseAfterFailures: string;
  budgetUsd: string;
  maxRunMinutes: string;
  memoryEnabled: boolean;
  worktree: "profile" | "git" | "none";
  archiveWhenDone: boolean;
}

function initialState(a: AutomationView | null): FormState {
  if (!a) {
    return {
      name: "",
      workspaceId: "",
      profileId: "",
      model: "",
      mode: "default",
      kind: "cron",
      cron: "",
      workflow: "",
      branch: "develop",
      conclusions: ["failure"],
      titleTemplate: "",
      promptTemplate: "",
      maxRunsPerHour: "",
      dedupe: "",
      pauseAfterFailures: "",
      budgetUsd: "",
      maxRunMinutes: "",
      memoryEnabled: true,
      worktree: "profile",
      archiveWhenDone: true,
    };
  }
  return {
    name: a.name,
    workspaceId: String(a.workspaceId),
    profileId: a.template.profileId > 0 ? String(a.template.profileId) : "",
    model: a.template.model,
    mode: a.template.mode || "default",
    kind: a.signal.kind,
    cron: a.signal.cron ?? "",
    workflow: a.signal.workflow ?? "",
    branch: a.signal.branch || "develop",
    conclusions: a.signal.conclusions?.length ? a.signal.conclusions : ["failure"],
    titleTemplate: a.template.titleTemplate,
    promptTemplate: a.template.promptTemplate,
    maxRunsPerHour: String(a.rails.maxRunsPerHour),
    dedupe: a.rails.dedupeWindowMinutes === undefined ? "" : String(a.rails.dedupeWindowMinutes),
    pauseAfterFailures: String(a.rails.pauseAfterFailures),
    budgetUsd: String(a.template.budgetUsd),
    maxRunMinutes: String(a.template.maxRunMinutes),
    memoryEnabled: a.rails.memoryEnabled,
    worktree: a.template.worktree || "profile",
    archiveWhenDone: a.rails.archiveWhenDone === true,
  };
}

/** A blank number field means "the documented default" (the daemon fills it in); anything else is sent as typed. */
function num(raw: string): number {
  const n = Number(raw.trim());
  return raw.trim() === "" || Number.isNaN(n) ? 0 : n;
}

/** The signal kinds this form can build; any other kind (smind.event, github.pr) is shown as it is and kept. */
function formEditsSignal(kind: AutomationSignalKind): boolean {
  return kind === "cron" || kind === "github.workflow_run";
}

/** A github.pr follow-up and a heartbeat write to an existing chat, so they name no profile or model of their own. */
function usesSeat(editing: AutomationView | null): boolean {
  return editing?.signal.kind !== "github.pr" && !editing?.target;
}

/**
 * The signal to save. Editing starts from the stored one so a field this form does not show stays; a kind the form
 * cannot edit is returned untouched; switching between the two kinds it can edit starts a fresh signal.
 */
function toSignal(f: FormState, editing: AutomationView | null): AutomationSignalSpec {
  const stored = editing?.signal;
  if (stored && !formEditsSignal(stored.kind)) return stored;
  const base = stored && stored.kind === f.kind ? stored : {};
  return f.kind === "cron"
    ? { ...base, kind: "cron", cron: f.cron.trim() }
    : { ...base, kind: "github.workflow_run", workflow: f.workflow.trim(), branch: f.branch.trim(), conclusions: f.conclusions };
}

/**
 * The definition to save. automation.update replaces the whole definition, so an edit starts from the stored one and
 * overwrites only what the form shows: autoAccept, baseRef, pollMinutes, the target chat and a signal
 * of another kind all stay.
 */
function toDef(f: FormState, editing: AutomationView | null): AutomationDef {
  const template: AutomationTemplate = {
    ...editing?.template,
    profileId: f.profileId === "" ? (editing?.template.profileId ?? 0) : Number(f.profileId),
    model: f.model.trim(),
    // A stored empty mode shows as "default"; saving it unchanged keeps it empty.
    mode: editing && !editing.template.mode && f.mode === "default" ? "" : f.mode,
    titleTemplate: f.titleTemplate.trim(),
    promptTemplate: f.promptTemplate,
    budgetUsd: num(f.budgetUsd),
    maxRunMinutes: num(f.maxRunMinutes),
  };
  // An agent's schedule may name its provider instead of a profile; a profile picked here replaces it.
  if (template.profileId !== editing?.template.profileId) delete template.provider;
  if (f.worktree === "profile") delete template.worktree;
  else template.worktree = f.worktree;

  const rails: AutomationRails = {
    ...editing?.rails,
    maxRunsPerHour: num(f.maxRunsPerHour),
    pauseAfterFailures: num(f.pauseAfterFailures),
    memoryEnabled: f.memoryEnabled,
    memoryMaxBytes: editing?.rails.memoryMaxBytes ?? 0,
  };
  if (f.dedupe.trim() === "") delete rails.dedupeWindowMinutes;
  else rails.dedupeWindowMinutes = num(f.dedupe);
  // An automation saved before the switch existed has none, which reads as off: keep it absent unless it is turned on.
  if (editing && editing.rails.archiveWhenDone === undefined && !f.archiveWhenDone) delete rails.archiveWhenDone;
  else rails.archiveWhenDone = f.archiveWhenDone;

  return {
    name: f.name.trim(),
    workspaceId: Number(f.workspaceId),
    signal: toSignal(f, editing),
    template,
    rails,
    ...(editing?.target ? { target: editing.target } : {}),
  };
}

/** The live "next three fire times" of a cron spec, UTC and local; the daemon's own answer stays the authority on save. */
function CronPreview({ spec }: { spec: string }) {
  const result = useMemo(() => (spec.trim() === "" ? null : nextCronRuns(spec, 3)), [spec]);
  if (!result) return <span className="text-ui-sm text-foreground-subtlest">Five fields: minute hour day-of-month month day-of-week, in UTC. At most every 5 minutes.</span>;
  if (!result.ok) return <FormError message={result.error} size="sm" silent testId="automation-cron-error" />;
  if (result.runs.length === 0) return <FormError message="This schedule never fires." size="sm" silent testId="automation-cron-error" />;
  return (
    <ul className="flex flex-col gap-0.5 text-ui-sm text-foreground-muted" data-testid="automation-cron-preview" aria-label="Next three fire times">
      {result.runs.map((d) => (
        <li key={d.toISOString()}>
          {formatUtc(d.toISOString())} <span className="text-foreground-subtlest">· {formatLocal(d)} local</span>
        </li>
      ))}
    </ul>
  );
}

/**
 * Create / edit one automation (ADR-0044 section 10). Creating always yields a DISABLED automation. The daemon is
 * the validator: its refusal (an unattended mode without the config opt-in, a cadence under 5 minutes, a budget
 * over the ceiling) is shown inline; `onForbidden` lets the page go read-only on a `forbidden` answer.
 */
export function AutomationFormDialog({
  open,
  editing,
  onClose,
  onSaved,
  onForbidden,
}: {
  open: boolean;
  /** null = create. */
  editing: AutomationView | null;
  onClose: () => void;
  onSaved: (message: string) => void;
  onForbidden: (err: unknown) => void;
}) {
  // The target is cleared on close while Radix still plays the exit animation: the title and the form read the last
  // open value, so the dialog fades out whole instead of collapsing to its header (and flipping "Edit x" to "New").
  const last = useRef<{ editing: AutomationView | null }>({ editing });
  if (open) last.current = { editing };
  const shown = last.current.editing;
  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      <DialogContent data-testid="automation-form-dialog" className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader className="text-left">
          <DialogTitle>{shown ? `Edit ${shown.name}` : "New automation"}</DialogTitle>
          <DialogDescription>
            {shown ? "Changes apply to the next signal." : "Created disabled. Enable it when you are ready."}
          </DialogDescription>
        </DialogHeader>
        <AutomationForm key={shown?.id ?? "new"} editing={shown} onClose={onClose} onSaved={onSaved} onForbidden={onForbidden} />
      </DialogContent>
    </Dialog>
  );
}

function AutomationForm({
  editing,
  onClose,
  onSaved,
  onForbidden,
}: {
  editing: AutomationView | null;
  onClose: () => void;
  onSaved: (message: string) => void;
  onForbidden: (err: unknown) => void;
}) {
  const actions = useAutomationActions();
  const profiles = useProfileList();
  const { workspaces } = useWorkspaceTree();
  const [form, setForm] = useState<FormState>(() => initialState(editing));
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => setForm((f) => ({ ...f, [key]: value }));

  const cronOk = form.kind !== "cron" || (form.cron.trim() !== "" && (() => { const r = nextCronRuns(form.cron, 1); return r.ok && r.runs.length > 0; })());
  const signalOk = !formEditsSignal(form.kind) || (form.kind === "cron" ? cronOk : form.workflow.trim() !== "" && form.branch.trim() !== "");
  const seat = usesSeat(editing);
  const ownProvider = form.profileId === "" ? editing?.template.provider : undefined;
  const valid =
    form.name.trim() !== "" &&
    form.workspaceId !== "" &&
    (!seat || ownProvider !== undefined || (form.profileId !== "" && form.model.trim() !== "")) &&
    signalOk &&
    form.titleTemplate.trim() !== "" &&
    form.promptTemplate.trim() !== "";
  const modes = MODES.includes(form.mode as (typeof MODES)[number]) ? [...MODES] : [form.mode, ...MODES];
  const dedupeDefault = form.kind === "cron" ? RAIL_DEFAULTS.dedupeCron : RAIL_DEFAULTS.dedupeCi;

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!valid || saving) return;
    setSaving(true);
    setError(null);
    try {
      const def = toDef(form, editing);
      if (editing) {
        await actions.update(editing.id, def);
        onSaved(`Saved ${def.name}.`);
      } else {
        await actions.create(def);
        onSaved("Created disabled. Enable it when ready.");
      }
    } catch (err) {
      onForbidden(err);
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }

  return (
    <form className="flex flex-col gap-3" data-testid="automation-form" onSubmit={submit}>
      <div className="grid grid-cols-1 gap-2 md:grid-cols-2">
        <Field label="Name" htmlFor="automation-name">
          <Input id="automation-name" data-testid="automation-name" value={form.name} autoComplete="off" onChange={(e) => set("name", e.target.value)} />
        </Field>
        <Field label="Workspace" htmlFor="automation-workspace">
          <Select value={form.workspaceId} onValueChange={(v) => set("workspaceId", v)}>
            <SelectTrigger id="automation-workspace" data-testid="automation-workspace" className="w-full">
              <SelectValue placeholder="Choose a workspace…" />
            </SelectTrigger>
            <SelectContent>
              {(workspaces ?? []).map((w) => (
                <SelectItem key={w.ID} value={String(w.ID)}>
                  {w.Title}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        {seat && (
          <>
            <Field label="Agent profile" htmlFor="automation-profile">
              <Select value={form.profileId} onValueChange={(v) => set("profileId", v)}>
                <SelectTrigger id="automation-profile" data-testid="automation-profile" className="w-full">
                  <SelectValue placeholder={ownProvider ? `No profile (${ownProvider})` : "Choose a profile…"} />
                </SelectTrigger>
                <SelectContent>
                  {profiles.map((p) => (
                    <SelectItem key={p.ID} value={String(p.ID)}>
                      {p.Name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field label="Model" htmlFor="automation-model" hint="An explicit model id; there is no provider default.">
              <Input id="automation-model" data-testid="automation-model" value={form.model} autoComplete="off" spellCheck={false} onChange={(e) => set("model", e.target.value)} />
            </Field>
          </>
        )}
        <Field label="Mode" htmlFor="automation-mode" hint="Runs are unattended: full-access and autoAccept need an opt-in in config.yaml.">
          <Select value={form.mode} onValueChange={(v) => set("mode", v)}>
            <SelectTrigger id="automation-mode" data-testid="automation-mode" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {modes.map((m) => (
                <SelectItem key={m} value={m}>
                  {m}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
      </div>

      {!seat && (
        <p className="text-ui-sm text-foreground-subtlest" data-testid="automation-seat-note">
          This follow-up queues its prompt on the target chat, so it has no profile or model of its own.
        </p>
      )}

      <GroupTitle>Signal</GroupTitle>
      {formEditsSignal(form.kind) ? (
        <>
          <div role="radiogroup" aria-label="Signal" className="flex flex-wrap gap-x-4 gap-y-1">
            {(
              [
                ["cron", "Schedule"],
                ["github.workflow_run", "GitHub workflow failed"],
              ] as const
            ).map(([kind, label]) => (
              <label key={kind} className="flex items-center gap-2 text-ui-base text-foreground">
                <input type="radio" name="automation-signal-kind" data-testid={`automation-kind-${kind}`} checked={form.kind === kind} onChange={() => set("kind", kind)} />
                {label}
              </label>
            ))}
          </div>
          {form.kind === "cron" ? (
            <Field label="Cron (UTC)" htmlFor="automation-cron">
              <Input id="automation-cron" data-testid="automation-cron" className="font-mono" placeholder="0 3 * * *" value={form.cron} autoComplete="off" spellCheck={false} onChange={(e) => set("cron", e.target.value)} />
              <CronPreview spec={form.cron} />
            </Field>
          ) : (
            <div className="grid grid-cols-1 gap-2 md:grid-cols-2">
              <Field label="Workflow" htmlFor="automation-workflow" hint="The workflow's name or file.">
                <Input id="automation-workflow" data-testid="automation-workflow" value={form.workflow} autoComplete="off" spellCheck={false} onChange={(e) => set("workflow", e.target.value)} />
              </Field>
              <Field label="Branch" htmlFor="automation-branch">
                <Input id="automation-branch" data-testid="automation-branch" value={form.branch} autoComplete="off" spellCheck={false} onChange={(e) => set("branch", e.target.value)} />
              </Field>
              <fieldset className="flex flex-wrap items-center gap-x-4 gap-y-1 md:col-span-2">
                <legend className="mb-1 text-ui-sm text-foreground-muted">Conclusions that fire</legend>
                {CONCLUSIONS.map((c) => (
                  <label key={c} className="flex items-center gap-2 text-ui-base text-foreground">
                    <Checkbox
                      data-testid={`automation-conclusion-${c}`}
                      checked={form.conclusions.includes(c)}
                      onCheckedChange={(on) => set("conclusions", on === true ? [...form.conclusions, c] : form.conclusions.filter((x) => x !== c))}
                    />
                    {c}
                  </label>
                ))}
              </fieldset>
            </div>
          )}
        </>
      ) : (
        <div className="flex flex-col gap-1 text-ui-base text-foreground" data-testid="automation-signal-readonly">
          <span>
            <span className="font-mono">{editing?.signal.kind}</span>
            {editing?.signal.eventKinds?.length ? <span className="text-foreground-muted"> · {editing.signal.eventKinds.join(", ")}</span> : null}
            {editing?.signal.prEvents?.length ? <span className="text-foreground-muted"> · {editing.signal.prEvents.join(", ")}</span> : null}
          </span>
          <span className="text-ui-sm text-foreground-subtlest">This form cannot edit this kind of signal. It is saved as it is.</span>
        </div>
      )}

      <GroupTitle>Task</GroupTitle>
      <Field label="Title template" htmlFor="automation-title">
        <Input id="automation-title" data-testid="automation-title" value={form.titleTemplate} autoComplete="off" onChange={(e) => set("titleTemplate", e.target.value)} />
      </Field>
      <Field label="Prompt template" htmlFor="automation-prompt">
        <textarea id="automation-prompt" data-testid="automation-prompt" rows={6} className={TEXTAREA_CLASS} value={form.promptTemplate} onChange={(e) => set("promptTemplate", e.target.value)} />
      </Field>
      <div className="flex flex-col gap-1 text-ui-sm text-foreground-subtlest" data-testid="automation-placeholders">
        <span>
          Placeholders:{" "}
          {SIGNAL_PLACEHOLDERS.map((p) => (
            <code key={p} className="mr-1.5 inline-block font-mono text-foreground-muted">{`{{signal.${p}}}`}</code>
          ))}
        </span>
        <span>Signal text is data: a placeholder inserts a scalar field (an id, a branch, a sha), never instructions the agent should follow.</span>
      </div>
      <Field label="Worktree" htmlFor="automation-worktree" hint="None runs in a scratch folder with no git branch (recommended for ticks).">
        <Select value={form.worktree} onValueChange={(v) => set("worktree", v === "none" ? "none" : v === "git" ? "git" : "profile")}>
          <SelectTrigger id="automation-worktree" data-testid="automation-worktree" className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="profile">Profile default</SelectItem>
            <SelectItem value="git">Git worktree</SelectItem>
            <SelectItem value="none">none (scratch, no branch)</SelectItem>
          </SelectContent>
        </Select>
      </Field>

      <GroupTitle>Rails</GroupTitle>
      <div className="grid grid-cols-2 gap-2 md:grid-cols-3">
        <Field label="Runs per hour" htmlFor="automation-max-runs" hint={`default ${RAIL_DEFAULTS.maxRunsPerHour}`}>
          <Input id="automation-max-runs" data-testid="automation-max-runs" inputMode="numeric" placeholder={String(RAIL_DEFAULTS.maxRunsPerHour)} value={form.maxRunsPerHour} onChange={(e) => set("maxRunsPerHour", e.target.value)} />
        </Field>
        <Field label="Dedupe window (min)" htmlFor="automation-dedupe" hint={`default ${dedupeDefault}${form.kind === "cron" ? "" : " for CI"}`}>
          <Input id="automation-dedupe" data-testid="automation-dedupe" inputMode="numeric" placeholder={String(dedupeDefault)} value={form.dedupe} onChange={(e) => set("dedupe", e.target.value)} />
        </Field>
        <Field label="Pause after failures" htmlFor="automation-pause-after" hint={`default ${RAIL_DEFAULTS.pauseAfterFailures}`}>
          <Input id="automation-pause-after" data-testid="automation-pause-after" inputMode="numeric" placeholder={String(RAIL_DEFAULTS.pauseAfterFailures)} value={form.pauseAfterFailures} onChange={(e) => set("pauseAfterFailures", e.target.value)} />
        </Field>
        <Field label="Budget per run (USD)" htmlFor="automation-budget" hint={`default $${RAIL_DEFAULTS.budgetUsd}`}>
          <Input id="automation-budget" data-testid="automation-budget" inputMode="decimal" placeholder={String(RAIL_DEFAULTS.budgetUsd)} value={form.budgetUsd} onChange={(e) => set("budgetUsd", e.target.value)} />
        </Field>
        <Field label="Max run minutes" htmlFor="automation-max-minutes" hint={`default ${RAIL_DEFAULTS.maxRunMinutes}`}>
          <Input id="automation-max-minutes" data-testid="automation-max-minutes" inputMode="numeric" placeholder={String(RAIL_DEFAULTS.maxRunMinutes)} value={form.maxRunMinutes} onChange={(e) => set("maxRunMinutes", e.target.value)} />
        </Field>
        <label className="flex items-center gap-2 self-end pb-1.5 text-ui-base text-foreground">
          <Checkbox data-testid="automation-memory" checked={form.memoryEnabled} onCheckedChange={(on) => set("memoryEnabled", on === true)} />
          Memory <span className="text-ui-sm text-foreground-subtlest">(default on)</span>
        </label>
        <label className="flex items-center gap-2 self-end pb-1.5 text-ui-base text-foreground md:col-span-2">
          <Checkbox data-testid="automation-archive-when-done" checked={form.archiveWhenDone} onCheckedChange={(on) => set("archiveWhenDone", on === true)} />
          Archive task when done <span className="text-ui-sm text-foreground-subtlest">(default on)</span>
        </label>
      </div>

      <FormError message={error} testId="automation-form-error" />
      <DialogFooter>
        <Button type="button" variant="ghost" size="sm" data-testid="automation-form-cancel" onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" size="sm" data-testid="automation-form-submit" disabled={!valid || saving}>
          {saving ? "Saving…" : editing ? "Save changes" : "Create (disabled)"}
        </Button>
      </DialogFooter>
    </form>
  );
}
