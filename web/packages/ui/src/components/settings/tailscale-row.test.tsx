import { act } from "react";
import type { ReactElement } from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { TailscaleRow } from "@/components/settings/tailscale-row";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import type { DaemonSetPasswordResult, TailscaleSetResult, TailscaleStatus } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";
import "@/test/query-scheduler";

function statusOf(over: Partial<TailscaleStatus> = {}): TailscaleStatus {
  return {
    enabled: false,
    state: "off",
    address: null,
    ip: null,
    installed: true,
    hasPassword: true,
    canSet: true,
    connections: 0,
    locked: null,
    ...over,
  };
}

type SetParams = { enabled: boolean; confirmed?: boolean };

/**
 * A mocked WsClient answering the three Tailscale RPCs (the Go half of issue 1084 is built in parallel): `get` answers a
 * mutable status (writes mutate it, as the real daemon would), `set`/`setPassword` are hookable and answer the
 * contract's shapes. Every call is recorded, params included, so the tests assert exactly what went on the wire.
 */
function tailscaleDaemon(
  opts: {
    status?: TailscaleStatus;
    getError?: Error;
    onSet?: (params: SetParams) => TailscaleSetResult | Error;
    onSetPassword?: (params: { password: string }) => DaemonSetPasswordResult | Error;
  } = {},
) {
  const calls: { method: string; params: unknown }[] = [];
  let current = opts.status ?? statusOf();
  const apply = (enabled: boolean): TailscaleStatus => ({
    ...current,
    enabled,
    state: enabled ? "on" : "off",
    address: enabled ? current.address : null,
    connections: enabled ? current.connections : 0,
  });
  const client = {
    call: async (method: string, params?: unknown) => {
      calls.push({ method, params });
      switch (method) {
        case "daemon.tailscale.get":
          if (opts.getError) throw opts.getError;
          return current;
        case "daemon.tailscale.set": {
          const p = (params ?? {}) as SetParams;
          const answer = opts.onSet ? opts.onSet(p) : { ...apply(p.enabled), confirmationRequired: false };
          if (answer instanceof Error) throw answer;
          if (!answer.confirmationRequired) current = { ...answer, confirmationRequired: undefined } as TailscaleStatus;
          return answer;
        }
        case "daemon.setPassword": {
          const p = (params ?? {}) as { password: string };
          const answer = opts.onSetPassword ? opts.onSetPassword(p) : { hasPassword: true };
          if (answer instanceof Error) throw answer;
          current = { ...current, hasPassword: true };
          return answer;
        }
        default:
          throw new Error("method not found: " + method);
      }
    },
  } as unknown as WsClient;
  return {
    client,
    calls,
    setStatus: (next: TailscaleStatus) => (current = next),
    setCalls: () => calls.filter((c) => c.method === "daemon.tailscale.set").map((c) => c.params),
    getCalls: () => calls.filter((c) => c.method === "daemon.tailscale.get").length,
    passwordCalls: () => calls.filter((c) => c.method === "daemon.setPassword").map((c) => c.params),
  };
}

/** daemon-section.test.tsx's harness: a fresh QueryClient per render, fed by the mocked client. */
function withDaemonQueryClient(ui: ReactElement, client: WsClient) {
  return (
    <DaemonQueryProvider queryClient={createQueryClient()} client={client} events={null}>
      {ui}
    </DaemonQueryProvider>
  );
}

async function flush(rounds = 16): Promise<void> {
  await act(async () => {
    for (let i = 0; i < rounds; i++) await Promise.resolve();
  });
}

async function renderRow(d: ReturnType<typeof tailscaleDaemon>) {
  render(withDaemonQueryClient(<TailscaleRow />, d.client));
  await flush();
  return d;
}

