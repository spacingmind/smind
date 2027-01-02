import { RpcError, type CallOptions, type EventFunc, type WsClientLike } from "@/lib/ws-client";

/** One call recorded by FakeWsClient, kept pending until the test resolves/rejects it (or emits events on it). */
export interface RecordedCall {
  method: string;
  params: unknown;
  onEvent?: EventFunc;
  options?: CallOptions;
  resolve: (value: unknown) => void;
  reject: (err: unknown) => void;
}

/**
 * A fake implementing WsClientLike's public surface (call/callStream) --
 * not a fake WebSocket underneath WsClient, which ws-client.test.ts's
 * FakeSocket already covers one level down (see that file's doc comment).
 * Every call is recorded and left pending: tests drive resolution/events
 * by hand via `nth`/`emit`, so component tests can exercise exact
 * ordering and race scenarios (backfill before live chunks, a stale fetch
 * resolving after the selection moved on, abort-not-stop on unmount)
 * deterministically, without a real network round trip.
 */
export class FakeWsClient implements WsClientLike {
  calls: RecordedCall[] = [];

  call<TResult = unknown>(method: string, params?: unknown, options?: CallOptions): Promise<TResult> {
    return this.callStream<TResult>(method, params, undefined, options);
  }

  callStream<TResult = unknown>(
    method: string,
    params?: unknown,
    onEvent?: EventFunc,
    options?: CallOptions,
  ): Promise<TResult> {
    // The shared run-list query (runListQueryOptions, read by the composer chip) is the only param-less run.list
    // that carries a query signal; answer it empty and unrecorded so nth("run.list", n) keeps meaning the timeline's.
    if (method === "run.list" && params === undefined && options?.signal) return Promise.resolve([] as TResult);
    // Answered as a daemon too old for tool sets (everything shown), unrecorded; a test about them overrides callStream.
    if (method === "tools.list") return Promise.reject(new RpcError("unknown method: tools.list", "method_not_found"));
    return new Promise<TResult>((resolve, reject) => {
      this.calls.push({
        method,
        params,
        onEvent,
        options,
        resolve: resolve as (value: unknown) => void,
        reject,
      });
    });
  }

  /** Returns the nth (0-indexed, in call order) recorded call for method. Throws if it hasn't happened yet. */
  nth(method: string, index = 0): RecordedCall {
    const matches = this.calls.filter((c) => c.method === method);
    const call = matches[index];
    if (!call) throw new Error(`no call #${index} to ${method} recorded (have ${matches.length})`);
    return call;
  }

  private pushListeners = new Set<(n: { topic: string; payload: unknown }) => void>();

  /** What the real WsClient offers `useDaemonEvents` (the event -> query-cache bridge). */
  onNotification(listener: (n: { topic: string; payload: unknown }) => void): () => void {
    this.pushListeners.add(listener);
    return () => this.pushListeners.delete(listener);
  }

  /** Pushes a daemon notification (an ADR 0005/0009 event) to whoever bridged this client; wrap in `act`. */
  pushNotification(topic: string, payload: unknown): void {
    for (const listener of this.pushListeners) listener({ topic, payload });
  }

  /** Fires a server-pushed event on the nth recorded call for method. */
  emit(method: string, index: number, event: string, params: unknown): void {
    this.nth(method, index).onEvent?.(event, params);
  }

  private closeListeners = new Set<() => void>();
  // Named to not collide with the real WsClient's own private `closed`: tests
  // cast FakeWsClient into WsClient, and two same-named privates reduce that
  // intersection to `never`.
  private connectionClosed = false;

  /** What the real WsClient offers its close-path consumers (WsClient.onClose: no unregister, fires once). */
  onClose(callback: () => void): void {
    if (this.connectionClosed) {
      callback();
      return;
    }
    this.closeListeners.add(callback);
  }

  /** The connection dies: every registered close callback fires, as WsClient.failAll does. */
  close(): void {
    if (this.connectionClosed) return;
    this.connectionClosed = true;
    for (const callback of this.closeListeners) callback();
  }
}
