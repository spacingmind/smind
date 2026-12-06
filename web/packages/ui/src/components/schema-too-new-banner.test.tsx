import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { SchemaTooNewBanner } from "@/components/schema-too-new-banner";

describe("SchemaTooNewBanner", () => {
  it("SchemaTooNewBanner_ShowsUpdateMessage", () => {
    render(
      <SchemaTooNewBanner
        info={{
          message:
            "smind: schema too new: store: database schema is newer than this smind: /Users/me/.smind/smind.db has schema version 9, this smind knows version 1. It was written by a newer smind; update smind (or the desktop app) instead of opening it with this one",
          dbPath: "/Users/me/.smind/smind.db",
          logPath: "/Users/me/Library/Application Support/smind/managed-daemon/smind.log",
        }}
      />,
    );
    const banner = screen.getByTestId("schema-too-new-banner");
    expect(banner).toHaveTextContent("newer version of smind");
    expect(banner).toHaveTextContent("Update this app");
    expect(banner).toHaveTextContent("/Users/me/.smind/smind.db");
    expect(banner).toHaveTextContent("/Users/me/Library/Application Support/smind/managed-daemon/smind.log");
  });
});
