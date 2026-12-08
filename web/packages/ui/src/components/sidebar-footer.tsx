import { useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";

import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { StatusDot, type StatusDotStatus } from "@/components/ui/status-dot";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger, useMenuTooltip } from "@/components/ui/tooltip";
import { ThemeToggle } from "@/components/theme-toggle";
import { useProjectHosts } from "@/hooks/use-project-hosts";
import { openUsageModal } from "@/hooks/use-usage-modal";
import type { ActionId } from "@/keyboard/actions";
import { useKeyboard } from "@/keyboard/keyboard-provider";
import { useShortcutLabel, withShortcut } from "@/keyboard/shortcut-label";
import type { ConnectionStatus } from "@/lib/reconnect";
import { openExternalUrl } from "@/lib/external-link";
import { desktop, isDesktop } from "@/lib/platform";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { isTaskWindow } from "@/lib/task-window";
import { Icons, type IconComponent } from "@/lib/icons";
import { PendingProposalBadge } from "@/components/learning/pending-badge";
import { InboxBadge } from "@/components/inbox/inbox-badge";
import { queryKeys } from "@/lib/query-keys";
import type { ConnectivityHost } from "@/lib/types";
import { cn } from "@/lib/utils";

const DOCS_URL = "https://github.com/spacingmind/smind#readme";
const ISSUES_URL = "https://github.com/spacingmind/smind/issues/new";

const ICON_BUTTON_CLASS = "text-foreground-muted hover:text-foreground";

function FooterTooltip({
  label,
  children,
  tooltip,
}: {
  label: string;
  children: ReactNode;
  /** From useMenuTooltip, for a trigger that also opens a menu/popover. */
  tooltip?: ReturnType<typeof useMenuTooltip>["tooltip"];
}) {
  return (
    <Tooltip {...tooltip}>
      <TooltipTrigger asChild>{children}</TooltipTrigger>
      <TooltipContent side="top">{label}</TooltipContent>
    </Tooltip>
  );
}

function FooterIconButton({
  label,
  icon: Icon,
  testId,
  onClick,
  badge,
  action,
}: {
  label: string;
  icon: IconComponent;
  testId: string;
  onClick: () => void;
  /** The keyboard action this button also triggers: its live shortcut is appended to the tooltip. */
  action?: ActionId;
  /** A quiet indicator pinned to the button's top-right corner. */
  badge?: ReactNode;
}) {
  const shortcut = useShortcutLabel(action);
  return (
    <FooterTooltip label={withShortcut(label, shortcut)}>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={label}
        data-testid={testId}
        className={cn(ICON_BUTTON_CLASS, badge && "relative")}
        onClick={onClick}
      >
        <Icon />
        {badge}
      </Button>
    </FooterTooltip>
  );
}

function HostRow({
  icon: Icon,
  label,
  value,
  testId,
  onSelect,
}: {
  icon?: IconComponent;
  label: string;
  value?: ReactNode;
  testId: string;
  onSelect: () => void;
}) {
  return (
    <button
      type="button"
      data-testid={testId}
      onClick={onSelect}
      className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-ui-sm text-foreground-subtle outline-none hover:bg-accent hover:text-accent-foreground focus-visible:bg-accent"
    >
      {Icon && <Icon className="size-4 shrink-0" />}
      <span className="min-w-0 flex-1 truncate">{label}</span>
      {value != null && <span className="flex items-center gap-1.5 tabular-nums text-foreground-subtlest">{value}</span>}
    </button>
  );
}

/** The connected daemon's version, from `daemon.info` over the connection itself (so it also answers on a relay). A daemon that predates the method, or an error, reads as no version. */
function useDaemonVersion(enabled: boolean): string | null {
  const { client } = useDaemonConnection();
  const info = useQuery({
    queryKey: queryKeys.daemonVersion(),
    enabled: enabled && client !== null,
    staleTime: 60_000,
    retry: false,
    queryFn: async () => (await client!.call<{ version?: string }>("daemon.info"))?.version ?? null,
  });
  return info.data ?? null;
}

