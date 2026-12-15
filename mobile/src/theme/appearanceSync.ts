// appearanceSync.ts: per-group appearance sync on mobile (#1300), mirroring web's lib/appearance-sync.ts over the
// daemon's appearance.get / appearance.set RPCs. Pure TypeScript (no react-native import) so vitest tests it directly.
//
// Appearance is per-device by default. Each mobile setting group ('theme', 'fonts', 'accessibility') has a local
// "sync across devices" switch. Synced groups share the exact JSON wire shape as web so web, desktop and mobile
// converge through the daemon while keeping local SecureStore preferences as the offline cache.

import {
  AppearancePatch,
  AppearancePrefs,
  AppearanceStorage,
  ColorSchemePreference,
  FontSizeStep,
  MotionPreference,
  appearanceStore,
  updateAppearance,
} from './appearance';

export const MOBILE_APPEARANCE_SYNC_GROUPS = ['theme', 'fonts', 'accessibility'] as const;
export type MobileAppearanceSyncGroup = (typeof MOBILE_APPEARANCE_SYNC_GROUPS)[number];
export type MobileAppearanceSyncFlags = Record<MobileAppearanceSyncGroup, boolean>;

export const DEFAULT_MOBILE_SYNC_FLAGS: MobileAppearanceSyncFlags = {
  theme: false,
  fonts: false,
  accessibility: false,
};

export const MOBILE_SYNC_GROUP_META: readonly {
  group: MobileAppearanceSyncGroup;
  label: string;
  description: string;
}[] = [
  { group: 'theme', label: 'Theme', description: 'Light, dark or system colour mode' },
  { group: 'fonts', label: 'Text size', description: 'Interface, content and code text sizes' },
  { group: 'accessibility', label: 'Accessibility', description: 'Reduce motion and high contrast' },
];

export interface AppearanceRpcClient {
  call(method: string, params?: Record<string, unknown>): Promise<unknown>;
}

export interface AppearanceSyncStorage {
  load(): Promise<string | null>;
  save(raw: string): Promise<void>;
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v);
}

const SCHEMES = new Set<string>(['system', 'light', 'dark']);
const STEPS = new Set<string>(['small', 'medium', 'large']);
const MOTIONS = new Set<string>(['system', 'reduce', 'no-preference']);

/** Parses stored sync flags; missing or corrupt input defaults every group to false (per-device). */
export function parseSyncFlags(raw: string | null | undefined): MobileAppearanceSyncFlags {
  if (!raw) return { ...DEFAULT_MOBILE_SYNC_FLAGS };
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return { ...DEFAULT_MOBILE_SYNC_FLAGS };
  }
  if (!isRecord(parsed)) return { ...DEFAULT_MOBILE_SYNC_FLAGS };
  return {
    theme: parsed.theme === true,
    fonts: parsed.fonts === true,
    accessibility: parsed.accessibility === true,
  };
}

export function serializeSyncFlags(flags: MobileAppearanceSyncFlags): string {
  return JSON.stringify({
    theme: flags.theme,
    fonts: flags.fonts,
    accessibility: flags.accessibility,
  });
}

/** Wire payload for a group, matching web's lib/appearance-sync.ts snapshotGroup(). */
export function snapshotMobileGroup(group: MobileAppearanceSyncGroup, prefs: AppearancePrefs): Record<string, unknown> {
  switch (group) {
    case 'theme':
      return { preference: prefs.scheme };
    case 'fonts':
      return {
        interface: prefs.fontSizes.interface,
        content: prefs.fontSizes.content,
        code: prefs.fontSizes.code,
      };
    case 'accessibility':
      return { motion: prefs.motion, highContrast: prefs.highContrast };
  }
}

/** Converts a validated daemon group value into a local AppearancePatch, or null if malformed. */
export function patchFromRemoteGroup(group: MobileAppearanceSyncGroup, value: unknown): AppearancePatch | null {
  if (!isRecord(value)) return null;
  switch (group) {
    case 'theme': {
      const p = value.preference;
      if (typeof p !== 'string' || !SCHEMES.has(p)) return null;
      return { scheme: p as ColorSchemePreference };
    }
    case 'fonts': {
      const { interface: i, content: c, code } = value;
      if (typeof i !== 'string' || typeof c !== 'string' || typeof code !== 'string') return null;
      if (!STEPS.has(i) || !STEPS.has(c) || !STEPS.has(code)) return null;
      return { fontSizes: { interface: i as FontSizeStep, content: c as FontSizeStep, code: code as FontSizeStep } };
    }
    case 'accessibility': {
      const { motion, highContrast } = value;
      if (typeof motion !== 'string' || !MOTIONS.has(motion) || typeof highContrast !== 'boolean') return null;
      return { motion: motion as MotionPreference, highContrast };
    }
  }
}

