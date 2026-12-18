import { useQuery, useQueryClient } from "@tanstack/react-query";

import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import { WORKFLOW_RUNS_LIMIT, type WorkflowRun, type WorkflowRunView, type WorkflowView } from "@/lib/workflow-types";

/** The daemon looks at running runs every 10 seconds, so the page reads them no faster while one runs. */
export const WORKFLOW_POLL_MS = 10_000;

/**
 * The newest workflow runs across workspaces (`workflow.runs`, #1294), newest first. Workflows emit no events yet,
 * so the list re-reads every 10 seconds while a run is running, and the actions below invalidate it.
 */
export function useWorkflowRuns() {
  const { client } = useDaemonConnection();
  return useQuery({
    queryKey: queryKeys.workflowRuns(),
    enabled: client !== null,
    staleTime: Infinity,
    retry: false,
    retryOnMount: false,
    refetchInterval: (q) => (q.state.data?.some((r) => r.status === "running") ? WORKFLOW_POLL_MS : false),
    queryFn: async (): Promise<WorkflowRun[]> => {
      if (!client) throw new Error("no daemon connection");
      return (await client.call<{ runs: WorkflowRun[] }>("workflow.runs", { limit: WORKFLOW_RUNS_LIMIT }))?.runs ?? [];
    },
  });
}

/** One run with every step attempt (`workflow.run`), read while its row is open; re-read like the list while it runs. */
export function useWorkflowRun(id: number, enabled: boolean) {
  const { client } = useDaemonConnection();
  return useQuery({
    queryKey: queryKeys.workflowRun(id),
    enabled: client !== null && enabled,
    staleTime: Infinity,
    retry: false,
    retryOnMount: false,
    refetchInterval: (q) => (q.state.data?.run.status === "running" ? WORKFLOW_POLL_MS : false),
    queryFn: async (): Promise<WorkflowRunView> => {
      if (!client) throw new Error("no daemon connection");
      const answer = await client.call<WorkflowRunView>("workflow.run", { id });
      return { run: answer.run, steps: answer.steps ?? [] };
    },
  });
}

/** One workspace's saved workflows (`workflow.list`), read once a workspace is chosen. */
export function useWorkflowList(workspaceId: number | null) {
  const { client } = useDaemonConnection();
  return useQuery({
    queryKey: queryKeys.workflowList(workspaceId ?? 0),
    enabled: client !== null && workspaceId !== null,
    staleTime: Infinity,
    retry: false,
    retryOnMount: false,
    queryFn: async (): Promise<WorkflowView[]> => {
      if (!client) throw new Error("no daemon connection");
      return (await client.call<{ workflows: WorkflowView[] }>("workflow.list", { workspaceId }))?.workflows ?? [];
    },
  });
}

/** start / retry / stop. Each resolves with the run's view, writes it into the run's cache and re-reads the list. */
export function useWorkflowActions() {
  const { client } = useDaemonConnection();
  const queryClient = useQueryClient();
  const runCall = async (method: string, params: unknown): Promise<WorkflowRunView> => {
    if (!client) throw new Error("no daemon connection");
    try {
      const answer = await client.call<WorkflowRunView>(method, params);
      const view = { run: answer.run, steps: answer.steps ?? [] };
      queryClient.setQueryData(queryKeys.workflowRun(view.run.id), view);
      return view;
    } finally {
      void queryClient.invalidateQueries({ queryKey: queryKeys.workflowRuns() });
    }
  };
  return {
    start: (id: number, input: string) => runCall("workflow.start", { id, input }),
    retry: (id: number) => runCall("workflow.retry", { id }),
    stop: (id: number) => runCall("workflow.stop", { id, reason: "stopped from the Automations page" }),
  };
}
