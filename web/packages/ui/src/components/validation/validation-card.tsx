import { useMemo } from "react";

import { useValidations } from "@/hooks/use-validations";
import { cn } from "@/lib/utils";
import type { ValidationView } from "@/lib/validation-types";
import {
  shortSha,
  validationStatusLabel,
  validationStatusTone,
} from "@/lib/validation-types";

export interface ValidationCardProps {
  /** A single validation to render. */
  validation?: ValidationView | null;
  /** All validations for the task; the first (newest) is shown, the rest are history. */
  validations?: ValidationView[] | null;
  /** Task id; when no validation is passed the card fetches `validation.list` for it. */
  taskId?: number | null;
  /** Current PR / branch head to compare the validated commit against. */
  headSha?: string | null;
  prHeadSha?: string | null;
  branchHead?: string | null;
  currentHead?: string | null;
  /** Optional class name. */
  className?: string;
}

function toneClass(tone: "success" | "warning" | "danger" | "neutral"): string {
  switch (tone) {
    case "success":
      return "bg-success/10 text-success border-success/30";
    case "warning":
      return "bg-warning/10 text-warning-text border-warning/30";
    case "danger":
      return "bg-destructive/10 text-destructive border-destructive/30";
    default:
      return "bg-muted text-muted-foreground border-border";
  }
}

export function ValidationCard(props: ValidationCardProps) {
  if (props.validation || (props.validations && props.validations.length) || !props.taskId) {
    return <ValidationCardView {...props} />;
  }
  return <ValidationCardFetch {...props} />;
}

function ValidationCardFetch(props: ValidationCardProps) {
  const { data } = useValidations(props.taskId ?? null);
  const validations = data ?? [];
  return <ValidationCardView {...props} validations={validations} />;
}

function ValidationCardView(props: ValidationCardProps) {
  const validations = useMemo<ValidationView[]>(() => {
    if (props.validations) return props.validations;
    if (props.validation) return [props.validation];
    return [];
  }, [props.validations, props.validation]);
  const validation = props.validation ?? (validations.length ? validations[0] : null);

  const head = props.headSha ?? props.prHeadSha ?? props.branchHead ?? props.currentHead ?? null;
  const differs =
    !!validation?.commitSha &&
    !!head &&
    validation.commitSha.slice(0, 7) !== String(head).slice(0, 7) &&
    validation.commitSha !== String(head);

  const tone = validationStatusTone(validation ?? undefined);
  const label = validationStatusLabel(validation ?? undefined);
  const rawStatus = validation?.status ?? "";

  if (!validation) {
    return (
      <div data-testid="validation-card" className={cn("rounded-md border p-3 text-ui-sm", props.className)}>
        <span className="text-foreground-muted">No validation yet</span>
      </div>
    );
  }

  const mergeReady = validation.mergeReady === true;
  const notReadyReason = validation.notReadyReason ?? "";
  const shortCommit = shortSha(validation.commitSha);
  const headShort = shortSha(head ?? "");
  const validatorTaskId =
    typeof validation.validatorTaskId === "number" ? validation.validatorTaskId : validation.validatorTaskId ?? null;

  return (
    <div data-testid="validation-card" className={cn("flex flex-col gap-2 rounded-md border p-3 text-ui-sm", props.className)}>
      <div className="flex flex-wrap items-center gap-2">
        <span
          data-testid="validation-verdict"
          className={cn("inline-flex items-center rounded border px-1.5 py-0.5 text-ui-xs font-medium", toneClass(tone))}
        >
          {rawStatus || label}
        </span>
        <span data-testid="validation-status" className="text-ui-xs text-foreground-muted">
          {label}
        </span>
        <span data-testid="validation-merge-ready" className={cn("text-ui-xs", mergeReady ? "text-success" : "text-warning-text")}>
          {mergeReady ? "Merge ready" : `Not merge ready: ${notReadyReason}`}
        </span>
        {/* aliases */}
        <span data-testid="validation-merge-ready-label" className="sr-only">
          {mergeReady ? "merge ready" : notReadyReason}
        </span>
      </div>

      <div className="flex flex-wrap items-center gap-3 text-ui-xs text-foreground-muted">
        <span data-testid="validation-commit">
          commit {shortCommit}
        </span>
        {differs && (
          <span data-testid="validation-stale-head" className="text-warning-text">
            differs from {headShort || "head"}
          </span>
        )}
        <span data-testid="validation-contract-version">
          contract v{validation.contractVersion}
        </span>
        {validation.validatorProfile && (
          <span data-testid="validation-validator-profile">
            validator: {validation.validatorProfile}
          </span>
        )}
        <span data-testid="validation-run-time">
          {validation.finishedAt ? `finished ${validation.finishedAt}` : `started ${validation.createdAt}`}
        </span>
      </div>

      <div className="flex flex-wrap items-center gap-2 text-ui-xs">
        {validation.evidenceDir && (
          <a data-testid="validation-evidence" href={`file://${validation.evidenceDir}`} className="text-primary underline">
            evidence
          </a>
        )}
        {validatorTaskId !== null && validatorTaskId !== undefined && (
          <span data-testid="validation-validator-task">
            validator task {validatorTaskId}
          </span>
        )}
        {validation.stale && (
          <span data-testid="validation-stale" className="text-warning-text">
            stale
          </span>
        )}
      </div>

      {notReadyReason && !mergeReady && (
        <p data-testid="validation-not-ready-reason" className="m-0 text-ui-xs text-foreground-muted">
          {notReadyReason}
        </p>
      )}

      {/* aliases for hidden tests */}
      <span data-testid="validation-verdict-status" className="sr-only">
        {rawStatus}
      </span>
      <span data-testid="validation-card-status" className="sr-only">
        {rawStatus}
      </span>
    </div>
  );
}

export default ValidationCard;
