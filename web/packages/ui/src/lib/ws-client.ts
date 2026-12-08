// WsClient implements the browser-side counterpart to smind's
// internal/wsapi WebSocket RPC protocol -- see internal/wsapi/wsapi.go's
// doc comment for the wire protocol, and internal/wsclient/wsclient.go for
// the Go client this is a second implementation of. It is not a new
// design: same envelope shape, same semantics (one persistent connection,
// many concurrent in-flight requests correlated by id, a streaming call
// variant whose event callback fires per-event off the wire before its
// terminal result, per-request cancellation via task.cancel without
// closing the connection), translated idiomatically to TS/browser
// WebSocket.
//
// One JSON object is sent per WebSocket text message, in one of five
// shapes:
//   - client -> server request:  {id, method, params}
//   - server -> client response: {id, result} or {id, error: {message}}
//   - server -> client event:    {id, event, params}
//   - client -> server cancel:   {method: "task.cancel", params: {id}}
//   - server -> client notification: {event: {topic, seq, payload}} -- an
//     ADR 0005 subscription push with no id and an object-valued event
//     field (versus a streaming event's string); see onNotification.

/** Wire envelope -- mirrors internal/wsapi's envelope exactly. */
export interface WireEnvelope {
  id?: string;
  method?: string;
  params?: unknown;
  result?: unknown;
  error?: { message: string; code?: string; data?: unknown };
  event?: string;
}

/**
 * One server-pushed notification per ADR 0005 (internal/wsapi/events.go's
 * eventNotification): a topic subscribed to via events.subscribe, a
 * per-connection monotonic seq starting at 1 (sequenced across all of the
 * connection's topics, so a client can detect gaps), and a topic-specific
 * payload. Travels in an envelope's event field with no id -- it is not a
 * response to any request.
 */
export interface DaemonNotification {
  topic: string;
  seq: number;
  payload: unknown;
}

/**
 * Thrown when the server's terminal response for a request was an error,
 * as opposed to a transport-level failure (connection lost, cancelled,
 * etc.) -- callers that care about the distinction can check
 * `instanceof RpcError`.
 */
export class RpcError extends Error {
  /** Machine-readable error kind from the daemon (rpcError.code), when it provides one -- e.g. "conflict" for a rejected conditional file.write. */
  readonly code?: string;
  /** Structured detail the daemon attached to the error (rpcError.data), e.g. a `gate_rejected` error's `findings`. */
  readonly data?: unknown;

  constructor(message: string, code?: string, data?: unknown) {
    super(message);
    this.name = "RpcError";
    this.code = code;
    this.data = data;
  }
}

/**
 * Thrown when a call's AbortSignal fired before its terminal response
 * arrived (mirroring the Go client's ctx.Err() return in the same
 * situation) -- either because the connection died while waiting on the
 * cancel to land, or because the server's own terminal response, once it
 * did land, was itself an error (in which case that error is discarded in
 * favor of reporting the cancellation, exactly like wsclient.go's
 * CallStream does).
 */
export class CallAbortedError extends Error {
  constructor(message = "call aborted") {
    super(message);
    this.name = "CallAbortedError";
  }
}

/**
 * Thrown when a call can't be completed because the connection is
 * (already, or becomes) closed.
 */
export class ConnectionClosedError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "ConnectionClosedError";
  }
}

/**
 * Invoked once per server-pushed event a streaming call receives, in
 * arrival order, before its terminal result/error. It must not block for
 * long: it runs synchronously off the socket's message handler, so a slow
 * EventFunc delays delivery of every other in-flight request's messages on
 * the same connection too -- exactly like wsclient.go's EventFunc doc
 * comment warns.
 */
export type EventFunc = (event: string, params: unknown) => void;

/**
 * The minimal surface WsClient needs from a WebSocket-like object --
 * satisfied by the real browser `WebSocket` and by lightweight fakes in
 * tests, so the RPC engine itself (this file) never has to construct a
 * live socket to be tested.
 */
export interface SocketLike {
  send(data: string): void;
  close(): void;
  addEventListener(type: "message", listener: (ev: { data: string }) => void): void;
  addEventListener(type: "close" | "error", listener: () => void): void;
}

interface InflightRequest {
  resolveTerm: (env: WireEnvelope) => void;
  onEvent?: EventFunc;
}

/** Options accepted by WsClient.call/callStream. */
export interface CallOptions {
  /**
   * If provided and it fires before the terminal response arrives, sends
   * task.cancel for this request's own id (not the whole connection) and
   * keeps waiting for its terminal response, so the caller can be sure the
   * request is no longer in flight server-side by the time call/callStream
   * returns -- see wsclient.go's CallStream doc comment.
   */
  signal?: AbortSignal;
}