// --- sync flags store & last-agreed cache ---------------------------------------------------------------------------

let flagsState: MobileAppearanceSyncFlags = { ...DEFAULT_MOBILE_SYNC_FLAGS };
let flagsChanged = false;
const flagListeners = new Set<() => void>();
const agreedCache = new Map<MobileAppearanceSyncGroup, string>();

function setFlagsState(next: MobileAppearanceSyncFlags): void {
  flagsState = next;
  for (const l of [...flagListeners]) l();
}

export const appearanceSyncFlagsStore = {
  get: (): MobileAppearanceSyncFlags => flagsState,
  subscribe(listener: () => void): () => void {
    flagListeners.add(listener);
    return () => flagListeners.delete(listener);
  },
  /** Tests only. */
  reset: (): void => {
    flagsChanged = false;
    agreedCache.clear();
    setFlagsState({ ...DEFAULT_MOBILE_SYNC_FLAGS });
  },
};

export async function restoreSyncFlags(storage: AppearanceSyncStorage): Promise<void> {
  let raw: string | null = null;
  try {
    raw = await storage.load();
  } catch {
    return;
  }
  if (flagsChanged) return;
  setFlagsState(parseSyncFlags(raw));
}

export async function setSyncFlag(
  group: MobileAppearanceSyncGroup,
  on: boolean,
  storage: AppearanceSyncStorage,
): Promise<void> {
  flagsChanged = true;
  if (!on) agreedCache.delete(group);
  const next: MobileAppearanceSyncFlags = { ...flagsState, [group]: on };
  setFlagsState(next);
  try {
    await storage.save(serializeSyncFlags(next));
  } catch {
    // best effort
  }
}

export function forgetMobileGroupCache(group: MobileAppearanceSyncGroup): void {
  agreedCache.delete(group);
}

interface AppearanceGetResult {
  groups?: Record<string, { value: unknown; updatedAt?: string }>;
}

/** Pushes this phone's value for one synced group when it differs from what the daemon last agreed on. */
export async function pushMobileGroup(client: AppearanceRpcClient, group: MobileAppearanceSyncGroup): Promise<void> {
  const value = snapshotMobileGroup(group, appearanceStore.get());
  const json = JSON.stringify(value);
  if (agreedCache.get(group) === json) return;
  try {
    await client.call('appearance.set', { group, value });
    agreedCache.set(group, json);
  } catch {
    // Offline or older daemon: local cache stays in effect; next change or reconnect retries.
  }
}

/**
 * One lazy sync on connect (or when a group's sync toggle is enabled). Synced groups take the daemon's value when
 * present (daemon wins so devices converge) and otherwise publish this phone's value. When unreachable or on an older
 * daemon without appearance.get, keeps local cached preferences unchanged and returns false.
 */
export async function syncMobileAppearanceOnConnect(
  client: AppearanceRpcClient,
  prefsStorage: AppearanceStorage,
): Promise<boolean> {
  const flags = appearanceSyncFlagsStore.get();
  const synced = MOBILE_APPEARANCE_SYNC_GROUPS.filter((g) => flags[g]);
  if (synced.length === 0) return true;

  let res: AppearanceGetResult;
  try {
    res = ((await client.call('appearance.get', {})) as AppearanceGetResult | null) ?? {};
  } catch {
    return false;
  }

  for (const g of synced) {
    const remote = res.groups?.[g];
    const patch = remote ? patchFromRemoteGroup(g, remote.value) : null;
    if (patch) {
      await updateAppearance(patch, prefsStorage);
      agreedCache.set(g, JSON.stringify(snapshotMobileGroup(g, appearanceStore.get())));
    } else {
      await pushMobileGroup(client, g);
    }
  }
  return true;
}

/** Watches local appearance edits and sync-flag toggles while connected. Returns the unsubscribe function. */
export function watchMobileAppearanceChanges(
  client: AppearanceRpcClient,
  prefsStorage: AppearanceStorage,
): () => void {
  let prevFlags = appearanceSyncFlagsStore.get();
  const unsubPrefs = appearanceStore.subscribe(() => {
    const flags = appearanceSyncFlagsStore.get();
    for (const g of MOBILE_APPEARANCE_SYNC_GROUPS) {
      if (flags[g]) void pushMobileGroup(client, g);
    }
  });
  const unsubFlags = appearanceSyncFlagsStore.subscribe(() => {
    const nextFlags = appearanceSyncFlagsStore.get();
    const turnedOn = MOBILE_APPEARANCE_SYNC_GROUPS.some((g) => nextFlags[g] && !prevFlags[g]);
    prevFlags = nextFlags;
    if (turnedOn) void syncMobileAppearanceOnConnect(client, prefsStorage);
  });
  return () => {
    unsubPrefs();
    unsubFlags();
  };
}
