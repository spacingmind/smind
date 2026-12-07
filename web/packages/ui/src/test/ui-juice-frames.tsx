// Browser-only entry for the #1355 items 7-9 frames: Related line + panel, budget chip, right panel handle. No production import.
import { createRoot } from "react-dom/client";
import { RightPanel } from "@/components/right-panel/right-panel";
import { TaskBudgetControl } from "@/components/task-budget-control";
import { TaskRelatedSection } from "@/components/task-related-section";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ThemeProvider } from "@/hooks/use-theme";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import { useRelatedBackStore } from "@/stores/related-back-store";
import { rightPanel } from "@/lib/right-panel";
import { FakeUsageDaemon } from "@/test/usage-test-client";
import type { Task, TaskRelation } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";
import "@/index.css";

const q = new URLSearchParams(location.search);
const scene = q.get("scene") ?? "related";
const n = Number(q.get("n") ?? "3");
const daemon = new FakeUsageDaemon([]);
const FIXTURE_DIFFS: Record<string, string> = {
  "internal/wsapi/handlers.go": "diff --git a/internal/wsapi/handlers.go b/internal/wsapi/handlers.go\n--- a/internal/wsapi/handlers.go\n+++ b/internal/wsapi/handlers.go\n@@ -10,4 +10,6 @@ func register() {\n \tmux.Handle(\"/ws\", wsHandler)\n-\tmux.Handle(\"/old\", old)\n+\tmux.Handle(\"/relations\", relations)\n+\tmux.Handle(\"/budget\", budget)\n \treturn\n }\n",
  "docs/ui.md": "diff --git a/docs/ui.md b/docs/ui.md\n--- a/docs/ui.md\n+++ b/docs/ui.md\n@@ -1,3 +1,4 @@\n # UI\n+\n+Related is one line.\n \n",
};
const baseCall = daemon.client.call.bind(daemon.client);
daemon.client.call = (async (method: string, params?: unknown) => {
  if (method === "task.files")
    return { files: Object.keys(FIXTURE_DIFFS).map((path) => ({ path, status: "modified", staged: false })) };
  if (method === "task.fileDiff") return { diff: FIXTURE_DIFFS[(params as { path: string }).path] ?? "" };
  return baseCall(method, params);
}) as typeof daemon.client.call;

const TASK: Task = {
  inPlace: false,
  ID: 1137,
  WorkspaceID: 1,
  SpaceID: null,
  Title: "Validation: opencode full command",
  Status: "active",
  WorktreePath: "/tmp/fixture",
  Branch: "smind/task-1137",
  CreatedAt: "2026-12-04T00:00:00Z",
  UpdatedAt: "2026-12-04T00:00:00Z",
  ArchivedAt: null,
  ...(q.get("cap") ? { budgetUsd: 10, budgetSpentUsd: 4.2 } : {}),
};

function relations(count: number): { rels: TaskRelation[]; issues: number[] } {
  const rels: TaskRelation[] = [];
  const validators = Math.max(0, count - 2);
  for (let i = 0; i < validators; i++)
    rels.push({
      type: "validates",
      direction: "incoming",
      taskId: 100 + i,
      taskTitle: `validate #${(0x779002c + i * 4099).toString(16)}`,
      commitSha: (0x779002c + i * 4099).toString(16).padStart(7, "0") + "0000",
      state: i === 2 ? "fail" : "pass",
      archived: i >= 6,
    });
  if (count >= 1) rels.push({ type: "same-issue", direction: "peer", taskId: 200, taskTitle: "UI polish for issue 1137", issueNumber: 1137, state: "running" });
  if (count >= 2) rels.push({ type: "handoff", direction: "incoming", taskId: 201, taskTitle: "Peer backend relations", state: "accepted" });
  return { rels, issues: count >= 1 ? [1137] : [] };
}

function Related() {
  if (q.get("back")) useRelatedBackStore.getState().push({ fromTaskId: 1, fromTitle: "Implement search indexing", toTaskId: TASK.ID });
  const { rels, issues } = relations(n);
  return (
    <main className="flex h-dvh min-w-0 flex-col bg-background text-foreground" data-frame-ready>
      <header className="flex shrink-0 items-center gap-2 border-b px-4 py-2 text-ui-sm">
        <span className="font-medium">{TASK.Title}</span>
      </header>
      <div className="flex shrink-0 gap-3 border-b px-4 py-1.5 text-ui-sm text-foreground-muted">
        <span>Chat</span>
        <span>Agents</span>
      </div>
      <TaskRelatedSection relations={rels} issueNumbers={issues} onJumpToTask={() => {}} onOpenIssue={() => {}} task={TASK} client={daemon.client as unknown as WsClient} />
      <article className="flex-1 overflow-hidden px-4 pt-4 text-ui-sm" data-testid="transcript">
        <p>The transcript starts at the same height whatever the number of relations.</p>
        <p className="mt-3 text-foreground-muted">Second paragraph of the conversation.</p>
      </article>
    </main>
  );
}

function Budget() {
  return (
    <main className="flex h-dvh flex-col bg-background text-foreground" data-frame-ready>
      <header className="@container/app-header flex shrink-0 items-center gap-2 border-b px-4 py-2 text-ui-sm">
        <span className="min-w-0 truncate font-medium">{TASK.Title}</span>
        <TaskBudgetControl task={TASK} client={daemon.client as unknown as WsClient} />
      </header>
      <article className="px-4 pt-4 text-ui-sm text-foreground-muted">Transcript</article>
    </main>
  );
}

function Panel() {
  rightPanel.show(q.get("tab") === "changes" ? "changes" : "files");
  return (
    <div className="flex h-dvh bg-background text-foreground" data-frame-ready>
      <main className="min-w-0 flex-1 px-4 pt-4 text-ui-sm">
        <p className="font-medium">Chat column</p>
        <p className="mt-2 text-foreground-muted">The panel handle straddles the border on its left.</p>
      </main>
      <RightPanel client={daemon.client} task={TASK} events={daemon.events} chats={[]} compact={false} />
    </div>
  );
}

createRoot(document.getElementById("root")!).render(
  <ThemeProvider>
    <TooltipProvider>
      <DaemonQueryProvider queryClient={createQueryClient()} client={daemon.client} events={daemon.events}>
        {scene === "budget" ? <Budget /> : scene === "panel" ? <Panel /> : <Related />}
      </DaemonQueryProvider>
    </TooltipProvider>
  </ThemeProvider>,
);
