import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Terminal, type ITheme } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { SearchAddon } from "@xterm/addon-search";
import "@xterm/xterm/css/xterm.css";

import { FindBar, type FindBarHandle } from "@/components/find/find-bar";
import { usePaneFocusWithin } from "@/components/find/use-pane-focus-within";
import { SendToAgentMenu, type SendEntry } from "@/components/send-to-agent-menu";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { TerminalKeyBar, type TerminalModifier } from "@/components/terminal-key-bar";
import { useKeyboardInset } from "@/hooks/use-keyboard-inset";
import { useSendTextToChat } from "@/hooks/use-send-text-to-chat";
import { useEffectiveTerminalAppearance } from "@/hooks/use-terminal-appearance";
import { useTheme } from "@/hooks/use-theme";
import { useActionHandler } from "@/keyboard/keyboard-provider";
import { formatBytes } from "@/lib/attachments/format";
import type { ConnectionStatus } from "@/lib/reconnect";
import { openExternalUrl } from "@/lib/external-link";
import { buildTerminalBlock } from "@/lib/send-set";
import { activateTerminalLink, findTerminalLinks, type TerminalLinkMatch } from "@/lib/terminal-links";
import { resolveTerminalPath } from "@/lib/terminal-path";
import { encodeTerminalKey, hasPendingModifiers, resolvePendingModifierData, terminalKeyInput } from "@/lib/terminal-keys";
import { BASE_CODE_FONT_PX, CODE_FONT_FAMILY, terminalPalette } from "@/lib/terminal-appearance";
import { loadTerminalScrollback } from "@/lib/terminal-prefs";
import {
  setTerminalTitle,
  bindTerminal,
  boundTerminalId,
  clearTerminalActivity,
  markTerminalActivity,
  terminalIdsBoundElsewhere,
} from "@/lib/terminal-sessions";
import { resolveSearchDecorations, resolveTerminalTheme } from "@/lib/terminal-theme";
import type { WsClientLike } from "@/lib/ws-client";
import type {
  Task,
  TerminalAttachResult,
  TerminalCreateResult,
  TerminalDataEventParams,
  TerminalSessionStatus,
} from "@/lib/types";

/** Tracks one task-selection's lifetime: guards async continuations from a superseded selection, and lets an active terminal.attach be aborted (detached, not closed) on task switch or unmount -- same pattern as use-run-timeline.ts's Session. */
interface Session {
  cancelled: boolean;
  controller: AbortController;
}

/**
 * The minimal surface TerminalPane needs from a terminal emulator widget,
 * factored out (the same way lib/ws-client.ts's WsClientLike factors out
 * the WebSocket boundary) so this component's own wiring logic --
 * terminal.create/attach/write/resize, detach-on-unmount, error handling
 * -- is unit-testable without a real xterm.js instance, which needs
 * browser canvas/layout APIs jsdom doesn't implement (see this file's
 * test suite for exactly what that does and doesn't let component tests
 * exercise). createRealTerminal below is the production implementation;
 * a real xterm.Terminal + FitAddon pair satisfies this shape.
 */
export interface TerminalHandle {
  open(container: HTMLElement): void;
  onData(callback: (data: string) => void): { dispose(): void };
  onResize(callback: (size: { cols: number; rows: number }) => void): { dispose(): void };
  write(data: string | Uint8Array): void;
  /** Resizes the terminal to fit `container`'s current dimensions (wraps FitAddon.fit()); firing onResize if the size actually changed. */
  fit(): void;
  /** The terminal's current size in cells, sent once on attach -- the mount-time fit() fires onResize before any session id exists, so that resize never reaches the PTY. Optional for the same reason setTheme is. */
  size?(): { cols: number; rows: number };
  /** Gives the terminal keyboard focus, so a freshly opened or re-activated terminal takes typing without a click first. Optional for the same reason setTheme is. */
  focus?(): void;
  /** Clears the emulator (screen and scrollback) before an ended session's retained output is replayed into it, so a reconnect never shows that output twice. Optional for the same reason setTheme is. */
  reset?(): void;
  /** Re-applies the terminal's chrome colors (background/foreground/cursor/selection) -- optional so FakeTerminalHandle (this file's own test suite) doesn't need to implement it; xterm.js's own `options.theme` setter triggers a redraw. */
  setTheme?(theme: ITheme): void;
  /** Changes the font family and pixel size (Appearance's terminal font, #1159); the pane re-fits afterwards since the cell size changes. Optional for the same reason setTheme is. */
  setFont?(font: TerminalFont): void;
  /** The currently selected text, for the Copy affordance (Item 20). Optional for the same reason setTheme is. */
  getSelection?(): string;
  /** Fires whenever the selection changes, so Copy can be disabled when there's nothing to copy. A handle that can't report this leaves Copy enabled -- a silent no-op beats a permanently-dead button. */
  onSelectionChange?(callback: () => void): { dispose(): void };
  /** The last `count` non-empty lines of the scrollback, for the "Send to agent" menu's Last-100-lines entry (DT3-C). Optional for the same reason setTheme is -- a handle without it simply disables that entry. */
  getLastLines?(count: number): string;
  /** Find over the scrollback (AC3, `@xterm/addon-search`). Optional so FakeTerminalHandle (this file's own test suite) doesn't need it -- a handle without `find` never shows the Find affordance at all, never a dead shortcut. */
  find?: TerminalFindHandle;
  /** Whether the shell switched the cursor keys to application mode (SS3 arrows). Optional for the same reason setTheme is; absent means normal mode. */
  applicationCursorKeys?(): boolean;
  /**
   * Links terminal matches to a handler (DT3-A): a real xterm registers a
   * link provider that runs lib/terminal-links over each rendered line and
   * forwards a Ctrl/Cmd+click to the handler. Optional so the test fake
   * doesn't need it -- a handle without it simply has no links, never dead
   * clicks. `null` clears the handler; the returned disposable tears the
   * provider down with it.
   */
  setLinkHandler?(handler: ((match: TerminalLinkMatch, event: MouseEvent) => void) | null): { dispose(): void };
  dispose(): void;
}

