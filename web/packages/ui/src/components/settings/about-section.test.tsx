import { act } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { AppUpdateCheckStatus, AppUpdateController, AppUpdateState } from "@/lib/app-update";
import { FakeWsClient } from "@/test/fake-ws-client";

let desktopFlag = false;
const desktopMock = {
  getCurrentConnection: vi.fn(),
  connectionVersion: vi.fn(),
  daemonStatus: vi.fn(),
  openExternal: vi.fn(),
  appUpdateCheck: vi.fn(),
  appUpdateInstall: vi.fn(),
  onAppUpdateCheckRequested: vi.fn(() => () => {}),
  onAppUpdateProgress: vi.fn(() => () => {}),
};

vi.mock("@/lib/platform", async (orig) => {
  const actual = await orig<typeof import("@/lib/platform")>();
  return {
    ...actual,
    get isDesktop() {
      return desktopFlag;
    },
    desktop: new Proxy(actual.desktop, {
      get(_target, prop) {
        if (prop in desktopMock) return desktopMock[prop as keyof typeof desktopMock];
        return actual.desktop[prop as keyof typeof actual.desktop];
      },
    }),
  };
});

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 6; i++) await Promise.resolve();
  });
}

function makeController(overrides: {
  state?: AppUpdateState;
  checkStatus?: AppUpdateCheckStatus;
  checkForUpdates?: () => void;
  reopen?: () => void;
} = {}): AppUpdateController {
  return {
    state: overrides.state ?? { stage: "idle" },
    checkStatus: overrides.checkStatus ?? { status: "idle" },
    checkForUpdates: overrides.checkForUpdates ?? vi.fn(),
    confirm: vi.fn(),
    dismiss: vi.fn(),
    reopen: overrides.reopen ?? vi.fn(),
  };
}

