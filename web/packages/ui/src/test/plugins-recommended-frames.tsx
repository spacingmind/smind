// Browser-only entry for the #1473 Recommended card frames. No daemon: a
// fake client answers every call. Three states:
//   ?state=card      the card with the global switch on (not installed)
//   ?state=off       the card with the global switch off (the switch offered)
//   ?state=installed after an install: the row, expanded to its consent summary
import { createRoot } from "react-dom/client";

import "@/components/settings/plugins-section";
import { listSettingsSections } from "@/components/settings/settings-registry";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ThemeProvider } from "@/hooks/use-theme";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import type { ConfigKeyView } from "@/lib/config-keys";
import { builtinPack, plugin, PluginDaemon } from "@/test/plugin-fixtures";
import { setPluginFocus } from "@/lib/plugin-focus";
import "@/index.css";

const state = new URLSearchParams(location.search).get("state") ?? "card";

const daemon = new PluginDaemon();
daemon.builtins = [builtinPack()];

const installed = plugin({
  id: "engineering",
  name: "Engineering pack",
  consent: {
    id: "engineering",
    name: "Engineering pack",
    version: "0.1.0",
    source: "builtin:engineering",
    sourceKind: "builtin",
    dataOnly: true,
    skills: ["plan", "verify", "code-review", "diagnosing-bugs", "writing-for-agents", "retro", "lead-brief", "lead", "comment-pass"],
    profiles: [
      {
        name: "supervisor",
        provider: "claude-native",
        orchestrationTools: true,
        childPolicy: "profiles",
        escalations: ["has orchestration tools (can start and message other agents)", "may launch child agents (childPolicy profiles)"],
      },
    ],
  },
});

const configView = (value: string): ConfigKeyView => ({
  key: "plugins.enabled",
  value,
  default: "false",
  source: "file",
  restart: false,
  writable: true,
});

let configKeys: ConfigKeyView[];
switch (state) {
  case "off":
    daemon.listing = { globalEnabled: false, plugins: [] };
    configKeys = [configView("false")];
    break;
  case "installed":
    daemon.listing = { globalEnabled: true, plugins: [installed] };
    configKeys = [configView("true")];
    // The page expands the plugin it just installed, so the consent summary
    // before Enable is what the frame shows.
    setPluginFocus("engineering");
    break;
  default:
    daemon.listing = { globalEnabled: true, plugins: [] };
    configKeys = [configView("true")];
}

const originalCall = daemon.client.call.bind(daemon.client);
daemon.client.call = (async (method: string, params?: unknown) => {
  if (method === "config.get") return { keys: configKeys };
  if (method === "config.set") {
    const p = params as { key: string; value: string };
    configKeys = configKeys.map((k) => (k.key === p.key ? { ...k, value: p.value } : k));
    return { key: p.key, value: p.value, restart: false };
  }
  return originalCall(method, params);
}) as typeof daemon.client.call;

const section = listSettingsSections().find((s) => s.id === "plugins");
if (!section) throw new Error("plugins section did not register");

createRoot(document.getElementById("root")!).render(
  <ThemeProvider>
    <TooltipProvider>
      <DaemonQueryProvider queryClient={createQueryClient()} client={daemon.client} events={daemon.events}>
        <main className="mx-auto min-h-dvh w-full max-w-3xl bg-background p-6 text-foreground" data-frame-ready>
          <h1 className="mb-4 text-ui-lg font-semibold">{section.label}</h1>
          {section.render({ client: daemon.client, events: daemon.events })}
        </main>
      </DaemonQueryProvider>
    </TooltipProvider>
  </ThemeProvider>,
);
