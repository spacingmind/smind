import { useEffect, useRef, useState } from "react";

import { cloneHostFromUrl } from "@/components/add-project/clone-step";
import { daemonSentence, hostLabelInSentence } from "@/lib/daemon-sentence";
import type { Workspace } from "@/lib/types";
import type { DaemonNotification, WsClient } from "@/lib/ws-client";

/**
 * The clone flow's client half (C3): workspace.clone starts an asynchronous
 * operation -- the start call answers with its id at once, and the daemon
 * reports progress and the one terminal state as ADR-0005 notifications on
 * the same connection:
 *
 *   workspace.clone.progress {id, output} -- git's bounded, batched output
 *   workspace.clone.done     {id, workspace} -- exactly once, on success
 *   workspace.clone.failed   {id, error, cancelled?} -- failure or a cancel
 *
 * The subscription precedes the start RPC, and events that arrive before
 * the start response names the operation (the early-event race the wire
 * contract calls out) are buffered and replayed against the id once it is
 * known. Events for any other id -- a stale one, or another operation's --
 * are ignored, and the listener detaches at every end, so a late event
 * after done, failure, cancel or unmount changes nothing.
 *
 * The connection is the operation's scope: closing it (or unmounting the
 * dialog) ends the wait here, and the daemon cancels the clone itself when
 * the initiating connection goes -- no orphan clone is left running for a
 * dialog that can no longer see it.
 */

/** The three topics the daemon publishes a clone's events on. */
const CLONE_TOPICS = ["workspace.clone.progress", "workspace.clone.done", "workspace.clone.failed"] as const;

/** What the start call sends (the wire contract's params, verbatim). */
export interface CloneStartParams {
  url: string;
  parent: string;
  name: string;
  title?: string;
}

/** workspace.clone.progress's payload. */
interface CloneProgressEvent {
  id: string;
  output: string;
}

/** workspace.clone.done's payload: the registered workspace, exactly once. */
interface CloneDoneEvent {
  id: string;
  workspace: Workspace;
}

/** workspace.clone.failed's payload: no workspace, and cancelled marks a person-driven stop. */
interface CloneFailedEvent {
  id: string;
  error: string;
  cancelled?: boolean;
}

/** How much of git's output is kept for the newest progress line (the daemon itself caps what it forwards). */
const OUTPUT_TAIL = 2048;

/** Git's authentication failures as the daemon words them (no credentials found, a refused key, prompts off). */
const AUTH_FAIL = /authentic|permission denied|could not read username|terminal prompts disabled|access denied|http 403|http 401/i;

/** The daemon's generic wording of its own sign-in guidance: a redacted clone error points at "the daemon host" by name-less phrase, and the person reads the host's own name instead (C3 AC7). */
const DAEMON_HOST_HINT = /on the daemon host/i;

/** The newest non-empty line of git's carriage-return progress output. */
function lastLine(output: string): string | null {
  const lines = output.split(/[\r\n]+/).filter((line) => line.trim() !== "");
  return lines.length > 0 ? lines[lines.length - 1] : null;
}

/**
 * The sentence a failure becomes. An authentication failure points at the
 * sign-in that fixes it -- git or gh, on the host that runs git, which is
 * the current connection, never a token field in this dialog; the daemon's
 * own generic sign-in wording ("on the daemon host") is rewritten with that
 * host's name; anything else is the daemon's wording, as one sentence.
 */
function failureSentence(message: string, url: string, hostName: string): string {
  if (AUTH_FAIL.test(message)) {
    // The remote, when the URL names one, then the host that runs git: the current connection.
    const host = cloneHostFromUrl(url);
    return `${host ? `Couldn't sign in to ${host}. ` : ""}Sign in with git or gh on ${hostLabelInSentence(hostName)}, then try again.`;
  }
  if (DAEMON_HOST_HINT.test(message)) {
    // The daemon words its sign-in guidance generically ("... on the daemon
    // host"): the person reads the host's own name there instead.
    return daemonSentence(message).replace(DAEMON_HOST_HINT, `on ${hostLabelInSentence(hostName)}`);
  }
  return daemonSentence(message);
}

/** How long a cancel waits for the daemon's terminal event before recovering the form (guards against a dropped terminal event on a flooded queue). */
const TERMINAL_FALLBACK_MS = 2500;