/** What `@xterm/addon-search`'s `onDidChangeResults` reports: the active match's 0-based index, or -1 while nothing is selected, and the total count. */
export interface TerminalFindResult {
  resultIndex: number;
  resultCount: number;
}

export interface TerminalFindHandle {
  /** Searches forward (default) or backward for `term`; an empty `term` clears the search instead of running it (xterm's own findNext/findPrevious no-op on "", which would leave stale decorations on screen). */
  search(term: string, direction?: "next" | "previous"): void;
  clear(): void;
  onDidChangeResults(callback: (result: TerminalFindResult) => void): { dispose(): void };
}

export interface TerminalFont {
  fontFamily: string;
  fontSize: number;
}

/** What a terminal handle is created with. The font comes from Appearance (#1159); absent, it is the code font at 13px. */
export interface TerminalCreateOptions extends Partial<TerminalFont> {
  scrollback: number;
}

/**
 * xterm's own default is `courier-new, courier, monospace` at 15px, which renders as a bold serif
 * Courier in a UI that is otherwise Geist. The code font (the platform's UI monospace stack, see
 * lib/terminal-appearance.ts) at 13px reads like every other terminal; Appearance can change both.
 */
function createRealTerminal({ scrollback, fontFamily, fontSize }: TerminalCreateOptions): TerminalHandle {
  const term = new Terminal({
    convertEol: true,
    cursorBlink: true,
    scrollback,
    fontFamily: fontFamily ?? CODE_FONT_FAMILY,
    fontSize: fontSize ?? BASE_CODE_FONT_PX,
  });
  const fit = new FitAddon();
  term.loadAddon(fit);
  const search = new SearchAddon();
  term.loadAddon(search);
  let linkHandler: ((match: TerminalLinkMatch, event: MouseEvent) => void) | null = null;
  return {
    open: (container) => term.open(container),
    onData: (callback) => term.onData(callback),
    onResize: (callback) => term.onResize(callback),
    write: (data) => term.write(data),
    fit: () => fit.fit(),
    focus: () => term.focus(),
    reset: () => term.reset(),
    size: () => ({ cols: term.cols, rows: term.rows }),
    setTheme: (theme) => {
      term.options.theme = theme;
    },
    setFont: (font) => {
      term.options.fontFamily = font.fontFamily;
      term.options.fontSize = font.fontSize;
    },
    getSelection: () => term.getSelection(),
    getLastLines: (count) => {
      const buffer = term.buffer.active;
      const lines: string[] = [];
      for (let i = 0; i < buffer.length; i++) lines.push(buffer.getLine(i)?.translateToString(true) ?? "");
      while (lines.length > 0 && lines[lines.length - 1] === "") lines.pop();
      return lines.slice(-count).join("\n");
    },
    applicationCursorKeys: () => term.modes.applicationCursorKeysMode,
    onSelectionChange: (callback) => term.onSelectionChange(callback),
    setLinkHandler: (handler) => {
      linkHandler = handler;
      const provider = term.registerLinkProvider({
        // Match indexes are character offsets in translateToString's line;
        // wide/CJK characters occupy two cells, shifting xterm's 1-based
        // cell columns slightly off the match (accepted -- the link's
        // activate still carries the exact match). Wrapped lines are not
        // joined either: only the wrapped row the pointer is on is scanned
        // (accepted limitation).
        provideLinks(y, callback) {
          const line = term.buffer.active.getLine(y - 1);
          if (!line) return callback(undefined);
          const text = line.translateToString(true);
          const matches = findTerminalLinks(text);
          callback(
            matches.length
              ? matches.map((m) => ({
                  range: { start: { x: m.start + 1, y }, end: { x: m.end, y } },
                  text: m.text,
                  decorations: { underline: true, pointerCursor: true },
                  activate: (event: MouseEvent) => activateTerminalLink(event, () => linkHandler?.(m, event)),
                  hover: () => {
                    if (term.element) term.element.title = "Ctrl+click to open (Cmd+click on macOS)";
                  },
                  leave: () => {
                    term.element?.removeAttribute("title");
                  },
                }))
              : undefined,
          );
        },
      });
      return { dispose: () => provider.dispose() };
    },
    find: {
      search: (query, direction) => {
        if (!query) {
          search.clearDecorations();
          return;
        }
        const options = { decorations: resolveSearchDecorations() };
        if (direction === "previous") search.findPrevious(query, options);
        else search.findNext(query, options);
      },
      clear: () => search.clearDecorations(),
      onDidChangeResults: (callback) => search.onDidChangeResults(callback),
    },
    dispose: () => term.dispose(),
  };
}

