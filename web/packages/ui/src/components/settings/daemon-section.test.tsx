import { act } from "react";
import type { ReactElement } from "react";
import { cleanup, render, screen, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import type { WsClient } from "@/lib/ws-client";

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

afterEach(() => {
  vi.resetModules();
  vi.restoreAllMocks();
  vi.doUnmock("@/lib/platform");
});

/** The section also mounts the paired-devices group, whose hooks need the app's query provider and a client: this one answers an empty device list (no relay assertions here). */
function withDaemonQueryClient(ui: ReactElement) {
  const relayClient = {
    call: async (method: string) => {
      if (method === "relay.device.list") return { devices: [], window: null };
      throw new Error("method not found: " + method);
    },
  } as unknown as WsClient;
  return (
    <DaemonQueryProvider queryClient={createQueryClient()} client={relayClient} events={null}>
      {ui}
    </DaemonQueryProvider>
  );
}

function baseStatus(overrides: Partial<Record<string, unknown>> = {}) {
  return {
    platform: "macos",
    reachable: true,
    daemonVersion: "0.7.0",
    appVersion: "0.7.0",
    comparison: "same",
    managedState: "managed",
    pid: 123,
    installedPath: "/tmp/smind/bin/smind",
    logPath: "/tmp/smind/smind.log",
    binaryInstalled: true,
    localService: "smind",
    portOccupied: false,
    wslDaemonSuspected: false,
    gitFound: null,
    prerequisiteMessage: null,
    ...overrides,
  };
}

async function renderSection(desktopApi: Record<string, unknown>) {
  vi.doMock("@/lib/platform", () => ({
    isDesktop: true,
    desktop: {
      onDaemonProgress: () => () => {},
      daemonInstall: vi.fn(),
      daemonUpdate: vi.fn(),
      daemonRestart: vi.fn(),
      takeOverDaemon: vi.fn(),
      getCurrentConnection: vi.fn(() =>
        Promise.resolve({ id: "local", kind: "local", label: "Local", baseUrl: "http://127.0.0.1:4648" }),
      ),
      ...desktopApi,
    },
  }));
  const { DaemonSettingsBody } = await import("@/components/settings/daemon-section");
  render(withDaemonQueryClient(<DaemonSettingsBody />));
  await flush();
  const platform = await import("@/lib/platform");
  return platform.desktop;
}

describe("daemon-section registration", () => {
  it("pair_web_daemon_section_registered_in_browser", async () => {
    vi.doMock("@/lib/platform", () => ({ isDesktop: false, desktop: {} }));
    const { DaemonSettingsBody } = await import("@/components/settings/daemon-section");
    render(withDaemonQueryClient(<DaemonSettingsBody />));
    await flush();
    expect(screen.getByRole("button", { name: "Pair a web browser" })).toBeInTheDocument();
    expect(screen.queryByTestId("daemon-restart")).toBeNull();
    expect(screen.queryByTestId("daemon-install")).toBeNull();
  });
});

describe("daemon-section (desktop build)", () => {
  it("shows status/version/managed and offers Restart when managed and up to date", async () => {
    await renderSection({ daemonStatus: () => Promise.resolve(baseStatus()) });

    expect(screen.getByTestId("daemon-reachable")).toHaveTextContent("Running");
    expect(screen.getByTestId("daemon-version")).toHaveTextContent("0.7.0");
    expect(screen.getByTestId("daemon-managed-state")).toHaveTextContent("Managed by this app");
    expect(screen.getByTestId("daemon-log-path")).toHaveTextContent("/tmp/smind/smind.log");
    expect(screen.getByTestId("daemon-restart")).toBeInTheDocument();
    expect(screen.queryByTestId("daemon-update")).not.toBeInTheDocument();
    expect(screen.queryByTestId("daemon-install")).not.toBeInTheDocument();
  });

  it("ui_cleanup_b2_daemon_gap_is_six", async () => {
    await renderSection({ daemonStatus: () => Promise.resolve(baseStatus()) });
    const root = screen.getByTestId("settings-section-daemon");
    expect(root.className).toContain("gap-6");
    expect(root.className).not.toContain("gap-3");
  });

  it("ui_cleanup_b2_long_value_rows_wrap", async () => {
    // The Log file row's path is the one unbounded value in this section: it
    // must sit under the label and break, never in a shrink-0 control box.
    const rows = [
      { name: "long log path", status: baseStatus({ logPath: "/var/folders/zw/smind/very/long/log/path".repeat(4) }) },
      { name: "missing log path", status: baseStatus({ logPath: null }) },
    ];
    for (const { name, status } of rows) {
      cleanup();
      vi.resetModules();
      await renderSection({ daemonStatus: vi.fn(() => Promise.resolve(status)) });

      const path = screen.getByTestId("daemon-log-path");
      expect(path.className, name).toContain("break-all");
      expect(path.className, name).toContain("min-w-0");
      expect(path.className, name).toContain("font-mono");
      expect(path.closest(".shrink-0"), name).toBeNull();
      expect(path, name).toHaveTextContent(String(status.logPath ?? "—"));
    }
  });

  it("offers Update & restart when managed and older", async () => {
    await renderSection({ daemonStatus: () => Promise.resolve(baseStatus({ comparison: "older", daemonVersion: "0.6.0" })) });
    expect(screen.getByTestId("daemon-update")).toBeInTheDocument();
    expect(screen.getByTestId("daemon-restart")).toBeInTheDocument();
  });

  it("disables Restart (but not Update) after a bare take-over with no managed binary installed", async () => {
    // The exact scenario the binary_installed precondition guards
    // against: take-over records the adopted pid as "managed" before any
    // Install/Update ever ran, so there is no managed binary on disk yet.
    const daemonRestart = vi.fn();
    await renderSection({
      daemonStatus: () => Promise.resolve(baseStatus({ binaryInstalled: false, comparison: "older", daemonVersion: "0.6.0" })),
      daemonRestart,
    });

    const restart = screen.getByTestId("daemon-restart");
    expect(restart).toBeInTheDocument();
    expect(restart).toBeDisabled();
    expect(screen.getByTestId("daemon-update")).not.toBeDisabled();

    fireEvent.click(restart);
    await flush();
    expect(daemonRestart).not.toHaveBeenCalled();
  });

  it("offers Install when not running", async () => {
    await renderSection({ daemonStatus: () => Promise.resolve(baseStatus({ managedState: "notRunning", reachable: false, daemonVersion: null })) });
    expect(screen.getByTestId("daemon-reachable")).toHaveTextContent("Not running");
    expect(screen.getByTestId("daemon-install")).toBeInTheDocument();
    expect(screen.queryByTestId("daemon-restart")).not.toBeInTheDocument();
  });

  it("offers take-over with a confirmation step when unmanaged, and never restart/install", async () => {
    const takeOverDaemon = vi.fn(() => Promise.resolve(baseStatus()));
    await renderSection({ daemonStatus: () => Promise.resolve(baseStatus({ managedState: "unmanaged" })), takeOverDaemon });

    expect(screen.getByTestId("daemon-managed-state")).toHaveTextContent("not managed by the app");
    expect(screen.queryByTestId("daemon-restart")).not.toBeInTheDocument();
    expect(screen.queryByTestId("daemon-install")).not.toBeInTheDocument();
    expect(screen.getByTestId("daemon-take-over")).toBeInTheDocument();
    expect(screen.queryByTestId("daemon-take-over-confirm")).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("daemon-take-over"));
    await flush();
    expect(screen.getByTestId("daemon-take-over-confirm")).toBeInTheDocument();
    expect(takeOverDaemon).not.toHaveBeenCalled();

    fireEvent.click(screen.getByTestId("daemon-take-over-confirm"));
    await flush();
    expect(takeOverDaemon).toHaveBeenCalled();
  });

  it("daemon-section-restart-and-take-over-apply-the-returned-status (#1057)", async () => {
    // Restart on a managed daemon: one daemon_restart, and the section shows what it returned.
    const daemonRestart = vi.fn(() => Promise.resolve(baseStatus({ daemonVersion: "0.7.1" })));
    const daemonStatus = vi.fn(() => Promise.resolve(baseStatus()));
    await renderSection({ daemonStatus, daemonRestart });
    fireEvent.click(screen.getByTestId("daemon-restart"));
    await flush();
    expect(daemonRestart).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("daemon-version")).toHaveTextContent("0.7.1");
    expect(screen.queryByTestId("daemon-error")).not.toBeInTheDocument();

    // Take-over of an unmanaged daemon: after confirming, the adopted daemon reads as managed and offers Restart.
    cleanup();
    vi.resetModules();
    const takeOverDaemon = vi.fn(() => Promise.resolve(baseStatus()));
    await renderSection({ daemonStatus: () => Promise.resolve(baseStatus({ managedState: "unmanaged" })), takeOverDaemon });
    fireEvent.click(screen.getByTestId("daemon-take-over"));
    await flush();
    fireEvent.click(screen.getByTestId("daemon-take-over-confirm"));
    await flush();
    expect(takeOverDaemon).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("daemon-managed-state")).toHaveTextContent("Managed by this app");
    expect(screen.queryByTestId("daemon-take-over")).not.toBeInTheDocument();
    expect(screen.getByTestId("daemon-restart")).toBeInTheDocument();
  });

  it("cancelling take-over confirmation never calls takeOverDaemon", async () => {
    const takeOverDaemon = vi.fn();
    await renderSection({ daemonStatus: () => Promise.resolve(baseStatus({ managedState: "unmanaged" })), takeOverDaemon });

    fireEvent.click(screen.getByTestId("daemon-take-over"));
    await flush();
    fireEvent.click(screen.getByTestId("daemon-take-over-cancel"));
    await flush();

    expect(screen.getByTestId("daemon-take-over")).toBeInTheDocument();
    expect(takeOverDaemon).not.toHaveBeenCalled();
  });

  it("shows the unsupported message and no action buttons on an unsupported platform", async () => {
    await renderSection({ daemonStatus: () => Promise.resolve(baseStatus({ platform: "unsupported", managedState: "notRunning", reachable: false })) });

    const unsupported = screen.getByTestId("daemon-unsupported");
    expect(unsupported).toBeInTheDocument();
    // Unsupported now means "not Windows and not macOS" -- the message
    // must not point at WSL2 any more.
    expect(unsupported).toHaveTextContent("Windows and macOS only");
    expect(unsupported.textContent).not.toMatch(/WSL2/);
    expect(screen.queryByTestId("daemon-install")).not.toBeInTheDocument();
    expect(screen.queryByTestId("daemon-restart")).not.toBeInTheDocument();
  });

  it("shows Windows paths as returned and the prerequisite notice when git is missing", async () => {
    await renderSection({
      daemonStatus: () =>
        Promise.resolve(
          baseStatus({
            platform: "windows",
            installedPath: "C:\\Users\\test\\AppData\\Local\\smind\\bin\\smind.exe",
            logPath: "C:\\Users\\test\\AppData\\Local\\smind\\smind.log",
            gitFound: false,
            prerequisiteMessage: "Git for Windows was not found. Worktrees need git, and setup scripts need its sh. Install Git for Windows and restart smind.",
          }),
        ),
    });

    expect(screen.getByTestId("daemon-log-path")).toHaveTextContent("C:\\Users\\test\\AppData\\Local\\smind\\smind.log");
    expect(screen.getByTestId("daemon-prerequisite")).toHaveTextContent("Git for Windows was not found");
    expect(screen.queryByTestId("daemon-wsl-notice")).not.toBeInTheDocument();
  });

  it("hides take over and explains the situation when a WSL daemon is suspected", async () => {
    const takeOverDaemon = vi.fn();
    await renderSection({
      daemonStatus: () => Promise.resolve(baseStatus({ platform: "windows", managedState: "unmanaged", wslDaemonSuspected: true })),
      takeOverDaemon,
    });

    const notice = screen.getByTestId("daemon-wsl-notice");
    expect(notice).toHaveTextContent("A daemon that this app did not start is answering on this port");
    expect(notice).toHaveTextContent("not migrated");
    expect(screen.queryByTestId("daemon-take-over")).not.toBeInTheDocument();
    expect(screen.queryByTestId("daemon-take-over-confirm")).not.toBeInTheDocument();
    expect(takeOverDaemon).not.toHaveBeenCalled();
  });

  it("still offers take over for an unmanaged native smind.exe on Windows", async () => {
    await renderSection({
      daemonStatus: () => Promise.resolve(baseStatus({ platform: "windows", managedState: "unmanaged", wslDaemonSuspected: false })),
    });

    expect(screen.getByTestId("daemon-take-over")).toBeInTheDocument();
  });

  it("a progress event updates the shown stage text while an action is busy", async () => {
    const state: { progressCb: ((p: { stage: string; message: string }) => void) | undefined; resolveInstall: (() => void) | undefined } = {
      progressCb: undefined,
      resolveInstall: undefined,
    };
    vi.doMock("@/lib/platform", () => ({
      isDesktop: true,
      desktop: {
        daemonStatus: () => Promise.resolve(baseStatus({ managedState: "notRunning", reachable: false })),
        onDaemonProgress: (cb: (p: { stage: string; message: string }) => void) => {
          state.progressCb = cb;
          return () => {};
        },
        daemonInstall: () => new Promise<unknown>((resolve) => { state.resolveInstall = () => resolve(baseStatus()); }),
        getCurrentConnection: vi.fn(() =>
          Promise.resolve({ id: "local", kind: "local", label: "Local", baseUrl: "http://127.0.0.1:4648" }),
        ),
      },
    }));
    const { DaemonSettingsBody } = await import("@/components/settings/daemon-section");
    render(withDaemonQueryClient(<DaemonSettingsBody />));
    await flush();

    fireEvent.click(screen.getByTestId("daemon-install"));
    await flush();
    state.progressCb?.({ stage: "downloading", message: "Downloading the daemon release…" });
    await flush();

    expect(screen.getByTestId("daemon-progress")).toHaveTextContent("Downloading the daemon release…");
    state.resolveInstall?.();
    await flush();
  });

  it("fetches daemon_status exactly once on mount, never polling", async () => {
    // Each daemon_status call probes the daemon and the port owner
    // (daemon_manager.rs), so a polling loop here would keep churning;
    // Settings sections mount once and stay mounted, so extra time
    // passing (simulated by repeated flushes) must never trigger a
    // second fetch.
    const daemonStatus = vi.fn(() => Promise.resolve(baseStatus()));
    await renderSection({ daemonStatus });
    await flush();
    await flush();
    await flush();
    expect(daemonStatus).toHaveBeenCalledTimes(1);
  });

  it("surfaces an install error verbatim", async () => {
    await renderSection({
      daemonStatus: () => Promise.resolve(baseStatus({ managedState: "notRunning", reachable: false })),
      daemonInstall: () => Promise.reject(new Error("no published release for version")),
    });

    fireEvent.click(screen.getByTestId("daemon-install"));
    await flush();

    expect(screen.getByTestId("daemon-error")).toHaveTextContent("no published release for version");
  });

  it("re-reads the live status after a failed restart instead of keeping the stale Running state", async () => {
    const daemonStatus = vi
      .fn()
      .mockResolvedValueOnce(baseStatus())
      .mockResolvedValue(baseStatus({ reachable: false, managedState: "notRunning", pid: null }));
    await renderSection({ daemonStatus, daemonRestart: vi.fn().mockRejectedValue(new Error("daemon failed to start after retry: boom")) });
    expect(screen.getByTestId("daemon-reachable")).toHaveTextContent("Running");

    fireEvent.click(screen.getByTestId("daemon-restart"));
    await flush();
    await flush();

    expect(daemonStatus).toHaveBeenCalledTimes(2);
    expect(screen.getByTestId("daemon-reachable")).toHaveTextContent("Not running");
  });

  it("shows managed-by-service and hides Take over for a service-managed daemon", async () => {
    await renderSection({
      daemonStatus: () => Promise.resolve(baseStatus({ managedState: "unmanaged", managedBy: "systemd", comparison: "older" })),
    });

    expect(screen.getByTestId("daemon-managed-state")).toHaveTextContent("Managed by systemd");
    expect(screen.getByTestId("daemon-service-notice")).toHaveTextContent("smind service");
    expect(screen.queryByTestId("daemon-take-over")).not.toBeInTheDocument();
    expect(screen.queryByTestId("daemon-install")).not.toBeInTheDocument();
    expect(screen.queryByTestId("daemon-restart")).not.toBeInTheDocument();
    expect(screen.queryByTestId("daemon-update")).not.toBeInTheDocument();
  });

  it("names Docker for a containerised daemon and does not advise `smind service`", async () => {
    await renderSection({
      daemonStatus: () => Promise.resolve(baseStatus({ managedState: "unmanaged", managedBy: "docker", comparison: "older" })),
    });

    expect(screen.getByTestId("daemon-managed-state")).toHaveTextContent("Managed by Docker");
    expect(screen.getByTestId("daemon-service-notice")).toHaveTextContent("Docker container");
    expect(screen.getByTestId("daemon-service-notice")).not.toHaveTextContent("smind service");
    expect(screen.queryByTestId("daemon-take-over")).not.toBeInTheDocument();
  });

  it("names Task Scheduler for a Windows service-managed daemon", async () => {
    await renderSection({
      daemonStatus: () => Promise.resolve(baseStatus({ platform: "windows", managedState: "unmanaged", managedBy: "taskscheduler" })),
    });
    expect(screen.getByTestId("daemon-managed-state")).toHaveTextContent("Managed by Task Scheduler");
    expect(screen.queryByTestId("daemon-take-over")).not.toBeInTheDocument();
  });
});

