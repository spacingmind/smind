// Persistent storage for per-group appearance sync toggles (#1300) in expo-secure-store.
// Kept under native/ because it imports expo-secure-store (same boundary as secureAppearanceStorage.ts).

import * as SecureStore from 'expo-secure-store';
import { AppearanceSyncStorage } from '../appearanceSync';

const KEY = 'smind.appearance.sync';
let memory: string | null = null;

export const secureAppearanceSyncStorage: AppearanceSyncStorage = {
  async load() {
    try {
      if (await SecureStore.isAvailableAsync()) return await SecureStore.getItemAsync(KEY);
    } catch {
      // unreadable: defaults to all off (per-device)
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
