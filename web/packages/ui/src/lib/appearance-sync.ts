/**
 * Per-group appearance sync (#1300). Appearance is per-device by default. Each group (theme, accent, fonts, density,
 * accessibility) has a "sync across devices" flag kept on this device; a synced group's value lives on the daemon
 * (`appearance.get` / `appearance.set`) and every client applies it. The existing local stores stay the cache: a synced
 * group keeps working from them while the daemon is unreachable, and the daemon's value replaces them on the next sync.
 */
import { isAccentId, type AccentId } from "@/lib/accent";
import { readStoredThemePreference, writeStoredThemePreference, type ThemePreference } from "@/lib/theme";
import { readStored, writeStored } from "@/lib/storage";
import type { FontSizes, MotionPreference } from "@/lib/settings-preferences";
import type { LayoutPreferences } from "@/lib/layout-density";
import type { WsClientLike } from "@/lib/ws-client";
import { useAccentStore } from "@/stores/accent-store";
import { useFontSizesStore } from "@/stores/font-sizes-store";
import { useHighContrastStore } from "@/stores/high-contrast-store";
import { useLayoutPreferencesStore } from "@/stores/layout-preferences-store";
import { useMotionPreferenceStore } from "@/stores/motion-preference-store";

export const APPEARANCE_GROUPS = ["theme", "accent", "fonts", "density", "accessibility"] as const;
export type AppearanceGroup = (typeof APPEARANCE_GROUPS)[number];
export type AppearanceSyncFlags = Record<AppearanceGroup, boolean>;

const FLAGS_KEY = "smind:appearance-sync";
const CACHE_KEY = "smind:appearance-sync-cache";
export const APPEARANCE_SYNC_EVENT = "smind:appearance-sync-flags";

export const DEFAULT_SYNC_FLAGS: AppearanceSyncFlags = { theme: false, accent: false, fonts: false, density: false, accessibility: false };

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

/** Which groups this device syncs. Absent or corrupt means none: per-device. */
export function readSyncFlags(): AppearanceSyncFlags {
  const stored = readStored<Record<string, unknown>>(FLAGS_KEY, {}, isRecord);
  const out = { ...DEFAULT_SYNC_FLAGS };
  for (const g of APPEARANCE_GROUPS) out[g] = stored[g] === true;
  return out;
}

export function writeSyncFlag(group: AppearanceGroup, on: boolean): void {
  writeStored(FLAGS_KEY, { ...readSyncFlags(), [group]: on });
  if (typeof window !== "undefined") window.dispatchEvent(new Event(APPEARANCE_SYNC_EVENT));
}

/** The JSON each synced group last agreed with the daemon on, per group. */
function readCache(): Record<string, string> {
  return readStored<Record<string, string>>(CACHE_KEY, {}, isRecord as (v: unknown) => v is Record<string, string>);
}
function writeCache(group: AppearanceGroup, json: string | undefined): void {
  const next = { ...readCache() };
  if (json === undefined) delete next[group];
  else next[group] = json;
  writeStored(CACHE_KEY, next);
}

export function snapshotGroup(group: AppearanceGroup): Record<string, unknown> {
  switch (group) {
    case "theme":
      return { preference: readStoredThemePreference() };
    case "accent":
      return { id: useAccentStore.getState().value };
    case "fonts":
      return { ...useFontSizesStore.getState().value };
    case "density":
      return { ...useLayoutPreferencesStore.getState().value };
    case "accessibility":
      return { motion: useMotionPreferenceStore.getState().value, highContrast: useHighContrastStore.getState().value };
  }
}

const STEPS = ["small", "medium", "large"];
const DENSITIES = ["compact", "comfortable", "spacious"];

