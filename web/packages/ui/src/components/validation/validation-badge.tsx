import { useValidations } from "@/hooks/use-validations";
import type { ValidationView } from "@/lib/validation-types";
import { validationStatusLabel, validationStatusTone } from "@/lib/validation-types";

export interface ValidationBadgeProps {
  validation?: ValidationView | null;
  validations?: ValidationView[] | null;
  taskId?: number | null;
  headSha?: string | null;
  prHeadSha?: string | null;
  branchHead?: string | null;
  currentHead?: string | null;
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

export function ValidationBadge(props: ValidationBadgeProps) {
  if (props.validation || (props.validations && props.validations.length) || !props.taskId) {
    return <ValidationBadgeView {...props} />;
  }
  return <ValidationBadgeFetch {...props} />;
}

function ValidationBadgeFetch(props: ValidationBadgeProps) {
  const { data } = useValidations(props.taskId ?? null);
  return <ValidationBadgeView {...props} validations={data ?? []} />;
}

function ValidationBadgeView(props: ValidationBadgeProps) {
  const validation =
    props.validation ??
    (props.validations && props.validations.length ? props.validations[0] : null) ??
    null;

  const tone = validationStatusTone(validation ?? undefined);
  const label = validationStatusLabel(validation ?? undefined);
  const rawStatus = validation?.status ?? "none";
  const head = props.headSha ?? props.prHeadSha ?? props.branchHead ?? props.currentHead ?? null;
  const differs =
    !!validation?.commitSha &&
    !!head &&
    validation.commitSha.slice(0, 7) !== String(head).slice(0, 7) &&
    validation.commitSha !== String(head);

  return (
    <span
      data-testid="validation-badge"
      className={`inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-ui-xs ${toneClass(tone)} ${props.className ?? ""}`}
    >
      <span data-testid="validation-badge-status">{rawStatus}</span>
      <span>{label}</span>
      {validation?.mergeReady && <span data-testid="validation-badge-merge-ready">ready</span>}
      {differs && <span data-testid="validation-badge-stale">stale</span>}
    </span>
  );
}

export default ValidationBadge;
