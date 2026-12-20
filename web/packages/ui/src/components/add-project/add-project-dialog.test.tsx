import { act } from "react";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { HostStep } from "@/components/add-project/host-step";
import { AddProjectDialog } from "@/components/add-project/add-project-dialog";
import { FleetDaemon, fleetHost } from "@/test/fleet-fixtures";
import { renderWithClientProp, renderWithDaemon } from "@/test/render-with-daemon";
import { FakeWsClient } from "@/test/fake-ws-client";
import type { Connection } from "@/lib/platform";
import type { SessionProject, Workspace } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 10; i++) await Promise.resolve();
  });
}

// Mutable per case: the desktop build flag, the app-shell connection state the
// mocked `desktop` answers with, and every selectConnection it was asked for
// (settings-dialog.test.tsx mocks the platform module the same way so
// `isDesktop` can flip between the web and desktop builds inside one file).
const platformState = vi.hoisted(() => ({
  desktop: false,
  current: { id: "conn-current", kind: "local", label: "This Mac", baseUrl: "http://127.0.0.1:7700" } as Connection,
  saved: [] as Connection[],
  selected: [] as string[],
}));

vi.mock("@/lib/platform", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/platform")>();
  const mocked = Object.create(null) as typeof actual;
  for (const key of Object.keys(actual) as Array<keyof typeof actual>) {
    Object.defineProperty(mocked, key, {
      enumerable: true,
      get: () => {
        if (key === "isDesktop") return platformState.desktop;
        if (key === "desktop") {
          return {
            ...actual.desktop,
            getCurrentConnection: () => Promise.resolve(platformState.current),
            listConnections: () => Promise.resolve([platformState.current, ...platformState.saved]),
            selectConnection: (id: string) => {
              platformState.selected.push(id);
              return Promise.resolve(platformState.current);
            },
          };
        }
        return actual[key];
      },
    });
  }
  return mocked;
});

function resetPlatform() {
  platformState.desktop = false;
  platformState.current = { id: "conn-current", kind: "local", label: "This Mac", baseUrl: "http://127.0.0.1:7700" };
  platformState.saved = [];
  platformState.selected = [];
}

/** The dialog as the sidebar mounts it, on a fake client whose calls the test resolves by hand. */
function renderDialog(
  onProjectReady = vi.fn(),
  onOpenChange = vi.fn(),
  workspaces: Workspace[] = [],
  onStartTask = vi.fn(),
) {
  const client = new FakeWsClient();
  const view = renderWithClientProp(
    <AddProjectDialog
      client={client as unknown as WsClient}
      open
      onOpenChange={onOpenChange}
      workspaces={workspaces}
      onProjectReady={onProjectReady}
      onStartTask={onStartTask}
    />,
  );
  return { view, client, onProjectReady, onOpenChange, onStartTask };
}

/** One current workspace, as workspace.list answers it. */
function workspaceFixture(path: string, title: string): Workspace {
  return { vcs: "git",
    ID: 1,
    Path: path,
    Title: title,
    RoutingPolicy: "",
    CreatedAt: "2026-01-02T03:04:05Z",
    UpdatedAt: "2026-01-02T03:04:05Z",
  };
}

let hostSeq = 0;

/**
 * A desktop connection with a fresh id, so every test below owns its recents
 * key (the connection id, C1 D4): the recents module keeps a session-level
 * cache, and one key per test keeps one test's recents out of the next.
 */
function ownHost(label: string): Connection {
  hostSeq += 1;
  return { id: `conn-${label}-${hostSeq}`, kind: "local", label: "This Mac", baseUrl: "http://127.0.0.1:7700" };
}


describe("Add project host step", () => {
  beforeEach(resetPlatform);

  it("add_project_host_chip_shows_the_current_connection", async () => {
    platformState.desktop = true;
    platformState.current = { id: "conn-current", kind: "local", label: "This Mac", baseUrl: "http://127.0.0.1:7700" };
    const d = new FleetDaemon();
    renderWithDaemon(<HostStep />, d);
    await flush();

    expect(screen.getByTestId("add-project-host-chip")).toHaveTextContent("This Mac")
    expect(screen.getByTestId("add-project-host-chip")).toHaveTextContent("127.0.0.1:7700");
    expect(screen.queryByTestId("add-project-hosts")).toBeNull();
  });

  it("add_project_one_host_shows_only_the_chip", async () => {
    // Web build: no saved connections, no approved fleet hosts.
    const d = new FleetDaemon();
    renderWithDaemon(<HostStep />, d);
    await flush();

    expect(screen.getByTestId("add-project-host-chip")).toHaveTextContent(`This server${window.location.host}`);
    expect(screen.queryByTestId("add-project-hosts")).toBeNull();
  });

  it("add_project_fleet_rows_are_disabled_with_the_reason", async () => {
    const d = new FleetDaemon();
    d.hosts = [
      fleetHost({ hostId: "h1abc", alias: "mac", label: "Mac", state: "approved" }),
      fleetHost({ hostId: "h2nas", alias: "", label: "Nas", state: "approved" }),
      fleetHost({ hostId: "h3pen", alias: "pen", label: "Pending", state: "pending" }),
      fleetHost({ hostId: "h4rev", alias: "rev", label: "Revoked", state: "revoked" }),
    ];
    renderWithDaemon(<HostStep />, d);
    await flush();

    expect(screen.queryByTestId("add-project-host-chip")).toBeNull();
    expect(screen.getByTestId("add-project-hosts")).toBeInTheDocument();
    const mac = screen.getByTestId("add-project-host-fleet-h1abc");
    const nas = screen.getByTestId("add-project-host-fleet-h2nas");
    expect(mac).toHaveTextContent("mac");
    expect(mac).toHaveTextContent("This host doesn't let this computer add projects");
    expect(mac).toHaveAttribute("aria-disabled", "true");
    // No alias: the host's own label is the name.
    expect(nas).toHaveTextContent("Nas");
    expect(nas).toHaveTextContent("doesn't let this computer add projects");
    // Pending and revoked hosts are never listed.
    expect(screen.queryByTestId("add-project-host-fleet-h3pen")).toBeNull();
    expect(screen.queryByTestId("add-project-host-fleet-h4rev")).toBeNull();
    // Plain rows, never buttons.
    expect(mac.tagName).toBe("DIV");
    expect(mac.querySelector("button")).toBeNull();

    await act(async () => {
      fireEvent.click(mac);
      fireEvent.click(nas);
    });
    // Clicking a fleet row sends nothing: the only client traffic is the
    // reads the harness itself makes (the events subscription and the host
    // list the step asked for).
    const reads = new Set(["fleet.host.list", "events.subscribe", "remote.targets"]);
    expect(d.calls.filter((c) => !reads.has(c.method))).toEqual([]);
  });

  it("add_project_fleet_host_with_project_roots_adds_a_project_there", async () => {
    // Issue 1142: a connected host whose grant names project folders offers "New project here"; the project is a
    // new folder inside one of those folders, sent as remote.write {op: "project"}.
    const d = new FleetDaemon();
    d.hosts = [
      fleetHost({ hostId: "h1abc", alias: "mac", label: "Mac", state: "approved" }),
      fleetHost({ hostId: "h2nas", alias: "nas", label: "Nas", state: "approved" }),
    ];
    d.targets = [
      { alias: "mac", hostId: "h1abc", create: true, projectRoots: ["/Users/me/code", "/Users/me/work"] },
      { alias: "nas", hostId: "h2nas", create: true },
    ];
    renderWithDaemon(<HostStep />, d);
    await flush();
    await flush();

    // The host without project folders keeps its reason.
    expect(screen.getByTestId("add-project-host-fleet-h2nas")).toHaveTextContent("doesn't let this computer add projects");
    const open = await screen.findByTestId("add-project-host-fleet-open-h1abc");
    await act(async () => {
      fireEvent.click(open);
    });
    fireEvent.click(screen.getByTestId("add-project-fleet-root-h1abc"));
    fireEvent.click(await screen.findByRole("option", { name: "/Users/me/work" }));
    fireEvent.change(screen.getByTestId("add-project-fleet-name-h1abc"), { target: { value: "widget" } });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-fleet-submit-h1abc"));
    });
    await flush();

    const writes = d.calls.filter((c) => c.method === "remote.write");
    expect(writes).toHaveLength(1);
    expect(writes[0]?.params).toEqual({ host: "h1abc", op: "project", root: "/Users/me/work", name: "widget", git: true });
    expect(screen.getByTestId("add-project-fleet-done-h1abc")).toHaveTextContent("/Users/me/work/widget");
  });

  it("add_project_fleet_project_needs_a_folder_name", async () => {
    const d = new FleetDaemon();
    d.hosts = [fleetHost({ hostId: "h1abc", alias: "mac", label: "Mac", state: "approved" })];
    d.targets = [{ alias: "mac", hostId: "h1abc", create: true, projectRoots: ["/Users/me/code"] }];
    renderWithDaemon(<HostStep />, d);
    await flush();
    await flush();
    await act(async () => {
      fireEvent.click(await screen.findByTestId("add-project-host-fleet-open-h1abc"));
    });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-fleet-submit-h1abc"));
    });
    expect(screen.getByTestId("add-project-fleet-error-h1abc")).toHaveTextContent("Name the new folder.");
    expect(d.calls.filter((c) => c.method === "remote.write")).toHaveLength(0);
  });

  it("add_project_saved_connections_are_listed_not_switchable", async () => {
    platformState.desktop = true;
    platformState.saved = [
      { id: "conn-office", kind: "url", label: "Office daemon", baseUrl: "http://office:7700" },
      { id: "conn-basement", kind: "ssh", label: "Basement server", baseUrl: "http://basement:7700" },
    ];
    const d = new FleetDaemon();
    renderWithDaemon(<HostStep />, d);
    await flush();

    expect(screen.queryByTestId("add-project-host-chip")).toBeNull();
    const office = screen.getByTestId("add-project-host-saved-conn-office");
    const basement = screen.getByTestId("add-project-host-saved-conn-basement");
    expect(office).toHaveTextContent("Office daemon");
    expect(office).toHaveTextContent("Switch it in Settings → Hosts");
    expect(basement).toHaveTextContent("Basement server");
    expect(basement).toHaveTextContent("Switch it in Settings → Hosts");
    // The current connection is the selected row, not one of the saved ones.
    expect(screen.getByTestId("add-project-host-current")).toHaveTextContent("This Mac");
    expect(screen.getByTestId("add-project-host-current")).toHaveTextContent("Selected");
    expect(screen.getByTestId("add-project-host-current")).toHaveAttribute("aria-current", "true");
    expect(office).toHaveTextContent("office:7700");
    expect(office).not.toHaveAttribute("aria-current");
    // Plain rows, never buttons.
    expect(office.tagName).toBe("DIV");
    expect(office.querySelector("button")).toBeNull();

    await act(async () => {
      fireEvent.click(office);
      fireEvent.click(basement);
    });
    // Listing a saved connection never switches to it from inside the dialog.
    expect(platformState.selected).toEqual([]);
  });
});

