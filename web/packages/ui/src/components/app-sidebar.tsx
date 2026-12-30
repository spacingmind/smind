import { taskHasGit, workspaceHasGit } from "@/lib/vcs";
import { useSidebarAutomationFilterStore } from "@/stores/sidebar-automation-filter-store";
import { useSidebarOtherClientsStore } from "@/stores/sidebar-other-clients-store";
import { useClientPrincipal } from "@/hooks/use-client-principal";
import { anyClientLabel, hasOtherClients, isOtherClients } from "@/lib/other-clients";
import { AutomationChip } from "@/components/automations/automation-chip";
import {
  createContext,
  memo,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from "react";

import { useCommands, usePalette } from "@/palette/palette-provider";
import type { Command } from "@/palette/commands";

import { useKeyboard } from "@/keyboard/keyboard-provider";
import { formatCombo } from "@/keyboard/shortcut-string";
import { SidebarQuickActions } from "@/components/sidebar-quick-actions";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import { useProfileList } from "@/hooks/use-profiles";
import { useWorkspaceTree } from "@/hooks/use-workspace-tree";
import { NEW_WORKSPACE_EVENT } from "@/lib/app-events";
import { Icons, pluginIconByName } from "@/lib/icons";
import { cn } from "@/lib/utils";
import type { WsClient } from "@/lib/ws-client";
import type {
  Task,
  TaskGit,
  TaskStatusEventPayload,
  Workspace,
} from "@/lib/types";
import {
  searchTasks,
  type SpaceWithTasks,
  type TaskSearchResult,
  type WorkspaceWithTree,
} from "@/lib/workspace-tree";
import type { AttentionReason, TaskAttention, TaskRateLimit, TaskRunStatus } from "@/hooks/use-task-attention";
import { describeRateLimitReset } from "@/lib/rate-limit";
import { aggregateStatus, attentionDotStatus, primaryAttentionReason, runDotStatus, taskSlotSignal, workspaceMonogram, workspaceTasks } from "@/lib/sidebar-signal";
import { attentionRollup, nestTasks, type TaskNode } from "@/lib/task-tree";
import { sidebarTreeActions, type TreeActionAvailability } from "@/lib/task-tree-actions";
import { ArchiveFinishedDialog, StopTreeDialog } from "@/components/tree-action-dialogs";
import { formatRelativeTime, formatRelativeTimeShort } from "@/lib/relative-time";
import { useWorkspaceTaskGit } from "@/hooks/use-task-git";
import { useArchivedTasks } from "@/hooks/use-archive";
import { ArchivedTaskList } from "@/components/archived-tasks";
import { GitBranchLine } from "@/components/git/git-branch-line";
import { GitTokens } from "@/components/git/git-tokens";
import { SidebarGitGlyph } from "@/components/git/sidebar-git-glyph";
import { useAttentionNotifications, useStalledNotifications } from "@/hooks/use-attention-notifications";
import { useNotificationPermission } from "@/hooks/use-notification-permission";
import { useNotificationSoundPreference } from "@/hooks/use-notification-sound-preference";
import { usePinnedTasks } from "@/hooks/use-pinned-tasks";
import { useUsagePreferences } from "@/hooks/use-usage-preferences";
import { useCollapsedTasks } from "@/hooks/use-collapsed-tasks";
import { useCollapsedNodes, type CollapsedNodes } from "@/hooks/use-collapsed-nodes";
import { useRowActive } from "@/hooks/use-row-active";
import { useIsMobile } from "@/hooks/use-mobile";
import { useSidebarGroupMode } from "@/hooks/use-sidebar-group-mode";
import { usePluginPanels } from "@/hooks/use-plugin-panels";
import { describeTaskStatus } from "@/lib/task-status-label";
import { groupTasksByStatus, type StatusGroup } from "@/lib/sidebar-status-groups";
import { groupTasksByStage, type StageGroup } from "@/lib/sidebar-stage-groups";
import type { ConnectionStatus } from "@/lib/reconnect";
import { UsageSidebarItem } from "@/components/account-usage/usage-sidebar-item";
import { SidebarFooterActions } from "@/components/sidebar-footer";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { StatusDot, type StatusDotStatus } from "@/components/ui/status-dot";
import {
  ArchiveTaskDialog,
  CreateSpaceDialog,
  CreateTaskDialog,
  DeleteSpaceDialog,
  DeleteWorkspaceDialog,
} from "@/components/crud-dialogs";
import { AddProjectDialog } from "@/components/add-project/add-project-dialog";
import { SetupBadge } from "@/components/task-setup";
import { WorkspaceScriptsDialog } from "@/components/workspace-scripts-dialog";
import { Button } from "@/components/ui/button";
import { TooltipProvider } from "@/components/ui/tooltip";
import { AppContextMenu } from "@/components/ui/app-context-menu";
import { MenuEntries, type MenuParts } from "@/components/ui/menu-entries";
import { rowMenu, taskRowMenu, workspaceRowItems, type RowMenuItem } from "@/lib/menu-models";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { EmptyState } from "@/components/ui/empty-state";
import { FadeText } from "@/components/ui/fade-text";
import { MENU_CLOSE_INSTANT } from "@/lib/menu-item-disabled";
import { HoverCard, HoverCardContent, HoverCardTrigger } from "@/components/ui/hover-card";
import { Input } from "@/components/ui/input";
import { ScrollArea } from "@/components/ui/scroll-area";
import { toast } from "@/components/ui/toast";
import { offerPermissionSetup } from "@/components/settings/permission-setup-target";
import { useLocalPathActions, type LocalPathActions } from "@/hooks/use-local-path-actions";
import { useWindowState } from "@/hooks/use-window-state";
import { useToolSetOn } from "@/hooks/use-tools";
import { desktop, desktopOS, isDesktop } from "@/lib/platform";
import { TRAFFIC_LIGHT_CLUSTER_PX, hasTrafficLights, toggleZoneEndPx } from "@/lib/window-chrome";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  useSidebar,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
} from "@/components/ui/sidebar";

/**
 * Task rows indent by their own left padding, not by nesting margins on the
 * task-tree lists they live in (sidebar-polish S7): a row's hover/selected
 * highlight then spans its container's content box at every depth, and the
 * title keeps its width. A root task row starts flush with its container's
 * content box (ROW_INSET_PX = 0: the container's own `pl-1` is the inset),
 * plus the 12px chevron gutter (ROW_GUTTER_PX) ONLY when some root in the
 * same list has children -- reserved per list so a parent's chevron has room
 * and its siblings' dots stay in one column, but not spent on the (common)
 * flat list, where it cost ~12px of a ~110px title in a 256px sidebar
 * (real-app finding, 2026-10-12). The trade-off is accepted: a root title can
 * sit 12px apart between a list with a parent and one without (sibling spaces,
 * or the flat pinned/search/status views). Each level of the task tree adds
 * 10px (ROW_INDENT_PX).
 *
 * Container nesting is drawn differently (ZCode's workspace-grouped-tasks):
 * the expanded content of a WORKSPACE, SPACE (or "Ungrouped"), Pinned or
 * status-group header sits behind ONE subtle guide line under the parent
 * header's icon centre (CONTAINER_GUIDE_CLASS via ContainerContent), so
 * spaces read as nested under their workspace and tasks under their space;
 * rows inside keep their own padding, so their highlight spans from the
 * guide line to the sidebar's right edge. The task tree itself never
 * carries guide lines -- only per-row padding.
 */
const ROW_INSET_PX = 0;
const ROW_INDENT_PX = 10;
const ROW_GUTTER_PX = 12;
/** Where a depth-0 task row's status slot starts in a list where no row has children. */
const ROOT_PAD_PX = ROW_INSET_PX;
/** Where it starts in a list where some root has children, so the chevron has a gutter. */
const ROOT_PAD_WITH_PARENT_PX = ROW_INSET_PX + ROW_GUTTER_PX;

/**
 * Applied to every nested SidebarMenuSub: the list itself adds no indent,
 * margin or guide line -- rows carry their own. Container content lists
 * (ContainerContent) re-add exactly one guide line on top of this.
 */
const FLUSH_SUB = "mx-0 translate-x-0 gap-0.5 border-l-0 px-0 py-0.5";

/**
 * The one guide line a container's expanded content carries (ZCode's
 * TASK_GROUP_CONTENT_CLASS, narrowed from ml-4 + pl-2 = 25px so a 192px
 * sidebar keeps its title width): the line sits under the parent header's
 * icon centre (px-2 + half the 16px icon = 16px, hence ml-4) and content
 * pads 4px past it. The border colour is SidebarMenuSub's own subtle
 * border-sidebar-border -- only the width was zeroed by FLUSH_SUB.
 */
const CONTAINER_GUIDE_CLASS = "ml-4 border-l pl-1";

/** Stable empty fallback for AppSidebar's own `attention?: TaskAttention` (optional prop -- e.g. tests that don't wire one up) -- a literal `new Map()` inline would be a fresh reference every render, needlessly re-running useAttentionNotifications' effect. */
const EMPTY_ATTENTION: TaskAttention = new Map();

/** Stable empty fallback for the optional `runStatus` prop, for the same reason EMPTY_ATTENTION exists: a literal `new Map()` inline would re-run the row-signal memo every render. */
const EMPTY_RUN_STATUS: TaskRunStatus = new Map();

/** Stable empty fallback for the optional `unread` prop, same reasoning as EMPTY_RUN_STATUS. */
const EMPTY_UNREAD: ReadonlySet<number> = new Set();

/** Human-readable reason text for the task row's attention dot -- part of its accessible name, so the three reasons are distinguishable to a screen reader and not only by colour. */
const ATTENTION_LABEL: Record<AttentionReason, string> = {
  error: "a run failed",
  permission: "a permission is waiting",
  finished: "a run finished",
};

/**
 * Everything a sidebar row needs to draw its signal, in one context
 * rather than several props threaded through four levels of nesting
 * (AppSidebar -> WorkspaceItem -> SpaceItem -> SpaceLikeItem -> TaskRows).
 * A mount without live data -- a test, or a connection whose
 * events.subscribe failed -- renders the same rows with the signal slots
 * empty rather than throwing.
 */
interface RowSignal {
  attention?: TaskAttention;
  /** Live task.status overrides keyed by task id (see useStatusOverrides). */
  statusOverrides: Map<number, string>;
  /** Latest run status per task (see useTaskAttention). */
  runStatus: TaskRunStatus;
  /** Tasks whose latest run is rate limited (ADR-0041): their dot is warning, not danger, and the row says so. */
  rateLimit: TaskRateLimit;
  /** Per-task git state (see useWorkspaceTaskGit). */
  gitByTask: ReadonlyMap<number, TaskGit>;
  /** Task ids the user hasn't opened since their last attention-worthy event, or a manual "Mark unread" (AC2). */
  unread: ReadonlySet<number>;
  /** The task context menu's "Mark unread" action -- lives on the context (like the rest of this interface) rather than threaded as a prop through every intermediate row component. */
  onMarkUnread: (taskId: number) => void;
  /** Task ids pinned to the sidebar's Pinned section (AC4). */
  pinned: ReadonlySet<number>;
  /** Wall clock (ms), refreshed once a minute, so the rows' relative times age without every row owning a timer. */
  now: number;
  /** The task context menu's Pin/Unpin action. */
  onTogglePin: (taskId: number) => void;
}

const EMPTY_SIGNAL: RowSignal = {
  statusOverrides: new Map(),
  runStatus: new Map(),
  rateLimit: new Map(),
  gitByTask: new Map(),
  unread: new Set(),
  onMarkUnread: () => {},
  pinned: new Set(),
  now: 0,
  onTogglePin: () => {},
};

const RowSignalContext = createContext<RowSignal>(EMPTY_SIGNAL);

/** Persisted container expansion (S8), shared with the nested containers the same way as the row signal. */
const NODE_COLLAPSE_FALLBACK: CollapsedNodes = {
  collapsed: new Set(),
  isOpen: () => true,
  toggle: () => {},
  open: () => {},
};
const CollapsedNodesContext = createContext<CollapsedNodes>(NODE_COLLAPSE_FALLBACK);

function useNodeOpen(id: string, defaultOpen = true): [boolean, () => void] {
  const { isOpen, toggle } = useContext(CollapsedNodesContext);
  return [isOpen(id, defaultOpen), useCallback(() => toggle(id, defaultOpen), [toggle, id, defaultOpen])];
}

function useRowSignal(): RowSignal {
  return useContext(RowSignalContext);
}

/**
 * Live task.Status patching over the fetched tree: task.status
 * notifications (ADR 0005) update an override map in-memory; the tree
 * itself is only refetched on client change (reconnect) or event.dropped,
 * exactly as before. Overrides are cleared on either occasion so a
 * reconnect, or a resync after a dropped event, never shows a stale
 * override shadowing the freshly-fetched task.Status underneath it --
 * ADR 0005's queue is per-connection, not per-topic, so a drop can just as
 * well have swallowed a task.status this map would otherwise never
 * correct.
 */
function useStatusOverrides(client: WsClient | null, events: DaemonEvents | null): Map<number, string> {
  const [overrides, setOverrides] = useState<Map<number, string>>(new Map());

  useEffect(() => {
    setOverrides(new Map());
  }, [client]);

  useEffect(() => {
    if (!events) return;
    const offStatus = events.subscribe("task.status", (payload) => {
      const p = payload as Partial<TaskStatusEventPayload>;
      const taskId = p.taskId;
      const status = p.status;
      if (typeof taskId !== "number" || typeof status !== "string") return;
      setOverrides((prev) => {
        if (prev.get(taskId) === status) return prev;
        const next = new Map(prev);
        next.set(taskId, status);
        return next;
      });
    });
    const offDropped = events.subscribe("event.dropped", () => setOverrides(new Map()));
    return () => {
      offStatus();
      offDropped();
    };
  }, [events]);

  return overrides;
}

/**
 * Tree-wide data for PR-H11's tree actions: per-task availability of
 * "Archive finished sub-tasks" / "Stop all in tree" (computed once from the
 * full task list + run statuses, keyed only for tasks with live
 * descendants) and the handlers that open the two confirm dialogs. Carried
 * by context because the rows sit four component levels below AppSidebar
 * and none of the intermediates needs it.
 */
