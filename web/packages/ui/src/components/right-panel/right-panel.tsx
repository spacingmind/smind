import { useEffect, useRef, useState } from "react";

import { DiffViewerPane } from "@/components/diff-viewer-pane";
import { fileTabKey } from "@/components/tab-registry";
import { FileEditorPane } from "@/components/file-editor-pane";
import { FileExplorerPane } from "@/components/file-explorer-pane";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { SidebarResizeHandle } from "@/components/ui/resizable";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { Sheet, SheetContent, SheetDescription, SheetTitle } from "@/components/ui/sheet";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { useRightPanelResize } from "@/hooks/use-right-panel-resize";
import { isBufferDirty } from "@/lib/dirty-buffers";
import { Icons } from "@/lib/icons";
import { RIGHT_PANEL_DEFAULT_WIDTH, RIGHT_PANEL_MAX_WIDTH, RIGHT_PANEL_MIN_WIDTH, rightPanel, useRightPanel, type RightPanelTab } from "@/lib/right-panel";
import type { Chat, Task } from "@/lib/types";
import { taskHasGit } from "@/lib/vcs";
import type { WsClientLike } from "@/lib/ws-client";
import { cn } from "@/lib/utils";

/**
 * The right-side panel (issue 1222 B): Files and Changes in one docked, resizable column beside the chat, and a
 * full-screen sheet on a compact viewport. A file opens inside it (a drill-in view with a back row) so the transcript's
 * diff chip and file mentions never add a tab to the pane tree.
 *
 * Docked, the panel is a flex sibling of the chat column, so the chat never sits under it. It opens and closes by
 * animating its own width while its content keeps a fixed width: the content is clipped, never reflowed, and the chat
 * column's own reflow is the only layout change. The content stays mounted once it has been opened, so closing the
 * panel does not drop an editor's unsaved edits.
 */
export function RightPanel({
  client,
  task,
  events,
  chats,
  compact,
}: {
  client: WsClientLike | null;
  task: Task;
  events?: DaemonEvents | null;
  chats: Chat[] | null;
  /** Below 768 px: a full-screen sheet instead of a docked column. */
  compact: boolean;
}) {
  const state = useRightPanel();
  const hasGit = taskHasGit(task);
  const tab: RightPanelTab = state.tab === "changes" && !hasGit ? "files" : state.tab;
  const [discardFor, setDiscardFor] = useState<null | "back">(null);

  // A file belongs to a task: leaving the task leaves its file view. Not on mount: a deep link may have just opened one.
  const shownTask = useRef(task.ID);
  useEffect(() => {
    if (shownTask.current === task.ID) return;
    shownTask.current = task.ID;
    rightPanel.closeFile();
  }, [task.ID]);

  const leaveFile = () => {
    if (state.filePath && isBufferDirty(fileTabKey(task.ID, state.filePath))) setDiscardFor("back");
    else rightPanel.closeFile();
  };

  const body = (
    <PanelBody
      client={client}
      task={task}
      events={events}
      chats={chats}
      tab={tab}
      hasGit={hasGit}
      filePath={state.filePath}
      onLeaveFile={leaveFile}
    />
  );
  const closeButton = (
    <Button variant="ghost" size="icon-sm" data-testid="right-panel-close" aria-label="Close panel" onClick={() => rightPanel.close()}>
      <Icons.close aria-hidden />
    </Button>
  );
  const header = (
    // Docked, the header lines up with the chat's tab strip beside it (36 px); the sheet has no strip next to it, so it is taller.
    <div data-slot="right-panel-header" className={cn("flex shrink-0 items-center gap-2 border-b px-2", compact ? "h-12" : "h-9")}>
      {hasGit ? (
        <SegmentedControl<RightPanelTab>
          label="Panel view"
          testId="right-panel-tabs"
          value={tab}
          onChange={(next) => rightPanel.setTab(next)}
          options={[
            { value: "files", label: "Files", testId: "right-panel-tab-files" },
            { value: "changes", label: "Changes", testId: "right-panel-tab-changes" },
          ]}
        />
      ) : (
        <span className="px-2 text-ui-base font-medium text-foreground">Files</span>
      )}
      <div className="min-w-0 flex-1" />
      {/* No tooltip in the sheet: opening it focuses this button, and a tooltip would pop up clipped at the screen edge. */}
      {compact ? closeButton : (
        <Tooltip>
          <TooltipTrigger asChild>{closeButton}</TooltipTrigger>
          <TooltipContent side="bottom">Close panel</TooltipContent>
        </Tooltip>
      )}
    </div>
  );
  const dialog = (
    <ConfirmDialog
      open={discardFor !== null}
      onOpenChange={(open) => !open && setDiscardFor(null)}
      title="Discard unsaved changes?"
      description="This file has edits that are not saved. Going back to the file list discards them."
      confirmLabel="Discard"
      pending={false}
      onConfirm={() => {
        setDiscardFor(null);
        rightPanel.closeFile();
      }}
      testId="right-panel-discard"
    />
  );

  if (compact) {
    return (
      <>
        <Sheet open={state.open} onOpenChange={(open) => !open && rightPanel.close()}>
          <SheetContent
            side="right"
            showCloseButton={false}
            data-testid="right-panel-sheet"
            className="w-full gap-0 data-[side=right]:w-full data-[side=right]:sm:max-w-none"
          >
            <SheetTitle className="sr-only">Files and changes</SheetTitle>
            <SheetDescription className="sr-only">The task's files and changes</SheetDescription>
            {header}
            {body}
          </SheetContent>
        </Sheet>
        {dialog}
      </>
    );
  }
  return <DockedPanel open={state.open} width={state.width} header={header} body={body} dialog={dialog} />;
}

