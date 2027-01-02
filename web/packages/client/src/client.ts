import { redactToken, resolveDaemonConnection, type ConnectOptions } from "./config.ts";
import { CallAbortedError, ConnectionClosedError, RpcError } from "./errors.ts";
import type {
  CallOptions,
  ModelSuggestions,
  ModelSuggestParams,
  ProviderListParams,
  ProviderListResult,
  RunEvent,
  RunStartParams,
  RunStartResult,
  RunWaitResult,
  SmindClient,
  Task,
  TaskArchiveParams,
  TaskCreateParams,
  TaskListParams,
  Workspace,
} from "./types.ts";

interface WireEnvelope {
  id?: string;
  method?: string;
  params?: unknown;
  result?: unknown;
  error?: { message: string; code?: string; data?: unknown };
  event?: string | Record<string, unknown>;
}

interface InflightRequest {
  resolve: (env: WireEnvelope) => void;
  reject: (err: Error) => void;
  onEvent?: (event: string, params: unknown) => void;
}

type WebSocketCtorWithHeaders = new (
  url: string,
  init?: { headers?: Record<string, string> },
) => WebSocket;

function openWebSocket(wsUrl: string, token: string, signal?: AbortSignal): Promise<WebSocket> {
  if (typeof globalThis.WebSocket !== "function") {
    return Promise.reject(
      new ConnectionClosedError("global WebSocket is unavailable (requires Node 22+ or Bun)"),
    );
  }
  if (signal?.aborted) {
    return Promise.reject(new CallAbortedError("connect aborted"));
  }

  return new Promise((resolve, reject) => {
    let ws: WebSocket;
    if (token && "Bun" in globalThis) {
      // Bun's WebSocket supports custom upgrade headers (required when the daemon has a password).
      const Ctor = globalThis.WebSocket as unknown as WebSocketCtorWithHeaders;
      ws = new Ctor(wsUrl, { headers: { Authorization: `Bearer ${token}` } });
    } else {
      ws = new WebSocket(wsUrl);
    }

    let settled = false;
    const cleanup = () => {
      ws.removeEventListener("open", onOpen);
      ws.removeEventListener("error", onError);
      ws.removeEventListener("close", onClose);
      signal?.removeEventListener("abort", onAbort);
    };

    const onOpen = () => {
      if (settled) return;
      settled = true;
      cleanup();
      resolve(ws);
    };

    const onError = () => {
      if (settled) return;
      settled = true;
      cleanup();
      reject(new ConnectionClosedError(`smind: failed to connect to ${redactToken(wsUrl)}`));
    };

    const onClose = () => {
      if (settled) return;
      settled = true;
      cleanup();
      reject(new ConnectionClosedError(`smind: connection closed during handshake to ${redactToken(wsUrl)}`));
    };

    const onAbort = () => {
      if (settled) return;
      settled = true;
      cleanup();
      try {
        ws.close();
      } catch {
        // ignore
      }
      reject(new CallAbortedError("connect aborted"));
    };

    ws.addEventListener("open", onOpen);
    ws.addEventListener("error", onError);
    ws.addEventListener("close", onClose);
    signal?.addEventListener("abort", onAbort, { once: true });
  });
}

function decodeTerminal<TResult>(env: WireEnvelope): TResult {
  if (env.error) {
    throw new RpcError(env.error.message, env.error.code, env.error.data);
  }
  return env.result as TResult;
}

class DaemonConnection {
  private readonly socket: WebSocket;
  private readonly inflight = new Map<string, InflightRequest>();
  private nextId = 0;
  private closed = false;
  private closeError: ConnectionClosedError | null = null;
  private closeWaiters: Array<() => void> = [];

  constructor(socket: WebSocket) {
    this.socket = socket;
    socket.addEventListener("message", (ev) => {
      const data = typeof ev.data === "string" ? ev.data : String(ev.data);
      this.handleMessage(data);
    });
    socket.addEventListener("close", () => {
      this.failAll(new ConnectionClosedError("smind: daemon connection closed"));
    });
    socket.addEventListener("error", () => {
      this.failAll(new ConnectionClosedError("smind: daemon connection error"));
    });
  }

  close(): void {
    this.failAll(new ConnectionClosedError("smind: client closed"));
    try {
      this.socket.close();
    } catch {
      // ignore
    }
  }

  call<TResult = unknown>(method: string, params?: unknown, options?: CallOptions): Promise<TResult> {
    return this.callStream<TResult>(method, params, undefined, options);
  }