/** How long a container's size must go quiet before fit() re-runs -- see the ResizeObserver effect below. */
const RESIZE_DEBOUNCE_MS = 100;

/** How long the quiet not-a-file notice stays up (DT3-A AC3). */
const LINK_NOTICE_MS = 4000;
const LINK_NOTICE_TEXT = "Not a file in this task's workspace";

function base64ToBytes(b64: string): Uint8Array {
  const binary = atob(b64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
  return bytes;
}

/**
 * A self-contained, independently mountable terminal pane for one task: a
 * real, interactive shell (internal/terminal, PTY-backed) rendered via
 * xterm.js, wired to terminal.create/attach/write/resize. Deliberately not
 * wired into App.tsx/task-detail.tsx yet -- see
 * (removed 2026-12-09, see git history)'s Decisions for why (a file
 * explorer and a diff viewer are being built in parallel against those
 * same shell files).
 *
 * Lifecycle, mirroring use-run-timeline.ts's run.list-first pattern:
 * mounting (or the task changing, or App.tsx swapping in a new
 * post-reconnect client) calls terminal.list first to discover whether a
 * still-running session for this task already exists -- reusing it via
 * terminal.attach if so, or terminal.create-then-attach if not -- so a
 * reconnect's client-reference change resyncs onto the same session
 * instead of spawning a duplicate shell. Attach streams backfill then live
 * "data" events written straight into the terminal handle. Unmounting/
 * switching tasks aborts the attach's AbortSignal, which only detaches --
 * the shell keeps running server-side -- never calling terminal.close
 * itself; closing the terminal's *tab* is what ends the session (App.tsx's
 * TerminalTabReaper), mirroring
 * TaskDetailPane's Stop button going through run.stop rather than an
 * abort.
 *
 * One pane drives exactly one session, and which one is recorded in
 * lib/terminal-sessions.ts against this pane's *tab key* -- so Item 20's
 * several-terminals-per-task works: a second terminal tab will not adopt
 * the session a first tab is already driving, and a pane re-mounting
 * (tab switch, reconnect) lands back on its own session rather than on
 * "whichever is first in the list".
 *
 * Output arriving while this pane's tab is not the active one marks the
 * tab (Item 20's activity indicator); activating it clears the mark. That
 * requires the pane to stay mounted while its tab is in the background --
 * see App.tsx's forceMount on terminal tabs, and the plan's Item 20
 * decisions for why that is the right reading of the detach-not-close
 * contract.
 */
export function TerminalPane({
  client,
  task,
  tabKey,
  active = true,
  connectionStatus = "connected",
  createTerminal = createRealTerminal,
  onOpenFile,
}: {
  client: WsClientLike | null;
  task: Task;
  /** This pane's tab key -- what its session binding and activity flag are recorded against. Defaults to the base terminal tab's key, so an existing single-terminal caller behaves exactly as before. */
  tabKey?: string;
  /** Whether this pane's tab is the one in front. Output arriving while false marks the tab; flipping to true clears the mark. Defaults true for a caller that has no tab strip. */
  active?: boolean;
  /** Real-time connection status from App.tsx -- see TaskDetailPane's identical prop for why. Defaults to "connected" so every existing caller/test keeps behaving exactly as before. */
  connectionStatus?: ConnectionStatus;
  /** Overridable for tests -- see TerminalHandle's doc comment. Defaults to a real xterm.js + FitAddon instance. */
  createTerminal?: (options: TerminalCreateOptions) => TerminalHandle;
  /** Opens a matched terminal path after the client filter and a successful file.stat (DT3-A). Optional: a pane without it shows URL links only. */
  onOpenFile?: (path: string, line?: number, col?: number) => void;
}) {
  const key = tabKey ?? `${task.ID}:terminal`;
  const { resolved } = useTheme();
  // Appearance's terminal font and colour theme (#1159), separate from the code font and syntax colours.
  const appearance = useEffectiveTerminalAppearance();
  const palette = useMemo(() => terminalPalette(appearance.theme, resolved), [appearance.theme, resolved]);
  const keyboardInset = useKeyboardInset();
  const containerRef = useRef<HTMLDivElement | null>(null);
  const termRef = useRef<TerminalHandle | null>(null);
  const terminalIdRef = useRef<string | null>(null);
  const sessionRef = useRef<Session | null>(null);
  // The current session effect's attach(), read by handleRestart (DT3-B
  // AC8) -- a restart attaches into the live session's wiring without
  // re-running the whole list/create effect.
  const attachRef = useRef<((id: string) => void) | null>(null);
  const restartingRef = useRef(false);
  const [terminalId, setTerminalId] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [endedStatus, setEndedStatus] = useState<"interrupted" | "closed" | null>(null);
  // The old session's scrollback is gone (DT3-B AC9): the pane says so
  // next to the Restart button instead of silently showing an empty shell.
  const [outputGone, setOutputGone] = useState(false);
  const [restarting, setRestarting] = useState(false);
  // Copy is disabled only when the handle can actually report "nothing is
  // selected" -- a handle without onSelectionChange leaves it enabled, so
  // the button is never permanently dead (see TerminalHandle).
  const [hasSelection, setHasSelection] = useState(false);
  const [selectionReportable, setSelectionReportable] = useState(false);
  const [pasteError, setPasteError] = useState<string | null>(null);
  // The quiet "not a file in this task's workspace" notice (DT3-A AC3):
  // one line, cleared on a timer, cleared again on unmount.
  const [linkNotice, setLinkNotice] = useState<string | null>(null);
  const linkNoticeTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  // A file.stat that settles after unmount must not show a notice or arm a timer nobody clears.
  const unmountedRef = useRef(false);
  // An ended session must not look live: the block cursor is hidden (DEC mode 25) while it is ended and restored on restart.
  const cursorHiddenRef = useRef(false);
  const setCursorHidden = useCallback((hidden: boolean) => {
    if (cursorHiddenRef.current === hidden) return;
    cursorHiddenRef.current = hidden;
    termRef.current?.write(hidden ? "\x1b[?25l" : "\x1b[?25h");
  }, []);
  // Sticky Ctrl/Shift/Alt of the touch key bar; the ref mirrors state for the onData closure.
  const [modifiers, setModifiers] = useState({ ctrl: false, shift: false, alt: false });
  const modifiersRef = useRef(modifiers);
  modifiersRef.current = modifiers;

  // Find (AC3): open/query/result live here (not a child component) so
  // every hook that touches termRef stays inside this component's own
  // effect ordering -- a separate `TerminalFindBar` subscribing to
  // `termRef.current?.find` would run its first effect *before* this
  // component's own terminal-creation effect (children's effects commit
  // before their parent's), and see a still-null handle.
  const [findOpen, setFindOpen] = useState(false);
  const [findQuery, setFindQuery] = useState("");
  const [findResult, setFindResult] = useState<TerminalFindResult>({ resultIndex: -1, resultCount: 0 });
  const findBarRef = useRef<FindBarHandle>(null);
  const { focused: findFocused, onFocus: onFindFocus, onBlur: onFindBlur } = usePaneFocusWithin();

  // Send to agent (DT3-C): read at menu-open time (SendToAgentMenu's
  // getEntries below), never captured here -- the selection and the
  // scrollback are only fresh at the moment the menu is opened.
  const send = useSendTextToChat(task.ID);

  // Read at data-arrival time rather than captured by the attach closure,
  // which is created once per session and would otherwise pin whichever
  // value `active` had when the tab was opened.
  const activeRef = useRef(active);
  activeRef.current = active;

  // Looking at the tab is what clears its activity mark.
  useEffect(() => {
    if (active) clearTerminalActivity(key);
  }, [active, key]);

  // A tab that goes away (closed, or its task deselected) must not leave a
  // dot behind on a strip it's no longer in.
  useEffect(() => {
    return () => clearTerminalActivity(key);
  }, [key]);

  // Create the terminal handle once per mount, and dispose it on unmount.
  // This is independent of the terminal.create/attach lifecycle below --
  // the widget itself doesn't need a live session to exist (e.g. it can
  // render while terminal.create is still in flight).
  useEffect(() => {
    const container = containerRef.current;
    if (!container) return;

    const term = createTerminal({
      scrollback: loadTerminalScrollback(),
      fontFamily: appearance.fontFamily,
      fontSize: appearance.fontSize,
    });
    term.open(container);
    try {
      term.fit();
    } catch {
      // No usable layout to fit to yet (jsdom, or a container that hasn't
      // been laid out) -- best-effort only, the terminal keeps its
      // default size.
    }
    term.setTheme?.(resolveTerminalTheme(palette));
    termRef.current = term;

    return () => {
      term.dispose();
      termRef.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [createTerminal]);

  // Opening a terminal tab (or coming back to one) puts the keyboard in it: focus used to stay on the
  // button that opened the tab, so typing went nowhere until the user clicked into the terminal.
  useEffect(() => {
    if (active) termRef.current?.focus?.();
  }, [active]);

  // Re-applies the terminal's chrome whenever the app's resolved theme
  // changes (a live toggle, or the OS query flipping while on "system") or
  // Appearance picks another terminal colour theme -- unlike CodeMirror's
  // var()-based styling, xterm's theme option needs literal colors
  // re-applied on every change (see lib/terminal-theme.ts's doc comment).
  // `resolved` stays a dependency: the "Same as app" palette is the same
  // var() references in both schemes, but they resolve differently.
  useEffect(() => {
    termRef.current?.setTheme?.(resolveTerminalTheme(palette));
  }, [palette, resolved]);

  // A changed terminal font (Appearance, or the Code size step it follows)
  // reaches an open terminal without a remount; the cell size changes, so
  // the terminal re-fits to its container.
  useEffect(() => {
    const term = termRef.current;
    if (!term?.setFont) return;
    term.setFont({ fontFamily: appearance.fontFamily, fontSize: appearance.fontSize });
    try {
      term.fit();
    } catch {
      // No usable layout yet -- best-effort, as at mount.
    }
  }, [appearance.fontFamily, appearance.fontSize]);

  // Resize the terminal to fit its container whenever the container's own
  // size changes (pane resize, browser window resize). fit()'s resulting
  // resize is what fires the onResize wiring below into terminal.resize.
  //
  // Debounced (settle-based, like Paseo's terminal-resize-debouncer):
  // ResizeObserver fires on every layout tick of a drag, and a continuous
  // drag crossing many character-cell boundaries would otherwise send a
  // terminal.resize RPC (and the PTY's SIGWINCH) once per animation frame
  // for as long as the drag lasts, instead of once it settles.
  useEffect(() => {
    const container = containerRef.current;
    if (!container || typeof ResizeObserver === "undefined") {
      // jsdom doesn't implement ResizeObserver; there's no real layout to
      // react to under it anyway (see this file's test suite for what
      // jsdom can and can't exercise here).
      return;
    }
    let timeout: ReturnType<typeof setTimeout> | null = null;
    const observer = new ResizeObserver(() => {
      if (timeout !== null) clearTimeout(timeout);
      timeout = setTimeout(() => {
        timeout = null;
        try {
          termRef.current?.fit();
        } catch {
          // Container may be transiently zero-sized mid-layout; the next
          // resize observation will retry.
        }
      }, RESIZE_DEBOUNCE_MS);
    });
    observer.observe(container);
    return () => {
      observer.disconnect();
      if (timeout !== null) clearTimeout(timeout);
    };
  }, []);

  // terminal.list then either terminal.attach (a still-running session for
  // this task already exists -- e.g. this effect re-running because
  // App.tsx swapped in a new post-reconnect client, task.ID unchanged) or
  // terminal.create then terminal.attach (no session yet -- first mount
  // for this task). See the component doc comment for the
  // detach-on-unmount contract.
  //
  // This list-before-create step is what makes reconnect resync safe:
  // without it, a client-reference change alone would re-run this effect
  // and call terminal.create again, spawning a duplicate shell next to the
  // one still running server-side (see
  // (removed 2026-12-09, see git history)'s Acceptance Criteria).
  useEffect(() => {
    setError(null);
    setEndedStatus(null);
    setOutputGone(false);
    setTerminalId(null);
    terminalIdRef.current = null;

    if (!client) {
      sessionRef.current = null;
      return;
    }

    const session: Session = { cancelled: false, controller: new AbortController() };
    sessionRef.current = session;
    // The session this *tab* already owns, if any. Switching tasks changes
    // `key`, so a different task's binding is never consulted; a reconnect
    // or a re-mount keeps the same key and therefore the same session.
    const previousId = boundTerminalId(key);

    function attach(id: string): void {
      bindTerminal(key, id);
      terminalIdRef.current = id;
      setTerminalId(id);

      // The mount-time fit() already sized the widget, but its onResize
      // fired before this id existed and was dropped -- without this the
      // PTY stays at its 80x24 default until the container next resizes
      // (badly garbled under ConPTY, which repaints to its own width).
      const size = termRef.current?.size?.();
      if (size) {
        client!.call("terminal.resize", { terminalId: id, ...size }).catch(() => {
          // Best-effort, same reasoning as terminal.resize below.
        });
      }

      client!
        .callStream<TerminalAttachResult>(
          "terminal.attach",
          { terminalId: id },
          (event, params) => {
            if (session.cancelled) return;
            if (event === "data") {
              const { data } = params as TerminalDataEventParams;
              termRef.current?.write(base64ToBytes(data));
              // Output you weren't looking at marks the tab (Item 20).
              if (!activeRef.current) markTerminalActivity(key);
            }
          },
          { signal: session.controller.signal },
        )
        .then(() => {
          // The stream resolving means the session itself ended (the
          // daemon returns the terminal result when the shell exits); a
          // rejection (abort, lost connection) is not an end. A restart's
          // attach has since superseded this id -- don't mark it ended.
          if (session.cancelled || terminalIdRef.current !== id) return;
          setEndedStatus("closed");
        })
        .catch(() => {
          // Either our own detach (unmount/task switch, the expected
          // path) or the session closing server-side -- neither needs
          // its own error surface here; a still-mounted pane for the
          // same task whose session just closed simply stops receiving
          // output, which is visible in the terminal itself.
        });
    }
    attachRef.current = attach;

    client
      .call<TerminalSessionStatus[]>("terminal.list", { taskId: task.ID })
      .then((rawSessions) => {
        const sessions = rawSessions ?? [];
        if (session.cancelled) return;

        // Reconnecting to a session we were already attached to:
        // previousId names that *exact* session, and it must be resolved
        // by that id specifically -- never by "the first running session
        // in the list", which could silently swap this pane onto a
        // *different* session server-side if more than one happens to be
        // running for the task (e.g. one started from another tab). If
        // the daemon now reports our own session as no longer running,
        // that's a real, honest outcome (the daemon restarted
        // mid-session, or it was closed) -- render it distinctly instead
        // of silently attaching (which would just backfill scrollback
        // then immediately end, looking like a bare error) or silently
        // starting a fresh replacement shell. This is a reconnect, not a
        // fresh attach, so there is deliberately no fallback to "any
        // running session"/"create new" below when previousId is set.
        if (previousId) {
          const prev = sessions.find((s) => s.ID === previousId);
          if (prev && prev.Status === "running") {
            attach(prev.ID);
          } else {
            setEndedStatus(prev?.Status === "interrupted" ? "interrupted" : "closed");
            // A session found ended on connect still has its retained
            // scrollback server-side (closedRetentionCap): replay it into
            // the terminal without binding or adopting the session --
            // the daemon backfills then ends the stream. Only a replay
            // that fails (not our own abort) means the output is gone.
            if (prev) {
              termRef.current?.reset?.();
              client!
                .callStream<TerminalAttachResult>(
                  "terminal.attach",
                  { terminalId: prev.ID },
                  (event, params) => {
                    if (session.cancelled) return;
                    if (event === "data") {
                      termRef.current?.write(base64ToBytes((params as TerminalDataEventParams).data));
                    }
                  },
                  { signal: session.controller.signal },
                )
                .then(() => {
                  // The replayed scrollback may end with the old shell's own "show cursor": hide it again afterwards.
                  if (!session.cancelled) {
                    cursorHiddenRef.current = false;
                    setCursorHidden(true);
                  }
                })
                .catch(() => {
                  if (!session.cancelled) setOutputGone(true);
                });
            } else {
              setOutputGone(true);
            }
          }
          return;
        }

        // No previousId: a genuinely fresh attach for this tab (first
        // mount for this task, not a reconnect) -- fine to reuse an
        // already-running session, *except* one another terminal tab is
        // already driving, which would render the same shell twice
        // (Item 20).
        const taken = terminalIdsBoundElsewhere(key);
        const existing = sessions.find((s) => s.Status === "running" && !taken.has(s.ID));
        if (existing) {
          setTerminalTitle(key, existing.Title);
          attach(existing.ID);
          return;
        }

        client
          .call<TerminalCreateResult>("terminal.create", { taskId: task.ID })
          .then(({ terminalId: id }) => {
            if (session.cancelled) return;
            attach(id);
          })
          .catch((err: unknown) => {
            if (!session.cancelled) setError(err instanceof Error ? err.message : String(err));
          });
      })
      .catch((err: unknown) => {
        if (!session.cancelled) setError(err instanceof Error ? err.message : String(err));
      });

    return () => {
      session.cancelled = true;
      session.controller.abort();
      if (sessionRef.current === session) sessionRef.current = null;
      attachRef.current = null;
    };
  }, [client, key, task.ID]);

  // Keystrokes/paste -> terminal.write. Wired once the terminal handle
  // exists; terminalIdRef (not React state) is read at call time so this
  // doesn't need to be re-subscribed every time terminalId changes.
  useEffect(() => {
    const term = termRef.current;
    if (!term || !client) return;
    const disposable = term.onData((raw) => {
      let data = raw;
      const pending = modifiersRef.current;
      if (hasPendingModifiers(pending)) {
        const resolved = resolvePendingModifierData({ data: raw, pending });
        if (resolved.mode === "key") {
          data = encodeTerminalKey(terminalKeyInput(resolved.key, pending), {
            applicationCursorKeys: term.applicationCursorKeys?.() ?? false,
          });
        }
        modifiersRef.current = { ctrl: false, shift: false, alt: false };
        setModifiers(modifiersRef.current);
      }
      const id = terminalIdRef.current;
      if (!id || !data) return;
      client.call("terminal.write", { terminalId: id, data }).catch(() => {
        // Best-effort: a write failing (e.g. the session just closed)
        // doesn't need its own UI treatment beyond what attach ending
        // already surfaces.
      });
    });
    return () => disposable.dispose();
  }, [client, createTerminal]);

  // The terminal's own resize (from fit() above, or any other resize) ->
  // terminal.resize, so the shell sees the real window size.
  useEffect(() => {
    const term = termRef.current;
    if (!term || !client) return;
    const disposable = term.onResize(({ cols, rows }) => {
      const id = terminalIdRef.current;
      if (!id) return;
      client.call("terminal.resize", { terminalId: id, cols, rows }).catch(() => {
        // Best-effort, same reasoning as terminal.write above.
      });
    });
    return () => disposable.dispose();
  }, [client, createTerminal]);

  // Selection tracking, for the Copy button's enabled state. A handle
  // that can't report it (the test fake) leaves Copy enabled.
  useEffect(() => {
    const term = termRef.current;
    if (!term?.onSelectionChange) return;
    setSelectionReportable(true);
    const disposable = term.onSelectionChange(() => {
      setHasSelection(Boolean(term.getSelection?.()));
    });
    return () => disposable.dispose();
  }, [createTerminal]);

  // Find (AC3): subscribes to the addon's own result-count/index reporting.
  // Declared after the terminal-creation effect above, so on first mount
  // termRef.current is already set by the time this one runs (React runs
  // one component's own effects in source order).
  useEffect(() => {
    const disposable = termRef.current?.find?.onDidChangeResults(setFindResult);
    return () => disposable?.dispose();
  }, [createTerminal]);

  // Terminal links (DT3-A): one Ctrl/Cmd+click handler for the provider
  // registered by setLinkHandler. Kept stable across App re-renders via a
  // ref -- App passes a fresh onOpenFile closure every render, and
  // re-registering the provider each time would churn xterm's hover state.
  const onOpenFileRef = useRef(onOpenFile);
  onOpenFileRef.current = onOpenFile;

  function showLinkNotice(): void {
    if (unmountedRef.current) return;
    setLinkNotice(LINK_NOTICE_TEXT);
    if (linkNoticeTimer.current !== null) clearTimeout(linkNoticeTimer.current);
    linkNoticeTimer.current = setTimeout(() => setLinkNotice(null), LINK_NOTICE_MS);
  }

  const handleLinkMatch = useCallback(
    (match: TerminalLinkMatch): void => {
      if (match.kind === "url") {
        // The matcher only yields http(s), but this check is what stands
        // between arbitrary text and the system browser, so it stays.
        if (!/^https?:\/\//i.test(match.url)) return;
        openExternalUrl(match.url);
        return;
      }
      const rel = resolveTerminalPath(match.path, task.WorktreePath);
      if (!rel || !client) {
        showLinkNotice();
        return;
      }
      // Daemon authority (AC3): only a successful stat -- a regular file
      // in the task's worktree -- opens anything; an error is the notice.
      client
        .call("file.stat", { taskId: task.ID, path: rel })
        .then(() => {
          onOpenFileRef.current?.(rel, match.line, match.col);
        })
        .catch(() => showLinkNotice());
    },
    [client, task],
  );

  useEffect(() => {
    const disposable = termRef.current?.setLinkHandler?.(handleLinkMatch);
    return () => disposable?.dispose();
  }, [handleLinkMatch, createTerminal]);

  useEffect(() => {
    unmountedRef.current = false;
    return () => {
      unmountedRef.current = true;
      if (linkNoticeTimer.current !== null) clearTimeout(linkNoticeTimer.current);
    };
  }, []);

  const openFind = useCallback(() => {
    if (!termRef.current?.find) return;
    setFindOpen(true);
  }, []);
  useActionHandler("pane.find", openFind, { enabled: findFocused, menuFallback: true });

  /** The terminal's "Send to agent" entries (DT3-C AC10): read the selection and the scrollback tail only when the menu opens, so the shown sizes are fresh. */
  const getSendEntries = useCallback((): SendEntry[] => {
    const selection = termRef.current?.getSelection?.() ?? "";
    const last = termRef.current?.getLastLines?.(100) ?? "";
    return [
      {
        id: "selection",
        label: "Selection",
        disabled: selection === "",
        detail: selection === "" ? "nothing selected" : formatBytes(buildTerminalBlock(selection, "selection").shownBytes),
        onSelect: () => send.sendText(selection, "selection", "Terminal selection"),
      },
      {
        id: "last-100",
        label: "Last 100 lines",
        disabled: last === "",
        detail: last === "" ? "no output" : formatBytes(buildTerminalBlock(last, "last 100 lines").shownBytes),
        onSelect: () => send.sendText(last, "last 100 lines", "Terminal output"),
      },
    ];
  }, [send]);

  useEffect(() => {
    if (findOpen) findBarRef.current?.focus();
  }, [findOpen]);

  const searchFind = useCallback((text: string, direction?: "next" | "previous") => {
    setFindQuery(text);
    termRef.current?.find?.search(text, direction);
  }, []);
  const nextFind = useCallback(() => searchFind(findQuery, "next"), [searchFind, findQuery]);
  const previousFind = useCallback(() => searchFind(findQuery, "previous"), [searchFind, findQuery]);
  const closeFind = useCallback(() => {
    termRef.current?.find?.clear();
    setFindOpen(false);
    setFindQuery("");
    setFindResult({ resultIndex: -1, resultCount: 0 });
    containerRef.current?.querySelector("textarea")?.focus();
  }, []);

  let findStatus = "";
  if (findQuery) {
    findStatus =
      findResult.resultCount === 0
        ? "No matches"
        : findResult.resultIndex < 0
          ? `${findResult.resultCount}`
          : `${findResult.resultIndex + 1}/${findResult.resultCount}`;
  }

  /**
   * Copy/paste without relying on the browser's own terminal-unfriendly
   * defaults (Ctrl+C is an interrupt in a shell, not a copy).
   *
   * Paste goes through terminal.write rather than into the emulator's
   * local buffer: the PTY is what echoes, so writing locally would show
   * the text twice and never send it.
   */
  async function handleCopy() {
    const text = termRef.current?.getSelection?.() ?? "";
    if (!text) return;
    try {
      await navigator.clipboard?.writeText(text);
    } catch {
      // Clipboard permission denied / no secure context -- the selection
      // is still there to copy by hand; nothing worth an error surface.
    }
  }

  async function handlePaste() {
    const id = terminalIdRef.current;
    if (!client || !id) return;
    setPasteError(null);
    try {
      const text = await navigator.clipboard?.readText();
      if (!text) return;
      await client.call("terminal.write", { terminalId: id, data: text });
    } catch (err) {
      // Unlike copy, a failed paste is invisible otherwise -- nothing
      // appears, and the user can't tell whether the shell ignored it.
      setPasteError(err instanceof Error ? err.message : String(err));
    }
  }

  /**
   * Restart an ended session (DT3-B AC8): one terminal.create into the
   * same xterm -- a dim separator line keeps the old output above the
   * new shell -- then attach through the live session's own attach()
   * wiring, without re-running the list/create effect.
   */
  useEffect(() => {
    setCursorHidden(endedStatus !== null);
  }, [endedStatus, setCursorHidden]);

  function handleRestart() {
    if (restartingRef.current || !client) return;
    restartingRef.current = true;
    setRestarting(true);
    setError(null);
    client
      .call<TerminalCreateResult>("terminal.create", { taskId: task.ID })
      .then(({ terminalId: id }) => {
        if (unmountedRef.current || !attachRef.current) return;
        termRef.current?.write("\r\n\x1b[2m--- restarted ---\x1b[0m\r\n");
        setEndedStatus(null);
        setOutputGone(false);
        attachRef.current(id);
      })
      .catch((err: unknown) => {
        if (!unmountedRef.current) setError(err instanceof Error ? err.message : String(err));
      })
      .finally(() => {
        restartingRef.current = false;
        if (!unmountedRef.current) setRestarting(false);
      });
  }

  function clearModifiers() {
    modifiersRef.current = { ctrl: false, shift: false, alt: false };
    setModifiers(modifiersRef.current);
  }

  function toggleModifier(modifier: TerminalModifier) {
    modifiersRef.current = { ...modifiersRef.current, [modifier]: !modifiersRef.current[modifier] };
    setModifiers(modifiersRef.current);
    termRef.current?.focus?.();
  }

  function sendKey(domKey: string) {
    const id = terminalIdRef.current;
    const data = encodeTerminalKey(terminalKeyInput(domKey, modifiersRef.current), {
      applicationCursorKeys: termRef.current?.applicationCursorKeys?.() ?? false,
    });
    if (client && id && data) {
      client.call("terminal.write", { terminalId: id, data }).catch(() => {
        // Best-effort, same reasoning as the onData wiring above.
      });
    }
    clearModifiers();
    termRef.current?.focus?.();
  }

  function toggleKeyboard() {
    const textarea = containerRef.current?.querySelector("textarea");
    if (textarea && textarea === document.activeElement) textarea.blur();
    else termRef.current?.focus?.();
  }

  return (
    <div className="flex h-full flex-col" onFocus={onFindFocus} onBlur={onFindBlur}>
      {(endedStatus || !terminalId) && (
        <p
          data-testid="terminal-status"
          className="flex flex-wrap items-center gap-2 border-b px-3 py-1 text-ui-sm text-foreground-subtle"
          title={terminalId ?? undefined}
        >
          {endedStatus ? `session ${endedStatus}` : "starting terminal…"}
          {endedStatus && (
            <>
              {outputGone && <span data-testid="terminal-output-gone">Its output is no longer kept.</span>}
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="max-sm:min-h-11"
                data-testid="terminal-restart"
                disabled={restarting}
                onClick={handleRestart}
              >
                Restart terminal
              </Button>
            </>
          )}
        </p>
      )}
      {connectionStatus === "reconnecting" && (
        <Alert
          testId="connection-banner"
          variant="warning"
          className="rounded-none border-x-0 border-t-0"
          description="Connection lost — reconnecting to the daemon…"
        />
      )}
      {endedStatus === "interrupted" && (
        <p className="px-3 py-1 text-ui-sm text-foreground-subtle" data-testid="terminal-ended">
          session ended: daemon restarted
        </p>
      )}
      {error && (
        <p className="px-3 py-1 text-ui-sm text-destructive" data-testid="terminal-error">
          {error}
        </p>
      )}
      {pasteError && (
        <p className="px-3 py-1 text-ui-sm text-destructive" data-testid="terminal-paste-error">
          paste failed: {pasteError}
        </p>
      )}
      {linkNotice && (
        <p data-testid="terminal-link-notice" className="px-3 py-1 text-ui-sm text-foreground-subtle">
          {linkNotice}
        </p>
      )}
      {/* A slim row of its own: a floating button would sit on top of the output's first line at 390. */}
      {send.canSend && (
        <div className="flex justify-end border-b bg-panel px-2 py-0.5" data-testid="terminal-send-row">
          <SendToAgentMenu testId="terminal-send-menu" getEntries={getSendEntries} />
        </div>
      )}
      <div
        data-testid="terminal-inset"
        className="relative min-h-0 flex-1 bg-panel p-2"
        // A chosen terminal theme paints its own background; the inset around xterm takes it too, so no panel-coloured frame shows.
        style={appearance.theme ? { backgroundColor: palette.background } : undefined}
      >
        {/* Inset lives on this wrapper, never on the fit host: FitAddon ignores the host's own padding. */}
        <div ref={containerRef} data-testid="terminal-container" className="terminal-xterm-shell h-full" />
        {findOpen && (
          <div className="absolute top-2 right-3 z-10">
            <FindBar
              ref={findBarRef}
              query={findQuery}
              status={findStatus}
              canNavigate={findResult.resultCount > 0}
              onQueryChange={(text) => searchFind(text)}
              onNext={nextFind}
              onPrevious={previousFind}
              onClose={closeFind}
            />
          </div>
        )}
      </div>
      {/*
       * Touch has neither the copy/paste keyboard shortcuts nor a hardware keyboard's Esc/Tab/Ctrl/arrows,
       * so a port of Paseo's mobile key bar sits pinned at the bottom -- hidden on pointer-fine devices
       * (Tailwind 4's `pointer-coarse:` variant). The margin lifts it above the on-screen keyboard, and
       * the safe-area padding applies only while the keyboard is closed.
       */}
      <TerminalKeyBar
        modifiers={modifiers}
        onToggleModifier={toggleModifier}
        onKey={sendKey}
        onCopy={() => void handleCopy()}
        onPaste={() => void handlePaste()}
        onToggleKeyboard={toggleKeyboard}
        copyDisabled={!terminalId || (selectionReportable && !hasSelection)}
        pasteDisabled={!terminalId}
        style={{
          marginBottom: keyboardInset,
          paddingBottom: keyboardInset > 0 ? undefined : "calc(0.5rem + env(safe-area-inset-bottom))",
        }}
      />
    </div>
  );
}
