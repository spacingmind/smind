import { act } from "react";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { CreateTaskDialog } from "@/components/crud-dialogs";
import { TOP_LEVEL_REASON } from "@/components/new-task/host-target";
import { STORAGE_KEYS } from "@/lib/storage";
import type { Task, Workspace } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";
import { FakeWsClient } from "@/test/fake-ws-client";
import { renderWithClientProp as render } from "@/test/render-with-daemon";

// Issue 1142: the new-task form's "Runs on" picker.

const WORKSPACE = { ID: 3, Path: "/repo", Title: "Repo" } as Workspace;
const BRANCHES = { defaultBase: "develop", current: "develop", branches: [{ name: "develop", remote: "local" }] };
const PARENT = { ID: 5, WorkspaceID: 3, Title: "Parent task", Branch: "smind/parent" } as Task;
const TARGETS = {
  hosts: [
    { alias: "studio", hostId: "HOSTSTUDIO", create: true },
    { alias: "nas", hostId: "HOSTNAS", create: false, code: "not_granted", reason: "This host doesn't let this computer create tasks" },
  ],
};
const PROVIDERS = {
  providers: [{ id: "claude-native", label: "Claude Code", models: [{ id: "sonnet", label: "Sonnet", default: true }, { id: "opus", label: "Opus" }] }],
};

async function flush() {
  await act(async () => {
    await new Promise((r) => setTimeout(r, 0));
  });
}

async function open(parent: Task | undefined, targets: unknown = TARGETS) {
  const client = new FakeWsClient();
  const onCreated = vi.fn();
  const onStartedRemote = vi.fn();
  render(
    <CreateTaskDialog
      client={client as unknown as WsClient}
      workspace={WORKSPACE}
      spaces={[]}
      parent={parent}
      open
      onOpenChange={() => {}}
      onCreated={onCreated}
      onStartedRemote={onStartedRemote}
    />,
  );
  await flush();
  for (const c of client.calls.filter((c) => c.method === "workspace.branches")) c.resolve(BRANCHES);
  if (targets instanceof Error) client.nth("remote.targets", 0).reject(targets);
  else client.nth("remote.targets", 0).resolve(targets);
  await flush();
  fireEvent.change(screen.getByTestId("dialog-new-task-title-input"), { target: { value: "Port the importer" } });
  return { client, onCreated, onStartedRemote };
}

/** Answers the remote host's project list and the provider catalog the remote fields read. */
async function answerRemoteFields(client: FakeWsClient) {
  client.nth("remote.read", 0).resolve({ host: "studio", hostId: "HOSTSTUDIO", op: "workspaces", data: { workspaces: [{ id: 41, title: "importer" }] } });
  for (const c of client.calls.filter((c) => c.method === "provider.list")) c.resolve(PROVIDERS);
  await flush();
}

const submit = async () => {
  fireEvent.click(screen.getByTestId("dialog-new-task-submit"));
  await flush();
};

beforeEach(() => localStorage.clear());
afterEach(() => cleanup());