  callStream<TResult = unknown>(
    method: string,
    params: unknown,
    onEvent?: (event: string, params: unknown) => void,
    options?: CallOptions,
  ): Promise<TResult> {
    if (this.closed) {
      return Promise.reject(
        this.closeError ?? new ConnectionClosedError("smind: daemon connection closed"),
      );
    }
    if (options?.signal?.aborted) {
      return Promise.reject(new CallAbortedError());
    }

    const id = String(++this.nextId);
    const term = new Promise<WireEnvelope>((resolve, reject) => {
      this.inflight.set(id, { resolve, reject, onEvent });
    });

    try {
      this.send({ id, method, params: params ?? null });
    } catch (err) {
      this.inflight.delete(id);
      return Promise.reject(
        err instanceof ConnectionClosedError
          ? err
          : new ConnectionClosedError(`smind: send ${method}: ${err instanceof Error ? err.message : String(err)}`),
      );
    }

    const signal = options?.signal;
    if (!signal) {
      return term.then((env) => decodeTerminal<TResult>(env));
    }

    return this.awaitWithCancel<TResult>(id, term, signal);
  }

  streamEvents(
    method: string,
    params: unknown,
    options?: CallOptions,
  ): AsyncIterable<RunEvent> {
    const conn = this;
    return {
      [Symbol.asyncIterator](): AsyncIterator<RunEvent> {
        const queue: RunEvent[] = [];
        let waiting:
          | {
              resolve: (r: IteratorResult<RunEvent>) => void;
              reject: (err: unknown) => void;
            }
          | null = null;
        let done = false;
        let terminalError: unknown = null;
        const cancelCtrl = new AbortController();

        const onExternalAbort = () => cancelCtrl.abort();
        if (options?.signal) {
          if (options.signal.aborted) {
            cancelCtrl.abort();
          } else {
            options.signal.addEventListener("abort", onExternalAbort, { once: true });
          }
        }

        const wake = () => {
          if (!waiting) return;
          const w = waiting;
          if (queue.length > 0) {
            waiting = null;
            w.resolve({ value: queue.shift()!, done: false });
            return;
          }
          if (done) {
            waiting = null;
            if (terminalError !== null) {
              const err = terminalError;
              terminalError = null;
              w.reject(err);
            } else {
              w.resolve({ value: undefined, done: true });
            }
          }
        };

        const donePromise = conn
          .callStream(
            method,
            params,
            (event, evParams) => {
              if (done) return;
              queue.push({ event, params: evParams });
              wake();
            },
            { signal: cancelCtrl.signal },
          )
          .then(
            () => {
              done = true;
              options?.signal?.removeEventListener("abort", onExternalAbort);
              wake();
            },
            (err) => {
              done = true;
              options?.signal?.removeEventListener("abort", onExternalAbort);
              // Suppress CallAbortedError when the consumer closed the iterator
              // via return()/break; keep it if the caller's own signal fired.
              if (err instanceof CallAbortedError && !options?.signal?.aborted) {
                terminalError = null;
              } else {
                terminalError = err;
              }
              wake();
            },
          );

        return {
          next(): Promise<IteratorResult<RunEvent>> {
            if (queue.length > 0) {
              return Promise.resolve({ value: queue.shift()!, done: false });
            }
            if (done) {
              if (terminalError !== null) {
                const err = terminalError;
                terminalError = null;
                return Promise.reject(err);
              }
              return Promise.resolve({ value: undefined, done: true });
            }
            return new Promise((resolve, reject) => {
              waiting = { resolve, reject };
            });
          },
          async return(): Promise<IteratorResult<RunEvent>> {
            if (!done) {
              cancelCtrl.abort();
              await donePromise;
            }
            queue.length = 0;
            return { value: undefined, done: true };
          },
        };
      },
    };
  }

  private async awaitWithCancel<TResult>(
    id: string,
    term: Promise<WireEnvelope>,
    signal: AbortSignal,
  ): Promise<TResult> {
    let onAbort: (() => void) | undefined;
    const aborted = new Promise<void>((resolve) => {
      if (signal.aborted) {
        resolve();
        return;
      }
      onAbort = () => resolve();
      signal.addEventListener("abort", onAbort, { once: true });
    });

    type RaceResult =
      | { kind: "term"; env: WireEnvelope }
      | { kind: "err"; err: unknown }
      | { kind: "aborted" };

    const first = await Promise.race<RaceResult>([
      term.then(
        (env) => ({ kind: "term" as const, env }),
        (err) => ({ kind: "err" as const, err }),
      ),
      aborted.then(() => ({ kind: "aborted" as const })),
    ]);

    if (onAbort) signal.removeEventListener("abort", onAbort);

    if (first.kind === "term") return decodeTerminal<TResult>(first.env);
    if (first.kind === "err") throw first.err;

    try {
      this.send({ method: "task.cancel", params: { id } });
    } catch {
      // Connection already gone; waitClosed / term rejection handles it.
    }

    const { promise: closed, cancel: cancelWait } = this.waitClosed();
    const second = await Promise.race<RaceResult | { kind: "closed" }>([
      term.then(
        (env) => ({ kind: "term" as const, env }),
        (err) => ({ kind: "err" as const, err }),
      ),
      closed.then(() => ({ kind: "closed" as const })),
    ]);
    cancelWait();

    if (second.kind === "term") {
      try {
        return decodeTerminal<TResult>(second.env);
      } catch {
        throw new CallAbortedError();
      }
    }
    throw new CallAbortedError();
  }

