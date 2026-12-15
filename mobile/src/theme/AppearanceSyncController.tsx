// AppearanceSyncController (#1300): mounted once in the root layout inside ConnectionProvider.
// Restores per-group sync flags at launch, performs one lazy sync whenever a daemon connection becomes active,
// and pushes subsequent local changes for synced groups.

import { useEffect } from 'react';
import { useConnectionOrNull } from '../connection/ConnectionProvider';
import { restoreSyncFlags, syncMobileAppearanceOnConnect, watchMobileAppearanceChanges } from './appearanceSync';
import { secureAppearanceStorage } from './native/secureAppearanceStorage';
import { secureAppearanceSyncStorage } from './native/secureAppearanceSyncStorage';

export function AppearanceSyncController() {
  const conn = useConnectionOrNull()?.conn ?? null;

  useEffect(() => {
    void restoreSyncFlags(secureAppearanceSyncStorage);
  }, []);

  useEffect(() => {
    if (!conn) return;
    let alive = true;
    void restoreSyncFlags(secureAppearanceSyncStorage).then(() => {
      if (alive) void syncMobileAppearanceOnConnect(conn, secureAppearanceStorage);
    });
    const unwatch = watchMobileAppearanceChanges(conn, secureAppearanceStorage);
    return () => {
      alive = false;
      unwatch();
    };
  }, [conn]);

  return null;
}