describe("New sub-task: Runs on", () => {
  it("offers a host whose grant allows create and disables a refused one with the reason", async () => {
    await open(PARENT);
    expect(screen.getByTestId("new-task-host-local")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("new-task-host-HOSTSTUDIO")).toBeEnabled();
    const refused = screen.getByTestId("new-task-host-HOSTNAS");
    expect(refused).toBeDisabled();
    expect(refused).toHaveTextContent("This host doesn't let this computer create tasks");
    fireEvent.click(refused);
    expect(screen.getByTestId("new-task-host-local")).toHaveAttribute("aria-checked", "true");
  });

  it("starts the sub-task on the picked host, filed under its parent, and remembers the pick", async () => {
    const { client, onCreated, onStartedRemote } = await open(PARENT);
    fireEvent.click(screen.getByTestId("new-task-host-HOSTSTUDIO"));
    await flush();
    await answerRemoteFields(client);
    // The local-only controls give way to what the host needs up front.
    expect(screen.queryByTestId("stack-base")).toBeNull();
    expect(screen.queryByTestId("dialog-new-task-no-worktree")).toBeNull();

    fireEvent.click(screen.getByTestId("new-task-remote-workspace"));
    fireEvent.click(screen.getByRole("option", { name: "importer" }));
    fireEvent.change(screen.getByTestId("new-task-remote-prompt"), { target: { value: "Port the CSV importer to streams" } });
    await submit();

    expect(client.calls.filter((c) => c.method === "task.create")).toEqual([]);
    expect(client.nth("remote.write", 0).params).toEqual({
      host: "HOSTSTUDIO",
      op: "create",
      workspaceId: 41,
      provider: "claude-native",
      model: "sonnet",
      title: "Port the importer",
      prompt: "Port the CSV importer to streams",
      parentTaskId: 5,
    });
    client.nth("remote.write", 0).resolve({ host: "studio", globalId: "studio:12", taskId: 12, runId: "r", events: [] });
    await flush();
    expect(onStartedRemote).toHaveBeenCalledTimes(1);
    expect(onCreated).not.toHaveBeenCalled();
    expect(JSON.parse(localStorage.getItem(STORAGE_KEYS.newTaskHost) ?? "null")).toBe("HOSTSTUDIO");
  });

  it("asks for the prompt before sending: the host starts the task straight away", async () => {
    const { client } = await open(PARENT);
    fireEvent.click(screen.getByTestId("new-task-host-HOSTSTUDIO"));
    await flush();
    await answerRemoteFields(client);
    fireEvent.click(screen.getByTestId("new-task-remote-workspace"));
    fireEvent.click(screen.getByRole("option", { name: "importer" }));
    await submit();
    expect(screen.getByText(/Write what the task should do/)).toBeInTheDocument();
    expect(client.calls.filter((c) => c.method === "remote.write")).toEqual([]);
  });

  it("opens on the remembered host while it still takes creates", async () => {
    localStorage.setItem(STORAGE_KEYS.newTaskHost, JSON.stringify("HOSTSTUDIO"));
    await open(PARENT);
    expect(screen.getByTestId("new-task-host-HOSTSTUDIO")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("new-task-remote-prompt")).toBeInTheDocument();
  });

  it("falls back to this host when the remembered host no longer takes creates", async () => {
    localStorage.setItem(STORAGE_KEYS.newTaskHost, JSON.stringify("HOSTNAS"));
    const { client } = await open(PARENT);
    expect(screen.getByTestId("new-task-host-local")).toHaveAttribute("aria-checked", "true");
    await submit();
    expect(client.nth("task.create", 0).params).toMatchObject({ workspaceId: 3, title: "Port the importer", parentTaskId: 5 });
  });

  it("picking this host again is remembered too", async () => {
    localStorage.setItem(STORAGE_KEYS.newTaskHost, JSON.stringify("HOSTSTUDIO"));
    await open(PARENT);
    fireEvent.click(screen.getByTestId("new-task-host-local"));
    expect(screen.getByTestId("new-task-host-local")).toHaveAttribute("aria-checked", "true");
    expect(localStorage.getItem(STORAGE_KEYS.newTaskHost)).toBeNull();
  });
});

describe("New task (top level): Runs on", () => {
  it("lists the connected hosts disabled with why, and creates the task here", async () => {
    localStorage.setItem(STORAGE_KEYS.newTaskHost, JSON.stringify("HOSTSTUDIO"));
    const { client } = await open(undefined);
    expect(screen.getByTestId("new-task-host-local")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("new-task-host-HOSTSTUDIO")).toBeDisabled();
    expect(screen.getByTestId("new-task-host-HOSTSTUDIO")).toHaveTextContent(TOP_LEVEL_REASON);
    fireEvent.click(screen.getByTestId("dialog-new-task-no-worktree"));
    await submit();
    expect(client.nth("task.create", 0).params).toMatchObject({ workspaceId: 3, title: "Port the importer", worktree: "none" });
    expect(client.calls.filter((c) => c.method === "remote.write")).toEqual([]);
  });
});

describe("No connected hosts", () => {
  it("shows no picker when the daemon has none or connected hosts are off", async () => {
    await open(PARENT, { hosts: [] });
    expect(screen.queryByTestId("new-task-host-picker")).toBeNull();
    cleanup();
    await open(PARENT, new Error("method not found: remote.targets"));
    expect(screen.queryByTestId("new-task-host-picker")).toBeNull();
  });
});