/** One in-flight clone: everything needed to consume its events and to end it. */
interface LiveClone {
  client: WsClient;
  /** The URL as submitted: the sign-in sentence names the host it clones from. */
  url: string;
  /** null until the start response arrives; every buffered and live event is matched against it. */
  opId: string | null;
  /** True if Cancel was clicked while awaiting the start RPC's {id} response. */
  cancelRequested: boolean;
  /** Safety timer started after a cancel RPC so a dropped terminal event can never wedge the UI. */
  fallbackTimer: ReturnType<typeof setTimeout> | null;
  /** Events that arrived before the start response named the operation. */
  buffered: DaemonNotification[];
  /** The accumulated output tail, for the newest progress line. */
  output: string;
  /** Detaches the notification listener; the close listener is guarded by liveness instead (WsClient's onClose cannot be unregistered). */
  offNotification: () => void;
  /** Resolves the start promise; called exactly once, at every end. */
  resolve: () => void;
}

export function useWorkspaceClone({
  client,
  hostName,
  onDone,
  onFailed,
}: {
  client: WsClient | null;
  /** The current connection's name: the sign-in sentence names it, because the credentials live on the daemon host. */
  hostName: string;
  /** Called with the registered workspace when the done event lands: recents and the done state are the dialog's. */
  onDone: (workspace: Workspace) => void;
  /** Called when a clone failed and was not cancelled: the sentence goes to the form's error row, the fields stay. */
  onFailed: (failure: { message: string }) => void;
}): {
  /** A clone is running: the method cards, competing submits and the fields' footer answer to it. */
  pending: boolean;
  /** The newest progress line while pending; null until git has said anything. */
  progress: string | null;
  /** Starts a clone; resolves at its end -- done, failed, cancelled, or the connection closing. */
  start: (params: CloneStartParams) => Promise<void>;
  /** Cancels the in-flight clone and frees the form; a cancel call that itself fails leaves it retryable. */
  cancel: () => Promise<void>;
} {
  const [pending, setPending] = useState(false);
  const [progress, setProgress] = useState<string | null>(null);
  const liveRef = useRef<LiveClone | null>(null);
  const mountedRef = useRef(true);
  const handlers = useRef({ onDone, onFailed, hostName });
  handlers.current = { onDone, onFailed, hostName };

  /** Ends a live clone: detaches, clears the pending state, resolves the start promise. */
  function end(s: LiveClone): void {
    if (liveRef.current !== s) return;
    liveRef.current = null;
    if (s.fallbackTimer !== null) {
      clearTimeout(s.fallbackTimer);
      s.fallbackTimer = null;
    }
    s.offNotification();
    if (mountedRef.current) {
      setPending(false);
      setProgress(null);
    }
    s.resolve();
  }

  function endWithFailure(s: LiveClone, message: string): void {
    end(s);
    if (mountedRef.current) {
      handlers.current.onFailed({ message });
    }
  }

  /** Arms a fallback timer so a lost terminal event after cancel never spins forever. */
  function armTerminalFallback(s: LiveClone, cancelled: boolean): void {
    if (s.fallbackTimer !== null) return;
    s.fallbackTimer = setTimeout(() => {
      if (liveRef.current !== s) return;
      if (cancelled) {
        end(s);
      } else {
        endWithFailure(s, "The clone finished, but its result was lost. Check the project list before retrying.");
      }
    }, TERMINAL_FALLBACK_MS);
  }

  /** Applies one clone event to the live clone it belongs to (matched by id; anything else is ignored). */
  function consume(s: LiveClone, n: DaemonNotification): void {
    if (n.topic === "workspace.clone.progress") {
      const p = n.payload as Partial<CloneProgressEvent>;
      if (p.id !== s.opId) return;
      s.output = `${s.output}${typeof p.output === "string" ? p.output : ""}`.slice(-OUTPUT_TAIL);
      setProgress(lastLine(s.output));
      return;
    }
    if (n.topic === "workspace.clone.done") {
      const p = n.payload as Partial<CloneDoneEvent>;
      if (p.id !== s.opId) return;
      if (!p.workspace || typeof p.workspace.Path !== "string") {
        endWithFailure(s, "The clone finished, but the workspace payload was incomplete.");
        return;
      }
      end(s);
      handlers.current.onDone(p.workspace);
      return;
    }
    if (n.topic === "workspace.clone.failed") {
      const p = n.payload as Partial<CloneFailedEvent>;
      if (p.id !== s.opId) return;
      end(s);
      // A cancelled clone is back at the form, not an error: nothing failed.
      if (p.cancelled !== true) {
        const message = typeof p.error === "string" && p.error !== "" ? p.error : "The clone failed.";
        handlers.current.onFailed({ message: failureSentence(message, s.url, handlers.current.hostName) });
      }
    }
  }

  function onNotification(n: DaemonNotification): void {
    const s = liveRef.current;
    if (!s) return; // terminal or unmounted: late events are ignored
    if (!(CLONE_TOPICS as readonly string[]).includes(n.topic)) return;
    if (s.opId === null) {
      s.buffered.push(n);
      return;
    }
    consume(s, n);
  }

  async function sendCancel(s: LiveClone, id: string): Promise<void> {
    try {
      const r = await s.client.call<{ cancelled: boolean }>("workspace.clone.cancel", { id });
      if (liveRef.current !== s) return;
      // Keep listening for the daemon's terminal event: if the clone already
      // published before cancel took effect, workspace.clone.done still lands
      // cleanly instead of being discarded; if cancelled, workspace.clone.failed
      // (cancelled: true) frees the form once cleanup completes.
      armTerminalFallback(s, r.cancelled === true);
    } catch {
      // The cancel call itself failed: the wait continues and the Cancel
      // button stays live, so the person can retry it. A closing connection
      // still ends the wait (and the daemon cancels the clone itself).
    }
  }

  async function start(params: CloneStartParams): Promise<void> {
    const c = client;
    if (!c || liveRef.current || !mountedRef.current) return;
    return new Promise<void>((resolve) => {
      const s: LiveClone = {
        client: c,
        url: params.url,
        opId: null,
        cancelRequested: false,
        fallbackTimer: null,
        buffered: [],
        output: "",
        offNotification: () => {},
        resolve,
      };
      liveRef.current = s;
      s.offNotification = c.onNotification(onNotification);
      // The connection dying ends the wait: the daemon cancels the clone when the initiating connection goes.
      c.onClose(() => {
        if (liveRef.current !== s) return;
        endWithFailure(s, `Lost the connection to ${hostLabelInSentence(handlers.current.hostName)}; the clone was stopped.`);
      });
      setPending(true);
      setProgress(null);
      void (async () => {
        try {
          // Subscribe before the start RPC, so an event published before the
          // id response is still delivered (buffered above, replayed below).
          await c.call("events.subscribe", { topics: [...CLONE_TOPICS] });
          if (liveRef.current !== s || !mountedRef.current) {
            end(s);
            return;
          }
          const started = await c.call<{ id: string }>("workspace.clone", params);
          if (liveRef.current !== s || !mountedRef.current) {
            // Ended while starting (the dialog unmounted, or the connection
            // closed): nobody is listening for this operation's events any
            // more, so stop it on the daemon instead of leaving an orphan
            // clone to run to completion unseen. A closed connection rejects
            // the call, which the daemon's own disconnect-cancel covers.
            void c.call("workspace.clone.cancel", { id: started.id }).catch(() => {});
            return;
          }
          s.opId = started.id;
          for (const n of s.buffered.splice(0)) consume(s, n);
          if (liveRef.current === s && s.cancelRequested) {
            await sendCancel(s, started.id);
          }
        } catch (err) {
          endWithFailure(s, failureSentence(err instanceof Error ? err.message : String(err), s.url, handlers.current.hostName));
        }
      })();
    });
  }

  async function cancel(): Promise<void> {
    const s = liveRef.current;
    if (!s) return;
    if (s.opId === null) {
      s.cancelRequested = true;
      return;
    }
    await sendCancel(s, s.opId);
  }

  // Leaving the dialog mid-clone asks the daemon to stop the operation and
  // detaches, resolving the start promise without touching state: the
  // component is gone, and late events have no listener left to reach.
  useEffect(
    () => {
      mountedRef.current = true;
      return () => {
        mountedRef.current = false;
        const s = liveRef.current;
        if (!s) return;
        if (s.fallbackTimer !== null) {
          clearTimeout(s.fallbackTimer);
          s.fallbackTimer = null;
        }
        if (s.opId !== null) {
          void s.client.call("workspace.clone.cancel", { id: s.opId }).catch(() => {});
        }
        liveRef.current = null;
        s.offNotification();
        s.resolve();
      };
    },
    [],
  );

  return { pending, progress, start, cancel };
}