const TreeActionsContext = createContext<{
  availability: ReadonlyMap<number, TreeActionAvailability>;
  onArchiveFinished: (task: Task) => void;
  onStopTree: (task: Task) => void;
  /** Opens the New sub-task dialog under `task` (offered on every row, not only parents). */
  onNewSubTask: (task: Task) => void;
} | null>(null);

/** Which create/archive dialog a sidebar row has opened, if any. */
type CrudTarget =
  | { kind: "workspace" }
  | { kind: "space"; workspace: WorkspaceWithTree }
  | { kind: "task"; workspace: WorkspaceWithTree; spaceId: number | null }
  | { kind: "archive"; task: Task }
  | { kind: "subTask"; task: Task }
  | { kind: "archiveFinished"; task: Task }
  | { kind: "stopTree"; task: Task }
  | { kind: "scripts"; workspace: WorkspaceWithTree }
  | { kind: "deleteWorkspace"; workspace: WorkspaceWithTree }
  | { kind: "deleteSpace"; space: SpaceWithTasks };

export function AppSidebar({
  client,
  selectedTaskId = null,
  onSelectTask,
  attention,
  runStatus,
  rateLimit,
  unread,
  onMarkUnread,
  events,
  onTasksChange,
  onWorkspacesChange,
  onOpenSettings,
  onOpenInbox,
  onOpenAutomations,
  onOpenGoals,
  onOpenPluginPanel,
  connectionStatus = "connected",
  connectionStatusText,
  connectionDetail,
  onRetryConnect,
  onTaskCreated,
  headerActions,
  windowToggle = false,
}: {
  client: WsClient | null;
  /** The desktop shell's window-level toggle floats over this sidebar's top-left (`WindowSidebarToggle`): the expanded strip pads past it and the rail keeps an empty h-12 strip under it. */
  windowToggle?: boolean;
  /** Right end of the expanded top strip: the shell's sidebar toggle and update badge (ZCode's left zone). Absent while the sidebar is a rail or a sheet -- the main header hosts them then. */
  headerActions?: ReactNode;
  /** The currently-selected task's id, if any, so its row can render as active. */
  selectedTaskId?: number | null;
  /** Invoked with the full Task when a task row is clicked. */
  onSelectTask?: (task: Task) => void;
  /** Per-task attention badges (App.tsx's useTaskAttention) -- renders a dot on each row that has any reason. */
  attention?: TaskAttention;
  /** Per-task latest-run status (App.tsx's useTaskAttention, same hook) -- renders the row's leading run dot and feeds the container rows' aggregate. */
  runStatus?: TaskRunStatus;
  /** Per-task rate-limit detail for a latest run that hit a provider quota (same hook); absent = none. */
  rateLimit?: TaskRateLimit;
  /** Task ids the user hasn't opened since their last attention-worthy event (App.tsx's useUnreadTasks) -- bolds the row's title (AC2). */
  unread?: ReadonlySet<number>;
  /** Manual "Mark unread" override from the task's context menu (App.tsx's useUnreadTasks). */
  onMarkUnread?: (taskId: number) => void;
  /** The app's single-subscription event stream -- drives live task.status overrides. Optional so tests/mounts without it render as before. */
  events?: DaemonEvents | null;
  /**
   * Called with every task across the whole tree whenever the tree
   * changes. The shell needs a flat task list for things the sidebar
   * itself doesn't do -- `task.prev`/`task.next` shortcuts, the command
   * palette's task entries, restoring a task id from the URL -- and this
   * component is the one place that already fetches it. Optional: mounts
   * that don't care (every existing test) behave exactly as before.
   */
  onTasksChange?: (tasks: Task[]) => void;
  /** Called with the workspace list whenever the tree changes -- same rationale as onTasksChange, for the palette's workspace entries. */
  onWorkspacesChange?: (workspaces: Workspace[]) => void;
  /**
   * Opens the settings screen. Settings is a full-pane view owned by the
   * shell (App.tsx), so the sidebar just forwards the click -- see
   * SettingsScreen's doc comment for why the screen lives above this
   * component. The optional section id deep-links the screen (App.tsx's
   * settingsInitialSectionId) -- the Providers entry points pass
   * "providers".
   */
  onOpenSettings?: (sectionId?: string) => void;
  /** Opens the Human inbox (ADR-0045); the footer shows its unseen count. */
  onOpenInbox?: () => void;
  /** Opens the Automations page (ADR-0044) -- what the quick action and the palette entry do. */
  onOpenAutomations?: () => void;
  /** Opens the Goals page (#1575) -- what the Goals quick action and the palette entry do. */
  onOpenGoals?: () => void;
  /** Opens one of the active plugins' panels as a full page (ADR-0042) -- what a "Plugins" sidebar row opens. */
  onOpenPluginPanel?: (pluginId: string, panelId: string) => void;
  /** The daemon connection state and its human text (App.tsx's STATUS_LABEL / connect error) -- the footer's Host popover shows it. */
  connectionStatus?: ConnectionStatus;
  connectionStatusText?: string;
  /** The raw connect error (App.tsx), kept as the "Can't reach the daemon" row's tooltip; the readable cause is on the home notice. */
  connectionDetail?: string | null;
  /** Re-runs the daemon connection after the initial connect failed (App.tsx) -- the "Can't reach the daemon" row's Retry. */
  onRetryConnect?: () => void;
  /** A task was created through the New task dialog; falls back to `onSelectTask` (App uses it to also focus the composer). */
  onTaskCreated?: (task: Task) => void;
}) {
  const { workspaces: allWorkspaces, error, refresh } = useWorkspaceTree();
  // "Only workspaces added here" (issue 1142): on a daemon several clients share, hide the workspaces another client
  // added. The sidebar asks who it is only once some workspace carries a client label, and shows the toggle only when
  // something would be hidden; unlabelled workspaces are never hidden.
  const principal = useClientPrincipal(anyClientLabel(allWorkspaces));
  const otherClientsPresent = hasOtherClients(allWorkspaces, principal);
  const hideOtherClients = useSidebarOtherClientsStore((s) => s.value);
  const setHideOtherClients = useSidebarOtherClientsStore((s) => s.set);
  const workspaces = useMemo(
    () =>
      allWorkspaces === null || !hideOtherClients || !otherClientsPresent
        ? allWorkspaces
        : allWorkspaces.filter((ws) => !isOtherClients(ws, principal)),
    [allWorkspaces, hideOtherClients, otherClientsPresent, principal],
  );
  const statusOverrides = useStatusOverrides(client, events ?? null);
  const workspaceIds = useMemo(() => (workspaces ?? []).filter(workspaceHasGit).map((ws) => ws.ID), [workspaces]);
  const gitByTask = useWorkspaceTaskGit(workspaceIds);

  // Out-of-tab attention notifications (Item 4): every task across the
  // whole tree, flattened just far enough to label a Notification by
  // title -- this list changing (workspace/space/task fetch completing)
  // never itself fires anything; only a *new* attention reason while the
  // tab is hidden does, in the hook itself.
  // From every workspace, also those the "Only workspaces added here" filter hides, so pins and notifications of a
  // hidden workspace survive; the lists narrow through viewTasks.
  const allTasks = useMemo(
    () => (allWorkspaces ?? []).flatMap((ws) => [...ws.spaces.flatMap((sp) => sp.tasks), ...ws.ungroupedTasks]),
    [allWorkspaces],
  );
  // null until the tree's first successful load (workspaces !== null), so
  // an archived/deleted task can be pruned from `pinned` without the
  // tree's empty *initial* render wiping a persisted pin out before the
  // real fetch even lands -- see usePinnedTasks' own doc comment.
  const liveTaskIds = useMemo(
    () => (allWorkspaces === null ? null : new Set(allTasks.map((t) => t.ID))),
    [allWorkspaces, allTasks],
  );
  const { pinned, togglePin } = usePinnedTasks(liveTaskIds);
  // Collapsed-parent state for the tree view (PR-U1), pruned against the
  // same live set as pins. Default empty: every parent starts expanded so
  // a freshly loaded workspace shows its hierarchy rather than looking
  // mysteriously empty.
  const { collapsed, toggle: toggleCollapsed, expand: expandCollapsed } = useCollapsedTasks(liveTaskIds);
  // The task hierarchy for the tree view (PR-U1): built from ALL of the
  // workspace's tasks at once because the hierarchy trumps the space
  // grouping (plan Decision 2) -- a child nests under its parent even when
  // its own SpaceID differs, so per-space nesting would be wrong. Each
  // space bucket filters these roots back down to its own afterwards.
  // The "Started by automation" filter narrows everything the lists derive from; `allTasks` stays whole for pin pruning,
  // notifications and selection. A child whose parent was filtered out is an orphan, which nestTasks makes a root.
  const automationsOn = useToolSetOn("automations");
  // Without its button the filter could not be cleared, so it does not count while the set is off.
  const automationOnly = useSidebarAutomationFilterStore((s) => s.value) && automationsOn;
  const setAutomationOnly = useSidebarAutomationFilterStore((s) => s.set);
  const shownWorkspaceIds = useMemo(
    () => (workspaces === allWorkspaces || workspaces === null ? null : new Set(workspaces.map((ws) => ws.ID))),
    [workspaces, allWorkspaces],
  );
  const viewTasks = useMemo(
    () =>
      allTasks.filter(
        (t) =>
          (!automationOnly || t.automationId !== undefined) &&
          (shownWorkspaceIds === null || shownWorkspaceIds.has(t.WorkspaceID)),
      ),
    [allTasks, automationOnly, shownWorkspaceIds],
  );
  const taskForest = useMemo(() => nestTasks(viewTasks), [viewTasks]);
  const treeActionAvailability = useMemo(
    () => sidebarTreeActions(allTasks, runStatus ?? EMPTY_RUN_STATUS),
    [allTasks, runStatus],
  );
  // A selected task hidden under a collapsed parent must be revealed, or
  // the keyboard/palette "select task" flows would silently select
  // something the user cannot see. Only the collapsed ancestors on the
  // selected node's chain are expanded -- the user's other collapse
  // choices survive.
  useEffect(() => {
    if (selectedTaskId == null) return;
    const chain: number[] = [];
    const walk = (nodes: TaskNode[]): boolean => {
      for (const node of nodes) {
        if (node.task.ID === selectedTaskId) return true;
        chain.push(node.task.ID);
        if (walk(node.children)) return true;
        chain.pop();
      }
      return false;
    };
    if (!walk(taskForest)) return;
    const hidden = chain.filter((id) => collapsed.has(id));
    if (hidden.length > 0) expandCollapsed(hidden);
  }, [selectedTaskId, taskForest, collapsed, expandCollapsed]);
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 60_000);
    return () => window.clearInterval(id);
  }, []);
  // Which workspaces/spaces/Pinned/status groups the user has collapsed (S8).
  // Everything defaults open, so a new workspace or space needs no entry.
  const liveNodeIds = useMemo(
    () =>
      workspaces === null
        ? null
        : new Set(
            workspaces.flatMap((ws) => [`ws:${ws.ID}`, `ungrouped:${ws.ID}`, ...ws.spaces.map((sp) => `space:${sp.ID}`)]),
          ),
    [workspaces],
  );
  const nodes = useCollapsedNodes(liveNodeIds);
  const rowSignal = useMemo<RowSignal>(
    () => ({
      now,
      attention,
      statusOverrides,
      runStatus: runStatus ?? EMPTY_RUN_STATUS,
      rateLimit: rateLimit ?? EMPTY_SIGNAL.rateLimit,
      gitByTask,
      unread: unread ?? EMPTY_UNREAD,
      onMarkUnread: onMarkUnread ?? EMPTY_SIGNAL.onMarkUnread,
      pinned,
      onTogglePin: togglePin,
    }),
    [now, attention, statusOverrides, runStatus, rateLimit, gitByTask, unread, onMarkUnread, pinned, togglePin],
  );

  const pinnedTasks = useMemo(() => viewTasks.filter((t) => pinned.has(t.ID)), [viewTasks, pinned]);
  const { groupMode, setGroupMode } = useSidebarGroupMode();
  // The active plugins' sidebar entries (ADR-0042): one stable empty list
  // until they load or the daemon has none, so the group below simply
  // doesn't render.
  const pluginSidebarItems = usePluginPanels().sidebar;
  const stageGroups = useMemo(
    () =>
      groupTasksByStage(viewTasks, {
        attention: attention ?? EMPTY_ATTENTION,
        runStatus: runStatus ?? EMPTY_RUN_STATUS,
        gitByTask,
      }),
    [viewTasks, attention, runStatus, gitByTask],
  );
  // The name only says something when the view mixes workspaces.
  const workspaceNames = useMemo(
    () =>
      new Set(viewTasks.map((t) => t.WorkspaceID)).size > 1
        ? new Map((workspaces ?? []).map((ws) => [ws.ID, ws.Title || ws.Path]))
        : new Map<number, string>(),
    [workspaces, viewTasks],
  );
  const statusGroups = useMemo(
    () => groupTasksByStatus(viewTasks, attention ?? EMPTY_ATTENTION, runStatus ?? EMPTY_RUN_STATUS),
    [viewTasks, attention, runStatus],
  );
  // The pinned "Needs you" section (AC9) lists the status view's
  // needs-attention bucket in the default view too.
  const needsYouTasks = useMemo(() => statusGroups.find((g) => g.key === "needs-attention")?.tasks ?? [], [statusGroups]);
  const { permission: notificationPermission } = useNotificationPermission();
  const { enabled: notificationSoundEnabled } = useNotificationSoundPreference();
  const openNotifiedTask = useCallback(
    (taskId: number) => {
      const task = allTasks.find((t) => t.ID === taskId);
      if (task) onSelectTask?.(task);
    },
    [allTasks, onSelectTask],
  );
  useAttentionNotifications(
    attention ?? EMPTY_ATTENTION,
    allTasks,
    notificationPermission,
    openNotifiedTask,
    notificationSoundEnabled,
  );
  useStalledNotifications(events, notificationPermission, openNotifiedTask, notificationSoundEnabled);

  useEffect(() => {
    onTasksChange?.(allTasks);
  }, [allTasks, onTasksChange]);

  useEffect(() => {
    if (allWorkspaces) onWorkspacesChange?.(allWorkspaces);
  }, [allWorkspaces, onWorkspacesChange]);

  const { inSidebar: showUsageSummary } = useUsagePreferences();
  const [crud, setCrud] = useState<CrudTarget | null>(null);
  useEffect(() => {
    const open = () => setCrud({ kind: "workspace" });
    window.addEventListener(NEW_WORKSPACE_EVENT, open);
    return () => window.removeEventListener(NEW_WORKSPACE_EVENT, open);
  }, []);
  // The context value must be referentially stable: every task row reads
  // TreeActionsContext, so a fresh object (or fresh handlers) on each AppSidebar
  // render would re-render every row, defeating TaskRow's memo (see
  // app-sidebar-memo.test.tsx).
  const openArchiveFinished = useCallback((task: Task) => setCrud({ kind: "archiveFinished", task }), []);
  const openStopTree = useCallback((task: Task) => setCrud({ kind: "stopTree", task }), []);
  const openNewSubTask = useCallback((task: Task) => setCrud({ kind: "subTask", task }), []);
  const treeActions = useMemo(
    () => ({ availability: treeActionAvailability, onArchiveFinished: openArchiveFinished, onStopTree: openStopTree, onNewSubTask: openNewSubTask }),
    [treeActionAvailability, openArchiveFinished, openStopTree, openNewSubTask],
  );
  // One stable callback for every task row: an inline arrow here is a new
  // prop on each AppSidebar render, which defeats TaskRow's memo (opening a
  // dialog would re-render every row of a large tree).
  const archiveTask = useCallback((task: Task) => setCrud({ kind: "archive", task }), []);

  // One profile.list cache entry per connection (ADR-0032): the palette's "Use agent:" entries read the shared
  // cache, so a profile created in Settings reaches them without a
  // reconnect. Failures are an empty list.
  const profiles = useProfileList();

  // Runs live on this daemon: the footer's host switcher asks before leaving them.
  const liveRuns = useMemo(() => {
    let n = 0;
    for (const status of (runStatus ?? EMPTY_RUN_STATUS).values()) if (status === "running") n++;
    return n;
  }, [runStatus]);

  /**
   * Moving a task has no confirmation dialog (unlike archive/delete -- it's
   * reversible, just another move away), so it's a direct RPC call from the
   * dropdown rather than a CrudTarget. `refresh()` on success mirrors every
   * other mutation here (see useWorkspaceTree's doc comment): the daemon's
   * own task.updated event already splices the task into its new location,
   * but the acting client doesn't rely solely on its own events.subscribe
   * having succeeded.
   */
  const moveTask = useCallback(
    async (task: Task, spaceId: number | null) => {
      if (!client) return;
      try {
        await client.call("task.move", { id: task.ID, spaceId });
        refresh();
      } catch (err) {
        toast({
          variant: "error",
          title: `Couldn't move “${task.Title}”`,
          description: err instanceof Error ? err.message : String(err),
        });
      }
    },
    [client, refresh],
  );

  // Command-palette contributions for the dialogs this component owns.
  // Registered here rather than in App.tsx on purpose: the surface that
  // owns a dialog is the one that can open it, and `useCommands` is the
  // API that lets it contribute without either file importing the other
  // (docs/design.md §8).
  const goalsOn = useToolSetOn("goals");
  const paletteCommands = useMemo<Command[]>(() => {
    const commands: Command[] = [
      {
        id: "new-workspace",
        group: "Actions",
        title: "New workspace",
        keywords: ["create", "add", "project", "repo"],
        icon: "folderAdd",
        run: () => setCrud({ kind: "workspace" }),
      },
      {
        id: "accounts",
        group: "Actions",
        title: "Settings: Providers",
        keywords: ["providers", "accounts", "credentials", "api key"],
        icon: "credentials",
        run: () => onOpenSettings?.("providers"),
      },
      {
        id: "open-settings",
        group: "Settings",
        title: "Open settings",
        keywords: ["preferences", "options", "config"],
        action: "settings.open",
        icon: "settings",
        run: () => onOpenSettings?.(),
      },
      {
        id: "settings-agents",
        group: "Settings",
        title: "Settings: Profiles",
        keywords: ["profiles", "agents"],
        action: "settings.open",
        icon: "settings",
        run: () => window.dispatchEvent(new CustomEvent("smind:open-settings", { detail: { sectionId: "agents" } })),
      },
      {
        id: "open-automations",
        group: "Actions",
        title: "Open Automations",
        keywords: ["automation", "cron", "schedule", "ci", "rules"],
        icon: "automation",
        run: () => onOpenAutomations?.(),
      },
      {
        id: "open-goals",
        group: "Actions",
        title: "Open Goals",
        keywords: ["goal", "goals", "objective", "autopilot", "budget", "deadline"],
        icon: "goal",
        run: () => onOpenGoals?.(),
      },
      {
        id: "new-agent",
        group: "Settings",
        title: "New profile…",
        keywords: ["create", "profile", "agent"],
        icon: "agent",
        run: () => window.dispatchEvent(new CustomEvent("smind:open-settings", { detail: { sectionId: "agents" } })),
      },
    ];
    // Settings -> Hosts holds the saved connections (desktop), this daemon and the paired hosts, in every build.
    commands.push({
      id: "settings-hosts",
      group: "Settings",
      title: "Settings: Hosts",
      keywords: ["daemon", "server", "connection", "connections", "host", "hosts", "remote", "relay", "url", "install", "update", "restart", "version", "managed", "fleet", "devices", "tailscale"],
      icon: "host",
      run: () => window.dispatchEvent(new CustomEvent("smind:open-settings", { detail: { sectionId: "hosts" } })),
    });
    for (const [action, title] of [["model", "Choose model"], ["effort", "Cycle effort"]] as const) {
      commands.push({
        id: `composer-${action}`,
        group: "Composer",
        title,
        keywords: ["provider", "model", "reasoning", "thinking"],
        run: () => window.dispatchEvent(new CustomEvent("smind:composer-picker", { detail: action })),
      });
    }
    // "Use agent: <name>" seeds the active composer with that profile's
    // config, exactly as picking it from the composer's own picker does
    // (ADR-0014's client-side apply mechanism). Dispatched as a window
    // event because the composer is not a child of the sidebar -- the
    // shell would otherwise have to thread a ref through task panes for
    // this one interaction.
    for (const p of profiles) {
      commands.push({
        id: `use-agent-${p.ID}`,
        group: "Profiles",
        title: `Use profile: ${p.Name}`,
        keywords: ["agent", "profile", p.Provider],
        profile: { id: String(p.ID), name: p.Name },
        run: () => window.dispatchEvent(new CustomEvent("smind:use-agent", { detail: p })),
      });
    }
    // "New task" needs a workspace to create the task in. With exactly one
    // workspace the choice is unambiguous; with several, picking one for
    // the user would be a guess, so the entry is per workspace instead.
    for (const ws of workspaces ?? []) {
      commands.push({
        id: `new-task-${ws.ID}`,
        group: "Actions",
        title:
          (workspaces ?? []).length === 1
            ? "New task"
            : `New task in ${ws.Title || ws.Path}`,
        keywords: ["create", "add", ws.Title, ws.Path],
        icon: "newTask",
        run: () => setCrud({ kind: "task", workspace: ws, spaceId: null }),
      });
    }
    const off = [...(automationsOn ? [] : ["open-automations"]), ...(goalsOn ? [] : ["open-goals"])];
    return commands.filter((c) => !off.includes(c.id));
  }, [workspaces, profiles, onOpenSettings, onOpenAutomations, onOpenGoals, automationsOn, goalsOn]);
  useCommands("sidebar:actions", 5, paletteCommands);
  // Collapsed search (audit-agent-harness.md §3): a header action that
  // expands into a field. An outside click collapses it only while the
  // query is empty -- a typed query survives clicking away, because
  // dismissing someone's search by accident is worse than leaving a field
  // open. The tree's `expanded` set is never touched while searching, so
  // clearing the query restores exactly the expansion state it had.
  const { fullscreen } = useWindowState();
  const localPathActions = useLocalPathActions();
  const lights = isDesktop && hasTrafficLights(desktopOS, fullscreen);
  const [searchOpen, setSearchOpen] = useState(false);
  const [query, setQuery] = useState("");
  const searchRef = useRef<HTMLDivElement | null>(null);
  const searching = query.trim() !== "";

  useEffect(() => {
    if (!searchOpen) return;
    const onPointerDown = (e: MouseEvent) => {
      if (searchRef.current?.contains(e.target as Node)) return;
      setQuery((current) => {
        if (current.trim() === "") setSearchOpen(false);
        return current;
      });
    };
    document.addEventListener("mousedown", onPointerDown);
    return () => document.removeEventListener("mousedown", onPointerDown);
  }, [searchOpen]);

  const results = useMemo(() => searchTasks(workspaces ?? [], query), [workspaces, query]);

  const { setOpen: setPaletteOpen } = usePalette();
  const { bindings, isMac } = useKeyboard();
  const paletteCombo = bindings.find((b) => b.action === "palette.open")?.effectiveCombo;
  const searchShortcut = paletteCombo ? formatCombo(paletteCombo, isMac) : null;

  // Empty means no workspace at all: a filter that hides every one keeps the header, so its toggle can be turned off.
  const empty = !error && allWorkspaces !== null && allWorkspaces.length === 0;
  // The "Started by automation" filter matching nothing replaces the lists
  // with one quiet line, exactly as a no-match search does (empty containers
  // under it would read as tasks hiding).
  const automationEmpty = !empty && automationOnly && viewTasks.length === 0;

  return (
    <>
    <Sidebar collapsible="icon">
      {/*
       * Item 1 (collapsed dead space): the header renders two variants.
       * Expanded: wordmark left, theme/settings/accounts buttons right.
       * Icon-collapsed: a single centered stack of the same buttons --
       * previously the row merely hid its children
       * (`group-data-[collapsible=icon]:hidden`) while the row and its
       * padding kept occupying vertical space, leaving a phantom gap
       * under the rail. Rendering the buttons (rather than removing the
       * header) keeps every affordance reachable in collapsed mode.
       */}
      <SidebarHeader className="gap-0 p-0">
        <div
          data-testid="sidebar-expanded-header"
          // The sidebar's top strip is ZCode's "left zone": the same 48px as the
          // main header beside it, so logo and title share one centre line.
          // Desktop: it is also the window's title bar over the sidebar --
          // left-padded past the native traffic lights and the window-level
          // toggle (or just the lights in a compact sheet), draggable around
          // its buttons.
          data-tauri-drag-region={windowToggle || lights ? "deep" : undefined}
          className="@container/strip flex h-12 items-center gap-2 px-2 transition-[padding-left] duration-200 ease-out group-data-[collapsible=icon]:hidden motion-reduce:transition-none"
          style={
            windowToggle
              ? { paddingLeft: toggleZoneEndPx(desktopOS, fullscreen) }
              : lights
                ? { paddingLeft: TRAFFIC_LIGHT_CLUSTER_PX }
                : undefined
          }
        >
          <span
            data-testid="sidebar-logo"
            className="grid size-6 shrink-0 place-items-center rounded-md bg-foreground dark:size-5 dark:bg-transparent"
          >
            <img src="/logo.png" alt="" className="size-4 dark:size-5" />
          </span>
          {/* Past the lights/toggle zone (the query measures the strip's content box, i.e. what is left of the width after that padding) the strip can be too narrow for the wordmark: drop it then (rather than truncating to "s…"). */}
          <span
            className={cn(
              "min-w-0 flex-1 truncate text-ui-base font-semibold tracking-tight",
              (windowToggle || lights) && "hidden @min-[7rem]/strip:block",
            )}
          >
            sMind
          </span>
          {(windowToggle || lights) && <div className="min-w-0 flex-1 @min-[7rem]/strip:hidden" />}
          {headerActions && <div className="flex shrink-0 items-center gap-1">{headerActions}</div>}
        </div>
        {(windowToggle || lights) && (
          // Collapsed rail: an empty h-12 strip for the window-level toggle (and,
          // on macOS, the lights) to sit on, so the rail's icons start below
          // them. No border -- the main header's own border carries the line
          // across.
          <div
            data-testid="sidebar-rail-inset"
            data-tauri-drag-region
            className="hidden h-12 shrink-0 group-data-[collapsible=icon]:block"
          />
        )}
      </SidebarHeader>
      {!empty && workspaces !== null && (
        <SidebarQuickActions
          onNewWorkspace={() => setCrud({ kind: "workspace" })}
          onSearch={() => setPaletteOpen(true)}
          onAutomations={automationsOn ? () => onOpenAutomations?.() : undefined}
          onGoals={goalsOn && onOpenGoals ? () => onOpenGoals() : undefined}
          searchShortcut={searchShortcut}
        />
      )}
      {/*
       * Only the tree scrolls: SidebarContent stops being the scroller
       * (overflow-hidden) and the group/content chain is bounded
       * (min-h-0 flex-1), so the ScrollArea below gets a real height and the
       * "Workspaces" label row stays put above it. Left as the shadcn default
       * the label scrolled away with the list (real-app finding, 2026-10-12).
       */}
      <SidebarContent className="overflow-hidden">
        <SidebarGroup className="min-h-0 flex-1">
          <SidebarGroupLabel className="justify-between" ref={searchRef}>
            {searchOpen ? (
              <Input
                autoFocus
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key !== "Escape") return;
                  // Escape clears a query first and only closes an
                  // already-empty field, so one keystroke never loses
                  // both the search and what was typed into it.
                  if (query === "") setSearchOpen(false);
                  else setQuery("");
                }}
                placeholder="Search tasks"
                aria-label="Search tasks"
                data-testid="sidebar-search-input"
                className="h-6 rounded-md px-1.5 text-ui-sm"
              />
            ) : (
              <>
                <span>Task list</span>
                <span className="flex items-center">
                  {!empty && (
                    <SegmentedControl
                      label="Group tasks"
                      testId="sidebar-group-mode-control"
                      className="mr-1 p-px"
                      itemClassName="max-sm:min-h-9 max-sm:min-w-9"
                      value={groupMode}
                      onChange={setGroupMode}
                      options={[
                        { value: "tree", label: "Group by workspace", icon: <Icons.groupByWorkspace className="size-3.5" />, testId: "sidebar-group-mode-tree" },
                        { value: "status", label: "Group by status", icon: <Icons.groupByStatus className="size-3.5" />, testId: "sidebar-group-mode-status" },
                        { value: "stage", label: "Group by stage", icon: <Icons.groupByStage className="size-3.5" />, testId: "sidebar-group-mode-stage" },
                      ]}
                    />
                  )}
                  {!empty && automationsOn && (
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label="Started by automation"
                      title="Started by automation"
                      aria-pressed={automationOnly}
                      data-testid="sidebar-automation-filter"
                      className={cn(automationOnly && "bg-selected")}
                      onClick={() => setAutomationOnly(!automationOnly)}
                    >
                      <Icons.automation />
                    </Button>
                  )}
                  {!empty && otherClientsPresent && (
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label="Only workspaces added here"
                      title="Only workspaces added here"
                      aria-pressed={hideOtherClients}
                      data-testid="sidebar-other-clients-filter"
                      className={cn(hideOtherClients && "bg-selected")}
                      onClick={() => setHideOtherClients(!hideOtherClients)}
                    >
                      <Icons.host />
                    </Button>
                  )}
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label="Search tasks"
                    data-testid="sidebar-search-toggle"
                    className="mr-1"
                    onClick={() => setSearchOpen(true)}
                  >
                    <Icons.search />
                  </Button>
                </span>
              </>
            )}
          </SidebarGroupLabel>
          <SidebarGroupContent className="flex min-h-0 flex-1 flex-col">
            {/* The rail rows carry a name tooltip (SidebarMenuButton `tooltip`). */}
            <TooltipProvider>
            <ScrollArea className="min-h-0 flex-1 group-data-[collapsible=icon]:[&_[data-slot=scroll-area-scrollbar]]:hidden">
              <RowSignalContext.Provider value={rowSignal}>
              <TreeActionsContext.Provider value={treeActions}>
                <CollapsedNodesContext.Provider value={nodes}>
                <SidebarMenu className="@container/sb">
                  {error && <StatusRow icon={<Icons.error className="size-3.5" />} className="text-destructive" text={error} />}
                  {!error && workspaces === null && connectionStatus === "disconnected" && (
                    <StatusRow
                      icon={<Icons.error className="size-3.5" />}
                      text="Can't reach the daemon"
                      title={connectionDetail ?? undefined}
                      action={
                        onRetryConnect && (
                          <Button variant="outline" size="xs" className="ml-auto" onClick={onRetryConnect}>
                            Retry
                          </Button>
                        )
                      }
                    />
                  )}
                  {!error && workspaces === null && connectionStatus !== "disconnected" && (
                    <StatusRow icon={<Icons.spinner className="size-3.5 animate-spin" />} text="Loading workspaces…" />
                  )}
                  {empty && !searching && (
                    <>
                      <SidebarMenuItem>
                        <div className="flex items-center justify-between px-2 pt-2 text-ui-xs font-medium text-muted-foreground">
                          <span>Projects</span>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            aria-label="New workspace"
                            data-testid="sidebar-empty-add-workspace"
                            onClick={() => setCrud({ kind: "workspace" })}
                          >
                            <Icons.add />
                          </Button>
                        </div>
                        <div className="flex flex-col gap-2 px-2 pb-2">
                          <p className="text-ui-sm text-muted-foreground">No projects yet</p>
                          <Button
                            size="sm"
                            variant="outline"
                            className="w-fit"
                            data-testid="sidebar-empty-new-workspace-button"
                            onClick={() => setCrud({ kind: "workspace" })}
                          >
                            <Icons.add /> Add project
                          </Button>
                        </div>
                      </SidebarMenuItem>
                      <SidebarMenuItem>
                        <div className="px-2 pt-2 text-ui-xs font-medium text-muted-foreground">Tasks</div>
                        <p className="px-2 pb-2 text-ui-sm text-muted-foreground">No tasks yet</p>
                      </SidebarMenuItem>
                    </>
                  )}
                  {searching && (
                    <SearchResults
                      results={results}
                      query={query}
                      selectedTaskId={selectedTaskId}
                      onSelectTask={onSelectTask}
                      onArchiveTask={archiveTask}
                    />
                  )}
                  {!searching && groupMode !== "status" && needsYouTasks.length > 0 && (
                    <NeedsYouSection
                      tasks={needsYouTasks}
                      selectedTaskId={selectedTaskId}
                      onSelectTask={onSelectTask}
                      onArchiveTask={archiveTask}
                    />
                  )}
                  {!searching && pinnedTasks.length > 0 && (
                    <PinnedSection
                      tasks={pinnedTasks}
                      selectedTaskId={selectedTaskId}
                      onSelectTask={onSelectTask}
                      onArchiveTask={archiveTask}
                    />
                  )}
                  {!searching && workspaces !== null && workspaces.length === 0 && !empty && (
                    <p data-testid="sidebar-other-clients-empty" className="px-2 py-2 text-ui-sm text-muted-foreground">
                      Every workspace was added by another client
                    </p>
                  )}
                  {!searching && automationEmpty && (
                    <p data-testid="sidebar-automation-filter-empty" className="px-2 py-2 text-ui-sm text-muted-foreground">
                      No automation tasks
                    </p>
                  )}
                  {!searching && !automationEmpty && groupMode === "status" && (
                    <StatusGroupedList
                      groups={statusGroups}
                      selectedTaskId={selectedTaskId}
                      onSelectTask={onSelectTask}
                      onArchiveTask={archiveTask}
                    />
                  )}
                  {!searching && !automationEmpty && groupMode === "stage" && (
                    <StageGroupedList
                      groups={stageGroups}
                      workspaceNames={workspaceNames}
                      selectedTaskId={selectedTaskId}
                      onSelectTask={onSelectTask}
                      onArchiveTask={archiveTask}
                    />
                  )}
                  {!searching &&
                    !automationEmpty &&
                    groupMode === "tree" &&
                    workspaces?.map((ws) => (
                    <WorkspaceItem
                      key={ws.ID}
                      workspace={ws}
                      forest={taskForest.filter((n) => n.task.WorkspaceID === ws.ID)}
                      collapsed={collapsed}
                      onToggleCollapse={toggleCollapsed}
                      expanded={nodes.isOpen(`ws:${ws.ID}`)}
                      onToggleExpanded={() => nodes.toggle(`ws:${ws.ID}`)}
                      onAddSpace={() => setCrud({ kind: "space", workspace: ws })}
                      onAddTask={(spaceId) => setCrud({ kind: "task", workspace: ws, spaceId })}
                      onArchiveTask={archiveTask}
                      onMoveTask={moveTask}
                      onEditScripts={() => setCrud({ kind: "scripts", workspace: ws })}
                      onDeleteWorkspace={() => setCrud({ kind: "deleteWorkspace", workspace: ws })}
                      onDeleteSpace={(space) => setCrud({ kind: "deleteSpace", space })}
                      localPathActions={localPathActions}
                      selectedTaskId={selectedTaskId}
                      onSelectTask={onSelectTask}
                    />
                  ))}
                </SidebarMenu>
                </CollapsedNodesContext.Provider>
              </TreeActionsContext.Provider>
              </RowSignalContext.Provider>
            </ScrollArea>
            </TooltipProvider>
          </SidebarGroupContent>
        </SidebarGroup>

        {/*
         * Plugins (ADR-0042): one row per sidebar entry an active plugin
         * contributes, right above the footer. Hidden entirely (no label,
         * no empty padding) when the daemon offers none.
         */}
        {pluginSidebarItems.length > 0 && (
          <SidebarGroup>
            <SidebarGroupLabel>Plugins</SidebarGroupLabel>
            <SidebarGroupContent>
              <SidebarMenu>
                <TooltipProvider>
                  {pluginSidebarItems.map((item) => {
                    const ItemIcon = pluginIconByName(item.icon ?? "");
                    return (
                      <SidebarMenuItem key={`${item.plugin}:${item.id}`}>
                        <SidebarMenuButton
                          tooltip={item.title}
                          data-testid="sidebar-plugin-item"
                          data-plugin={item.plugin}
                          data-panel={item.opens}
                          onClick={() => onOpenPluginPanel?.(item.plugin, item.opens)}
                        >
                          <ItemIcon aria-hidden className="size-3.5 shrink-0 text-foreground-subtle" />
                          <span className="truncate">{item.title}</span>
                        </SidebarMenuButton>
                      </SidebarMenuItem>
                    );
                  })}
                </TooltipProvider>
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
        )}
      </SidebarContent>

      {/*
       * Footer (Paseo-style icon line): add workspace, usage, host (connection
       * + Providers/Agents health popover), help, theme, settings.
       */}
      <SidebarFooter className="p-0">
        <SidebarFooterActions
          rows={showUsageSummary ? <UsageSidebarItem client={client} events={events ?? null} /> : undefined}
          connectionStatus={connectionStatus}
          connectionStatusText={connectionStatusText}
          liveRuns={liveRuns}
                    onOpenSettings={onOpenSettings}
          onOpenInbox={onOpenInbox}
        />
      </SidebarFooter>
    </Sidebar>

      {/* Outside <Sidebar>: on mobile it is a Sheet that unmounts while closed. */}
      {client && (
        <>
          <AddProjectDialog
            client={client}
            open={crud?.kind === "workspace"}
            onOpenChange={(o) => !o && setCrud(null)}
            workspaces={workspaces ?? []}
            onProjectReady={(ws, how) => {
              if (how === "created") offerPermissionSetup(ws.ID);
              // Land on the new workspace expanded, even if a deleted
              // workspace's id is still persisted as collapsed, and bring
              // its row into view (C1 D6).
              nodes.open(`ws:${ws.ID}`);
              refresh();
              scrollWorkspaceIntoView(ws.ID);
            }}
            onStartTask={(ws) =>
              // A freshly created workspace has no tree yet; the New task
              // dialog only reads ID/Title/Path, and the next tree refresh
              // replaces this object.
              setCrud({ kind: "task", workspace: { ...ws, spaces: [], ungroupedTasks: [] }, spaceId: null })
            }
          />
          {crud?.kind === "space" && (
            <CreateSpaceDialog
              client={client}
              workspaceId={crud.workspace.ID}
              open
              onOpenChange={(o) => !o && setCrud(null)}
              onCreated={refresh}
            />
          )}
          {crud?.kind === "task" && (
            <CreateTaskDialog
              client={client}
              workspace={crud.workspace}
              spaces={crud.workspace.spaces}
              presetSpaceId={crud.spaceId}
              open
              onOpenChange={(o) => !o && setCrud(null)}
              onCreated={(task) => {
                (onTaskCreated ?? onSelectTask)?.(task);
                refresh();
              }}
            />
          )}
          {crud?.kind === "subTask" && (() => {
            const parent = crud.task;
            const workspace = allWorkspaces?.find((w) => w.ID === parent.WorkspaceID);
            return workspace ? (
              <CreateTaskDialog
                client={client}
                workspace={workspace}
                spaces={workspace.spaces}
                fixedSpaceId={parent.SpaceID}
                parent={parent}
                open
                onOpenChange={(o) => !o && setCrud(null)}
                onCreated={(task) => {
                  (onTaskCreated ?? onSelectTask)?.(task);
                  refresh();
                }}
                onStartedRemote={refresh}
              />
            ) : null;
          })()}
          {crud?.kind === "archive" && (
            <ArchiveTaskDialog
              client={client}
              task={crud.task}
              open
              onOpenChange={(o) => !o && setCrud(null)}
              onArchived={refresh}
            />
          )}
          {crud?.kind === "archiveFinished" && (
            <ArchiveFinishedDialog
              client={client}
              task={crud.task}
              open
              onOpenChange={(o) => !o && setCrud(null)}
              onArchived={refresh}
            />
          )}
          {crud?.kind === "stopTree" && (
            <StopTreeDialog
              client={client}
              task={crud.task}
              open
              onOpenChange={(o) => !o && setCrud(null)}
              onStopped={refresh}
            />
          )}
          {crud?.kind === "scripts" && (
            <WorkspaceScriptsDialog
              client={client}
              workspace={crud.workspace}
              open
              onOpenChange={(o) => !o && setCrud(null)}
              onSaved={refresh}
            />
          )}
          {crud?.kind === "deleteWorkspace" && (
            <DeleteWorkspaceDialog
              client={client}
              workspace={crud.workspace}
              spacesRemoved={crud.workspace.spaces.length}
              tasksRemoved={
                crud.workspace.spaces.reduce((sum, sp) => sum + sp.tasks.length, 0) +
                crud.workspace.ungroupedTasks.length
              }
              open
              onOpenChange={(o) => !o && setCrud(null)}
              onDeleted={refresh}
            />
          )}
          {crud?.kind === "deleteSpace" && (
            <DeleteSpaceDialog
              client={client}
              space={crud.space}
              tasksRemoved={crud.space.tasks.length}
              open
              onOpenChange={(o) => !o && setCrud(null)}
              onDeleted={refresh}
            />
          )}
        </>
      )}
    </>
  );
}