describe("Add project dialog", () => {
  beforeEach(resetPlatform);

  it("add_project_only_open_a_folder_is_live", async () => {
    const { client, onOpenChange } = renderDialog();
    await flush();

    // Open a folder, New project, Clone from Git and From a past session are
    // the four live methods (C2, C3, C5); Open is the preselection.
    const open = screen.getByTestId("add-project-method-open");
    expect(open.tagName).toBe("BUTTON");
    expect(open).toHaveAttribute("aria-pressed", "true");
    const fresh = screen.getByTestId("add-project-method-new");
    expect(fresh.tagName).toBe("BUTTON");
    expect(fresh).toHaveAttribute("aria-pressed", "false");
    const clone = screen.getByTestId("add-project-method-clone");
    expect(clone.tagName).toBe("BUTTON");
    expect(clone).toHaveAttribute("aria-pressed", "false");
    // "From a past session" is live too (C5): a real button, off until picked.
    const past = screen.getByTestId("add-project-method-session");
    expect(past.tagName).toBe("BUTTON");
    expect(past).toHaveAttribute("aria-pressed", "false");
    expect(past).not.toHaveAttribute("aria-disabled");
    await act(async () => {
      fireEvent.click(past);
    });
    // Picking it swaps in the past-session step (its scan is a read), and the
    // dialog is still open and quiet: nothing was created.
    expect(past).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("add-project-session-loading")).toBeInTheDocument();
    expect(screen.getByTestId("add-project-dialog")).toBeInTheDocument();
    expect(screen.queryByTestId("add-project-error")).toBeNull();
    expect(onOpenChange).not.toHaveBeenCalled();
    expect(client.calls.filter((c) => c.method === "workspace.create")).toHaveLength(0);
    expect(client.calls.filter((c) => c.method === "workspace.clone")).toHaveLength(0);
  });

  it("add_project_errors_are_sentences_and_the_dialog_stays_open", async () => {
    const { client, onProjectReady } = renderDialog();
    await flush();

    fireEvent.change(screen.getByTestId("add-project-path-input"), { target: { value: "/tmp/repo" } });
    await flush();
    fireEvent.click(screen.getByTestId("add-project-submit"));

    const create = await waitFor(() => client.nth("workspace.create"));
    expect(create.params).toEqual({ path: "/tmp/repo", clientId: expect.any(String) });
    await act(async () => {
      create.reject(new Error("workspace.create: workspace: /tmp/repo is not a git repository"));
    });
    await flush();

    // The method and package labels are dropped: the person reads one sentence.
    expect(screen.getByTestId("add-project-error")).toHaveTextContent("/tmp/repo is not a git repository.");
    // The dialog stays open with the typed path kept, ready to fix and retry.
    expect(screen.getByTestId("add-project-dialog")).toBeInTheDocument();
    expect(screen.getByTestId("add-project-path-input")).toHaveValue("/tmp/repo");
    expect(onProjectReady).not.toHaveBeenCalled();
  });

  it("add_project_bad_path_error_is_plain_wording_not_the_raw_stat_text", async () => {
    // A-15 (#1077): a path submitted before the folder check judged it (Enter, no blur) reaches the daemon, which
    // answers with Go's raw stat error. The person reads the folder check's plain sentence instead.
    platformState.desktop = true;
    platformState.current = ownHost("bad-path");
    const { client } = renderDialog();
    await flush();

    fireEvent.change(screen.getByTestId("add-project-path-input"), { target: { value: "/w/nope" } });
    await flush();
    fireEvent.click(screen.getByTestId("add-project-submit"));

    const create = await waitFor(() => client.nth("workspace.create"));
    await act(async () => {
      create.reject(new Error('workspace.create: workspace path "/w/nope": stat /w/nope: no such file or directory'));
    });
    await flush();

    const error = screen.getByTestId("add-project-error");
    expect(error).toHaveTextContent("This folder does not exist on this Mac.");
    expect(error).not.toHaveTextContent("stat");
    expect(error).not.toHaveTextContent("no such file");
    expect(screen.getByTestId("add-project-path-input")).toHaveValue("/w/nope");
  });

  it("add_project_browse_home_place_lists_the_daemon_home", async () => {
    const { client } = renderDialog();
    await flush();

    fireEvent.click(screen.getByTestId("add-project-browse-button"));
    await flush();
    // The chooser opens at the daemon's home (fs.listDir with no path); the
    // Home place re-asks exactly that question.
    const first = await waitFor(() => client.nth("fs.listDir"));
    expect(first.params).toBeUndefined();
    await act(async () => {
      first.resolve({
        path: "/home/dev/repo",
        parent: "/home/dev",
        entries: [{ name: "nested", path: "/home/dev/repo/nested", isGitRepo: false }],
      });
    });
    await flush();

    fireEvent.click(screen.getByTestId("folder-picker-home"));
    const home = await waitFor(() => client.nth("fs.listDir", 1));
    expect(home.params).toBeUndefined();
  });
});