function DockedPanel({ open, width, header, body, dialog }: { open: boolean; width: number; header: React.ReactNode; body: React.ReactNode; dialog: React.ReactNode }) {
  const ref = useRef<HTMLElement>(null);
  // Content mounts on the first open and then stays: see the doc comment above.
  const [everOpened, setEverOpened] = useState(open);
  if (open && !everOpened) setEverOpened(true);
  const resize = useRightPanelResize({ panelRef: ref, width, onCommit: rightPanel.setWidth });
  // The drag writes the CSS var directly; a committed width (key press, restore) syncs it back.
  useEffect(() => {
    ref.current?.style.setProperty("--right-panel-width", `${width}px`);
  }, [width]);

  return (
    <>
      {/* The handle is a sibling of the aside, not inside it: the aside clips its overflow (the width animation), so a
          handle inside would keep only the sliver within the border. This zero-width box sits on the aside's left edge
          and the handle straddles the border, as the left sidebar's rail does. */}
      {open && (
        <div data-slot="right-panel-handle-anchor" className="relative z-20 h-full w-0 flex-none">
          <SidebarResizeHandle
            className="absolute inset-y-0 -left-1 w-2"
            data-testid="right-panel-resize-handle"
            aria-label="Resize panel"
            aria-valuenow={width}
            aria-valuemin={RIGHT_PANEL_MIN_WIDTH}
            aria-valuemax={RIGHT_PANEL_MAX_WIDTH}
            onDoubleClick={() => rightPanel.setWidth(RIGHT_PANEL_DEFAULT_WIDTH)}
            {...resize}
          />
        </div>
      )}
      <aside
        ref={ref}
        data-testid="right-panel"
        data-slot="right-panel"
        data-state={open ? "open" : "closed"}
        aria-label="Files and changes"
        aria-hidden={open ? undefined : true}
        inert={!open}
        style={{ "--right-panel-width": `${width}px` } as React.CSSProperties}
        className={cn(
          "relative h-full min-w-0 flex-none overflow-hidden bg-panel transition-[width] duration-200 ease-out data-[resizing=true]:transition-none motion-reduce:transition-none",
          open ? "w-(--right-panel-width) border-l" : "w-0",
        )}
      >
        {/* A fixed-width inner box: the panel's own width animates, its content is clipped and never reflowed. */}
        <div className="flex h-full w-(--right-panel-width) min-w-0 flex-col">
          {everOpened && (
            <>
              {header}
              {body}
            </>
          )}
        </div>
      </aside>
      {dialog}
    </>
  );
}

function PanelBody({
  client,
  task,
  events,
  chats,
  tab,
  hasGit,
  filePath,
  onLeaveFile,
}: {
  client: WsClientLike | null;
  task: Task;
  events?: DaemonEvents | null;
  chats: Chat[] | null;
  tab: RightPanelTab;
  hasGit: boolean;
  filePath: string | null;
  onLeaveFile: () => void;
}) {
  if (tab === "changes") {
    return (
      <div data-testid="right-panel-changes" className="min-h-0 min-w-0 flex-1">
        <DiffViewerPane client={client} task={task} events={events} chats={chats} />
      </div>
    );
  }
  if (filePath) {
    return (
      <div data-testid="right-panel-file" className="flex min-h-0 min-w-0 flex-1 flex-col">
        <div className="flex h-9 shrink-0 items-center border-b px-1">
          <Button variant="ghost" size="sm" data-testid="right-panel-back" onClick={onLeaveFile}>
            <Icons.back aria-hidden />
            Files
          </Button>
          {/* The editor's own header truncates the name hard in a narrow panel: say which file this is here too. */}
          <span data-testid="right-panel-file-path" title={filePath} className="min-w-0 flex-1 truncate pl-1 text-ui-sm text-foreground-muted">
            {filePath}
          </span>
        </div>
        <div className="min-h-0 flex-1">
          <FileEditorPane key={filePath} client={client} task={task} path={filePath} events={events} />
        </div>
      </div>
    );
  }
  return (
    <div data-testid="right-panel-files" className="min-h-0 min-w-0 flex-1">
      <FileExplorerPane
        client={client}
        task={task}
        onOpenFile={(path) => rightPanel.openFile(path)}
        onRevealInDiff={hasGit ? () => rightPanel.show("changes") : undefined}
        events={events}
      />
    </div>
  );
}
