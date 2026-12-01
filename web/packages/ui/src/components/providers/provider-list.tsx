import type { JSX } from "react";

import { PROVIDER_SEARCH_THRESHOLD, buildProviderGroups, matchesProviderQuery } from "@/lib/provider-list-model";
import { ProviderRow, type ProviderRowData } from "@/components/providers/provider-row";
import { SettingsEmptyCard, SettingsList } from "@/components/settings/settings-layout";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

/** The Settings → Providers list page's body: a grouped, searchable list of full-width provider rows. */
export function ProviderList({ rows, query, onQueryChange, onSelect }: {
  rows: ProviderRowData[];
  query: string;
  onQueryChange: (q: string) => void;
  onSelect: (id: string) => void;
}): JSX.Element {
  const visible = rows.filter((row) => matchesProviderQuery({ id: row.id, label: row.label, recipe: row.recipe }, query));
  const groups = buildProviderGroups(visible, (row) => row.summary.group);
  const noMatch = rows.length > 0 && visible.length === 0;
  return (
    <nav aria-label="Providers" data-testid="provider-list" className="flex flex-col gap-3">
      {rows.length > PROVIDER_SEARCH_THRESHOLD ? (
        <div className="flex h-8 max-w-56 items-center">
          <Input
            aria-label="Search providers"
            placeholder="Search providers"
            data-testid="providers-search"
            value={query}
            onChange={(e) => onQueryChange(e.target.value)}
            className="w-full"
          />
        </div>
      ) : null}
      {noMatch ? (
        <SettingsEmptyCard
          title="No providers match."
          actions={
            <Button variant="outline" size="sm" data-testid="providers-search-clear" onClick={() => onQueryChange("")}>
              Clear
            </Button>
          }
        />
      ) : (
        groups.map((group) => (
          <section key={group.id} className="flex flex-col gap-1.5">
            <h3 data-testid={`provider-group-${group.id}`} className="px-1 text-ui-sm font-medium text-foreground-muted">
              {group.label} ({group.count})
            </h3>
            <SettingsList>
              {group.items.map((item) => (
                <li key={item.id}>
                  <ProviderRow item={item} onSelect={onSelect} />
                </li>
              ))}
            </SettingsList>
          </section>
        ))
      )}
    </nav>
  );
}
