import { cn } from "@/lib/utils";

/**
 * A check mark that draws itself once (CSS in index.css, ADR-0064). Colour is
 * currentColor: callers pass a text-success class. Purely presentational.
 */
export function DoneCheck({ className }: { className?: string }) {
  return (
    <svg
      data-slot="done-check"
      viewBox="0 0 24 24"
      aria-hidden="true"
      focusable="false"
      className={cn("size-4 shrink-0", className)}
    >
      <path
        d="M5 12.5 L10 17.5 L19 7"
        fill="none"
        stroke="currentColor"
        strokeWidth={2.25}
        strokeLinecap="round"
        strokeLinejoin="round"
        pathLength={1}
      />
    </svg>
  );
}
