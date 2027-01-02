import { readFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";

const DEFAULT_PORT = 4648;

export interface ConnectOptions {
  /**
   * Daemon WebSocket URL (e.g. `ws://127.0.0.1:4648/ws`).
   * Defaults to `ws://127.0.0.1:<port>/ws` using `SMIND_LISTEN`,
   * `$SMIND_HOME/config.yaml`, or port 4648.
   */
  url?: string;
  /**
   * Daemon bearer token. Defaults to `SMIND_TOKEN` or `$SMIND_HOME/token`
   * (where `SMIND_HOME` defaults to `~/.smind`). Required when `url` is on
   * another machine.
   */
  token?: string;
  /** Optional AbortSignal to cancel the initial connection handshake. */
  signal?: AbortSignal;
}

export interface ResolvedConnection {
  wsUrl: string;
  token: string;
}

export function smindHomeDir(): string {
  const env = process.env.SMIND_HOME?.trim();
  return env ? env : join(homedir(), ".smind");
}

export function redactToken(url: string): string {
  return url.replace(/([?&]token=)[^&#]*/g, "$1REDACTED");
}

/**
 * Extracts `server.listen` or `server.port` from a smind `config.yaml`
 * without pulling in a YAML dependency.
 */
export function parseServerPortFromConfig(yamlText: string): number | undefined {
  let inServer = false;
  let serverIndent = -1;
  let listenVal: string | undefined;
  let portVal: number | undefined;

  for (const rawLine of yamlText.split(/\r?\n/)) {
    const stripped = rawLine.replace(/#.*$/, "");
    if (!stripped.trim()) continue;

    const indent = stripped.length - stripped.trimStart().length;
    const trimmed = stripped.trim();

    if (indent === 0) {
      if (trimmed === "server:") {
        inServer = true;
        serverIndent = 0;
      } else {
        inServer = false;
      }
      continue;
    }

    if (!inServer) continue;
    if (indent <= serverIndent) {
      inServer = false;
      continue;
    }

    const colon = trimmed.indexOf(":");
    if (colon === -1) continue;
    const key = trimmed.slice(0, colon).trim();
    const val = unquoteYamlScalar(trimmed.slice(colon + 1).trim());

    if (key === "listen" && val) {
      listenVal = val;
    } else if (key === "port" && val) {
      const n = Number.parseInt(val, 10);
      if (Number.isInteger(n) && n > 0 && n <= 65535) {
        portVal = n;
      }
    }
  }

  if (listenVal) {
    const p = parsePortFromHostPort(listenVal);
    if (p !== undefined) return p;
  }
  return portVal;
}

function unquoteYamlScalar(v: string): string {
  if ((v.startsWith('"') && v.endsWith('"')) || (v.startsWith("'") && v.endsWith("'"))) {
    return v.slice(1, -1);
  }
  return v;
}

function parsePortFromHostPort(hostPort: string): number | undefined {
  const lastColon = hostPort.lastIndexOf(":");
  if (lastColon === -1) return undefined;
  const portStr = hostPort.slice(lastColon + 1).trim();
  const n = Number.parseInt(portStr, 10);
  if (!Number.isInteger(n) || n <= 0 || n > 65535) return undefined;
  return n;
}

function resolvePort(home: string): number {
  const envListen = process.env.SMIND_LISTEN?.trim();
  if (envListen) {
    const p = parsePortFromHostPort(envListen);
    if (p !== undefined) return p;
  }

  try {
    const text = readFileSync(join(home, "config.yaml"), "utf8");
    const p = parseServerPortFromConfig(text);
    if (p !== undefined) return p;
  } catch {
    // Missing config.yaml is normal; fall back to DefaultPort.
  }

  return DEFAULT_PORT;
}

function resolveToken(home: string, explicit?: string): string {
  if (explicit !== undefined && explicit.trim() !== "") {
    return explicit.trim();
  }
  const envTok = process.env.SMIND_TOKEN?.trim();
  if (envTok) return envTok;

  const tokenPath = join(home, "token");
  try {
    const tok = readFileSync(tokenPath, "utf8").trim();
    if (!tok) {
      throw new Error(`smind token file is empty: ${tokenPath}`);
    }
    return tok;
  } catch (err) {
    const code = (err as NodeJS.ErrnoException).code;
    if (code === "ENOENT") {
      throw new Error(`smind token file not found at ${tokenPath} (is \`smind serve\` running?)`);
    }
    throw err;
  }
}

function normalizeWsUrl(rawUrl: string, token: string): string {
  const u = new URL(rawUrl);
  if (u.protocol === "http:") u.protocol = "ws:";
  else if (u.protocol === "https:") u.protocol = "wss:";
  if (u.pathname === "" || u.pathname === "/") {
    u.pathname = "/ws";
  }
  if (token && !u.searchParams.has("token")) {
    u.searchParams.set("token", token);
  }
  return u.toString();
}

function isLoopback(rawUrl: string): boolean {
  return ["127.0.0.1", "localhost", "[::1]"].includes(new URL(rawUrl).hostname);
}

export function resolveDaemonConnection(options: ConnectOptions = {}): ResolvedConnection {
  const home = smindHomeDir();
  if (options.url && !options.token?.trim() && !isLoopback(options.url)) {
    throw new Error("smind: pass `token` for a daemon on another machine; this machine's token is not sent there");
  }
  const token = resolveToken(home, options.token);

  if (options.url) {
    return {
      wsUrl: normalizeWsUrl(options.url, token),
      token,
    };
  }

  const port = resolvePort(home);
  return {
    wsUrl: `ws://127.0.0.1:${port}/ws?token=${encodeURIComponent(token)}`,
    token,
  };
}
