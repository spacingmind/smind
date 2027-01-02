import { createHash } from "node:crypto";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createServer, type IncomingMessage, type Server } from "node:http";
import type { Duplex } from "node:stream";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import { parseServerPortFromConfig } from "./config.ts";
import {
  CallAbortedError,
  ConnectionClosedError,
  RpcError,
  connect,
  type RunEvent,
} from "./index.ts";

const WS_MAGIC = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11";

interface BunServer {
  port: number;
  stop(closeActiveConnections?: boolean): void;
  upgrade(req: Request): boolean;
}
interface BunWs {
  send(data: string): void;
  close(): void;
  terminate(): void;
}
interface BunGlobal {
  serve(opts: {
    port: number;
    hostname: string;
    fetch(req: Request, server: BunServer): Response | undefined;
    websocket: {
      open(ws: BunWs): void;
      message(ws: BunWs, msg: string | Uint8Array): void;
      close(ws: BunWs): void;
    };
  }): BunServer;
}

async function startBunFakeWsServer(opts: FakeServerOptions): Promise<{
  port: number;
  url: string;
  sockets: FakeSocket[];
  requests: IncomingMessage[];
  close: () => Promise<void>;
}> {
  const bun = (globalThis as unknown as { Bun: BunGlobal }).Bun;
  const sockets = new Set<FakeSocket>();
  const wsMap = new WeakMap<BunWs, FakeSocket>();

  const srv = bun.serve({
    port: 0,
    hostname: "127.0.0.1",
    fetch(req, server) {
      const url = new URL(req.url);
      if (opts.expectedToken) {
        const headerOk = req.headers.get("authorization") === `Bearer ${opts.expectedToken}`;
        const queryOk = url.searchParams.get("token") === opts.expectedToken;
        if (!headerOk && !queryOk) {
          return new Response("Unauthorized", { status: 401 });
        }
      }
      if (server.upgrade(req)) return undefined;
      return new Response("Bad Request", { status: 400 });
    },
    websocket: {
      open(ws) {
        const fakeSock: FakeSocket = {
          send(obj: unknown) {
            ws.send(JSON.stringify(obj));
          },
          close() {
            ws.close();
          },
          destroy() {
            ws.terminate();
          },
        };
        wsMap.set(ws, fakeSock);
        sockets.add(fakeSock);
      },
      message(ws, raw) {
        const fakeSock = wsMap.get(ws);
        if (!fakeSock) return;
        const text = typeof raw === "string" ? raw : Buffer.from(raw).toString("utf8");
        opts.onMessage?.(JSON.parse(text) as WireMessage, fakeSock);
      },
      close(ws) {
        const fakeSock = wsMap.get(ws);
        if (fakeSock) sockets.delete(fakeSock);
      },
    },
  });

  return {
    port: srv.port,
    url: `ws://127.0.0.1:${srv.port}/ws`,
    get sockets() {
      return [...sockets];
    },
    requests: [],
    close: async () => {
      srv.stop(true);
    },
  };
}

interface FakeSocket {
  send(obj: unknown): void;
  close(): void;
  destroy(): void;
}

interface WireMessage {
  id?: string;
  method?: string;
  params?: unknown;
}

interface FakeServerOptions {
  expectedToken?: string;
  onMessage?: (msg: WireMessage, sock: FakeSocket) => void;
  onConnect?: (req: IncomingMessage, sock: FakeSocket) => void;
}

function encodeTextFrame(text: string): Buffer {
  const payload = Buffer.from(text, "utf8");
  let header: Buffer;
  if (payload.length < 126) {
    header = Buffer.from([0x81, payload.length]);
  } else if (payload.length < 65536) {
    header = Buffer.alloc(4);
    header[0] = 0x81;
    header[1] = 126;
    header.writeUInt16BE(payload.length, 2);
  } else {
    header = Buffer.alloc(10);
    header[0] = 0x81;
    header[1] = 127;
    header.writeBigUInt64BE(BigInt(payload.length), 2);
  }
  return Buffer.concat([header, payload]);
}

