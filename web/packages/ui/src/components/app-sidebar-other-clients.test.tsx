// The sidebar's "Only workspaces added here" filter (issue 1142): on a daemon several clients share, it hides the
// workspaces another client added; unlabelled workspaces always stay.
import { act } from "react";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import { afterEach, describe, expect, it } from "vitest";

import { AppSidebar } from "@/components/app-sidebar";
import { SidebarProvider } from "@/components/ui/sidebar";
import { FakeWsClient } from "@/test/fake-ws-client";
import { reloadAllPreferenceStores } from "@/stores/create-preference-store";
import type { Task, Workspace } from "@/lib/types";

function makeWorkspace(id: number, title: string, createdByClient?: string): Workspace {
  return {
    vcs: "git",
    ID: id,
    Path: `/tmp/ws${id}`,
    Title: title,
    RoutingPolicy: "",
    CreatedAt: "2024-01-01T00:00:00Z",
    UpdatedAt: "2024-01-01T00:00:00Z",
    ...(createdByClient ? { createdByClient } : {}),
  };
}

function makeTask(id: number, workspaceId: number, title: string): Task {
  return {
    inPlace: false,
    ID: id,
    WorkspaceID: workspaceId,
    SpaceID: null,
    Title: title,
    Status: "active",
    WorktreePath: null,
    Branch: null,
    CreatedAt: "2024-01-01T00:00:00Z",
    UpdatedAt: "2024-01-01T00:00:00Z",
    ArchivedAt: null,
  };
}

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

async function mountSidebar(workspaces: Workspace[], tasks: Task[]) {
  const client = new FakeWsClient();
  render(
    <SidebarProvider>
      <AppSidebar client={client as never} />
    </SidebarProvider>,
  );
  client.nth("workspace.list", 0).resolve(workspaces);
  await flush();
  workspaces.forEach((ws, i) => {
    client.nth("space.list", i).resolve([]);
    client.nth("task.list", i).resolve(tasks.filter((t) => t.WorkspaceID === ws.ID));
  });
  await flush();
  await screen.findAllByTestId("sidebar-task-row");
  return client;
}

const titles = () => screen.queryAllByTestId("task-title").map((el) => el.textContent);

afterEach(() => {
  cleanup();
  window.localStorage.clear();
  reloadAllPreferenceStores();
});

describe("sidebar other-clients filter", () => {
  it("hides another client's workspace and keeps this client's and unlabelled ones", async () => {
    const client = await mountSidebar(
      [makeWorkspace(1, "Mine", "local:me"), makeWorkspace(2, "Theirs", "local:other"), makeWorkspace(3, "Old")],
      [makeTask(1, 1, "Mine task"), makeTask(2, 2, "Their task"), makeTask(3, 3, "Old task")],
    );
    const whoami = await waitFor(() => client.nth("client.whoami", 0));
    expect(whoami.params).toEqual({ clientId: expect.any(String) });
    await act(async () => {
      whoami.resolve({ principal: "local:me" });
    });
    await flush();

    const toggle = await screen.findByTestId("sidebar-other-clients-filter");
    expect(toggle).toHaveAttribute("aria-pressed", "false");
    expect(titles()).toEqual(expect.arrayContaining(["Mine task", "Their task", "Old task"]));

    fireEvent.click(toggle);
    expect(toggle).toHaveAttribute("aria-pressed", "true");
    expect(titles()).toEqual(expect.arrayContaining(["Mine task", "Old task"]));
    expect(titles()).not.toContain("Their task");

    fireEvent.click(toggle);
    expect(titles()).toContain("Their task");
  });

  it("shows no toggle and never asks when no workspace carries a client label", async () => {
    const client = await mountSidebar([makeWorkspace(1, "Old")], [makeTask(1, 1, "Old task")]);
    await flush();
    expect(client.calls.some((c) => c.method === "client.whoami")).toBe(false);
    expect(screen.queryByTestId("sidebar-other-clients-filter")).not.toBeInTheDocument();
  });
});