/**
 * The flat list a non-blank query replaces the tree with
 * (audit-agent-harness.md §3). Rows are the same TaskRows the tree
 * renders -- same status slot, same actions menu -- so a task
 * found by search behaves identically to one found by browsing; only the
 * grouping is gone.
 */
function SearchResults({
  results,
  query,
  selectedTaskId,
  onSelectTask,
  onArchiveTask,
}: {
  results: TaskSearchResult[];
  query: string;
  selectedTaskId: number | null;
  onSelectTask?: (task: Task) => void;
  onArchiveTask: (task: Task) => void;
}) {
  if (results.length === 0) {
    return (
      <SidebarMenuItem>
        <EmptyState
          testId="sidebar-search-empty"
          title="No matching tasks"
          description={`Nothing matches “${query.trim()}”`}
          className="py-6"
        />
      </SidebarMenuItem>
    );
  }

  return (
    <SidebarMenuItem data-testid="sidebar-search-results">
      <SidebarMenuSub className={FLUSH_SUB}>
        <TaskRows
          tasks={results.map((r) => r.task)}
          selectedTaskId={selectedTaskId}
          onSelectTask={onSelectTask}
          emptyText="No tasks"
          onArchiveTask={onArchiveTask}
        />
      </SidebarMenuSub>
    </SidebarMenuItem>
  );
}

