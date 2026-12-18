import { act } from "react";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { GoalsPage } from "@/components/goals/goals-page";
import { RpcError } from "@/lib/ws-client";
import type { Goal, GoalAutonomyChange, GoalDetail, GoalDraft, GoalOutboundAction, GoalPass, GoalState, GoalSummary } from "@/lib/types";
import { renderWithDaemon } from "@/test/render-with-daemon";
import { FakeUsageDaemon } from "@/test/usage-test-client";

const AT = "2026-12-16T00:00:00Z";

function goalOf(id: number, title: string, over: Partial<Goal> = {}): Goal {
  return { id, title, state: "draft", autonomy: "L0", createdAt: AT, updatedAt: AT, ...over };
}

/** A daemon with an in-memory goal store that answers the goal RPCs the page uses and records them. */
function goalDaemon(
  seed: Goal[] = [],
  passes: GoalPass[] = [],
  outbound: GoalOutboundAction[] = [],
  drafts: GoalDraft[] = [],
  extra: { summaries?: GoalSummary[]; detail?: Partial<GoalDetail> } = {},
) {
  const d = new FakeUsageDaemon([]);
  const goals = new Map(seed.map((g) => [g.id, { ...g }]));
  let next = Math.max(0, ...seed.map((g) => g.id)) + 1;
  const goalCalls: { method: string; params: any }[] = [];
  let refuse: string | null = null;
  const changes: GoalAutonomyChange[] = [];
  const base = d.client.call.bind(d.client);
  (d.client as { call: unknown }).call = async (method: string, params?: any): Promise<unknown> => {
    if (!method.startsWith("goal.")) return base(method, params);
    goalCalls.push({ method, params });
    if (refuse) throw new RpcError(refuse, "forbidden");
    const all = [...goals.values()];
    switch (method) {
      case "goal.list":
        return { goals: all.filter((g) => g.parentId === undefined), ...(params?.summary && extra.summaries ? { summaries: extra.summaries } : {}) };
      case "goal.get": {
        const g = goals.get(params.id);
        if (!g) throw new RpcError(`goal.get: goal ${params.id} not found`, "not_found");
        return { goal: g, children: all.filter((c) => c.parentId === g.id), autonomyChanges: changes.filter((c) => c.goalId === g.id), passes: passes.filter((p) => p.goalId === g.id), outbound: outbound.filter((a) => a.goalId === g.id), drafts: drafts.filter((d) => d.goalId === g.id), ...extra.detail };
      }
      case "goal.create": {
        const g = goalOf(next++, params.goal.title, { ...params.goal, parentId: params.parentId });
        goals.set(g.id, g);
        return { goal: g };
      }
      case "goal.edit": {
        const g = goals.get(params.id)!;
        if (params.edit.autonomy && params.edit.autonomy !== g.autonomy) {
          changes.unshift({ id: changes.length + 1, goalId: g.id, from: g.autonomy ?? "L0", to: params.edit.autonomy, actor: "local", changedAt: new Date().toISOString() });
          g.autonomy = params.edit.autonomy;
        }
        return { goal: g };
      }
      case "goal.setState": {
        const g = goals.get(params.id)!;
        g.state = params.state as GoalState;
        const stopped: Goal[] = [];
        if (params.state === "stopped") {
          for (const c of all.filter((x) => x.parentId === g.id && x.state !== "stopped")) {
            c.state = "stopped";
            stopped.push(c);
          }
        }
        return { goal: g, stopped };
      }
    }
    throw new Error(`unexpected ${method}`);
  };
  return { daemon: d, goals, goalCalls, refuseWith: (m: string | null) => (refuse = m) };
}

function spendOf(usd: number) {
  return { runs: 0, reportedUsd: usd, estimatedUsd: 0, estimatedRuns: 0, unpricedRuns: 0, planWindowPct: null };
}

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 8; i++) await Promise.resolve();
  });
}

