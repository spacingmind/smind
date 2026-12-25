import { act } from "react";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { HostsSection } from "@/components/settings/hosts-section";
import { FleetDaemon, fleetHost } from "@/test/fleet-fixtures";
import { renderWithDaemon } from "@/test/render-with-daemon";

let desktopFlag = false;
vi.mock("@/lib/platform", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/platform")>()),
  get isDesktop() {
    return desktopFlag;
  },
}));

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 6; i++) await Promise.resolve();
  });
}

async function click(el: HTMLElement): Promise<void> {
  fireEvent.click(el);
  await flush();
}

async function openMenuItem(menuId: string, itemId: string): Promise<void> {
  fireEvent.pointerDown(screen.getByTestId(menuId), { button: 0 });
  fireEvent.click(await screen.findByTestId(itemId));
  await flush();
}

async function renderSection(daemon: FleetDaemon) {
  const view = renderWithDaemon(<HostsSection client={daemon.client} events={daemon.events} />, daemon);
  await flush();
  return view;
}

/** Every text node in the tree, for the "no key or secret is ever rendered" assertions. */
function allText(): string {
  return Array.from(document.body.querySelectorAll("*"))
    .map((el) => el.textContent ?? "")
    .join("\n");
}

/** Answers config.get with fleet.enabled = `on` on top of the fleet daemon's own methods. */
function withFleetConfig(d: FleetDaemon, on: boolean): FleetDaemon {
  const holder = d.client as unknown as { call: (m: string, p?: unknown) => Promise<unknown> };
  const inner = holder.call.bind(holder);
  holder.call = async (method, params) => {
    if (method === "config.get") {
      return {
        keys: [{ key: "fleet.enabled", value: on ? "true" : "false", default: "false", source: "file", restart: true, writable: true }],
      };
    }
    return inner(method, params);
  };
  return d;
}

