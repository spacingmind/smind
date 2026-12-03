import type { RunStatusValue, TaskGit } from "@/lib/types";

/** Attention reasons that should override the run-state label in the hover card. */
type HoverAttentionReason = "error" | "finished" | "permission" | null | undefined;

/**
 * The status word for a task's hover card. The task's lifecycle column
 * (`Task.Status`) stays "created" after runs finish, so the label is derived
 * from the same signals the row uses: the latest run state, the rate-limit
 * flag, and git/PR state. Priority: waiting for approval/answer > running >
 * failed/rate limited > merged > PR state > done/stopped > the lifecycle value.
 */
export function describeTaskStatus({
  runState,
  limited,
  git,
  lifecycle,
  attentionReason,
}: {
  runState: RunStatusValue | undefined;
  limited?: boolean;
  git?: TaskGit;
  lifecycle: string;
  /** Primary attention reason (permission/error/finished). Permission means waiting for human input. */
  attentionReason?: HoverAttentionReason;
}): string {
  if (runState === "running" && attentionReason === "permission") return "Waiting for approval";
  if (runState === "running") return "Running";
  if (runState === "error") return limited ? "Rate limited" : "Failed";
  if (git?.merged?.state === "merged" || git?.pr?.state === "merged") return "Merged";
  const pr = git?.pr;
  if (pr?.state === "open") return pr.draft ? `Draft PR #${pr.number}` : `PR #${pr.number} open`;
  if (pr?.state === "closed") return `PR #${pr.number} closed`;
  if (runState === "done") return "Done";
  if (runState === "stopped") return "Stopped";
  return lifecycle;
}
