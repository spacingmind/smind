import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";

import { HostStep } from "@/components/add-project/host-step";
import { MethodCards, type AddProjectMethod } from "@/components/add-project/method-cards";
import { CloneStep, CLONE_EMPTY, cloneUrlProblem, type CloneValue } from "@/components/add-project/clone-step";
import { NewFolderStep, folderNameProblem, newParentProblem, NEW_FOLDER_EMPTY, type NewFolderValue } from "@/components/add-project/new-folder-step";
import { OpenFolderStep, type OpenFolderValue } from "@/components/add-project/open-folder-step";
import { PastSessionStep } from "@/components/add-project/past-session-step";
import { useWorkspaceClone } from "@/components/add-project/use-clone-project";
import { useFolderCheck } from "@/hooks/use-folder-check";
import { useProjectHosts } from "@/hooks/use-project-hosts";
import { useWindowState } from "@/hooks/use-window-state";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormError } from "@/components/ui/form-error";
import { daemonSentence, hostLabelInSentence } from "@/lib/daemon-sentence";
import { Icons } from "@/lib/icons";
import { expandHome, normalizeProjectPath, samePath } from "@/lib/project-path";
import { mergeWorkspaces, recordRecent } from "@/lib/project-recents";
import { desktopOS, isDesktop } from "@/lib/platform";
import { cn } from "@/lib/utils";
import { hasTrafficLights } from "@/lib/window-chrome";
import { recentWorkspaceParentDirs } from "@/lib/workspace-tree";
import type { FsListDirResult, SessionProject, Workspace } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";
import { clientId } from "@/lib/client-view";

/** Go's own wording for a path that is not there (the daemon passes `stat <path>: no such file or directory` through). */
const MISSING_PATH = /no such file or directory|does not exist|cannot find the (?:file|path)/i;

/**
 * A-15 (#1077): `workspace.create` on a path that is not there answers with Go's raw stat error
 * (`workspace path "/x": stat /x: no such file or directory`). The person reads the same plain sentence the folder
 * check says before submit; every other refusal is the daemon's sentence as before.
 */
export function openFolderErrorSentence(message: string, hostName: string): string {
  if (MISSING_PATH.test(message)) return `This folder does not exist on ${hostLabelInSentence(hostName)}.`;
  if (/is not a directory/i.test(message)) return "This path is a file, not a folder.";
  return daemonSentence(message);
}

/** The settings dialog's small-size breakpoints (UI cleanup B3 D2): at or below either one this dialog is the full-bleed sheet. */
const SHEET_MAX_WIDTH = 860;
const SHEET_MAX_HEIGHT = 560;

/** jsdom has no layout engine, so the sheet layout also carries a `data-sheet` attribute a test can assert. */
function useSheetLayout(): boolean {
  const isSheet = () => window.innerWidth <= SHEET_MAX_WIDTH || window.innerHeight <= SHEET_MAX_HEIGHT;
  const [sheet, setSheet] = useState(isSheet);
  useEffect(() => {
    const onResize = () => setSheet(isSheet());
    window.addEventListener("resize", onResize);
    setSheet(isSheet());
    return () => window.removeEventListener("resize", onResize);
  }, []);
  return sheet;
}

const EMPTY: OpenFolderValue = { path: "", name: "" };

/** How the flow landed on the workspace the done state offers: a fresh create, or a duplicate path opened (D5). */
type DoneHow = "created" | "existing";

/**
 * The "Add project" modal (C1 D1, C2, C3, C5): stacked steps -- Where (HostStep),
 * How (MethodCards), then the details of the live method (OpenFolderStep,
 * NewFolderStep for "New project", CloneStep for "Clone from Git", or
 * PastSessionStep for "From a past session").
 * About 640px and centred at desktop sizes; at the settings dialog's small
 * sizes it is the full-bleed sheet, exactly as that dialog does it. The body
 * (`AddProjectBody`) is mounted only while the dialog is open, so any close
 * resets the form for the next open: the typed path, the name, the error, the
 * done state, the clone's URL and its destination all start over instead of
 * surviving into the next project (D6, C3: the destination is asked every
 * time and nothing is remembered).
 */
