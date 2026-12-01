import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Icons } from "@/lib/icons";
import { EditorSelection } from "@codemirror/state";
import { EditorView } from "@codemirror/view";

import { CodeMirrorEditor } from "@/components/code-mirror-editor";
import { FileEditorFindBar, FileFindModel } from "@/components/file-editor-find-bar";
import { usePaneFocusWithin } from "@/components/find/use-pane-focus-within";
import { FilePreview, previewKind } from "@/components/file-preview";
import { SendToAgentMenu, type SendEntry } from "@/components/send-to-agent-menu";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { InlineSpinner } from "@/components/ui/inline-spinner";
import { PaneHeader } from "@/components/ui/pane-header";
import { fileTabKey } from "@/components/tab-registry";
import { useSendRefToChat } from "@/hooks/use-send-ref-to-chat";
import { useFileRevealStore } from "@/stores/file-reveal-store";
import { forgetBuffer, setBufferDirty } from "@/lib/dirty-buffers";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import type { WsClientLike } from "@/lib/ws-client";
import { RpcError } from "@/lib/ws-client";
import { hasBinaryExtension } from "@/lib/binary-extensions";
import { formatBytes } from "@/lib/attachments/format";
import { byteLength } from "@/lib/send-set";
import type { FileReadResult, FileWriteResult, RunStatusEventPayload, Task } from "@/lib/types";


/**
 * The editor half of the old combined file-explorer pane, now mounted per
 * open file tab: file.read on mount/path change, a local edit buffer with
 * dirty tracking, and file.write on Save (button or Mod-s via
 * CodeMirrorEditor's onSave). Same `{ client, task }` contract as every
 * other task-scoped pane.
 *
 * Saves are conditional: file.write echoes the read-time mtime as
 * expectedMtime, so an agent rewriting the file under an open dirty
 * buffer is met with an inline conflict banner (changed-on-disk or
 * deleted-on-disk -- see the file-conflict-detection plan) instead of a
 * silent clobber. Both banner actions are explicit clicks; nothing
 * auto-reloads. A terminal run.status for this task re-probes the file
 * (re-read, compare mtimes) while the buffer is dirty, so the banner shows
 * before a save is even attempted -- the agent just finishing is the most
 * likely conflict moment.
 *
 * Previewable files (.md/.svg/.html -- see file-preview.tsx's previewKind)
 * get an Edit/Preview toggle; the preview renders the current buffer
 * (unsaved changes visible, no auto-save), and CodeMirror stays mounted
 * and is merely hidden in preview mode so cursor/undo history survive the
 * toggle. Ported from the combined-pane editor view when the explorer
 * became tree-only (see the tab-registry plan's Decisions).
 */