describe("Add project open a folder", () => {
  beforeEach(resetPlatform);

  /** Blurs the path input with the given value, so the folder check runs (C1 D3: validation on blur). */
  async function typeAndBlur(path: string): Promise<void> {
    const input = screen.getByTestId("add-project-path-input");
    fireEvent.change(input, { target: { value: path } });
    await flush();
    fireEvent.blur(input);
    await flush();
  }

  it("add_project_accepts_a_folder_without_git", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("non-git");
    const { client } = renderDialog();
    await flush();

    await typeAndBlur("/w/plain");
    // The check asks for the PARENT of the typed path (fs.listDir says nothing about the listed dir itself).
    const parent = client.nth("fs.listDir", 0);
    expect(parent.params).toEqual({ path: "/w" });
    await act(async () => {
      parent.resolve({
        path: "/w",
        parent: "/",
        entries: [{ name: "plain", path: "/w/plain", isGitRepo: false }],
      });
    });
    await flush();

    expect(screen.getByTestId("add-project-notice-no-git")).toHaveTextContent("This folder isn't a git repository. sMind runs tasks directly in it, and changes can't be undone yet.");
    expect(screen.queryByTestId("add-project-hint-not-git")).toBeNull();
    expect(screen.getByTestId("add-project-submit")).toBeEnabled();

    // No git-init action of any kind (C1 has none; that is C2): the instruction is text only.
    expect(screen.queryByRole("button", { name: /git init/i })).toBeNull();
    expect(screen.queryByRole("link", { name: /git init/i })).toBeNull();

    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    await flush();
    expect(client.nth("workspace.create").params).toEqual({ path: "/w/plain", clientId: expect.any(String) });
  });

  it("add_project_missing_folder_is_said_before_submit", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("missing");
    const { client } = renderDialog();
    await flush();

    await typeAndBlur("/w/nope");
    const parent = client.nth("fs.listDir", 0);
    await act(async () => {
      // The parent lists another folder: the typed one is not there.
      parent.resolve({
        path: "/w",
        parent: "/",
        entries: [{ name: "plain", path: "/w/plain", isGitRepo: true }],
      });
    });
    await flush();

    // <host> is the current connection's name (useProjectHosts().current.name).
    expect(screen.getByTestId("add-project-hint-missing")).toHaveTextContent("This folder does not exist on this Mac.");
    expect(screen.getByTestId("add-project-submit")).toBeDisabled();
    expect(client.calls.filter((call) => call.method === "workspace.create")).toHaveLength(0);
  });

  it("add_project_relative_path_gets_a_hint", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("relative");
    const { client } = renderDialog();
    await flush();

    await typeAndBlur("code/x");
    expect(screen.getByTestId("add-project-hint-relative")).toHaveTextContent("Use an absolute path, or start with ~.");
    expect(screen.getByTestId("add-project-submit")).toBeDisabled();
    // A relative path is judged client-side: no fs call, no create.
    expect(client.calls.filter((call) => call.method === "fs.listDir")).toHaveLength(0);
    expect(client.calls.filter((call) => call.method === "workspace.create")).toHaveLength(0);
  });

  it("add_project_duplicate_path_switches_instead_of_creating", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("duplicate");
    const alpha = workspaceFixture("/w/alpha", "Alpha");
    const { client, onProjectReady, onOpenChange } = renderDialog(vi.fn(), vi.fn(), [alpha]);
    await flush();

    // The trailing-slash variant of the existing path still matches (D5: the normalised path is compared).
    await typeAndBlur("/w/alpha/");
    expect(screen.getByTestId("add-project-hint-duplicate")).toHaveTextContent("Already a project: Alpha.");
    expect(screen.getByTestId("add-project-open-existing")).toBeInTheDocument();
    expect(screen.getByTestId("add-project-submit")).toHaveTextContent("Open project");

    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    await flush();

    // Find-or-switch: the existing project is opened, the dialog switches to
    // the done state naming it (D6) instead of closing, and nothing is created.
    expect(onProjectReady).toHaveBeenCalledWith(alpha, "existing");
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Alpha is already a project.");
    expect(screen.getByTestId("add-project-dialog")).toBeInTheDocument();
    expect(onOpenChange).not.toHaveBeenCalled();
    expect(client.calls.filter((call) => call.method === "workspace.create")).toHaveLength(0);
    // The duplicate was decided without any fs call.
    expect(client.calls.filter((call) => call.method === "fs.listDir")).toHaveLength(0);
  });

  it("add_project_after_create_selects_and_offers_start_a_task", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("done");
    const { view, client, onProjectReady, onOpenChange, onStartTask } = renderDialog();
    await flush();

    await typeAndBlur("/w/new2");
    const parent = client.nth("fs.listDir", 0);
    await act(async () => {
      parent.resolve({
        path: "/w",
        parent: "/",
        entries: [{ name: "new2", path: "/w/new2", isGitRepo: true }],
      });
    });
    await flush();

    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    const create = await waitFor(() => client.nth("workspace.create", 0));
    expect(create.params).toEqual({ path: "/w/new2", clientId: expect.any(String) });
    const created: Workspace = { ...workspaceFixture("/w/new2", "New2"), ID: 9 };
    await act(async () => {
      create.resolve(created);
    });
    await flush();

    // The sidebar is told at once (it expands the project and scrolls it into
    // view), and the dialog switches to the done view instead of closing (D6):
    // the form's Add/Cancel footer is gone with the form.
    expect(onProjectReady).toHaveBeenCalledTimes(1);
    expect(onProjectReady).toHaveBeenCalledWith(created, "created");
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("New2 is ready.");
    expect(screen.queryByTestId("add-project-cancel")).toBeNull();
    expect(screen.queryByTestId("add-project-submit")).toBeNull();
    // The dialog carries no sentence about git at all, in the done state either.
    expect(screen.getByTestId("add-project-dialog").textContent).not.toMatch(/git repositor|must be/i);

    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-start-task"));
    });
    await flush();
    // Start a task hands the workspace over and closes the dialog.
    expect(onStartTask).toHaveBeenCalledWith(created);
    expect(onOpenChange).toHaveBeenCalledWith(false);
    view.unmount();

    // A duplicate path reaches the same done state by opening the existing
    // project: "is already a project.", and no create was ever sent.
    const alpha = workspaceFixture("/w/alpha", "Alpha");
    const dup = renderDialog(vi.fn(), vi.fn(), [alpha]);
    await flush();
    await typeAndBlur("/w/alpha/");
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    await flush();
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Alpha is already a project.");
    expect(dup.onProjectReady).toHaveBeenCalledWith(alpha, "existing");
    expect(dup.client.calls.filter((call) => call.method === "workspace.create")).toHaveLength(0);
    dup.view.unmount();
  });

  it("add_project_tilde_is_expanded_when_submitting_with_enter", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("tilde-enter");
    const { client } = renderDialog();
    await flush();
    // Typed and submitted with Enter: the path never lost focus, so no blur check ran first.
    fireEvent.change(screen.getByTestId("add-project-path-input"), { target: { value: "~/code/y" } });
    await act(async () => {
      fireEvent.submit(screen.getByTestId("add-project-path-input").closest("form")!);
    });
    const home = await waitFor(() => client.nth("fs.listDir", 0));
    await act(async () => {
      home.resolve({ path: "/home/u", parent: "/home", entries: [] });
    });
    const parent = await waitFor(() => client.nth("fs.listDir", 1));
    await act(async () => {
      parent.resolve({ path: "/home/u/code", parent: "/home/u", entries: [{ name: "y", path: "/home/u/code/y", isGitRepo: true }] });
    });
    const create = await waitFor(() => client.nth("workspace.create", 0));
    expect(create.params).toEqual({ path: "/home/u/code/y", clientId: expect.any(String) });
  });

  it("add_project_copy_is_plain_and_the_host_chip_is_a_chip", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("copy");
    renderDialog();
    await flush();
    const dialog = screen.getByTestId("add-project-dialog");
    // No sentence under the title at all (a folder does not need to be a git repository).
    expect(dialog.textContent).not.toMatch(/git repositor|must be/i);
    expect(dialog.textContent).not.toContain("--");
    expect(dialog.textContent?.toLowerCase()).not.toContain("worktree");
    // the host chip is a pill with the server icon, shrink-wrapped, not a full-width input-like bar
    const chip = screen.getByTestId("add-project-host-chip");
    expect(chip).toHaveClass("rounded-full", "w-fit", "justify-self-start");
    expect(chip.querySelector("svg")).not.toBeNull();
    // the friendly name comes first, the address after it, muted
    expect(chip.querySelectorAll("span")[0]).toHaveTextContent("This Mac");
    expect(chip.querySelectorAll("span")[1]).toHaveTextContent("127.0.0.1:7700");
    expect(chip.querySelectorAll("span")[1]).toHaveClass("text-foreground-muted");
  });

  /** Drives the dialog to the done state ("New2 is ready.") the way a mouse user would. */
  async function landOnDone() {
    platformState.desktop = true;
    platformState.current = ownHost("ring");
    const { client } = renderDialog();
    await flush();
    await typeAndBlur("/w/new2");
    await act(async () => {
      client.nth("fs.listDir", 0).resolve({
        path: "/w",
        parent: "/",
        entries: [{ name: "new2", path: "/w/new2", isGitRepo: true }],
      });
    });
    await flush();
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    const create = await waitFor(() => client.nth("workspace.create", 0));
    await act(async () => {
      create.resolve({ ...workspaceFixture("/w/new2", "New2"), ID: 9 });
    });
    await flush();
    expect(screen.getByTestId("add-project-done")).toBeInTheDocument();
  }

  it("add_project_no_focus_ring_after_create", async () => {
    await landOnDone();
    // Focus lands on the dialog box with no outline, not on a button: a programmatic
    // focus on Start a task would draw the keyboard ring for a mouse flow.
    const box = screen.getByTestId("add-project-dialog");
    expect(box).toHaveFocus();
    expect(box).toHaveClass("outline-none", "focus:outline-none", "focus-visible:outline-none");
    expect(screen.getByTestId("add-project-start-task")).not.toHaveFocus();
  });

  it("add_project_tab_after_create_still_shows_the_ring", async () => {
    await landOnDone();
    // The first Tab reaches the buttons, which must not suppress the keyboard ring.
    // The Start button is an Astryx Button (its ring lives in Astryx's own styles, not in
    // Tailwind classes), so assert behaviour: no outline suppression on either button, the
    // quiet Done button keeps its Tailwind ring, and after a keyboard Tab the focused Start
    // button matches :focus-visible (jsdom's closest equivalent of "shows the ring").
    const start = screen.getByTestId("add-project-start-task");
    const done = screen.getByTestId("add-project-done-close");
    for (const el of [done, start]) {
      expect(el.className).not.toContain("focus:outline-none");
      expect(el.className).not.toContain("focus-visible:outline-none");
    }
    expect(done.className).toContain("focus-visible:ring-3");
    fireEvent.keyDown(screen.getByTestId("add-project-dialog"), { key: "Tab" });
    act(() => start.focus());
    expect(start.matches(":focus-visible")).toBe(true);
    expect(start).toHaveFocus();
  });

  it("add_project_path_placeholder_is_a_folder", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("placeholder");
    renderDialog();
    await flush();
    // A folder does not need to be a git repo, so the Path placeholder must not say "repo".
    expect(screen.getByPlaceholderText("/path/to/folder")).toBeInTheDocument();
    expect(screen.queryByPlaceholderText("/path/to/repo")).toBeNull();
  });

  it("add_project_tilde_is_expanded", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("tilde");
    const { client, onProjectReady } = renderDialog();
    await flush();

    await typeAndBlur("~/code/x");
    // `~` is expanded with the daemon user's home, from fs.listDir with no path (C1 D3).
    const home = client.nth("fs.listDir", 0);
    expect(home.params).toEqual({});
    await act(async () => {
      home.resolve({ path: "/home/u", parent: "/home", entries: [] });
    });
    await flush();
    // The check then judges the EXPANDED path, from its parent's listing.
    const parent = client.nth("fs.listDir", 1);
    expect(parent.params).toEqual({ path: "/home/u/code" });
    await act(async () => {
      parent.resolve({
        path: "/home/u/code",
        parent: "/home/u",
        entries: [{ name: "x", path: "/home/u/code/x", isGitRepo: true }],
      });
    });
    await flush();

    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    const create = await waitFor(() => client.nth("workspace.create", 0));
    expect(create.params).toEqual({ path: "/home/u/code/x", clientId: expect.any(String) });
    const created = workspaceFixture("/home/u/code/x", "x");
    await act(async () => {
      create.resolve(created);
    });
    await flush();
    expect(onProjectReady).toHaveBeenCalledWith(created, "created");
  });

  it("add_project_recents_list_and_remove", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("recents");
    const gone = workspaceFixture("/w/gone", "Gone");
    const { view, client } = renderDialog(vi.fn(), vi.fn(), [gone]);
    await flush();

    // A current workspace is merged into recents on open but not listed (it is in the sidebar already).
    expect(screen.queryByTestId("add-project-recents")).toBeNull();

    // The project is later removed from the daemon: re-rendering with the new list, the recent stays (D4, AC4).
    view.rerender(
      <AddProjectDialog
        client={client as unknown as WsClient}
        open
        onOpenChange={vi.fn()}
        workspaces={[]}
        onProjectReady={vi.fn()}
        onStartTask={vi.fn()}
      />,
    );
    await flush();
    const row = screen.getByTestId("add-project-recent-0");
    expect(screen.getByTestId("add-project-recents")).toHaveTextContent("Recent");
    expect(row).toHaveTextContent("Gone");
    expect(row).toHaveTextContent("/w/gone");

    // Clicking a row fills the path (and checks it: the parent listing it asks for is a read).
    await act(async () => {
      fireEvent.click(row);
    });
    await flush();
    expect(screen.getByTestId("add-project-path-input")).toHaveValue("/w/gone");

    // The x removes the entry from recents alone, sending no RPC of any kind.
    const x = screen.getByTestId("add-project-recent-remove-0");
    expect(x).toHaveAccessibleName("Remove /w/gone from recents");
    const callsBefore = client.calls.length;
    await act(async () => {
      fireEvent.click(x);
    });
    await flush();
    expect(screen.queryByTestId("add-project-recents")).toBeNull();
    expect(client.calls).toHaveLength(callsBefore);
  });

  it("add_project_created_project_is_recorded_in_recents", async () => {
    platformState.desktop = true;
    const host = ownHost("created");
    platformState.current = host;
    const { view, client, onProjectReady } = renderDialog();
    await flush();

    await typeAndBlur("/w/new");
    const parent = client.nth("fs.listDir", 0);
    await act(async () => {
      parent.resolve({
        path: "/w",
        parent: "/",
        entries: [{ name: "new", path: "/w/new", isGitRepo: true }],
      });
    });
    await flush();

    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    const create = await waitFor(() => client.nth("workspace.create", 0));
    expect(create.params).toEqual({ path: "/w/new", clientId: expect.any(String) });
    const created: Workspace = { ...workspaceFixture("/w/new", "New"), ID: 9 };
    await act(async () => {
      create.resolve(created);
    });
    await flush();
    expect(onProjectReady).toHaveBeenCalledWith(created, "created");
    // The create landed on the done state (D6), so the recent row only shows
    // on the next open: closing resets the form, reopening lists it.
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("New is ready.");
    const reopen = (open: boolean) => (
      <AddProjectDialog
        client={client as unknown as WsClient}
        open={open}
        onOpenChange={vi.fn()}
        workspaces={[]}
        onProjectReady={vi.fn()}
        onStartTask={vi.fn()}
      />
    );
    view.rerender(reopen(false));
    await flush();
    view.rerender(reopen(true));
    await flush();

    // The project created here is recorded as a recent, persisted for this host (D4).
    expect(screen.getByTestId("add-project-recent-0")).toHaveTextContent("New");
    expect(screen.getByTestId("add-project-recent-0")).toHaveTextContent("/w/new");
    expect(window.localStorage.getItem(`smind:project-recents:${host.id}`)).toContain("/w/new");
  });
});

