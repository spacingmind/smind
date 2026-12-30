import { expect, it } from "vitest";

import { formatDurationMs } from "./duration";

it("formats durations", () => {
  expect(formatDurationMs(0)).toBe("0s");
  expect(formatDurationMs(400)).toBe("<1s");
  expect(formatDurationMs(58_000)).toBe("58s");
  expect(formatDurationMs(72_000)).toBe("1m 12s");
  expect(formatDurationMs(3_720_000)).toBe("1h 02m");
  expect(formatDurationMs(Number.NaN)).toBe("0s");
});
