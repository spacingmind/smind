import { OwnerBadge } from "@/components/plugins/owner-badge";
import { openPluginDetail } from "@/lib/plugin-focus";
import { SettingsGroup, SettingsRow } from "@/components/settings/settings-layout";
import { Fragment, useEffect, useMemo, type JSX } from "react";
import { useQueryClient } from "@tanstack/react-query";

import type { ProviderNavItem } from "@/lib/providers-view";
import { providerConsumer } from "@/lib/providers-groups";
import { providerLabel } from "@/lib/provider-catalog";
import type { ProviderInfo } from "@/lib/types";
import { buildProviderDiagnostic } from "@/lib/provider-diagnostic";
import { providerSummary } from "@/lib/provider-list-model";
import { providerUsesCliLogin } from "@/lib/provider-rows";
import { ProviderIcon } from "@/components/provider-icon";
import { ProviderPlanUsage } from "@/components/account-usage/provider-plan-usage";
import { AccountsCard } from "@/components/providers/accounts-card";
import { ProviderStatusBanner } from "@/components/providers/provider-status-banner";
import { ProviderDefaultModel } from "@/components/providers/provider-default-model";
import { ProviderCustomInfo } from "@/components/providers/provider-custom-info";
import { ProviderRecipeInfo } from "@/components/providers/provider-recipe-info";
import { ProviderInstanceEditors } from "@/components/providers/provider-instance-editors";
import { ProviderSecrets } from "@/components/providers/provider-secrets";
import { ProviderEnvField } from "@/components/providers/provider-env";
import { ProviderModels } from "@/components/providers/provider-models";
import { ProviderDiagnostics } from "@/components/providers/provider-diagnostics";
import { TestButton } from "@/components/providers/account-actions";
import { ConnectAccountPanel } from "@/components/accounts-dialog";
import { Button } from "@/components/ui/button";
import { StatusBadge } from "@/components/ui/status-badge";
import { StatusDot } from "@/components/ui/status-dot";
import { useRunProviderTest } from "@/hooks/use-accounts";
import { useAccountRows } from "@/hooks/use-account-rows";
import { useClearProviderCooldown, activeCooldownUntil } from "@/hooks/use-clear-provider-cooldown";
import { useProviderCatalog } from "@/hooks/use-provider-catalog";
import { useProviderHealth } from "@/hooks/use-provider-health";
import { useProvidersViewStore } from "@/stores/providers-view-store";
import { queryKeys } from "@/lib/query-keys";
import type { WsClient } from "@/lib/ws-client";

const KIND_LABEL: Record<ProviderNavItem["kind"], string> = {
  oauth: "OAuth account",
  "api-key": "API key account",
  cli: "Managed by its own CLI",
  other: "Other accounts",
};

/** The detail's subtitle: how the provider authenticates, or what a providers.custom entry is. */
function kindLine(item: ProviderNavItem, info: ProviderInfo | null, providers: readonly ProviderInfo[]): string {
  if (info?.plugin) return `Plugin ACP provider${info.inactive ? " · inactive" : ""}`;
  if (info?.extends) return `Instance of ${providerLabel(info.extends, providers)} · its own config directory`;
  if (info?.custom) return "Custom ACP provider";
  return KIND_LABEL[item.kind];
}

/**
 * The pinned CLI-login card (issue 1080 AC6): for a provider whose runs use
 * the CLI's own login, the login to set up is the CLI's -- accounts here are
 * optional and only route sMind's /v1 proxy.
 */
function CliLoginCard({ id }: { id: string }): JSX.Element {
  return (
    <div
      data-testid={`provider-cli-login-card-${id}`}
      className="flex flex-col gap-1 rounded-lg border bg-card px-3 py-2.5"
    >
      <div className="flex items-center gap-2">
        <span className="text-ui-base font-medium text-foreground">Use the CLI's own login</span>
        <StatusBadge status="neutral">Default</StatusBadge>
      </div>
      <p className="text-ui-sm text-muted-foreground">
        Accounts are optional — they only route sMind's /v1 proxy; runs use the CLI's own login.
      </p>
    </div>
  );
}

