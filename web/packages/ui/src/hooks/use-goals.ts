import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import type { Goal, GoalAutonomy, GoalDetail, GoalState, GoalSummary } from "@/lib/types";

/** What the create form sends as `goal.create {goal}`. Empty optional fields are left out. */
export interface GoalInput {
  title: string;
  pack?: string;
  criteria?: string;
  /** RFC 3339. */
  deadline?: string;
  budgetUsd?: number;
  /** Share weight among active goals, 1 to 10 (#1590). */
  weight?: number;
  autonomy?: GoalAutonomy;
}

/** The root goals and, per goal id, its summary (spend, newest measurement, open decisions). */
export interface RootGoals {
  goals: Goal[];
  summaries: Map<number, GoalSummary>;
}

/**
 * The Human's root goals with their summaries (`goal.list {roots: true, summary: true}`, #1572, #1575). Goals emit no
 * events yet, so writes invalidate. An older daemon answers without summaries; the list then shows none.
 */
export function useRootGoals() {
  const { client } = useDaemonConnection();
  return useQuery({
    queryKey: queryKeys.goalRoots(),
    enabled: client !== null,
    staleTime: Infinity,
    retry: false,
    retryOnMount: false,
    queryFn: async (): Promise<RootGoals> => {
      if (!client) throw new Error("no daemon connection");
      const answer = await client.call<{ goals: Goal[]; summaries?: GoalSummary[] }>("goal.list", { roots: true, summary: true });
      return { goals: answer?.goals ?? [], summaries: new Map((answer?.summaries ?? []).map((s) => [s.goalId, s])) };
    },
  });
}

/** One goal, its direct children, decisions, ledger, linked work, newest measurement, autonomy changes, the runner's newest passes, the outbound log, the drafts and the evidence for the autonomy level (`goal.get`). */
export function useGoalDetail(id: number | null) {
  const { client } = useDaemonConnection();
  return useQuery({
    queryKey: queryKeys.goalDetail(id ?? 0),
    enabled: client !== null && id !== null,
    staleTime: Infinity,
    retry: false,
    retryOnMount: false,
    queryFn: async (): Promise<GoalDetail> => {
      if (!client) throw new Error("no daemon connection");
      const answer = await client.call<GoalDetail>("goal.get", { id });
      return {
        goal: answer.goal,
        children: answer.children ?? [],
        autonomyChanges: answer.autonomyChanges ?? [],
        decisions: answer.decisions ?? [],
        spend: answer.spend,
        links: answer.links ?? [],
        planItems: answer.planItems ?? [],
        latestCriteria: answer.latestCriteria ?? null,
        passes: answer.passes ?? [],
        outbound: answer.outbound ?? [],
        drafts: answer.drafts ?? [],
        evidence: answer.evidence,
      };
    },
  });
}

/**
 * Goal writes (`goal.create`, `goal.setState`, `goal.edit`). Every goal write is human-only on the daemon; an agent or relay
 * session gets `forbidden`. Each success invalidates every cached goal read.
 */
export function useGoalActions() {
  const { client } = useDaemonConnection();
  const queryClient = useQueryClient();
  const invalidate = () => queryClient.invalidateQueries({ queryKey: queryKeys.goalsAll() });

  const create = useMutation({
    mutationFn: async ({ parentId, goal }: { parentId?: number; goal: GoalInput }): Promise<Goal> => {
      if (!client) throw new Error("no daemon connection");
      const answer = await client.call<{ goal: Goal }>("goal.create", parentId === undefined ? { goal } : { parentId, goal });
      return answer.goal;
    },
    onSuccess: invalidate,
  });

  const setState = useMutation({
    mutationFn: async ({ id, state }: { id: number; state: GoalState }): Promise<{ goal: Goal; stopped: Goal[] }> => {
      if (!client) throw new Error("no daemon connection");
      const answer = await client.call<{ goal: Goal; stopped?: Goal[] }>("goal.setState", { id, state });
      return { goal: answer.goal, stopped: answer.stopped ?? [] };
    },
    onSuccess: invalidate,
  });

  /** Changes the autonomy level (`goal.edit {autonomy}`, #1587); the daemon records each change. */
  const setAutonomy = useMutation({
    mutationFn: async ({ id, autonomy }: { id: number; autonomy: GoalAutonomy }): Promise<Goal> => {
      if (!client) throw new Error("no daemon connection");
      const answer = await client.call<{ goal: Goal }>("goal.edit", { id, edit: { autonomy } });
      return answer.goal;
    },
    onSuccess: invalidate,
  });

  return { create, setState, setAutonomy };
}
