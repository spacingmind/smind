// Browser-only entry. No production import, network feed or provider schema.
import { createRoot } from "react-dom/client";
import { useState } from "react";
import { TaskDetailPane } from "@/components/task-detail";
import { WorkRail } from "@/components/chat-tracks";
import { Composer } from "@/components/composer/composer";
import { TooltipProvider } from "@/components/ui/tooltip";
import { ThemeProvider } from "@/hooks/use-theme";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import { FakeUsageDaemon } from "@/test/usage-test-client";
import {
  TRACK_TASK,
  TRACK_NODES,
  fixtureTracks,
} from "@/test/chat-tracks-fixtures";
import type { CallOptions, EventFunc } from "@/lib/ws-client";
import "@/index.css";

const state = new URLSearchParams(location.search).get("state") ?? "mixed";
const daemon = new FakeUsageDaemon([]);
const originalCall = daemon.client.call.bind(daemon.client);
const run = {
  ID: "fixture-run",
  TaskID: 1,
  ChatID: 10,
  Provider: "claude-native",
  Prompt: "Implement search indexing and delegate the safety checks.",
  Status: state === "permission" ? "running" : "done",
  StartedAt: "2026-12-04T00:00:00Z",
  FinishedAt: state === "permission" ? null : "2026-12-04T00:01:00Z",
  StopReason: "end_turn",
  Err: "",
  PermissionMode: "default",
  AutoAccept: false,
  ThinkingLevel: "",
};
daemon.client.call = (async (method: string, params?: unknown) => {
  const p = params as Record<string, unknown> | undefined;
  if (method === "task.tree") return { nodes: TRACK_NODES, truncated: false };
  if (method === "run.list") return p?.chatId ? [run] : [];
  if (method === "run.listConfigOptions") return { options: [] };
  if (method === "run.logs")
    return {
      runId: run.ID,
      status: run.Status,
      stopReason: "end_turn",
      events: [
        {
          type: "chunk",
          text: "The search contract is ready. Indexing and latency checks are running independently. The migration review failed; its result remains available in Child tasks.\n\nThe final answer stays in the transcript, above the work rail.",
        },
        { type: "done", stopReason: "end_turn" },
      ],
    };
  if (method === "chat.queueList") return { items: [] };
  if (method === "task.git") return null;
  if (method === "task.archiveFinished")
    return p?.dryRun
      ? {
          dryRun: true,
          eligible: [{ id: 6, title: "Define search contract" }],
          skipped: [
            {
              id: 2,
              title: "Index source files",
              reason: "running, queued or pending work",
            },
          ],
          failed: [],
          archived: [],
          remaining: 0,
        }
      : {
          dryRun: false,
          eligible: [],
          skipped: [],
          failed: [
            {
              id: 6,
              title: "Define search contract",
              error: "Checkpoint failed; worktree retained",
            },
          ],
          archived: [],
          remaining: 0,
        };
  if (
    /^(run\.(start|stop|respond|answer)|task\.(archive|delete|update))/.test(
      method,
    )
  )
    throw new Error(`Fixture refuses ${method}`);
  return originalCall(method, params);
}) as typeof daemon.client.call;
daemon.client.callStream = ((
  method: string,
  _params?: unknown,
  onEvent?: EventFunc,
  options?: CallOptions,
) => {
  if (method !== "run.attach")
    throw new Error(`Unexpected fixture stream ${method}`);
  queueMicrotask(() => {
    onEvent?.("chunk", {
      text: "Indexing is in progress. Approval is required before the fixture command runs.",
    });
    onEvent?.("permission_request", {
      requestId: "fixture-request",
      summary: "Run search benchmark against fixture data",
      options: [
        { id: "allow", label: "Allow once", kind: "allow_once" },
        { id: "deny", label: "Deny", kind: "reject_once" },
      ],
    });
  });
  return new Promise<unknown>((resolve) =>
    options?.signal?.addEventListener("abort", () =>
      resolve({ runId: run.ID, status: "running" }),
    ),
  );
}) as typeof daemon.client.callStream;

function Fixture() {
  const [destination, setDestination] = useState("");
  return (
    <main
      className="@container/chat flex h-dvh min-w-0 flex-col bg-background text-foreground"
      data-frame-ready
    >
      <header className="flex shrink-0 items-center justify-between border-b px-4 py-3 text-ui-sm">
        <span>{TRACK_TASK.Title}</span>
        <span className="text-ui-xs text-muted-foreground">
          Issue 1127 · fixture
        </span>
      </header>
      {state === "populated" ? (
        <>
          <article className="mx-auto w-full max-w-3xl flex-1 overflow-auto px-4 pt-8 text-ui-sm">
            <h1 className="font-medium">Search contract ready</h1>
            <p className="mt-3">
              Four populated categories below are presentation fixtures. Only
              Child tasks has a live producer.
            </p>
            <p className="mt-3 text-muted-foreground">
              Provider output appears in its own read-only details. A passive
              watch does not imply a running command or a wake-up job.
            </p>
          </article>
          <WorkRail
            tracks={fixtureTracks(true)}
            onOpenTask={(id) => setDestination(`Task ${id}`)}
            onOpenAgents={(category) => setDestination(`Agents · ${category}`)}
          />
          <Composer
            client={daemon.client}
            taskId={1}
            chatId={10}
            workspaceId={1}
            isDefaultChat
            boundProvider={null}
            connected
            runningRunId={null}
            queuedItems={[]}
            onCancelQueued={async () => {}}
            onSubmit={async () => {
              throw new Error("Fixture refuses prompt submission");
            }}
            onStop={async () => {
              throw new Error("Fixture refuses stop");
            }}
          />
        </>
      ) : (
        <div className="min-h-0 flex-1">
          <TaskDetailPane
            client={daemon.client}
            task={TRACK_TASK}
            chat={{
              ID: 10,
              TaskID: 1,
              Title: "Search implementation",
              Provider: null,
              AgentSession: null,
              CreatedAt: "2026-12-04T00:00:00Z",
              ArchivedAt: null,
            }}
            isDefaultChat
            events={daemon.events}
            onJumpToTask={(id) => setDestination(`Task ${id}`)}
            onOpenAgents={() => setDestination("Agents")}
          />
        </div>
      )}
      {destination && <output>{destination}</output>}
    </main>
  );
}
createRoot(document.getElementById("root")!).render(
  <ThemeProvider>
    <TooltipProvider>
      <DaemonQueryProvider
        queryClient={createQueryClient()}
        client={daemon.client}
        events={daemon.events}
      >
        <Fixture />
      </DaemonQueryProvider>
    </TooltipProvider>
  </ThemeProvider>,
);