describe("Add project new project", () => {
  beforeEach(resetPlatform);

  /** Clicks the New project card, the way a person picks the method. */
  async function switchToNew(): Promise<void> {
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-method-new"));
    });
    await flush();
  }

  it("add_project_new_folder_card_is_live_and_switches_step", async () => {
    const { client } = renderDialog();
    await flush();
    // Something typed in the open step first: switching methods must not lose it.
    fireEvent.change(screen.getByTestId("add-project-path-input"), { target: { value: "/w/keep" } });
    await flush();

    const fresh = screen.getByTestId("add-project-method-new");
    expect(fresh.tagName).toBe("BUTTON");
    expect(fresh).toHaveAttribute("aria-pressed", "false");
    await act(async () => {
      fireEvent.click(fresh);
    });
    await flush();

    // The selection moved and the details step with it: the new folder fields
    // are in, the open path field and its recents are out, and the submit is
    // the new method's own action.
    expect(screen.getByTestId("add-project-method-new")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("add-project-method-open")).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByTestId("add-project-new-parent-input")).toBeInTheDocument();
    expect(screen.getByTestId("add-project-new-name-input")).toBeInTheDocument();
    expect(screen.queryByTestId("add-project-path-input")).toBeNull();
    expect(screen.queryByTestId("add-project-recents")).toBeNull();
    expect(screen.getByTestId("add-project-submit")).toHaveTextContent("Create project");

    // Switching back reopens the open step with what was typed there kept.
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-method-open"));
    });
    await flush();
    expect(screen.getByTestId("add-project-path-input")).toHaveValue("/w/keep");
    expect(screen.queryByTestId("add-project-new-parent-input")).toBeNull();
    expect(screen.getByTestId("add-project-submit")).toHaveTextContent("Add project");
    expect(client.calls.filter((c) => c.method === "workspace.create")).toHaveLength(0);
  });

  it("add_project_new_folder_git_toggle_default_and_copy", async () => {
    renderDialog();
    await flush();
    await switchToNew();

    const toggle = screen.getByTestId("add-project-new-git-toggle");
    // On by default (ADR-0063 choice 7) and never locked.
    expect(toggle).toHaveAttribute("aria-checked", "true");
    expect(toggle).toBeEnabled();
    expect(toggle).toHaveAccessibleName(/Track changes with git/);
    // The helper text says what unchecking means: a plain folder, tasks in place.
    expect(screen.getByTestId("add-project-new-git-hint")).toHaveTextContent(/plain folder/i);
    // Neutral copy: the dialog never says the folder must be a git repository.
    const dialog = screen.getByTestId("add-project-dialog");
    expect(dialog.textContent).not.toMatch(/must be/i);
    expect(dialog.textContent).not.toMatch(/git repositor/i);
  });

  it("add_project_new_folder_submits_with_git_true_and_false", async () => {
    const host = ownHost("new-git");
    platformState.desktop = true;
    platformState.current = host;
    const { view, client, onProjectReady } = renderDialog();
    await flush();
    await switchToNew();

    // `~` expands with the daemon's home, exactly as the open flow does; the create never sees the `~`.
    fireEvent.change(screen.getByTestId("add-project-new-parent-input"), { target: { value: "~/code" } });
    fireEvent.change(screen.getByTestId("add-project-new-name-input"), { target: { value: "fresh" } });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    expect(screen.getByTestId("add-project-submit")).toHaveTextContent("Creating…");
    expect(screen.getByTestId("add-project-submit")).toBeDisabled();
    const home = await waitFor(() => client.nth("fs.listDir", 0));
    expect(home.params).toEqual({});
    await act(async () => {
      home.resolve({ path: "/home/u", parent: "/home", entries: [] });
    });
    const create = await waitFor(() => client.nth("workspace.create", 0));
    // A newFolder, never a path; git is the checkbox's own value.
    expect(create.params).toEqual({ newFolder: { parent: "/home/u/code", name: "fresh", git: true }, clientId: expect.any(String) });
    await act(async () => {
      create.resolve(workspaceFixture("/home/u/code/fresh", "Fresh"));
    });
    await flush();
    expect(onProjectReady).toHaveBeenCalledWith(
      expect.objectContaining({ Path: "/home/u/code/fresh" }),
      "created",
    );
    expect(window.localStorage.getItem(`smind:project-recents:${host.id}`)).toContain("/home/u/code/fresh");
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Fresh is ready.");
    view.unmount();

    // A second dialog: git unchecked and a title given -- both travel in the same create.
    const second = renderDialog();
    await flush();
    await switchToNew();
    fireEvent.change(screen.getByTestId("add-project-new-parent-input"), { target: { value: "/w" } });
    fireEvent.change(screen.getByTestId("add-project-new-name-input"), { target: { value: "plain" } });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-new-title-toggle"));
    });
    fireEvent.change(screen.getByTestId("add-project-new-title-input"), { target: { value: "Plain notes" } });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-new-git-toggle"));
    });
    expect(screen.getByTestId("add-project-new-git-toggle")).toHaveAttribute("aria-checked", "false");
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    const plain = await waitFor(() => second.client.nth("workspace.create", 0));
    expect(plain.params).toEqual({ newFolder: { parent: "/w", name: "plain", git: false }, title: "Plain notes", clientId: expect.any(String) });
    await act(async () => {
      plain.resolve(workspaceFixture("/w/plain", "Plain"));
    });
    await flush();
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Plain is ready.");
  });

  it("add_project_new_folder_validates_name_and_parent_inline", async () => {
    const { client } = renderDialog();
    await flush();
    await switchToNew();

    // Submitting the empty form says what is missing under each field, and nothing is sent.
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    await flush();
    expect(screen.getByTestId("add-project-new-parent-error")).toHaveTextContent("Choose where to create it.");
    expect(screen.getByTestId("add-project-new-name-error")).toHaveTextContent("Folder name is required.");
    expect(client.calls.filter((c) => c.method === "workspace.create")).toHaveLength(0);

    // A relative parent is refused client-side, before any call.
    fireEvent.change(screen.getByTestId("add-project-new-parent-input"), { target: { value: "code/x" } });
    await flush();
    expect(screen.getByTestId("add-project-new-parent-error")).toHaveTextContent("Use an absolute path, or start with ~.");
    expect(client.calls.filter((c) => c.method === "fs.listDir")).toHaveLength(0);
    expect(client.calls.filter((c) => c.method === "workspace.create")).toHaveLength(0);

    // A name must be one path segment: separators, "."/".." and padded spaces are all refused,
    // with the typed name kept (never silently trimmed).
    for (const name of ["a/b", "a\\b", ".", "..", " fresh", "fresh "]) {
      fireEvent.change(screen.getByTestId("add-project-new-name-input"), { target: { value: name } });
      await flush();
      expect(screen.getByTestId("add-project-new-name-error")).toBeInTheDocument();
      expect(screen.getByTestId("add-project-new-name-input")).toHaveValue(name);
    }
    expect(screen.getByTestId("add-project-new-name-error")).toHaveTextContent(
      "The name cannot start or end with a space.",
    );
    expect(client.calls.filter((c) => c.method === "workspace.create")).toHaveLength(0);

    // Fixing both clears the errors.
    fireEvent.change(screen.getByTestId("add-project-new-parent-input"), { target: { value: "/w" } });
    fireEvent.change(screen.getByTestId("add-project-new-name-input"), { target: { value: "fresh" } });
    await flush();
    expect(screen.queryByTestId("add-project-new-parent-error")).toBeNull();
    expect(screen.queryByTestId("add-project-new-name-error")).toBeNull();
  });

  it("add_project_new_folder_daemon_error_stays_open_inline", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("new-error");
    const { client, onProjectReady } = renderDialog();
    await flush();
    await switchToNew();

    fireEvent.change(screen.getByTestId("add-project-new-parent-input"), { target: { value: "/w" } });
    fireEvent.change(screen.getByTestId("add-project-new-name-input"), { target: { value: "taken" } });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-new-title-toggle"));
    });
    fireEvent.change(screen.getByTestId("add-project-new-title-input"), { target: { value: "Taken notes" } });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    const create = await waitFor(() => client.nth("workspace.create", 0));
    await act(async () => {
      create.reject(new Error("workspace.create: workspace: /w/taken already exists"));
    });
    await flush();

    // One sentence, no method or package label, in the form's error row.
    expect(screen.getByTestId("add-project-error")).toHaveTextContent("/w/taken already exists.");
    expect(screen.getByTestId("add-project-error")).not.toHaveTextContent("workspace.create");
    // The dialog stays open with the parent, the name, the title and the git choice kept.
    expect(screen.getByTestId("add-project-dialog")).toBeInTheDocument();
    expect(screen.getByTestId("add-project-new-parent-input")).toHaveValue("/w");
    expect(screen.getByTestId("add-project-new-name-input")).toHaveValue("taken");
    expect(screen.getByTestId("add-project-new-title-input")).toHaveValue("Taken notes");
    expect(screen.getByTestId("add-project-new-git-toggle")).toHaveAttribute("aria-checked", "true");
    expect(onProjectReady).not.toHaveBeenCalled();

    // Switching the method clears the stale error; the typed values survive the round trip.
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-method-open"));
    });
    await flush();
    expect(screen.queryByTestId("add-project-error")).toBeNull();
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-method-new"));
    });
    await flush();
    expect(screen.getByTestId("add-project-new-parent-input")).toHaveValue("/w");
    expect(screen.getByTestId("add-project-new-name-input")).toHaveValue("taken");
    // The disclosure collapsed with the step swap; the title itself is kept.
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-new-title-toggle"));
    });
    expect(screen.getByTestId("add-project-new-title-input")).toHaveValue("Taken notes");

    // Fixed and retried: the second attempt lands on the done state.
    fireEvent.change(screen.getByTestId("add-project-new-name-input"), { target: { value: "fresh" } });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    const retry = await waitFor(() => client.nth("workspace.create", 1));
    expect(retry.params).toEqual({ newFolder: { parent: "/w", name: "fresh", git: true }, title: "Taken notes", clientId: expect.any(String) });
    await act(async () => {
      retry.resolve(workspaceFixture("/w/fresh", "Fresh"));
    });
    await flush();
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Fresh is ready.");
  });

  it("add_project_new_folder_parent_browse_sets_parent", async () => {
    const { client } = renderDialog();
    await flush();
    await switchToNew();

    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-new-parent-browse"));
    });
    await flush();
    // The chooser opens at the daemon's home (fs.listDir with no path), exactly as the open step's does.
    const first = await waitFor(() => client.nth("fs.listDir", 0));
    expect(first.params).toBeUndefined();
    await act(async () => {
      first.resolve({
        path: "/home/u/projects",
        parent: "/home/u",
        entries: [{ name: "nested", path: "/home/u/projects/nested", isGitRepo: false }],
      });
    });
    await flush();

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Use this folder" }));
    });
    await flush();
    // The chosen folder becomes the parent; nothing was created.
    expect(screen.getByTestId("add-project-new-parent-input")).toHaveValue("/home/u/projects");
    expect(client.calls.filter((c) => c.method === "workspace.create")).toHaveLength(0);
  });
});

