import { describe, expect, it } from "vitest";
import { createQueryClient, DEFAULT_GC_TIME_MS } from "@/lib/query/query-client";

describe("createQueryClient", () => {
  it("uses a finite default gcTime so per-entity queries are collected (#1376)", () => {
    const gc = createQueryClient().getDefaultOptions().queries?.gcTime;
    expect(gc).toBe(DEFAULT_GC_TIME_MS);
    expect(Number.isFinite(gc)).toBe(true);
  });
});