describe("Settings -> About", () => {
  beforeEach(() => {
    desktopFlag = false;
    vi.clearAllMocks();
    desktopMock.getCurrentConnection.mockResolvedValue({ id: "local", kind: "local", label: "This Mac", baseUrl: "http://127.0.0.1:4648" });
    desktopMock.connectionVersion.mockResolvedValue({ appVersion: "0.25.0", daemonVersion: "0.25.0", comparison: "same", managedBy: null });
    desktopMock.daemonStatus.mockResolvedValue({ managedState: "managed" });
    desktopMock.openExternal.mockResolvedValue(undefined);
  });

  afterEach(() => {
    desktopFlag = false;
  });

  it("web build shows connected daemon version and release notes link, with no App row or update controls", async () => {
    desktopFlag = false;
    const { AboutSection } = await import("@/components/settings/about-section");
    const client = new FakeWsClient();
    render(<AboutSection client={client as never} appUpdate={makeController()} />);
    client.nth("daemon.info").resolve({ version: "0.25.0" });
    await flush();

    expect(screen.queryByTestId("about-app-version-row")).toBeNull();
    expect(screen.queryByTestId("about-updates-group")).toBeNull();
    expect(screen.getByTestId("about-daemon-version")).toHaveTextContent("v0.25.0");
    expect(screen.queryByTestId("about-version-skew")).toBeNull();

    const link = screen.getByTestId("about-release-notes");
    expect(link).toHaveAttribute("href", "https://github.com/spacingmind/smind/releases");
    expect(link).toHaveAttribute("target", "_blank");
  });

  it("desktop build shows app and daemon versions with no skew note when they match", async () => {
    desktopFlag = true;
    const { AboutSection } = await import("@/components/settings/about-section");
    const client = new FakeWsClient();
    render(<AboutSection client={client as never} appUpdate={makeController()} />);
    await flush();

    expect(screen.getByTestId("about-app-version")).toHaveTextContent("v0.25.0");
    expect(screen.getByTestId("about-daemon-version")).toHaveTextContent("v0.25.0");
    expect(screen.queryByTestId("about-version-skew")).toBeNull();
  });

  it("desktop build shows a skew note when the connected daemon is older than the app", async () => {
    desktopFlag = true;
    desktopMock.connectionVersion.mockResolvedValue({ appVersion: "0.25.0", daemonVersion: "0.24.0", comparison: "older", managedBy: null });
    const { AboutSection } = await import("@/components/settings/about-section");
    const client = new FakeWsClient();
    render(<AboutSection client={client as never} appUpdate={makeController()} />);
    await flush();

    expect(screen.getByTestId("about-app-version")).toHaveTextContent("v0.25.0");
    expect(screen.getByTestId("about-daemon-version")).toHaveTextContent("v0.24.0");
    expect(screen.getByTestId("about-version-skew")).toHaveTextContent("Daemon v0.24.0 is older than this app (v0.25.0).");
  });

  it("desktop build shows a skew note when the connected daemon is newer than the app", async () => {
    desktopFlag = true;
    desktopMock.connectionVersion.mockResolvedValue({ appVersion: "0.24.0", daemonVersion: "0.25.0", comparison: "newer", managedBy: null });
    const { AboutSection } = await import("@/components/settings/about-section");
    const client = new FakeWsClient();
    render(<AboutSection client={client as never} appUpdate={makeController()} />);
    await flush();

    expect(screen.getByTestId("about-version-skew")).toHaveTextContent("Daemon v0.25.0 is newer than this app (v0.24.0).");
  });

  it("desktop updates row: idle Check triggers checkForUpdates; Checking disables the button", async () => {
    desktopFlag = true;
    const { AboutSection } = await import("@/components/settings/about-section");
    const checkForUpdates = vi.fn();
    const client = new FakeWsClient();
    const { rerender } = render(<AboutSection client={client as never} appUpdate={makeController({ checkForUpdates })} />);
    await flush();

    const checkBtn = screen.getByTestId("about-check-updates");
    expect(checkBtn).toHaveTextContent("Check");
    expect(checkBtn).not.toBeDisabled();
    fireEvent.click(checkBtn);
    expect(checkForUpdates).toHaveBeenCalledTimes(1);

    rerender(<AboutSection client={client as never} appUpdate={makeController({ checkStatus: { status: "checking" } })} />);
    expect(screen.getByTestId("about-updates-row")).toHaveTextContent("Checking…");
    expect(screen.getByTestId("about-check-updates")).toBeDisabled();
  });

  it("desktop updates row: Up to date state", async () => {
    desktopFlag = true;
    const { AboutSection } = await import("@/components/settings/about-section");
    const client = new FakeWsClient();
    render(<AboutSection client={client as never} appUpdate={makeController({ checkStatus: { status: "upToDate", currentVersion: "0.25.0" } })} />);
    await flush();

    expect(screen.getByTestId("about-update-status")).toHaveTextContent("Up to date");
    expect(screen.getByTestId("about-check-updates")).not.toBeDisabled();
  });

  it("desktop updates row: Update available shows version and Update opens the existing update dialog (no direct install)", async () => {
    desktopFlag = true;
    const { AboutSection } = await import("@/components/settings/about-section");
    const reopen = vi.fn();
    const info = { version: "0.26.0", currentVersion: "0.25.0", notes: "New stuff", date: "2026-12-10" };
    const client = new FakeWsClient();
    render(
      <AboutSection
        client={client as never}
        appUpdate={makeController({
          state: { stage: "idle", available: info },
          checkStatus: { status: "available", info },
          reopen,
        })}
      />,
    );
    await flush();

    expect(screen.getByTestId("about-update-status")).toHaveTextContent("Update available: v0.26.0");
    fireEvent.click(screen.getByTestId("about-update-open"));
    expect(reopen).toHaveBeenCalledTimes(1);
    expect(desktopMock.appUpdateInstall).not.toHaveBeenCalled();
  });

  it("desktop updates row: error state renders alert and keeps Check retryable", async () => {
    desktopFlag = true;
    const { AboutSection } = await import("@/components/settings/about-section");
    const checkForUpdates = vi.fn();
    const client = new FakeWsClient();
    render(
      <AboutSection
        client={client as never}
        appUpdate={makeController({
          checkStatus: { status: "error", message: "network unreachable" },
          checkForUpdates,
        })}
      />,
    );
    await flush();

    const err = screen.getByTestId("about-update-error");
    expect(err).toHaveAttribute("role", "alert");
    expect(err).toHaveTextContent("network unreachable");
    fireEvent.click(screen.getByTestId("about-check-updates"));
    expect(checkForUpdates).toHaveBeenCalledTimes(1);
  });

  it("desktop release notes link opens externally via desktop.openExternal", async () => {
    desktopFlag = true;
    const { AboutSection } = await import("@/components/settings/about-section");
    const client = new FakeWsClient();
    render(<AboutSection client={client as never} appUpdate={makeController()} />);
    await flush();

    fireEvent.click(screen.getByTestId("about-release-notes"));
    expect(desktopMock.openExternal).toHaveBeenCalledWith("https://github.com/spacingmind/smind/releases");
  });

  it("wires useAppUpdate through About: checking -> available -> Update opens DesktopUpdateDialogView (never calls install)", async () => {
    desktopFlag = true;
    const { AboutSection } = await import("@/components/settings/about-section");
    const { useAppUpdate } = await import("@/lib/app-update");
    const { DesktopUpdateDialogView } = await import("@/components/desktop-update-dialog");

    let resolveCheck!: (v: unknown) => void;
    // First call is launch check (upToDate), second is manual Check from About.
    desktopMock.appUpdateCheck
      .mockResolvedValueOnce({ kind: "upToDate", currentVersion: "0.25.0" })
      .mockImplementationOnce(() => new Promise((r) => { resolveCheck = r; }));

    const client = new FakeWsClient();
    function Harness() {
      const update = useAppUpdate();
      return (
        <>
          <AboutSection client={client as never} appUpdate={update} />
          <DesktopUpdateDialogView update={update} />
        </>
      );
    }
    render(<Harness />);
    await flush();

    // Launch check resolved upToDate.
    expect(screen.getByTestId("about-update-status")).toHaveTextContent("Up to date");

    // Manual Check transitions to Checking…
    fireEvent.click(screen.getByTestId("about-check-updates"));
    expect(screen.getByTestId("about-updates-row")).toHaveTextContent("Checking…");
    expect(screen.getByTestId("about-check-updates")).toBeDisabled();

    // Resolving as available shows inline "Update available: v0.26.0" without popping dialog yet.
    await act(async () => {
      resolveCheck({ kind: "available", version: "0.26.0", currentVersion: "0.25.0", notes: "Fixes", date: null });
      await Promise.resolve();
    });
    expect(screen.getByTestId("about-update-status")).toHaveTextContent("Update available: v0.26.0");
    expect(screen.queryByTestId("desktop-update-dialog")).toBeNull();

    // Clicking Update opens the existing DesktopUpdateDialogView and never runs install.
    fireEvent.click(screen.getByTestId("about-update-open"));
    expect(screen.getByTestId("desktop-update-dialog")).toBeInTheDocument();
    expect(desktopMock.appUpdateInstall).not.toHaveBeenCalled();
  });

  it("wires useAppUpdate through About: failed Check surfaces the error inline", async () => {
    desktopFlag = true;
    const { AboutSection } = await import("@/components/settings/about-section");
    const { useAppUpdate } = await import("@/lib/app-update");

    desktopMock.appUpdateCheck
      .mockResolvedValueOnce({ kind: "upToDate", currentVersion: "0.25.0" })
      .mockRejectedValueOnce(new Error("release server 503"));

    const client = new FakeWsClient();
    function Harness() {
      const update = useAppUpdate();
      return <AboutSection client={client as never} appUpdate={update} />;
    }
    render(<Harness />);
    await flush();

    fireEvent.click(screen.getByTestId("about-check-updates"));
    await flush();

    expect(screen.getByTestId("about-update-error")).toHaveTextContent("release server 503");
    expect(screen.getByTestId("about-check-updates")).not.toBeDisabled();
  });
});