/**
 * The Pinned section (AC4): every pinned task, flattened across
 * workspaces, above the regular tree -- same TaskRows the tree itself
 * uses, so a pinned row behaves identically to its counterpart in its own
 * workspace/space (a task appears in both places; pinning doesn't remove
 * it from where it normally lives). Whether the section is collapsed is
 * persisted too (sidebar-polish S8, id `pinned`).
 */
function PinnedSection({
  tasks,
  selectedTaskId,
  onSelectTask,
  onArchiveTask,
}: {
  tasks: Task[];
  selectedTaskId: number | null;
  onSelectTask?: (task: Task) => void;
  onArchiveTask: (task: Task) => void;
}) {
  const [open, toggleOpen] = useNodeOpen("pinned");
  const { active, rowProps } = useRowActive();

  return (
    <SidebarMenuItem data-testid="sidebar-pinned-section">
      <div {...rowProps}>
        <SidebarMenuButton
          onClick={toggleOpen}
          aria-expanded={open}
          data-testid="sidebar-pinned-section-header"
          className="rounded-lg"
        >
          <Icons.pin className={cn("size-3.5", active ? "text-foreground" : "text-foreground-subtle")} />
          <FadeText
            data-testid="container-title"
            className={cn("flex-initial text-ui-sm", active ? "text-foreground" : "text-foreground-subtle")}
          >
            Pinned
          </FadeText>
          <RowChevron open={open} />
        </SidebarMenuButton>
      </div>
      {open && (
        <ContainerContent kind="pinned">
          <TaskRows
            tasks={tasks}
            selectedTaskId={selectedTaskId}
            onSelectTask={onSelectTask}
            emptyText="No pinned tasks"
            onArchiveTask={onArchiveTask}
          />
        </ContainerContent>
      )}
    </SidebarMenuItem>
  );
}

