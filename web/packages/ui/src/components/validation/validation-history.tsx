import { useState } from "react";

import { ValidationCard } from "@/components/validation/validation-card";
import type { ValidationView } from "@/lib/validation-types";

export interface ValidationHistoryProps {
  validations?: ValidationView[] | null;
  taskId?: number | null;
  headSha?: string | null;
  prHeadSha?: string | null;
  branchHead?: string | null;
  className?: string;
}

export function ValidationHistory(props: ValidationHistoryProps) {
  const [open, setOpen] = useState(false);
  const list = (props.validations ?? []).slice().sort((a, b) => (a.id < b.id ? 1 : -1));
  const older = list.slice(1);

  if (older.length === 0) return null;

  return (
    <div data-testid="validation-history" className={props.className}>
      <button
        type="button"
        data-testid="validation-history-toggle"
        className="text-ui-xs text-foreground-muted underline"
        onClick={() => setOpen((v) => !v)}
      >
        {open ? "Hide" : "Show"} earlier validations ({older.length})
      </button>
      {open && (
        <div data-testid="validation-history-list" className="mt-2 flex flex-col gap-2">
          {older.map((v) => (
            <ValidationCard
              key={v.id}
              validation={v}
              headSha={props.headSha ?? props.prHeadSha ?? props.branchHead ?? null}
            />
          ))}
        </div>
      )}
    </div>
  );
}

export default ValidationHistory;