export function TextEditorPane({
  client,
  task,
  path,
  events,
  onNotText,
}: {
  client: WsClientLike | null;
  task: Task;
  path: string;
  /** The app's single-subscription event stream; optional so existing tests/mounts render unchanged. A terminal run.status for this task re-probes a dirty buffer. */
  events?: DaemonEvents | null;
  /** Called when file.read refuses the file as not UTF-8: the router then asks file.stat what it is. */
  onNotText?: () => void;
}) {
  const [content, setContentState] = useState("");
  const [savedContent, setSavedContent] = useState("");
  // The file's mtime as of the last read or clean save -- what a
  // conditional save echoes as expectedMtime.
  const [mtime, setMtime] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  // The conflict banner's state: null = no conflict; "changed" = the file
  // on disk moved since our read; "deleted" = it's gone. Set by a rejected
  // conditional save or by the run.status probe, cleared only by an
  // explicit Reload/Overwrite click (or a clean re-read on path change).
  const [conflict, setConflict] = useState<"changed" | "deleted" | null>(null);

  // File Find (AC2): one model per mount -- this pane's `path` is fixed for
  // its lifetime (a different file is a different tab, hence a fresh
  // mount; see file-editor-pane.test.tsx and this file's own header
  // comment), so there's no case where the model needs to reset mid-life.
  // `editorViewRef` is set imperatively by CodeMirrorEditor's onViewReady
  // rather than through state, since FileEditorFindBar only reads it at
  // the moment `pane.find` fires, never needing a render of its own.
  const findModel = useMemo(() => new FileFindModel(), []);
  const editorViewRef = useRef<EditorView | null>(null);
  // State twin of the ref: the editor is lazy-loaded, so its view can appear after the file read -- a pending reveal must re-run then.
  const [viewReady, setViewReady] = useState(false);
  const { focused: findFocused, onFocus: onFindFocus, onBlur: onFindBlur } = usePaneFocusWithin();

  // Send to agent (DT3-D): the file reference and the selected lines go in as
  // file_ref chips, so the daemon's file_ref gate applies as with "Add to chat".
  const send = useSendRefToChat(task.ID);

  // null for non-previewable files -- the Edit/Preview control doesn't
  // render at all in that case, never as a disabled dead button.
  const kind = previewKind(path);
  const [mode, setMode] = useState<"edit" | "preview">("edit");
  // mode can outlive kind (preview a .md, then open a .ts tab): a stale
  // "preview" must not blank the editor for a file with no preview.
  const previewing = kind !== null && mode === "preview";

  // The dirty check the probe effects need without re-subscribing on every
  // keystroke (content changes ~per keystroke; dirty depends on it).
  const dirtyRef = useRef(false);
  const dirty = content !== savedContent;
  dirtyRef.current = dirty;

  // Publish the dirty flag to the tab strip (Item 17). The strip is a
  // sibling of this pane's subtree, not an ancestor, so this goes through
  // lib/dirty-buffers.ts's store rather than a prop -- see that module's
  // doc comment. Effect, not render-time: setBufferDirty notifies
  // subscribers, and notifying another component mid-render is exactly
  // what React forbids.
  const tabKey = fileTabKey(task.ID, path);
  useEffect(() => {
    setBufferDirty(tabKey, dirty);
  }, [tabKey, dirty]);
  useEffect(() => {
    // Unmounting (tab closed, task switched) or moving to a different
    // path drops the entry entirely -- a stale `true` would mark a tab
    // whose editor no longer exists.
    return () => forgetBuffer(tabKey);
  }, [tabKey]);

  const applyRead = useCallback((result: FileReadResult) => {
    setContentState(result.content);
    setSavedContent(result.content);
    setMtime(result.mtime);
    setConflict(null);
    setLoading(false);
  }, []);

  useEffect(() => {
    if (!client) return;
    let cancelled = false;

    setContentState("");
    setSavedContent("");
    setMtime(null);
    setLoading(true);
    setError(null);
    setSaveError(null);
    setConflict(null);

    client
      .call<FileReadResult>("file.read", { taskId: task.ID, path })
      .then((result) => {
        if (cancelled) return;
        applyRead(result);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setLoading(false);
        const message = err instanceof Error ? err.message : String(err);
        setError(message);
        if (message.includes("not valid UTF-8")) onNotText?.();
      });

    return () => {
      cancelled = true;
    };
    // task.ID (not task) is the intended dependency: a fresh Task object
    // with the same ID shouldn't discard the user's in-progress edits.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client, task.ID, path, applyRead]);

  // Terminal-link reveals (DT3-A AC4): consume a queued line request once
  // the file has actually loaded and the editor view exists. The store
  // selector returns a fresh object per request (new nonce), so a second
  // click on an already-open tab re-triggers this effect; `loading` in the
  // deps re-runs it when the read finishes after the request was queued.
  const revealRequest = useFileRevealStore((state) => state.requests[tabKey]);
  useEffect(() => {
    const view = editorViewRef.current;
    // `mtime` is set only when a read has returned: `loading` is false on the very first render, before the read starts.
    if (!revealRequest || loading || mtime === null || !viewReady || !view) return;
    // consume() drops a stale request (older than its TTL) instead of returning it.
    const taken = useFileRevealStore.getState().consume(tabKey);
    if (!taken) return;
    const doc = view.state.doc;
    const ln = doc.line(Math.min(Math.max(taken.line, 1), doc.lines));
    const pos = Math.min(ln.from + Math.max(taken.col, 1) - 1, ln.to);
    // The cursor on the line plus the editor's active-line band is the mark. A whole-line selection reads badly in dark
    // (the selection fill is pale under the pale text), so it is not used.
    view.dispatch({
      selection: EditorSelection.cursor(pos),
      effects: EditorView.scrollIntoView(pos, { y: "center" }),
    });
    view.focus();
  }, [revealRequest, loading, mtime, viewReady, tabKey]);

  const setContent = useCallback((next: string) => {
    setContentState(next);
  }, []);

  // Guards against two overlapping file.write calls. `saving` state alone
  // isn't enough: the Save button's `disabled` attribute only stops a
  // second *click*, but CodeMirror's Mod-s keybinding (see
  // code-mirror-editor.tsx) calls onSave directly, bypassing the DOM
  // entirely -- a second Ctrl-S while a save is still in flight would
  // otherwise fire a second concurrent write with the same stale
  // expectedMtime. A ref (not state) is what makes the check synchronous
  // with the very first line of this function, before any render.
  const savingRef = useRef(false);

  // One file.write against the buffer. `expected` false is the Overwrite
  // action's unconditional force save (and last-write-wins legacy
  // behavior); a rejected conditional save maps the typed error's code to
  // the banner's state rather than the generic save-failed line.
  const save = useCallback(
    async (expected: boolean) => {
      if (!client) throw new Error("not connected");
      if (savingRef.current) return;

      savingRef.current = true;
      setSaving(true);
      setSaveError(null);
      try {
        const params: Record<string, unknown> = { taskId: task.ID, path, content };
        if (expected && mtime !== null) params.expectedMtime = mtime;
        const result = await client.call<FileWriteResult>("file.write", params);
        setSavedContent(content);
        setMtime(result.mtime);
        setConflict(null);
      } catch (err) {
        if (err instanceof RpcError && (err.code === "conflict" || err.code === "conflict_deleted")) {
          setConflict(err.code === "conflict_deleted" ? "deleted" : "changed");
        } else {
          setSaveError(err instanceof Error ? err.message : String(err));
        }
        throw err;
      } finally {
        savingRef.current = false;
        setSaving(false);
      }
      // `content` must be read fresh at call time, so it's a real dependency.
      // eslint-disable-next-line react-hooks/exhaustive-deps
    },
    [client, task.ID, path, content, mtime],
  );

  function handleSave() {
    save(true).catch(() => {
      // conflict/saveError are already surfaced via state; nothing more to do here.
    });
  }

  /** The editor's "Send to agent" entries (DT3-C AC10, delivered as chips by DT3-D): the file reference and the selected lines, sized at menu-open time. */
  const getSendEntries = useCallback((): SendEntry[] => {
    const view = editorViewRef.current;
    const sel = view?.state.selection.main;
    const selection = view && sel && !sel.empty ? view.state.doc.sliceString(sel.from, sel.to) : "";
    let detail = "nothing selected";
    let choose: SendEntry["onSelect"] = () => undefined;
    if (selection !== "") {
      const doc = view!.state.doc;
      const startLine = doc.lineAt(sel!.from).number;
      // A drag that ends at a line's very start stops before that line's content, so it names the previous one.
      let endLine = doc.lineAt(sel!.to).number;
      if (endLine > startLine && sel!.to === doc.line(endLine).from) endLine--;
      detail = `${endLine > startLine ? `lines ${startLine}-${endLine}` : `line ${startLine}`}, ${formatBytes(byteLength(selection))}`;
      choose = () => send.sendRef(endLine > startLine ? { path, line: startLine, endLine } : { path, line: startLine }, byteLength(selection));
    }
    return [
      {
        id: "open-file",
        label: "Open file",
        detail: formatBytes(byteLength(content)),
        onSelect: () => send.sendRef({ path }, byteLength(content)),
      },
      { id: "selection", label: "Selection", disabled: selection === "", detail, onSelect: choose },
    ];
  }, [send, content, path]);

  // Reload: discard the buffer, re-read from disk (both banner states).
  function handleReload() {
    if (!client) return;
    setLoading(true);
    setError(null);
    setSaveError(null);
    client
      .call<FileReadResult>("file.read", { taskId: task.ID, path })
      .then(applyRead)
      .catch((err: unknown) => {
        setLoading(false);
        // Deleted-on-disk Reload has nothing to re-read: keep the banner
        // down (the read error below is the honest state) and show the
        // error line instead of the editor.
        setConflict(null);
        setError(err instanceof Error ? err.message : String(err));
      });
  }

  // Overwrite: force the buffer to disk unconditionally, banner down.
  function handleOverwrite() {
    save(false).catch(() => {
      // surfaced via state
    });
  }

  // Conflict probe: a terminal run.status for this task (the agent just
  // stopped touching files) re-reads the file while the buffer is dirty
  // and compares mtimes -- drift or a vanished file shows the banner
  // before any save attempt. Clean buffers need nothing (the mount read
  // already holds the disk state). Purely advisory: a lost race just
  // means the banner appears on save instead.
  const probe = useCallback(() => {
    if (!client || !dirtyRef.current || mtime === null) return;
    client
      .call<FileReadResult>("file.read", { taskId: task.ID, path })
      .then((result) => {
        if (result.mtime !== mtime) setConflict("changed");
      })
      .catch(() => {
        // The read failing on a probe means the file is most likely gone
        // (its error path); either way, a stale banner would be worse than
        // none -- the conditional save still catches it authoritatively.
        setConflict("deleted");
      });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [client, task.ID, path, mtime]);

  useEffect(() => {
    if (!events) return;
    return events.subscribe("run.status", (payload) => {
      const p = payload as Partial<RunStatusEventPayload>;
      if (p.taskId !== task.ID) return;
      if (p.status !== "done" && p.status !== "error" && p.status !== "stopped") return;
      probe();
    });
  }, [events, task.ID, probe]);

  return (
    <div
      className="flex h-full min-h-0 flex-col"
      data-testid="file-editor-pane"
      onFocus={onFindFocus}
      onBlur={onFindBlur}
    >
      <PaneHeader
        testId="file-editor-header"
        title={
          <span data-testid="file-editor-path">
            {path}
            {dirty && <span aria-label="unsaved changes"> *</span>}
          </span>
        }
        actions={
          <>
            {kind && (
              <div className="flex h-7 items-center rounded-lg border border-input-border p-0.5" data-testid="preview-toggle">
                <button
                  type="button"
                  onClick={() => setMode("edit")}
                  disabled={mode === "edit"}
                  aria-pressed={mode === "edit"}
                  className="flex h-6 items-center gap-1 rounded-md px-2 text-ui-sm font-medium disabled:pointer-events-none disabled:bg-muted"
                >
                  <Icons.edit className="size-3" />
                  Edit
                </button>
                <button
                  type="button"
                  onClick={() => setMode("preview")}
                  disabled={mode === "preview"}
                  aria-pressed={mode === "preview"}
                  className="flex h-6 items-center gap-1 rounded-md px-2 text-ui-sm font-medium disabled:pointer-events-none disabled:bg-muted"
                >
                  <Icons.preview className="size-3" />
                  Preview
                </button>
              </div>
            )}
            {send.canSend && <SendToAgentMenu testId="editor-send-menu" getEntries={getSendEntries} />}
            <Button type="button" variant="outline" size="sm" onClick={handleSave} disabled={saving || !dirty}>
              {saving ? "Saving…" : "Save"}
            </Button>
          </>
        }
      />
      {conflict && (
        <Alert
          testId="file-conflict-banner"
          data-conflict={conflict}
          variant="warning"
          className="rounded-none border-x-0 border-t-0"
          description={
            conflict === "deleted"
              ? "This file was deleted on disk (unsaved edits are still in the editor)"
              : "This file changed on disk while you had unsaved edits"
          }
        >
          <Button type="button" variant="outline" size="sm" onClick={handleReload} disabled={loading} data-testid="conflict-reload">
            {loading ? "Reloading…" : "Reload"}
          </Button>
          <Button type="button" variant="outline" size="sm" onClick={handleOverwrite} disabled={saving} data-testid="conflict-overwrite">
            {saving ? "Overwriting…" : "Overwrite"}
          </Button>
        </Alert>
      )}
      {error && <Alert variant="error" description={error} className="rounded-none border-x-0 border-t-0" />}
      {saveError && (
        <Alert variant="error" description={`save failed: ${saveError}`} className="rounded-none border-x-0 border-t-0" />
      )}
      {loading ? (
        <div className="flex flex-1 items-center justify-center">
          <InlineSpinner label="Loading…" />
        </div>
      ) : (
        !error && (
          <>
            {/*
              The editor stays mounted in preview mode, hidden via CSS:
              unmounting would destroy the EditorView and its cursor/
              selection/undo history (and the tests rely on
              editorViewRegistry lookups staying valid across the toggle).
              The preview only ever renders the buffer react has, which
              onChange keeps equal to the editor's live document -- unsaved
              edits included. Preview does not auto-save.
            */}
            <div className={previewing ? "hidden" : "relative flex h-full min-h-0 flex-col"}>
              <CodeMirrorEditor
                value={content}
                onChange={setContent}
                onSave={handleSave}
                testId="file-editor"
                languagePath={path}
                findExtension={findModel.extension}
                onViewReady={(view) => {
                  editorViewRef.current = view;
                  setViewReady(view !== null);
                }}
              />
              <FileEditorFindBar model={findModel} editor={editorViewRef} focused={findFocused} />
            </div>
            {previewing && kind && <FilePreview kind={kind} content={content} path={path} />}
          </>
        )
      )}
    </div>
  );
}

type Mode = "auto" | "binary" | "text";

// The binary half (stat routing, the PDF pane, the panels) is one lazy chunk: the entry gains this import() call, not that code (ADR-0049 AC21).
const FileTabRouter = lazy(() => import("@/components/file-tab-router"));

/**
 * The file tab. A file whose extension says binary (or whose text read is refused as not UTF-8) is handed to the lazy FileTabRouter, which
 * asks `file.stat` what it really is and shows the PDF preview or a "no preview" panel; everything else opens in the editor exactly as it
 * always did, with no extra call. The router hands plain text, and any stat failure (an older daemon has no `file.stat`), back here.
 */
export function FileEditorPane(props: { client: WsClientLike | null; task: Task; path: string; events?: DaemonEvents | null }) {
  const [mode, setMode] = useState<Mode>(() => (hasBinaryExtension(props.path) ? "binary" : "auto"));
  if (mode === "binary") {
    return (
      <Suspense fallback={<InlineSpinner label="Loading…" />}>
        <FileTabRouter {...props} onText={() => setMode("text")} />
      </Suspense>
    );
  }
  // "text" ignores a not-UTF-8 refusal: it is what the router decided, and routing back would loop.
  return <TextEditorPane {...props} onNotText={mode === "auto" ? () => setMode("binary") : undefined} />;
}