describe("Add project clone from Git", () => {
  beforeEach(resetPlatform);

  /** Clicks the Clone from Git card, the way a person picks the method. */
  async function switchToClone(): Promise<void> {
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-method-clone"));
    });
    await flush();
  }

  /**
   * Fills the clone form (the URL also derives the folder name) and submits,
   * then answers the flow's own events.subscribe -- index 1, after the app
   * shell's -- so the start call goes out. Returns it, unresolved: the
   * operation id, the events and the terminal state are the test's to drive.
   */
  async function startClone(
    client: FakeWsClient,
    { url = "https://github.com/acme/widget.git", parent = "/w" } = {},
  ) {
    fireEvent.change(screen.getByTestId("add-project-clone-url-input"), { target: { value: url } });
    fireEvent.change(screen.getByTestId("add-project-clone-parent-input"), { target: { value: parent } });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    // One events.subscribe per start (the shell's is the only earlier one), then one workspace.clone.
    const prior = client.calls.filter((c) => c.method === "workspace.clone").length;
    const subscribe = await waitFor(() => client.nth("events.subscribe", 1 + prior));
    await act(async () => {
      subscribe.resolve({ topics: [] });
    });
    return waitFor(() => client.nth("workspace.clone", prior));
  }

  it("add_project_clone_pick_github_repo_and_clone", async () => {
    const { client, view, onProjectReady } = renderDialog();
    await flush();
    await switchToClone();
    expect(client.calls.filter((c) => c.method === "forge.repos")).toHaveLength(0);
    const repo = {
      fullName: "acme/widget", description: "A useful widget", private: true, defaultBranch: "main",
      cloneUrl: "https://github.com/acme/widget.git", sshUrl: "git@github.com:acme/widget.git", updatedAt: "2026-01-02T03:04:05Z",
    };
    fireEvent.click(screen.getByTestId("add-project-clone-github-toggle"));
    await act(async () => client.nth("forge.repos").resolve({ forge: "github", items: [repo], hasMore: false }));
    expect(screen.getByRole("radio", { name: "HTTPS" })).toHaveAttribute("aria-checked", "true");
    fireEvent.click(screen.getByTestId("github-repo-item"));
    expect(screen.getByTestId("add-project-clone-url-input")).toHaveValue(repo.cloneUrl);
    expect(screen.getByTestId("add-project-clone-name-input")).toHaveValue("widget");
    expect(screen.queryByTestId("github-repo-list")).toBeNull();
    fireEvent.click(screen.getByTestId("add-project-clone-github-toggle"));
    fireEvent.click(screen.getByRole("radio", { name: "SSH" }));
    fireEvent.click(screen.getByTestId("github-repo-item"));
    expect(screen.getByTestId("add-project-clone-url-input")).toHaveValue(repo.sshUrl);
    expect(screen.getByTestId("add-project-clone-name-input")).toHaveValue("widget");
    fireEvent.change(screen.getByTestId("add-project-clone-parent-input"), { target: { value: "/w" } });
    fireEvent.click(screen.getByTestId("add-project-submit"));
    const subscribe = await waitFor(() => client.nth("events.subscribe", 1));
    await act(async () => subscribe.resolve({ topics: [] }));
    const start = await waitFor(() => client.nth("workspace.clone"));
    expect(start.params).toEqual({ url: repo.sshUrl, parent: "/w", name: "widget" });
    const made = workspaceFixture("/w/widget", "Widget");
    await act(async () => {
      start.resolve({ id: "op-picker" });
      client.pushNotification("workspace.clone.done", { id: "op-picker", workspace: made });
    });
    await flush();
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Widget is ready.");
    expect(onProjectReady).toHaveBeenCalledWith(made, "created");
    view.unmount();

    // A host without GitHub sign-in still accepts a manually entered URL.
    const manual = renderDialog();
    await flush();
    await switchToClone();
    fireEvent.click(screen.getByTestId("add-project-clone-github-toggle"));
    await act(async () => manual.client.nth("forge.repos").reject({ code: "forge_unauthenticated", message: "GitHub isn't signed in on the daemon host." }));
    expect(screen.getByTestId("github-repo-settings-link")).toBeInTheDocument();
    fireEvent.change(screen.getByTestId("add-project-clone-url-input"), { target: { value: "https://github.com/acme/manual.git" } });
    expect(screen.getByTestId("add-project-clone-url-input")).toHaveValue("https://github.com/acme/manual.git");
    expect(screen.getByTestId("add-project-clone-name-input")).toHaveValue("manual");
    const startManual = await startClone(manual.client, { url: "https://github.com/acme/manual.git" });
    expect(startManual.params).toEqual({ url: "https://github.com/acme/manual.git", parent: "/w", name: "manual" });
  });

  it("add_project_clone_picker_preserves_edited_name_and_ssh_fallback", async () => {
    const { client, onOpenChange } = renderDialog();
    await flush();
    await switchToClone();
    fireEvent.change(screen.getByTestId("add-project-clone-name-input"), { target: { value: "my-folder" } });
    fireEvent.click(screen.getByTestId("add-project-clone-github-toggle"));
    await act(async () => client.nth("forge.repos").resolve({ forge: "github", items: [{
      fullName: "acme/widget", description: "", private: false, defaultBranch: "main",
      cloneUrl: "https://github.com/acme/widget.git", sshUrl: "", updatedAt: "2026-01-02T03:04:05Z",
    }], hasMore: false }));
    fireEvent.keyDown(screen.getByTestId("github-repo-search"), { key: "Escape" });
    expect(onOpenChange).not.toHaveBeenCalled();
    expect(screen.queryByTestId("github-repo-list")).toBeNull();
    fireEvent.click(screen.getByTestId("add-project-clone-github-toggle"));
    // Escape while focused on another picker control (protocol radio) also closes only the picker.
    fireEvent.keyDown(screen.getByRole("radio", { name: "SSH" }), { key: "Escape" });
    expect(onOpenChange).not.toHaveBeenCalled();
    expect(screen.queryByTestId("github-repo-list")).toBeNull();
    fireEvent.click(screen.getByTestId("add-project-clone-github-toggle"));
    fireEvent.click(screen.getByRole("radio", { name: "SSH" }));
    fireEvent.keyDown(screen.getByTestId("github-repo-search"), { key: "Enter" });
    expect(screen.getByTestId("add-project-clone-url-input")).toHaveValue("https://github.com/acme/widget.git");
    expect(screen.getByTestId("add-project-clone-name-input")).toHaveValue("my-folder");
    expect(client.calls.filter((c) => c.method === "workspace.clone")).toHaveLength(0);
  });

  it("add_project_clone_form_and_defaults", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("clone-form");
    const { client } = renderDialog();
    await flush();

    // The Clone from Git card is live (C3) and switches the step: the clone
    // fields are in, the open path field and the new folder's git checkbox
    // are out -- a clone is a git repository by definition.
    const clone = screen.getByTestId("add-project-method-clone");
    expect(clone.tagName).toBe("BUTTON");
    expect(clone).toHaveAttribute("aria-pressed", "false");
    await switchToClone();
    expect(clone).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("add-project-method-open")).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByTestId("add-project-clone-url-input")).toBeInTheDocument();
    expect(screen.queryByTestId("add-project-path-input")).toBeNull();
    expect(screen.queryByTestId("add-project-new-git-toggle")).toBeNull();
    expect(screen.getByTestId("add-project-submit")).toHaveTextContent("Clone project");

    // The defaults: nothing typed, nothing remembered (the destination is asked for every clone), the title collapsed.
    expect(screen.getByTestId("add-project-clone-url-input")).toHaveValue("");
    expect(screen.getByTestId("add-project-clone-parent-input")).toHaveValue("");
    expect(screen.getByTestId("add-project-clone-name-input")).toHaveValue("");
    expect(screen.queryByTestId("add-project-clone-title-input")).toBeNull();

    // An owner/repo shorthand is accepted, with the https URL it stands for as its hint.
    fireEvent.change(screen.getByTestId("add-project-clone-url-input"), { target: { value: "acme/widget" } });
    await flush();
    expect(screen.getByTestId("add-project-clone-url-hint")).toHaveTextContent("https://github.com/acme/widget.git");
    // The folder name derives from the URL, from whatever shape names a repository...
    expect(screen.getByTestId("add-project-clone-name-input")).toHaveValue("widget");
    fireEvent.change(screen.getByTestId("add-project-clone-url-input"), { target: { value: "https://gitlab.com/acme/widget-tool.git" } });
    await flush();
    expect(screen.queryByTestId("add-project-clone-url-hint")).toBeNull();
    expect(screen.getByTestId("add-project-clone-name-input")).toHaveValue("widget-tool");
    // ...until it is edited by hand; after that it is the person's.
    fireEvent.change(screen.getByTestId("add-project-clone-name-input"), { target: { value: "custom" } });
    fireEvent.change(screen.getByTestId("add-project-clone-url-input"), { target: { value: "git@github.com:acme/other.git" } });
    await flush();
    expect(screen.getByTestId("add-project-clone-name-input")).toHaveValue("custom");

    // Submitting with a field missing says so under its own field, and nothing is sent.
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    await flush();
    expect(screen.getByTestId("add-project-clone-parent-error")).toHaveTextContent("Choose where to create it.");
    fireEvent.change(screen.getByTestId("add-project-clone-parent-input"), { target: { value: "/w" } });
    fireEvent.change(screen.getByTestId("add-project-clone-name-input"), { target: { value: "" } });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    await flush();
    expect(screen.getByTestId("add-project-clone-name-error")).toHaveTextContent("Folder name is required.");
    fireEvent.change(screen.getByTestId("add-project-clone-url-input"), { target: { value: "" } });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    await flush();
    expect(screen.getByTestId("add-project-clone-url-error")).toHaveTextContent("Repository URL is required.");
    expect(client.calls.filter((c) => c.method === "workspace.clone")).toHaveLength(0);
    // The form's error row stays the daemon's: no client-side sentence landed there.
    expect(screen.queryByTestId("add-project-error")).toBeNull();
  });

  it("add_project_clone_submit_progress_done", async () => {
    platformState.desktop = true;
    const host = ownHost("clone-done");
    platformState.current = host;
    const { view, client, onProjectReady } = renderDialog();
    await flush();
    await switchToClone();

    const start = await startClone(client);
    // The start carries exactly the wire contract's params: url, parent, name -- the title only when one is given.
    expect(start.params).toEqual({ url: "https://github.com/acme/widget.git", parent: "/w", name: "widget" });

    // An event published before the start response names the operation is
    // buffered, not lost: the progress shows once the id is known.
    await act(async () => {
      client.pushNotification("workspace.clone.progress", {
        id: "op-1",
        output: "remote: Enumerating objects: 12, done.\n",
      });
      start.resolve({ id: "op-1" });
    });
    await flush();
    expect(screen.getByTestId("add-project-clone-progress")).toHaveTextContent("Cloning widget…");
    expect(screen.getByTestId("add-project-clone-progress-output")).toHaveTextContent("remote: Enumerating objects: 12, done.");
    // The pending state owns the footer: Cloning… disabled, and no method switch or competing submit.
    expect(screen.getByTestId("add-project-submit")).toHaveTextContent("Cloning…");
    expect(screen.getByTestId("add-project-submit")).toBeDisabled();
    expect(screen.getByTestId("add-project-method-open")).toBeDisabled();
    expect(screen.getByTestId("add-project-method-new")).toBeDisabled();
    expect(screen.getByTestId("add-project-method-clone")).toBeDisabled();

    // Live progress lands as it arrives; git's carriage-return output reads as its newest line.
    await act(async () => {
      client.pushNotification("workspace.clone.progress", { id: "op-1", output: "Receiving objects:  45% (10/22)\r\n" });
    });
    expect(screen.getByTestId("add-project-clone-progress-output")).toHaveTextContent("Receiving objects: 45%");

    // Events for any other id are not this clone's: ignored.
    await act(async () => {
      client.pushNotification("workspace.clone.progress", { id: "op-stale", output: "noise" });
      client.pushNotification("workspace.clone.done", { id: "op-stale", workspace: workspaceFixture("/w/other", "Other") });
    });
    expect(screen.getByTestId("add-project-clone-progress-output")).toHaveTextContent("Receiving objects: 45%");
    expect(onProjectReady).not.toHaveBeenCalled();

    const made = { ...workspaceFixture("/w/widget", "Widget"), ID: 9 };
    await act(async () => {
      client.pushNotification("workspace.clone.done", { id: "op-1", workspace: made });
    });
    await flush();
    // Done exactly like C2: the sidebar is told, the done state names the
    // project, and the recent is recorded only now -- from the done event's
    // workspace, never from the start's id.
    expect(onProjectReady).toHaveBeenCalledTimes(1);
    expect(onProjectReady).toHaveBeenCalledWith(made, "created");
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Widget is ready.");
    expect(window.localStorage.getItem(`smind:project-recents:${host.id}`)).toContain("/w/widget");
    expect(screen.queryByTestId("add-project-clone-progress")).toBeNull();

    // The flow is detached at its end: a late event changes nothing and throws nothing.
    await act(async () => {
      client.pushNotification("workspace.clone.progress", { id: "op-1", output: "late" });
      client.pushNotification("workspace.clone.failed", { id: "op-1", error: "late" });
    });
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Widget is ready.");
    view.unmount();
  });

  it("add_project_clone_cancel_and_error", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("clone-cancel");
    const { client, onProjectReady } = renderDialog();
    await flush();
    await switchToClone();

    const start = await startClone(client);
    await act(async () => {
      start.resolve({ id: "op-7" });
      client.pushNotification("workspace.clone.progress", { id: "op-7", output: "remote: Counting objects: 5\n" });
    });
    await flush();
    expect(screen.getByTestId("add-project-clone-progress")).toBeInTheDocument();

    // Cancel while cloning: the RPC names this operation, the form comes back
    // with everything typed, and nothing reads as an error.
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-cancel"));
    });
    const cancel = await waitFor(() => client.nth("workspace.clone.cancel", 0));
    expect(cancel.params).toEqual({ id: "op-7" });
    await act(async () => {
      cancel.resolve({ cancelled: true });
      client.pushNotification("workspace.clone.failed", { id: "op-7", error: "Clone cancelled.", cancelled: true });
    });
    await flush();
    expect(screen.queryByTestId("add-project-clone-progress")).toBeNull();
    expect(screen.getByTestId("add-project-clone-url-input")).toHaveValue("https://github.com/acme/widget.git");
    expect(screen.getByTestId("add-project-clone-parent-input")).toHaveValue("/w");
    expect(screen.getByTestId("add-project-clone-name-input")).toHaveValue("widget");
    expect(screen.queryByTestId("add-project-error")).toBeNull();
    expect(screen.getByTestId("add-project-submit")).toHaveTextContent("Clone project");
    expect(screen.getByTestId("add-project-submit")).toBeEnabled();
    expect(onProjectReady).not.toHaveBeenCalled();

    // A duplicate late failed(cancelled) event is stale and ignored.
    await act(async () => {
      client.pushNotification("workspace.clone.failed", { id: "op-7", error: "cancelled", cancelled: true });
    });
    expect(screen.queryByTestId("add-project-error")).toBeNull();

    // Retrying submits a fresh clone (a new operation id): the cancel did not wedge the form.
    const second = await startClone(client);
    await act(async () => {
      second.resolve({ id: "op-8" });
    });
    await flush();
    // A failure is one sentence in the form's error row, no method or package
    // label; the typed fields stay for fixing and retrying.
    await act(async () => {
      client.pushNotification("workspace.clone.failed", {
        id: "op-8",
        error: "workspace.clone: workspace: /w/widget already exists",
      });
    });
    await flush();
    expect(screen.getByTestId("add-project-error")).toHaveTextContent("/w/widget already exists.");
    expect(screen.getByTestId("add-project-error")).not.toHaveTextContent("workspace.clone");
    expect(screen.getByTestId("add-project-clone-url-input")).toHaveValue("https://github.com/acme/widget.git");
    expect(screen.getByTestId("add-project-clone-parent-input")).toHaveValue("/w");
    expect(screen.getByTestId("add-project-clone-name-input")).toHaveValue("widget");
    expect(onProjectReady).not.toHaveBeenCalled();

    // A git authentication failure points at the sign-in that fixes it, on
    // the host that runs git -- never a token field in this dialog.
    const third = await startClone(client);
    await act(async () => {
      third.resolve({ id: "op-9" });
    });
    await flush();
    await act(async () => {
      client.pushNotification("workspace.clone.failed", {
        id: "op-9",
        error: "git: fatal: could not read Username for 'https://github.com': terminal prompts disabled",
      });
    });
    await flush();
    expect(screen.getByTestId("add-project-error")).toHaveTextContent(
      "Couldn't sign in to github.com. Sign in with git or gh on this Mac, then try again.",
    );
    // No credential field of any kind joined the form.
    expect(screen.getByTestId("add-project-dialog").querySelectorAll("input")).toHaveLength(3);
    expect(screen.queryByPlaceholderText(/token|password/i)).toBeNull();

    // The daemon's own redacted wording ("... on the daemon host") is rewritten
    // with the host's name: the sign-in guidance always says where to run it.
    const fourth = await startClone(client);
    await act(async () => {
      fourth.resolve({ id: "op-10" });
    });
    await flush();
    await act(async () => {
      client.pushNotification("workspace.clone.failed", {
        id: "op-10",
        error: "workspace.clone: Clone failed. Check the repository URL and sign in with git or gh on the daemon host.",
      });
    });
    await flush();
    expect(screen.getByTestId("add-project-error")).toHaveTextContent(
      "Clone failed. Check the repository URL and sign in with git or gh on this Mac.",
    );
    expect(screen.getByTestId("add-project-error")).not.toHaveTextContent("daemon host");
  });

  it("add_project_clone_parent_picker", async () => {
    const { client } = renderDialog();
    await flush();
    await switchToClone();

    // The chooser opens at the daemon's home, exactly as the other steps' does; its choice becomes the parent.
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-clone-parent-browse"));
    });
    await flush();
    const first = await waitFor(() => client.nth("fs.listDir", 0));
    expect(first.params).toBeUndefined();
    await act(async () => {
      first.resolve({
        path: "/home/u/projects",
        parent: "/home/u",
        entries: [{ name: "nested", path: "/home/u/projects/nested", isGitRepo: false }],
      });
    });
    await flush();
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Use this folder" }));
    });
    await flush();
    expect(screen.getByTestId("add-project-clone-parent-input")).toHaveValue("/home/u/projects");
    expect(client.calls.filter((c) => c.method === "workspace.clone")).toHaveLength(0);

    // A typed `~` parent is expanded with the daemon's home before the clone starts.
    fireEvent.change(screen.getByTestId("add-project-clone-url-input"), { target: { value: "https://github.com/acme/widget.git" } });
    fireEvent.change(screen.getByTestId("add-project-clone-parent-input"), { target: { value: "~/code" } });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    expect(screen.getByTestId("add-project-submit")).toHaveTextContent("Cloning…");
    const home = await waitFor(() => client.nth("fs.listDir", 1));
    expect(home.params).toEqual({});
    await act(async () => {
      home.resolve({ path: "/home/u", parent: "/home", entries: [] });
    });
    const subscribe = await waitFor(() => client.nth("events.subscribe", 1));
    await act(async () => {
      subscribe.resolve({ topics: [] });
    });
    const start = await waitFor(() => client.nth("workspace.clone", 0));
    // The clone never sees the `~`: the expanded, normalised parent does.
    expect(start.params).toEqual({ url: "https://github.com/acme/widget.git", parent: "/home/u/code", name: "widget" });
  });

  it("add_project_clone_resets_destination", async () => {
    platformState.desktop = true;
    const host = ownHost("clone-reset");
    platformState.current = host;
    const { view, client } = renderDialog();
    await flush();
    await switchToClone();

    fireEvent.change(screen.getByTestId("add-project-clone-url-input"), { target: { value: "acme/widget" } });
    fireEvent.change(screen.getByTestId("add-project-clone-parent-input"), { target: { value: "/w/deep" } });
    await flush();
    expect(screen.getByTestId("add-project-clone-name-input")).toHaveValue("widget");

    // Closing and reopening asks the destination again: nothing typed survives, and nothing was remembered anywhere.
    const reopen = (open: boolean) => (
      <AddProjectDialog
        client={client as unknown as WsClient}
        open={open}
        onOpenChange={vi.fn()}
        workspaces={[]}
        onProjectReady={vi.fn()}
        onStartTask={vi.fn()}
      />
    );
    view.rerender(reopen(false));
    await flush();
    view.rerender(reopen(true));
    await flush();
    // Open a folder is the preselection again; the clone step starts empty.
    expect(screen.getByTestId("add-project-method-open")).toHaveAttribute("aria-pressed", "true");
    expect(screen.queryByTestId("add-project-clone-url-input")).toBeNull();
    await switchToClone();
    expect(screen.getByTestId("add-project-clone-url-input")).toHaveValue("");
    expect(screen.getByTestId("add-project-clone-parent-input")).toHaveValue("");
    expect(screen.getByTestId("add-project-clone-name-input")).toHaveValue("");
    expect(screen.queryByTestId("add-project-clone-url-hint")).toBeNull();
    // No clone completed, so no recent and no remembered destination.
    expect(window.localStorage.getItem(`smind:project-recents:${host.id}`) ?? "").not.toContain("/w/deep");
    expect(client.calls.filter((c) => c.method === "workspace.clone")).toHaveLength(0);
  });

  it("add_project_clone_cancel_failure_stays_retryable", async () => {
    const { client } = renderDialog();
    await flush();
    await switchToClone();
    const start = await startClone(client);
    await act(async () => {
      start.resolve({ id: "op-5" });
    });
    await flush();

    // A cancel call that itself fails leaves the clone running and the Cancel
    // button live: the person can retry the stop.
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-cancel"));
    });
    const first = await waitFor(() => client.nth("workspace.clone.cancel", 0));
    await act(async () => {
      first.reject(new Error("workspace.clone.cancel: connection is closing"));
    });
    await flush();
    expect(screen.getByTestId("add-project-clone-progress")).toBeInTheDocument();
    expect(screen.getByTestId("add-project-submit")).toHaveTextContent("Cloning…");

    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-cancel"));
    });
    const second = await waitFor(() => client.nth("workspace.clone.cancel", 1));
    await act(async () => {
      second.resolve({ cancelled: true });
      client.pushNotification("workspace.clone.failed", { id: "op-5", error: "Clone cancelled.", cancelled: true });
    });
    await flush();
    expect(screen.queryByTestId("add-project-clone-progress")).toBeNull();
    expect(screen.getByTestId("add-project-submit")).toHaveTextContent("Clone project");
  });

  it("add_project_clone_unmount_cancels_the_operation", async () => {
    const { view, client } = renderDialog();
    await flush();
    await switchToClone();
    const start = await startClone(client);
    await act(async () => {
      start.resolve({ id: "op-3" });
      client.pushNotification("workspace.clone.progress", { id: "op-3", output: "remote: Counting\n" });
    });
    await flush();
    expect(screen.getByTestId("add-project-clone-progress")).toBeInTheDocument();

    // Leaving the dialog mid-clone asks the daemon to stop it: no orphan
    // clone keeps running for a dialog nobody can see.
    view.unmount();
    const cancel = await waitFor(() => client.nth("workspace.clone.cancel", 0));
    expect(cancel.params).toEqual({ id: "op-3" });
    // Late events have no listener left to reach: nothing throws, nothing changes.
    await act(async () => {
      client.pushNotification("workspace.clone.done", { id: "op-3", workspace: workspaceFixture("/w/widget", "Widget") });
      client.pushNotification("workspace.clone.progress", { id: "op-3", output: "late" });
    });
  });

  it("add_project_clone_unmount_before_id_cancels_on_start", async () => {
    const { view, client } = renderDialog();
    await flush();
    await switchToClone();
    // Submitted, but the start's {id} has not answered yet: the dialog goes
    // away inside exactly that window.
    const start = await startClone(client);
    view.unmount();
    // The id arriving after the flow is gone still names an operation on the
    // daemon: it is stopped there, not left to run to completion unseen.
    await act(async () => {
      start.resolve({ id: "op-6" });
    });
    const cancel = await waitFor(() => client.nth("workspace.clone.cancel", 0));
    expect(cancel.params).toEqual({ id: "op-6" });
  });

  it("add_project_clone_connection_close_stops_the_wait", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("clone-close");
    const { client } = renderDialog();
    await flush();
    await switchToClone();
    const start = await startClone(client);
    await act(async () => {
      start.resolve({ id: "op-4" });
      client.pushNotification("workspace.clone.progress", { id: "op-4", output: "remote: Counting\n" });
    });
    await flush();

    // The connection dying ends the wait (the daemon cancels the clone when
    // the initiating connection goes): the form comes back with a sentence,
    // and no cancel call is sent into a dead socket.
    await act(async () => {
      client.close();
    });
    await flush();
    expect(screen.queryByTestId("add-project-clone-progress")).toBeNull();
    expect(screen.getByTestId("add-project-error")).toHaveTextContent("Lost the connection to this Mac");
    expect(screen.getByTestId("add-project-submit")).toHaveTextContent("Clone project");
    expect(screen.getByTestId("add-project-submit")).toBeEnabled();
    expect(client.calls.filter((c) => c.method === "workspace.clone.cancel")).toHaveLength(0);
  });

  it("add_project_clone_unmount_during_home_lookup_does_not_start", async () => {
    const { view, client } = renderDialog();
    await flush();
    await switchToClone();
    fireEvent.change(screen.getByTestId("add-project-clone-url-input"), { target: { value: "acme/widget" } });
    fireEvent.change(screen.getByTestId("add-project-clone-parent-input"), { target: { value: "~/code" } });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-submit"));
    });
    const home = await waitFor(() => client.nth("fs.listDir", 0));
    view.unmount();
    await act(async () => {
      home.resolve({ path: "/home/u", parent: "/home", entries: [] });
    });
    await flush();
    expect(client.calls.filter((c) => c.method === "workspace.clone")).toHaveLength(0);
  });

  it("add_project_clone_cancel_before_id_cancels_on_start", async () => {
    const { client } = renderDialog();
    await flush();
    await switchToClone();
    const start = await startClone(client);
    // Cancel clicked before {id} arrives queues cancellation until {id} lands.
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-cancel"));
    });
    await act(async () => {
      start.resolve({ id: "op-early-cancel" });
    });
    const cancel = await waitFor(() => client.nth("workspace.clone.cancel", 0));
    expect(cancel.params).toEqual({ id: "op-early-cancel" });
    await act(async () => {
      cancel.resolve({ cancelled: true });
      client.pushNotification("workspace.clone.failed", { id: "op-early-cancel", error: "Clone cancelled.", cancelled: true });
    });
    await flush();
    expect(screen.queryByTestId("add-project-clone-progress")).toBeNull();
    expect(screen.getByTestId("add-project-submit")).toBeEnabled();
  });

  it("add_project_clone_cancel_racing_done_keeps_done_workspace", async () => {
    const { client, onProjectReady } = renderDialog();
    await flush();
    await switchToClone();
    const start = await startClone(client);
    await act(async () => {
      start.resolve({ id: "op-race" });
    });
    await flush();
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-cancel"));
    });
    const cancel = await waitFor(() => client.nth("workspace.clone.cancel", 0));
    const made = { ...workspaceFixture("/w/widget", "Widget"), ID: 77 };
    await act(async () => {
      cancel.resolve({ cancelled: true });
      // Daemon already published before cancel took effect and emits done.
      client.pushNotification("workspace.clone.done", { id: "op-race", workspace: made });
    });
    await flush();
    expect(onProjectReady).toHaveBeenCalledWith(made, "created");
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Widget is ready.");
  });

  it("add_project_clone_cancelled_false_recovers_if_terminal_dropped", async () => {
    vi.useFakeTimers();
    try {
      const { client } = renderDialog();
      await flush();
      await switchToClone();
      fireEvent.change(screen.getByTestId("add-project-clone-url-input"), { target: { value: "https://github.com/acme/widget.git" } });
      fireEvent.change(screen.getByTestId("add-project-clone-parent-input"), { target: { value: "/w" } });
      await act(async () => {
        fireEvent.click(screen.getByTestId("add-project-submit"));
      });
      const sub = client.nth("events.subscribe", 1);
      await act(async () => {
        sub.resolve({ topics: [] });
      });
      const start = client.nth("workspace.clone", 0);
      await act(async () => {
        start.resolve({ id: "op-drop" });
      });
      await act(async () => {
        fireEvent.click(screen.getByTestId("add-project-cancel"));
      });
      const cancel = client.nth("workspace.clone.cancel", 0);
      await act(async () => {
        cancel.resolve({ cancelled: false });
      });
      // No terminal event arrives; fallback timer recovers cleanly instead of spinning forever.
      await act(async () => {
        vi.advanceTimersByTime(3000);
      });
      expect(screen.queryByTestId("add-project-clone-progress")).toBeNull();
      expect(screen.getByTestId("add-project-error")).toHaveTextContent(/result was lost/i);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe("Add project from a past session", () => {
  beforeEach(resetPlatform);

  /** One session.projects row, as the daemon scans it; the age lands 2h ago. */
  function sessionProject(path: string, extra: Partial<SessionProject> = {}): SessionProject {
    return {
      path,
      lastUsedAt: new Date(Date.now() - 2 * 3_600_000).toISOString(),
      sessions: 3,
      providers: ["claude-native", "codex-native"],
      exists: true,
      alreadyWorkspace: false,
      ...extra,
    };
  }

  /** Picks the From a past session card (C5) and answers its scan, leaving the list on screen. */
  async function openSessionStep(client: FakeWsClient, projects: SessionProject[], scan = 0): Promise<void> {
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-method-session"));
    });
    const call = await waitFor(() => client.nth("session.projects", scan));
    await act(async () => {
      call.resolve(projects);
    });
    await flush();
  }

  it("add_project_session_list_and_search", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("session-list");
    const { client } = renderDialog();
    await flush();

    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-method-session"));
    });
    // The scan leaves the list with just the loading state until it answers.
    expect(screen.getByTestId("add-project-session-loading")).toBeInTheDocument();
    const scan = await waitFor(() => client.nth("session.projects"));
    expect(scan.params).toEqual({});
    await act(async () => {
      scan.resolve([
        sessionProject("/w/alpha-app"),
        sessionProject("/w/beta-tool", {
          lastUsedAt: new Date(Date.now() - 5 * 60_000).toISOString(),
          sessions: 1,
          providers: ["glm"],
        }),
      ]);
    });
    await flush();

    // The rows carry the folder, its full path, the session count, the last
    // use and the providers' marks; the first enabled row is the highlighted one.
    const list = screen.getByTestId("add-project-session-list");
    expect(list).toHaveAttribute("role", "listbox");
    expect(list).toHaveAttribute("aria-label", "Past session folders");
    const row = screen.getByTestId("add-project-session-row-0");
    expect(row).toHaveAttribute("role", "option");
    expect(row).toHaveAttribute("aria-selected", "true");
    expect(row).toHaveAttribute("data-active", "true");
    expect(row).toHaveTextContent("alpha-app");
    expect(row).toHaveTextContent("/w/alpha-app");
    expect(row).toHaveTextContent("3 sessions");
    expect(row).toHaveTextContent("2h ago");
    expect(within(row).getByTitle("/w/alpha-app")).toBeInTheDocument();
    const providers = within(row).getByTestId("add-project-session-providers");
    expect(providers.querySelectorAll("svg")).toHaveLength(2);
    expect(within(providers).getByTitle("claude-native")).toBeInTheDocument();
    expect(within(providers).getByTitle("codex-native")).toBeInTheDocument();
    const other = screen.getByTestId("add-project-session-row-1");
    expect(other).toHaveAttribute("aria-selected", "false");
    expect(other).toHaveTextContent("beta-tool");
    expect(other).toHaveTextContent("1 session");
    expect(other).toHaveTextContent("5m ago");
    // This method is one-click: no footer submit button at all.
    expect(screen.queryByTestId("add-project-submit")).toBeNull();

    // The filter matches the folder's name, its full path or a provider -- case-insensitively.
    const search = screen.getByTestId("add-project-session-search");
    expect(search).toHaveAttribute("placeholder", "Filter folders…");
    fireEvent.change(search, { target: { value: "ALPHA" } });
    await flush();
    expect(screen.getByTestId("add-project-session-row-0")).toHaveTextContent("alpha-app");
    expect(screen.queryByTestId("add-project-session-row-1")).toBeNull();
    fireEvent.change(search, { target: { value: "/w/beta" } });
    await flush();
    expect(screen.getByTestId("add-project-session-row-0")).toHaveTextContent("beta-tool");
    fireEvent.change(search, { target: { value: "GLM" } });
    await flush();
    expect(screen.getByTestId("add-project-session-row-0")).toHaveTextContent("beta-tool");
    // A needle nothing matches is the empty state, not a blank list, and the search input stays so the user can edit it.
    fireEvent.change(search, { target: { value: "zzz" } });
    await flush();
    expect(screen.queryByTestId("add-project-session-list")).toBeNull();
    expect(screen.getByTestId("add-project-session-empty")).toHaveTextContent("No matching folders.");
    expect(screen.getByTestId("add-project-session-search")).toBeInTheDocument();
    fireEvent.change(screen.getByTestId("add-project-session-search"), { target: { value: "" } });
    await flush();
    expect(screen.getByTestId("add-project-session-list")).toBeInTheDocument();
  });

  it("add_project_session_add_and_open", async () => {
    platformState.desktop = true;
    const host = ownHost("session-add");
    platformState.current = host;
    const created: Workspace = { ...workspaceFixture("/w/alpha-app", "Alpha-app"), ID: 9 };
    const { view, client, onProjectReady } = renderDialog();
    await flush();
    await openSessionStep(client, [sessionProject("/w/alpha-app")]);

    // One click on the row is the whole create: exactly the folder's path, like "Open a folder".
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-session-row-0"));
    });
    const create = await waitFor(() => client.nth("workspace.create", 0));
    expect(create.params).toEqual({ path: "/w/alpha-app", clientId: expect.any(String) });
    // While it is in flight that row reads "Adding…", and no other action can start anything.
    expect(screen.getByTestId("add-project-session-row-0")).toHaveTextContent("Adding…");
    expect(screen.getByTestId("add-project-method-open")).toBeDisabled();
    // A daemon error is one sentence in the shared row, the list stays put.
    await act(async () => {
      create.reject(new Error("workspace.create: workspace: /w/alpha-app is not a git repository"));
    });
    await flush();
    expect(screen.getByTestId("add-project-error")).toHaveTextContent("/w/alpha-app is not a git repository.");
    expect(screen.getByTestId("add-project-session-row-0")).toBeInTheDocument();
    expect(screen.getByTestId("add-project-session-row-0")).toHaveTextContent("Add");

    // Retrying the row lands on the done state, records the recent and tells the sidebar.
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-session-row-0"));
    });
    const retry = await waitFor(() => client.nth("workspace.create", 1));
    await act(async () => {
      retry.resolve(created);
    });
    await flush();
    expect(onProjectReady).toHaveBeenCalledWith(created, "created");
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Alpha-app is ready.");
    expect(window.localStorage.getItem(`smind:project-recents:${host.id}`)).toContain("/w/alpha-app");
    view.unmount();

    // A row whose folder is a workspace already opens it (D5): find-or-switch, no create.
    const existing = workspaceFixture("/w/beta-tool", "Beta tool");
    const second = renderDialog(vi.fn(), vi.fn(), [existing]);
    await flush();
    await openSessionStep(second.client, [sessionProject("/w/beta-tool", { alreadyWorkspace: true })]);
    const open = screen.getByTestId("add-project-session-row-0");
    expect(open).toHaveTextContent("Open");
    await act(async () => {
      fireEvent.click(open);
    });
    await flush();
    expect(second.onProjectReady).toHaveBeenCalledWith(existing, "existing");
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Beta tool is already a project.");
    expect(second.client.calls.filter((c) => c.method === "workspace.create")).toHaveLength(0);
    second.view.unmount();

    // alreadyWorkspace with no local match (a stale sidebar list): the daemon's
    // current list is fetched before any create, and a match there opens it.
    const third = renderDialog();
    await flush();
    await openSessionStep(third.client, [sessionProject("/w/gamma", { alreadyWorkspace: true, providers: ["glm"] })]);
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-session-row-0"));
    });
    const refresh = await waitFor(() => third.client.nth("workspace.list", 0));
    expect(refresh.params).toEqual({});
    const gamma = workspaceFixture("/w/gamma", "Gamma");
    await act(async () => {
      refresh.resolve([gamma]);
    });
    await flush();
    expect(third.onProjectReady).toHaveBeenCalledWith(gamma, "existing");
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Gamma is already a project.");
    expect(third.client.calls.filter((c) => c.method === "workspace.create")).toHaveLength(0);
    third.view.unmount();

    // A refreshed list that still misses the path (an alias spelling) falls
    // back to the create: the daemon's own answer is the honest one.
    const fourth = renderDialog();
    await flush();
    await openSessionStep(fourth.client, [sessionProject("/w/gamma", { alreadyWorkspace: true, providers: ["glm"] })]);
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-session-row-0"));
    });
    const empty = await waitFor(() => fourth.client.nth("workspace.list", 0));
    await act(async () => {
      empty.resolve([]);
    });
    const adopt = await waitFor(() => fourth.client.nth("workspace.create", 0));
    expect(adopt.params).toEqual({ path: "/w/gamma", clientId: expect.any(String) });
    await act(async () => {
      adopt.resolve(workspaceFixture("/w/gamma", "Gamma"));
    });
    await flush();
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Gamma is ready.");
  });

  it("add_project_session_missing_and_states", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("session-states");
    const { client } = renderDialog();
    await flush();

    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-method-session"));
    });
    // Loading while the scan is in flight.
    const loading = screen.getByTestId("add-project-session-loading");
    expect(loading).toHaveAttribute("role", "status");
    expect(loading).toHaveTextContent("Scanning past sessions…");

    // Empty: nothing scanned on the host.
    await act(async () => {
      client.nth("session.projects", 0).resolve([]);
    });
    await flush();
    expect(screen.getByTestId("add-project-session-empty")).toHaveTextContent("No past coding sessions found on This Mac.");

    // Error: a failed scan is one sentence with a retry, and the retry rescans.
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-method-open"));
    });
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-method-session"));
    });
    const failing = await waitFor(() => client.nth("session.projects", 1));
    await act(async () => {
      failing.reject(new Error("session.projects: session: could not read ~/.claude"));
    });
    await flush();
    expect(screen.getByTestId("add-project-session-error")).toHaveTextContent("Could not read ~/.claude.");
    await act(async () => {
      fireEvent.click(screen.getByTestId("add-project-session-retry"));
    });
    expect(screen.getByTestId("add-project-session-loading")).toBeInTheDocument();
    const retried = await waitFor(() => client.nth("session.projects", 2));
    await act(async () => {
      retried.resolve([
        sessionProject("/w/gone", { exists: false }),
        sessionProject("/w/here"),
        sessionProject("/w/gone-registered", { exists: false, alreadyWorkspace: true }),
      ]);
    });
    await flush();

    // A folder that no longer exists is said so, muted and disabled: no click
    // can start anything, and the keyboard highlight is on the live row below it.
    // That holds even when the daemon still has the folder registered as a
    // workspace (alreadyWorkspace): the plan's decision 1 is no Add and no Open.
    const missing = screen.getByTestId("add-project-session-row-0");
    expect(missing).toHaveAttribute("aria-disabled", "true");
    expect(missing).toHaveTextContent("Not found");
    expect(missing).toHaveAttribute("aria-selected", "false");
    const missingRegistered = screen.getByTestId("add-project-session-row-2");
    expect(missingRegistered).toHaveAttribute("aria-disabled", "true");
    expect(missingRegistered).toHaveTextContent("Not found");
    expect(missingRegistered).not.toHaveTextContent("Open");
    expect(screen.getByTestId("add-project-session-row-1")).toHaveAttribute("aria-selected", "true");
    await act(async () => {
      fireEvent.click(missing);
      fireEvent.click(missingRegistered);
    });
    await flush();
    expect(client.calls.filter((c) => c.method === "workspace.create")).toHaveLength(0);
    expect(screen.getByTestId("add-project-dialog")).toBeInTheDocument();
  });

  it("add_project_session_keyboard_nav", async () => {
    platformState.desktop = true;
    platformState.current = ownHost("session-keys");
    const { client } = renderDialog();
    await flush();
    // Two missing rows between three live ones: every move has one to skip.
    await openSessionStep(client, [
      sessionProject("/w/alpha"),
      sessionProject("/w/gone-1", { exists: false }),
      sessionProject("/w/beta"),
      sessionProject("/w/gone-2", { exists: false }),
      sessionProject("/w/gamma"),
    ]);

    const search = screen.getByTestId("add-project-session-search");
    const active = () => {
      const rows = [
        screen.getByTestId("add-project-session-row-0"),
        screen.getByTestId("add-project-session-row-2"),
        screen.getByTestId("add-project-session-row-4"),
      ];
      return rows.find((row) => row.getAttribute("data-active") === "true")!;
    };

    // The first live row is highlighted from the start; the keys move across
    // the live rows only, skipping the missing ones between them.
    expect(active()).toBe(screen.getByTestId("add-project-session-row-0"));
    fireEvent.keyDown(search, { key: "ArrowDown" });
    expect(active()).toBe(screen.getByTestId("add-project-session-row-2"));
    expect(screen.getByTestId("add-project-session-row-2")).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(search, { key: "ArrowDown" });
    expect(active()).toBe(screen.getByTestId("add-project-session-row-4"));
    // The ends clamp: one more Down stays on the last live row.
    fireEvent.keyDown(search, { key: "ArrowDown" });
    expect(active()).toBe(screen.getByTestId("add-project-session-row-4"));
    fireEvent.keyDown(search, { key: "ArrowUp" });
    expect(active()).toBe(screen.getByTestId("add-project-session-row-2"));
    // Space inside the filter input stays a normal character, never triggers row activation.
    fireEvent.keyDown(search, { key: " " });
    expect(client.calls.filter((c) => c.method === "workspace.create")).toHaveLength(0);

    // The listbox itself drives Arrow/Home/End keys.
    const list = screen.getByTestId("add-project-session-list");
    fireEvent.keyDown(list, { key: "End" });
    expect(active()).toBe(screen.getByTestId("add-project-session-row-4"));
    fireEvent.keyDown(list, { key: "Home" });
    expect(active()).toBe(screen.getByTestId("add-project-session-row-0"));
    fireEvent.keyDown(list, { key: "ArrowDown" });
    expect(active()).toBe(screen.getByTestId("add-project-session-row-2"));

    // Enter picks the highlighted row: the create carries that row's path and
    // never falls through to the open step's submit ("Path is required.").
    fireEvent.keyDown(search, { key: "Enter" });
    const create = await waitFor(() => client.nth("workspace.create", 0));
    expect(create.params).toEqual({ path: "/w/beta", clientId: expect.any(String) });
    expect(screen.queryByTestId("add-project-error")).toBeNull();
    await act(async () => {
      create.resolve(workspaceFixture("/w/beta", "Beta"));
    });
    await flush();
    expect(screen.getByTestId("add-project-done")).toHaveTextContent("Beta is ready.");
  });
});

