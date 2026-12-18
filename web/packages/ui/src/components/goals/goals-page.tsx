import { useEffect, useState, type FormEvent, type ReactNode } from "react";

import { DesktopWindowControls } from "@/components/desktop-window-controls";
import { SettingsEmptyCard } from "@/components/settings/settings-layout";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { FormError } from "@/components/ui/form-error";
import { Input } from "@/components/ui/input";
import { LoadingRows } from "@/components/ui/loading-rows";
import { StatusBadge, type StatusBadgeStatus } from "@/components/ui/status-badge";
import { useGoalActions, useGoalDetail, useRootGoals, type GoalInput } from "@/hooks/use-goals";
import { usePageLeftInset } from "@/hooks/use-page-chrome";
import { Icons } from "@/lib/icons";
import { isDesktop } from "@/lib/platform";
import { externalLinkProps } from "@/lib/external-link";
import { goalDecisionLabel, type GoalDecisionKind } from "@/lib/inbox-types";
import { formatRelativeTime } from "@/lib/relative-time";
import type {
  ActionClass,
  Goal,
  GoalAutonomy,
  GoalAutonomyChange,
  GoalCriteriaResult,
  GoalDecision,
  GoalDraft,
  GoalEvidence,
  GoalLedger,
  GoalOutboundAction,
  GoalPass,
  GoalPassOutcome,
  GoalPlanItem,
  GoalState,
  GoalSummary,
  GoalTaskLink,
} from "@/lib/types";

/** Tailwind `p-2`, which an inline `paddingLeft` replaces (see InboxScreen). */
const BASE_PADDING_PX = 8;

const FIELD_CLASS =
  "min-h-16 w-full resize-y rounded-lg border border-input-border bg-input px-2.5 py-1.5 text-ui-base outline-none placeholder:text-foreground-subtlest hover:border-input-border-hover focus-visible:border-input-border-focused focus-visible:bg-input-focused";

const STATE_LABEL: Record<GoalState, string> = {
  draft: "Draft",
  active: "Active",
  paused: "Paused",
  met: "Met",
  missed: "Missed",
  stopped: "Stopped",
};

const STATE_STATUS: Record<GoalState, StatusBadgeStatus> = {
  draft: "neutral",
  active: "running",
  paused: "warning",
  met: "success",
  missed: "danger",
  stopped: "neutral",
};

const AUTONOMY: GoalAutonomy[] = ["L0", "L1", "L2", "L3"];

/** What each level lets agents do (#1587); the same table as docs/orchestration.md and internal/goal/autonomy.go. */
export const AUTONOMY_TEXT: Record<GoalAutonomy, string> = {
  L0: "You assign the work. Agents do not plan.",
  L1: "An agent plans, and you approve each plan before work starts.",
  L2: "As L1, and the daemon acts within your rules on its own, such as merging validated work.",
  L3: "As L2, and an agent re-plans within the budget and only reports.",
};

/** The state buttons a goal in each state offers. Met and missed stay on the CLI until criteria runs land (#1576). */
const ACTIONS: Record<GoalState, { state: GoalState; label: string }[]> = {
  draft: [{ state: "active", label: "Activate" }, { state: "stopped", label: "Stop" }],
  active: [{ state: "paused", label: "Pause" }, { state: "stopped", label: "Stop" }],
  paused: [{ state: "active", label: "Resume" }, { state: "stopped", label: "Stop" }],
  met: [],
  missed: [],
  stopped: [],
};