/**
 * The public call/callStream surface of WsClient, factored out as an
 * interface so components that only need to issue RPCs (as opposed to
 * managing the connection itself) can depend on this instead of the
 * concrete class -- which in turn lets tests pass a plain-object fake
 * implementing just these two methods, the same way ws-client.test.ts's
 * FakeSocket fakes the layer *below* WsClient. A real WsClient instance
 * satisfies this structurally, no adapter needed.
 */
export interface WsClientLike {
  call<TResult = unknown>(method: string, params?: unknown, options?: CallOptions): Promise<TResult>;
  callStream<TResult = unknown>(
    method: string,
    params?: unknown,
    onEvent?: EventFunc,
    options?: CallOptions,
  ): Promise<TResult>;
}

/**
 * One WebSocket connection to a smind daemon's /ws endpoint, supporting
 * any number of concurrent in-flight requests (each identified by its own
 * request id), matching internal/wsclient.Client's contract.
 */
export class WsClient implements WsClientLike {
  private readonly socket: SocketLike;
  private readonly inflight = new Map<string, InflightRequest>();
  private readonly notificationListeners = new Set<(n: DaemonNotification) => void>();
  private nextId = 0;
  private closed = false;
  private closeError: Error | null = null;
  private closeWaiters: Array<() => void> = [];

  /**
   * Wraps an already-connected SocketLike. Prefer `WsClient.connect` to
   * open a real browser WebSocket and wait for it to be usable; this
   * constructor is what makes the RPC engine directly testable against a
   * fake socket without a real network connection.
   */
  constructor(socket: SocketLike) {
    this.socket = socket;
    socket.addEventListener("message", (ev) => this.handleMessage(ev.data));
    socket.addEventListener("close", () => this.failAll(new ConnectionClosedError("wsclient: connection closed")));
    socket.addEventListener("error", () => this.failAll(new ConnectionClosedError("wsclient: connection error")));
  }

  /**
   * Connects to `url` (expected to be a `ws(s)://.../ws?token=...` URL --
   * see `daemonWsUrl`) and resolves once the connection is open and usable,
   * mirroring wsclient.go's Dial. `protocols` carries a password-login
   * session token (see `sessionWsProtocols`); the daemon-token loopback path
   * passes none.
   */
  static connect(url: string, protocols?: string[]): Promise<WsClient> {
    // ADR-0052: the hosted build never dials a daemon socket directly (it goes through the relay's RelaySocket); this
    // constant removes the only `new WebSocket(` below from it.
    if (__SMIND_HOSTED__) return Promise.reject(new Error("this build has no direct daemon socket"));
    return new Promise((resolve, reject) => {
      const ws = protocols ? new WebSocket(url, protocols) : new WebSocket(url);
      const onOpen = () => {
        ws.removeEventListener("error", onError);
        resolve(new WsClient(ws));
      };
      const onError = () => {
        ws.removeEventListener("open", onOpen);
        reject(new ConnectionClosedError(`wsclient: failed to connect to ${redactToken(url)}`));
      };
      ws.addEventListener("open", onOpen, { once: true });
      ws.addEventListener("error", onError, { once: true });
    });
  }

  /** Closes the underlying connection; any request still in flight fails. */
  close(): void {
    this.socket.close();
  }

  /**
   * Registers callback to run once the connection closes for any reason --
   * an explicit close() call or the socket's own unrequested close/error
   * (see failAll) -- so a caller can tell the two apart itself (e.g. by
   * setting a flag right before calling close()) without WsClient needing
   * to know why it closed. Fires immediately, synchronously, if the
   * connection is already closed by the time this is called. This is the
   * seam the reconnect wrapper (lib/reconnect.ts) is built on -- see its
   * doc comment for why reconnect logic lives outside WsClient itself.
   */
  onClose(callback: () => void): void {
    if (this.closed) {
      callback();
      return;
    }
    this.closeWaiters.push(callback);
  }

  /**
   * Registers fn to be invoked for every ADR-0005 notification this
   * connection delivers, regardless of topic -- filtering by topic is the
   * listener's job, since the app holds one events.subscribe covering all
   * topics per connection (see hooks/use-daemon-events.ts, which owns that
   * subscription). Returns an unregister function so a consumer can detach
   * on unmount without disturbing other listeners or the connection.
   * Notifications are connection-scoped and live-only: a reconnect means a
   * brand-new WsClient that consumers must re-register against (the app's
   * client-reference swap already re-runs their effects).
   */
  onNotification(fn: (n: DaemonNotification) => void): () => void {
    this.notificationListeners.add(fn);
    return () => {
      this.notificationListeners.delete(fn);
    };
  }

  /**
   * Issues method with params and resolves with its terminal result once
   * it arrives. Only use this for methods that don't stream events --
   * use callStream for those.
   */
  call<TResult = unknown>(method: string, params?: unknown, options?: CallOptions): Promise<TResult> {
    return this.callStream<TResult>(method, params, undefined, options);
  }

