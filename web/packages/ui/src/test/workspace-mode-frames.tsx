// Browser-only entry for the #1340 frames. No daemon: a fake client answers every call.
// Renders Settings > Workspace mode in Steward Mode with a single Steward decision,
// the case #1340 is about: the lone card must still sit under a section heading.
import { createRoot } from "react-dom/client";

import "@/components/settings/workspace-mode-section";
import { listSettingsSections } from "@/components/settings/settings-registry";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ThemeProvider } from "@/hooks/use-theme";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import { FakeUsageDaemon } from "@/test/usage-test-client";
import type { WorkspaceModeView } from "@/lib/types";
import "@/index.css";

const daemon = new FakeUsageDaemon([]);
const originalCall = daemon.client.call.bind(daemon.client);
const view: WorkspaceModeView = {
  workspaceId: 1,
  mode: "steward",
  preset: "",
  mergeRule: "human",
  presets: [
    { name: "solo", title: "Solo", description: "One lead seat works toward your goal.", mode: "supervised" },
    { name: "team", title: "Team", description: "You are the supervisor.", mode: "supervised" },
    { name: "managed", title: "Managed", description: "A standing Supervisor plans and merges by rule.", mode: "steward" },
  ],
  decisions: [
    {
      requestId: "q1",
      taskId: 3,
      at: "2026-12-07T09:00:00Z",
      decision: "allow",
      tool: "Bash",
      target: "go test ./...",
      reason: "inside the worktree",
      overridden: false,
    },
  ],
};
daemon.client.call = (async (method: string, params?: unknown) => {
  if (method === "workspace.list") return [{ ID: 1, Path: "/work/smind", Title: "smind", RoutingPolicy: "", vcs: "git" }];
  if (method === "space.list" || method === "task.list") return [];
  if (method === "workspace.mode.get") return view;
  return originalCall(method, params);
}) as typeof daemon.client.call;

const section = listSettingsSections().find((s) => s.id === "workspace-mode");
if (!section) throw new Error("workspace-mode section did not register");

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
