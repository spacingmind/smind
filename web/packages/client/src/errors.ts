/**
 * Error returned by the smind daemon for an RPC request.
 * Preserves the daemon's machine-readable `code` and optional `data`.
 */
export class RpcError extends Error {
  readonly code?: string;
  readonly data?: unknown;

  constructor(message: string, code?: string, data?: unknown) {
    super(message);
    this.name = "RpcError";
    this.code = code;
    this.data = data;
  }
}

/**
 * Error thrown when the WebSocket connection to the smind daemon cannot be
 * established, closes, or drops while a request or stream is active.
 */
export class ConnectionClosedError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "ConnectionClosedError";
  }
}

/**
 * Error thrown when a caller aborts an in-flight RPC or event stream via
 * AbortSignal.
 */
export class CallAbortedError extends Error {
  constructor(message = "call aborted") {
    super(message);
    this.name = "CallAbortedError";
  }
}