describe("Add project dialog small sizes", () => {
  const originalMatchMedia = window.matchMedia;
  const originalInnerWidth = window.innerWidth;
  const originalInnerHeight = window.innerHeight;

  function setViewport(width: number, height: number): void {
    Object.defineProperty(window, "innerWidth", { writable: true, configurable: true, value: width });
    Object.defineProperty(window, "innerHeight", { writable: true, configurable: true, value: height });
  }

  // jsdom's matchMedia stub answers false to everything; answer the
  // max-width / max-height queries from the viewport like a real one would.
  function matchesQuery(query: string): boolean {
    const maxWidth = /\(max-width:\s*(\d+)px\)/.exec(query);
    if (maxWidth) return window.innerWidth <= Number(maxWidth[1]);
    const maxHeight = /\(max-height:\s*(\d+)px\)/.exec(query);
    if (maxHeight) return window.innerHeight <= Number(maxHeight[1]);
    return false;
  }

  beforeEach(() => {
    resetPlatform();
    window.matchMedia = vi.fn().mockImplementation(
      (query: string) =>
        ({
          matches: matchesQuery(query),
          media: query,
          onchange: null,
          addEventListener: () => {},
          removeEventListener: () => {},
          addListener: () => {},
          removeListener: () => {},
          dispatchEvent: () => false,
        }) as unknown as MediaQueryList,
    );
  });

  afterEach(() => {
    window.matchMedia = originalMatchMedia;
    setViewport(originalInnerWidth, originalInnerHeight);
  });

  it("add_project_small_window_is_a_full_bleed_sheet", async () => {
    setViewport(800, 520);
    const small = renderDialog();
    await flush();
    expect(screen.getByTestId("add-project-dialog")).toHaveAttribute("data-sheet", "true");
    // the sheet packs its content at the top and scrolls: a stretched grid left a 50px gap under the description in the real window
    expect(screen.getByTestId("add-project-dialog").className).toContain("max-[860px]:content-start");
    expect(screen.getByTestId("add-project-dialog").className).toContain("max-[860px]:overflow-y-auto");
    small.onOpenChange.mockClear();

    setViewport(1280, 800);
    small.view.unmount();
    const large = renderDialog();
    await flush();
    expect(screen.getByTestId("add-project-dialog")).not.toHaveAttribute("data-sheet");
    expect(large.onOpenChange).not.toHaveBeenCalled();
  });
});
