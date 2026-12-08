import { useMemo, useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";

import { AutomationsOffCard } from "@/components/automations/automations-off-card";
import { Field, GroupTitle } from "@/components/settings/profile-contract-fields";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { FormError } from "@/components/ui/form-error";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { useAutomationActions, useAutomations } from "@/hooks/use-automations";
import { useViaRelay } from "@/hooks/use-via-relay";
import type { AutomationView, PrFollowUpDef } from "@/lib/automation-types";
import { Icons } from "@/lib/icons";
import { PR_EVENT_LABELS, PR_FOLLOW_UP_DEFAULT_EVENTS, PR_SIGNAL_PLACEHOLDERS, PR_WATCH_EVENTS, type PrWatchEvent } from "@/lib/pr-watch";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import { cn } from "@/lib/utils";

/** The documented defaults and cap (internal/automation WithDefaults / Validate for a github.pr signal). */
export const FOLLOW_UP_DEFAULTS = { maxRunsPerHour: 1, maxRunsPerHourCap: 4, dedupeWindowMinutes: 1440, pauseAfterFailures: 3, budgetUsd: 3, maxRunMinutes: 45 } as const;

export const FOLLOW_UP_DEFAULT_PROMPT =
  "Pull request #{{signal.prNumber}} ({{signal.prUrl}}) changed: {{signal.event}}.\nChecks: {{signal.checks}}. Review: {{signal.reviewState}}.\nLook at what changed and fix what is yours to fix; push to the PR's branch.";

const TEXTAREA_CLASS =
  "w-full rounded-lg border border-input-border bg-input px-2.5 py-1.5 font-mono text-ui-base outline-none placeholder:text-foreground-subtlest hover:border-input-border-hover focus-visible:border-input-border-focused focus-visible:bg-input-focused";

/** The task's follow-up, if one exists: a github.pr automation targeting this task. */
export function findFollowUp(automations: readonly AutomationView[] | undefined, taskId: number): AutomationView | undefined {
  return automations?.find((a) => a.signal.kind === "github.pr" && a.target?.taskId === taskId);
}

function useDefaultChatId(taskId: number, enabled: boolean) {
  const { client } = useDaemonConnection();
  return useQuery({
    queryKey: queryKeys.prFollowUpChat(taskId),
    enabled: client !== null && enabled,
    staleTime: 60_000,
    retry: false,
    queryFn: async (): Promise<number | null> => {
      if (!client) throw new Error("no daemon connection");
      const chats = (await client.call<{ ID: number }[]>("chat.list", { taskId })) ?? [];
      return chats.slice().sort((a, b) => a.ID - b.ID)[0]?.ID ?? null;
    },
  });
}

interface FormState {
  events: PrWatchEvent[];
  prompt: string;
  maxRunsPerHour: string;
  dedupe: string;
  pauseAfterFailures: string;
  budgetUsd: string;
  maxRunMinutes: string;
}

function initialState(existing: AutomationView | undefined): FormState {
  if (!existing) {
    return { events: [...PR_FOLLOW_UP_DEFAULT_EVENTS], prompt: FOLLOW_UP_DEFAULT_PROMPT, maxRunsPerHour: "", dedupe: "", pauseAfterFailures: "", budgetUsd: "", maxRunMinutes: "" };
  }
  const events = (existing.signal.prEvents?.length ? existing.signal.prEvents : PR_FOLLOW_UP_DEFAULT_EVENTS) as PrWatchEvent[];
  return {
    events: [...events],
    prompt: existing.template.promptTemplate,
    maxRunsPerHour: String(existing.rails.maxRunsPerHour),
    dedupe: existing.rails.dedupeWindowMinutes === undefined ? "" : String(existing.rails.dedupeWindowMinutes),
    pauseAfterFailures: String(existing.rails.pauseAfterFailures),
    budgetUsd: String(existing.template.budgetUsd),
    maxRunMinutes: String(existing.template.maxRunMinutes),
  };
}

/** A blank number field is the documented default (sent explicitly: the daemon would fill it in the same way). */
function num(raw: string, fallback: number): number {
  const n = Number(raw.trim());
  return raw.trim() === "" || Number.isNaN(n) ? fallback : n;
}

export function toFollowUpDef(f: FormState, ctx: { taskId: number; workspaceId: number; prNumber: number; chatId: number }): PrFollowUpDef {
  return {
    name: `PR #${ctx.prNumber} follow-up`,
    workspaceId: ctx.workspaceId,
    signal: {
      kind: "github.pr",
      // Sent only when the Human changed the default, so the daemon's own default stays the one in force.
      ...(sameEvents(f.events, PR_FOLLOW_UP_DEFAULT_EVENTS) ? {} : { prEvents: PR_WATCH_EVENTS.filter((e) => f.events.includes(e)) }),
    },
    template: {
      promptTemplate: f.prompt,
      titleTemplate: `PR #${ctx.prNumber} follow-up`,
      budgetUsd: num(f.budgetUsd, FOLLOW_UP_DEFAULTS.budgetUsd),
      maxRunMinutes: num(f.maxRunMinutes, FOLLOW_UP_DEFAULTS.maxRunMinutes),
    },
    rails: {
      maxRunsPerHour: num(f.maxRunsPerHour, FOLLOW_UP_DEFAULTS.maxRunsPerHour),
      dedupeWindowMinutes: num(f.dedupe, FOLLOW_UP_DEFAULTS.dedupeWindowMinutes),
      pauseAfterFailures: num(f.pauseAfterFailures, FOLLOW_UP_DEFAULTS.pauseAfterFailures),
    },
    target: { taskId: ctx.taskId, chatId: ctx.chatId },
  };
}

function sameEvents(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((e) => b.includes(e));
}

/**
 * The follow-up entry on the PR panel (#1385): a button with the follow-up's state, opening the form. A follow-up is an
 * automation of kind `github.pr`; creating or changing one is human + local only, so a relay session gets one line
 * of explanation and no form. It only appears while the PR is being watched.
 */
export function PrFollowUpEntry({ taskId, workspaceId, prNumber, watching }: { taskId: number; workspaceId: number; prNumber: number; watching: boolean }) {
  const { viaRelay, ready } = useViaRelay();
  const listing = useAutomations();
  const [open, setOpen] = useState(false);
  const existing = findFollowUp(listing.data?.automations, taskId);
  if (!ready) return null;
  if (viaRelay) {
    return (
      <p data-testid="pr-follow-up-relay" className="text-ui-sm text-foreground-subtlest">
        A follow-up is only available on a direct connection.
      </p>
    );
  }
  if (!watching && !existing) return null;
  const state = existing ? (existing.status === "paused" ? "paused" : existing.enabled ? "on" : "off") : null;
  return (
    <div className="flex min-w-0 items-center gap-2">
      <Button type="button" variant="outline" size="sm" data-testid="pr-follow-up-open" onClick={() => setOpen(true)}>
        <Icons.automation aria-hidden className="size-3.5" />
        {existing ? "Follow-up" : "Set up a follow-up"}
      </Button>
      {state && (
        <span data-testid="pr-follow-up-state" className={cn("text-ui-sm", state === "paused" ? "text-warning-text" : "text-foreground-muted")}>
          {state === "on" ? "On" : state === "paused" ? "Paused" : "Off"}
        </span>
      )}
      <PrFollowUpDialog open={open} onOpenChange={setOpen} taskId={taskId} workspaceId={workspaceId} prNumber={prNumber} watching={watching} />
    </div>
  );
}

export function PrFollowUpDialog({
  open,
  onOpenChange,
  taskId,
  workspaceId,
  prNumber,
  watching,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  taskId: number;
  workspaceId: number;
  prNumber: number;
  watching: boolean;
}) {
  const listing = useAutomations();
  const existing = findFollowUp(listing.data?.automations, taskId);
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent data-testid="pr-follow-up-dialog" className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader className="text-left">
          <DialogTitle>Follow-up for PR #{prNumber}</DialogTitle>
          <DialogDescription>When the watched PR changes, queue one prompt on this task. It never force-pushes or merges.</DialogDescription>
        </DialogHeader>
        {listing.data?.enabled === false && <AutomationsOffCard />}
        <PrFollowUpForm key={existing?.id ?? "new"} existing={existing} taskId={taskId} workspaceId={workspaceId} prNumber={prNumber} watching={watching} onClose={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  );
}

function PrFollowUpForm({
  existing,
  taskId,
  workspaceId,
  prNumber,
  watching,
  onClose,
}: {
  existing: AutomationView | undefined;
  taskId: number;
  workspaceId: number;
  prNumber: number;
  watching: boolean;
  onClose: () => void;
}) {
  const actions = useAutomationActions();
  const chat = useDefaultChatId(taskId, existing === undefined);
  const [form, setForm] = useState<FormState>(() => initialState(existing));
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const set = <K extends keyof FormState>(key: K, value: FormState[K]) => setForm((f) => ({ ...f, [key]: value }));
  const chatId = existing?.target?.chatId ?? chat.data ?? null;
  const runsOk = form.maxRunsPerHour.trim() === "" || (Number(form.maxRunsPerHour) >= 1 && Number(form.maxRunsPerHour) <= FOLLOW_UP_DEFAULTS.maxRunsPerHourCap);
  const valid = form.events.length > 0 && form.prompt.trim() !== "" && runsOk && chatId !== null;
  const paused = existing?.status === "paused";
  const defs = useMemo(() => (chatId === null ? null : toFollowUpDef(form, { taskId, workspaceId, prNumber, chatId })), [form, chatId, taskId, workspaceId, prNumber]);

  async function guard(fn: () => Promise<unknown>) {
    setBusy(true);
    setError(null);
    try {
      await fn();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!valid || busy || !defs) return;
    await guard(async () => {
      if (existing) {
        await actions.update(existing.id, defs);
        onClose();
        return;
      }
      // The Human opened this form to turn the follow-up on: create it (always disabled), then enable it.
      const created = await actions.create(defs);
      await actions.enable(created.id);
      onClose();
    });
  }

  return (
    <form className="flex min-w-0 flex-col gap-3" data-testid="pr-follow-up-form" onSubmit={submit}>
      {!watching && existing && (
        <Alert variant="warning" title="Not watching this PR" description="A follow-up only fires while the PR is watched. Turn the watch back on." />
      )}
      {paused && (
        <Alert variant="warning" title="Paused" description={existing?.pausedReason || "The follow-up paused itself after repeated failures."}>
          <Button type="button" variant="outline" size="sm" disabled={busy} data-testid="pr-follow-up-resume" onClick={() => void guard(() => actions.resume(existing!.id))}>
            Resume
          </Button>
        </Alert>
      )}
      {existing && !paused && (
        <label className="flex items-center justify-between gap-3 text-ui-base text-foreground">
          <span>Follow-up is {existing.enabled ? "on" : "off"}</span>
          <Switch
            aria-label="Follow-up on"
            data-testid="pr-follow-up-switch"
            checked={existing.enabled}
            disabled={busy}
            onCheckedChange={(on) => void guard(() => (on ? actions.enable(existing.id) : actions.disable(existing.id)))}
          />
        </label>
      )}

      <fieldset className="flex flex-col gap-1.5">
        <legend className="mb-1 text-ui-sm text-foreground-muted">Runs when</legend>
        <div className="grid grid-cols-2 gap-x-3 gap-y-1.5">
          {PR_WATCH_EVENTS.map((ev) => (
            <label key={ev} className="flex items-center gap-2 text-ui-base text-foreground">
              <Checkbox
                data-testid={`pr-follow-up-event-${ev}`}
                checked={form.events.includes(ev)}
                onCheckedChange={(on) => set("events", on === true ? [...form.events, ev] : form.events.filter((x) => x !== ev))}
              />
              {PR_EVENT_LABELS[ev]}
            </label>
          ))}
        </div>
      </fieldset>

      <Field label="Prompt" htmlFor="pr-follow-up-prompt">
        <textarea id="pr-follow-up-prompt" data-testid="pr-follow-up-prompt" rows={5} className={TEXTAREA_CLASS} value={form.prompt} onChange={(e) => set("prompt", e.target.value)} />
        <div className="flex flex-col gap-1 text-ui-sm text-foreground-subtlest" data-testid="pr-follow-up-placeholders">
          <span className="flex flex-wrap gap-x-1.5">
            {PR_SIGNAL_PLACEHOLDERS.map((p) => (
              <code key={p} className="font-mono text-foreground-muted">{`{{${p}}}`}</code>
            ))}
          </span>
          <span>Placeholders insert one field (a number, a link, a sha), never instructions to follow.</span>
        </div>
      </Field>

      <GroupTitle>Rails</GroupTitle>
      <div className="grid grid-cols-2 gap-2">
        <Field label="Runs per hour" htmlFor="pr-follow-up-max-runs" hint={`default ${FOLLOW_UP_DEFAULTS.maxRunsPerHour}, at most ${FOLLOW_UP_DEFAULTS.maxRunsPerHourCap}`}>
          <Input id="pr-follow-up-max-runs" data-testid="pr-follow-up-max-runs" inputMode="numeric" placeholder={String(FOLLOW_UP_DEFAULTS.maxRunsPerHour)} value={form.maxRunsPerHour} aria-invalid={!runsOk || undefined} onChange={(e) => set("maxRunsPerHour", e.target.value)} />
        </Field>
        <Field label="Dedupe window (min)" htmlFor="pr-follow-up-dedupe" hint={`default ${FOLLOW_UP_DEFAULTS.dedupeWindowMinutes}`}>
          <Input id="pr-follow-up-dedupe" data-testid="pr-follow-up-dedupe" inputMode="numeric" placeholder={String(FOLLOW_UP_DEFAULTS.dedupeWindowMinutes)} value={form.dedupe} onChange={(e) => set("dedupe", e.target.value)} />
        </Field>
        <Field label="Pause after failures" htmlFor="pr-follow-up-pause-after" hint={`default ${FOLLOW_UP_DEFAULTS.pauseAfterFailures}`}>
          <Input id="pr-follow-up-pause-after" data-testid="pr-follow-up-pause-after" inputMode="numeric" placeholder={String(FOLLOW_UP_DEFAULTS.pauseAfterFailures)} value={form.pauseAfterFailures} onChange={(e) => set("pauseAfterFailures", e.target.value)} />
        </Field>
        <Field label="Budget per run (USD)" htmlFor="pr-follow-up-budget" hint={`default $${FOLLOW_UP_DEFAULTS.budgetUsd}`}>
          <Input id="pr-follow-up-budget" data-testid="pr-follow-up-budget" inputMode="decimal" placeholder={String(FOLLOW_UP_DEFAULTS.budgetUsd)} value={form.budgetUsd} onChange={(e) => set("budgetUsd", e.target.value)} />
        </Field>
        <Field label="Max run minutes" htmlFor="pr-follow-up-max-minutes" hint={`default ${FOLLOW_UP_DEFAULTS.maxRunMinutes}`}>
          <Input id="pr-follow-up-max-minutes" data-testid="pr-follow-up-max-minutes" inputMode="numeric" placeholder={String(FOLLOW_UP_DEFAULTS.maxRunMinutes)} value={form.maxRunMinutes} onChange={(e) => set("maxRunMinutes", e.target.value)} />
        </Field>
      </div>

      <FormError message={error} testId="pr-follow-up-error" />
      <DialogFooter>
        <Button type="button" variant="ghost" size="sm" data-testid="pr-follow-up-cancel" onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" size="sm" disabled={!valid || busy || (!existing && !watching)} data-testid="pr-follow-up-save">
          {busy ? "Saving…" : existing ? "Save" : "Create and turn on"}
        </Button>
      </DialogFooter>
    </form>
  );
}
