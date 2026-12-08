// Browser-only entry for the #1372 frames: the diff viewer fed by one task.diff (loaded, loading, binary file with no hunks). No production import.
import { createRoot } from "react-dom/client";
import { DiffViewerPane } from "@/components/diff-viewer-pane";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ThemeProvider } from "@/hooks/use-theme";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import { FakeUsageDaemon } from "@/test/usage-test-client";
import type { Task } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";
import "@/index.css";

const q = new URLSearchParams(location.search);
const scene = q.get("scene") ?? "loaded";
const daemon = new FakeUsageDaemon([]);
const WHOLE_DIFF =
  "diff --git a/internal/wsapi/handlers.go b/internal/wsapi/handlers.go\n--- a/internal/wsapi/handlers.go\n+++ b/internal/wsapi/handlers.go\n@@ -10,4 +10,6 @@ func register() {\n \tmux.Handle(\"/ws\", wsHandler)\n-\tmux.Handle(\"/old\", old)\n+\tmux.Handle(\"/relations\", relations)\n+\tmux.Handle(\"/budget\", budget)\n \treturn\n }\n" +
  "diff --git a/docs/ui.md b/docs/ui.md\n--- a/docs/ui.md\n+++ b/docs/ui.md\n@@ -1,3 +1,4 @@\n # UI\n+\n+Related is one line.\n \n";
const baseCall = daemon.client.call.bind(daemon.client);
daemon.client.call = (async (method: string, params?: unknown) => {
  if (method === "task.files")
    return {
      files: [
        { path: "internal/wsapi/handlers.go", status: "modified", staged: false },
        { path: "docs/ui.md", status: "modified", staged: true },
        { path: "assets/logo.png", status: "added", staged: false },
      ],
    };
  if (method === "task.diff") return scene === "loading" ? new Promise(() => {}) : { diff: WHOLE_DIFF };
  return baseCall(method, params);
}) as typeof daemon.client.call;

const TASK: Task = {
  inPlace: false,
  ID: 1372,
  WorkspaceID: 1,
  SpaceID: null,
  Title: "Diff stability",
  Status: "active",
  WorktreePath: "/tmp/fixture",
  Branch: "smind/task-1372",
  CreatedAt: "2026-12-08T00:00:00Z",
  UpdatedAt: "2026-12-08T00:00:00Z",
  ArchivedAt: null,
};

createRoot(document.getElementById("root")!).render(
  <ThemeProvider>
    <TooltipProvider>
      <DaemonQueryProvider queryClient={createQueryClient()} client={daemon.client} events={daemon.events}>
        <main className="flex h-dvh min-w-0 flex-col bg-background text-foreground" data-frame-ready>
          <DiffViewerPane client={daemon.client as unknown as WsClient} task={TASK} events={daemon.events} chats={[]} />
        </main>
      </DaemonQueryProvider>
    </TooltipProvider>
  </ThemeProvider>,
);