describe("daemon-section with manageLocalDaemon=false (ADR-0031 D7)", () => {
  const OFF = { onboardingCompleted: true, manageLocalDaemon: false, notificationsOn: null, notifyPermission: true, notifyQuestion: true, notifyFailure: true };

  it("with manageLocalDaemon=false the daemon section disables install/update/restart/take-over", async () => {
    const scenarios: Array<{ status: Record<string, unknown>; testids: string[] }> = [
      { status: baseStatus({ managedState: "notRunning", reachable: false }), testids: ["daemon-install"] },
      { status: baseStatus({ managedState: "managed", comparison: "older" }), testids: ["daemon-update", "daemon-restart"] },
      { status: baseStatus({ managedState: "unmanaged" }), testids: ["daemon-take-over"] },
    ];
    for (const { status, testids } of scenarios) {
      cleanup();
      vi.resetModules();
      const desktop = await renderSection({
        daemonStatus: vi.fn(() => Promise.resolve(status)),
        appSettingsGet: vi.fn(() => Promise.resolve(OFF)),
        appSettingsSet: vi.fn((patch: object) => Promise.resolve({ ...OFF, ...patch })),
      });
      for (const id of testids) expect(screen.getByTestId(id)).toBeDisabled();
      expect(screen.getByTestId("daemon-manage-off")).toHaveTextContent(/not managing a daemon/i);
      // Status stays visible, read-only.
      expect(screen.getByTestId("daemon-reachable")).toBeInTheDocument();
      fireEvent.click(screen.getByTestId(testids[0]));
      await flush();
      expect(desktop.daemonInstall).not.toHaveBeenCalled();
      expect(desktop.daemonUpdate).not.toHaveBeenCalled();
      expect(desktop.daemonRestart).not.toHaveBeenCalled();
      expect(desktop.takeOverDaemon).not.toHaveBeenCalled();
    }
  });

  it("Enable app-managed daemon persists the setting and re-enables the actions", async () => {
    const desktop = await renderSection({
      daemonStatus: vi.fn(() => Promise.resolve(baseStatus({ managedState: "notRunning", reachable: false }))),
      appSettingsGet: vi.fn(() => Promise.resolve(OFF)),
      appSettingsSet: vi.fn((patch: object) => Promise.resolve({ ...OFF, ...patch })),
    });
    expect(screen.getByTestId("daemon-install")).toBeDisabled();
    fireEvent.click(screen.getByTestId("daemon-enable-managed"));
    await flush();

    expect(desktop.appSettingsSet).toHaveBeenCalledWith({ manageLocalDaemon: true });
    expect(screen.queryByTestId("daemon-manage-off")).not.toBeInTheDocument();
    expect(screen.getByTestId("daemon-install")).toBeEnabled();
    expect(desktop.daemonInstall).not.toHaveBeenCalled();
  });

  it("keeps the actions enabled while managing, and when the settings read fails", async () => {
    await renderSection({
      daemonStatus: vi.fn(() => Promise.resolve(baseStatus({ managedState: "notRunning", reachable: false }))),
      appSettingsGet: vi.fn(() => Promise.reject(new Error("no such command"))),
    });
    expect(screen.getByTestId("daemon-install")).toBeEnabled();
    expect(screen.queryByTestId("daemon-manage-off")).not.toBeInTheDocument();
  });

  it("offers Run setup again, labelled Finish setup while onboarding is pending", async () => {
    await renderSection({
      daemonStatus: vi.fn(() => Promise.resolve(baseStatus())),
      appSettingsGet: vi.fn(() => Promise.resolve({ onboardingCompleted: false, manageLocalDaemon: false, notificationsOn: null, notifyPermission: true, notifyQuestion: true, notifyFailure: true })),
    });
    expect(screen.getByTestId("connection-run-setup")).toHaveTextContent("Finish setup");
  });
});
