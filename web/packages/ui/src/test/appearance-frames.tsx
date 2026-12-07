// Browser-only entry for the #1160 frames (build with VITE_SMIND_DESKTOP=1). A fake Tauri bridge stands in for Rust:
// ?window=main|task shows the main window or a task window pinned to ?pin=light|dark; ?stored=light|dark is the
// preference main stores. The pinned task window must differ from main without touching its stored preference.
import { createRoot } from "react-dom/client";
import { AppearanceSection } from "@/components/settings/appearance-section";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ThemeProvider } from "@/hooks/use-theme";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import { FakeUsageDaemon } from "@/test/usage-test-client";
import "@/index.css";

const q = new URLSearchParams(location.search);
const isTask = q.get("window") === "task";
const pin = q.get("pin");
window.localStorage.setItem("smind:theme", q.get("stored") ?? "light");

const state = { vibrancy: true, material: "sidebar", opacity: 0.9, taskTheme: pin ?? "inherit", supported: true };
(window as unknown as Record<string, unknown>).__TAURI_INTERNALS__ = {
  invoke: async (cmd: string, args?: { patch?: Record<string, unknown> }) => {
    if (cmd === "appearance_set") Object.assign(state, args?.patch);
    if (cmd === "appearance_get" || cmd === "appearance_set") {
      return { ...state, themeOverride: isTask && state.taskTheme !== "inherit" ? state.taskTheme : null };
    }
    return undefined;
  },
  transformCallback: () => 0,
};

const daemon = new FakeUsageDaemon([]);
createRoot(document.getElementById("root")!).render(
  <ThemeProvider>
    <TooltipProvider>
      <DaemonQueryProvider queryClient={createQueryClient()} client={daemon.client} events={daemon.events}>
        <main className="mx-auto min-h-dvh max-w-3xl bg-background p-6 text-foreground" data-frame-ready>
          <p className="mb-4 text-ui-sm text-foreground-muted" data-testid="frame-label">
            {isTask ? "Task window" : "Main window"}
          </p>
          <AppearanceSection />
        </main>
      </DaemonQueryProvider>
    </TooltipProvider>
  </ThemeProvider>,
);
