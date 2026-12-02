// Browser-only fixture entry. Vite's production entry never imports this module.
// Real components and styles; all RPCs terminate at an in-memory test daemon.
import { createRoot } from "react-dom/client";
import { ProviderDetail } from "@/components/providers/provider-detail";
import { ProvidersScreen } from "@/components/providers/providers-screen";
import { ProviderModelPicker } from "@/components/pickers/provider-model-picker";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ThemeProvider } from "@/hooks/use-theme";
import { buildBrowserProviders } from "@/lib/model-browser";
import { buildProviderNav } from "@/lib/providers-view";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import type { ProviderInfo } from "@/lib/types";
import { FakeUsageDaemon } from "@/test/usage-test-client";
import "@/index.css";

const params = new URLSearchParams(location.search);
const state = params.get("state") ?? "active";
const view = params.get("view") ?? "detail";
const inactive = state === "disabled" || state === "global_off";
const provider: ProviderInfo = {
  id: "acme/agent", label: "Acme Agent", plugin: "acme", custom: true, kind: "cli", runner: "acp",
  pluginCommand: ["acme-agent", "--acp"], pluginEnvKeys: ["ACME_REGION"],
  secretSlots: [{ name: "token", label: "API token", required: true }, { name: "extra", label: "Extra key" }],
  secrets: [{ name: "token", env: "ACME_TOKEN", set: state !== "unset", fingerprint: state === "unset" ? undefined : "ab12" }],
  ...(inactive ? { inactive: true, pluginState: state as "disabled" | "global_off", gate: { reason: "plugin_unavailable", action: { kind: "enable_plugin", target: "settings:plugins?plugin=acme", label: state === "global_off" ? "Enable plugins" : "Enable plugin acme" } } } : {}),
  ...(state === "unset" ? { gate: { reason: "not_signed_in", action: { kind: "sign_in", target: "settings:providers?provider=acme%2Fagent", label: "Set API token" } } } : {}),
};
const daemon = new FakeUsageDaemon([]);
daemon.providers = { providers: state === "removed" ? [] : [provider] };
// Fail closed if a future component unexpectedly attempts to launch anything.
const originalCall = daemon.client.call.bind(daemon.client);
daemon.client.call = ((method: string, ...args: unknown[]) => {
  if (/^(run\.|task\.(prompt|send))/.test(method)) throw new Error(`Frame fixture forbids ${method}`);
  return originalCall(method, ...args);
}) as typeof daemon.client.call;
const item = buildProviderNav({ providers: [provider], accounts: [], toneOf: () => undefined })[0]!;
createRoot(document.getElementById("root")!).render(
  <ThemeProvider><TooltipProvider><DaemonQueryProvider queryClient={createQueryClient()} client={daemon.client} events={daemon.events}>
    <main className="min-h-screen bg-background text-foreground p-4" data-frame-ready>
      {view === "list" ? <ProvidersScreen client={daemon.client} /> : view === "picker" ?
        <ProviderModelPicker providers={buildBrowserProviders(daemon.providers.providers, {})} selectedProvider={provider.id} selectedModel="" boundProvider={null} disabled={false} onSelect={() => {}} onOpenProviderSettings={() => {}} /> :
        <ProviderDetail item={item} client={daemon.client} />}
    </main>
  </DaemonQueryProvider></TooltipProvider></ThemeProvider>,
);