function startFakeWsServer(opts: FakeServerOptions = {}): Promise<{
  port: number;
  url: string;
  sockets: FakeSocket[];
  requests: IncomingMessage[];
  close: () => Promise<void>;
}> {
  if ("Bun" in globalThis) {
    return startBunFakeWsServer(opts);
  }
  return new Promise((resolve, reject) => {
    const sockets = new Set<FakeSocket>();
    const rawSockets = new Set<Duplex>();
    const requests: IncomingMessage[] = [];

    const server: Server = createServer((_req, res) => {
      res.writeHead(404);
      res.end();
    });

    server.on("upgrade", (req, socket) => {
      requests.push(req);
      const url = new URL(req.url ?? "/", "http://127.0.0.1");
      if (opts.expectedToken) {
        const authHeader = req.headers.authorization;
        const headerOk = authHeader === `Bearer ${opts.expectedToken}`;
        const queryOk = url.searchParams.get("token") === opts.expectedToken;
        if (!headerOk && !queryOk) {
          socket.write("HTTP/1.1 401 Unauthorized\r\n\r\n");
          socket.destroy();
          return;
        }
      }

      const key = req.headers["sec-websocket-key"];
      if (typeof key !== "string") {
        socket.write("HTTP/1.1 400 Bad Request\r\n\r\n");
        socket.destroy();
        return;
      }

      const accept = createHash("sha1").update(key + WS_MAGIC).digest("base64");
      socket.write(
        "HTTP/1.1 101 Switching Protocols\r\n" +
          "Upgrade: websocket\r\n" +
          "Connection: Upgrade\r\n" +
          `Sec-WebSocket-Accept: ${accept}\r\n\r\n`,
      );

      rawSockets.add(socket);
      const fakeSock: FakeSocket = {
        send(obj: unknown) {
          if (!socket.destroyed) {
            socket.write(encodeTextFrame(JSON.stringify(obj)));
          }
        },
        close() {
          if (!socket.destroyed) {
            socket.write(Buffer.from([0x88, 0x00]));
            socket.end();
          }
        },
        destroy() {
          socket.destroy();
        },
      };
      sockets.add(fakeSock);
      opts.onConnect?.(req, fakeSock);

      let buf = Buffer.alloc(0);
      socket.on("data", (chunk: Buffer) => {
        buf = Buffer.concat([buf, chunk]);
        while (buf.length >= 2) {
          const opcode = buf[0] & 0x0f;
          const masked = (buf[1] & 0x80) !== 0;
          let len = buf[1] & 0x7f;
          let offset = 2;
          if (len === 126) {
            if (buf.length < 4) return;
            len = buf.readUInt16BE(2);
            offset = 4;
          } else if (len === 127) {
            if (buf.length < 10) return;
            len = Number(buf.readBigUInt64BE(2));
            offset = 10;
          }
          const maskLen = masked ? 4 : 0;
          if (buf.length < offset + maskLen + len) return;

          const mask = masked ? buf.subarray(offset, offset + 4) : null;
          offset += maskLen;
          const payload = Buffer.from(buf.subarray(offset, offset + len));
          buf = buf.subarray(offset + len);

          if (mask) {
            for (let i = 0; i < payload.length; i++) {
              payload[i] ^= mask[i % 4];
            }
          }

          if (opcode === 0x8) {
            fakeSock.close();
            return;
          }
          if (opcode === 0x1) {
            const msg = JSON.parse(payload.toString("utf8")) as WireMessage;
            opts.onMessage?.(msg, fakeSock);
          }
        }
      });

      socket.on("close", () => {
        sockets.delete(fakeSock);
        rawSockets.delete(socket);
      });
    });

    server.on("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const addr = server.address();
      if (!addr || typeof addr === "string") {
        reject(new Error("failed to bind fake ws server"));
        return;
      }
      resolve({
        port: addr.port,
        url: `ws://127.0.0.1:${addr.port}/ws`,
        get sockets() {
          return [...sockets];
        },
        requests,
        close: () =>
          new Promise<void>((res) => {
            for (const s of rawSockets) s.destroy();
            server.close(() => res());
          }),
      });
    });
  });
}