export function AddProjectDialog(props: {
  client: WsClient | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The current workspaces: the recents merge, the duplicate find-or-switch and the picker's quick-jump row read them. */
  workspaces: Workspace[];
  /** Called with the workspace the flow landed on: "created", or "existing" when a duplicate path was opened (D5). */
  onProjectReady: (workspace: Workspace, how: "created" | "existing") => void;
  /** Opens the New task dialog for the workspace, from the done state (D6). */
  onStartTask: (workspace: Workspace) => void;
}) {
  const { client, open, onOpenChange, workspaces, onProjectReady, onStartTask } = props;
  const hosts = useProjectHosts();
  const [landed, setLanded] = useState(false);
  const contentRef = useRef<HTMLDivElement>(null);
  const closeGitHubPickerRef = useRef<(() => void) | null>(null);
  // The shared dialog captures Escape on window. Register before its passive
  // listener so the inline combobox gets the first Escape while it is open.
  useLayoutEffect(() => {
    if (!open) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.isComposing || !closeGitHubPickerRef.current) return;
      if (!(event.target instanceof HTMLElement)) return;
      const picker = event.target.closest('[data-testid="github-repo-picker"]');
      if (!picker || !contentRef.current?.contains(picker)) return;
      event.preventDefault();
      event.stopImmediatePropagation();
      closeGitHubPickerRef.current();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [open]);
  // Once the project is added the form (and the focused path field) is gone: focus
  // lands on the dialog box itself, with no ring. A programmatic focus on the
  // Start a task button would draw the keyboard ring for a mouse flow; the first
  // Tab still reaches the buttons with their normal ring (same approach as Settings).
  useEffect(() => {
    if (landed) contentRef.current?.focus();
  }, [landed]);
  const { fullscreen } = useWindowState();
  // macOS traffic lights float over the window's top-left; in sheet mode the
  // sheet starts below that native title-bar band (copied from SettingsDialog).
  const lights = isDesktop && hasTrafficLights(desktopOS, fullscreen);
  const sheet = useSheetLayout();

  // Real recents (C1 D4): the host's current workspaces are merged in on every
  // open, so a project removed later stays in the list until it is dismissed.
  useEffect(() => {
    if (!open) return;
    mergeWorkspaces(hosts.hostKey, workspaces);
  }, [open, hosts.hostKey, workspaces]);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && (
        <DialogContent
          ref={contentRef}
          tabIndex={-1}
          aria-describedby={undefined}
          data-testid="add-project-dialog"
          data-sheet={sheet ? "true" : undefined}
          className={cn(
            "outline-none focus:outline-none focus-visible:outline-none sm:max-w-[640px]",
            // The full-bleed sheet at small sizes, exactly as SettingsDialog
            // does it: drop the centring, size and radius.
            "max-[860px]:content-start max-[860px]:overflow-y-auto [@media(max-height:560px)]:content-start [@media(max-height:560px)]:overflow-y-auto max-[860px]:inset-0 max-[860px]:left-0 max-[860px]:top-0 max-[860px]:h-auto max-[860px]:w-auto max-[860px]:max-w-none max-[860px]:translate-x-0 max-[860px]:translate-y-0 max-[860px]:rounded-none max-[860px]:border-0",
            "[@media(max-height:560px)]:inset-0 [@media(max-height:560px)]:left-0 [@media(max-height:560px)]:top-0 [@media(max-height:560px)]:h-auto [@media(max-height:560px)]:w-auto [@media(max-height:560px)]:max-w-none [@media(max-height:560px)]:translate-x-0 [@media(max-height:560px)]:translate-y-0 [@media(max-height:560px)]:rounded-none [@media(max-height:560px)]:border-0",
            lights && "max-[860px]:pt-[38px] [@media(max-height:560px)]:pt-[38px]",
          )}
        >
          {lights && (
            <div
              aria-hidden
              data-tauri-drag-region="deep"
              className="absolute inset-x-0 top-0 hidden h-[38px] max-[860px]:block [@media(max-height:560px)]:block"
            />
          )}
          <DialogHeader>
            <DialogTitle>Add project</DialogTitle>
          </DialogHeader>
          <AddProjectBody
            client={client}
            closeGitHubPickerRef={closeGitHubPickerRef}
            onOpenChange={onOpenChange}
            workspaces={workspaces}
            onProjectReady={onProjectReady}
            onStartTask={onStartTask}
            onLanded={setLanded}
            hostKey={hosts.hostKey}
            hostName={hosts.current.name}
            recentPaths={recentWorkspaceParentDirs(workspaces)}
          />
        </DialogContent>
      )}
    </Dialog>
  );
}

