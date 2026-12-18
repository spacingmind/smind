import { act } from "react";
import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { WorkflowsSection } from "@/components/automations/workflows-section";
import { AutomationDaemon } from "@/test/automation-fixtures";
import { renderWithDaemon } from "@/test/render-with-daemon";
import { RpcError } from "@/lib/ws-client";
import { workflowStepIds, workflowStepLabel, type WorkflowRun, type WorkflowStepAttempt, type WorkflowView } from "@/lib/workflow-types";

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 8; i++) await Promise.resolve();
  });
}

async function click(el: HTMLElement): Promise<void> {
  fireEvent.click(el);
  await flush();
}

const DEFINITION = JSON.stringify({ name: "review", steps: [{ id: "write" }, { id: "check" }] });

function wf(over: Partial<WorkflowView> = {}): WorkflowView {
  return { id: 3, workspaceId: 7, name: "review", definition: DEFINITION, steps: 2, createdAt: "2026-12-01T00:00:00Z", updatedAt: "2026-12-01T00:00:00Z", ...over };
}

function run(over: Partial<WorkflowRun> = {}): WorkflowRun {
  return {
    id: 11,
    workflowId: 3,
    workspaceId: 7,
    name: "review",
    definition: DEFINITION,
    input: "",
    status: "running",
    currentStep: 1,
    taskId: 40,
    origin: "human",
    startedAt: new Date(Date.now() - 60_000).toISOString(),
    ...over,
  };
}

function attempt(over: Partial<WorkflowStepAttempt> = {}): WorkflowStepAttempt {
  return { id: 101, runId: 11, stepIndex: 0, stepId: "write", attempt: 1, status: "done", chatId: 90, agentRunId: "r1", summary: "Built it", startedAt: "2026-12-18T00:00:00Z", ...over };
}

/** The automation fake plus the `workflow.*` RPCs, recorded in `calls`. */
class WorkflowDaemon extends AutomationDaemon {
  workflows: WorkflowView[] = [wf()];
  wfRuns: WorkflowRun[] = [];
  steps: WorkflowStepAttempt[] = [];
  refuseWorkflow: RpcError | null = null;

  constructor() {
    super();
    const client = this.client as unknown as { call: (m: string, p?: unknown) => Promise<unknown> };
    const inner = client.call;
    client.call = async (method, params) => {
      if (!method.startsWith("workflow.")) return inner.call(this.client, method, params);
      this.calls.push({ method, params });
      const p = (params ?? {}) as Record<string, unknown>;
      const view = (id: number) => ({ run: this.wfRuns.find((r) => r.id === id), steps: this.steps.filter((s) => s.runId === id) });
      switch (method) {
        case "workflow.runs":
          return { runs: this.wfRuns };
        case "workflow.list":
          return { workflows: this.workflows.filter((w) => w.workspaceId === p.workspaceId) };
        case "workflow.run":
          return view(p.id as number);
      }
      if (this.refuseWorkflow) throw this.refuseWorkflow;
      switch (method) {
        case "workflow.start": {
          const started = run({ id: 12, currentStep: 0, input: String(p.input ?? "") });
          this.wfRuns = [started, ...this.wfRuns];
          return view(12);
        }
        case "workflow.retry":
          this.wfRuns = this.wfRuns.map((r) => (r.id === p.id ? { ...r, status: "running" } : r));
          return view(p.id as number);
        case "workflow.stop":
          this.wfRuns = this.wfRuns.map((r) => (r.id === p.id ? { ...r, status: "stopped" } : r));
          return view(p.id as number);
        default:
          return {};
      }
    };
  }
}

const callsOf = (d: WorkflowDaemon, method: string) => d.calls.filter((c) => c.method === method);

async function renderSection(d: WorkflowDaemon) {
  const view = renderWithDaemon(<WorkflowsSection />, d);
  await flush();
  await flush();
  return view;
}

describe("workflowStepLabel", () => {
  it("names the current step out of the snapshot's steps", () => {
    expect(workflowStepIds(DEFINITION)).toEqual(["write", "check"]);
    expect(workflowStepLabel({ definition: DEFINITION, currentStep: 1 })).toBe("Step 2 of 2 (check)");
    expect(workflowStepLabel({ definition: "not json", currentStep: 0 })).toBe("");
  });
});

