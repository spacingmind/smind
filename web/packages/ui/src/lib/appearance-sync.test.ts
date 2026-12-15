import { beforeEach, describe, expect, it, vi } from "vitest";

import { readSyncFlags, snapshotGroup, syncAppearanceOnConnect, writeSyncFlag } from "@/lib/appearance-sync";
import { useAccentStore } from "@/stores/accent-store";
import type { WsClientLike } from "@/lib/ws-client";

function fakeClient(call: (m: string, p?: unknown) => Promise<unknown>): WsClientLike {
  return { call } as unknown as WsClientLike;
}

beforeEach(() => {
  window.localStorage.clear();
  useAccentStore.getState().set("neutral");
});

describe("appearance sync", () => {
  it("Appearance_PerDeviceByDefault", async () => {
    expect(Object.values(readSyncFlags()).every((v) => v === false)).toBe(true);
    const call = vi.fn();
    await syncAppearanceOnConnect(fakeClient(call));
    expect(call).not.toHaveBeenCalled();
  });

  it("Appearance_SyncedGroup_AppliesOnOtherClient", async () => {
    writeSyncFlag("accent", true);
    const call = vi.fn(async () => ({ groups: { accent: { value: { id: "violet" }, updatedAt: "2026-01-01T00:00:00Z" } } }));
    await syncAppearanceOnConnect(fakeClient(call));
    expect(snapshotGroup("accent")).toEqual({ id: "violet" });
    expect(useAccentStore.getState().value).toBe("violet");
    expect(call).toHaveBeenCalledTimes(1); // applied, not echoed back
  });

  it("publishes the local value when the daemon has none", async () => {
    writeSyncFlag("accent", true);
    useAccentStore.getState().set("rose");
    const call = vi.fn(async (m: string) => (m === "appearance.get" ? { groups: {} } : {}));
    await syncAppearanceOnConnect(fakeClient(call));
    expect(call).toHaveBeenCalledWith("appearance.set", { group: "accent", value: { id: "rose" } });
  });

  it("Appearance_OfflineCache_UsedUntilSync", async () => {
    writeSyncFlag("accent", true);
    useAccentStore.getState().set("green");
    const offline = vi.fn(async () => {
      throw new Error("offline");
    });
    expect(await syncAppearanceOnConnect(fakeClient(offline))).toBe(false);
    expect(useAccentStore.getState().value).toBe("green"); // cached value stays
    const online = vi.fn(async () => ({ groups: { accent: { value: { id: "blue" }, updatedAt: "2026-01-01T00:00:00Z" } } }));
    expect(await syncAppearanceOnConnect(fakeClient(online))).toBe(true);
    expect(useAccentStore.getState().value).toBe("blue");
  });
});
