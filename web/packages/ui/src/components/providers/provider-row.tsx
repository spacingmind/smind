import { OwnerBadge } from "@/components/plugins/owner-badge";
import type { JSX } from "react";

import { Icons } from "@/lib/icons";
import type { ProviderSummary } from "@/lib/provider-list-model";
import { ProviderIcon } from "@/components/provider-icon";
import { StatusBadge } from "@/components/ui/status-badge";
import { StatusDot } from "@/components/ui/status-dot";

export interface ProviderRowData {
  id: string;
  label: string;
  plugin?: string;
  kind: "oauth" | "api-key" | "cli" | "other";
  /** Recipe id, for the tag and the search. */
  recipe?: string;
  unverified?: boolean;
  /** "Instance of Claude Code" -- the provider this instance extends, resolved to a display label. */
  extendsLabel?: string | null;
  /** Precomputed via `providerSummary()`: the row reads it, never recomputes. */
  summary: ProviderSummary;
}

/** One full-width provider row on the list page: the whole row is the button that drills into the detail. */
export function ProviderRow({ item, onSelect }: { item: ProviderRowData; onSelect: (id: string) => void }): JSX.Element {
  const { id, label, summary } = item;
  return (
    <div
      role="button"
      tabIndex={0}
      onKeyDown={(event) => { if (event.target === event.currentTarget && (event.key === "Enter" || event.key === " ")) { event.preventDefault(); onSelect(id); } }}
      data-testid={`provider-list-row-${id}`}
      onClick={() => onSelect(id)}
      className="flex w-full items-center gap-3 px-4 py-3 text-left outline-none hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring/50"
    >
      <ProviderIcon provider={id} size={16} className="shrink-0" />
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="flex min-w-0 flex-wrap items-center gap-1.5">
          <span className="min-w-0 truncate text-ui-base text-foreground">{label}</span>
          <OwnerBadge owner={item.plugin} />
          {item.recipe ? (
            <StatusBadge status="neutral" data-testid={`provider-tag-recipe-${id}`}>
              recipe
            </StatusBadge>
          ) : null}
          {item.unverified ? (
            <StatusBadge status="warning" data-testid={`provider-tag-unverified-${id}`}>
              unverified
            </StatusBadge>
          ) : null}
          {item.extendsLabel ? (
            <StatusBadge status="neutral" data-testid={`provider-tag-instance-${id}`}>
              Instance of {item.extendsLabel}
            </StatusBadge>
          ) : null}
        </span>
        <span className="truncate text-ui-sm text-muted-foreground" data-testid={`provider-summary-${id}`}>
          {summary.text}
        </span>
      </span>
      <span className="flex shrink-0 items-center gap-1.5 text-ui-sm text-muted-foreground">
        {summary.status}
        <StatusDot status={summary.tone} />
        <Icons.chevronRight className="size-4 text-foreground-muted" />
      </span>
    </div>
  );
}