/**
 * Provider-host reachability from `run.health` (#1387), read while the popover is open. Empty when the daemon knows
 * no host (nothing failed yet) or an older daemon omits the field.
 */
function useConnectivity(enabled: boolean): ConnectivityHost[] {
  const { client } = useDaemonConnection();
  const q = useQuery({
    queryKey: queryKeys.runHealth(),
    enabled: enabled && client !== null,
    staleTime: 30_000,
    retry: false,
    queryFn: async () =>
      (await client!.call<{ connectivity?: ConnectivityHost[] }>("run.health", {}))?.connectivity ?? [],
  });
  return q.data ?? [];
}

/** A connectivity instant as UTC HH:MM: the popover is compact, the Inbox has the full text. */
function connectivitySince(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : d.toISOString().slice(11, 16) + "Z";
}

function SectionLabel({ children }: { children: ReactNode }) {
  return <div className="px-2 pb-1 pt-2 text-ui-xs font-medium uppercase tracking-wide text-foreground-muted">{children}</div>;
}

/**
 * The footer's host popover: about hosts and the daemon only. The connection, this daemon (name, version), the other
 * hosts we know of (the desktop's saved connections switch the whole app; approved fleet hosts are listed, not
 * switchable), and the Daemon / Daemon server settings entries. Providers and Profiles are agent setup and live in
 * Settings.
 */
