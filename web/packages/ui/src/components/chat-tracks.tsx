import { useState } from "react";
import { ArchiveFinishedDialog } from "@/components/tree-action-dialogs";
import { Button } from "@/components/ui/button";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from "@/components/ui/sheet";
import { useIsMobile } from "@/hooks/use-mobile";
import {
  useAgentMonitoring,
  useAgentTrackFocus,
} from "@/hooks/use-agent-monitoring";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import {
  childTrack,
  UNAVAILABLE_TRACKS,
  type TrackCategory,
  type WorkTrack,
} from "@/lib/chat-tracks";
import { cn } from "@/lib/utils";
import type { Task } from "@/lib/types";
import type { WsClient, WsClientLike } from "@/lib/ws-client";

export function TrackRows({
  track,
  onOpenTask,
}: {
  track: WorkTrack;
  onOpenTask?: (id: number) => void;
}) {
  return (
    <>
      <p className="text-ui-xs text-muted-foreground" role="status">
        {track.state === "ready"
          ? track.summary
          : track.summary === "Unsupported"
            ? "Unsupported"
            : `${track.state.replace("-", " ")} · ${track.summary}`}
      </p>
      {track.state === "unsupported" && (
        <p className="mt-2 text-ui-sm text-muted-foreground">
          This feed is not supported. No count or activity is reported.
        </p>
      )}
      {track.state === "not-reported" && (
        <p className="mt-2 text-ui-sm text-muted-foreground">
          No structured report is available for this chat.
        </p>
      )}
      {track.state === "empty" && (
        <p className="mt-2 text-ui-sm text-muted-foreground">No child tasks.</p>
      )}
      <ul className="mt-2 space-y-2">
        {track.rows.map((row) => (
          <li
            key={row.key}
            className={cn(
              "rounded-md border p-3 text-ui-sm",
              row.status === "failed" && "border-destructive/40",
            )}
          >
            <div className="flex items-start justify-between gap-3">
              <span className="min-w-0 break-words font-medium">
                {row.title}
              </span>
              <span
                className={cn(
                  "shrink-0 text-ui-xs text-muted-foreground",
                  row.status === "failed" && "text-destructive",
                )}
              >
                {row.status}
              </span>
            </div>
            {row.detail && (
              <p className="mt-1 whitespace-pre-wrap break-words text-ui-xs text-muted-foreground">
                {row.detail}
              </p>
            )}
            {row.task && (
              <>
                <p className="mt-1 text-ui-xs text-muted-foreground">
                  {row.task.profileName ??
                    row.task.node.tier ??
                    "Role not reported"}{" "}
                  · {row.task.model ?? "Model not reported"}
                </p>
                <p className="text-ui-xs text-muted-foreground">
                  Step: not reported ·{" "}
                  {row.task.context
                    ? `Context resource use ${Math.round(row.task.context.percent)}%`
                    : "Context resource use not reported"}
                </p>
                {row.task.node.remote || row.task.node.id < 0 ? (
                  <p className="mt-2 text-ui-xs">
                    Read-only remote · {row.task.node.host}
                  </p>
                ) : (
                  onOpenTask && (
                    <Button
                      variant="outline"
                      size="sm"
                      className="mt-2"
                      onClick={() => onOpenTask(row.task!.node.id)}
                    >
                      Open in own tab
                    </Button>
                  )
                )}
              </>
            )}
          </li>
        ))}
      </ul>
    </>
  );
}

function TrackDisclosure({
  label,
  children,
  onSelect,
}: {
  label: string;
  children: React.ReactNode;
  onSelect?: () => void;
}) {
  const mobile = useIsMobile();
  const [open, setOpen] = useState(false);
  const trigger = (
    <button
      type="button"
      className="flex h-7 shrink-0 items-center whitespace-nowrap rounded-full border border-input-border bg-surface px-3 text-ui-caption text-foreground-muted transition-colors hover:bg-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
    >
      {label}
    </button>
  );
  const change = (value: boolean) => {
    setOpen(value);
    if (value) onSelect?.();
  };
  return mobile ? (
    <Sheet open={open} onOpenChange={change}>
      <SheetTrigger asChild>{trigger}</SheetTrigger>
      <SheetContent
        side="bottom"
        style={{ maxHeight: "75dvh" }}
        className="overflow-y-auto"
      >
        <SheetHeader>
          <SheetTitle>{label.split(" · ")[0]}</SheetTitle>
        </SheetHeader>
        <div className="px-4 pb-4">{children}</div>
      </SheetContent>
    </Sheet>
  ) : (
    <Popover open={open} onOpenChange={change}>
      <PopoverTrigger asChild>{trigger}</PopoverTrigger>
      <PopoverContent
        side="top"
        align="start"
        aria-label={label}
        className="max-h-[65dvh] w-[min(28rem,calc(100vw-2rem))] overflow-y-auto"
      >
        <h2 className="mb-2 text-ui-sm font-medium">{label.split(" · ")[0]}</h2>
        {children}
      </PopoverContent>
    </Popover>
  );
}

