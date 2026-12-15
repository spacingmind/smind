import fs from 'node:fs';
import path from 'node:path';
import { beforeEach, describe, expect, it } from 'vitest';
import { AppearanceStorage, DEFAULT_APPEARANCE, appearanceStore, parseAppearance, serializeAppearance, updateAppearance } from '../theme/appearance';
import {
  AppearanceRpcClient,
  AppearanceSyncStorage,
  DEFAULT_MOBILE_SYNC_FLAGS,
  MOBILE_APPEARANCE_SYNC_GROUPS,
  appearanceSyncFlagsStore,
  parseSyncFlags,
  patchFromRemoteGroup,
  pushMobileGroup,
  restoreSyncFlags,
  serializeSyncFlags,
  setSyncFlag,
  snapshotMobileGroup,
  syncMobileAppearanceOnConnect,
  watchMobileAppearanceChanges,
} from '../theme/appearanceSync';

const ROOT = path.resolve(__dirname, '..', '..');
const read = (...parts: string[]) => fs.readFileSync(path.join(ROOT, ...parts), 'utf8');

function memoryStorage(initial: string | null = null): AppearanceStorage & AppearanceSyncStorage & { raw: string | null; saves: number } {
  const box = {
    raw: initial,
    saves: 0,
    async load() {
      return box.raw;
    },
    async save(raw: string) {
      box.raw = raw;
      box.saves += 1;
    },
  };
  return box;
}

function fakeDaemon(initialGroups: Record<string, { value: unknown; updatedAt?: string }> = {}) {
  const groups = new Map<string, { value: unknown; updatedAt: string }>(
    Object.entries(initialGroups).map(([k, v]) => [k, { value: v.value, updatedAt: v.updatedAt ?? '2026-12-15T00:00:00Z' }]),
  );
  const calls: { method: string; params?: Record<string, unknown> }[] = [];
  let failNext = false;
  const client: AppearanceRpcClient = {
    async call(method, params) {
      calls.push({ method, params });
      if (failNext) throw new Error('offline');
      if (method === 'appearance.get') {
        return { groups: Object.fromEntries(groups.entries()) };
      }
      if (method === 'appearance.set') {
        const group = String(params?.group ?? '');
        groups.set(group, { value: params?.value, updatedAt: '2026-12-15T00:01:00Z' });
        return { updatedAt: '2026-12-15T00:01:00Z' };
      }
      throw new Error(`unexpected rpc ${method}`);
    },
  };
  return {
    client,
    calls,
    groups,
    setOffline(off: boolean) {
      failNext = off;
    },
  };
}

beforeEach(() => {
  appearanceStore.reset();
  appearanceSyncFlagsStore.reset();
});

describe('Appearance_PerDeviceByDefault (mobile #1300)', () => {
  it('defaults every mobile appearance sync group to off and does not call the daemon on connect', async () => {
    expect(appearanceSyncFlagsStore.get()).toEqual(DEFAULT_MOBILE_SYNC_FLAGS);
    const prefsStorage = memoryStorage();
    const daemon = fakeDaemon({
      theme: { value: { preference: 'dark' } },
      fonts: { value: { interface: 'large', content: 'large', code: 'small' } },
      accessibility: { value: { motion: 'reduce', highContrast: true } },
    });

    const ok = await syncMobileAppearanceOnConnect(daemon.client, prefsStorage);
    expect(ok).toBe(true);
    expect(daemon.calls).toEqual([]);
    expect(appearanceStore.get()).toEqual(DEFAULT_APPEARANCE);
  });

  it('ignores local edits for unsynced groups even while watching a live daemon connection', async () => {
    const prefsStorage = memoryStorage();
    const daemon = fakeDaemon();
    const unwatch = watchMobileAppearanceChanges(daemon.client, prefsStorage);
    try {
      await updateAppearance({ scheme: 'dark', highContrast: true }, prefsStorage);
      expect(daemon.calls).toEqual([]);
    } finally {
      unwatch();
    }
  });
});