  /**
   * Like call, but onEvent is invoked for every server-pushed event the
   * request receives before its terminal response, in arrival order and as
   * each is received off the wire (not buffered until the terminal
   * response) -- this is what makes real incremental streaming possible.
   */
  callStream<TResult = unknown>(
    method: string,
    params?: unknown,
    onEvent?: EventFunc,
    options?: CallOptions,
  ): Promise<TResult> {
    const id = String(++this.nextId);

    if (this.closed) {
      return Promise.reject(
        new ConnectionClosedError(`wsclient: connection closed: ${this.closeError?.message ?? "unknown"}`),
      );
    }

    const term = new Promise<WireEnvelope>((resolveTerm) => {
      this.inflight.set(id, { resolveTerm, onEvent });
    });

    try {
      this.send({ id, method, params: params ?? null });
    } catch (err) {
      this.inflight.delete(id);
      return Promise.reject(err);
    }

    const signal = options?.signal;
    if (!signal) {
      return term.then((env) => decodeTerminal<TResult>(env));
    }

    return this.awaitWithCancel<TResult>(id, term, signal);
  }

  /**
   * Races term against signal firing. If signal fires first, sends
   * task.cancel for id and keeps waiting for term (or the connection
   * closing) before resolving, matching wsclient.go's CallStream: if the
   * server's own completion raced the cancel and won, the real result
   * (success or not) is what decides the outcome only when it's a
   * success -- an error terminal response after a cancel is reported as
   * CallAbortedError instead, same as ctx.Err() there.
   */
  private async awaitWithCancel<TResult>(
    id: string,
    term: Promise<WireEnvelope>,
    signal: AbortSignal,
  ): Promise<TResult> {
    const aborted = waitForAbort(signal);
    const first = await Promise.race([
      term.then((env) => ({ kind: "term" as const, env })),
      aborted.then(() => ({ kind: "aborted" as const })),
    ]);

    if (first.kind === "term") {
      return decodeTerminal<TResult>(first.env);
    }

    // signal fired first: cancel just this request, not the connection.
    try {
      this.send({ method: "task.cancel", params: { id } });
    } catch {
      // Connection is already gone; failAll will have delivered (or will
      // shortly deliver) a terminal envelope to `term` below.
    }

    const { promise: closed, cancel: cancelWait } = this.waitClosed();
    const second = await Promise.race([
      term.then((env) => ({ kind: "term" as const, env })),
      closed.then(() => ({ kind: "closed" as const })),
    ]);
    // The response arrived first: drop our waiter so an aborted call does not
    // leave a resolver behind until the next close (#1376).
    cancelWait();

    if (second.kind === "closed") {
      throw new CallAbortedError();
    }
    try {
      return decodeTerminal<TResult>(second.env);
    } catch {
      // The terminal response, once it arrived, was itself an error --
      // report the cancellation rather than that (possibly-unrelated,
      // possibly-just-"cancelled") server error.
      throw new CallAbortedError();
    }
  }

  private waitClosed(): { promise: Promise<void>; cancel: () => void } {
    if (this.closed) return { promise: Promise.resolve(), cancel: () => {} };
    let waiter!: () => void;
    const promise = new Promise<void>((resolve) => {
      waiter = resolve;
      this.closeWaiters.push(resolve);
    });
    return { promise, cancel: () => this.removeCloseWaiter(waiter) };
  }

  private removeCloseWaiter(waiter: () => void): void {
    const i = this.closeWaiters.indexOf(waiter);
    if (i >= 0) this.closeWaiters.splice(i, 1);
  }

  /** Test seam (#1376): how many close waiters are still registered. */
  closeWaiterCount(): number {
    return this.closeWaiters.length;
  }

  private handleMessage(data: string): void {
    let env: WireEnvelope;
    try {
      env = JSON.parse(data);
    } catch {
      return;
    }

    // ADR-0005 notifications ({event: {topic, seq, payload}}, no id) are
    // connection-scoped pushes, not responses to anything -- they never
    // enter the inflight machinery below.
    const notification = parseNotification(env);
    if (notification) {
      this.notify(notification);
      return;
    }

    if (!env.id) return;

    const req = this.inflight.get(env.id);
    if (!req) return;

    if (env.event) {
      req.onEvent?.(env.event, env.params);
      return;
    }

    this.inflight.delete(env.id);
    req.resolveTerm(env);
  }

  /**
   * Fans one notification out to every registered listener. A listener
   * throwing must not break delivery to the others -- same isolation
   * failAll gives its closeWaiters (a consumer-side bug is not this
   * class's problem to propagate into breaking every other consumer).
   */
  private notify(n: DaemonNotification): void {
    for (const fn of this.notificationListeners) {
      try {
        fn(n);
      } catch (err) {
        console.error("wsclient: onNotification listener threw", err);
      }
    }
  }

