import { act } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { FakeWsClient } from "@/test/fake-ws-client";
import { AutoEnqueuePanel } from "@/components/auto-enqueue-panel";
import type { WorkspaceAutoEnqueue } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";

const DEFAULT_ON: WorkspaceAutoEnqueue = {
  setting: { workspaceId: 7, enabled: true, set: false },
  default: true,
  integrationBranch: "develop",
};

function mount() {
  const client = new FakeWsClient();
  render(<AutoEnqueuePanel client={client as unknown as WsClient} workspaceId={7} />);
  return client;
}

describe("AutoEnqueuePanel", () => {
  it("loads the setting and shows the default and the integration branch", async () => {
    const client = mount();
    expect(client.nth("workspace.autoEnqueue.get")).toMatchObject({ params: { workspaceId: 7 } });
    expect(screen.queryByTestId("auto-enqueue-switch")).toBeNull();
    await act(async () => client.nth("workspace.autoEnqueue.get").resolve(DEFAULT_ON));
    expect(screen.getByRole("switch", { name: "Auto-enqueue" })).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("auto-enqueue-note")).toHaveTextContent(
      "On (default). A validated pull request into develop is queued by itself.",
    );
  });

  it("turning it off saves at once and shows the stored choice", async () => {
    const client = mount();
    await act(async () => client.nth("workspace.autoEnqueue.get").resolve(DEFAULT_ON));
    fireEvent.click(screen.getByRole("switch", { name: "Auto-enqueue" }));
    expect(client.nth("workspace.autoEnqueue.set")).toMatchObject({ params: { workspaceId: 7, enabled: false } });
    await act(async () =>
      client.nth("workspace.autoEnqueue.set").resolve({
        ...DEFAULT_ON,
        setting: { workspaceId: 7, enabled: false, set: true, updatedBy: "human" },
      }),
    );
    expect(screen.getByRole("switch", { name: "Auto-enqueue" })).toHaveAttribute("aria-checked", "false");
    expect(screen.getByTestId("auto-enqueue-note")).toHaveTextContent("Off. Pull requests wait for you to queue them.");
  });

  it("a refused save shows the error and goes back to the stored value", async () => {
    const client = mount();
    await act(async () => client.nth("workspace.autoEnqueue.get").resolve(DEFAULT_ON));
    fireEvent.click(screen.getByRole("switch", { name: "Auto-enqueue" }));
    await act(async () =>
      client.nth("workspace.autoEnqueue.set").reject(new Error("workspace.autoEnqueue.set: agents may not change this")),
    );
    expect(screen.getByRole("alert")).toHaveTextContent("agents may not change this");
    expect(screen.getByRole("switch", { name: "Auto-enqueue" })).toHaveAttribute("aria-checked", "true");
  });

  it("a failed load shows the error and no switch", async () => {
    const client = mount();
    await act(async () => client.nth("workspace.autoEnqueue.get").reject(new Error("workspace.autoEnqueue.get: no such workspace")));
    expect(screen.getByTestId("auto-enqueue-error")).toHaveTextContent("no such workspace");
    expect(screen.queryByTestId("auto-enqueue-switch")).toBeNull();
  });
});