export function ProviderDetail({
  item,
  client,
}: {
  item: ProviderNavItem | null;
  client: WsClient | null;
}): JSX.Element {
  const { providersOrFallback: providers } = useProviderCatalog(true);
  const { rows } = useAccountRows();
  const { runTest, isTesting } = useRunProviderTest();
  const { clear: clearCooldown } = useClearProviderCooldown();
  const queryClient = useQueryClient();
  const { health, ensure, rpcFailed } = useProviderHealth();
  // Run readiness is provider-id based; ensure() is single-flight and cached, so asking on mount is safe.
  useEffect(() => {
    if (client) ensure();
  }, [client, ensure, providers]);
  const connectProviderId = useProvidersViewStore((s) => s.connectProviderId);
  const reloginAccountId = useProvidersViewStore((s) => s.reloginAccountId);
  const clearConnect = useProvidersViewStore((s) => s.clearConnect);
  const clearRelogin = useProvidersViewStore((s) => s.clearRelogin);
  const requestRelogin = useProvidersViewStore((s) => s.requestRelogin);
  const diagnosticText = useMemo(
    () =>
      !item || item.kind === "other"
        ? null
        : buildProviderDiagnostic({
            provider: providers.find((p) => p.id === item.id) ?? null,
            label: item.label,
            navKind: item.kind,
            rows: rows.filter((r) => item.accountIds.includes(r.account.id)),
          }),
    [item, providers, rows],
  );

  if (!item) {
    return (
      <div data-testid="provider-detail" className="p-6">
        <p className="text-ui-base text-muted-foreground">Select a provider</p>
      </div>
    );
  }

  const idSet = new Set(item.accountIds);
  const itemRows = rows.filter((r) => idSet.has(r.account.id));
  const info = item.kind === "other" ? null : providers.find((p) => p.id === item.id) ?? null;
  // The connect panel never renders for the other bucket or cli items; the
  // three ways it can open are mutually exclusive (the store flags win over
  // the local + Connect toggle).
  const canConnect = item.kind !== "other" && item.kind !== "cli" && item.accountProvider !== undefined;
  const connectOpen = canConnect && connectProviderId === item.id;
  const reloginAccount = canConnect ? itemRows.find((r) => r.account.id === reloginAccountId)?.account ?? null : null;
  const proxyConsumer = item.accountProvider !== undefined && providerConsumer(item.accountProvider) === "proxy";
  // Runs on these providers use the CLI's own login, not an smind account.
  const isRecipe = info !== null && info.recipe !== undefined;
  const usesCliLogin = providerUsesCliLogin(item, info);
  // Recipe instances authenticate with a key stored in smind, not a CLI login: their key state is the secrets card's business.
  const onConnected = () => void queryClient.invalidateQueries({ queryKey: queryKeys.accountList() });
  // The cooldown line re-evaluates every render; provider.updated (published when a cooldown clears or lapses) re-reads provider.list.
  const now = new Date();
  const cooldownUntil = activeCooldownUntil(providers.find((p) => p.id === item.id), now);
  // The banner's one state sentence: the same inputs the old readiness line read.
  const summary =
    info === null
      ? null
      : providerSummary({
          id: item.id,
          label: item.label,
          kind: item.kind,
          recipe: isRecipe,
          inactive: info.inactive,
          pluginState: info.pluginState,
          extendsLabel: info.extends !== undefined ? providerLabel(info.extends, providers) : null,
          usesCliLogin,
          accountsCount: itemRows.length,
          modelsCount: info.models?.length ?? 0,
          test: health[item.id],
          rpcFailed: rpcFailed.has(item.id),
          cooldownUntil: cooldownUntil?.getTime() ?? null,
        });

  return (
    <div data-testid="provider-detail" className="flex flex-col gap-3 p-4">
      <div className="flex flex-col gap-1">
        <div className="flex items-center gap-2">
          {item.id === "other" ? null : <ProviderIcon provider={item.id} />}
          <h3 className="text-ui-lg font-medium">{item.label}</h3>
          <OwnerBadge owner={info?.plugin} />
        </div>
        <p className="text-ui-sm text-muted-foreground">
          {/* What the provider IS, not how it is doing: the banner below is the one status line (issue 1088). */}
          {kindLine(item, info, providers)}
        </p>
        {item.kind === "other" ? (
          <p className="text-ui-sm text-muted-foreground">
            These accounts' providers have no sMind consumer — no agent runner and no proxy endpoint uses them today.
          </p>
        ) : null}
        {item.accountProvider && providerConsumer(item.accountProvider) === "proxy" ? (
          <p className="text-ui-xs text-muted-foreground" data-testid={`provider-group-note-${item.id}`}>
            Accounts here route sMind's /v1 proxy; agent runs use the CLI's own login.
          </p>
        ) : null}
        {summary && !info?.plugin ? (
          <ProviderStatusBanner
            item={{ id: item.id, label: item.label, kind: item.kind, usesCliLogin }}
            summary={summary}
            actions={{
              connect: () => useProvidersViewStore.getState().requestConnect(item.id),
              retry: () => runTest(item.id),
              clearCooldown: () => void clearCooldown(item.id),
              retrying: isTesting(item.id),
            }}
          />
        ) : null}
        {info?.vendor === "zai" && info.extends !== undefined ? <ProviderPlanUsage instanceId={item.id} touch /> : null}
      </div>

      {/* The body is keyed by provider: per-provider UI state (models search,
          diagnostics open, the accounts card's action) resets when the
          selection changes; the panels have their own identity keys. */}
      <Fragment key={item.id}>
      {info?.plugin ? (
        <>
          {info.inactive ? <div role="status" className="flex flex-wrap items-center gap-2 text-ui-sm" data-testid="plugin-provider-inactive">
            <span>{info.pluginState === "global_off" ? "Plugins are off. Enable plugins before using this provider." : "Plugin disabled. Enable the plugin before using this provider."}</span>
            <Button size="xs" onClick={() => openPluginDetail(info.plugin!)}>{info.pluginState === "global_off" ? "Enable plugins" : `Enable plugin ${info.plugin}`}</Button>
          </div> : null}
          <SettingsGroup title="Plugin provider" description="Configured by the plugin manifest.">
            <SettingsRow label="Command" description={<code>{info.pluginCommand?.map((arg) => JSON.stringify(arg)).join(" ") || "Not specified"}</code>} />
            <SettingsRow label="Environment keys" description={info.pluginEnvKeys?.join(", ") || "None"} />
          </SettingsGroup>
          <ProviderSecrets info={info} hasClient={client !== null} />
        </>
      ) : <>
      {connectOpen ? (
        <ConnectAccountPanel
          key={`connect-${item.id}`}
          client={client}
          providers={providers}
          initialProviderId={item.accountProvider}
          autoStart
          onClose={clearConnect}
          onConnected={onConnected}
        />
      ) : null}
      {reloginAccount ? (
        <ConnectAccountPanel
          key={`relogin-${reloginAccount.id}`}
          client={client}
          providers={providers}
          relogin={reloginAccount}
          autoStart
          onClose={clearRelogin}
          onConnected={onConnected}
        />
      ) : null}

      {/* 2. Accounts: the CLI-login card pinned first for providers whose runs use the CLI's own login,
          then the credential flow's accounts / not-connected handling. */}
      {usesCliLogin ? <CliLoginCard id={item.id} /> : null}

      {item.kind === "cli" ? (
        <div
          className="flex items-center justify-between gap-2 rounded-lg px-2 py-1.5"
          data-testid={`provider-external-${item.id}`}
        >
          {isRecipe ? (
            <span className="flex flex-col gap-0.5">
              <span className="text-ui-base text-muted-foreground">Managed by smind</span>
              <span className="text-ui-xs text-muted-foreground">
                Authenticates with the key stored in smind, not a CLI login. Test only checks the CLI binary and health — no network call, the key is not used.
              </span>
              <span className="text-ui-xs text-muted-foreground" data-testid={`provider-config-dir-${item.id}`}>
                Config directory: private (managed by smind)
              </span>
            </span>
          ) : (
            <span className="flex flex-col gap-0.5">
              <span className="text-ui-base text-muted-foreground">Managed externally via CLI</span>
              <span className="text-ui-xs text-muted-foreground">
                {info?.extends
                  ? "Uses the CLI login kept in its own config directory — accounts added here aren't read by it."
                  : info?.custom
                    ? "The agent handles its own sign-in — accounts added here aren't read by it."
                    : "Authenticates itself via its own CLI login — accounts added here aren't read by it."}
              </span>
            </span>
          )}
          <TestButton providerId={item.id} testing={isTesting(item.id)} onTest={runTest} />
        </div>
      ) : itemRows.length === 0 ? (
        <div
          className="flex items-center justify-between gap-2 rounded-lg px-2 py-1.5"
          data-testid={`provider-not-connected-${item.id}`}
        >
          <span className="flex items-center gap-1.5 text-ui-base text-muted-foreground">
            <StatusDot status="neutral" className="size-2" />
            {proxyConsumer ? "No proxy account" : "Not connected"}
          </span>
          {/* The status banner already carries the one Sign in action for a not-signed-in provider. */}
          {summary?.state === "not_signed_in" ? null : (
            <Button
              variant="default"
              size="xs"
              data-testid={`provider-connect-${item.id}`}
              onClick={() => useProvidersViewStore.getState().requestConnect(item.id)}
            >
              {`Connect ${item.label}`}
            </Button>
          )}
        </div>
      ) : (
        <AccountsCard
          item={item}
          rows={itemRows}
          providers={providers}
          allAccounts={rows.map((r) => r.account)}
          client={client}
          usesCliLogin={usesCliLogin}
          onRelogin={(a) => requestRelogin(a.id, item.id)}
        />
      )}

      {/* 3. Settings: default model, env / custom+recipe info, instance editors, secrets. */}
      {info && !info.custom ? <ProviderDefaultModel info={info} hasClient={client !== null} /> : null}

      {info && !info.custom ? <ProviderEnvField info={info} hasClient={client !== null} /> : null}

      {info?.custom ? <ProviderCustomInfo info={info} hasClient={client !== null} /> : null}

      {info?.custom ? <ProviderRecipeInfo info={info} /> : null}

      {info?.custom ? <ProviderInstanceEditors info={info} hasClient={client !== null} /> : null}

      {info?.custom ? <ProviderSecrets info={info} hasClient={client !== null} /> : null}

      {/* 4. Models. */}
      {info ? <ProviderModels provider={info} /> : null}
      {/* 5. Troubleshooting. */}
      {diagnosticText ? (
        <ProviderDiagnostics
          text={diagnosticText}
          onRerun={() => runTest(item.id)}
          rerunPending={isTesting(item.id)}
        />
      ) : null}
      </> }
      </Fragment>
    </div>
  );
}