describe("@smind/client", () => {
  const cleanups: Array<() => Promise<void> | void> = [];
  const origEnv = {
    SMIND_HOME: process.env.SMIND_HOME,
    SMIND_TOKEN: process.env.SMIND_TOKEN,
    SMIND_LISTEN: process.env.SMIND_LISTEN,
  };

  afterEach(async () => {
    while (cleanups.length > 0) {
      await cleanups.pop()?.();
    }
    for (const [k, v] of Object.entries(origEnv)) {
      if (v === undefined) delete process.env[k];
      else process.env[k] = v;
    }
  });

  it("connects with explicit url/token and dispatches typed methods + raw call", async () => {
    const received: WireMessage[] = [];
    const srv = await startFakeWsServer({
      expectedToken: "secret-tok",
      onMessage(msg, sock) {
        received.push(msg);
        switch (msg.method) {
          case "workspace.list":
            sock.send({
              id: msg.id,
              result: [{ ID: 1, Path: "/repo", Title: "repo", vcs: "git" }],
            });
            break;
          case "task.create":
            sock.send({ id: msg.id, result: { ID: 10, WorkspaceID: 1, Title: "fix" } });
            break;
          case "task.list":
            sock.send({ id: msg.id, result: [{ ID: 10, WorkspaceID: 1, Title: "fix" }] });
            break;
          case "task.archive":
            sock.send({ id: msg.id, result: { ID: 10, Status: "archived" } });
            break;
          case "run.start":
            sock.send({ id: msg.id, result: { runId: "run-1", model: "sonnet" } });
            break;
          case "run.stop":
            sock.send({ id: msg.id, result: {} });
            break;
          case "run.attach":
            sock.send({ id: msg.id, event: "chunk", params: { text: "ignored by wait" } });
            sock.send({ id: msg.id, result: { runId: "run-1", stopReason: "end_turn" } });
            break;
          case "model.suggest":
            sock.send({
              id: msg.id,
              result: {
                suggestions: [
                  { provider: "claude-native", model: "sonnet", score: 90, free: false, reason: "best fit" },
                ],
                skipped: [],
              },
            });
            break;
          case "provider.list":
            sock.send({
              id: msg.id,
              result: { providers: [{ id: "claude-native", label: "Claude Code" }] },
            });
            break;
          case "custom.echo":
            sock.send({ id: msg.id, result: { echo: msg.params } });
            break;
        }
      },
    });
    cleanups.push(() => srv.close());

    const client = await connect({ url: srv.url, token: "secret-tok" });
    cleanups.push(() => client.close());

    const workspaces = await client.workspaces.list();
    expect(workspaces[0].ID).toBe(1);
    expect(workspaces[0].vcs).toBe("git");

    const task = await client.tasks.create({ workspaceId: 1, title: "fix" });
    expect(task.ID).toBe(10);

    const tasks = await client.tasks.list({ workspaceId: 1 });
    expect(tasks).toHaveLength(1);

    const archived = await client.tasks.archive(10);
    expect(archived.ID).toBe(10);

    const started = await client.runs.start({ taskId: 10, provider: "claude-native", prompt: "hi" });
    expect("runId" in started && started.runId).toBe("run-1");

    await client.runs.stop("run-1");

    const waited = await client.runs.wait("run-1");
    expect(waited).toEqual({ runId: "run-1", stopReason: "end_turn" });

    const suggested = await client.models.suggest({ kind: "quick" });
    expect(suggested.suggestions[0].model).toBe("sonnet");

    const providers = await client.providers.list();
    expect(providers.providers[0].id).toBe("claude-native");

    const raw = await client.call<{ echo: { ok: boolean } }>("custom.echo", { ok: true });
    expect(raw).toEqual({ echo: { ok: true } });

    expect(received.find((m) => m.method === "task.archive")?.params).toEqual({ id: 10 });
    expect(received.find((m) => m.method === "run.stop")?.params).toEqual({ runId: "run-1" });
  });

  it("reads port and token defaults from SMIND_HOME", async () => {
    const srv = await startFakeWsServer({
      expectedToken: "home-token-123",
      onMessage(msg, sock) {
        sock.send({ id: msg.id, result: [] });
      },
    });
    cleanups.push(() => srv.close());

    const home = mkdtempSync(join(tmpdir(), "smind-client-home-"));
    cleanups.push(() => rmSync(home, { recursive: true, force: true }));
    writeFileSync(join(home, "token"), "home-token-123\n");
    writeFileSync(join(home, "config.yaml"), `server:\n  port: ${srv.port}\n`);

    process.env.SMIND_HOME = home;
    delete process.env.SMIND_TOKEN;
    delete process.env.SMIND_LISTEN;

    const client = await connect();
    cleanups.push(() => client.close());
    expect(await client.workspaces.list()).toEqual([]);
  });

  it("does not send this machine's token to another host", async () => {
    await expect(connect({ url: "wss://daemon.example.com" })).rejects.toThrow(/pass `token`/);
  });

  it("parses server.listen and server.port from config.yaml", () => {
    expect(parseServerPortFromConfig("server:\n  port: 5123\n")).toBe(5123);
    expect(parseServerPortFromConfig('server:\n  listen: "127.0.0.1:6789"\n')).toBe(6789);
    expect(parseServerPortFromConfig("other:\n  port: 9999\nserver:\n  port: 4700 # comment\n")).toBe(4700);
    expect(parseServerPortFromConfig("other:\n  port: 9999\n")).toBeUndefined();
  });

  it("preserves daemon RPC error code and data", async () => {
    const srv = await startFakeWsServer({
      onMessage(msg, sock) {
        sock.send({
          id: msg.id,
          error: {
            message: "file changed since read",
            code: "conflict",
            data: { currentHash: "abc123" },
          },
        });
      },
    });
    cleanups.push(() => srv.close());

    const client = await connect({ url: srv.url, token: "t" });
    cleanups.push(() => client.close());

    let caught: unknown;
    try {
      await client.call("file.write", { path: "a.txt" });
    } catch (err) {
      caught = err;
    }

    expect(caught).toBeInstanceOf(RpcError);
    const rpcErr = caught as RpcError;
    expect(rpcErr.message).toBe("file changed since read");
    expect(rpcErr.code).toBe("conflict");
    expect(rpcErr.data).toEqual({ currentHash: "abc123" });
  });

  it("streams run events as an async iterator and cancels cleanly on break", async () => {
    const cancels: unknown[] = [];
    let attachCount = 0;

    const srv = await startFakeWsServer({
      onMessage(msg, sock) {
        if (msg.method === "run.attach") {
          attachCount++;
          const id = msg.id;
          if (attachCount === 1) {
            sock.send({ id, event: "chunk", params: { text: "hello " } });
            sock.send({ id, event: "tool_call", params: { toolCallId: "tc-1", toolName: "bash" } });
            sock.send({ id, event: "chunk", params: { text: "world" } });
            sock.send({ id, result: { runId: "r1", stopReason: "end_turn" } });
          } else {
            // Second attach stays open until cancelled.
            sock.send({ id, event: "chunk", params: { text: "first" } });
          }
        } else if (msg.method === "task.cancel") {
          cancels.push(msg.params);
          const targetId = (msg.params as { id?: string })?.id;
          if (targetId) {
            sock.send({ id: targetId, error: { message: "context canceled" } });
          }
        }
      },
    });
    cleanups.push(() => srv.close());

    const client = await connect({ url: srv.url, token: "t" });
    cleanups.push(() => client.close());

    const events: RunEvent[] = [];
    for await (const ev of client.runs.events("r1")) {
      events.push(ev);
    }
    expect(events).toEqual([
      { event: "chunk", params: { text: "hello " } },
      { event: "tool_call", params: { toolCallId: "tc-1", toolName: "bash" } },
      { event: "chunk", params: { text: "world" } },
    ]);

    // Breaking early sends task.cancel and does not throw.
    const partial: RunEvent[] = [];
    for await (const ev of client.runs.events("r2")) {
      partial.push(ev);
      break;
    }
    expect(partial).toEqual([{ event: "chunk", params: { text: "first" } }]);
    expect(cancels).toHaveLength(1);
  });

  it("throws a clear ConnectionClosedError when the daemon goes away", async () => {
    const srv = await startFakeWsServer({
      onMessage(msg, sock) {
        if (msg.method === "slow.call") {
          setTimeout(() => sock.destroy(), 20);
        } else if (msg.method === "run.attach") {
          sock.send({ id: msg.id, event: "chunk", params: { text: "partial" } });
          setTimeout(() => sock.destroy(), 20);
        }
      },
    });
    cleanups.push(() => srv.close());

    // 1. Daemon drops mid-call.
    const client1 = await connect({ url: srv.url, token: "t" });
    cleanups.push(() => client1.close());
    await expect(client1.call("slow.call")).rejects.toBeInstanceOf(ConnectionClosedError);
    // Subsequent calls after disconnect also fail immediately with ConnectionClosedError.
    await expect(client1.workspaces.list()).rejects.toBeInstanceOf(ConnectionClosedError);

    // 2. Daemon drops mid-event-stream.
    const client2 = await connect({ url: srv.url, token: "t" });
    cleanups.push(() => client2.close());
    const seen: RunEvent[] = [];
    await expect(
      (async () => {
        for await (const ev of client2.runs.events("r-drop")) {
          seen.push(ev);
        }
      })(),
    ).rejects.toBeInstanceOf(ConnectionClosedError);
    expect(seen).toEqual([{ event: "chunk", params: { text: "partial" } }]);
  });

  it("rejects with CallAbortedError when AbortSignal fires", async () => {
    const srv = await startFakeWsServer({
      onMessage(msg, sock) {
        if (msg.method === "task.cancel") {
          const targetId = (msg.params as { id?: string })?.id;
          if (targetId) {
            sock.send({ id: targetId, error: { message: "canceled" } });
          }
        }
      },
    });
    cleanups.push(() => srv.close());

    const client = await connect({ url: srv.url, token: "t" });
    cleanups.push(() => client.close());

    const ac = new AbortController();
    const pending = client.runs.wait("r-hang", { signal: ac.signal });
    setTimeout(() => ac.abort(), 15);
    await expect(pending).rejects.toBeInstanceOf(CallAbortedError);
  });
});
