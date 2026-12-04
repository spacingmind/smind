/** Wire shape of one `validation.list` entry (internal/validation View). */
export interface ValidationView {
  id: number;
  taskId: number;
  contractId: number;
  contractVersion: number;
  contractSha256?: string;
  commitSha: string;
  runId?: string;
  validatorTaskId?: number | null;
  validatorProfile?: string;
  status: string; // running | pass | fail | blocked
  verdict?: {
    v?: number;
    contractId?: number;
    contractSha256?: string;
    commitSha?: string;
    status: string;
    blockedReason?: string;
    summary?: string;
    items?: unknown[];
    findings?: unknown[];
  } | null;
  scopeViolation?: boolean;
  mergeReady: boolean;
  stale?: boolean;
  notReadyReason?: string;
  evidenceDir?: string;
  createdAt: string;
  finishedAt?: string | null;
}

export type ValidationStatus = "running" | "pass" | "fail" | "blocked";

export function validationStatusLabel(v: ValidationView | undefined): string {
  if (!v) return "No validation";
  switch (v.status) {
    case "pass":
      return "Passed";
    case "fail":
      return "Failed";
    case "blocked":
      return "Blocked";
    case "running":
      return "Running";
    default:
      return v.status;
  }
}

export function validationStatusTone(v: ValidationView | undefined): "success" | "warning" | "danger" | "neutral" {
  if (!v) return "neutral";
  switch (v.status) {
    case "pass":
      return "success";
    case "fail":
      return "danger";
    case "blocked":
      return "warning";
    default:
      return "neutral";
  }
}

export function shortSha(sha: string | undefined | null): string {
  if (!sha) return "";
  return sha.slice(0, 7);
}
