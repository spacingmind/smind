// The hosted build's security policy, as pure functions shared by the Vite plugin (vite-plugin-hosted-security.ts),
// scripts/check-hosted-build.mjs and their tests. Mirrors demo-csp.mjs (ADR-0051 section 10) with one difference:
// the hosted client connects to the user's own relay, so connect-src is 'self' https: wss: — plain http/ws is never
// allowed because the hosted origin must not dial a plaintext relay.
import { createHash } from "node:crypto";

/** Matches an inline classic `<script>` (no src attribute) and captures its text. */
const INLINE_SCRIPT = /<script(?![^>]*\ssrc=)(?![^>]*type="module")[^>]*>([\s\S]*?)<\/script>/gi;

/** `'sha256-<base64>'` source expressions for every inline classic script in html, in document order. */
export function inlineScriptHashes(html) {
  const out = [];
  for (const m of html.matchAll(INLINE_SCRIPT)) {
    out.push(`'sha256-${createHash("sha256").update(m[1], "utf8").digest("base64")}'`);
  }
  return out;
}

/**
 * The policy as an ordered directive list. `frameAncestors` is header-only: a <meta> CSP ignores it (and the
 * browser logs a warning), so the meta variant leaves it out.
 */
export function cspDirectives(scriptHashes, { frameAncestors }) {
  const d = [
    ["default-src", "'none'"],
    ["script-src", ["'self'", ...scriptHashes].join(" ")],
    // xterm.js and Radix set inline styles (production needs the same); script-src has no 'unsafe-inline'/'unsafe-eval'.
    ["style-src", "'self' 'unsafe-inline'"],
    ["img-src", "'self' data: blob:"],
    ["font-src", "'self'"],
    // The browser dials the user's own relay, over TLS only: 'self' plus https:/wss:, never http:/ws: or a wildcard.
    ["connect-src", "'self' https: wss:"],
    ["worker-src", "'self' blob:"],
    ["manifest-src", "'self'"],
    ["base-uri", "'none'"],
    ["form-action", "'none'"],
    ["object-src", "'none'"],
  ];
  if (frameAncestors) d.push(["frame-ancestors", "'none'"]);
  return d;
}

export function cspString(scriptHashes, opts) {
  return cspDirectives(scriptHashes, opts)
    .map(([k, v]) => `${k} ${v}`)
    .join("; ");
}

/** The `<meta http-equiv>` tag injected into index.html. */
export function cspMetaTag(scriptHashes) {
  return `<meta http-equiv="Content-Security-Policy" content="${cspString(scriptHashes, { frameAncestors: false })}" />`;
}

/**
 * The Cloudflare Workers static-assets / Pages `_headers` file. Same shape as the demo's (no-transform on `/*`
 * keeps Cloudflare's auto-injected beacon out of the HTML, /assets/* keeps a year of immutable caching), plus a
 * rule for `bundle-sha256.txt`: the hash file must always be revalidated so a stale cached hash can never make
 * check-hosted-build pass a bundle that is no longer what was deployed.
 */
export function headersFile(scriptHashes) {
  return `/*
  Content-Security-Policy: ${cspString(scriptHashes, { frameAncestors: true })}
  X-Content-Type-Options: nosniff
  Referrer-Policy: no-referrer
  Permissions-Policy: camera=(), microphone=(), geolocation=(), clipboard-read=()
  Cross-Origin-Opener-Policy: same-origin
  Cache-Control: public, no-transform

/assets/*
  ! Cache-Control
  Cache-Control: public, max-age=31536000, immutable

/bundle-sha256.txt
  Cache-Control: no-cache
`;
}

/** Pulls the content of the CSP meta tag out of html, or null. */
export function readMetaCsp(html) {
  const m = /<meta\s+http-equiv="Content-Security-Policy"\s+content="([^"]*)"/i.exec(html);
  return m ? m[1] : null;
}
