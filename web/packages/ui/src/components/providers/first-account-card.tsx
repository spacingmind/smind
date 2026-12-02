import type { JSX } from "react";

import { OwnerBadge } from "@/components/plugins/owner-badge";
import { credentialProviders } from "@/components/accounts-dialog";
import { ProviderIcon } from "@/components/provider-icon";
import { PROVIDER_INSTALL_DOC_URL } from "@/components/providers/provider-status-banner";
import type { ProviderRowData } from "@/components/providers/provider-row";
import { Button } from "@/components/ui/button";
import { StatusDot } from "@/components/ui/status-dot";
import { externalLinkProps } from "@/lib/external-link";
import { useProvidersViewStore } from "@/stores/providers-view-store";
import type { ProviderInfo } from "@/lib/types";

/**
 * The empty state (issue 1080 C): no accounts yet, so one card per provider with ITS state line and ITS one primary
 * action -- Connect / Add key for account providers, the install guide for CLI providers that are not installed or
 * not signed in, a plain "Open" for CLI providers that already work.
 */
export function FirstAccountCard({
  providers,
  rows,
  settled = true,
  onSelect,
}: {
  providers: ProviderInfo[];
  rows: ProviderRowData[];
  /** The catalog has loaded, failed or timed out: an empty card then says there is nothing to connect. */
  settled?: boolean;
  onSelect: (id: string) => void;
}): JSX.Element {
  const requestConnect = useProvidersViewStore((s) => s.requestConnect);
  const connectable = new Set(credentialProviders(providers).map((p) => p.id));
  return (
    <div data-testid="first-account-card" className="grid gap-3">
      <div className="flex flex-col gap-0.5">
        <h4 className="text-ui-lg font-medium">Your providers</h4>
        <p className="text-ui-sm text-muted-foreground">
          Providers that use their own CLI login work without an account here; accounts also let sMind route the /v1 proxy across your subscriptions and keys.
        </p>
      </div>
      {rows.length === 0 ? (
        <p className="text-ui-base text-muted-foreground">{settled ? "No providers available." : "Loading providers…"}</p>
      ) : null}
      <ul className="grid gap-2">
        {rows.map((row) => {
          const { summary } = row;
          const canConnect = connectable.has(row.id);
          const needsGuide = !row.plugin && (summary.state === "not_installed" || (row.kind === "cli" && summary.state === "not_signed_in"));
          return (
            <li
              key={row.id}
              data-testid={`provider-empty-card-${row.id}`}
              className="flex flex-wrap items-center gap-3 rounded-lg border bg-card px-3 py-2.5"
            >
              <ProviderIcon provider={row.id} size={16} className="shrink-0" />
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="truncate text-ui-base text-foreground">{row.label}</span>
                <span className="flex items-center gap-1.5 text-ui-sm text-muted-foreground" data-testid={`provider-empty-state-${row.id}`}>
                  <StatusDot status={summary.tone} className="size-2" />
                  {summary.text}
                </span>
              </span>
              <OwnerBadge owner={row.plugin} />
              {canConnect && summary.state !== "ready" ? (
                <Button size="sm" data-testid={`first-account-connect-${row.id}`} onClick={() => requestConnect(row.id)}>
                  {providers.find((p) => p.id === row.id)?.credentialKind === "oauth" ? `Connect ${row.label}` : `Add ${row.label} key`}
                </Button>
              ) : needsGuide ? (
                <Button asChild size="sm" variant="outline" data-testid={`first-account-guide-${row.id}`}>
                  <a {...externalLinkProps(PROVIDER_INSTALL_DOC_URL)}>
                    {row.kind === "cli" && summary.state === "not_signed_in" ? `Sign in with the ${row.label} CLI` : "Install guide"}
                  </a>
                </Button>
              ) : (
                <Button size="sm" variant="outline" data-testid={`first-account-open-${row.id}`} onClick={() => onSelect(row.id)}>
                  Open
                </Button>
              )}
            </li>
          );
        })}
      </ul>
    </div>
  );
}
