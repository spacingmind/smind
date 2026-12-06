// Browser-only entry for the #1151 frames. No daemon, no provider: a fake client answers every call.
import { createRoot } from "react-dom/client";
import { TaskDetailPane } from "@/components/task-detail";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ThemeProvider } from "@/hooks/use-theme";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import { FakeUsageDaemon } from "@/test/usage-test-client";
import { TRACK_TASK } from "@/test/chat-tracks-fixtures";
import type { ChatCompaction } from "@/lib/types";
import "@/index.css";

// ?state=action (the Compact action, panel closed), panel (the keep-recent panel open),
// compacted (the banner), summary (the banner with the summary open).
const state = new URLSearchParams(location.search).get("state") ?? "compacted";
const daemon = new FakeUsageDaemon([]);
const originalCall = daemon.client.call.bind(daemon.client);
const compaction: ChatCompaction = {
  id: 1,
  createdAt: "2026-12-07T09:30:00Z",
  actor: "human",
  summary:
    "1. User: add search indexing to the repo\n   Assistant: Added the indexer and a CLI flag.\n2. User: why does the latency test fail on CI\n   Assistant: The fixture was too large; trimmed it to 2 MB.\n3. User: delegate the migration review\n   Assistant: Started a child task for the review.",
  keptFromRunId: "run-6",
  turnsSummarised: 3,
  turnsKept: 6,
  sizeBytes: 11200,
  tokenEstimate: 2800,
  omitted: { turns: 3, toolCalls: 23, toolFailures: 3, permissionDecisions: 7 },
  delivered: false,
  active: true,
};
const runs = Array.from({ length: 4 }, (_, i) => ({
  ID: `run-${i + 1}`,
  TaskID: 1,
  ChatID: 10,
  Provider: "claude-native",
  Prompt: ["Add search indexing to the repo.", "Why does the latency test fail on CI?", "Delegate the migration review.", "Summarise where we are."][i],
  Status: "done",
  StartedAt: `2026-12-07T08:0${i}:00Z`,
  FinishedAt: `2026-12-07T08:0${i}:30Z`,
  StopReason: "end_turn",
  Err: "",
  PermissionMode: "default",
  AutoAccept: false,
  ThinkingLevel: "",
}));
daemon.client.call = (async (method: string, params?: unknown) => {
  const p = params as Record<string, unknown> | undefined;
  if (method === "run.list") return p?.chatId ? runs : [];
  if (method === "run.listConfigOptions") return { options: [] };
  if (method === "run.logs")
    return { runId: p?.runId, status: "done", stopReason: "end_turn", events: [{ type: "chunk", text: "Done. The indexer is in and the fixture is trimmed." }, { type: "done", stopReason: "end_turn" }] };
  if (method === "chat.queueList") return { items: [] };
  if (method === "task.git") return null;
  if (method === "chat.compactions") return { items: [compaction] };
  if (/^(run\.(start|stop|respond|answer)|task\.(archive|delete|update)|chat\.compact)/.test(method)) throw new Error(`Fixture refuses ${method}`);
  return originalCall(method, params);
}) as typeof daemon.client.call;

createRoot(document.getElementById("root")!).render(
  <ThemeProvider>
    <TooltipProvider>
      <DaemonQueryProvider queryClient={createQueryClient()} client={daemon.client} events={daemon.events}>
        <main className="@container/chat flex h-dvh min-w-0 flex-col bg-background text-foreground" data-frame-ready>
          <TaskDetailPane
            client={daemon.client}
            task={{ ...TRACK_TASK, Title: "Implement search indexing" }}
            chat={{
              ID: 10,
              TaskID: 1,
              Title: "Search implementation",
              Provider: "claude-native",
              AgentSession: null,
              CreatedAt: "2026-12-07T08:00:00Z",
              ArchivedAt: null,
              ...(state === "compacted" || state === "summary" ? { compaction } : {}),
            }}
            isDefaultChat
            events={daemon.events}
          />
        </main>
      </DaemonQueryProvider>
    </TooltipProvider>
  </ThemeProvider>,
);
