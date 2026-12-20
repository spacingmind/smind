import { PLUGIN_THEME_TOKENS, type ThemeScheme } from "@/lib/plugin-contrib";

/**
 * Warp terminal themes (#1157). A Warp theme is a small YAML file: `background`, `foreground`, `accent`, an optional
 * `details` (`darker` for a dark theme, `lighter` for a light one) and `terminal_colors` with the eight `normal` and
 * eight `bright` ANSI colours. It becomes one scheme of a smind theme: the 16 ANSI colours, background and foreground
 * are used as they are, and every other colour token is mixed from them (surfaces step from the background toward the
 * foreground, states use the ANSI red, green, yellow and blue).
 *
 * The file is read as data only, by the small parser below: plain `key: value` lines nested by spaces, values a quoted
 * or bare string. Anything else YAML can say (lists, anchors, tags, flow collections, multi-line strings, several
 * documents) is refused, so nothing in a file is evaluated. Every colour must be a hex colour; the output is hex only,
 * which the theme value grammar accepts.
 */

const ANSI = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"] as const;
type Ansi = (typeof ANSI)[number];

const KEY_RE = /^[A-Za-z_][A-Za-z0-9_-]*$/;
const HEX_RE = /^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/;
const MAX_LINES = 400;
const MAX_DEPTH = 4;

type YamlMap = { [key: string]: string | YamlMap };

/** True when `name` looks like a Warp theme file by its extension. */
export function isWarpThemeFileName(name: string): boolean {
  return /\.ya?ml$/i.test(name);
}