async function renderPage(seed: Goal[] = [], onNavigateBack = () => {}) {
  const fake = goalDaemon(seed);
  renderWithDaemon(<GoalsPage onNavigateBack={onNavigateBack} />, fake.daemon);
  await flush();
  return fake;
}

describe("GoalsPage", () => {
  it("shows the empty state, then creates a draft and opens its page", async () => {
    const fake = await renderPage();
    await waitFor(() => expect(screen.getByTestId("goals-empty")).toBeInTheDocument());

    fireEvent.click(screen.getByTestId("goal-new"));
    fireEvent.change(screen.getByTestId("goal-form-title"), { target: { value: "100 paying customers" } });
    fireEvent.change(screen.getByTestId("goal-form-budget"), { target: { value: "250" } });
    fireEvent.change(screen.getByTestId("goal-form-weight"), { target: { value: "3" } });
    fireEvent.click(screen.getByTestId("goal-form-autonomy-L1"));
    fireEvent.click(screen.getByTestId("goal-form-save"));

    await waitFor(() => expect(screen.getByTestId("goal-title")).toHaveTextContent("100 paying customers"));
    const create = fake.goalCalls.find((c) => c.method === "goal.create");
    expect(create?.params).toEqual({ goal: { title: "100 paying customers", autonomy: "L1", budgetUsd: 250, weight: 3 } });
    expect(screen.getByTestId("goal-facts")).toHaveTextContent("Budget $250");
    expect(screen.getByTestId("goal-facts")).toHaveTextContent("Weight3");
    expect(screen.getByTestId("goal-facts")).toHaveTextContent("Not measured yet");
  });

  it("refuses a weight outside 1 to 10, without calling the daemon", async () => {
    const fake = await renderPage();
    fireEvent.click(await screen.findByTestId("goal-new"));
    fireEvent.change(screen.getByTestId("goal-form-title"), { target: { value: "Ship" } });
    fireEvent.change(screen.getByTestId("goal-form-weight"), { target: { value: "11" } });
    fireEvent.click(screen.getByTestId("goal-form-save"));
    await waitFor(() => expect(screen.getByTestId("goal-form-error")).toHaveTextContent("from 1 to 10"));
    expect(fake.goalCalls.some((c) => c.method === "goal.create")).toBe(false);
  });

  it("refuses a create without a title, without calling the daemon", async () => {
    const fake = await renderPage();
    fireEvent.click(await screen.findByTestId("goal-new"));
    fireEvent.click(screen.getByTestId("goal-form-save"));
    await waitFor(() => expect(screen.getByTestId("goal-form-error")).toHaveTextContent("needs a title"));
    expect(fake.goalCalls.some((c) => c.method === "goal.create")).toBe(false);
  });

  it("lists root goals with state, deadline and budget", async () => {
    await renderPage([
      goalOf(1, "Launch the shop", { state: "active", deadline: "2027-01-31T12:00:00Z", budgetUsd: 500 }),
      goalOf(2, "Hire a designer"),
    ]);
    const row = await screen.findByTestId("goal-row-1");
    expect(row).toHaveTextContent("Launch the shop");
    expect(row).toHaveTextContent("Active");
    expect(row).toHaveTextContent("Due");
    expect(row).toHaveTextContent("Budget $500");
    expect(row).not.toHaveTextContent("spent");
    expect(screen.getByTestId("goal-row-2")).toHaveTextContent("No deadline");
    expect(screen.getByTestId("goal-row-2")).toHaveTextContent("Draft");
  });

  it("lists progress, spend and decisions waiting from the goal summaries", async () => {
    const fake = goalDaemon([goalOf(1, "Launch the shop", { state: "active", budgetUsd: 100 }), goalOf(2, "Hire a designer")], [], [], [], {
      summaries: [
        { goalId: 1, spendUsd: 12.5, usedPct: 12.5, level: "under", openDecisions: 2, criteria: { id: 1, goalId: 1, trigger: "tick", script: "check.sh", state: "fail", value: 40, exit: 1, durationMs: 5, outputTail: "", ranAt: AT } },
        { goalId: 2, spendUsd: 0, level: "under", openDecisions: 0 },
      ],
    });
    renderWithDaemon(<GoalsPage onNavigateBack={() => {}} />, fake.daemon);
    await flush();
    await waitFor(() => expect(screen.getByTestId("goal-row-spend-1")).toHaveTextContent("$12.50 spent (13% of budget)"));
    expect(screen.getByTestId("goal-row-progress-1")).toHaveTextContent("Progress: Not met, value 40");
    expect(screen.getByTestId("goal-row-decisions-1")).toHaveTextContent("2 decisions waiting on you");
    expect(screen.getByTestId("goal-row-progress-2")).toHaveTextContent("Not measured yet");
    expect(screen.queryByTestId("goal-row-decisions-2")).not.toBeInTheDocument();
    expect(fake.goalCalls.find((c) => c.method === "goal.list")?.params).toEqual({ roots: true, summary: true });
  });

  it("shows the measurement, spend, linked work and pending decisions, each with its way to open", async () => {
    const fake = goalDaemon([goalOf(1, "Launch the shop", { state: "active" })], [], [], [], {
      detail: {
        latestCriteria: { id: 3, goalId: 1, trigger: "tick", script: "check.sh", state: "pass", exit: 0, durationMs: 5, outputTail: "", ranAt: AT },
        spend: { goalId: 1, own: spendOf(0), total: { ...spendOf(2.25), runs: 3 }, level: "under" },
        decisions: [
          { id: 7, goalId: 1, kind: "plan_approval", question: "Approve the launch plan?", state: "open", createdAt: AT },
          { id: 6, goalId: 1, kind: "budget", question: "Raise the budget?", state: "answered", answer: "no", createdAt: AT, answeredAt: AT },
        ],
        links: [{ taskId: 42, goalId: 1, taskTitle: "Write the landing page", linkedAt: AT }],
        planItems: [{ planId: 1, itemIndex: 0, goalId: 1, kind: "issue", issueNumber: 12, issueUrl: "https://github.com/acme/site/issues/12", linked: false, createdAt: AT }],
      },
    });
    const onOpenTask = vi.fn();
    const onOpenInbox = vi.fn();
    renderWithDaemon(<GoalsPage onNavigateBack={() => {}} onOpenTask={onOpenTask} onOpenInbox={onOpenInbox} />, fake.daemon);
    await flush();
    fireEvent.click(await screen.findByTestId("goal-row-1"));

    const facts = await screen.findByTestId("goal-facts");
    expect(facts).toHaveTextContent("Met,");
    expect(facts).toHaveTextContent("$2.25 spent, 3 runs");

    const decision = screen.getByTestId("goal-decision-7");
    expect(decision).toHaveTextContent("Approve the launch plan?");
    expect(screen.queryByTestId("goal-decision-6")).not.toBeInTheDocument();
    expect(screen.getByTestId("goal-decisions-answered")).toHaveTextContent('answered "no"');
    fireEvent.click(screen.getByTestId("goal-decision-open-7"));
    expect(onOpenInbox).toHaveBeenCalledWith("goal_decision:7");

    const work = screen.getByTestId("goal-work");
    fireEvent.click(within(work).getByText("Write the landing page"));
    expect(onOpenTask).toHaveBeenCalledWith(42);
    expect(within(work).getByText("#12")).toHaveAttribute("href", "https://github.com/acme/site/issues/12");
  });

  it("shows the evidence for the level from the goal's runs and drafts (#1587)", async () => {
    const fake = goalDaemon([goalOf(1, "Launch the shop", { state: "active" })], [], [], [], {
      detail: { evidence: { reviewedTasks: 4, firstPassTasks: 3, firstPassPct: 75, draftsApproved: 5, draftsRejected: 1, revertsMeasured: false } },
    });
    renderWithDaemon(<GoalsPage onNavigateBack={() => {}} />, fake.daemon);
    await flush();
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    const evidence = await screen.findByTestId("goal-autonomy-evidence");
    expect(within(evidence).getByTestId("goal-evidence-first-pass")).toHaveTextContent("75% (3 of 4 tasks accepted at the first review)");
    expect(within(evidence).getByTestId("goal-evidence-drafts")).toHaveTextContent("5 approved as drafted, 1 rejected");
    expect(within(evidence).getByTestId("goal-evidence-reverts")).toHaveTextContent("not measured yet");
  });

  it("shows how many of the goal's merged pull requests were reverted once measured (#1587)", async () => {
    const fake = goalDaemon([goalOf(1, "Launch the shop", { state: "active" })], [], [], [], {
      detail: {
        evidence: { reviewedTasks: 0, firstPassTasks: 0, firstPassPct: null, draftsApproved: 0, draftsRejected: 0, revertsMeasured: true, mergedPrs: 5, revertedPrs: 1 },
      },
    });
    renderWithDaemon(<GoalsPage onNavigateBack={() => {}} />, fake.daemon);
    await flush();
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    expect(await screen.findByTestId("goal-evidence-reverts")).toHaveTextContent("1 of 5 merged pull requests reverted");
  });

  it("says when the goal has no reviewed deliveries or answered drafts yet (#1587)", async () => {
    const fake = goalDaemon([goalOf(1, "Launch the shop", { state: "active" })], [], [], [], {
      detail: { evidence: { reviewedTasks: 0, firstPassTasks: 0, firstPassPct: null, draftsApproved: 0, draftsRejected: 0, revertsMeasured: false } },
    });
    renderWithDaemon(<GoalsPage onNavigateBack={() => {}} />, fake.daemon);
    await flush();
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    expect(await screen.findByTestId("goal-evidence-first-pass")).toHaveTextContent("no reviewed deliveries yet");
    expect(screen.getByTestId("goal-evidence-drafts")).toHaveTextContent("none answered yet");
  });

  it("says when no decision waits and nothing is linked", async () => {
    await renderPage([goalOf(1, "Launch the shop", { state: "active" })]);
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    expect(await screen.findByTestId("goal-decisions")).toHaveTextContent("No decision is waiting on you.");
    expect(screen.getByTestId("goal-work")).toHaveTextContent("Nothing is linked to this goal yet.");
  });

  it("activates, pauses and resumes a goal from its page", async () => {
    const fake = await renderPage([goalOf(1, "Launch the shop")]);
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    fireEvent.click(await screen.findByTestId("goal-action-active"));
    await waitFor(() => expect(screen.getByTestId("goal-action-paused")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("goal-action-paused"));
    await waitFor(() => expect(screen.getByTestId("goal-action-active")).toHaveTextContent("Resume"));
    expect(fake.goalCalls.filter((c) => c.method === "goal.setState").map((c) => c.params.state)).toEqual(["active", "paused"]);
  });

  it("asks before stopping and says which child goals stopped with it", async () => {
    const fake = await renderPage([goalOf(1, "Launch the shop", { state: "active" }), goalOf(2, "Write the copy", { parentId: 1 })]);
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    const children = await screen.findByTestId("goal-children");
    expect(within(children).getByTestId("goal-row-2")).toHaveTextContent("Write the copy");

    fireEvent.click(screen.getByTestId("goal-action-stopped"));
    expect(fake.goalCalls.some((c) => c.method === "goal.setState")).toBe(false);
    fireEvent.click(await screen.findByTestId("goal-stop-confirm"));

    await waitFor(() => expect(screen.getByTestId("goal-notice")).toHaveTextContent("Also stopped 1 child goal."));
    expect(screen.queryByTestId("goal-action-active")).not.toBeInTheDocument();
    expect(screen.queryByTestId("goal-add-child")).not.toBeInTheDocument();
  });

  it("shows the daemon's refusal of a write", async () => {
    const fake = await renderPage([goalOf(1, "Launch the shop")]);
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    await screen.findByTestId("goal-action-active");
    fake.refuseWith("goal.setState is for the Human, not agents");
    fireEvent.click(screen.getByTestId("goal-action-active"));
    await waitFor(() => expect(screen.getByTestId("goal-action-error")).toHaveTextContent("for the Human"));
  });

  it("changes the autonomy level, says what it allows and lists the change (#1587)", async () => {
    const fake = await renderPage([goalOf(1, "Launch the shop", { state: "active" })]);
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    const section = await screen.findByTestId("goal-autonomy");
    expect(within(section).getByTestId("goal-autonomy-L0")).toHaveAttribute("aria-pressed", "true");
    expect(within(section).getByTestId("goal-autonomy-text")).toHaveTextContent("Agents do not plan");
    expect(within(section).getByTestId("goal-autonomy-evidence")).toHaveTextContent("not measured yet");
    expect(within(section).queryByTestId("goal-autonomy-changes")).toBeNull();

    fireEvent.click(within(section).getByTestId("goal-autonomy-L1"));
    await waitFor(() => expect(screen.getByTestId("goal-autonomy-L1")).toHaveAttribute("aria-pressed", "true"));
    expect(fake.goalCalls.filter((c) => c.method === "goal.edit").map((c) => c.params)).toEqual([{ id: 1, edit: { autonomy: "L1" } }]);
    expect(screen.getByTestId("goal-autonomy-text")).toHaveTextContent("you approve each plan");
    expect(screen.getByTestId("goal-autonomy-changes")).toHaveTextContent("L0 to L1");

    // Picking the current level sends nothing.
    fireEvent.click(screen.getByTestId("goal-autonomy-L1"));
    await flush();
    expect(fake.goalCalls.filter((c) => c.method === "goal.edit")).toHaveLength(1);
  });

  it("lists the goal runner's passes with the reason a pass paused the goal (#1580)", async () => {
    const fake = goalDaemon(
      [goalOf(1, "Grow signups", { state: "paused" })],
      [
        { id: 2, goalId: 1, trigger: "tick", outcome: "stalled", reason: "No progress in 3 hourly passes in a row, so the goal is paused.", at: AT },
        { id: 1, goalId: 1, trigger: "event", outcome: "progress", next: "Apply the approved plan's items left.", at: AT },
      ],
    );
    renderWithDaemon(<GoalsPage onNavigateBack={() => {}} />, fake.daemon);
    await flush();
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    const section = await screen.findByTestId("goal-passes");
    expect(within(section).getByTestId("goal-pass-2")).toHaveTextContent("Paused: stalled");
    expect(within(section).getByTestId("goal-pass-2")).toHaveTextContent("No progress in 3 hourly passes");
    expect(within(section).getByTestId("goal-pass-1")).toHaveTextContent("after an event");
    expect(within(section).getByTestId("goal-pass-1")).toHaveTextContent("Next: Apply the approved plan");
  });

  it("lists the goal's outbound actions with refused money calls (#1583)", async () => {
    const fake = goalDaemon(
      [goalOf(1, "Grow signups", { state: "active" })],
      [],
      [
        { id: 2, goalId: 1, runId: "r2", tool: "mcp__stripe__create_payment", class: "money", target: "stripe", outcome: "refused", at: AT },
        { id: 1, goalId: 1, runId: "r1", seat: "growth", tool: "mcp__gmail__send_email", class: "send_private", target: "gmail", outcome: "asked", at: AT },
      ],
    );
    renderWithDaemon(<GoalsPage onNavigateBack={() => {}} />, fake.daemon);
    await flush();
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    const section = await screen.findByTestId("goal-outbound");
    await waitFor(() => expect(within(section).getByTestId("goal-outbound-2")).toHaveTextContent("Money, refused"));
    expect(within(section).getByTestId("goal-outbound-2")).toHaveTextContent("mcp__stripe__create_payment");
    expect(within(section).getByTestId("goal-outbound-1")).toHaveTextContent("Send privately, asked");
    expect(within(section).getByTestId("goal-outbound-1")).toHaveTextContent("By growth");
  });

  it("says when no agent of a goal has asked to act outside", async () => {
    await renderPage([goalOf(1, "Launch the shop", { state: "active" })]);
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    expect(await screen.findByTestId("goal-outbound")).toHaveTextContent("No agent of this goal has asked");
  });

  it("shows each connection grant with its class ceiling and a drafted call (#1584)", async () => {
    const fake = goalDaemon(
      [goalOf(1, "Grow signups", { state: "active", connections: ["gmail=send_private", "github"] })],
      [],
      [{ id: 3, goalId: 1, runId: "r3", tool: "mcp__github__create_issue", class: "publish", target: "github", outcome: "drafted", at: AT }],
    );
    renderWithDaemon(<GoalsPage onNavigateBack={() => {}} />, fake.daemon);
    await flush();
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    expect(await screen.findByText("gmail (up to Send privately), github (up to Read)")).toBeInTheDocument();
    const section = await screen.findByTestId("goal-outbound");
    await waitFor(() => expect(within(section).getByTestId("goal-outbound-3")).toHaveTextContent("Publish, held as a draft in the Inbox"));
  });

  it("lists the drafts a seat made and whether they wait for the Human (#1585)", async () => {
    const fake = goalDaemon(
      [goalOf(1, "Answer support", { state: "active", pack: "support" })],
      [],
      [],
      [
        { id: 2, goalId: 1, channel: "docs_page", target: "docs/faq/login.md", subject: "Logging in", body: "# Logging in", state: "waiting", createdAt: AT },
        { id: 1, goalId: 1, channel: "github_issue", target: "acme/site#42", subject: "Cannot log in", body: "Use the reset link.", state: "approved", createdAt: AT },
      ],
    );
    renderWithDaemon(<GoalsPage onNavigateBack={() => {}} />, fake.daemon);
    await flush();
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    const section = await screen.findByTestId("goal-drafts");
    await waitFor(() => expect(within(section).getByTestId("goal-draft-2")).toHaveTextContent("Docs page docs/faq/login.md, waiting for you in the Inbox"));
    expect(within(section).getByTestId("goal-draft-1")).toHaveTextContent("Reply on issue acme/site#42, approved");
    expect(within(section).getByTestId("goal-draft-1")).toHaveTextContent("Cannot log in");
  });

  it("lists the Growth seat's release notes and changelog drafts (#1586)", async () => {
    const fake = goalDaemon(
      [goalOf(1, "Ship the news", { state: "active", pack: "growth" })],
      [],
      [],
      [
        { id: 2, goalId: 1, channel: "changelog", target: "docs/changelog/2026-12-14.md", subject: "Week of Dec 14", body: "- Growth pack", state: "waiting", createdAt: AT },
        { id: 1, goalId: 1, channel: "github_release", target: "acme/site@v1.2.0", subject: "v1.2.0", body: "## v1.2.0", state: "rejected", createdAt: AT },
      ],
    );
    renderWithDaemon(<GoalsPage onNavigateBack={() => {}} />, fake.daemon);
    await flush();
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    const section = await screen.findByTestId("goal-drafts");
    await waitFor(() => expect(within(section).getByTestId("goal-draft-2")).toHaveTextContent("Weekly changelog docs/changelog/2026-12-14.md, waiting for you in the Inbox"));
    expect(within(section).getByTestId("goal-draft-1")).toHaveTextContent("Release notes acme/site@v1.2.0, rejected");
  });

  it("says when the runner has not passed over a goal yet", async () => {
    await renderPage([goalOf(1, "Launch the shop", { state: "active" })]);
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    expect(await screen.findByTestId("goal-passes")).toHaveTextContent("has not passed over this goal yet");
  });

  it("does not offer a level change on a finished goal", async () => {
    await renderPage([goalOf(1, "Old launch", { state: "met" })]);
    fireEvent.click(await screen.findByTestId("goal-row-1"));
    expect(await screen.findByTestId("goal-autonomy-L2")).toBeDisabled();
  });

  it("goes back with the header's back button", async () => {
    const back = vi.fn();
    await renderPage([], back);
    fireEvent.click(screen.getByTestId("goals-back-button"));
    expect(back).toHaveBeenCalledTimes(1);
  });
});