describe("settings-hosts section", () => {
  it("hosts_fleet_switch_is_a_normal_card_at_the_top", async () => {
    for (const mode of ["off", "empty", "list"] as const) {
      const d = withFleetConfig(new FleetDaemon(), mode !== "off");
      d.off = mode === "off";
      d.hosts = mode === "list" ? [fleetHost()] : [];
      const view = await renderSection(d);
      const sw = await screen.findByTestId("config-fleet-enabled-switch");
      expect(screen.queryByTestId("hosts-off")).toBeNull();
      expect(sw.closest('[data-testid="hosts-empty"]')).toBeNull();
      const after = screen.queryByTestId("hosts-empty") ?? screen.queryByTestId("hosts-list");
      if (mode === "off") expect(after).toBeNull();
      else expect(sw.compareDocumentPosition(after!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      view.unmount();
    }
  });

  it("hosts_state_line_off", async () => {
    const d = withFleetConfig(new FleetDaemon(), false);
    d.off = true;
    await renderSection(d);
    expect(await screen.findByTestId("hosts-fleet-state")).toHaveTextContent("Fleet is off.");
  });

  it("hosts_state_line_pending_restart_after_turning_on", async () => {
    const d = withFleetConfig(new FleetDaemon(), true);
    d.off = true;
    await renderSection(d);
    expect(await screen.findByTestId("hosts-fleet-state")).toHaveTextContent("Fleet turns on after the daemon restarts.");
    expect(allText()).not.toContain("Fleet is off");
  });

  it("hosts_state_line_pending_restart_after_turning_off", async () => {
    const d = withFleetConfig(new FleetDaemon(), false);
    d.hosts = [fleetHost()];
    await renderSection(d);
    expect(await screen.findByTestId("hosts-fleet-state")).toHaveTextContent("Fleet turns off after the daemon restarts.");
  });

  it("hosts_pending_restart_is_said_once_not_twice", async () => {
    try {
      desktopFlag = true;
      const d = withFleetConfig(new FleetDaemon(), true);
      d.off = true;
      await renderSection(d);
      await screen.findByTestId("hosts-fleet-state");
      // The state line is the one place that says what a restart changes: the switch row adds neither its own
      // restart line nor a second link (frame review of the real window showed both, twice).
      expect(screen.queryByTestId("config-fleet-enabled-restart")).toBeNull();
      expect(screen.getAllByRole("button", { name: /Open Hosts settings/ })).toHaveLength(1);
    } finally {
      desktopFlag = false;
    }
  });

  it("hosts_pending_restart_offers_open_daemon_settings_on_desktop_only", async () => {
    try {
      desktopFlag = true;
      const d = withFleetConfig(new FleetDaemon(), true);
      d.off = true;
      const v = await renderSection(d);
      const line = await screen.findByTestId("hosts-fleet-state");
      const btn = screen.getByTestId("hosts-open-daemon");
      expect(line.compareDocumentPosition(btn) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      const seen = vi.fn();
      window.addEventListener("smind:open-settings", seen);
      fireEvent.click(btn);
      window.removeEventListener("smind:open-settings", seen);
      expect((seen.mock.calls[0]![0] as CustomEvent).detail).toEqual({ sectionId: "daemon" });
      v.unmount();

      desktopFlag = false;
      const d2 = withFleetConfig(new FleetDaemon(), true);
      d2.off = true;
      await renderSection(d2);
      await screen.findByTestId("hosts-fleet-state");
      expect(screen.queryByTestId("hosts-open-daemon")).toBeNull();
    } finally {
      desktopFlag = false;
    }
  });

  it("hosts_state_line_running", async () => {
    const d = withFleetConfig(new FleetDaemon(), true);
    d.hosts = [fleetHost()];
    await renderSection(d);
    expect(await screen.findByTestId("hosts-fleet-state")).toHaveTextContent("Fleet is running.");
  });

  it("hosts_empty_card_only_when_running_with_no_hosts", async () => {
    const off = withFleetConfig(new FleetDaemon(), false);
    off.off = true;
    const v1 = await renderSection(off);
    await screen.findByTestId("hosts-fleet-state");
    expect(screen.queryByTestId("hosts-empty")).toBeNull();
    v1.unmount();

    const pending = withFleetConfig(new FleetDaemon(), true);
    pending.off = true;
    const v2 = await renderSection(pending);
    await screen.findByTestId("hosts-fleet-state");
    expect(screen.queryByTestId("hosts-empty")).toBeNull();
    v2.unmount();

    const running = withFleetConfig(new FleetDaemon(), true);
    await renderSection(running);
    expect(await screen.findByTestId("hosts-empty")).toBeInTheDocument();
  });

  it("ui_cleanup_b2_hosts_row_is_responsive", async () => {
    const d = new FleetDaemon();
    d.hosts = [fleetHost()];
    await renderSection(d);

    const rows = document.querySelectorAll('[data-slot="settings-row"]');
    expect(rows.length).toBeGreaterThan(0);
    for (const row of Array.from(rows)) {
      const tokens = (row.getAttribute("class") ?? "").split(/\s+/).filter(Boolean);
      // a bare flex-row forces the row wide at every size; sm:flex-row is the responsive default
      expect(tokens, row.getAttribute("data-testid") ?? "").not.toContain("flex-row");
    }
  });

  it("ui_cleanup_b2_long_value_rows_wrap", async () => {
    const longValue = "a".repeat(64);
    const d = new FleetDaemon();
    d.hosts = [fleetHost({ labels: { zone: "eu", note: longValue } })];
    await renderSection(d);

    // The labels row's mono chips sit in the description block: each chip
    // must break inside itself instead of overflowing the row.
    const rows = [{ testId: "host-labels-mac" }];
    for (const { testId } of rows) {
      const chips = Array.from(screen.getByTestId(testId).children) as HTMLElement[];
      expect(chips.length).toBeGreaterThan(0);
      for (const chip of chips) {
        expect(chip.className).toContain("min-w-0");
        expect(chip.className).toContain("break-all");
        expect(chip.className).toContain("font-mono");
        expect(chip.className).not.toContain("whitespace-nowrap");
      }
    }
    expect(screen.getByTestId("host-labels-mac")).toHaveTextContent(`note:${longValue}`);
  });

  it("TestHostsPage_RendersStates", async () => {
    const d = new FleetDaemon();
    d.hosts = [
      fleetHost(),
      fleetHost({ hostId: "h2linux", alias: "linux", label: "Linux box", link: "down" }),
      fleetHost({
        hostId: "h3win",
        alias: "win",
        label: "Windows",
        link: "refused",
        linkCode: "fleet_version_unsupported",
        linkGuidance: "update smind on win (has 0.16, needs >= 0.17)",
      }),
      fleetHost({ hostId: "h4nas", alias: "nas", label: "NAS", state: "pending", link: "connecting", sas: "123456" }),
      fleetHost({ hostId: "h5box", alias: "box", label: "Box", state: "pending", pendingApproval: true, link: "connecting", sas: "654321" }),
    ];
    await renderSection(d);

    expect(screen.getByTestId("host-link-mac")).toHaveTextContent("Connected");
    expect(screen.getByTestId("host-link-linux")).toHaveTextContent("Unreachable");
    expect(screen.getByTestId("host-refused-win")).toHaveTextContent("update smind on win (has 0.16, needs >= 0.17)");
    expect(screen.getByTestId("host-sas-nas")).toHaveTextContent("Confirm this code on nas");
    expect(screen.getByTestId("host-sas-code-nas")).toHaveTextContent("123 456");
    expect(screen.getByTestId("host-pending-nas")).toHaveTextContent("Waiting for approval on nas");
    expect(screen.getByTestId("host-pending-box")).toHaveTextContent("Awaiting your approval");
    expect(screen.getByTestId("host-review-box")).toBeInTheDocument();
    expect(screen.queryByTestId("host-review-nas")).toBeNull();
    // the wire view carries no key or secret, and neither does the page
    expect(allText()).not.toMatch(/pub|secret/i);
  });

  it("TestHostsPage_FleetOffState", async () => {
    const d = new FleetDaemon();
    d.hosts = [fleetHost()];
    d.off = true;
    await renderSection(d);

    expect(screen.queryByTestId("hosts-off")).toBeNull();
    expect(screen.getByTestId("settings-section-hosts")).not.toHaveTextContent("config.yaml");
    // no rows, so none of the row actions exist in any form
    expect(document.querySelectorAll('[data-testid^="host-row-"]')).toHaveLength(0);
    expect(screen.queryByRole("button", { name: "Revoke" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Remove" })).toBeNull();
    expect(screen.queryByTestId("hosts-list")).toBeNull();
  });

  it("TestHostsPage_ReverseToggleShowsNarrowerGrant", async () => {
    const d = new FleetDaemon();
    d.hosts = [fleetHost()];
    await renderSection(d);

    await click(screen.getByTestId("host-inbound-mac"));
    const dialog = await screen.findByTestId("host-reverse-dialog");
    const copy = within(dialog).getByTestId("host-reverse-copy");
    expect(copy).toHaveTextContent("read only");
    expect(copy).toHaveTextContent("0 live agents");
    expect(d.callsOf("fleet.host.enable_reverse")).toHaveLength(0);

    await click(within(dialog).getByTestId("host-reverse-dialog-confirm"));
    const calls = d.callsOf("fleet.host.enable_reverse");
    expect(calls).toHaveLength(1);
    expect(calls[0]!.params).toEqual({ hostId: "h1abc" });
  });

  it("TestHostsPage_RevokeConfirms", async () => {
    const d = new FleetDaemon();
    d.hosts = [fleetHost()];
    await renderSection(d);

    await openMenuItem("host-menu-mac", "host-revoke-mac");
    let dialog = await screen.findByTestId("host-revoke-dialog");
    expect(d.callsOf("fleet.host.revoke")).toHaveLength(0);
    await click(within(dialog).getByTestId("host-revoke-dialog-cancel"));
    await waitFor(() => expect(screen.queryByTestId("host-revoke-dialog")).toBeNull());
    expect(d.callsOf("fleet.host.revoke")).toHaveLength(0);

    await openMenuItem("host-menu-mac", "host-revoke-mac");
    dialog = await screen.findByTestId("host-revoke-dialog");
    await click(within(dialog).getByTestId("host-revoke-dialog-confirm"));
    const revokes = d.callsOf("fleet.host.revoke");
    expect(revokes).toHaveLength(1);
    expect(revokes[0]!.params).toEqual({ hostId: "h1abc" });

    // the same shape for Remove
    await openMenuItem("host-menu-mac", "host-remove-mac");
    let removeDialog = await screen.findByTestId("host-remove-dialog");
    expect(d.callsOf("fleet.host.rm")).toHaveLength(0);
    await click(within(removeDialog).getByTestId("host-remove-dialog-cancel"));
    await waitFor(() => expect(screen.queryByTestId("host-remove-dialog")).toBeNull());
    expect(d.callsOf("fleet.host.rm")).toHaveLength(0);

    await openMenuItem("host-menu-mac", "host-remove-mac");
    removeDialog = await screen.findByTestId("host-remove-dialog");
    await click(within(removeDialog).getByTestId("host-remove-dialog-confirm"));
    const removals = d.callsOf("fleet.host.rm");
    expect(removals).toHaveLength(1);
    expect(removals[0]!.params).toEqual({ hostId: "h1abc" });
  });

  const FORWARD_GRANT = {
    ops: ["read", "create", "send", "stop"],
    workspacesRead: { all: true },
    workspacesWrite: [7],
    providers: [],
    maxLiveAgents: 2,
    maxWallSeconds: 7200,
    maxCostUsd: 5,
  };

  function pendingBox(grant = FORWARD_GRANT): FleetDaemon {
    const d = new FleetDaemon();
    d.workspaceRows = [{ ID: 7, Title: "api" }];
    d.hosts = [
      fleetHost({
        hostId: "h5box",
        alias: "box",
        label: "Box",
        state: "pending",
        pendingApproval: true,
        link: "connecting",
        sas: "123456",
        inbound: { enabled: false, grant },
      }),
    ];
    return d;
  }

  function type(value: string) {
    fireEvent.change(screen.getByTestId("approve-sas-input"), { target: { value } });
  }

  it("TestHostsPage_SASNeverAutoConfirmed", async () => {
    const d = pendingBox();
    await renderSection(d);

    await click(screen.getByTestId("host-review-box"));
    expect(screen.getByTestId("approve-host-dialog")).toBeInTheDocument();
    expect(screen.getByTestId("approve-sas")).toHaveTextContent("123 456");
    expect(screen.getByTestId("approve-sas-input")).toHaveValue("");

    const approve = screen.getByTestId("approve-confirm");
    expect(approve).toBeDisabled();
    await click(approve);
    expect(d.callsOf("fleet.host.approve")).toHaveLength(0);

    type("123 457");
    await flush();
    expect(approve).toBeDisabled();

    type("123 456");
    await flush();
    expect(approve).toBeEnabled();

    await click(approve);
    const calls = d.callsOf("fleet.host.approve");
    expect(calls).toHaveLength(1);
    expect(calls[0].params).toEqual({ hostId: "h5box", sas: "123456", grant: FORWARD_GRANT });
    await waitFor(() => expect(screen.queryByTestId("approve-host-dialog")).toBeNull());
  });

  it("TestHostsPage_GrantRequiresWriteWorkspace", async () => {
    const d = pendingBox({ ...FORWARD_GRANT, workspacesWrite: [] });
    await renderSection(d);

    await click(screen.getByTestId("host-review-box"));
    type("123456");
    await flush();
    const approve = screen.getByTestId("approve-confirm");
    expect(approve).toBeDisabled();
    expect(screen.getByTestId("grant-write-required")).toBeInTheDocument();

    await click(screen.getByTestId("grant-ws-7"));
    expect(approve).toBeEnabled();
    expect(screen.queryByTestId("grant-write-required")).toBeNull();

    await click(screen.getByTestId("grant-ws-7"));
    expect(approve).toBeDisabled();
    for (const op of ["create", "send", "stop"]) await click(screen.getByTestId(`grant-op-${op}`));
    expect(approve).toBeEnabled();
    expect(screen.queryByTestId("grant-write-required")).toBeNull();
  });

  it("TestHostsPage_InviteShowsFragmentInviteNoPassword", async () => {
    const d = new FleetDaemon();
    await renderSection(d);

    await click(screen.getByTestId("hosts-invite"));
    expect(screen.getByTestId("invite-host-dialog")).toHaveTextContent("no password");
    await click(screen.getByTestId("invite-create"));

    expect(screen.getByTestId("invite-value")).toHaveValue("smind-host://v1#payload");
    expect(d.callsOf("fleet.host.invite")[0].params).toEqual({ window: "10m" });
  });

  it("TestHostsPage_AddShowsSasAndDoesNotApprove", async () => {
    const d = new FleetDaemon();
    await renderSection(d);

    await click(screen.getByTestId("hosts-add"));
    fireEvent.change(screen.getByTestId("add-invite"), { target: { value: "  smind-host://v1#payload  " } });
    fireEvent.change(screen.getByTestId("add-alias"), { target: { value: "Bad Alias" } });
    await flush();
    expect(screen.getByTestId("add-submit")).toBeDisabled();

    fireEvent.change(screen.getByTestId("add-alias"), { target: { value: "office" } });
    await flush();
    await click(screen.getByTestId("add-submit"));

    expect(d.callsOf("fleet.host.add")[0].params).toEqual({ invite: "smind-host://v1#payload", alias: "office" });
    expect(screen.getByTestId("add-sas")).toHaveTextContent("123 456");
    expect(screen.getByTestId("add-host-dialog")).toHaveTextContent("cannot approve");
    expect(d.callsOf("fleet.host.approve")).toHaveLength(0);
  });

  it("TestHostsPage_AddSendsTheOtherHostsPassword", async () => {
    const d = new FleetDaemon();
    await renderSection(d);

    await click(screen.getByTestId("hosts-add"));
    fireEvent.change(screen.getByTestId("add-invite"), { target: { value: "smind-host://v1#payload" } });
    const field = screen.getByTestId("add-password");
    // Never shown as text, never offered to the browser's password manager as this daemon's own login.
    expect(field).toHaveAttribute("type", "password");
    expect(field).toHaveAttribute("autocomplete", "new-password");
    fireEvent.change(field, { target: { value: "pw-canary-0123" } });
    await flush();
    await click(screen.getByTestId("add-submit"));

    expect(d.callsOf("fleet.host.add")[0].params).toEqual({ invite: "smind-host://v1#payload", password: "pw-canary-0123" });
    // The result screen holds no trace of it.
    expect(screen.getByTestId("add-host-dialog")).not.toHaveTextContent("pw-canary-0123");
  });

  it("TestHostsPage_AddNamesAPasswordReason", async () => {
    const d = new FleetDaemon();
    d.addError = "fleet.host.add: link: this host needs a password: 10.0.0.2:4648 answered HTTP 401";
    await renderSection(d);

    await click(screen.getByTestId("hosts-add"));
    // The field says when a password is needed before anything is sent.
    expect(screen.getByTestId("add-host-dialog")).toHaveTextContent("Needed only if that host has a password");
    fireEvent.change(screen.getByTestId("add-invite"), { target: { value: "smind-host://v1#payload" } });
    await flush();
    await click(screen.getByTestId("add-submit"));

    expect(d.callsOf("fleet.host.add")[0].params).toEqual({ invite: "smind-host://v1#payload" });
    expect(screen.getByTestId("add-error")).toHaveTextContent("this host needs a password");
    // The dialog stays open on the form so the password can be typed and the add retried.
    expect(screen.getByTestId("add-password")).toBeEnabled();
    expect(screen.getByTestId("add-submit")).toBeEnabled();
  });

  it("TestHostsPage_AddForgetsThePasswordWhenClosed", async () => {
    const d = new FleetDaemon();
    await renderSection(d);

    await click(screen.getByTestId("hosts-add"));
    fireEvent.change(screen.getByTestId("add-password"), { target: { value: "pw-canary-0123" } });
    await flush();
    fireEvent.keyDown(screen.getByTestId("add-host-dialog"), { key: "Escape" });
    await flush();
    await click(screen.getByTestId("hosts-add"));
    expect(screen.getByTestId("add-password")).toHaveValue("");
  });

  it("TestHostsPage_EditGrantSaves", async () => {
    const d = new FleetDaemon();
    d.hosts = [fleetHost({ inbound: { enabled: true, grant: { ...fleetHost().inbound.grant, maxLiveAgents: 3 } } })];
    await renderSection(d);

    await openMenuItem("host-menu-mac", "host-edit-grant-mac");
    expect(screen.getByTestId("edit-grant-dialog")).toHaveTextContent("Access for mac");
    fireEvent.change(screen.getByTestId("grant-max-agents"), { target: { value: "1" } });
    await flush();
    await click(screen.getByTestId("edit-grant-save"));

    const calls = d.callsOf("fleet.host.grant");
    expect(calls).toHaveLength(1);
    const params = calls[0].params as { hostId: string; grant: { maxLiveAgents: number } };
    expect(params.hostId).toBe("h1abc");
    expect(params.grant.maxLiveAgents).toBe(1);
  });
});