export function WorkRail({
  tracks,
  onOpenTask,
  onSelectCategory,
  onOpenAgents,
  onArchive,
  onRetry,
}: {
  tracks: WorkTrack[];
  onOpenTask?: (id: number) => void;
  onSelectCategory?: (category: TrackCategory) => void;
  onOpenAgents?: (category: TrackCategory) => void;
  onArchive?: () => void;
  onRetry?: () => void;
}) {
  const available = tracks.filter(
    (track) => track.state !== "unsupported" && track.state !== "not-reported",
  );
  const unavailable = tracks.filter(
    (track) => track.state === "unsupported" || track.state === "not-reported",
  );
  return (
    <nav
      aria-label="Work tracks"
      data-testid="chat-tracks"
      tabIndex={0}
      className="flex min-w-0 shrink items-center gap-2 overflow-x-auto whitespace-nowrap rounded-full focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
    >
      {available.map((track) => (
        <TrackDisclosure
          key={track.category}
          label={`${track.label} · ${track.summary}${track.state !== "ready" && track.state !== "empty" ? ` · ${track.state}` : ""}`}
          onSelect={() => onSelectCategory?.(track.category)}
        >
          <TrackRows track={track} onOpenTask={onOpenTask} />
          <div className="mt-3 flex flex-wrap gap-2">
            {onOpenAgents && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => onOpenAgents(track.category)}
              >
                View in Agents
              </Button>
            )}
            {track.category === "children" && onArchive && (
              <Button size="sm" variant="outline" onClick={onArchive}>
                Archive finished
              </Button>
            )}
            {(track.state === "error" || track.state === "stale") &&
              onRetry && (
                <Button size="sm" variant="outline" onClick={onRetry}>
                  Retry
                </Button>
              )}
          </div>
        </TrackDisclosure>
      ))}
      {unavailable.length > 0 && (
        <TrackDisclosure label="Other feeds · not reported">
          {unavailable.map((track) => (
            <section key={track.category} className="mb-4">
              <h3 className="text-ui-sm font-medium">{track.label}</h3>
              <TrackRows track={track} />
              {onOpenAgents && (
                <Button
                  className="mt-2"
                  size="sm"
                  variant="outline"
                  onClick={() => onOpenAgents(track.category)}
                >
                  View {track.label.toLowerCase()} in Agents
                </Button>
              )}
            </section>
          ))}
        </TrackDisclosure>
      )}
    </nav>
  );
}

export function ChatTracks({
  client,
  task,
  chatId,
  events,
  disconnected,
  onOpenTask,
  onOpenAgents,
}: {
  client: WsClientLike | null;
  task: Task;
  chatId: number;
  events?: DaemonEvents | null;
  disconnected: boolean;
  onOpenTask?: (id: number) => void;
  onOpenAgents?: (category: TrackCategory) => void;
}) {
  const { model, treeQuery, stale, error, refresh } = useAgentMonitoring(
    client,
    task.ID,
    events,
  );
  const [, selectCategory] = useAgentTrackFocus(task.ID);
  const [archive, setArchive] = useState(false);
  const state = error
    ? "error"
    : disconnected || !client
      ? "stale"
      : !treeQuery.data
        ? "loading"
        : stale
          ? "stale"
          : "ready";
  return (
    <div
      key={`${task.ID}:${chatId}`}
      className="flex min-w-0 shrink items-center"
      data-testid="chat-tracks-slot"
    >
      <WorkRail
        tracks={[childTrack(model, task.ID, state), ...UNAVAILABLE_TRACKS]}
        onOpenTask={onOpenTask}
        onSelectCategory={selectCategory}
        onOpenAgents={
          onOpenAgents
            ? (category) => {
                selectCategory(category);
                onOpenAgents(category);
              }
            : undefined
        }
        onArchive={client && !disconnected ? () => setArchive(true) : undefined}
        onRetry={refresh}
      />
      <ArchiveFinishedDialog
        client={client as WsClient | null}
        task={task}
        open={archive}
        onOpenChange={setArchive}
        onArchived={refresh}
      />
    </div>
  );
}