/**
 * The pinned "Needs you" section (AC9): the tasks currently in the
 * needs-attention bucket, flattened above the workspaces in the default
 * tree view -- same TaskRows as everywhere else, so a row here is the same
 * row, with the same selection, as under its workspace (the task stays in
 * the tree too). Not rendered while searching; the status view keeps its
 * own bucket. Whether the section is collapsed is persisted like
 * PinnedSection's (sidebar-polish S8, id `needs-you`).
 */
function NeedsYouSection({
  tasks,
  selectedTaskId,
  onSelectTask,
  onArchiveTask,
}: {
  tasks: Task[];
  selectedTaskId: number | null;
  onSelectTask?: (task: Task) => void;
  onArchiveTask: (task: Task) => void;
}) {
  const [open, toggleOpen] = useNodeOpen("needs-you");
  const { active, rowProps } = useRowActive();

  return (
    <SidebarMenuItem data-testid="sidebar-needs-you-section">
      <div {...rowProps}>
        <SidebarMenuButton
          onClick={toggleOpen}
          aria-expanded={open}
          data-testid="sidebar-needs-you-section-header"
          className="rounded-lg"
        >
          <Icons.inbox className={cn("size-3.5", active ? "text-foreground" : "text-foreground-subtle")} />
          <FadeText
            data-testid="container-title"
            className={cn("flex-initial text-ui-sm", active ? "text-foreground" : "text-foreground-subtle")}
          >
            Needs you
          </FadeText>
          <RowChevron open={open} />
        </SidebarMenuButton>
      </div>
      {open && (
        <ContainerContent kind="pinned">
          <TaskRows
            tasks={tasks}
            selectedTaskId={selectedTaskId}
            onSelectTask={onSelectTask}
            emptyText=""
            onArchiveTask={onArchiveTask}
          />
        </ContainerContent>
      )}
    </SidebarMenuItem>
  );
}

/**
 * The group-by-status view (AC6): one collapsible bucket per
 * lib/sidebar-status-groups.ts group, each rendering its tasks through the
 * same TaskRows the tree view uses -- replaces the workspace/space tree
 * entirely while active (Pinned stays above either view, per app-sidebar's
 * render order). Each bucket's open/closed state is persisted like
 * PinnedSection's (sidebar-polish S8, id `status:<key>`).
 */
function StatusGroupedList({
  groups,
  selectedTaskId,
  onSelectTask,
  onArchiveTask,
}: {
  groups: StatusGroup[];
  selectedTaskId: number | null;
  onSelectTask?: (task: Task) => void;
  onArchiveTask: (task: Task) => void;
}) {
  return (
    <>
      {groups.map((group) => (
        <StatusGroupItem
          key={group.key}
          group={group}
          selectedTaskId={selectedTaskId}
          onSelectTask={onSelectTask}
          onArchiveTask={onArchiveTask}
        />
      ))}
    </>
  );
}

function StatusGroupItem({
  group,
  selectedTaskId,
  onSelectTask,
  onArchiveTask,
}: {
  group: StatusGroup;
  selectedTaskId: number | null;
  onSelectTask?: (task: Task) => void;
  onArchiveTask: (task: Task) => void;
}) {
  const [open, toggleOpen] = useNodeOpen(`status:${group.key}`);
  const { active, rowProps } = useRowActive();

  return (
    <SidebarMenuItem data-testid="sidebar-status-group" data-status-group={group.key}>
      <div {...rowProps}>
        <SidebarMenuButton
          onClick={toggleOpen}
          aria-expanded={open}
          data-testid="sidebar-status-group-header"
          className="rounded-lg"
        >
          <FadeText
            data-testid="container-title"
            className={cn("flex-initial text-ui-sm", active ? "text-foreground" : "text-foreground-subtle")}
          >
            {group.label}
          </FadeText>
          <RowChevron open={open} />
          {/* A pill, as in ZCode's group headers (TASK_GROUP_COUNT_BADGE_CLASS). */}
          <span
            data-testid="status-group-count"
            className="ml-auto inline-flex min-w-5 shrink-0 items-center justify-center rounded-full bg-tag/50 px-1.5 py-0.5 text-ui-sm font-medium leading-none text-foreground-subtle"
          >
            {group.tasks.length}
          </span>
        </SidebarMenuButton>
      </div>
      {open && (
        <ContainerContent kind="status">
          <TaskRows
            tasks={group.tasks}
            selectedTaskId={selectedTaskId}
            onSelectTask={onSelectTask}
            emptyText="No tasks"
            onArchiveTask={onArchiveTask}
          />
        </ContainerContent>
      )}
    </SidebarMenuItem>
  );
}

/**
 * The group-by-stage view: Working / Ready to review / Done / Idle buckets
 * (lib/sidebar-stage-groups.ts), modelled on StatusGroupedList. Done starts
 * collapsed (its expand is persisted as `expanded:stage:done`); every row also
 * names its workspace, since this view drops the workspace headers.
 */
function StageGroupedList({
  groups,
  workspaceNames,
  selectedTaskId,
  onSelectTask,
  onArchiveTask,
}: {
  groups: StageGroup[];
  workspaceNames: ReadonlyMap<number, string>;
  selectedTaskId: number | null;
  onSelectTask?: (task: Task) => void;
  onArchiveTask: (task: Task) => void;
}) {
  return (
    <>
      {groups.map((group) => (
        <StageGroupItem
          key={group.key}
          group={group}
          workspaceNames={workspaceNames}
          selectedTaskId={selectedTaskId}
          onSelectTask={onSelectTask}
          onArchiveTask={onArchiveTask}
        />
      ))}
    </>
  );
}

function StageGroupItem({
  group,
  workspaceNames,
  selectedTaskId,
  onSelectTask,
  onArchiveTask,
}: {
  group: StageGroup;
  workspaceNames: ReadonlyMap<number, string>;
  selectedTaskId: number | null;
  onSelectTask?: (task: Task) => void;
  onArchiveTask: (task: Task) => void;
}) {
  const [open, toggleOpen] = useNodeOpen(`stage:${group.key}`, group.key !== "done");
  const { active, rowProps } = useRowActive();

  return (
    <SidebarMenuItem data-testid="sidebar-stage-group" data-stage-group={group.key}>
      <div {...rowProps}>
        <SidebarMenuButton
          onClick={toggleOpen}
          aria-expanded={open}
          data-testid="sidebar-stage-group-header"
          className="rounded-lg"
        >
          <FadeText
            data-testid="container-title"
            className={cn("flex-initial text-ui-sm", active ? "text-foreground" : "text-foreground-subtle")}
          >
            {group.label}
          </FadeText>
          <RowChevron open={open} />
          <span
            data-testid="stage-group-count"
            className="ml-auto inline-flex min-w-5 shrink-0 items-center justify-center rounded-full bg-tag/50 px-1.5 py-0.5 text-ui-sm font-medium leading-none text-foreground-subtle"
          >
            {group.tasks.length}
          </span>
        </SidebarMenuButton>
      </div>
      {open && (
        <ContainerContent kind="stage">
          <TaskRows
            tasks={group.tasks}
            selectedTaskId={selectedTaskId}
            onSelectTask={onSelectTask}
            emptyText="No tasks"
            onArchiveTask={onArchiveTask}
            workspaceNames={workspaceNames}
          />
        </ContainerContent>
      )}
    </SidebarMenuItem>
  );
}

function StatusRow({
  icon,
  text,
  title,
  className,
  action,
}: {
  icon?: ReactNode;
  text: string;
  /** Tooltip for the row (the raw connect error). */
  title?: string;
  className?: string;
  action?: ReactNode;
}) {
  return (
    <SidebarMenuItem>
      <div title={title} className={cn("flex items-center gap-2 px-2 py-1.5 text-ui-sm text-muted-foreground", className)}>
        {icon}
        <span className="min-w-0 flex-1">{text}</span>
        {action}
      </div>
    </SidebarMenuItem>
  );
}

/**
 * The expanded content of a container header (workspace, space, "Ungrouped",
 * Pinned, status group): the same flush list as the task tree, plus ONE
 * subtle guide line under the parent header's icon (CONTAINER_GUIDE_CLASS)
 * so the content reads as nested under that header. Workspace headers
 * themselves still span the full sidebar width; only their content is
 * inset. Carries a stable testid so tests can tell container content apart
 * from the flush task-tree lists.
 */
function ContainerContent({ kind, children }: { kind: string; children: ReactNode }) {
  // A space's (or "Ungrouped") content carries NO guide of its own at any
  // width: the workspace's guide already frames it, and a second ~21px level
  // left a depth-0 title ~88px from the edge of a 256px sidebar -- ~110px of
  // title, so nearly every real title was cut. Tasks stay flush under the space
  // header and rely on its icon/weight to read as nested (their status dots
  // line up under the header's icon).
  const isSpaceLike = kind === "space" || kind === "ungrouped" || kind === "archived";
  return (
    <SidebarMenuSub
      data-testid="sidebar-container-content"
      data-container-kind={kind}
      className={cn(FLUSH_SUB, !isSpaceLike && CONTAINER_GUIDE_CLASS)}
    >
      {children}
    </SidebarMenuSub>
  );
}

/**
 * The one chevron every container header (workspace, space, Pinned, status
 * group) uses, so they cannot drift apart (sidebar-polish S5): same size, the
 * same muted colour, and always directly after the title -- where ZCode's
 * group headers put it (workspace-grouped-tasks/types.ts) -- never pushed to
 * the far edge where the row's own actions live.
 */
function RowChevron({ open }: { open: boolean }) {
  return (
    <Icons.chevronRight
      data-testid="row-chevron"
      aria-hidden="true"
      className={cn("size-3.5 shrink-0 text-foreground-subtlest transition-transform", open && "rotate-90")}
    />
  );
}

/**
 * The "⋯" menu shared by workspace and space rows. Mounted by the caller only
 * while its row is hovered/focused/menu-open (use-row-active.ts); `onOpenChange`
 * is how the row learns its menu is open so it stays mounted.
 */
/** One entry of a workspace/space row menu. `fadeOut` keeps the menu's exit animation for items that do not open a dialog. */

/** Desktop only: asks the shell for the task's own window (one per task; an existing one is focused). The shell's refusal (the window cap) is shown as is. */
function openTaskInNewWindow(task: Task): void {
  void desktop.windowOpenTask(task.ID).catch((err: unknown) => {
    toast({ variant: "error", title: "Could not open a new window", description: err instanceof Error ? err.message : undefined });
  });
}