  private waitClosed(): { promise: Promise<void>; cancel: () => void } {
    if (this.closed) return { promise: Promise.resolve(), cancel: () => {} };
    let waiter!: () => void;
    const promise = new Promise<void>((resolve) => {
      waiter = resolve;
      this.closeWaiters.push(resolve);
    });
    return {
      promise,
      cancel: () => {
        const idx = this.closeWaiters.indexOf(waiter);
        if (idx >= 0) this.closeWaiters.splice(idx, 1);
      },
    };
  }

  private handleMessage(data: string): void {
    let env: WireEnvelope;
    try {
      env = JSON.parse(data) as WireEnvelope;
    } catch {
      return;
    }
    if (!env.id) return;

    const req = this.inflight.get(env.id);
    if (!req) return;

    if (typeof env.event === "string" && env.event !== "") {
      req.onEvent?.(env.event, env.params);
      return;
    }

    this.inflight.delete(env.id);
    req.resolve(env);
  }

  private failAll(err: ConnectionClosedError): void {
    if (this.closed) return;
    this.closed = true;
    this.closeError = err;

    const reqs = [...this.inflight.values()];
    this.inflight.clear();
    for (const req of reqs) {
      req.reject(err);
    }

    const waiters = this.closeWaiters;
    this.closeWaiters = [];
    for (const resolve of waiters) {
      resolve();
    }
  }

  private send(env: WireEnvelope): void {
    this.socket.send(JSON.stringify(env));
  }
}

/**
 * Connects to a running smind daemon over WebSocket.
 * Defaults to `SMIND_HOME` (or `~/.smind`) for port and token, matching the CLI.
 */
export async function connect(options: ConnectOptions = {}): Promise<SmindClient> {
  const { wsUrl, token } = resolveDaemonConnection(options);
  const socket = await openWebSocket(wsUrl, token, options.signal);
  const conn = new DaemonConnection(socket);

  return {
    workspaces: {
      list(callOptions?: CallOptions): Promise<Workspace[]> {
        return conn.call<Workspace[]>("workspace.list", {}, callOptions);
      },
    },
    tasks: {
      create(params: TaskCreateParams, callOptions?: CallOptions): Promise<Task> {
        return conn.call<Task>("task.create", params, callOptions);
      },
      list(params: TaskListParams, callOptions?: CallOptions): Promise<Task[]> {
        return conn.call<Task[]>("task.list", params, callOptions);
      },
      archive(params: TaskArchiveParams | number, callOptions?: CallOptions): Promise<Task> {
        const wireParams = typeof params === "number" ? { id: params } : params;
        return conn.call<Task>("task.archive", wireParams, callOptions);
      },
    },
    runs: {
      start(params: RunStartParams, callOptions?: CallOptions): Promise<RunStartResult> {
        return conn.call<RunStartResult>("run.start", params, callOptions);
      },
      async stop(runId: string, callOptions?: CallOptions): Promise<void> {
        await conn.call("run.stop", { runId }, callOptions);
      },
      wait(runId: string, callOptions?: CallOptions): Promise<RunWaitResult> {
        return conn.call<RunWaitResult>("run.attach", { runId }, callOptions);
      },
      events(runId: string, callOptions?: CallOptions): AsyncIterable<RunEvent> {
        return conn.streamEvents("run.attach", { runId }, callOptions);
      },
    },
    models: {
      suggest(params: ModelSuggestParams, callOptions?: CallOptions): Promise<ModelSuggestions> {
        return conn.call<ModelSuggestions>("model.suggest", params, callOptions);
      },
    },
    providers: {
      list(params?: ProviderListParams, callOptions?: CallOptions): Promise<ProviderListResult> {
        return conn.call<ProviderListResult>("provider.list", params ?? {}, callOptions);
      },
    },
    call<TResult = unknown>(method: string, params?: unknown, callOptions?: CallOptions): Promise<TResult> {
      return conn.call<TResult>(method, params, callOptions);
    },
    close(): void {
      conn.close();
    },
  };
}
