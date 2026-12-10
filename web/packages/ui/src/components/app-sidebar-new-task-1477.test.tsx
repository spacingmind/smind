import { act } from "react";
import { screen, waitFor } from "@testing-library/react";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import { describe, expect, it } from "vitest";

import { AppSidebar } from "@/components/app-sidebar";
import { SidebarProvider } from "@/components/ui/sidebar";
import { FakeWsClient } from "@/test/fake-ws-client";
import type { Space, Task, Workspace } from "@/lib/types";

const WORKSPACE: Workspace = { vcs: "git",
  ID: 1,
  Path: "/tmp/ws",
  Title: "My Workspace",
  RoutingPolicy: "",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
};

const TASK: Task = { inPlace: false,
  ID: 42,
  WorkspaceID: 1,
  SpaceID: null,
  Title: "Fix the bug",
  Status: "active",
  WorktreePath: null,
  Branch: "fix-bug",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
  ArchivedAt: null,
};

const SPACE_99: Space = {
  ID: 99,
  WorkspaceID: 1,
  Title: "Late space",
  EnvData: "",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
};

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

function makeEventsStub(client: FakeWsClient) {
  const listeners = new Map<string, Set<(payload: unknown) => void>>();
  return {
    events: {
      subscribe(topic: string, listener: (payload: unknown) => void): () => void {
        let set = listeners.get(topic);
        if (!set) {
          set = new Set();
          listeners.set(topic, set);
        }
        set.add(listener);
        return () => set!.delete(listener);
      },
    },
    fire(topic: string, payload: unknown): void {
      act(() => {
        client.pushNotification(topic, payload);
        for (const l of listeners.get(topic) ?? []) l(payload);
      });
    },
  };
}

async function resolveWorkspaceTree(client: FakeWsClient, tasks: Task[] = [TASK]): Promise<void> {
  client.nth("workspace.list", 0).resolve([WORKSPACE]);
  await flush();
  client.nth("space.list", 0).resolve([]);
  client.nth("task.list", 0).resolve(tasks);
  await flush();
}

async function resolveRefresh(client: FakeWsClient, tasks: Task[]): Promise<void> {
  client.nth("workspace.list", 1).resolve([WORKSPACE]);
  await flush();
  await flush();
  client.nth("space.list", 1).resolve([SPACE_99]);
  const treeLists = client.calls.filter((c) => c.method === "task.list" && !(c.params as { archived?: boolean }).archived);
  treeLists[1].resolve(tasks);
  await flush();
}

describe("AppSidebar new task (1477)", () => {
  it("task.created for an unfetched space invalidates the tree and shows after refetch", async () => {
    const client = new FakeWsClient();
    const stub = makeEventsStub(client);

    render(
      <SidebarProvider>
        <AppSidebar client={client as never} selectedTaskId={null} events={stub.events} />
      </SidebarProvider>,
    );

    await resolveWorkspaceTree(client);
    await screen.findByText("Fix the bug");

    const created: Task = { ...TASK, ID: 43, Title: "Unfetched space task", SpaceID: 99 };

    // Fire the daemon event for a task whose SpaceID is not in the cached tree.
    stub.fire("task.created", { task: created });

    // The bridge must re-read the whole tree instead of dropping the row.
    await waitFor(() => {
      expect(client.calls.filter((c) => c.method === "workspace.list").length).toBe(2);
    });

    await resolveRefresh(client, [TASK, created]);

    expect(await screen.findByText("Unfetched space task")).toBeInTheDocument();
  });
});