function HostButton({
  connectionStatus,
  connectionStatusText,
  liveRuns,
  onOpenSettings,
}: {
  connectionStatus: ConnectionStatus;
  connectionStatusText?: string;
  /** Runs live on this daemon: switching away asks first. */
  liveRuns: number;
  onOpenSettings?: (sectionId?: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [switching, setSwitching] = useState<{ id: string; label: string } | null>(null);
  const [switchError, setSwitchError] = useState<string | null>(null);
  const hostTip = useMenuTooltip();
  const hosts = useProjectHosts();
  const version = useDaemonVersion(open);
  const connectivity = useConnectivity(open);
  // The dot is the connection's health only (providers are not a host concern).
  const dot: StatusDotStatus | null = connectionStatus !== "connected" ? "danger" : null;

  function select(sectionId: string) {
    setOpen(false);
    onOpenSettings?.(sectionId);
  }

  async function switchTo(id: string) {
    setSwitchError(null);
    try {
      await desktop.selectConnection(id);
      setSwitching(null);
      setOpen(false);
    } catch (err) {
      setSwitchError(err instanceof Error ? err.message : String(err));
    }
  }

  function requestSwitch(id: string, label: string) {
    if (liveRuns > 0) setSwitching({ id, label });
    else void switchTo(id);
  }

  const hasOthers = hosts.saved.length > 0 || hosts.fleet.length > 0;

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) {
          setSwitching(null);
          setSwitchError(null);
        }
        hostTip.onMenuOpenChange(next);
      }}
    >
      <FooterTooltip label="Hosts" tooltip={hostTip.tooltip}>
        <PopoverTrigger asChild>
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label="Hosts"
            data-testid="sidebar-footer-host"
            className={cn("relative", ICON_BUTTON_CLASS)}
          >
            <Icons.host />
            {dot && (
              <StatusDot
                status={dot}
                data-testid="sidebar-footer-host-dot"
                className="absolute right-1 top-1 ring-2 ring-sidebar"
              />
            )}
          </Button>
        </PopoverTrigger>
      </FooterTooltip>
      <PopoverContent side="top" align="start" className="w-72 p-1" data-testid="sidebar-footer-host-popover">
        <SectionLabel>Connection</SectionLabel>
        <div
          data-testid="sidebar-footer-host-connection"
          className="flex items-center gap-2 px-2 py-1.5 text-ui-sm text-foreground-subtle"
        >
          <StatusDot status={connectionStatus === "connected" ? "success" : "danger"} />
          <span className="min-w-0 flex-1 truncate">{connectionStatusText ?? connectionStatus}</span>
        </div>
        <SectionLabel>This daemon</SectionLabel>
        <div data-testid="sidebar-footer-host-current" className="flex items-center gap-2 px-2 py-1.5 text-ui-sm text-foreground-subtle">
          <Icons.host className="size-4 shrink-0" />
          <span className="min-w-0 flex-1 truncate" title={hosts.current.address || undefined}>
            {hosts.current.name}
          </span>
          {version && (
            <span data-testid="sidebar-footer-host-version" className="shrink-0 font-mono text-ui-xs text-foreground-subtlest">
              {version}
            </span>
          )}
        </div>
        {connectivity.length > 0 && (
          <div data-testid="sidebar-footer-host-connectivity">
            <SectionLabel>Provider connectivity</SectionLabel>
            {connectivity.map((c) => (
              <div
                key={c.host}
                data-testid={`sidebar-footer-host-connectivity-${c.host}`}
                className="flex items-center gap-2 px-2 py-1.5 text-ui-sm text-foreground-subtle"
              >
                <StatusDot status={c.state === "ok" ? "success" : c.state === "degraded" ? "warning" : "danger"} />
                <span className="min-w-0 flex-1 truncate">{c.provider && c.provider !== c.host ? `${c.provider} (${c.host})` : c.host}</span>
                <span className="shrink-0 text-ui-xs text-foreground-subtlest">
                  {c.state}
                  {c.state !== "ok" && c.since ? ` since ${connectivitySince(c.since)}` : ""}
                </span>
              </div>
            ))}
          </div>
        )}
        {isDesktop && (
          <>
            <HostRow label="Daemon" testId="sidebar-footer-host-daemon" onSelect={() => select("daemon")} />
            <HostRow
              label="Daemon server"
              testId="sidebar-footer-host-connections"
              onSelect={() => select("connections")}
            />
          </>
        )}
        {hasOthers && (
          <div data-testid="sidebar-footer-host-others">
            <SectionLabel>Other hosts</SectionLabel>
            {hosts.saved.map((h) => (
              <HostRow
                key={h.id}
                label={h.label}
                testId={`sidebar-footer-host-switch-${h.id}`}
                value={h.address ? <span className="font-mono text-ui-xs">{h.address}</span> : undefined}
                onSelect={() => requestSwitch(h.id, h.label)}
              />
            ))}
            {hosts.fleet.map((h) => (
              <div
                key={h.hostId}
                data-testid={`sidebar-footer-host-fleet-${h.hostId}`}
                className="flex items-center gap-2 px-2 py-1.5 text-ui-sm text-foreground-subtlest"
              >
                <span className="min-w-0 flex-1 truncate">{h.name}</span>
                <span className="shrink-0 text-ui-xs">Linked</span>
              </div>
            ))}
          </div>
        )}
        {switching && (
          <div data-testid="sidebar-footer-host-confirm" role="alert" className="m-1 grid gap-2 rounded-md border border-border p-2 text-ui-sm">
            <span>
              {liveRuns} {liveRuns === 1 ? "agent is" : "agents are"} running here. Switch to {switching.label} anyway?
            </span>
            <span className="flex justify-end gap-1">
              <Button type="button" variant="ghost" size="xs" onClick={() => setSwitching(null)}>
                Cancel
              </Button>
              <Button type="button" size="xs" data-testid="sidebar-footer-host-confirm-switch" onClick={() => void switchTo(switching.id)}>
                Switch
              </Button>
            </span>
          </div>
        )}
        {switchError && (
          <p role="alert" className="px-2 py-1 text-ui-xs text-destructive">
            {switchError}
          </p>
        )}
        {isDesktop && (
          <HostRow
            icon={Icons.add}
            label="Add host"
            testId="sidebar-footer-host-add"
            onSelect={() => select("connections")}
          />
        )}
      </PopoverContent>
    </Popover>
  );
}