function RowMenu({
  items,
  triggerProps,
  onOpenChange,
}: {
  items: RowMenuItem[];
  /** Extra DOM attributes (data-testid, data-*-id) so callers can disambiguate this shared trigger's otherwise-identical "Row actions" label between workspace and space rows. */
  triggerProps?: Record<string, string | number>;
  onOpenChange?: (open: boolean) => void;
}) {
  // An item that opens a dialog closes the menu with no exit animation (the
  // task rows' rule, MENU_CLOSE_INSTANT): the menu's fade-out would otherwise
  // overlap the dialog's fade-in and ghost through the overlay.
  const [instantClose, setInstantClose] = useState(false);
  return (
    <DropdownMenu
      onOpenChange={(open) => {
        if (open) setInstantClose(false);
        onOpenChange?.(open);
      }}
    >
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon-sm" aria-label="Row actions" className="size-5 p-0" {...triggerProps}>
          <Icons.more />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" side="right" className={instantClose ? MENU_CLOSE_INSTANT : undefined}>
        {items.map((item) => (
          <DropdownMenuItem
            key={item.label}
            disabled={item.enabled === false}
            onSelect={() => {
              if (item.fadeOut !== true) setInstantClose(true);
              item.onSelect();
            }}
          >
            {item.icon}
            {item.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * A container header's trailing action area: absolutely positioned on the
 * row's right edge, a fixed 20px box that is empty until the row is active, so
 * the ⋯ appearing never moves anything (and the button reserves the same space
 * with its own right padding, so the aggregate dot and chevron never sit under it).
 */
function RowActions({ children, wide = false }: { children: ReactNode; wide?: boolean }) {
  return (
    <span
      className={cn(
        "absolute inset-y-0 right-1 flex items-center justify-end gap-0.5 group-data-[collapsible=icon]:hidden",
        wide ? "w-11" : "w-5",
      )}
    >
      {children}
    </span>
  );
}

/** The "+" on a workspace or space row: a new task in it. Mounted with the row's hover/focus actions, so it is also in the tab order while the row has focus. */
function AddTaskButton({ label, onClick, testId, id }: { label: string; onClick: () => void; testId: string; id: number }) {
  return (
    <Button
      variant="ghost"
      size="icon-sm"
      aria-label={label}
      title={label}
      className="size-5 p-0"
      data-testid={testId}
      data-id={id}
      onClick={(e) => {
        e.stopPropagation();
        onClick();
      }}
    >
      <Icons.add />
    </Button>
  );
}

/**
 * Scrolls the workspace's row into view after the Add-project dialog lands on
 * it (C1 D6): the row only exists once the tree's refresh has rendered, so
 * retry on animation frames -- at most ~20 -- and then give up silently:
 * scrolling is a courtesy to the person, never an error.
 */
function scrollWorkspaceIntoView(workspaceId: number): void {
  const selector = `[data-testid="sidebar-workspace-row"][data-workspace-id="${workspaceId}"]`;
  let frames = 0;
  const find = () => {
    const row = document.querySelector<HTMLElement>(selector);
    if (row) {
      row.scrollIntoView({ block: "nearest" });
      return;
    }
    if (frames++ < 20) requestAnimationFrame(find);
  };
  requestAnimationFrame(find);
}

function WorkspaceItem({
  workspace,
  forest,
  collapsed,
  onToggleCollapse,
  expanded,
  onToggleExpanded,
  onAddSpace,
  onAddTask,
  onArchiveTask,
  onMoveTask,
  onEditScripts,
  onDeleteWorkspace,
  onDeleteSpace,
  localPathActions,
  selectedTaskId,
  onSelectTask,
}: {
  workspace: WorkspaceWithTree;
  /** This workspace's root TaskNodes (the caller already filtered the global forest by WorkspaceID). */
  forest: TaskNode[];
  /** Persisted collapsed-parent ids (PR-U1), threaded so TaskRows can render rollups on collapsed parents. */
  collapsed: ReadonlySet<number>;
  onToggleCollapse: (taskId: number) => void;
  expanded: boolean;
  onToggleExpanded: () => void;
  onAddSpace: () => void;
  onAddTask: (spaceId: number | null) => void;
  onArchiveTask: (task: Task) => void;
  onMoveTask: (task: Task, spaceId: number | null) => void;
  onEditScripts: () => void;
  onDeleteWorkspace: () => void;
  onDeleteSpace: (space: SpaceWithTasks) => void;
  /** Reveal / Open-in-editor for the workspace folder; null (items absent) unless the desktop app is on its local daemon. */
  localPathActions: LocalPathActions | null;
  selectedTaskId: number | null;
  onSelectTask?: (task: Task) => void;
}) {
  // A workspace with no spaces (today's common/default case, and every
  // workspace that existed before Space wiring) renders exactly as it did
  // before this change: a flat list of tasks directly under the
  // workspace, no "Ungrouped" heading noise.
  const flat = workspace.spaces.length === 0;
  const { attention, runStatus } = useRowSignal();
  const aggregate = aggregateStatus(workspaceTasks(workspace), attention, runStatus);
  const items = workspaceRowItems({
    path: workspace.Path,
    localPathActions,
    onAddTask: () => onAddTask(null),
    onAddSpace,
    onEditScripts,
    onDeleteWorkspace,
  });

  const { active, rowProps, setMenuOpen } = useRowActive();
  const [contextInstantClose, setContextInstantClose] = useState(false);
  const { state: sidebarState, setOpen: setSidebarOpen } = useSidebar();
  const name = workspace.Title || workspace.Path;
  const monogram = workspaceMonogram(workspace.Title || workspace.Path.split(/[\\/]/).filter(Boolean).pop() || "");
  const selectedHere = selectedTaskId !== null && workspaceTasks(workspace).some((t) => t.ID === selectedTaskId);
  // In the icon rail the row is only a badge, so a click opens the sidebar
  // and reveals this workspace's tasks rather than toggling a tree that is
  // not visible.
  const onRowClick = () => {
    if (sidebarState === "collapsed") {
      setSidebarOpen(true);
      if (!expanded) onToggleExpanded();
      return;
    }
    onToggleExpanded();
  };
  return (
    <SidebarMenuItem>
      <AppContextMenu
        entries={rowMenu(items)}
        onOpenChange={(open) => open && setContextInstantClose(false)}
        onDialogSelect={() => setContextInstantClose(true)}
        contentProps={{ "data-testid": "sidebar-workspace-context-menu", className: contextInstantClose ? MENU_CLOSE_INSTANT : undefined }}
      >
        {/*
          * The hover/focus scope is this wrapper -- the header line only --
          * not the li, which also contains the workspace's whole subtree.
          * It is also sticky (ZCode's grouped tasks): while the workspace's
          * tasks scroll the header stays pinned, until the next workspace's
          * header pushes it out (the li is its containing block). Space
          * headers pin just beneath it (top-8 = this header's h-8).
          */}
          <div className="sticky top-0 z-20 bg-sidebar" {...rowProps}>
            <SidebarMenuButton
              onClick={onRowClick}
              tooltip={name}
              aria-label={name}
              data-testid="sidebar-workspace-row"
              data-workspace-id={workspace.ID}
              aria-expanded={expanded}
              className={cn("rounded-lg", active && "pr-12")}
            >
              <Icons.workspace className="group-data-[collapsible=icon]:hidden" />
              <span
                data-testid="rail-monogram"
                data-selected={selectedHere || undefined}
                className={cn(
                  "relative -m-1 hidden size-6 shrink-0 items-center justify-center rounded-md bg-muted text-ui-xs font-semibold text-foreground group-data-[collapsible=icon]:flex",
                  selectedHere && "bg-selected ring-2 ring-sidebar-ring",
                )}
              >
                <span aria-hidden="true">{monogram}</span>
                {aggregate && (
                  <StatusDot
                    status={aggregate}
                    data-testid="rail-aggregate"
                    data-aggregate={aggregate}
                    className="absolute -right-0.5 -bottom-0.5 size-2 ring-2 ring-sidebar"
                  />
                )}
              </span>
              <FadeText
                data-testid="container-title"
                fade={active}
                className="flex-initial text-ui-base font-medium group-data-[collapsible=icon]:hidden"
              >
                {name}
              </FadeText>
              <span className="contents group-data-[collapsible=icon]:hidden">
                <RowChevron open={expanded} />
                <AggregateSlot
                  status={aggregate}
                  label={`${name} activity`}
                  className={active ? "invisible" : undefined}
                />
              </span>
            </SidebarMenuButton>
            <RowActions wide>
              {active && (
                <AddTaskButton
                  label={`New task in ${name}`}
                  testId="sidebar-workspace-add-task"
                  id={workspace.ID}
                  onClick={() => onAddTask(null)}
                />
              )}
              {active && (
                <RowMenu
                  items={items}
                  onOpenChange={setMenuOpen}
                  triggerProps={{
                    "data-testid": "sidebar-workspace-actions-trigger",
                    "data-workspace-id": workspace.ID,
                  }}
                />
              )}
            </RowActions>
          </div>
      </AppContextMenu>
      {expanded && (
        <ContainerContent kind="workspace">
          {flat ? (
            <TaskRows
              tasks={workspace.ungroupedTasks}
              nodes={forest.filter((n) => n.task.SpaceID === null)}
              collapsed={collapsed}
              onToggleCollapse={onToggleCollapse}
              selectedTaskId={selectedTaskId}
              onSelectTask={onSelectTask}
              emptyText="No tasks"
              onArchiveTask={onArchiveTask}
              spaces={workspace.spaces}
              onMoveTask={onMoveTask}
            />
          ) : (
            <>
              {workspace.spaces.map((space) => (
                <SpaceItem
                  key={space.ID}
                  space={space}
                  spaces={workspace.spaces}
                  forest={forest}
                  collapsed={collapsed}
                  onToggleCollapse={onToggleCollapse}
                  selectedTaskId={selectedTaskId}
                  onSelectTask={onSelectTask}
                  onAddTask={onAddTask}
                  onArchiveTask={onArchiveTask}
                  onMoveTask={onMoveTask}
                  onDeleteSpace={onDeleteSpace}
                />
              ))}
              {workspace.ungroupedTasks.length > 0 && (
                <SpaceLikeItem
                  nodeId={`ungrouped:${workspace.ID}`}
                  title="Ungrouped"
                  tasks={workspace.ungroupedTasks}
                  nodes={forest.filter((n) => n.task.SpaceID === null)}
                  collapsed={collapsed}
                  onToggleCollapse={onToggleCollapse}
                  selectedTaskId={selectedTaskId}
                  onSelectTask={onSelectTask}
                  onArchiveTask={onArchiveTask}
                  spaces={workspace.spaces}
                  onMoveTask={onMoveTask}
                />
              )}
            </>
          )}
          <ArchivedItem workspaceId={workspace.ID} />
        </ContainerContent>
      )}
    </SidebarMenuItem>
  );
}

/**
 * A workspace's archived tasks (ADR-0039 §9): a collapsible "Archived (n)" row below its tasks, closed by default,
 * with Restore per task. Absent while there is nothing archived, so a workspace with no history shows nothing extra.
 */
function ArchivedItem({ workspaceId }: { workspaceId: number }) {
  const tasks = useArchivedTasks(workspaceId, true);
  const [open, setOpen] = useState(false);
  const { active, rowProps } = useRowActive();
  if (!tasks || tasks.length === 0) return null;
  return (
    <SidebarMenuSubItem data-testid="sidebar-archived" data-workspace-id={workspaceId}>
      <div {...rowProps}>
        <SidebarMenuSubButton asChild className="h-8 w-full translate-x-0 gap-2 rounded-lg">
          <button type="button" onClick={() => setOpen((v) => !v)} aria-expanded={open} data-testid="sidebar-archived-header">
            <Icons.archive className={cn("size-3.5", active ? "text-foreground" : "text-foreground-subtle")} />
            <FadeText
              data-testid="container-title"
              className={cn("flex-initial text-ui-sm", active ? "text-foreground" : "text-foreground-subtle")}
            >
              Archived ({tasks.length})
            </FadeText>
            <RowChevron open={open} />
          </button>
        </SidebarMenuSubButton>
      </div>
      {open && (
        <ContainerContent kind="archived">
          <ArchivedTaskList tasks={tasks} />
        </ContainerContent>
      )}
    </SidebarMenuSubItem>
  );
}

function SpaceItem({
  space,
  spaces,
  forest,
  collapsed,
  onToggleCollapse,
  selectedTaskId,
  onSelectTask,
  onAddTask,
  onArchiveTask,
  onMoveTask,
  onDeleteSpace,
}: {
  space: SpaceWithTasks;
  /** Every space in the workspace (including this one), so its task rows can offer the others as move targets. */
  spaces: SpaceWithTasks[];
  /** This workspace's root TaskNodes; this space keeps the roots whose task.SpaceID matches it. */
  forest: TaskNode[];
  collapsed: ReadonlySet<number>;
  onToggleCollapse: (taskId: number) => void;
  selectedTaskId: number | null;
  onSelectTask?: (task: Task) => void;
  onAddTask: (spaceId: number | null) => void;
  onArchiveTask: (task: Task) => void;
  onMoveTask: (task: Task, spaceId: number | null) => void;
  onDeleteSpace: (space: SpaceWithTasks) => void;
}) {
  return (
    <SpaceLikeItem
      title={space.Title}
      tasks={space.tasks}
      nodes={forest.filter((n) => n.task.SpaceID === space.ID)}
      collapsed={collapsed}
      onToggleCollapse={onToggleCollapse}
      selectedTaskId={selectedTaskId}
      onSelectTask={onSelectTask}
      onArchiveTask={onArchiveTask}
      spaces={spaces}
      onMoveTask={onMoveTask}
      testId="sidebar-space-row"
      spaceId={space.ID}
      nodeId={`space:${space.ID}`}
      onAddTask={() => onAddTask(space.ID)}
      menuItems={[
        { label: "Add task", icon: <Icons.add />, onSelect: () => onAddTask(space.ID) },
        { label: "Delete space", icon: <Icons.delete />, onSelect: () => onDeleteSpace(space) },
      ]}
    />
  );
}

/**
 * Renders one collapsible second-level bucket (a real Space, or the
 * synthetic "Ungrouped" bucket for tasks with SpaceID === null) nested
 * inside a workspace's SidebarMenuSub, with its own tasks nested a level
 * further inside. SidebarMenuSub/-Item/-Button are plain ul/li/a wrappers
 * (see components/ui/sidebar.tsx), so nesting a second SidebarMenuSub
 * inside a SidebarMenuSubItem here is just ordinary nested-list markup.
 */
function SpaceLikeItem({
  title,
  tasks,
  nodes,
  collapsed,
  onToggleCollapse,
  selectedTaskId,
  onSelectTask,
  onArchiveTask,
  spaces,
  onMoveTask,
  menuItems,
  onAddTask,
  testId,
  spaceId,
  nodeId,
}: {
  title: string;
  /** A new task in this space: the "+" on the hovered row. Absent for the synthetic "Ungrouped" bucket. */
  onAddTask?: () => void;
  /** The bucket's own tasks, still used for the aggregate dot above the list. */
  tasks: Task[];
  /** The root TaskNodes this bucket renders (space-filtered by the caller); a nested child is never also a root here. */
  nodes?: TaskNode[];
  collapsed?: ReadonlySet<number>;
  onToggleCollapse?: (taskId: number) => void;
  selectedTaskId: number | null;
  onSelectTask?: (task: Task) => void;
  onArchiveTask: (task: Task) => void;
  /** Every space in the workspace, so each task row's "Move to space" submenu can list the others. */
  spaces: SpaceWithTasks[];
  onMoveTask: (task: Task, spaceId: number | null) => void;
  /** The ⋯ menu's items; absent for the synthetic "Ungrouped" bucket, which has nothing to add to or delete. */
  menuItems?: RowMenuItem[];
  /** Only set for a real Space (not the synthetic "Ungrouped" bucket, which has no Space to key on). */
  testId?: string;
  spaceId?: number;
  /** The id this bucket's open/closed state is persisted under (`space:<id>` / `ungrouped:<workspaceId>`). */
  nodeId: string;
}) {
  const [open, toggleOpen] = useNodeOpen(nodeId);
  const { attention, runStatus } = useRowSignal();
  const aggregate = aggregateStatus(tasks, attention, runStatus);

  const { active, rowProps, setMenuOpen } = useRowActive();

  return (
    <SidebarMenuSubItem>
      {/* Hover/focus scope: this header line only, not the li with the space's tasks (use-row-active.ts). */}
      <div className="sticky top-8 z-10 bg-sidebar" {...rowProps}>
        <SidebarMenuSubButton
          asChild
          className={cn("h-8 w-full translate-x-0 gap-2 rounded-lg", active && (onAddTask ? "pr-12" : "pr-7"))}
        >
          <button
            type="button"
            onClick={toggleOpen}
            aria-expanded={open}
            data-testid={testId}
            data-space-id={spaceId}
          >
            <Icons.space className={cn("size-3.5", active ? "text-foreground" : "text-foreground-subtle")} />
            <FadeText
              data-testid="container-title"
              fade={active}
              className={cn(
                "flex-initial text-ui-sm",
                active ? "text-foreground" : "text-foreground-subtle",
              )}
            >
              {title}
            </FadeText>
            <RowChevron open={open} />
            <AggregateSlot
              status={aggregate}
              label={`${title} activity`}
              className={active ? "invisible" : undefined}
            />
          </button>
        </SidebarMenuSubButton>
        {menuItems && (
          <RowActions wide={!!onAddTask}>
            {active && onAddTask && (
              <AddTaskButton
                label={`New task in ${title}`}
                testId="sidebar-space-add-task"
                id={spaceId ?? 0}
                onClick={onAddTask}
              />
            )}
            {active && (
              <RowMenu
                items={menuItems}
                onOpenChange={setMenuOpen}
                triggerProps={{
                  "data-testid": "sidebar-space-actions-trigger",
                  "data-space-id": spaceId ?? "",
                }}
              />
            )}
          </RowActions>
        )}
      </div>
      {open && (
        // One guide line under this header's icon; rows carry their own indent.
        <ContainerContent kind={spaceId != null ? "space" : "ungrouped"}>
          <TaskRows
            tasks={tasks}
            nodes={nodes}
            collapsed={collapsed}
            onToggleCollapse={onToggleCollapse}
            selectedTaskId={selectedTaskId}
            onSelectTask={onSelectTask}
            emptyText="No tasks"
            onArchiveTask={onArchiveTask}
            spaces={spaces}
            onMoveTask={onMoveTask}
          />
        </ContainerContent>
      )}
    </SidebarMenuSubItem>
  );
}

/**
 * The aggregate-activity dot a workspace or space row carries for the
 * tasks beneath it (audit-workbench.md §5's workspace status bucket), so a
 * collapsed container still says whether anything below it needs the
 * user. Always in the DOM at a fixed width, dot or no dot, so a container
 * row never reflows when something below it starts or finishes -- the
 * same reserved-slot rule the task row's attention dot follows (Item 2's
 * layout stability; refs/paseo/docs/design.md §11).
 */
function AggregateSlot({ status, label, className }: { status: StatusDotStatus | null; label: string; className?: string }) {
  return (
    <span data-testid="row-aggregate-slot" className={cn("ml-auto flex w-2.5 shrink-0 items-center justify-center", className)}>
      {status && <StatusDot status={status} data-testid="row-aggregate" data-aggregate={status} aria-label={label} />}
    </span>
  );
}

/**
 * The task row's hover card (AC5): branch, diff stat and last activity --
 * the fields the single-line row no longer prints (branch, tier, lifecycle
 * status) plus the diff stat and task.UpdatedAt, no more.
 * Deliberately no PR state: smind's wire types (lib/types.ts's Task) carry
 * no PR field at all yet, and the plan's Decisions are explicit that this
 * card shows "only data the web UI already has; don't invent data."
 */
function TaskHoverCardBody({
  task,
  git,
  status,
  tier,
  childCount,
  now,
  limitHint,
}: {
  task: Task;
  git?: TaskGit;
  status: string;
  tier: string | null;
  childCount: number;
  now: number;
  /** "Rate limited · resets 17:35" when the task's latest run hit a provider quota; null otherwise. */
  limitHint?: string | null;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <p className="truncate text-ui-base font-medium text-foreground">{task.Title}</p>
      {tier && (
        <p data-testid="task-tier" className="text-ui-sm text-muted-foreground">
          {tier}
          {childCount > 0 && ` · ${childCount} sub-task${childCount === 1 ? "" : "s"}`}
        </p>
      )}
      {taskHasGit(task) && (git?.branch?.name ?? task.Branch) && (
        <GitBranchLine
          branch={(git?.branch?.name ?? task.Branch)!}
          base={git?.base?.known || git?.base?.gone ? git.base.ref : undefined}
          gone={git?.base?.gone}
          stackedOn={git?.base?.parentBranch}
          testId="sidebar-task-branch"
        />
      )}
      {git && <GitTokens git={git} />}
      <p className="text-ui-sm text-muted-foreground">
        Last activity <span data-testid="task-hover-card-last-activity">{formatRelativeTime(task.UpdatedAt, now)}</span>
      </p>
      <p data-testid="sidebar-task-status" className="text-ui-sm text-muted-foreground">
        {status}
      </p>
      {limitHint && (
        <p data-testid="sidebar-task-rate-limit" className="text-ui-sm text-warning-text">
          {limitHint}
        </p>
      )}
    </div>
  );
}

/**
 * Arrow-key navigation between task rows (the sidebar tree's keyboard
 * contract, same as a WAI-ARIA tree): Down/Up move to the next/previous
 * visible row, Left collapses an expanded parent (or jumps from a child to
 * its parent), Right expands a collapsed parent (or steps into its first
 * child). Only rows that are in the DOM count as visible: a collapsed
 * parent's descendants are not rendered. Returns whether the key was handled.
 */
function handleTaskRowArrowKey(
  key: string,
  row: HTMLElement,
  parent: { hasChildren: boolean; isCollapsed: boolean; onToggle: () => void },
): boolean {
  if (!key.startsWith("Arrow")) return false;
  const rows = Array.from(
    row.closest('[data-sidebar="menu"]')?.querySelectorAll<HTMLElement>('[data-testid="sidebar-task-row"]') ?? [],
  );
  const index = rows.indexOf(row);
  if (index < 0) return false;
  const focusRow = (target: HTMLElement | undefined): boolean => {
    if (!target) return false;
    target.focus();
    return true;
  };
  switch (key) {
    case "ArrowDown":
      return focusRow(rows[index + 1]) || true;
    case "ArrowUp":
      return focusRow(rows[index - 1]) || true;
    case "ArrowLeft": {
      if (parent.hasChildren && !parent.isCollapsed) {
        parent.onToggle();
        return true;
      }
      const parentId = row.getAttribute("data-parent-task-id");
      return parentId ? focusRow(rows.find((r) => r.getAttribute("data-task-id") === parentId)) : false;
    }
    case "ArrowRight": {
      if (!parent.hasChildren) return false;
      if (parent.isCollapsed) {
        parent.onToggle();
        return true;
      }
      return focusRow(rows[index + 1]);
    }
    default:
      return false;
  }
}

/**
 * The task row itself. Memoized so that one task's attention/run status
 * changing (a new RowSignal context value) re-renders only TaskRows -- the
 * parent components don't depend on it -- and the per-row work below is
 * skipped for rows whose props are all referentially stable: each task's
 * entry in the maps comes from one parent memo, so an unrelated task's
 * change produces the same `undefined`/value this row saw last time.
 * `tier`/`childCount` come from the forest (flat lists have none, and so
 * skip the chip and the tier).
 */
const TaskRow = memo(function TaskRow({
  task,
  tier,
  childCount,
  padLeft,
  isCollapsed,
  onToggleCollapse,
  rollup,
  selectedTaskId,
  onSelectTask,
  onArchiveTask,
  spaces,
  onMoveTask,
  workspaceName,
}: {
  task: Task;
  /** "supervisor" | "leader" | "coder"; absent for an untiered root. Shown in the hover card and the row's aria-label, not on the row. */
  tier: string | null;
  /** Direct children; > 0 makes this row a parent (chevron + child-count chip). */
  childCount: number;
  /** The row's own left padding in px (see ROW_INSET_PX): where its status slot starts. */
  padLeft: number;
  isCollapsed: boolean;
  onToggleCollapse?: (taskId: number) => void;
  /** The collapsed-parent attention rollup (PR-U1), or null when there is nothing to show. */
  rollup: { reason: AttentionReason; count: number } | null;
  selectedTaskId: number | null;
  onSelectTask?: (task: Task) => void;
  onArchiveTask: (task: Task) => void;
  spaces?: SpaceWithTasks[];
  onMoveTask?: (task: Task, spaceId: number | null) => void;
  /** Quiet workspace name after the title (stage view only). */
  workspaceName?: string;
}) {
  const { attention, statusOverrides, runStatus, rateLimit, gitByTask, unread, onMarkUnread, pinned, onTogglePin, now } = useRowSignal();
  const isMobile = useIsMobile();
  const hasChildren = childCount > 0;
  const reason = primaryAttentionReason(attention?.get(task.ID));
  const runState = runStatus.get(task.ID);
  // ADR-0041: a latest run that hit a provider quota is still "error" for every rollup, but its dot is warning and the row says why.
  const signal = runState === "error" ? rateLimit.get(task.ID) : undefined;
  // Run failure classes: auth_expired / model_not_in_plan / transient_429 carry a `kind` and the action label; only a plan limit is "limited".
  const limited = signal && !signal.kind ? signal : undefined;
  const transient = signal?.kind === "transient_429";
  const limitHint = limited
    ? `Rate limited · ${describeRateLimitReset(limited.resetAt, new Date(now), limited.resetInferred)}`
    : signal?.kind && signal.label
      ? signal.label
      : null;
  const runDot = limited || transient ? "warning" : runDotStatus(runState);
  const git = taskHasGit(task) ? gitByTask.get(task.ID) : undefined;
  const isUnread = unread.has(task.ID);
  const slotSignal = taskSlotSignal(reason, runState, isUnread);
  const isTaskPinned = pinned.has(task.ID);
  const isSelected = task.ID === selectedTaskId;
  const status = describeTaskStatus({
    runState,
    limited: Boolean(limited),
    git,
    lifecycle: statusOverrides.get(task.ID) ?? task.Status,
    attentionReason: reason,
  });
  const branch = taskHasGit(task) ? (git?.branch?.name ?? task.Branch) : null;
  // Hover/focus/menu-open state lives on a wrapper around THIS row only. The
  // caller's li also contains this task's nested children list, so a CSS
  // group on the li would reveal every descendant's actions on one hover
  // (see use-row-active.ts).
  const { active, rowProps, setMenuOpen: setRowMenuOpen } = useRowActive();
  // The hover card must not sit on top of the row's menu (it hid the menu
  // entries' reasons) or pop up over the main pane right after clicking the
  // row to open the task (it covered controls like Retry at the left edge of
  // the timeline): suppress hover-open on click until the pointer leaves.
  const [hoverOpen, setHoverOpen] = useState(false);
  const suppressHoverRef = useRef(false);
  const clearHoverSuppression = () => {
    suppressHoverRef.current = false;
  };
  const [menuOpen, setMenuOpenState] = useState(false);
  const [instantClose, setInstantClose] = useState(false);
  const setMenuOpen = (open: boolean) => {
    setRowMenuOpen(open);
    setMenuOpenState(open);
    if (open) setInstantClose(false);
    // Forget a card that was open or pending when the menu opened, or it
    // would pop back up the moment the menu closes.
    if (open) setHoverOpen(false);
  };
  // On a narrow sidebar the ⋯ is overlaid on the row's right end (the time
  // slot is dropped there), where the child-count chip, rollup and setup badge
  // sit -- hide them while it shows rather than draw it over them.
  const hideForActions = active && "@max-[14rem]/sb:invisible";
  const treeActions = useContext(TreeActionsContext);
  const treeAvailability = treeActions?.availability.get(task.ID);
  const menuEntries = taskRowMenu(task, {
    spaces,
    onMoveTask,
    isPinned: isTaskPinned,
    isUnread,
    onTogglePin,
    onMarkUnread,
    onArchiveTask,
    onNewSubTask: treeActions ? () => treeActions.onNewSubTask(task) : undefined,
    onOpenInNewWindow: isDesktop ? () => openTaskInNewWindow(task) : undefined,
    tree: treeActions && treeAvailability
      ? {
          availability: treeAvailability,
          onArchiveFinished: () => treeActions.onArchiveFinished(task),
          onStopTree: () => treeActions.onStopTree(task),
        }
      : undefined,
  });
  const onRowKeyDown = (e: KeyboardEvent<HTMLButtonElement>) => {
    if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
    if (handleTaskRowArrowKey(e.key, e.currentTarget, { hasChildren, isCollapsed, onToggle: () => onToggleCollapse?.(task.ID) })) {
      e.preventDefault();
    }
  };
  // The row shows only title + status + time, so everything it no longer
  // prints (tier, branch, what the dot means) is spoken here instead.
  const rowLabel = [
    task.Title,
    tier && (hasChildren ? `${tier} with ${childCount} sub-task${childCount === 1 ? "" : "s"}` : tier),
    branch && `branch ${branch}`,
    slotSignal.kind === "attention" && `needs attention: ${ATTENTION_LABEL[slotSignal.reason]}`,
    slotSignal.kind === "run" && `latest run ${slotSignal.status}`,
    slotSignal.kind === "unread" && "unread",
    limitHint,
  ]
    .filter(Boolean)
    .join(", ");
  return (
    <AppContextMenu
      entries={menuEntries}
      onOpenChange={setMenuOpen}
      onDialogSelect={() => setInstantClose(true)}
      contentProps={{ "data-testid": "sidebar-task-context-menu", className: instantClose ? MENU_CLOSE_INSTANT : undefined }}
    >
        <div
          data-testid="sidebar-task-item"
          data-task-id={task.ID}
          className={cn(
            "relative flex min-w-0 items-center gap-1 rounded-lg pr-1 ring-sidebar-ring has-focus-visible:ring-2 has-focus-visible:ring-inset",
            isSelected ? "bg-selected" : active && "bg-hover",
            workspaceName ? "h-10" : "h-8",
          )}
          style={{ paddingLeft: padLeft }}
          {...rowProps}
        >
          {/*
           * Collapse chevron (PR-U1), on rows that have children, positioned
           * in the gutter left of the status slot (see ROW_GUTTER_PX). A
           * sibling of the row's select button, not a child: a button inside
           * a button is invalid HTML and breaks keyboard focus order.
           */}
          {hasChildren && (
            <button
              type="button"
              aria-label={(isCollapsed ? "Expand " : "Collapse ") + task.Title}
              aria-expanded={!isCollapsed}
              data-testid="task-collapse-toggle"
              onClick={() => onToggleCollapse?.(task.ID)}
              style={{ left: padLeft - ROW_GUTTER_PX - 6 }}
              className="absolute inset-y-0 flex w-6 items-center justify-center rounded-sm text-muted-foreground outline-hidden focus-visible:ring-2 focus-visible:ring-ring/50"
            >
              <Icons.chevronRight className={cn("size-3 transition-transform", !isCollapsed && "rotate-90")} />
            </button>
          )}
          <HoverCard
            openDelay={400}
            closeDelay={100}
            open={hoverOpen && !menuOpen}
            onOpenChange={(o) => setHoverOpen(o && !menuOpen && !modalDialogOpen() && !suppressHoverRef.current)}
          >
            <HoverCardTrigger asChild>
              <SidebarMenuSubButton
                asChild
                // The highlight lives on the wrapper (so the chevron sits inside
                // it too), not on the select button.
                className={cn(workspaceName ? "h-10" : "h-8", "min-w-0 flex-1 translate-x-0 gap-1.5 rounded-lg px-1 text-left focus-visible:ring-0 hover:bg-transparent active:bg-transparent data-active:bg-transparent")}
                isActive={isSelected}
              >
                <button
                  type="button"
                  aria-label={rowLabel}
                  aria-current={isSelected ? "true" : undefined}
                  onClick={() => {
                    suppressHoverRef.current = true;
                    setHoverOpen(false);
                    onSelectTask?.(task);
                  }}
                  onPointerLeave={clearHoverSuppression}
                  onMouseLeave={clearHoverSuppression}
                  onKeyDown={onRowKeyDown}
                  data-testid="sidebar-task-row"
                  data-task-id={task.ID}
                  data-parent-task-id={task.ParentTaskID ?? undefined}
                >
                  {/*
                   * The ONE leading status slot (sidebar-polish S3): always in the
                   * DOM at a constant width -- a signal arriving or clearing must
                   * not move the title (refs/paseo/docs/design.md §11) -- and it
                   * draws a single signal by priority (see taskSlotSignal). The
                   * attention reason, latest run status and unread state stay
                   * queryable on the slot itself even when a higher-priority
                   * signal is the one drawn. The reason is in the accessible name
                   * as well as the colour.
                   */}
                  <span
                    data-testid="task-status-slot"
                    data-slot-signal={slotSignal.kind}
                    data-attention-reason={reason ?? undefined}
                    data-run-status={runState}
                    data-unread={isUnread ? "true" : undefined}
                    className="flex w-2 shrink-0 items-center justify-center"
                  >
                    {slotSignal.kind === "attention" && (
                      <StatusDot
                        status={(limited || transient) && slotSignal.reason === "error" ? "warning" : attentionDotStatus(slotSignal.reason)}
                        data-testid="task-attention"
                        data-attention-reason={slotSignal.reason}
                        aria-label={`task needs attention: ${ATTENTION_LABEL[slotSignal.reason]}${(limited || signal?.kind) && slotSignal.reason === "error" && limitHint ? `, ${limitHint}` : ""}`}
                      />
                    )}
                    {slotSignal.kind === "run" && runDot && (
                      <StatusDot
                        status={runDot}
                        data-testid="task-run-status"
                        data-run-status={runState}
                        aria-label={limitHint ? `latest run ${runState}, ${limitHint}` : `latest run ${runState}`}
                      />
                    )}
                    {slotSignal.kind === "unread" && (
                      <span
                        data-testid="task-unread-marker"
                        aria-label="unread"
                        className="size-1.5 shrink-0 rounded-full bg-primary"
                      />
                    )}
                  </span>
                  {/* min-w-0 flex-1: the title is the only thing on the line that may shrink. */}
                  <span className={cn("flex min-w-0 flex-1 flex-col", workspaceName && "gap-px leading-tight")}>
                    <FadeText
                      data-testid="task-title"
                      fade={active}
                      className={cn(
                        "text-ui-base opacity-[.76] transition-opacity",
                        (active || isSelected) && "opacity-100",
                        active && "@max-[14rem]/sb:pr-6",
                      )}
                    >
                      {task.Title}
                    </FadeText>
                    {workspaceName && (
                      <span
                        data-testid="task-workspace-name"
                        title={workspaceName}
                        className="truncate text-ui-xs text-foreground-subtlest"
                      >
                        {workspaceName}
                      </span>
                    )}
                  </span>
                  <AutomationChip task={task} className="@max-[14rem]/sb:hidden" />
                  {hasChildren && (
                    <span
                      data-testid="task-child-count"
                      aria-label={`${childCount} sub-task${childCount === 1 ? "" : "s"}`}
                      className={cn("shrink-0 rounded-full bg-tag/50 px-1.5 text-ui-xs tabular-nums text-foreground-subtle", hideForActions)}
                    >
                      {childCount}
                    </span>
                  )}
                  {/*
                   * Collapsed-parent attention rollup (PR-U1): the loudest
                   * reason among the hidden descendants plus how many need
                   * attention. Expanded parents show nothing here -- their
                   * children carry their own dots.
                   */}
                  {rollup && (
                    <span
                      data-testid="task-rollup"
                      data-rollup-reason={rollup.reason}
                      aria-label={`${rollup.count} ${rollup.count === 1 ? "descendant needs" : "descendants need"} attention: ${ATTENTION_LABEL[rollup.reason]}`}
                      className={cn("flex shrink-0 items-center gap-1", hideForActions)}
                    >
                      <StatusDot status={attentionDotStatus(rollup.reason)} />
                      <span className="text-ui-xs tabular-nums text-muted-foreground">{rollup.count}</span>
                    </span>
                  )}
                  <SetupBadge status={task.SetupStatus} compact className={cn(hideForActions) || undefined} />
                  {/* Dropped on a narrow sidebar (container query on the list) so the title keeps its width. */}
                  {git?.diff && git.diff.files > 0 && (
                    <span
                      data-testid="sidebar-task-diffstat"
                      className="shrink-0 text-ui-xs tabular-nums @max-[18rem]/sb:hidden"
                      title={`${git.diff.files} changed, +${git.diff.insertions} -${git.diff.deletions}`}
                    >
                      <span className={git.diff.insertions === 0 ? "text-muted-foreground" : "text-success"}>+{git.diff.insertions}</span>{" "}
                      <span className={git.diff.deletions === 0 ? "text-muted-foreground" : "text-destructive"}>-{git.diff.deletions}</span>
                    </span>
                  )}
                  {git && (
                    <span className="@max-[18rem]/sb:hidden">
                      <SidebarGitGlyph git={git} />
                    </span>
                  )}
                  {/*
                   * Compact relative time. Its slot is a fixed width and is only
                   * made invisible (not removed) while the row's ⋯ is showing, so
                   * hovering never reflows the title; the ⋯ is overlaid on this
                   * same spot (ZCode TaskListItem's time -> actions swap).
                   */}
                  <span
                    data-testid="task-row-time"
                    className={cn(
                      "w-6 shrink-0 text-right text-ui-xs tabular-nums text-muted-foreground @max-[14rem]/sb:hidden",
                      active && "invisible",
                    )}
                  >
                    {formatRelativeTimeShort(task.UpdatedAt, now)}
                  </span>
                </button>
              </SidebarMenuSubButton>
            </HoverCardTrigger>
            <HoverCardContent data-testid="task-hover-card" side={isMobile ? "bottom" : "right"} align="start">
              <TaskHoverCardBody task={task} git={git} status={status} tier={tier} childCount={childCount} now={now} limitHint={limitHint} />
            </HoverCardContent>
          </HoverCard>
          {active && (
            <span className="absolute inset-y-0 right-1 flex items-center">
              <DropdownMenu onOpenChange={setMenuOpen}>
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={`Actions for ${task.Title}`}
                    data-testid="sidebar-task-actions-trigger"
                    data-task-id={task.ID}
                    className="size-5 p-0"
                  >
                    <Icons.more />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className={instantClose ? MENU_CLOSE_INSTANT : undefined}>
                  <MenuEntries entries={menuEntries} parts={DROPDOWN_PARTS} onDialogSelect={() => setInstantClose(true)} />
                </DropdownMenuContent>
              </DropdownMenu>
            </span>
          )}
        </div>
    </AppContextMenu>
  );
});

/**
 * Renders a bucket's task rows. In the tree view (`nodes` given, PR-U1)
 * rows come from the pre-nested forest: each parent row owns a chevron
 * and its children render in a nested list below it -- a flush
 * SidebarMenuSub (plain ul/li wrappers, so recursion handles any depth
 * the daemon allows); each child row pads itself one ROW_INDENT_PX deeper
 * than its parent. Without `nodes` -- SearchResults, PinnedSection,
 * StatusGroupItem -- the list is exactly today's flat rendering; those
 * lists have no forest, so the tier chip is skipped there rather than
 * guessed. Root rows sit at ROOT_PAD_PX, or ROOT_PAD_WITH_PARENT_PX when
 * some root in the list has children.
 */
function TaskRows({
  tasks,
  nodes,
  collapsed,
  onToggleCollapse,
  selectedTaskId,
  onSelectTask,
  emptyText,
  onArchiveTask,
  spaces,
  onMoveTask,
  workspaceNames,
}: {
  tasks: Task[];
  /** Root TaskNodes for the tree view; absent for the flat lists (search/pinned/status). */
  nodes?: TaskNode[];
  collapsed?: ReadonlySet<number>;
  onToggleCollapse?: (taskId: number) => void;
  selectedTaskId: number | null;
  onSelectTask?: (task: Task) => void;
  emptyText: string;
  onArchiveTask: (task: Task) => void;
  /**
   * Every space in the task's workspace, and the handler to reassign one --
   * both optional because SearchResults' flat list spans more than one
   * workspace and doesn't (yet) offer the move action. When present, each
   * row's action menu gains a "Move to space" submenu listing every space
   * here other than the task's own, plus "Ungrouped" unless the task is
   * already there.
   */
  spaces?: SpaceWithTasks[];
  onMoveTask?: (task: Task, spaceId: number | null) => void;
  /** The stage view's flat list: when given, each row shows its workspace's name. */
  workspaceNames?: ReadonlyMap<number, string>;
}) {
  const { attention, runStatus } = useRowSignal();

  if (tasks.length === 0) {
    return (
      <SidebarMenuSubItem>
        <span className="px-2 text-ui-sm text-muted-foreground">{emptyText}</span>
      </SidebarMenuSubItem>
    );
  }

  // Flat lists have no forest to derive a tier from; render today's rows.
  if (!nodes) {
    return (
      <>
        {tasks.map((task) => (
          <SidebarMenuSubItem key={task.ID}>
            <TaskRow
              task={task}
              tier={null}
              childCount={0}
              padLeft={ROOT_PAD_PX}
              isCollapsed={false}
              rollup={null}
              selectedTaskId={selectedTaskId}
              onSelectTask={onSelectTask}
              onArchiveTask={onArchiveTask}
              spaces={spaces}
              onMoveTask={onMoveTask}
              workspaceName={workspaceNames?.get(task.WorkspaceID)}
            />
          </SidebarMenuSubItem>
        ))}
      </>
    );
  }

  // The chevron gutter is reserved only when some root in this list has
  // children (see ROW_GUTTER_PX); a flat list gives its titles that width.
  const rootPad = nodes.some((n) => n.children.length > 0) ? ROOT_PAD_WITH_PARENT_PX : ROOT_PAD_PX;

  const renderNode = (node: TaskNode, padLeft: number): ReactNode => {
    const { task, tier, children } = node;
    const isCollapsed = collapsed?.has(task.ID) ?? false;
    // Rollups only exist where children are hidden -- an expanded parent's
    // descendants show their own dots, and computing the walk for every
    // parent regardless would be wasted work on every attention change.
    const rollup =
      children.length > 0 && isCollapsed ? attentionRollup(node, attention, runStatus) : { reason: null, count: 0 };
    return (
      <SidebarMenuSubItem key={task.ID}>
        <TaskRow
          task={task}
          tier={tier}
          childCount={children.length}
          padLeft={padLeft}
          isCollapsed={isCollapsed}
          onToggleCollapse={onToggleCollapse}
          rollup={rollup.reason ? { reason: rollup.reason, count: rollup.count } : null}
          selectedTaskId={selectedTaskId}
          onSelectTask={onSelectTask}
          onArchiveTask={onArchiveTask}
          spaces={spaces}
          onMoveTask={onMoveTask}
        />
        {children.length > 0 && !isCollapsed && (
          // A real nested list (ul > li > ul, so the tree's structure is in
          // the DOM) that adds no indent of its own: each child row pads
          // itself one indent deeper than its parent.
          <SidebarMenuSub className={FLUSH_SUB}>
            {children.map((child) => renderNode(child, padLeft + ROW_INDENT_PX))}
          </SidebarMenuSub>
        )}
      </SidebarMenuSubItem>
    );
  };

  return <>{nodes.map((node) => renderNode(node, rootPad))}</>;
}


/** The dropdown flavour of `MenuParts`: the same model the context menu draws renders in the ⋯ menu. */
const DROPDOWN_PARTS: MenuParts = {
  Item: DropdownMenuItem as MenuParts["Item"],
  Sub: DropdownMenuSub,
  SubTrigger: DropdownMenuSubTrigger,
  SubContent: DropdownMenuSubContent,
  Separator: DropdownMenuSeparator,
};

/**
 * True while a modal dialog is open. After a menu entry opens a dialog the
 * menu vanishes under the pointer, so whichever row is beneath starts its
 * hover-card timer; the card would then open over the dialog (a higher
 * dismissable layer than it) and swallow its Escape. Open requests made while
 * a dialog is up are ignored.
 */
function modalDialogOpen(): boolean {
  return typeof document !== "undefined" && document.querySelector('[role="dialog"]') !== null;
}