describe('Appearance_SyncedGroup_AppliesOnOtherClient (mobile #1300)', () => {
  it('applies synced daemon values written by web/desktop onto mobile and persists them locally', async () => {
    const prefsStorage = memoryStorage();
    const flagsStorage = memoryStorage();
    const daemon = fakeDaemon({
      theme: { value: { preference: 'dark' } },
      fonts: { value: { interface: 'small', content: 'large', code: 'medium' } },
      accessibility: { value: { motion: 'reduce', highContrast: true } },
    });

    // Enable only theme and accessibility; fonts stays per-device.
    await setSyncFlag('theme', true, flagsStorage);
    await setSyncFlag('accessibility', true, flagsStorage);

    const ok = await syncMobileAppearanceOnConnect(daemon.client, prefsStorage);
    expect(ok).toBe(true);
    expect(appearanceStore.get()).toEqual({
      scheme: 'dark',
      fontSizes: { interface: 'medium', content: 'medium', code: 'medium' },
      motion: 'reduce',
      highContrast: true,
    });
    expect(parseAppearance(prefsStorage.raw)).toEqual(appearanceStore.get());
    // Already matches daemon; no redundant appearance.set calls.
    expect(daemon.calls.map((c) => c.method)).toEqual(['appearance.get']);
  });

  it('publishes local values when the daemon has no stored entry yet, and pushes subsequent local changes', async () => {
    const prefsStorage = memoryStorage();
    const flagsStorage = memoryStorage();
    const daemon = fakeDaemon();

    await updateAppearance({ scheme: 'light', fontSizes: { interface: 'large', content: 'medium', code: 'small' } }, prefsStorage);
    await setSyncFlag('theme', true, flagsStorage);
    await setSyncFlag('fonts', true, flagsStorage);

    const ok = await syncMobileAppearanceOnConnect(daemon.client, prefsStorage);
    expect(ok).toBe(true);
    expect(daemon.groups.get('theme')?.value).toEqual({ preference: 'light' });
    expect(daemon.groups.get('fonts')?.value).toEqual({ interface: 'large', content: 'medium', code: 'small' });

    // Local edit while connected pushes updated payload matching web wire shape.
    const unwatch = watchMobileAppearanceChanges(daemon.client, prefsStorage);
    try {
      await updateAppearance({ scheme: 'dark' }, prefsStorage);
      await Promise.resolve();
      expect(daemon.groups.get('theme')?.value).toEqual({ preference: 'dark' });
    } finally {
      unwatch();
    }
  });

  it('ignores malformed remote payloads without corrupting local state', () => {
    expect(patchFromRemoteGroup('theme', { preference: 'sepia' })).toBeNull();
    expect(patchFromRemoteGroup('fonts', { interface: 'huge', content: 'medium', code: 'small' })).toBeNull();
    expect(patchFromRemoteGroup('accessibility', { motion: 'fast', highContrast: true })).toBeNull();
    expect(patchFromRemoteGroup('accessibility', { motion: 'reduce', highContrast: 'yes' })).toBeNull();
    expect(snapshotMobileGroup('theme', { ...DEFAULT_APPEARANCE, scheme: 'dark' })).toEqual({ preference: 'dark' });
  });
});

describe('Appearance_OfflineCache_UsedUntilSync (mobile #1300)', () => {
  it('keeps cached local values while offline and converges once the daemon reconnects', async () => {
    const cached = {
      scheme: 'light' as const,
      fontSizes: { interface: 'small' as const, content: 'medium' as const, code: 'large' as const },
      motion: 'no-preference' as const,
      highContrast: false,
    };
    const prefsStorage = memoryStorage(serializeAppearance(cached));
    const flagsStorage = memoryStorage(serializeSyncFlags({ theme: true, fonts: false, accessibility: true }));

    await updateAppearance(cached, prefsStorage);
    await restoreSyncFlags(flagsStorage);
    expect(appearanceSyncFlagsStore.get()).toEqual({ theme: true, fonts: false, accessibility: true });

    const daemon = fakeDaemon({
      theme: { value: { preference: 'dark' } },
      accessibility: { value: { motion: 'reduce', highContrast: true } },
    });
    daemon.setOffline(true);

    // Offline connect fails gracefully: cached local values remain active.
    const offlineOk = await syncMobileAppearanceOnConnect(daemon.client, prefsStorage);
    expect(offlineOk).toBe(false);
    expect(appearanceStore.get()).toEqual(cached);

    // Reconnect succeeds: synced groups converge to daemon values, unsynced fonts stays local.
    daemon.setOffline(false);
    const onlineOk = await syncMobileAppearanceOnConnect(daemon.client, prefsStorage);
    expect(onlineOk).toBe(true);
    expect(appearanceStore.get()).toEqual({
      scheme: 'dark',
      fontSizes: cached.fontSizes,
      motion: 'reduce',
      highContrast: true,
    });
  });

  it('falls back safely on corrupt stored sync flags and re-publishes after toggling off and on', async () => {
    expect(parseSyncFlags('not-json')).toEqual(DEFAULT_MOBILE_SYNC_FLAGS);
    expect(parseSyncFlags('[1,2,3]')).toEqual(DEFAULT_MOBILE_SYNC_FLAGS);
    expect(parseSyncFlags('{"theme":true,"fonts":"yes"}')).toEqual({ theme: true, fonts: false, accessibility: false });
    expect(MOBILE_APPEARANCE_SYNC_GROUPS).toEqual(['theme', 'fonts', 'accessibility']);

    const flagsStorage = memoryStorage();
    const daemon = fakeDaemon();
    await setSyncFlag('theme', true, flagsStorage);
    await pushMobileGroup(daemon.client, 'theme');
    expect(daemon.calls.length).toBe(1);
    // Same snapshot is deduped by agreedCache.
    await pushMobileGroup(daemon.client, 'theme');
    expect(daemon.calls.length).toBe(1);
    // Turning sync off forgets the cache; turning back on republishes.
    await setSyncFlag('theme', false, flagsStorage);
    await setSyncFlag('theme', true, flagsStorage);
    await pushMobileGroup(daemon.client, 'theme');
    expect(daemon.calls.length).toBe(2);
  });

  it('wires AppearanceSyncController in _layout.tsx and Sync across devices toggles in AppearanceScreen.tsx', () => {
    const layout = read('app', '_layout.tsx');
    expect(layout).toContain('<AppearanceSyncController />');
    const screen = read('src', 'screens', 'AppearanceScreen.tsx');
    expect(screen).toContain('<SectionHeader title="Sync across devices" />');
    expect(screen).toContain('MOBILE_SYNC_GROUP_META');
    const storageSrc = read('src', 'theme', 'native', 'secureAppearanceSyncStorage.ts');
    expect(storageSrc).toContain("from 'expo-secure-store'");
    expect(storageSrc).toContain("'smind.appearance.sync'");
  });
});