function messageOf(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

/** A deadline as the Human's local date, or "No deadline". */
export function deadlineText(deadline?: string): string {
  if (!deadline) return "No deadline";
  const d = new Date(deadline);
  if (Number.isNaN(d.getTime())) return deadline;
  return `Due ${d.toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" })}`;
}

/** A goal's share weight among active goals (#1590); unset counts as 1. */
export function weightText(weight?: number): string {
  return weight == null ? "1 (default)" : String(weight);
}

/** A budget in US dollars, or "No budget". */
export function budgetText(budget?: number): string {
  if (budget == null) return "No budget";
  return `Budget $${budget.toLocaleString(undefined, { minimumFractionDigits: 0, maximumFractionDigits: 2 })}`;
}

/** An amount in US dollars, to the cent. */
export function usdText(usd: number): string {
  return `$${usd.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
}

const CRITERIA_STATE: Record<string, string> = { pass: "Met", fail: "Not met", inconclusive: "Inconclusive" };

/** The newest criteria result (#1576) as one line: its verdict, its value if the script printed one, and when. */
export function measurementText(r?: GoalCriteriaResult | null): string {
  if (!r) return "Not measured yet";
  const verdict = CRITERIA_STATE[r.state] ?? r.state;
  const value = r.value == null ? "" : `, value ${r.value.toLocaleString()}`;
  return `${verdict}${value}, ${formatRelativeTime(r.ranAt)}`;
}

/** Counted spend (reported plus estimated), with the share of the budget when the goal has one (#1574). */
export function spendText(spendUsd: number, usedPct?: number): string {
  const pct = usedPct == null ? "" : ` (${Math.round(usedPct)}% of budget)`;
  return `${usdText(spendUsd)} spent${pct}`;
}

/** The ledger's total as the detail page shows it: counted spend, runs, and how much of it is an estimate. */
function ledgerText(ledger?: GoalLedger): string {
  if (!ledger) return "Not tracked yet";
  const t = ledger.total;
  const runs = `${t.runs} ${t.runs === 1 ? "run" : "runs"}`;
  const parts = [spendText(t.reportedUsd + t.estimatedUsd, ledger.usedPct), runs];
  if (t.estimatedRuns > 0) parts.push(`${usdText(t.estimatedUsd)} estimated`);
  if (t.unpricedRuns > 0) parts.push(`${t.unpricedRuns} without a price`);
  return parts.join(", ");
}

function GoalStateBadge({ state }: { state: GoalState }) {
  return (
    <StatusBadge status={STATE_STATUS[state]} dot={state === "active"}>
      {STATE_LABEL[state]}
    </StatusBadge>
  );
}

/**
 * The create form, for a root goal or a child of `parentId`. Only the title is required; the deadline is a local
 * date, sent as the end of that day as an RFC 3339 instant.
 */
function GoalForm({ parentId, onDone }: { parentId?: number; onDone: (g: Goal | null) => void }) {
  const { create } = useGoalActions();
  const [title, setTitle] = useState("");
  const [criteria, setCriteria] = useState("");
  const [deadline, setDeadline] = useState("");
  const [budget, setBudget] = useState("");
  const [weight, setWeight] = useState("");
  const [autonomy, setAutonomy] = useState<GoalAutonomy>("L0");
  const [error, setError] = useState<string | null>(null);

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (title.trim() === "") {
      setError("A goal needs a title.");
      return;
    }
    const input: GoalInput = { title: title.trim(), autonomy };
    if (criteria.trim() !== "") input.criteria = criteria.trim();
    if (deadline !== "") {
      const d = new Date(`${deadline}T23:59:59`);
      if (Number.isNaN(d.getTime())) {
        setError("The deadline is not a date.");
        return;
      }
      input.deadline = d.toISOString();
    }
    if (budget.trim() !== "") {
      const n = Number(budget);
      if (!Number.isFinite(n) || n < 0) {
        setError("The budget is a number of US dollars, 0 or more.");
        return;
      }
      input.budgetUsd = n;
    }
    if (weight.trim() !== "") {
      const n = Number(weight);
      if (!Number.isInteger(n) || n < 1 || n > 10) {
        setError("The weight is a whole number from 1 to 10.");
        return;
      }
      input.weight = n;
    }
    setError(null);
    try {
      const g = await create.mutateAsync({ parentId, goal: input });
      onDone(g);
    } catch (err) {
      setError(messageOf(err));
    }
  }

  return (
    <form className="flex flex-col gap-3 rounded-xl border bg-card p-3" data-testid="goal-form" onSubmit={(e) => void submit(e)}>
      <h2 className="text-ui-base font-medium">{parentId === undefined ? "New goal" : "New child goal"}</h2>
      <div className="flex flex-col gap-1 text-ui-sm text-foreground-muted">
        <span aria-hidden>Title</span>
        <Input aria-label="Title" data-testid="goal-form-title" value={title} onChange={(e) => setTitle(e.target.value)} placeholder="For example: 100 paying customers" />
      </div>
      <label className="flex flex-col gap-1 text-ui-sm text-foreground-muted">
        Criteria
        <textarea
          aria-label="Criteria"
          data-testid="goal-form-criteria"
          className={FIELD_CLASS}
          value={criteria}
          onChange={(e) => setCriteria(e.target.value)}
          placeholder="How we know it is met, for example a script or a metric."
        />
      </label>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <div className="flex flex-col gap-1 text-ui-sm text-foreground-muted">
          <span aria-hidden>Deadline</span>
          <Input aria-label="Deadline" type="date" data-testid="goal-form-deadline" value={deadline} onChange={(e) => setDeadline(e.target.value)} />
        </div>
        <div className="flex flex-col gap-1 text-ui-sm text-foreground-muted">
          <span aria-hidden>Budget (USD)</span>
          <Input aria-label="Budget (USD)" inputMode="decimal" data-testid="goal-form-budget" value={budget} onChange={(e) => setBudget(e.target.value)} placeholder="Optional" />
        </div>
        <div className="flex flex-col gap-1 text-ui-sm text-foreground-muted">
          <span aria-hidden>Weight (1 to 10)</span>
          <Input aria-label="Weight (1 to 10)" inputMode="numeric" data-testid="goal-form-weight" value={weight} onChange={(e) => setWeight(e.target.value)} placeholder="1" />
        </div>
        <div className="flex flex-col gap-1 text-ui-sm text-foreground-muted">
          Autonomy
          <div className="flex gap-1" role="group" aria-label="Autonomy">
            {AUTONOMY.map((a) => (
              <Button
                key={a}
                type="button"
                size="sm"
                variant={a === autonomy ? "secondary" : "ghost"}
                aria-pressed={a === autonomy}
                data-testid={`goal-form-autonomy-${a}`}
                onClick={() => setAutonomy(a)}
              >
                {a}
              </Button>
            ))}
          </div>
        </div>
      </div>
      {error && <FormError message={error} testId="goal-form-error" />}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" size="sm" onClick={() => onDone(null)}>
          Cancel
        </Button>
        <Button type="submit" size="sm" data-testid="goal-form-save" disabled={create.isPending}>
          {create.isPending ? "Saving…" : "Create draft"}
        </Button>
      </div>
    </form>
  );
}

/** One goal in a list. The root list passes its summary; a child row gets its spend from the parent's ledger. */
function GoalRow({ goal, summary, onOpen }: { goal: Goal; summary?: Partial<GoalSummary>; onOpen: (id: number) => void }) {
  const waiting = summary?.openDecisions ?? 0;
  return (
    <li>
      <button
        type="button"
        data-testid={`goal-row-${goal.id}`}
        onClick={() => onOpen(goal.id)}
        className="flex w-full flex-col gap-1 rounded-xl border bg-card p-3 text-left hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none"
      >
        <span className="flex min-w-0 items-center gap-2">
          <span className="min-w-0 flex-1 truncate text-ui-base font-medium">{goal.title}</span>
          <GoalStateBadge state={goal.state} />
        </span>
        <span className="flex flex-wrap gap-x-3 text-ui-sm text-foreground-muted">
          <span>{deadlineText(goal.deadline)}</span>
          <span>{budgetText(goal.budgetUsd)}</span>
          {summary && (
            <>
              <span data-testid={`goal-row-progress-${goal.id}`}>Progress: {measurementText(summary.criteria)}</span>
              {summary.spendUsd !== undefined && <span data-testid={`goal-row-spend-${goal.id}`}>{spendText(summary.spendUsd, summary.usedPct)}</span>}
            </>
          )}
          {waiting > 0 && (
            <span className="text-warning" data-testid={`goal-row-decisions-${goal.id}`}>
              {waiting} {waiting === 1 ? "decision" : "decisions"} waiting on you
            </span>
          )}
        </span>
      </button>
    </li>
  );
}

function GoalList({ onOpen }: { onOpen: (id: number) => void }) {
  const roots = useRootGoals();
  const [creating, setCreating] = useState(false);
  const goals = roots.data?.goals ?? null;
  const summaries = roots.data?.summaries;

  return (
    <>
      <div className="flex items-center gap-2">
        <p className="flex-1 text-ui-sm text-foreground-muted">
          The goals you set for the company. Agents read them; only you write them.
        </p>
        {!creating && (
          <Button type="button" size="sm" data-testid="goal-new" onClick={() => setCreating(true)}>
            <Icons.add aria-hidden className="size-3.5" /> New goal
          </Button>
        )}
      </div>
      {creating && <GoalForm onDone={(g) => {
        setCreating(false);
        if (g) onOpen(g.id);
      }} />}
      {roots.isError ? (
        <FormError message={`Could not load goals: ${messageOf(roots.error)}`} testId="goals-error" />
      ) : goals === null ? (
        <LoadingRows />
      ) : goals.length === 0 ? (
        !creating && (
          <SettingsEmptyCard
            testId="goals-empty"
            title="No goals yet"
            description="A goal is an outcome with criteria, a deadline and a budget. It starts as a draft; nothing runs until you activate it."
          />
        )
      ) : (
        <ul className="flex flex-col gap-2" data-testid="goals-list">
          {goals.map((g) => (
            <GoalRow key={g.id} goal={g} summary={summaries?.get(g.id)} onOpen={onOpen} />
          ))}
        </ul>
      )}
    </>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-0.5">
      <dt className="text-ui-sm text-foreground-muted">{label}</dt>
      <dd className="text-ui-base break-words whitespace-pre-wrap">{children}</dd>
    </div>
  );
}

const FINAL_STATES: GoalState[] = ["met", "missed", "stopped"];

/** The level, what it allows, the evidence for it and the record of changes. Only the Human changes the level. */
function AutonomySection({ goal, changes, evidence }: { goal: Goal; changes: GoalAutonomyChange[]; evidence?: GoalEvidence }) {
  const { setAutonomy } = useGoalActions();
  const [error, setError] = useState<string | null>(null);
  const level = goal.autonomy ?? "L0";
  const final = FINAL_STATES.includes(goal.state);

  async function choose(autonomy: GoalAutonomy) {
    if (autonomy === level) return;
    setError(null);
    try {
      await setAutonomy.mutateAsync({ id: goal.id, autonomy });
    } catch (err) {
      setError(messageOf(err));
    }
  }

  return (
    <section className="flex flex-col gap-2" data-testid="goal-autonomy">
      <h3 className="text-ui-base font-medium">Autonomy</h3>
      <div className="flex gap-1" role="group" aria-label="Autonomy level">
        {AUTONOMY.map((a) => (
          <Button
            key={a}
            type="button"
            size="sm"
            variant={a === level ? "secondary" : "ghost"}
            aria-pressed={a === level}
            disabled={final || setAutonomy.isPending}
            data-testid={`goal-autonomy-${a}`}
            onClick={() => void choose(a)}
          >
            {a}
          </Button>
        ))}
      </div>
      <p className="text-ui-sm" data-testid="goal-autonomy-text">
        {AUTONOMY_TEXT[level]}
      </p>
      <EvidenceFacts evidence={evidence} />
      {error && <FormError message={error} testId="goal-autonomy-error" />}
      {changes.length > 0 && (
        <ul className="flex flex-col gap-0.5 text-ui-sm text-foreground-muted" data-testid="goal-autonomy-changes">
          {changes.map((c) => (
            <li key={c.id}>
              {c.from} to {c.to}, {formatRelativeTime(c.changedAt)}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function plural(n: number, one: string, many: string): string {
  return `${n} ${n === 1 ? one : many}`;
}

/** The record that justifies the level (#1587), read from the goal's own runs, drafts and merged pull requests. Reverts read as not measured, never as zero, until the goal runner has looked for them. */
function EvidenceFacts({ evidence }: { evidence?: GoalEvidence }) {
  if (!evidence) {
    return (
      <p className="text-ui-sm text-foreground-muted" data-testid="goal-autonomy-evidence">
        Evidence for the level: not measured yet.
      </p>
    );
  }
  const firstPass =
    evidence.reviewedTasks === 0 || evidence.firstPassPct === null
      ? "no reviewed deliveries yet"
      : `${Math.round(evidence.firstPassPct)}% (${evidence.firstPassTasks} of ${plural(evidence.reviewedTasks, "task", "tasks")} accepted at the first review)`;
  const decided = evidence.draftsApproved + evidence.draftsRejected;
  const merged = evidence.mergedPrs ?? 0;
  const reverts = !evidence.revertsMeasured
    ? "not measured yet"
    : merged === 0
      ? "no merged pull requests yet"
      : `${evidence.revertedPrs ?? 0} of ${plural(merged, "merged pull request", "merged pull requests")} reverted`;
  const drafts =
    decided === 0 ? "none answered yet" : `${evidence.draftsApproved} approved as drafted, ${evidence.draftsRejected} rejected`;
  return (
    <dl className="flex flex-col gap-0.5 text-ui-sm text-foreground-muted" data-testid="goal-autonomy-evidence">
      <div className="flex gap-1">
        <dt>First-pass rate:</dt>
        <dd data-testid="goal-evidence-first-pass">{firstPass}</dd>
      </div>
      <div className="flex gap-1">
        <dt>Drafts:</dt>
        <dd data-testid="goal-evidence-drafts">{drafts}</dd>
      </div>
      <div className="flex gap-1">
        <dt>Reverts:</dt>
        <dd data-testid="goal-evidence-reverts">{reverts}</dd>
      </div>
    </dl>
  );
}

const PASS_OUTCOME: Record<GoalPassOutcome, string> = {
  progress: "Progress",
  no_progress: "No progress",
  waiting: "Waiting on you",
  idle: "No work yet",
  budget: "Budget reached",
  deadline: "Deadline passed",
  stalled: "Paused: stalled",
  failures: "Paused: runs failed",
};

/** The goal runner's newest passes (#1580): what each found and why it stopped or paused the goal. */
function RunnerSection({ passes }: { passes: GoalPass[] }) {
  return (
    <section className="flex flex-col gap-2" data-testid="goal-passes">
      <h3 className="text-ui-base font-medium">Runner passes</h3>
      {passes.length === 0 ? (
        <p className="text-ui-sm text-foreground-muted">The daemon has not passed over this goal yet.</p>
      ) : (
        <ul className="flex flex-col gap-1 text-ui-sm">
          {passes.map((p) => (
            <li key={p.id} data-testid={`goal-pass-${p.id}`}>
              <span className="font-medium">{PASS_OUTCOME[p.outcome] ?? p.outcome}</span>
              <span className="text-foreground-muted">
                {", "}
                {p.trigger === "tick" ? "hourly pass" : "after an event"}, {formatRelativeTime(p.at)}
              </span>
              {p.reason && <p className="text-foreground-muted">{p.reason}</p>}
              {p.next && <p className="text-foreground-muted">Next: {p.next}</p>}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

const ACTION_CLASS: Record<ActionClass, string> = {
  read: "Read",
  draft: "Draft",
  send_private: "Send privately",
  publish: "Publish",
  money: "Money",
  legal: "Legal",
};

const OUTBOUND_OUTCOME: Record<GoalOutboundAction["outcome"], string> = {
  refused: "refused",
  drafted: "held as a draft in the Inbox",
  asked: "asked",
  ran: "ran by a standing rule after its cancel window",
  cancelled: "cancelled in its cancel window",
};

/** A goal's connection grants (#1584): "gmail=send_private" reads "gmail (up to Send privately)", a bare name is read only. */
function grantsText(connections: string[] | undefined): string {
  if (!connections?.length) return "None granted";
  return connections
    .map((c) => {
      const [name, cls] = c.split("=", 2).map((s) => s.trim());
      const label = ACTION_CLASS[(cls || "read") as ActionClass] ?? cls;
      return `${name} (up to ${label})`;
    })
    .join(", ");
}

/** The goal's outbound action log (#1583): every MCP call above read its agents asked to make. */
function OutboundSection({ rows }: { rows: GoalOutboundAction[] }) {
  return (
    <section className="flex flex-col gap-2" data-testid="goal-outbound">
      <h3 className="text-ui-base font-medium">Outbound actions</h3>
      {rows.length === 0 ? (
        <p className="text-ui-sm text-foreground-muted">No agent of this goal has asked to send, publish or pay for anything.</p>
      ) : (
        <ul className="flex flex-col gap-1 text-ui-sm">
          {rows.map((a) => (
            <li key={a.id} data-testid={`goal-outbound-${a.id}`}>
              <span className="font-medium">{ACTION_CLASS[a.class] ?? a.class}</span>
              <span className="text-foreground-muted">
                {", "}
                {OUTBOUND_OUTCOME[a.outcome] ?? a.outcome}, {formatRelativeTime(a.at)}
              </span>
              <p className="break-all font-mono text-ui-xs text-foreground-muted">{a.tool}</p>
              {a.seat && <p className="text-foreground-muted">By {a.seat}</p>}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

const DRAFT_CHANNEL: Record<GoalDraft["channel"], string> = {
  github_issue: "Reply on issue",
  github_discussion: "Reply on Discussion",
  docs_page: "Docs page",
  github_release: "Release notes",
  changelog: "Weekly changelog",
  docs_links: "Broken docs links",
};

const DRAFT_STATE: Record<GoalDraft["state"], string> = {
  waiting: "waiting for you in the Inbox",
  approved: "approved",
  rejected: "rejected",
};

/** The goal's drafts (#1585, #1586): what a seat drafted and whether the Human approved it. Nothing here is sent by smind. */
function DraftsSection({ rows }: { rows: GoalDraft[] }) {
  if (rows.length === 0) return null;
  return (
    <section className="flex flex-col gap-2" data-testid="goal-drafts">
      <h3 className="text-ui-base font-medium">Drafts</h3>
      <ul className="flex flex-col gap-2 text-ui-sm">
        {rows.map((d) => (
          <li key={d.id} data-testid={`goal-draft-${d.id}`}>
            <span className="font-medium">{DRAFT_CHANNEL[d.channel] ?? d.channel}</span>
            <span className="text-foreground-muted">
              {" "}
              {d.target}, {DRAFT_STATE[d.state] ?? d.state}, {formatRelativeTime(d.createdAt)}
            </span>
            <details>
              <summary className="cursor-pointer break-words">{d.subject}</summary>
              <p className="whitespace-pre-wrap break-words text-foreground-muted">{d.body}</p>
            </details>
          </li>
        ))}
      </ul>
    </section>
  );
}

/**
 * The decisions waiting on the Human (#1579). Each links to its Inbox row, where it is answered; answered decisions
 * show below as a record.
 */
function DecisionsSection({ decisions, onOpenInbox }: { decisions: GoalDecision[]; onOpenInbox?: (key: string) => void }) {
  const open = decisions.filter((d) => d.state === "open");
  const answered = decisions.filter((d) => d.state !== "open").slice(0, 5);
  return (
    <section className="flex flex-col gap-2" data-testid="goal-decisions">
      <h3 className="text-ui-base font-medium">Decisions</h3>
      {open.length === 0 ? (
        <p className="text-ui-sm text-foreground-muted">No decision is waiting on you.</p>
      ) : (
        <ul className="flex flex-col gap-2 text-ui-sm">
          {open.map((d) => (
            <li key={d.id} className="flex flex-col gap-1 rounded-lg border border-warning/40 p-2" data-testid={`goal-decision-${d.id}`}>
              <span className="flex flex-wrap items-center gap-2">
                <StatusBadge status="warning">{goalDecisionLabel(d.kind as GoalDecisionKind)}</StatusBadge>
                <span className="text-foreground-muted">{formatRelativeTime(d.createdAt)}</span>
              </span>
              <p className="break-words">{d.question}</p>
              {d.budgetUsd != null && <p className="text-foreground-muted">Proposed budget {usdText(d.budgetUsd)}</p>}
              {onOpenInbox && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="self-start"
                  data-testid={`goal-decision-open-${d.id}`}
                  onClick={() => onOpenInbox(`goal_decision:${d.id}`)}
                >
                  Answer in the Inbox
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      {answered.length > 0 && (
        <ul className="flex flex-col gap-0.5 text-ui-sm text-foreground-muted" data-testid="goal-decisions-answered">
          {answered.map((d) => (
            <li key={d.id}>
              {goalDecisionLabel(d.kind as GoalDecisionKind)}: {d.answer ? `answered "${d.answer}"` : d.state}
              {d.answeredAt ? `, ${formatRelativeTime(d.answeredAt)}` : ""}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

/**
 * The work in flight for a goal: the tasks linked to it (#1574), what approved plan items became (#1577: an issue,
 * a task or both) and the drafts waiting in the Inbox (#1585). Tasks open in the workspace; issues open on GitHub.
 */
function WorkSection({
  links,
  planItems,
  waitingDrafts,
  onOpenTask,
}: {
  links: GoalTaskLink[];
  planItems: GoalPlanItem[];
  waitingDrafts: number;
  onOpenTask?: (taskId: number) => void;
}) {
  const linkedTasks = new Set(links.map((l) => l.taskId));
  // Only an https issue link is drawn as a link; a plan item with neither an issue nor an unlinked task adds nothing.
  const items = planItems
    .map((it) => (it.issueUrl && !it.issueUrl.startsWith("https://") ? { ...it, issueUrl: undefined } : it))
    .filter((it) => it.issueUrl || (it.taskId !== undefined && !linkedTasks.has(it.taskId)));
  const empty = links.length === 0 && items.length === 0 && waitingDrafts === 0;
  return (
    <section className="flex flex-col gap-2" data-testid="goal-work">
      <h3 className="text-ui-base font-medium">Work in flight</h3>
      {empty ? (
        <p className="text-ui-sm text-foreground-muted">
          Nothing is linked to this goal yet. Tasks linked to it, and the issues and tasks of a plan you approve, show here.
        </p>
      ) : (
        <ul className="flex flex-col gap-1 text-ui-sm">
          {links.map((l) => (
            <li key={`task-${l.taskId}`} className="flex flex-wrap items-center gap-x-2" data-testid={`goal-work-task-${l.taskId}`}>
              <span className="text-foreground-muted">Task</span>
              {onOpenTask ? (
                <Button type="button" variant="link" size="sm" className="h-auto px-0" onClick={() => onOpenTask(l.taskId)}>
                  {l.taskTitle || `Task ${l.taskId}`}
                </Button>
              ) : (
                <span>{l.taskTitle || `Task ${l.taskId}`}</span>
              )}
              <span className="text-foreground-muted">linked {formatRelativeTime(l.linkedAt)}</span>
            </li>
          ))}
          {items.map((it) => {
            const taskId = it.taskId;
            return (
              <li key={`plan-${it.planId}-${it.itemIndex}`} className="flex flex-wrap items-center gap-x-2" data-testid={`goal-work-plan-${it.planId}-${it.itemIndex}`}>
                <span className="text-foreground-muted">{it.issueUrl ? "Issue" : "Task"}</span>
                {it.issueUrl ? (
                  <a {...externalLinkProps(it.issueUrl)} className="text-primary underline-offset-2 hover:underline">
                    {it.issueNumber !== undefined ? `#${it.issueNumber}` : it.issueUrl}
                  </a>
                ) : onOpenTask && taskId !== undefined ? (
                  <Button type="button" variant="link" size="sm" className="h-auto px-0" onClick={() => onOpenTask(taskId)}>
                    Task {taskId}
                  </Button>
                ) : (
                  <span>Task {taskId}</span>
                )}
                <span className="text-foreground-muted">from plan item {it.itemIndex + 1}{it.linked ? ", an issue that was already open" : ""}</span>
              </li>
            );
          })}
          {waitingDrafts > 0 && (
            <li className="text-foreground-muted" data-testid="goal-work-drafts">
              {waitingDrafts} {waitingDrafts === 1 ? "draft waits" : "drafts wait"} for you in the Inbox (see Drafts below).
            </li>
          )}
        </ul>
      )}
    </section>
  );
}