/**
 * The dialog's live content: the form (submit creates the workspace with the
 * checked path, expanded and normalised, records it in the host's recents and
 * hands it to `onProjectReady`; a duplicate path opens the existing project
 * instead of creating a second one, D5; the "New project" method submits a
 * `newFolder` instead of a path, C2; the "Clone from Git" method starts an
 * asynchronous clone whose progress, cancel and terminal state are events on
 * the same connection, C3; the "From a past session" method picks a scanned
 * folder with one click per row, C5) or, once the flow has landed on a
 * workspace, the done state (D6): "<title> is ready." with Start a task and
 * Done. A daemon error is a sentence and the form stays open with everything
 * typed still in place.
 */
function AddProjectBody({
  client,
  closeGitHubPickerRef,
  onOpenChange,
  workspaces,
  onProjectReady,
  onStartTask,
  onLanded,
  hostKey,
  hostName,
  recentPaths,
}: {
  client: WsClient | null;
  closeGitHubPickerRef: RefObject<(() => void) | null>;
  onOpenChange: (open: boolean) => void;
  workspaces: Workspace[];
  onProjectReady: (workspace: Workspace, how: DoneHow) => void;
  onStartTask: (workspace: Workspace) => void;
  /** Tells the shell the flow has landed on a project (the done state shows), so it can drop the header sentence. */
  onLanded: (landed: boolean) => void;
  /** The recents key (C1 D4): the desktop connection id, or the page origin on the web. */
  hostKey: string;
  /** The host the "does not exist" hint names. */
  hostName: string;
  /** Parent directories of already-registered workspaces, for the folder picker's quick-jump row. */
  recentPaths: string[];
}) {
  const [value, setValue] = useState<OpenFolderValue>(EMPTY);
  const [newFolder, setNewFolder] = useState<NewFolderValue>(NEW_FOLDER_EMPTY);
  const [cloneValue, setCloneValue] = useState<CloneValue>(CLONE_EMPTY);
  const [method, setMethod] = useState<AddProjectMethod>("open");
  // The new step's field errors stay hidden until a submit attempt: "required" must not scold an empty form.
  const [showNewErrors, setShowNewErrors] = useState(false);
  const [showCloneErrors, setShowCloneErrors] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);
  // The "From a past session" row being created right now (C5): its path while
  // the call is in flight, null otherwise. busy and the method cards read it.
  const [sessionPendingPath, setSessionPendingPath] = useState<string | null>(null);
  const [done, setDone] = useState<{ workspace: Workspace; how: DoneHow } | null>(null);
  const folder = useFolderCheck(client, workspaces);
  // The daemon user's home, fetched once, for expanding `~` parents in the new flow (the open flow's check has its own cache).
  const newHome = useRef<string | null>(null);
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);
  useEffect(() => {
    onLanded(done !== null);
  }, [done, onLanded]);
  // The check's blocking conclusions (C1 D3): a path a check judged to be
  // missing, relative, or empty-after-trim never reaches the
  // daemon. Before anything is judged ("unknown", the initial state, or still
  // "checking") the button stays live: the daemon is the authority, and an
  // empty submit says "Path is required." itself.
  const blocked =
    folder.status.kind === "missing" ||
    folder.status.kind === "relative" ||
    folder.status.kind === "empty";
  const duplicate = folder.status.kind === "duplicate";

  /** Switching the live method (C2) starts the other step clean: no stale error from the one left. */
  function selectMethod(next: AddProjectMethod): void {
    // A running clone (C3) or a row being added (C5) owns the dialog: the method cannot change under it.
    if (cloneFlow.pending || sessionPendingPath !== null) return;
    setMethod(next);
    setError(null);
    setShowNewErrors(false);
    setShowCloneErrors(false);
  }

  // The clone's asynchronous lifecycle (C3): the start call answers with an
  // id, and progress and the terminal state arrive as events on the same
  // connection. Recents and the done state are recorded only from the done
  // event's workspace, never from an optimistic start.
  const cloneFlow = useWorkspaceClone({
    client,
    hostName,
    onDone: (ws) => {
      recordRecent(hostKey, { path: ws.Path, title: ws.Title });
      onProjectReady(ws, "created");
      setDone({ workspace: ws, how: "created" });
    },
    onFailed: ({ message }) => setError(message),
  });
  // One busy answer for the footer: the other methods' own awaits, the
  // clone's event-driven wait (which also covers the `~` expansion above), or
  // a past-session row being added (C5).
  const busy = pending || cloneFlow.pending || sessionPendingPath !== null;

  async function submit(): Promise<void> {
    if (busy) return;
    // The past-session step is one-click (C5): Enter there picks a row, and
    // even a submit that slips through must never run the open step's path.
    if (method === "session") return;
    if (method === "new") return submitNewFolder();
    if (method === "clone") return submitClone();
    const trimmed = value.path.trim();
    if (!trimmed) {
      setError("Path is required.");
      return;
    }
    // The path submit sends is the one the check judges: `~` expanded with the
    // daemon's home (the daemon does not expand it), then normalised.
    let home = folder.home;
    if (trimmed.startsWith("~") && home === null) {
      // Submitted with Enter before the path ever lost focus: judge it now, so `~` is still expanded.
      const judged = await folder.check(trimmed);
      if (judged.kind === "relative" || judged.kind === "missing") return;
      home = folder.getHome();
    }
    const expanded = trimmed.startsWith("~") && home !== null ? expandHome(trimmed, home) : trimmed;
    const path = normalizeProjectPath(expanded);
    // A duplicate path opens the existing project; no second workspace on one path (D5).
    const existing = workspaces.find((ws) => samePath(ws.Path, path));
    if (existing) {
      onProjectReady(existing, "existing");
      setDone({ workspace: existing, how: "existing" });
      return;
    }
    if (!client) return;
    setPending(true);
    setError(null);
    try {
      const ws = await client.call<Workspace>("workspace.create", {
        path,
        ...(value.name.trim() ? { title: value.name.trim() } : {}),
        clientId: clientId(),
      });
      recordRecent(hostKey, { path, title: ws.Title });
      onProjectReady(ws, "created");
      setDone({ workspace: ws, how: "created" });
    } catch (err) {
      // The form stays open with the path and the name kept: the person
      // fixes what the daemon refused and tries again (D6).
      setError(openFolderErrorSentence(err instanceof Error ? err.message : String(err), hostName));
    } finally {
      setPending(false);
    }
  }

  /** The "New project" submit (C2): shape-check the two strings client-side (no create for anything invalid), then let the daemon make the folder. */
  async function submitNewFolder(): Promise<void> {
    if (busy) return;
    const parentError = newParentProblem(newFolder.parent);
    const nameError = folderNameProblem(newFolder.name);
    if (parentError || nameError) {
      // The sentences land under their own fields, not in the form error row (that row is the daemon's).
      setShowNewErrors(true);
      setError(null);
      return;
    }
    const parent = newFolder.parent.trim();
    if (!client) return;
    // Pending covers the `~` expansion's home fetch too, so the button answers the click at once.
    setPending(true);
    setError(null);
    try {
      let expanded = parent;
      if (parent === "~" || parent.startsWith("~/")) {
        // `~` is expanded with the daemon's home, exactly as the open flow does (the daemon does not expand it).
        let home = newHome.current;
        if (home === null) {
          try {
            home = (await client.call<FsListDirResult>("fs.listDir", {}))?.path ?? null;
          } catch {
            home = null;
          }
          newHome.current = home;
        }
        if (home === null) {
          setError("Couldn't look up the home folder on this host.");
          return;
        }
        expanded = expandHome(parent, home);
      }
      const ws = await client.call<Workspace>("workspace.create", {
        newFolder: { parent: normalizeProjectPath(expanded), name: newFolder.name, git: newFolder.git },
        ...(newFolder.title.trim() ? { title: newFolder.title.trim() } : {}),
        clientId: clientId(),
      });
      recordRecent(hostKey, { path: ws.Path, title: ws.Title });
      onProjectReady(ws, "created");
      setDone({ workspace: ws, how: "created" });
    } catch (err) {
      // The form stays open with the parent, the name, the title and the git
      // choice kept: the person fixes what the daemon refused and tries again.
      setError(daemonSentence(err instanceof Error ? err.message : String(err)));
    } finally {
      setPending(false);
    }
  }

  /**
   * The "Clone from Git" submit (C3): shape-check the three strings
   * client-side, expand `~` with the daemon's home, then start the clone.
   * The daemon answers the start with the operation's id and reports
   * progress and the terminal state as events on the same connection.
   */
  async function submitClone(): Promise<void> {
    if (busy) return;
    const urlError = cloneUrlProblem(cloneValue.url);
    const parentError = newParentProblem(cloneValue.parent);
    const nameError = folderNameProblem(cloneValue.name);
    if (urlError || parentError || nameError) {
      // The sentences land under their own fields, not in the form error row (that row is the daemon's).
      setShowCloneErrors(true);
      setError(null);
      return;
    }
    const parent = cloneValue.parent.trim();
    if (!client) return;
    // Pending covers the `~` expansion's home fetch too, so the button answers the click at once.
    setPending(true);
    setError(null);
    try {
      let expanded = parent;
      if (parent === "~" || parent.startsWith("~/")) {
        // `~` is expanded with the daemon's home, exactly as the other methods do.
        let home = newHome.current;
        if (home === null) {
          try {
            home = (await client.call<FsListDirResult>("fs.listDir", {}))?.path ?? null;
          } catch {
            home = null;
          }
          newHome.current = home;
        }
        if (!mountedRef.current) return;
        if (home === null) {
          setError("Couldn't look up the home folder on this host.");
          return;
        }
        expanded = expandHome(parent, home);
      }
      if (!mountedRef.current) return;
      const params = {
        url: cloneValue.url.trim(),
        parent: normalizeProjectPath(expanded),
        name: cloneValue.name,
        ...(cloneValue.title.trim() ? { title: cloneValue.title.trim() } : {}),
      };
      // Resolves at the clone's end (done, failed, cancelled, lost connection);
      // every outcome the person can act on is already in the fields or the error row.
      await cloneFlow.start(params);
    } finally {
      setPending(false);
    }
  }

  /**
   * A "From a past session" row's one-click action (C5): a folder that is a
   * workspace already is opened (find-or-switch, D5 -- no create); any other
   * folder is created exactly as "Open a folder" submits it, plain path and
   * the daemon's own git decision (ADR-0063). The list stays put on an error:
   * the sentence lands in the form's shared row and another row can be picked.
   */
  async function activateSessionProject(project: SessionProject): Promise<void> {
    if (busy) return;
    const existing = workspaces.find((ws) => samePath(ws.Path, project.path));
    if (existing) {
      onProjectReady(existing, "existing");
      setDone({ workspace: existing, how: "existing" });
      return;
    }
    if (!client) return;
    setSessionPendingPath(project.path);
    setError(null);
    try {
      if (project.alreadyWorkspace) {
        // The daemon says the folder is registered but the sidebar's list
        // missed it (it is stale). Ask the daemon for the current list
        // instead of blind-creating, which it would refuse as a duplicate.
        const list = await client.call<Workspace[] | null>("workspace.list", {});
        const fresh = (list ?? []).find((ws) => samePath(ws.Path, project.path));
        if (fresh) {
          if (!mountedRef.current) return;
          onProjectReady(fresh, "existing");
          setDone({ workspace: fresh, how: "existing" });
          return;
        }
      }
      const ws = await client.call<Workspace>("workspace.create", { path: project.path, clientId: clientId() });
      if (!mountedRef.current) return;
      recordRecent(hostKey, { path: ws.Path, title: ws.Title });
      onProjectReady(ws, "created");
      setDone({ workspace: ws, how: "created" });
    } catch (err) {
      if (!mountedRef.current) return;
      setError(openFolderErrorSentence(err instanceof Error ? err.message : String(err), hostName));
    } finally {
      if (mountedRef.current) setSessionPendingPath(null);
    }
  }

  if (done) {
    return (
      <div data-testid="add-project-done" className="grid gap-4">
        <p className="text-ui-base text-foreground">
          {done.workspace.Title} {done.how === "created" ? "is ready." : "is already a project."}
        </p>
        <DialogFooter>
          <Button type="button" variant="quiet" data-testid="add-project-done-close" onClick={() => onOpenChange(false)}>
            Done
          </Button>
          <Button
            type="button"
            data-testid="add-project-start-task"
            onClick={() => {
              // Close before the hand-over: both flip the sidebar's one crud
              // state in the same batch, and the New task write is the one
              // that has to stick.
              onOpenChange(false);
              onStartTask(done.workspace);
            }}
          >
            Start a task
          </Button>
        </DialogFooter>
      </div>
    );
  }

  return (
    <form
      className="grid min-w-0 gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <HostStep />
      <MethodCards method={method} onSelect={selectMethod} disabled={cloneFlow.pending || sessionPendingPath !== null} />
      {method === "open" ? (
        <OpenFolderStep
          client={client}
          value={value}
          onChange={setValue}
          recentPaths={recentPaths}
          status={folder.status}
          onCheck={folder.check}
          hostKey={hostKey}
          hostName={hostName}
          workspaces={workspaces}
        />
      ) : method === "new" ? (
        <NewFolderStep
          client={client}
          value={newFolder}
          onChange={setNewFolder}
          recentPaths={recentPaths}
          showErrors={showNewErrors}
        />
      ) : method === "session" ? (
        <PastSessionStep
          client={client}
          hostName={hostName}
          workspaces={workspaces}
          submittingPath={sessionPendingPath}
          disabled={cloneFlow.pending}
          onActivate={(project) => void activateSessionProject(project)}
        />
      ) : (
        <CloneStep
          client={client}
          closeGitHubPickerRef={closeGitHubPickerRef}
          hostName={hostName}
          onNavigateSettings={() => onOpenChange(false)}
          value={cloneValue}
          onChange={setCloneValue}
          recentPaths={recentPaths}
          showErrors={showCloneErrors}
          disabled={cloneFlow.pending}
        />
      )}
      {cloneFlow.pending && (
        <div
          role="status"
          aria-live="polite"
          data-testid="add-project-clone-progress"
          className="flex min-w-0 items-start gap-2.5 rounded-xl border bg-card p-3"
        >
          <Icons.spinner aria-hidden className="mt-0.5 size-4 shrink-0 animate-spin text-foreground-muted" />
          <div className="min-w-0 flex-1">
            <p className="text-ui-base font-medium text-foreground">Cloning {cloneValue.name}…</p>
            {cloneFlow.progress !== null && (
              <p
                data-testid="add-project-clone-progress-output"
                title={cloneFlow.progress}
                className="truncate font-mono text-ui-sm text-foreground-muted"
              >
                {cloneFlow.progress}
              </p>
            )}
          </div>
        </div>
      )}
      <FormError message={error} testId="add-project-error" />
      <DialogFooter>
        <Button
          type="button"
          variant="quiet"
          data-testid="add-project-cancel"
          onClick={() => {
            // While a clone runs, Cancel stops it and keeps the form (the
            // person can fix what went wrong and try again); otherwise it
            // closes the dialog, which cancels a clone too (the body unmounts).
            if (cloneFlow.pending) {
              void cloneFlow.cancel();
              return;
            }
            onOpenChange(false);
          }}
        >
          Cancel
        </Button>
        {method !== "session" && (
          <Button type="submit" disabled={busy || (method === "open" && blocked)} data-testid="add-project-submit">
            {method === "new"
              ? busy
                ? "Creating…"
                : "Create project"
              : method === "clone"
                ? busy
                  ? "Cloning…"
                  : "Clone project"
                : busy
                  ? "Adding…"
                  : duplicate
                    ? "Open project"
                    : "Add project"}
          </Button>
        )}
      </DialogFooter>
    </form>
  );
}
