import { useEffect, useId, useMemo, useState, type KeyboardEvent } from "react";

import { ProviderIcon } from "@/components/provider-icon";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { daemonSentence } from "@/lib/daemon-sentence";
import { Icons } from "@/lib/icons";
import { samePath } from "@/lib/project-path";
import { cn } from "@/lib/utils";
import type { SessionProject, Workspace } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";

/** One rendered row: the project plus the two flags the dialog's own state decides. */
interface Row {
  project: SessionProject;
  /** The find-or-switch case (D5): the path is a registered workspace already. */
  already: boolean;
  /** The folder is gone from disk: the row shows "Not found" and never activates, registered or not (the plan's decision 1). */
  missing: boolean;
}

/** The row's trailing age: "just now", "Xm ago", "Xh ago", "Xd ago", then a short date once a week has passed. */
function formatLastUsed(iso: string, now: number = Date.now()): string {
  const then = Date.parse(iso);
  if (Number.isNaN(then)) return iso;
  const diffMs = now - then;
  if (diffMs < 60_000) return "just now";
  const minutes = Math.floor(diffMs / 60_000);
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  if (days < 7) return `${days}d ago`;
  return new Date(then).toLocaleDateString();
}

/** The folder's own name, separators dropped (the row's title line; the full path is the muted line under it). */
function folderBasename(p: string): string {
  const bare = p.replace(/[\\/]+$/, "");
  const last = Math.max(bare.lastIndexOf("/"), bare.lastIndexOf("\\"));
  return last < 0 ? bare : bare.slice(last + 1);
}

/**
 * The "Add project" dialog's details for the "From a past session" method (C5):
 * the folders the daemon found coding sessions in, one click each -- Add (or
 * Open, for a folder that is a workspace already). The step owns the scan, the
 * filter and the keyboard highlight; activating a row is the dialog's, exactly
 * as "Open a folder" submits (the create, the recents entry and the done state
 * all live there). Enter never leaves the step for the form's submit.
 */
