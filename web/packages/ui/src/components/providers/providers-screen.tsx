import { useEffect, useMemo, useRef, type JSX } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { buildProviderNav, type ProviderNavItem } from "@/lib/providers-view";
import { buildProviderRows } from "@/lib/provider-rows";
import { queryKeys } from "@/lib/query-keys";
import type { WsClient } from "@/lib/ws-client";
import { useAccountRows } from "@/hooks/use-account-rows";
import { useIsMobile } from "@/hooks/use-mobile";
import { useProviderCatalog } from "@/hooks/use-provider-catalog";
import { useProviderHealth } from "@/hooks/use-provider-health";
import { setSettingsBackGuard } from "@/lib/settings-back-guard";
import { Icons } from "@/lib/icons";
import { useProvidersViewStore } from "@/stores/providers-view-store";
import { LoadingRows } from "@/components/ui/loading-rows";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { FirstAccountCard } from "@/components/providers/first-account-card";
import { createLazyPanel } from "@/lib/lazy-panel";
import type { ProviderDetail as ProviderDetailType } from "@/components/providers/provider-detail";
import { ProviderList } from "@/components/providers/provider-list";

// The detail page (editors, secrets, models, usage) is only needed once a row is opened: its own chunk keeps it out of the initial bundle.
export const { Panel: ProviderDetail, preload: preloadProviderDetail } = createLazyPanel<Parameters<typeof ProviderDetailType>[0]>(
  () => import("@/components/providers/provider-detail").then((m) => m.ProviderDetail),
  <LoadingRows />,
);

/**
 * Settings -> Providers (issue 1080): a drill-down at every width. The list page shows full-width rows; picking one
 * opens its detail with a breadcrumb and a back control, and focus returns to the row on back.
 */
export function ProvidersScreen({ client }: { client: WsClient | null }): JSX.Element {
  const { providersOrFallback: providers, settled, error: catalogError } = useProviderCatalog(true);
  const narrow = useIsMobile();
  // Leaving Settings Providers leaves no stale selection/connect flags behind.
  useEffect(() => () => useProvidersViewStore.getState().reset(), []);
  const { rows, loaded, error } = useAccountRows();
  const { health, ensure, rpcFailed } = useProviderHealth();
  const queryClient = useQueryClient();
  const view = useProvidersViewStore((s) => s.view);
  const selectedProviderId = useProvidersViewStore((s) => s.selectedProviderId);
  const providerQuery = useProvidersViewStore((s) => s.providerQuery);
  const select = useProvidersViewStore((s) => s.select);
  const back = useProvidersViewStore((s) => s.back);
  const setProviderQuery = useProvidersViewStore((s) => s.setProviderQuery);

  useEffect(() => {
    if (client) ensure();
  }, [client, ensure, providers]);

  const items = useMemo<ProviderNavItem[]>(
    () =>
      buildProviderNav({
        providers,
        accounts: rows.map((r) => r.account),
        toneOf: (id) => rows.find((r) => r.account.id === id)?.badge.tone,
      }),
    [providers, rows],
  );
  const providerRows = useMemo(
    () => buildProviderRows({ items, providers, health, rpcFailed }),
    [items, providers, health, rpcFailed],
  );
  const selected = items.find((item) => item.id === selectedProviderId) ?? null;

  // Back moves focus to the row that opened the detail; opening moves it to the detail.
  const screenRef = useRef<HTMLDivElement>(null);
  const detailRef = useRef<HTMLDivElement>(null);
  const previousView = useRef(view);
  const selectedId = selected?.id ?? null;
  useEffect(() => {
    const previous = previousView.current;
    previousView.current = view;
    if (view === "detail" && previous !== "detail") detailRef.current?.focus();
    if (view === "list" && previous === "detail" && selectedId !== null) {
      Array.from(screenRef.current?.querySelectorAll<HTMLElement>("[data-testid]") ?? [])
        .find((element) => element.dataset.testid === `provider-list-row-${selectedId}`)?.focus();
    }
  }, [view, selectedId]);

  // The Settings header's back pops the provider detail first (one back control for the whole screen).
  useEffect(
    () =>
      setSettingsBackGuard(() => {
        const state = useProvidersViewStore.getState();
        if (state.view !== "detail") return false;
        state.back();
        return true;
      }),
    [],
  );

  // A selected provider that disappeared (an instance removed, provider.updated) must not strand the view in "detail".
  const stale = loaded && view === "detail" && selected === null;
  useEffect(() => {
    if (stale) back();
  }, [stale, back]);

  const failure = loaded ? null : (error ?? null);
  if (!loaded && !failure) return <LoadingRows />;

  const retry = (): void => {
    void queryClient.invalidateQueries({ queryKey: queryKeys.accountList() });
    void queryClient.invalidateQueries({ queryKey: queryKeys.providerList() });
  };
  const loadError = failure ?? (settled && catalogError ? catalogError : null);

  if (view === "detail" && selected) {
    return (
      <div ref={screenRef} data-testid="providers-screen" data-layout="drilldown" className="flex flex-col gap-3">
        {/* One back control (issue 1088): wide keeps the breadcrumb, narrow keeps
            the Settings header's back (the back guard pops the detail first). */}
        {narrow ? null : (
          <nav aria-label="Breadcrumb" className="flex items-center gap-1.5 text-ui-sm text-muted-foreground">
            <Button variant="ghost" size="xs" data-testid="provider-detail-back" onClick={back}>
              <Icons.back aria-hidden className="size-3.5" />
              Providers
            </Button>
            <Icons.chevronRight aria-hidden className="size-3" />
            <span aria-current="page" className="truncate text-foreground">
              {selected.label}
            </span>
          </nav>
        )}
        <div ref={detailRef} tabIndex={-1} className="min-w-0 rounded-xl border bg-card outline-none">
          <ProviderDetail item={selected} client={client} />
        </div>
      </div>
    );
  }

  // The empty state: no accounts at all and no explicit connect in progress.
  const empty = rows.length === 0 && failure === null;
  return (
    <div ref={screenRef} data-testid="providers-screen" data-layout="list" className="flex flex-col gap-3">
      {loadError ? (
        <Alert variant="error" description={loadError.message} testId="providers-load-error">
          <Button variant="outline" size="sm" data-testid="providers-retry" onClick={retry}>
            Retry
          </Button>
        </Alert>
      ) : null}
      {empty ? (
        <FirstAccountCard providers={providers} rows={providerRows} settled={settled} onSelect={select} />
      ) : (
        <ProviderList rows={providerRows} query={providerQuery} onQueryChange={setProviderQuery} onSelect={select} />
      )}
    </div>
  );
}
