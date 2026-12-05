import { useSyncExternalStore } from "react";

import { readStored, STORAGE_KEYS, writeStored } from "@/lib/storage";

/**
 * The right-side panel that holds Files and Changes (issue 1222 B). One small external store rather than App.tsx state, so
 * the shortcut, the header button, the palette and the transcript's chip/file callbacks all reach it without prop
 * drilling. Open, width and the active tab persist per window (one entry per window label in one localStorage map,
 * lib/storage.ts rules: a bad payload reads as the default, a failed write is dropped). The file being viewed is
 * transient: it belongs to a task and is cleared on a task switch.
 */

/** The window this UI runs in, for per-window preferences: the Tauri label (`main`, `task-1`..), `main` on the web and in tests. Read here, not from lib/task-window.ts, which many tests mock whole. */
export function windowKey(): string {
  try {
    const internals = (window as unknown as { __TAURI_INTERNALS__?: { metadata?: { currentWindow?: { label?: unknown } } } }).__TAURI_INTERNALS__;
    const label = internals?.metadata?.currentWindow?.label;
    return typeof label === "string" && label !== "" ? label : "main";
  } catch {
    return "main";
  }
}

export type RightPanelTab = "files" | "changes";

export const RIGHT_PANEL_DEFAULT_WIDTH = 420;
export const RIGHT_PANEL_MIN_WIDTH = 320;
export const RIGHT_PANEL_MAX_WIDTH = 720;
/** The panel never takes more than this share of the content region, whatever the max says. */
export const RIGHT_PANEL_MAX_FRACTION = 0.5;
/** Windows remembered at most; the oldest entry goes first so the map cannot grow without bound. */
const MAX_WINDOWS = 20;

export interface RightPanelState {
  open: boolean;
  width: number;
  tab: RightPanelTab;
  /** A worktree-relative path shown in the panel's editor view, or null for the tab's own view. Not persisted. */
  filePath: string | null;
}

export function clampRightPanelWidth(width: number, regionWidth?: number): number {
  if (!Number.isFinite(width)) return RIGHT_PANEL_DEFAULT_WIDTH;
  const cap = regionWidth && regionWidth > 0 ? Math.max(RIGHT_PANEL_MIN_WIDTH, Math.min(RIGHT_PANEL_MAX_WIDTH, regionWidth * RIGHT_PANEL_MAX_FRACTION)) : RIGHT_PANEL_MAX_WIDTH;
  return Math.round(Math.min(cap, Math.max(RIGHT_PANEL_MIN_WIDTH, width)));
}

type Persisted = { open: boolean; width: number; tab: RightPanelTab };

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** One window's persisted entry, validated field by field: a stale or hand-edited payload loses only its bad fields. */
export function sanitizePersisted(entry: unknown): Persisted {
  const e = isRecord(entry) ? entry : {};
  return {
    open: e.open === true,
    width: typeof e.width === "number" ? clampRightPanelWidth(e.width) : RIGHT_PANEL_DEFAULT_WIDTH,
    tab: e.tab === "changes" ? "changes" : "files",
  };
}

function readAll(): Record<string, unknown> {
  return readStored<Record<string, unknown>>(STORAGE_KEYS.rightPanel, {}, isRecord);
}

function persist(key: string, next: Persisted): void {
  const all = readAll();
  delete all[key]; // re-insert last: insertion order is the age order the cap drops from
  all[key] = next;
  const keys = Object.keys(all);
  for (const old of keys.slice(0, Math.max(0, keys.length - MAX_WINDOWS))) delete all[old];
  writeStored(STORAGE_KEYS.rightPanel, all);
}

let current: RightPanelState | null = null;
let currentKey = "";
const listeners = new Set<() => void>();

function load(): RightPanelState {
  const key = windowKey();
  if (current && currentKey === key) return current;
  currentKey = key;
  current = { ...sanitizePersisted(readAll()[key]), filePath: null };
  return current;
}

function set(patch: Partial<RightPanelState>): void {
  const prev = load();
  const next = { ...prev, ...patch };
  if (next.open === prev.open && next.width === prev.width && next.tab === prev.tab && next.filePath === prev.filePath) return;
  current = next;
  if (next.open !== prev.open || next.width !== prev.width || next.tab !== prev.tab) persist(currentKey, { open: next.open, width: next.width, tab: next.tab });
  for (const listener of [...listeners]) listener();
}

export const rightPanel = {
  get: load,
  subscribe(listener: () => void): () => void {
    listeners.add(listener);
    return () => listeners.delete(listener);
  },
  toggle: () => set({ open: !load().open }),
  close: () => set({ open: false }),
  /** Reveals the panel on a tab's own view (the diff chip, "+ N more files", the header button). */
  show: (tab: RightPanelTab) => set({ open: true, tab, filePath: null }),
  /** Reveals the panel on one file, inside the Files tab. */
  openFile: (path: string) => set({ open: true, tab: "files", filePath: path }),
  /** Back from the editor view to the Files tree. */
  closeFile: () => set({ filePath: null }),
  setTab: (tab: RightPanelTab) => set({ tab, filePath: null }),
  setWidth: (width: number) => set({ width: clampRightPanelWidth(width) }),
  /** Tests only: forget the in-memory state so the next read goes to storage (and a changed window label). */
  resetForTests: () => {
    current = null;
    listeners.clear();
  },
};

export function useRightPanel(): RightPanelState {
  return useSyncExternalStore(rightPanel.subscribe, rightPanel.get, rightPanel.get);
}