function GoalPage({
  id,
  onOpen,
  onOpenTask,
  onOpenInbox,
}: {
  id: number;
  onOpen: (id: number | null) => void;
  onOpenTask?: (taskId: number) => void;
  onOpenInbox?: (key: string) => void;
}) {
  const detail = useGoalDetail(id);
  const { setState } = useGoalActions();
  const [addingChild, setAddingChild] = useState(false);
  const [confirmStop, setConfirmStop] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  async function move(state: GoalState) {
    setError(null);
    setNotice(null);
    try {
      const res = await setState.mutateAsync({ id, state });
      setConfirmStop(false);
      if (res.stopped.length > 0) {
        setNotice(`Also stopped ${res.stopped.length} child ${res.stopped.length === 1 ? "goal" : "goals"}.`);
      }
    } catch (err) {
      setError(messageOf(err));
    }
  }

  if (detail.isError) return <FormError message={`Could not load the goal: ${messageOf(detail.error)}`} testId="goal-error" />;
  if (!detail.data) return <LoadingRows />;
  const { goal, children } = detail.data;
  const childSpend = new Map((detail.data.spend?.children ?? []).map((c) => [c.goalId, c.total.reportedUsd + c.total.estimatedUsd]));

  return (
    <div className="flex flex-col gap-5" data-testid="goal-page">
      <div className="flex flex-col gap-2">
        <Button type="button" variant="link" size="sm" className="self-start px-0" onClick={() => onOpen(goal.parentId ?? null)} data-testid="goal-up">
          {goal.parentId === undefined ? "All goals" : "Parent goal"}
        </Button>
        <div className="flex items-center gap-2">
          <h2 className="min-w-0 flex-1 text-ui-lg font-medium break-words" data-testid="goal-title">
            {goal.title}
          </h2>
          <GoalStateBadge state={goal.state} />
        </div>
        <div className="flex flex-wrap gap-2">
          {ACTIONS[goal.state].map((a) => (
            <Button
              key={a.state}
              type="button"
              size="sm"
              variant={a.state === "stopped" ? "destructive" : "outline"}
              data-testid={`goal-action-${a.state}`}
              disabled={setState.isPending}
              onClick={() => (a.state === "stopped" ? setConfirmStop(true) : void move(a.state))}
            >
              {a.label}
            </Button>
          ))}
        </div>
        {error && !confirmStop && <FormError message={error} testId="goal-action-error" />}
        {notice && (
          <p className="text-ui-sm text-foreground-muted" data-testid="goal-notice">
            {notice}
          </p>
        )}
      </div>

      <dl className="grid grid-cols-1 gap-3 rounded-xl border bg-card p-3 sm:grid-cols-2" data-testid="goal-facts">
        <Fact label="Deadline">{deadlineText(goal.deadline)}</Fact>
        <Fact label="Budget">{budgetText(goal.budgetUsd)}</Fact>
        <Fact label="Weight">{weightText(goal.weight)}</Fact>
        <Fact label="Autonomy">{goal.autonomy ?? "L0"}</Fact>
        <Fact label="Owner">{goal.pack || "Not set"}</Fact>
        <Fact label="Criteria">{goal.criteria || "Not set"}</Fact>
        <Fact label="Connections">{grantsText(goal.connections)}</Fact>
        <Fact label="Latest measurement">{measurementText(detail.data.latestCriteria)}</Fact>
        <Fact label="Spend">{ledgerText(detail.data.spend)}</Fact>
      </dl>

      <DecisionsSection decisions={detail.data.decisions ?? []} onOpenInbox={onOpenInbox} />

      <WorkSection
        links={detail.data.links ?? []}
        planItems={detail.data.planItems ?? []}
        waitingDrafts={(detail.data.drafts ?? []).filter((d) => d.state === "waiting").length}
        onOpenTask={onOpenTask}
      />

      <AutonomySection goal={goal} changes={detail.data.autonomyChanges} evidence={detail.data.evidence} />

      <RunnerSection passes={detail.data.passes ?? []} />

      <OutboundSection rows={detail.data.outbound ?? []} />

      <DraftsSection rows={detail.data.drafts ?? []} />

      <section className="flex flex-col gap-2" data-testid="goal-children">
        <div className="flex items-center gap-2">
          <h3 className="flex-1 text-ui-base font-medium">Child goals</h3>
          {!addingChild && ACTIONS[goal.state].length > 0 && (
            <Button type="button" size="sm" variant="outline" data-testid="goal-add-child" onClick={() => setAddingChild(true)}>
              <Icons.add aria-hidden className="size-3.5" /> Add child goal
            </Button>
          )}
        </div>
        {addingChild && <GoalForm parentId={goal.id} onDone={() => setAddingChild(false)} />}
        {children.length === 0 ? (
          <p className="text-ui-sm text-foreground-muted">No child goals.</p>
        ) : (
          <ul className="flex flex-col gap-2">
            {children.map((c) => {
              const spent = childSpend.get(c.id);
              return <GoalRow key={c.id} goal={c} summary={spent === undefined ? undefined : { spendUsd: spent }} onOpen={(cid) => onOpen(cid)} />;
            })}
          </ul>
        )}
      </section>

      <ConfirmDialog
        open={confirmStop}
        onOpenChange={(open) => {
          setConfirmStop(open);
          if (!open) setError(null);
        }}
        title="Stop this goal?"
        description="A stopped goal is final, and every unfinished child goal stops with it."
        confirmLabel="Stop goal"
        pendingLabel="Stopping…"
        pending={setState.isPending}
        error={confirmStop ? error : null}
        onConfirm={() => void move("stopped")}
        testId="goal-stop-dialog"
        confirmTestId="goal-stop-confirm"
      />
    </div>
  );
}

