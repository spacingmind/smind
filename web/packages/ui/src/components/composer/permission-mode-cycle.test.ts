import { describe, expect, it } from "vitest";

import { resolveNextPermissionMode } from "@/components/composer/permission-mode-cycle";

const OPTIONS = [{ id: "acceptEdits" }, { id: "default" }, { id: "plan" }] as const;

describe("resolveNextPermissionMode (W3)", () => {
  it("advances to the next mode", () => {
    expect(resolveNextPermissionMode(OPTIONS, "acceptEdits")).toBe("default");
    expect(resolveNextPermissionMode(OPTIONS, "default")).toBe("plan");
  });

  it("wraps from the last mode back to the first", () => {
    expect(resolveNextPermissionMode(OPTIONS, "plan")).toBe("acceptEdits");
  });

  it("starts from the first mode when the current value isn't in the list", () => {
    expect(resolveNextPermissionMode(OPTIONS, "auto-safe")).toBe("default");
  });

  it("returns null with fewer than two modes -- nothing to cycle to", () => {
    expect(resolveNextPermissionMode([{ id: "default" }], "default")).toBeNull();
    expect(resolveNextPermissionMode([], "default")).toBeNull();
  });
});

describe("resolveNextPermissionMode skips a disabled mode (issue 1061 AC16)", () => {
  const GATEWAY = [{ id: "acceptEdits" }, { id: "default" }, { id: "plan" }, { id: "auto", disabled: true }, { id: "bypassPermissions" }] as const;

  it("steps over the gateway's disabled auto to the next enabled mode", () => {
    expect(resolveNextPermissionMode(GATEWAY, "plan")).toBe("bypassPermissions");
    expect(resolveNextPermissionMode(GATEWAY, "bypassPermissions")).toBe("acceptEdits");
  });

  it("never lands on the disabled mode, from any start", () => {
    for (const start of ["acceptEdits", "default", "plan", "auto", "bypassPermissions", "unknown"]) {
      expect(resolveNextPermissionMode(GATEWAY, start)).not.toBe("auto");
    }
  });

  it("returns null when fewer than two modes are enabled", () => {
    expect(resolveNextPermissionMode([{ id: "default" }, { id: "auto", disabled: true }], "default")).toBeNull();
  });
});
