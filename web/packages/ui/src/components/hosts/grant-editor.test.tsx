// The grant editor's project op (issue 1142): turning it on asks for folders, one per line; turning it off drops them.
import { useState } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { GrantEditor } from "@/components/hosts/grant-editor";
import { grantNeedsProjectRoot, parseProjectRoots, type FleetGrant } from "@/lib/fleet-types";

const BASE: FleetGrant = {
  ops: ["read", "create"],
  workspacesRead: { all: true },
  workspacesWrite: [1],
  providers: [],
  maxLiveAgents: 2,
  maxWallSeconds: 7200,
  maxCostUsd: 5,
};

let latest: FleetGrant = BASE;

function Harness() {
  const [grant, setGrant] = useState<FleetGrant>(BASE);
  latest = grant;
  return <GrantEditor grant={grant} onChange={setGrant} workspaces={[{ id: 1, title: "repo" }]} />;
}

describe("grant editor projects", () => {
  it("asks for folders when projects are on and drops them when off", () => {
    render(<Harness />);
    expect(screen.queryByTestId("grant-project-roots")).toBeNull();

    fireEvent.click(screen.getByTestId("grant-op-project"));
    expect(latest.ops).toContain("project");
    expect(grantNeedsProjectRoot(latest)).toBe(true);

    fireEvent.change(screen.getByTestId("grant-project-roots"), { target: { value: " /srv/code \n\n/srv/work\n/srv/code\n" } });
    expect(latest.projectRoots).toEqual(["/srv/code", "/srv/work"]);
    expect(grantNeedsProjectRoot(latest)).toBe(false);

    fireEvent.click(screen.getByTestId("grant-op-project"));
    expect(latest.ops).not.toContain("project");
    expect(latest.projectRoots).toBeUndefined();
  });

  it("parses one folder per line", () => {
    expect(parseProjectRoots("")).toEqual([]);
    expect(parseProjectRoots("/a\n /b \n/a")).toEqual(["/a", "/b"]);
  });
});
