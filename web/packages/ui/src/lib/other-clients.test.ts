import { describe, expect, it } from "vitest";

import { anyClientLabel, hasOtherClients, isOtherClients } from "@/lib/other-clients";

describe("other clients (issue 1142)", () => {
  it("only a labelled workspace from another principal is another client's", () => {
    expect(isOtherClients({ createdByClient: "local:b" }, "local:a")).toBe(true);
    expect(isOtherClients({ createdByClient: "local:a" }, "local:a")).toBe(false);
    expect(isOtherClients({}, "local:a")).toBe(false);
    expect(isOtherClients({ createdByClient: "local:b" }, null)).toBe(false);
  });

  it("knows when there is anything to hide or to ask about", () => {
    expect(hasOtherClients([{ createdByClient: "local:a" }, {}], "local:a")).toBe(false);
    expect(hasOtherClients([{ createdByClient: "device:x" }], "local:a")).toBe(true);
    expect(hasOtherClients(null, "local:a")).toBe(false);
    expect(anyClientLabel([{}, {}])).toBe(false);
    expect(anyClientLabel([{}, { createdByClient: "local:a" }])).toBe(true);
  });
});
