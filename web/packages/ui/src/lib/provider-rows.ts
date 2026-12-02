import { providerLabel } from "@/lib/provider-catalog";
import { providerConsumer } from "@/lib/providers-groups";
import { providerSummary } from "@/lib/provider-list-model";
import type { ProviderNavItem } from "@/lib/providers-view";
import type { ProviderRowData } from "@/components/providers/provider-row";
import { activeCooldownUntil } from "@/hooks/use-clear-provider-cooldown";
import type { ProviderHealth } from "@/lib/model-browser";
import type { ProviderInfo } from "@/lib/types";

/** Runs on this provider use the CLI's own login, not an smind account (the same rule the detail page applies). */
export function providerUsesCliLogin(item: ProviderNavItem, info: ProviderInfo | null): boolean {
  if (info === null) return false;
  const proxyConsumer = item.accountProvider !== undefined && providerConsumer(item.accountProvider) === "proxy";
  const isRecipe = info.recipe !== undefined;
  return !isRecipe && (info.kind === "cli" || info.extends !== undefined || proxyConsumer);
}

/** One list row per provider: the nav item plus the cached health answer folded through the shared precedence chain. */
export function buildProviderRows(input: {
  items: ProviderNavItem[];
  providers: ProviderInfo[];
  health: Record<string, ProviderHealth | undefined>;
  rpcFailed: ReadonlySet<string>;
  now?: Date;
}): ProviderRowData[] {
  const now = input.now ?? new Date();
  return input.items.flatMap<ProviderRowData>((item) => {
    if (item.id === "other") {
      // Accounts no provider maps still need a row: the user must be able to open, test and remove them.
      const count = item.accountIds.length;
      return [
        {
          id: "other",
          label: item.label,
          kind: "other" as const,
          extendsLabel: null,
          summary: {
            state: "ready" as const,
            status: "No provider",
            text: `${count} account${count === 1 ? "" : "s"} no provider uses`,
            tone: "neutral" as const,
            group: "setup" as const,
          },
        },
      ];
    }
    const info = input.providers.find((p) => p.id === item.id) ?? null;
    if (info === null) return [];
    const test = input.health[item.id];
    return [
      {
        id: item.id,
        label: item.label,
        plugin: info.plugin,
        kind: item.kind,
        ...(info.recipe ? { recipe: info.recipe } : {}),
        ...(info.recipe && info.unverified ? { unverified: true } : {}),
        extendsLabel: info.extends !== undefined ? providerLabel(info.extends, input.providers) : null,
        summary: providerSummary({
          inactive: info.inactive,
          pluginSecretMissing: !!info.plugin && (info.gate?.reason === "not_signed_in" || !!info.secretSlots?.some((slot) => slot.required && !info.secrets?.some((secret) => secret.name === slot.name && secret.set))),
          pluginState: info.pluginState,
          id: item.id,
          label: item.label,
          kind: item.kind,
          recipe: info.recipe !== undefined,
          usesCliLogin: !info.plugin && providerUsesCliLogin(item, info),
          accountsCount: item.accountIds.length,
          modelsCount: info.models?.length ?? 0,
          test,
          rpcFailed: input.rpcFailed.has(item.id),
          cooldownUntil: activeCooldownUntil(info, now)?.getTime() ?? null,
          now: now.getTime(),
        }),
      },
    ];
  });
}