describe("WorkflowsSection", () => {
  it("lists the first workspace's workflows and an empty run list", async () => {
    const d = new WorkflowDaemon();
    await renderSection(d);
    expect(screen.getByTestId("workflow-row-3")).toHaveTextContent("review");
    expect(screen.getByTestId("workflow-row-3")).toHaveTextContent("2 steps");
    expect(callsOf(d, "workflow.list")[0]?.params).toEqual({ workspaceId: 7 });
    expect(screen.getByTestId("workflow-runs-empty")).toBeInTheDocument();
  });

  it("Start sends the input and opens the new run", async () => {
    const d = new WorkflowDaemon();
    await renderSection(d);
    fireEvent.change(screen.getByTestId("workflow-input-3"), { target: { value: "fix the login page" } });
    await click(screen.getByTestId("workflow-start-3"));
    await flush();
    expect(callsOf(d, "workflow.start")[0]?.params).toEqual({ id: 3, input: "fix the login page" });
    expect(screen.getByTestId("workflows-notice")).toHaveTextContent("Started review as run #12.");
    expect(await screen.findByTestId("workflow-run-12")).toBeInTheDocument();
    expect(screen.getByTestId("workflow-run-toggle-12")).toHaveAttribute("aria-expanded", "true");
  });

  it("a run shows its status, current step and task, and its steps on demand", async () => {
    const d = new WorkflowDaemon();
    d.wfRuns = [run()];
    d.steps = [attempt(), attempt({ id: 102, stepIndex: 1, stepId: "check", status: "running", chatId: 91, summary: "" })];
    await renderSection(d);
    expect(screen.getByTestId("workflow-run-status-11")).toHaveAttribute("data-state", "running");
    expect(screen.getByTestId("workflow-run-step-11")).toHaveTextContent("Step 2 of 2 (check)");
    expect(screen.getByTestId("workflow-run-task-11")).toHaveAttribute("href", "#/workspace/7/task/40/files");
    expect(screen.getByTestId("workflow-run-stop-11")).toBeInTheDocument();
    expect(screen.queryByTestId("workflow-run-retry-11")).toBeNull();

    await click(screen.getByTestId("workflow-run-toggle-11"));
    await flush();
    const steps = screen.getByTestId("workflow-run-steps-11");
    expect(within(steps).getAllByRole("listitem")).toHaveLength(2);
    expect(screen.getByTestId("workflow-step-101")).toHaveTextContent("Built it");
    expect(screen.getByTestId("workflow-step-status-102")).toHaveAttribute("data-state", "running");
    expect(screen.getByTestId("workflow-step-chat-102").getAttribute("href")).toContain("/task/40");
  });

  it("Retry takes a failed run again; Stop asks first", async () => {
    const d = new WorkflowDaemon();
    d.wfRuns = [run({ id: 11, status: "failed", error: "step check failed" }), run({ id: 13, status: "running" })];
    await renderSection(d);
    expect(screen.getByTestId("workflow-run-reason-11")).toHaveTextContent("step check failed");
    await click(screen.getByTestId("workflow-run-retry-11"));
    await flush();
    expect(callsOf(d, "workflow.retry")[0]?.params).toEqual({ id: 11 });

    await click(screen.getByTestId("workflow-run-stop-13"));
    expect(callsOf(d, "workflow.stop")).toHaveLength(0);
    const dialog = await screen.findByTestId("workflow-stop-dialog");
    await click(within(dialog).getByTestId("workflow-stop-dialog-confirm"));
    await flush();
    expect(callsOf(d, "workflow.stop")[0]?.params).toMatchObject({ id: 13 });
  });

  it("a refusal shows as the row's error", async () => {
    const d = new WorkflowDaemon();
    d.refuseWorkflow = new RpcError("workflow.start: only the Human can start a workflow", "forbidden");
    await renderSection(d);
    await click(screen.getByTestId("workflow-start-3"));
    expect(screen.getByTestId("workflow-error-3")).toHaveTextContent("only the Human can start a workflow");
  });
});
