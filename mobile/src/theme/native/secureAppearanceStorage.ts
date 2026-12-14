// The Appearance settings on the real expo-secure-store (already linked: no dev-client rebuild), the same store the
// plugin theme choice uses (plugins/native/securePrefs.ts). It is the only persistent key-value store this app
// depends on. One key holds the serialized preferences (a few dozen bytes, far under the store's value limit); they
// are per device and never sent to the daemon. Where there is no secure store (Expo web, the smoke target) the
// choice lives in memory for the page. Kept under native/ because it imports expo-secure-store.

import * as SecureStore from 'expo-secure-store';
import { AppearanceStorage } from '../appearance';

const KEY = 'smind.appearance';
let memory: string | null = null;

export const secureAppearanceStorage: AppearanceStorage = {
  async load() {
    try {
      if (await SecureStore.isAvailableAsync()) return await SecureStore.getItemAsync(KEY);
    } catch {
      // unreadable: the defaults
    }
    return memory;
  },
  async save(raw) {
    memory = raw;
    try {
      if (await SecureStore.isAvailableAsync()) await SecureStore.setItemAsync(KEY, raw);
    } catch {
      // best effort
    }
  },
};
