import { createLazyPanel } from "@/lib/lazy-panel";
import type { AddProviderDialogs as AddProviderDialogsType } from "@/components/providers/add-provider-dialogs";
import { AddProviderMenu } from "@/components/providers/add-provider-menu";
import { ProvidersScreen } from "@/components/providers/providers-screen";
import {
  registerSettingsSection,
  type SettingsSectionContext,
} from "@/components/settings/settings-registry";
import { SettingsSectionTitle } from "@/components/settings/settings-title";
import { Icons } from "@/lib/icons";
import { useProviderCatalog } from "@/hooks/use-provider-catalog";
import { useProvidersViewStore } from "@/stores/providers-view-store";
export { groupAccountsByProvider, removeWarning, providerConsumer } from "@/lib/providers-groups";
export type { ProviderGroup, ProviderConsumer } from "@/lib/providers-groups";

/**
 * Settings -> Providers (issue 1080): a list page with one Add provider menu, drilling down into a provider detail.
 */
// The Add provider panels (connect flow, instance form, recipe catalog) load when a dialog first opens.
export const { Panel: AddProviderDialogs, preload: preloadAddProviderDialogs } = createLazyPanel<Parameters<typeof AddProviderDialogsType>[0]>(
  () => import("@/components/providers/add-provider-dialogs").then((m) => m.AddProviderDialogs),
);

function ProvidersSection({ client }: SettingsSectionContext) {
  const { providersOrFallback: providers } = useProviderCatalog();
  const view = useProvidersViewStore((s) => s.view);
  const openAddDialog = useProvidersViewStore((s) => s.openAddDialog);
  const addDialog = useProvidersViewStore((s) => s.addDialog);
  return (
    <div className="flex flex-col gap-4" data-testid="settings-section-providers">
      <SettingsSectionTitle
        title="Providers"
        actions={view === "list" ? <AddProviderMenu onOpen={openAddDialog} /> : undefined}
      />
      <ProvidersScreen client={client} />
      {addDialog !== null ? <AddProviderDialogs client={client} providers={providers} /> : null}
    </div>
  );
}

// Nests under "Agents" (UI cleanup B2 D2) alongside Profiles
// (order 175) -- order 176 keeps it immediately after Profiles, matching
// the plan's "sub-items: Agents, Providers" sequence.
registerSettingsSection({
  id: "providers",
  label: "Providers",
  groupLabel: "Agents",
  description: "Connect provider accounts and add extra Claude Code or Codex logins.",
  order: 176,
  icon: <Icons.credentials aria-hidden className="size-3.5" />,
  render: (ctx) => <ProvidersSection {...ctx} />,
});
