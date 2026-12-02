/** A relay:// URL parsed locally. The secret is never part of this value. */
export type RelayConnectPreview = {
  address: string;
  hostId: string;
  method: "grpc" | "socket";
  fingerprint: string;
};

const MAX_URL = 4096;

/**
 * Parse a relay:// URL in this process. This does not fetch. A missing port
 * means 443. method is grpc when the key is absent. Any other value, including
 * an empty method=, is rejected. The port is not adjusted for socket.
 */
export function parseRelayConnectUri(raw: string): RelayConnectPreview {
  const text = raw.trim();
  if (!text || text.length > MAX_URL || text.includes("#")) {
    throw new Error("That is not a relay link.");
  }
  let url: URL;
  try {
    url = new URL(text);
  } catch {
    throw new Error("That is not a relay link.");
  }
  if (url.protocol !== "relay:" || !url.hostname || url.username || url.password || url.hash) {
    throw new Error("That is not a relay link.");
  }
  const id = decodeURIComponent(url.pathname.replace(/^\//, ""));
  if (!id || id.includes("/") || id === "." || id === ".." || id.length > 128 || /[\s\u0000-\u001f]/.test(id)) {
    throw new Error("That is not a relay link.");
  }
  const allowed = new Set(["secret", "fingerprint", "method"]);
  for (const key of url.searchParams.keys()) {
    if (!allowed.has(key)) throw new Error("That is not a relay link.");
  }
  const secrets = url.searchParams.getAll("secret");
  if (secrets.length !== 1 || !/^[0-9a-fA-F]+$/.test(secrets[0]) || secrets[0].length % 2 !== 0) {
    throw new Error("The relay link has no secret.");
  }
  const fps = url.searchParams.getAll("fingerprint");
  if (fps.length > 1) throw new Error("That is not a relay link.");
  let fingerprint = "";
  if (fps.length === 1) {
    if (!/^[0-9a-fA-F]{64}$/.test(fps[0])) throw new Error("That is not a relay link.");
    fingerprint = fps[0].toLowerCase();
  }
  const methods = url.searchParams.getAll("method");
  let method: "grpc" | "socket" = "grpc";
  if (methods.length > 1) throw new Error("The relay link's method must be grpc or socket.");
  if (methods.length === 1) {
    if (methods[0] !== "grpc" && methods[0] !== "socket") {
      throw new Error("The relay link's method must be grpc or socket.");
    }
    method = methods[0];
  }
  const port = url.port || "443";
  const n = Number(port);
  if (!Number.isInteger(n) || n < 1 || n > 65535) throw new Error("That is not a relay link.");
  const host = url.hostname.includes(":") ? `[${url.hostname}]` : url.hostname;
  return { address: `${host}:${port}`, hostId: id, method, fingerprint };
}