/** Applies a daemon value to the local stores; anything of the wrong shape is ignored. Returns whether it applied. */
export function applyGroup(group: AppearanceGroup, value: unknown): boolean {
  if (!isRecord(value)) return false;
  switch (group) {
    case "theme": {
      const p = value.preference;
      if (p !== "light" && p !== "dark" && p !== "system") return false;
      writeStoredThemePreference(p as ThemePreference);
      return true;
    }
    case "accent": {
      if (!isAccentId(value.id)) return false;
      useAccentStore.getState().set(value.id as AccentId);
      return true;
    }
    case "fonts": {
      const { interface: i, content: c, code } = value;
      if (![i, c, code].every((x) => typeof x === "string" && STEPS.includes(x))) return false;
      useFontSizesStore.getState().set({ interface: i, content: c, code } as FontSizes);
      return true;
    }
    case "density": {
      const { density, zoom, transcript } = value;
      if (typeof density !== "string" || !DENSITIES.includes(density) || typeof zoom !== "number" || typeof transcript !== "string" || !DENSITIES.includes(transcript)) return false;
      useLayoutPreferencesStore.getState().set({ density, zoom, transcript } as LayoutPreferences);
      return true;
    }
    case "accessibility": {
      const { motion, highContrast } = value;
      if (!["system", "reduce", "no-preference"].includes(motion as string) || typeof highContrast !== "boolean") return false;
      useMotionPreferenceStore.getState().set(motion as MotionPreference);
      useHighContrastStore.getState().set(highContrast);
      return true;
    }
  }
}

interface AppearanceGetResult {
  groups?: Record<string, { value: unknown; updatedAt: string }>;
}

/**
 * One lazy sync on connect. Each synced group takes the daemon's value when it has one (the daemon wins, so a second
 * device converges) and otherwise publishes this device's value. A daemon that cannot be reached, or an older one with
 * no appearance.get, leaves every group on its cached local value -- the call is retried on the next connection.
 */
export async function syncAppearanceOnConnect(client: WsClientLike): Promise<boolean> {
  const flags = readSyncFlags();
  const synced = APPEARANCE_GROUPS.filter((g) => flags[g]);
  if (synced.length === 0) return true;
  let res: AppearanceGetResult;
  try {
    res = (await client.call<AppearanceGetResult>("appearance.get", {})) ?? {};
  } catch {
    return false;
  }
  for (const g of synced) {
    const remote = res.groups?.[g];
    if (remote && applyGroup(g, remote.value)) {
      writeCache(g, JSON.stringify(snapshotGroup(g)));
    } else {
      await pushGroup(client, g);
    }
  }
  return true;
}

/** Sends this device's value for a synced group when it differs from what the daemon last agreed on. */
export async function pushGroup(client: WsClientLike, group: AppearanceGroup): Promise<void> {
  const json = JSON.stringify(snapshotGroup(group));
  if (readCache()[group] === json) return;
  try {
    await client.call("appearance.set", { group, value: JSON.parse(json) });
    writeCache(group, json);
  } catch {
    // Stays unsent; the next change or connection retries.
  }
}

/** Forgets a group's cache when its sync is turned off, so turning it on again republishes. */
export function forgetGroupCache(group: AppearanceGroup): void {
  writeCache(group, undefined);
}

/** Watches the local stores and pushes a synced group on change. Returns the unsubscribe. */
export function watchAppearanceChanges(client: WsClientLike): () => void {
  const onChange = (group: AppearanceGroup) => () => {
    if (readSyncFlags()[group]) void pushGroup(client, group);
  };
  const subs = [
    useAccentStore.subscribe(onChange("accent")),
    useFontSizesStore.subscribe(onChange("fonts")),
    useLayoutPreferencesStore.subscribe(onChange("density")),
    useMotionPreferenceStore.subscribe(onChange("accessibility")),
    useHighContrastStore.subscribe(onChange("accessibility")),
  ];
  if (typeof window === "undefined") return () => subs.forEach((u) => u());
  const theme = onChange("theme");
  window.addEventListener("smind:theme-preference", theme);
  const flags = () => {
    for (const g of APPEARANCE_GROUPS) onChange(g)();
  };
  window.addEventListener(APPEARANCE_SYNC_EVENT, flags);
  return () => {
    subs.forEach((u) => u());
    window.removeEventListener("smind:theme-preference", theme);
    window.removeEventListener(APPEARANCE_SYNC_EVENT, flags);
  };
}