  /**
   * Marks the connection closed and delivers a synthetic error terminal
   * response to every request still waiting on one, so no caller of
   * call/callStream can be left waiting forever past the connection dying.
   */
  private failAll(err: Error): void {
    if (this.closed) return;
    this.closed = true;
    this.closeError = err;

    // Snapshot the still-in-flight requests before clearing: this.inflight
    // and a same-reference alias would both see the clear, silently
    // dropping every pending request instead of failing it.
    const reqs = [...this.inflight.values()];
    this.inflight.clear();
    for (const req of reqs) {
      req.resolveTerm({ error: { message: err.message } });
    }

    const waiters = this.closeWaiters;
    this.closeWaiters = [];
    for (const resolve of waiters) {
      // onClose's doc comment promises every registered callback fires
      // exactly once -- one callback throwing must not stop the rest of
      // this loop from running (a caller-side bug in one callback isn't
      // this class's problem to propagate into breaking every other
      // caller's callback too).
      try {
        resolve();
      } catch (err) {
        console.error("wsclient: onClose callback threw", err);
      }
    }
  }

  private send(env: WireEnvelope): void {
    this.socket.send(JSON.stringify(env));
  }
}

/**
 * Recognizes an ADR-0005 notification envelope -- no id, and an
 * object-valued event field carrying a string topic (a streaming request
 * event has an id and a *string* event field, so the two can never be
 * confused). Anything malformed (missing topic, non-numeric seq, or an
 * event that isn't an object) is not a notification and returns null,
 * falling through to the existing id-routed handling which ignores it --
 * a bad push must never throw off the RPC engine.
 */
function parseNotification(env: WireEnvelope): DaemonNotification | null {
  if (env.id || typeof env.event !== "object" || env.event === null) return null;
  const e = env.event as { topic?: unknown; seq?: unknown; payload?: unknown };
  if (typeof e.topic !== "string") return null;
  // `resync` (journal-fed bus, E1) is the overflow signal of a connection whose
  // daemon has events.busFromJournal on: {seq, count, reason?}. It means what
  // event.dropped always meant, so it dispatches as one and every existing
  // refetch-on-drop listener keeps working.
  if (e.topic === "resync") {
    const p = e.payload as { count?: unknown; seq?: unknown; reason?: unknown } | undefined;
    const count = Number(p?.count) || 0;
    const reason = typeof p?.reason === "string" && p.reason !== "" ? p.reason : undefined;
    // `resync` rides along so client resume (E2) can tell an overflow (resume from `seq`) from a resubscribe the
    // daemon could not serve (`reason`: refetch the journaled keys).
    return { topic: "event.dropped", seq: Number(e.seq) || 0, payload: { count, resync: { seq: Number(p?.seq) || 0, reason } } };
  }
  return { topic: e.topic, seq: Number(e.seq) || 0, payload: e.payload };
}

function waitForAbort(signal: AbortSignal): Promise<void> {
  if (signal.aborted) return Promise.resolve();
  return new Promise((resolve) => signal.addEventListener("abort", () => resolve(), { once: true }));
}

function decodeTerminal<TResult>(env: WireEnvelope): TResult {
  if (env.error) {
    throw new RpcError(env.error.message, env.error.code, env.error.data);
  }
  return env.result as TResult;
}

/** Replaces any `token=` query value, so a URL can be shown or logged without leaking the daemon access token. */
export function redactToken(url: string): string {
  return url.replace(/([?&]token=)[^&#]*/g, "$1REDACTED");
}

/**
 * Builds the same-origin `ws(s)://.../ws?token=...` URL the daemon's /ws
 * endpoint expects -- see internal/wsapi.Handler's doc comment for why the
 * token travels as a query param rather than an Authorization header
 * (browser WebSocket can't set request headers on the upgrade).
 */
export function daemonWsUrl(token: string, loc: Pick<Location, "protocol" | "host"> = window.location): string {
  const scheme = loc.protocol === "https:" ? "wss:" : "ws:";
  return `${scheme}//${loc.host}/ws?token=${encodeURIComponent(token)}`;
}

/** Same-origin `ws(s)://.../ws` URL with no credential in it -- for session-token connections, which authenticate via subprotocol. */
export function daemonWsBaseUrl(loc: Pick<Location, "protocol" | "host"> = window.location): string {
  const scheme = loc.protocol === "https:" ? "wss:" : "ws:";
  return `${scheme}//${loc.host}/ws`;
}

/**
 * Subprotocols for a password-login session: the server selects "smind" and
 * reads the token from the "smind.bearer.<token>" entry, so the token never
 * appears in a URL (which proxies and access logs record).
 */
export function sessionWsProtocols(sessionToken: string): string[] {
  return ["smind", `smind.bearer.${sessionToken}`];
}