function scalar(raw: string): string | { error: string } {
  const v = raw.trim();
  if (v === "") return "";
  const q = v[0];
  if (q === "'" || q === '"') {
    const end = v.indexOf(q, 1);
    if (end < 0) return { error: "a quoted value is not closed" };
    const rest = v.slice(end + 1).trim();
    if (rest !== "" && !rest.startsWith("#")) return { error: "text after a quoted value" };
    return v.slice(1, end);
  }
  if (/^[&*!|>{[\-?@`%]/.test(v)) return { error: `unsupported YAML value "${v.slice(0, 20)}"` };
  // A bare value runs up to a " #" comment; a value that starts with # is taken as a hex colour.
  const cut = v.indexOf(" #");
  return (cut >= 0 ? v.slice(0, cut) : v).trim();
}

/** Parses the YAML subset a Warp theme uses into nested string maps, or the reason it is refused. */
export function parseWarpYaml(text: string): { data: YamlMap } | { error: string } {
  const lines = text.replace(/^\uFEFF/, "").split(/\r?\n/);
  if (lines.length > MAX_LINES) return { error: `the file has more than ${MAX_LINES} lines` };
  const root: YamlMap = {};
  const stack: { indent: number; map: YamlMap }[] = [{ indent: -1, map: root }];
  let pendingKey: { key: string; indent: number; parent: YamlMap } | null = null;
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]!;
    const at = `line ${i + 1}`;
    if (/^\s*(#.*)?$/.test(line)) continue;
    if (line.includes("\t")) return { error: `${at}: tabs are not supported` };
    if (/^(---|\.\.\.)\s*$/.test(line.trim())) {
      if (i === 0 || Object.keys(root).length === 0) continue;
      return { error: `${at}: more than one YAML document` };
    }
    const indent = line.length - line.trimStart().length;
    const body = line.trim();
    const colon = body.indexOf(":");
    if (colon <= 0) return { error: `${at}: expected "key: value"` };
    let key = body.slice(0, colon).trim();
    if ((key.startsWith("'") && key.endsWith("'")) || (key.startsWith('"') && key.endsWith('"'))) key = key.slice(1, -1);
    if (!KEY_RE.test(key)) return { error: `${at}: unsupported key "${key.slice(0, 20)}"` };
    if (pendingKey) {
      if (indent > pendingKey.indent) {
        const child: YamlMap = {};
        pendingKey.parent[pendingKey.key] = child;
        stack.push({ indent: pendingKey.indent, map: child });
      } else {
        pendingKey.parent[pendingKey.key] = "";
      }
      pendingKey = null;
    }
    while (stack.length > 1 && indent <= stack[stack.length - 1]!.indent) stack.pop();
    if (stack.length > MAX_DEPTH) return { error: `${at}: nested too deeply` };
    const parent = stack[stack.length - 1]!.map;
    if (Object.prototype.hasOwnProperty.call(parent, key)) return { error: `${at}: "${key}" is set twice` };
    const rest = body.slice(colon + 1);
    if (rest.trim() === "" || rest.trim().startsWith("#")) {
      pendingKey = { key, indent, parent };
      continue;
    }
    if (!/^\s/.test(rest)) return { error: `${at}: expected a space after ":"` };
    const value = scalar(rest);
    if (typeof value !== "string") return { error: `${at}: ${value.error}` };
    parent[key] = value;
  }
  if (pendingKey) pendingKey.parent[pendingKey.key] = "";
  return { data: root };
}

type Rgb = [number, number, number];

function toRgb(hex: string): Rgb {
  let h = hex.slice(1);
  if (h.length === 3 || h.length === 4) h = h.slice(0, 3).split("").map((c) => c + c).join("");
  return [parseInt(h.slice(0, 2), 16), parseInt(h.slice(2, 4), 16), parseInt(h.slice(4, 6), 16)];
}

function toHex([r, g, b]: Rgb): string {
  return `#${[r, g, b].map((n) => Math.round(Math.min(255, Math.max(0, n))).toString(16).padStart(2, "0")).join("")}`;
}

/** `a` moved toward `b` by `t` (0..1), as #rrggbb. */
export function mixHex(a: string, b: string, t: number): string {
  const x = toRgb(a);
  const y = toRgb(b);
  return toHex([x[0] + (y[0] - x[0]) * t, x[1] + (y[1] - x[1]) * t, x[2] + (y[2] - x[2]) * t]);
}

/** A colour field: a hex string, or the first side of a Warp gradient ({left,right} or {top,bottom}). */
function colour(value: string | YamlMap | undefined): string | undefined {
  if (typeof value === "string") return value;
  if (value && typeof value === "object") {
    const first = value.left ?? value.top;
    return typeof first === "string" ? first : undefined;
  }
  return undefined;
}

export interface WarpPalette {
  name: string;
  scheme: ThemeScheme;
  background: string;
  foreground: string;
  accent: string;
  normal: Record<Ansi, string>;
  bright: Record<Ansi, string>;
}

/** Reads a Warp theme from parsed YAML, or the reasons it is refused. */
export function warpPalette(data: YamlMap): { palette: WarpPalette } | { errors: string[] } {
  const errors: string[] = [];
  const need = (label: string, value: string | YamlMap | undefined): string => {
    const c = colour(value);
    if (c === undefined || c === "") {
      errors.push(`${label} is missing.`);
      return toHex([0, 0, 0]);
    }
    if (!HEX_RE.test(c)) {
      errors.push(`${label} must be a hex colour (got "${c.slice(0, 20)}").`);
      return toHex([0, 0, 0]);
    }
    return c;
  };
  const background = need("background", data.background);
  const foreground = need("foreground", data.foreground);
  const accent = need("accent", data.accent);
  const details = typeof data.details === "string" ? data.details : "darker";
  if (details !== "darker" && details !== "lighter") errors.push('details must be "darker" or "lighter".');
  const tc = data.terminal_colors;
  const group = (which: "normal" | "bright"): Record<Ansi, string> => {
    const g = tc && typeof tc === "object" ? tc[which] : undefined;
    const map = g && typeof g === "object" ? g : {};
    const out = {} as Record<Ansi, string>;
    for (const c of ANSI) out[c] = need(`terminal_colors.${which}.${c}`, map[c]);
    return out;
  };
  if (!tc || typeof tc !== "object") errors.push("terminal_colors is missing.");
  const normal = group("normal");
  const bright = group("bright");
  if (errors.length > 0) return { errors };
  const name = typeof data.name === "string" ? data.name.trim() : "";
  return {
    palette: { name, scheme: details === "lighter" ? "light" : "dark", background, foreground, accent, normal, bright },
  };
}

/** The full smind token set for a Warp palette. Every value is #rrggbb. */
export function warpTokens(p: WarpPalette): Record<string, string> {
  const bg = toHex(toRgb(p.background));
  const fg = toHex(toRgb(p.foreground));
  const acc = toHex(toRgb(p.accent));
  const n = Object.fromEntries(ANSI.map((c) => [c, toHex(toRgb(p.normal[c]))])) as Record<Ansi, string>;
  const b = Object.fromEntries(ANSI.map((c) => [c, toHex(toRgb(p.bright[c]))])) as Record<Ansi, string>;
  const lift = (t: number) => mixHex(bg, fg, t);
  const dim = (t: number) => mixHex(fg, bg, t);
  const tint = (c: string, t: number) => mixHex(bg, c, t);
  const white = toHex([255, 255, 255]);
  const black = toHex([0, 0, 0]);
  const t: Record<string, string> = {
    "--background": bg,
    "--foreground": fg,
    "--foreground-muted": dim(0.25),
    "--foreground-subtle": dim(0.45),
    "--foreground-subtlest": dim(0.6),
    "--foreground-inverse": bg,
    "--accent": tint(acc, 0.25),
    "--accent-foreground": fg,
    "--primary": fg,
    "--primary-foreground": bg,
    "--secondary": lift(0.1),
    "--secondary-foreground": fg,
    "--muted": lift(0.08),
    "--muted-foreground": dim(0.4),
    "--card": lift(0.04),
    "--card-border": lift(0.12),
    "--card-foreground": fg,
    "--card-selected": lift(0.1),
    "--popover": lift(0.06),
    "--popover-border": lift(0.14),
    "--popover-foreground": fg,
    "--popover-header": lift(0.08),
    "--border": lift(0.12),
    "--border-hover": lift(0.18),
    "--ring": acc,
    "--input": lift(0.12),
    "--input-bg": lift(0.06),
    "--input-bg-focused": lift(0.08),
    "--input-border": lift(0.14),
    "--input-border-focused": acc,
    "--input-border-hover": lift(0.2),
    "--header": lift(0.03),
    "--panel": lift(0.03),
    "--hover": lift(0.08),
    "--selected": lift(0.12),
    "--surface": lift(0.05),
    "--surface-hover": lift(0.1),
    "--menu": lift(0.08),
    "--menu-hover": lift(0.14),
    "--toast": lift(0.08),
    "--tooltip": lift(0.14),
    "--tooltip-foreground": fg,
    "--tooltip-tag": lift(0.2),
    "--tooltip-tag-foreground": dim(0.3),
    "--tag": lift(0.14),
    "--sidebar": lift(0.03),
    "--sidebar-foreground": fg,
    "--sidebar-accent": lift(0.1),
    "--sidebar-accent-foreground": fg,
    "--sidebar-border": lift(0.1),
    "--sidebar-primary": acc,
    "--sidebar-primary-foreground": bg,
    "--sidebar-ring": acc,
    "--chart-1": n.blue,
    "--chart-2": n.green,
    "--chart-3": n.yellow,
    "--chart-4": n.magenta,
    "--chart-5": n.cyan,
    "--destructive": n.red,
    "--destructive-foreground": white,
    "--success": n.green,
    "--success-foreground": white,
    "--warning": n.yellow,
    "--warning-foreground": black,
    "--diff-added": tint(n.green, 0.2),
    "--diff-added-foreground": n.green,
    "--diff-addition": tint(n.green, 0.2),
    "--diff-removed": tint(n.red, 0.2),
    "--diff-removed-foreground": n.red,
    "--diff-deletion": tint(n.red, 0.2),
    "--find-highlight": tint(n.yellow, 0.3),
    "--find-highlight-active": n.yellow,
    "--git-added": n.green,
    "--git-deleted": n.red,
    "--git-descendant": dim(0.4),
    "--git-ignored": dim(0.55),
    "--git-modified": n.yellow,
    "--git-none": fg,
    "--git-renamed": n.blue,
    "--git-untracked": n.cyan,
    "--interaction-confirmation-foreground": n.green,
    "--interaction-confirmation-surface": tint(n.green, 0.16),
    "--syntax-attr": n.yellow,
    "--syntax-builtin": b.cyan,
    "--syntax-comment": dim(0.5),
    "--syntax-function": n.blue,
    "--syntax-keyword": n.magenta,
    "--syntax-meta": dim(0.35),
    "--syntax-number": b.yellow,
    "--syntax-regexp": n.red,
    "--syntax-string": n.green,
    "--syntax-symbol": b.blue,
    "--syntax-type": n.cyan,
    "--terminal-bg": bg,
    "--terminal-fg": fg,
    "--terminal-cursor": acc,
    "--terminal-cursor-accent": bg,
    "--terminal-selection": tint(acc, 0.35),
    "--terminal-selection-inactive": lift(0.15),
  };
  for (const c of ANSI) {
    t[`--terminal-${c}`] = n[c];
    t[`--terminal-bright-${c}`] = b[c];
  }
  const out: Record<string, string> = {};
  for (const token of PLUGIN_THEME_TOKENS) {
    const v = t[token];
    if (v !== undefined) out[token] = v;
  }
  return out;
}