export function PastSessionStep({
  client,
  hostName,
  workspaces,
  submittingPath,
  disabled = false,
  onActivate,
}: {
  client: WsClient | null;
  /** The host the empty state names. */
  hostName: string;
  /** The current workspaces: a row whose path is among them offers Open instead of Add (D5). */
  workspaces: Workspace[];
  /** The path being created right now: its row reads "Adding…" and no other row activates. */
  submittingPath: string | null;
  /** Freezes the step while another method owns the dialog (a running clone). */
  disabled?: boolean;
  /** Activates a row: the dialog runs the create (or find-or-switch) and the done state. */
  onActivate: (project: SessionProject) => void;
}) {
  const [projects, setProjects] = useState<SessionProject[] | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [retrySeq, setRetrySeq] = useState(0);
  const [query, setQuery] = useState("");
  const [activePos, setActivePos] = useState(0);
  const listId = useId();
  const scanning = projects === null && loadError === null;

  // The scan runs when the step mounts (the method was picked) and on every
  // retry; a response that lands after the step went away, the method switched
  // or a retry superseded it is dropped, never applied.
  useEffect(() => {
    if (!client) {
      setProjects([]);
      return;
    }
    let stale = false;
    client
      .call<SessionProject[]>("session.projects", {})
      .then(
        (list) => {
          if (!stale) setProjects(list ?? []);
        },
        (err) => {
          if (!stale) setLoadError(daemonSentence(err instanceof Error ? err.message : String(err)));
        },
      );
    return () => {
      stale = true;
    };
  }, [client, retrySeq]);

  function retry(): void {
    setProjects(null);
    setLoadError(null);
    setRetrySeq((n) => n + 1);
  }

  const rows = useMemo(() => {
    const list = projects ?? [];
    const needle = query.trim().toLowerCase();
    const filtered =
      needle === ""
        ? list
        : list.filter(
            (p) =>
              folderBasename(p.path).toLowerCase().includes(needle) ||
              p.path.toLowerCase().includes(needle) ||
              p.providers.some((provider) => provider.toLowerCase().includes(needle)),
          );
    return filtered.map((project) => {
      const already = project.alreadyWorkspace || workspaces.some((ws) => samePath(ws.Path, project.path));
      // A folder that is gone from disk is always disabled -- even when the daemon
      // still has it registered: the plan's decision 1 says no Add and no Open.
      return { project, already, missing: !project.exists };
    });
  }, [projects, query, workspaces]);

  // The highlight lives among the enabled rows only: a missing folder is never
  // reachable from the keyboard, and the position clamps itself when the list
  // shrinks behind it (a filter, a rescan).
  const enabled = rows.filter((row) => !row.missing);
  const pos = Math.min(activePos, Math.max(enabled.length - 1, 0));
  const activeRow = enabled[pos] ?? null;
  const activeIndex = activeRow === null ? -1 : rows.indexOf(activeRow);
  const frozen = disabled || submittingPath !== null;

  function moveActive(where: "next" | "prev" | "first" | "last"): void {
    if (enabled.length === 0) return;
    if (where === "first") setActivePos(0);
    else if (where === "last") setActivePos(enabled.length - 1);
    else
      setActivePos((current) => {
        const next = where === "next" ? current + 1 : current - 1;
        return Math.min(Math.max(next, 0), enabled.length - 1);
      });
  }

  function activateActive(): void {
    if (activeRow !== null && !frozen) onActivate(activeRow.project);
  }

  // From the filter field ArrowUp/ArrowDown move the list highlight and Enter
  // picks the highlighted row -- never the form's submit, which is another
  // method's. Space, Home and End stay normal text-editing keys inside the input.
  function handleSearchKeys(e: KeyboardEvent<HTMLInputElement>): void {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      moveActive(e.key === "ArrowDown" ? "next" : "prev");
    } else if (e.key === "Enter") {
      e.preventDefault();
      activateActive();
    }
  }

  function handleListKeys(e: KeyboardEvent): void {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      moveActive(e.key === "ArrowDown" ? "next" : "prev");
    } else if (e.key === "Home" || e.key === "End") {
      e.preventDefault();
      moveActive(e.key === "Home" ? "first" : "last");
    } else if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      activateActive();
    }
  }

  function activateRow(row: Row): void {
    if (row.missing || frozen) return;
    onActivate(row.project);
  }

  if (scanning) {
    return (
      <div
        role="status"
        data-testid="add-project-session-loading"
        className="flex items-center gap-2.5 rounded-xl border border-border bg-card p-3"
      >
        <Icons.spinner aria-hidden className="size-4 shrink-0 animate-spin text-foreground-muted" />
        <p className="min-w-0 text-ui-base text-foreground-muted">Scanning past sessions…</p>
      </div>
    );
  }

  if (loadError !== null) {
    return (
      <div data-testid="add-project-session-error" className="grid gap-2 rounded-xl border border-border bg-card p-3">
        <p className="min-w-0 text-ui-base text-destructive">{loadError}</p>
        <Button
          type="button"
          variant="outline"
          size="sm"
          data-testid="add-project-session-retry"
          onClick={retry}
          className="justify-self-start"
        >
          <Icons.retry aria-hidden />
          Retry
        </Button>
      </div>
    );
  }

  if ((projects ?? []).length === 0) {
    return (
      <p
        data-testid="add-project-session-empty"
        className="rounded-xl border border-border bg-card p-3 text-ui-base text-foreground-muted"
      >
        No past coding sessions found on {hostName}.
      </p>
    );
  }

  return (
    <div className="grid gap-2">
      <div className="relative">
        <Icons.search
          aria-hidden
          className="pointer-events-none absolute left-3 top-1/2 size-3.5 -translate-y-1/2 text-foreground-muted"
        />
        <Input
          data-testid="add-project-session-search"
          aria-label="Filter folders"
          placeholder="Filter folders…"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setActivePos(0);
          }}
          onKeyDown={handleSearchKeys}
          className="pl-8"
        />
      </div>
      {rows.length === 0 ? (
        <p
          data-testid="add-project-session-empty"
          className="rounded-xl border border-border bg-card p-3 text-ui-base text-foreground-muted"
        >
          No matching folders.
        </p>
      ) : (
        <div
          data-testid="add-project-session-list"
          role="listbox"
          aria-label="Past session folders"
          aria-activedescendant={activeRow ? `${listId}-${activeIndex}` : undefined}
          tabIndex={0}
          onKeyDown={handleListKeys}
          className="max-h-[280px] overflow-y-auto overflow-x-hidden rounded-xl border border-border outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
        >
          {rows.map((row, index) => (
            <div
              key={row.project.path}
              id={`${listId}-${index}`}
              role="option"
              aria-selected={row === activeRow}
              aria-disabled={row.missing || undefined}
              data-testid={`add-project-session-row-${index}`}
              data-active={row === activeRow ? "true" : undefined}
              onClick={() => activateRow(row)}
              className={cn(
                "flex min-w-0 items-center gap-2 border-b border-border px-3 py-1.5 last:border-b-0",
                row.missing ? "cursor-default" : "cursor-pointer hover:bg-hover",
                row === activeRow && "bg-accent",
              )}
            >
              <div className="min-w-0 flex-1">
                <div className="flex min-w-0 items-center gap-2">
                  <span
                    className={cn(
                      "min-w-0 truncate text-ui-base font-medium",
                      row.missing ? "text-foreground-subtle" : "text-foreground",
                    )}
                  >
                    {folderBasename(row.project.path)}
                  </span>
                  {row.project.providers.length > 0 && (
                    <span
                      data-testid="add-project-session-providers"
                      title={row.project.providers.join(", ")}
                      className="flex shrink-0 items-center gap-1"
                    >
                      {row.project.providers.map((provider) => (
                        <span key={provider} title={provider} aria-label={provider} className="flex shrink-0">
                          <ProviderIcon provider={provider} size={14} testId={null} />
                        </span>
                      ))}
                    </span>
                  )}
                </div>
                <p
                  className="min-w-0 truncate font-mono text-ui-xs text-foreground-muted"
                  title={row.project.path}
                >
                  {row.project.path}
                </p>
                <p className="min-w-0 truncate text-ui-xs text-foreground-muted">
                  {row.project.sessions === 1 ? "1 session" : `${row.project.sessions} sessions`} ·{" "}
                  {formatLastUsed(row.project.lastUsedAt)}
                </p>
              </div>
              {row.missing ? (
                <span className="shrink-0 self-center text-ui-xs text-foreground-subtle">Not found</span>
              ) : submittingPath !== null && samePath(submittingPath, row.project.path) ? (
                <span className="shrink-0 self-center rounded-full border border-border px-2 py-0.5 text-ui-xs text-foreground-muted">
                  Adding…
                </span>
              ) : row.already ? (
                <span className="shrink-0 self-center rounded-full bg-muted px-2 py-0.5 text-ui-xs text-muted-foreground">
                  Open
                </span>
              ) : (
                <span className="shrink-0 self-center rounded-full border border-border px-2 py-0.5 text-ui-xs text-foreground">
                  Add
                </span>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
