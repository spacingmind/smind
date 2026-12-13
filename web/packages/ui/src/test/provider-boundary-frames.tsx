// Browser-only entry for the #1147 frames. No daemon, no provider: a fake client answers every call.
import { createRoot } from "react-dom/client";
import { TaskDetailPane } from "@/components/task-detail";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ThemeProvider } from "@/hooks/use-theme";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import { FakeUsageDaemon } from "@/test/usage-test-client";
import { TRACK_TASK } from "@/test/chat-tracks-fixtures";
import type { RunCarry } from "@/lib/types";
import "@/index.css";

// ?state=native (the turn after the switch resumed natively), summary (a carried
// summary, collapsed), summary-open (the same with the summary shown; the frames
// script opens it).
const state = new URLSearchParams(location.search).get("state") ?? "summary";
const carry: RunCarry = state === "native" ? "native" : "summary";
const daemon = new FakeUsageDaemon([]);
const originalCall = daemon.client.call.bind(daemon.client);
const turns: [string, string, RunCarry][] = [
  ["claude-native", "Add search indexing to the repo.", "none"],
  ["claude-native", "Why does the latency test fail on CI?", "native"],
  ["glm", "Carry on with the migration review.", carry],
];
const runs = turns.map(([provider, prompt, c], i) => ({
  ID: `run-${i + 1}`,
  TaskID: 1,
  ChatID: 10,
  Provider: provider,
  Prompt: prompt,
  Status: "done",
  StartedAt: `2026-12-07T08:0${i}:00Z`,
  FinishedAt: `2026-12-07T08:0${i}:30Z`,
  StopReason: "end_turn",
  Err: "",
  PermissionMode: "default",
  AutoAccept: false,
  ThinkingLevel: "",
  carry: c,
}));
const summary =
  "1. User: add search indexing to the repo\n   Assistant: Added the indexer and a CLI flag.\n2. User: why does the latency test fail on CI\n   Assistant: The fixture was too large; trimmed it to 2 MB.";
daemon.client.call = (async (method: string, params?: unknown) => {
  const p = params as Record<string, unknown> | undefined;
  if (method === "run.list") return p?.chatId ? runs : [];
  if (method === "run.listConfigOptions") return { options: [] };
  if (method === "run.logs")
    return { runId: p?.runId, status: "done", stopReason: "end_turn", events: [{ type: "chunk", text: "Done. The indexer is in and the fixture is trimmed." }, { type: "done", stopReason: "end_turn" }] };
  if (method === "run.carriedSummary") return { summary };
  if (method === "chat.queueList") return { items: [] };
  if (method === "task.git") return null;
  if (/^(run\.(start|stop|respond|answer)|task\.(archive|delete|update)|chat\.)/.test(method)) throw new Error(`Fixture refuses ${method}`);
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
            chat={{ ID: 10, TaskID: 1, Title: "Search implementation", Provider: "glm", AgentSession: null, CreatedAt: "2026-12-07T08:00:00Z", ArchivedAt: null }}
            isDefaultChat
            events={daemon.events}
          />
        </main>
      </DaemonQueryProvider>
    </TooltipProvider>
  </ThemeProvider>,
);