function HelpButton() {
  const { runAction } = useKeyboard();
  const helpTip = useMenuTooltip();
  return (
    <DropdownMenu onOpenChange={helpTip.onMenuOpenChange}>
      <FooterTooltip label="Help & support" tooltip={helpTip.tooltip}>
        <DropdownMenuTrigger asChild>
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label="Help & support"
            data-testid="sidebar-footer-help"
            className={ICON_BUTTON_CLASS}
          >
            <Icons.help />
          </Button>
        </DropdownMenuTrigger>
      </FooterTooltip>
      <DropdownMenuContent side="top" align="end">
        <DropdownMenuItem
          data-testid="sidebar-footer-help-shortcuts"
          onSelect={() => runAction("shortcuts.help", null, { source: "menu" })}
        >
          Keyboard shortcuts
        </DropdownMenuItem>
        <DropdownMenuItem data-testid="sidebar-footer-help-palette" onSelect={() => runAction("palette.open")}>
          Command palette
        </DropdownMenuItem>
        <DropdownMenuItem data-testid="sidebar-footer-help-docs" onSelect={() => openExternalUrl(DOCS_URL)}>
          Documentation
        </DropdownMenuItem>
        <DropdownMenuItem data-testid="sidebar-footer-help-issue" onSelect={() => openExternalUrl(ISSUES_URL)}>
          Report an issue
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * The sidebar's bottom region (Paseo `SidebarFooter` shape): an optional
 * rows slot above one icon line. Expanded it is a single row; on the
 * icon-collapsed rail the same buttons stack vertically (CSS only, via
 * `group-data-[collapsible=icon]`).
 *
 * `rows` is the slot for the plan-usage summary (ADR-0028 PR-D2, off by
 * default): AppSidebar passes it only while "Show summary in sidebar" is on,
 * and the wrapper hides itself while its content renders nothing.
 */
export function SidebarFooterActions({
  rows,
  connectionStatus = "connected",
  connectionStatusText,
  liveRuns = 0,
  onOpenSettings,
  onOpenInbox,
}: {
  rows?: ReactNode;
  connectionStatus?: ConnectionStatus;
  connectionStatusText?: string;
  /** Runs live on this daemon: switching host asks first. */
  liveRuns?: number;
  onOpenSettings?: (sectionId?: string) => void;
  onOpenInbox?: () => void;
}) {
  return (
    <TooltipProvider>
      <div data-testid="sidebar-footer" className="flex flex-col border-t">
        {rows ? (
          <div data-testid="sidebar-footer-rows" className="flex flex-col gap-1 px-2 pt-2 empty:hidden group-data-[collapsible=icon]:hidden">
            {rows}
          </div>
        ) : null}
        <div
          data-testid="sidebar-footer-actions"
          className="flex items-center p-2 group-data-[collapsible=icon]:flex-col group-data-[collapsible=icon]:gap-1 group-data-[collapsible=icon]:px-0"
        >
          <FooterIconButton
            label="Usage"
            icon={Icons.usage}
            testId="sidebar-footer-usage"
            onClick={openUsageModal}
          />
          {onOpenInbox && (
            <FooterIconButton
              label="Inbox"
              icon={Icons.inbox}
              testId="sidebar-footer-inbox"
              onClick={onOpenInbox}
              badge={<InboxBadge className="absolute -top-1 -right-1" />}
            />
          )}
          {!isTaskWindow && (
            <HostButton
              connectionStatus={connectionStatus}
              connectionStatusText={connectionStatusText}
              liveRuns={liveRuns}
              onOpenSettings={onOpenSettings}
            />
          )}
          <div data-testid="sidebar-footer-spacer" className="flex-1 group-data-[collapsible=icon]:hidden" />
          <HelpButton />
          <ThemeToggle withTooltip className={ICON_BUTTON_CLASS} />
          {!isTaskWindow && (
          <FooterIconButton
            label="Settings"
            icon={Icons.settings}
            testId="sidebar-settings-button"
            action="settings.open"
            onClick={() => onOpenSettings?.()}
            badge={<PendingProposalBadge className="absolute top-1 right-1" />}
          />
          )}
        </div>
      </div>
    </TooltipProvider>
  );
}