async function click(el: HTMLElement): Promise<void> {
  fireEvent.click(el);
  await flush();
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("TailscaleRow", () => {
  it("tailscale_row_not_installed_shows_download_link", async () => {
    await renderRow(tailscaleDaemon({ status: statusOf({ state: "unavailable", installed: false }) }));

    expect(screen.getByText("Tailscale")).toBeInTheDocument();
    expect(screen.getByTestId("tailscale-state")).toHaveTextContent("Not installed");
    expect(screen.getByText("Tailscale is not installed on this machine.")).toBeInTheDocument();
    const link = screen.getByTestId("tailscale-install");
    expect(link).toHaveAttribute("href", "https://tailscale.com/download");
    expect(link).toHaveTextContent("Install Tailscale");
    expect(link).toHaveAttribute("target", "_blank");
    expect(link).toHaveAttribute("rel", "noreferrer noopener");
  });

  it("tailscale_row_not_running_when_installed_but_unavailable", async () => {
    await renderRow(tailscaleDaemon({ status: statusOf({ state: "unavailable", installed: true }) }));

    expect(screen.getByTestId("tailscale-state")).toHaveTextContent("Not running");
    expect(screen.getByText("Tailscale is not running on this machine.")).toBeInTheDocument();
    expect(screen.queryByTestId("tailscale-install")).toBeNull();
  });

  it("tailscale_row_waiting_switch_on_and_refresh_refetches", async () => {
    const d = await renderRow(tailscaleDaemon({ status: statusOf({ enabled: true, state: "waiting" }) }));

    expect(screen.getByTestId("tailscale-switch")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByText("Waiting for the Tailscale address…")).toBeInTheDocument();

    const before = d.getCalls();
    await click(screen.getByTestId("tailscale-refresh"));
    expect(d.getCalls()).toBeGreaterThan(before);
  });

  it("tailscale_row_off_switch_off_and_turning_on_calls_set", async () => {
    const d = await renderRow(tailscaleDaemon({ status: statusOf({ enabled: false, state: "off" }) }));

    expect(screen.getByTestId("tailscale-switch")).toHaveAttribute("aria-checked", "false");
    expect(screen.getByText(/Turning this on lets devices in your tailnet reach this daemon directly/)).toBeInTheDocument();
    expect(screen.queryByTestId("tailscale-address")).toBeNull();

    await click(screen.getByTestId("tailscale-switch"));
    expect(d.setCalls()).toEqual([{ enabled: true }]);
    await waitFor(() => expect(screen.getByTestId("tailscale-switch")).toHaveAttribute("aria-checked", "true"));
  });

  it("tailscale_row_on_shows_address_and_copies_it", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", Object.assign(Object.create(navigator), { clipboard: { writeText } }));
    await renderRow(
      tailscaleDaemon({
        status: statusOf({ enabled: true, state: "on", address: "100.64.1.2:4648", ip: "100.64.1.2", hasPassword: true }),
      }),
    );

    expect(screen.getByTestId("tailscale-switch")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("tailscale-address")).toHaveTextContent("http://100.64.1.2:4648");
    expect(screen.queryByTestId("tailscale-password-warning")).toBeNull();
    expect(writeText).not.toHaveBeenCalled();

    await click(screen.getByTestId("tailscale-copy"));
    expect(writeText).toHaveBeenCalledExactlyOnceWith("http://100.64.1.2:4648");
    expect(screen.getByTestId("tailscale-copy")).toHaveTextContent("Copied");
  });

  it("tailscale_row_on_without_password_warns_and_sets_a_password", async () => {
    const d = await renderRow(
      tailscaleDaemon({
        status: statusOf({ enabled: true, state: "on", address: "100.64.1.2:4648", hasPassword: false }),
      }),
    );

    expect(screen.getByTestId("tailscale-password-warning")).toHaveTextContent(
      "No password is set: any device in your tailnet can connect and use this daemon.",
    );
    expect(screen.queryByTestId("tailscale-password-dialog")).toBeNull();

    await click(screen.getByTestId("tailscale-set-password"));
    expect(screen.getByTestId("tailscale-password-dialog")).toBeInTheDocument();
    expect(screen.getByText("Set a password")).toBeInTheDocument();

    fireEvent.change(screen.getByTestId("tailscale-password-input"), { target: { value: "correct horse battery" } });
    fireEvent.change(screen.getByTestId("tailscale-password-confirm-input"), { target: { value: "correct horse battery" } });
    await click(screen.getByTestId("tailscale-password-save"));

    expect(d.passwordCalls()).toEqual([{ password: "correct horse battery" }]);
    await waitFor(() => expect(screen.queryByTestId("tailscale-password-dialog")).toBeNull());
    // The invalidation re-reads the status: the warning is gone.
    await waitFor(() => expect(screen.queryByTestId("tailscale-password-warning")).toBeNull());
    // The typed password never renders outside the two inputs.
    expect(document.body.textContent).not.toContain("correct horse battery");
  });

  it("tailscale_row_update_daemon_when_the_rpc_is_unknown", async () => {
    const d = await renderRow(
      tailscaleDaemon({ getError: new Error("method not found: daemon.tailscale.get") }),
    );

    expect(screen.getByTestId("tailscale-update")).toHaveTextContent("Update daemon");
    expect(screen.getByText(/older than this feature: update it to manage Tailscale here/)).toBeInTheDocument();
    expect(screen.queryByTestId("tailscale-switch")).toBeNull();
    expect(d.getCalls()).toBe(1);
  });

  it("tailscale_row_read_only_over_relay_canSet_false", async () => {
    const d = await renderRow(
      tailscaleDaemon({
        status: statusOf({ enabled: true, state: "on", address: "100.64.1.2:4648", canSet: false }),
      }),
    );

    expect(screen.getByTestId("tailscale-switch")).toBeDisabled();
    expect(screen.getByTestId("tailscale-read-only")).toHaveTextContent("Change this on the daemon's machine.");

    await click(screen.getByTestId("tailscale-switch"));
    expect(d.setCalls()).toEqual([]);
  });

  it("tailscale_row_locked_main_switch_disabled", async () => {
    await renderRow(
      tailscaleDaemon({ status: statusOf({ enabled: true, state: "on", address: "100.64.1.2:4648", locked: "main" }) }),
    );

    expect(screen.getByTestId("tailscale-switch")).toBeDisabled();
    expect(screen.getByText(/already listens on all interfaces/)).toBeInTheDocument();
  });

  it("tailscale_row_turning_off_with_connections_confirms_first", async () => {
    const live = statusOf({ enabled: true, state: "on", address: "100.64.1.2:4648", connections: 2 });
    let asked = false;
    const d = await renderRow(
      tailscaleDaemon({
        status: live,
        onSet: (p) => {
          if (!p.enabled && !p.confirmed && !asked) {
            asked = true;
            return { ...live, confirmationRequired: true };
          }
          return {
            ...statusOf({ enabled: p.enabled, state: p.enabled ? "on" : "off", address: p.enabled ? "100.64.1.2:4648" : null }),
            confirmationRequired: false,
          };
        },
      }),
    );

    await click(screen.getByTestId("tailscale-switch"));
    // The first attempt changed nothing and asked for confirmation.
    expect(d.setCalls()).toEqual([{ enabled: false }]);
    expect(screen.getByTestId("tailscale-off-dialog")).toHaveTextContent("2 connections are riding the Tailscale listener");
    expect(screen.getByTestId("tailscale-off-dialog")).toHaveTextContent("turning it off will disconnect them");
    expect(screen.getByTestId("tailscale-switch")).toHaveAttribute("aria-checked", "true");

    await click(screen.getByTestId("tailscale-off-confirm"));
    expect(d.setCalls()).toEqual([{ enabled: false }, { enabled: false, confirmed: true }]);
    await waitFor(() => expect(screen.queryByTestId("tailscale-off-dialog")).toBeNull());
    await waitFor(() => expect(screen.getByTestId("tailscale-switch")).toHaveAttribute("aria-checked", "false"));
  });

  it("tailscale_row_off_confirmation_cancel_changes_nothing", async () => {
    const live = statusOf({ enabled: true, state: "on", address: "100.64.1.2:4648", connections: 1 });
    const d = await renderRow(
      tailscaleDaemon({ status: live, onSet: () => ({ ...live, confirmationRequired: true }) }),
    );

    await click(screen.getByTestId("tailscale-switch"));
    expect(screen.getByTestId("tailscale-off-dialog")).toHaveTextContent("1 connection is riding the Tailscale listener");

    await click(screen.getByTestId("tailscale-off-cancel"));
    expect(d.setCalls()).toEqual([{ enabled: false }]);
    expect(screen.queryByTestId("tailscale-off-dialog")).toBeNull();
    expect(screen.getByTestId("tailscale-switch")).toHaveAttribute("aria-checked", "true");
  });

  it("tailscale_row_toggle_refusal_shows_the_daemon_sentence", async () => {
    await renderRow(
      tailscaleDaemon({
        status: statusOf({ enabled: false, state: "unavailable", installed: true }),
        onSet: () => new Error("daemon.tailscale.set: tailscale: no tailnet address was found on this machine"),
      }),
    );

    await click(screen.getByTestId("tailscale-switch"));
    expect(screen.getByTestId("tailscale-error")).toHaveTextContent("No tailnet address was found on this machine.");
    // No optimistic state: the re-read puts the true value back.
    await waitFor(() => expect(screen.getByTestId("tailscale-switch")).toHaveAttribute("aria-checked", "false"));
  });

  it("tailscale_row_set_password_refusal_stays_in_the_dialog", async () => {
    await renderRow(
      tailscaleDaemon({
        status: statusOf({ enabled: true, state: "on", address: "100.64.1.2:4648", hasPassword: false }),
        onSetPassword: () => new Error("daemon.setPassword: daemon: the password must be at least 8 characters"),
      }),
    );

    await click(screen.getByTestId("tailscale-set-password"));
    fireEvent.change(screen.getByTestId("tailscale-password-input"), { target: { value: "short" } });
    fireEvent.change(screen.getByTestId("tailscale-password-confirm-input"), { target: { value: "short" } });
    await click(screen.getByTestId("tailscale-password-save"));

    expect(screen.getByTestId("tailscale-password-dialog")).toBeInTheDocument();
    expect(screen.getByTestId("tailscale-password-error")).toHaveTextContent("The password must be at least 8 characters.");
    expect(screen.getByTestId("tailscale-password-warning")).toBeInTheDocument();
  });
});