/**
 * The Goals page (#1575): the Human's goals list (state, deadline, budget, newest measurement, spend and decisions
 * waiting) and a page per goal with its facts, the decisions waiting on the Human (each opens its Inbox row), the work
 * in flight (linked tasks, plan issues and tasks, drafts), child goals and state actions. A full-screen view like
 * Automations. Every write is human-only on the daemon (#1572).
 */
export function GoalsPage({
  onNavigateBack,
  onOpenTask,
  onOpenInbox,
}: {
  onNavigateBack: () => void;
  /** Opens a linked task in the workspace. */
  onOpenTask?: (taskId: number) => void;
  /** Opens the Inbox focused on one row, by its key (`goal_decision:<id>`). */
  onOpenInbox?: (key: string) => void;
}) {
  const [openId, setOpenId] = useState<number | null>(null);

  // Escape closes the screen, unless something on top (a menu, a dialog) already consumed it.
  useEffect(() => {
    function onKeyDown(e: globalThis.KeyboardEvent) {
      if (e.key !== "Escape" || e.defaultPrevented) return;
      const open = document.querySelectorAll('[role="dialog"],[role="alertdialog"],[role="menu"],[role="listbox"]');
      if (Array.from(open).some((el) => !el.closest("[inert]"))) return;
      onNavigateBack();
    }
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, [onNavigateBack]);

  const leftInset = usePageLeftInset();
  const headerStyle = leftInset > 0 ? { paddingLeft: BASE_PADDING_PX + leftInset } : undefined;

  return (
    <div className="flex h-full min-h-0 w-full flex-col bg-background" data-testid="goals-screen">
      <header
        className="flex h-12 shrink-0 items-center gap-2 border-b p-2"
        data-testid="goals-header"
        data-tauri-drag-region={isDesktop ? "deep" : undefined}
        style={headerStyle}
      >
        <Button variant="ghost" size="icon" aria-label="Back to app" data-testid="goals-back-button" onClick={onNavigateBack}>
          <Icons.back className="size-4" />
        </Button>
        <h1 className="truncate text-ui-base font-medium">Goals</h1>
        <DesktopWindowControls />
      </header>
      <main className="min-h-0 flex-1 overflow-y-auto" data-testid="goals-content">
        <div className="mx-auto flex w-full max-w-3xl flex-col gap-5 p-4">
          {openId === null ? <GoalList onOpen={setOpenId} /> : <GoalPage key={openId} id={openId} onOpen={setOpenId} onOpenTask={onOpenTask} onOpenInbox={onOpenInbox} />}
        </div>
      </main>
    </div>
  );
}
