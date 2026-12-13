import { act } from "react";
import { fireEvent, screen, within } from "@testing-library/react";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { listSettingsSections } from "@/components/settings/settings-registry";
import { SectionTitleInHeaderProvider } from "@/components/settings/settings-title";
import "@/components/settings/usage-section";
import { claudeAccount, codexAccount } from "@/test/account-usage-fixtures";
import { renderWithDaemon } from "@/test/render-with-daemon";
import { FakeUsageDaemon } from "@/test/usage-test-client";

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

function usageSection() {
  const section = listSettingsSections().find((s) => s.id === "usage");
  if (!section) throw new Error("usage section did not register");
  return section;
}

function renderSection(daemon: FakeUsageDaemon, wrap: (node: React.ReactNode) => React.ReactNode = (n) => n) {
  return renderWithDaemon(<>{wrap(usageSection().render({ client: daemon.client, events: daemon.events }))}</>, daemon);
}

/** Test doubles of the two Settings containers: the in-shell layout, and the full-screen screen's framed view. */
const IN_SHELL = (node: React.ReactNode) => <div style={{ width: 640 }}>{node}</div>;
const FULL_SCREEN = (node: React.ReactNode) => (
  <SectionTitleInHeaderProvider value={true}>
    <div data-testid="framed-content-view" className="mx-auto max-w-2xl">
      {node}
    </div>
  </SectionTitleInHeaderProvider>
);
const NARROW_DETAIL = (node: React.ReactNode) => (
  <SectionTitleInHeaderProvider value={true}>
    <div data-testid="detail-page" style={{ width: 390 }}>
      {node}
    </div>
  </SectionTitleInHeaderProvider>
);

beforeEach(() => {
  vi.spyOn(document, "hasFocus").mockReturnValue(true);
});
afterEach(() => vi.restoreAllMocks());

describe("Settings -> Usage: Plan usage", () => {
  it("settings_usage_renders_every_account_returned", async () => {
    const daemon = new FakeUsageDaemon([claudeAccount(), codexAccount()]);
    renderSection(daemon);
    await flush();
    expect(screen.getByTestId("usage-report-1")).toBeInTheDocument();
    expect(screen.getByTestId("usage-report-2")).toBeInTheDocument();
  });

  it("splits Plan usage and Token usage into two tabs, defaulting to Plan usage", async () => {
    const daemon = new FakeUsageDaemon([claudeAccount()]);
    renderSection(daemon);
    await flush();
    expect(screen.getByTestId("usage-tab-plan")).toHaveAttribute("aria-selected", "true");
    expect(screen.getByTestId("usage-tab-tokens")).toHaveAttribute("aria-selected", "false");
    const plan = screen.getByTestId("settings-plan-usage");
    expect(within(plan).getByRole("heading", { name: "Plan usage" })).toBeInTheDocument();
    expect(screen.queryByTestId("settings-token-usage")).toBeNull();
    expect(screen.getByTestId("settings-section-usage")).toBeInTheDocument();

    // Switching to Token usage shows the token table with its own controls and ids.
    fireEvent.click(screen.getByTestId("usage-tab-tokens"));
    await flush();
    expect(screen.getByTestId("usage-tab-tokens")).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByTestId("settings-plan-usage")).toBeNull();
    const tokens = screen.getByTestId("settings-token-usage");
    expect(within(tokens).getByRole("heading", { name: "Token usage" })).toBeInTheDocument();
    expect(within(tokens).getByTestId("usage-refresh")).toBeInTheDocument();
    expect(screen.getByTestId("settings-usage-scope-runs")).toBeInTheDocument();
  });

  it("settings_control_is_visible_above_the_reports (labelled, in the block body)", async () => {
    const daemon = new FakeUsageDaemon([claudeAccount()]);
    renderSection(daemon);
    await flush();
    const plan = screen.getByTestId("settings-plan-usage");
    const control = within(plan).getByRole("button", { name: "Usage settings" });
    expect(control).toHaveTextContent("Settings");
    expect(control.compareDocumentPosition(screen.getByTestId("usage-report-1")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("settings_usage_controls_live_in_the_section_body_not_the_screen_header", async () => {
    const daemon = new FakeUsageDaemon([claudeAccount(), codexAccount()]);
    renderSection(daemon, FULL_SCREEN);
    await flush();
    const body = screen.getByTestId("framed-content-view");
    expect(within(body).getByRole("button", { name: "Refresh all" })).toBeInTheDocument();
    expect(within(body).getByRole("button", { name: "Usage settings" })).toBeInTheDocument();
    expect(within(body).getByRole("combobox", { name: "Account" })).toBeInTheDocument();
  });

  it.each([
    ["the in-shell container", IN_SHELL],
    ["the full-screen settings container", FULL_SCREEN],
    ["the narrow detail page", NARROW_DETAIL],
  ])("settings_usage_section_is_registered_and_renders_in %s", async (_name, wrap) => {
    const daemon = new FakeUsageDaemon([claudeAccount()]);
    renderSection(daemon, wrap);
    await flush();
    // Plan usage tab renders by default; switching tabs reveals Token usage.
    expect(screen.getByRole("heading", { name: "Plan usage" })).toBeInTheDocument();
    expect(screen.getByTestId("usage-report-1")).toBeInTheDocument();
    expect(screen.getByTestId("settings-section-usage")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("usage-tab-tokens"));
    await flush();
    expect(screen.getByRole("heading", { name: "Token usage" })).toBeInTheDocument();
  });

  it("refresh_all_forces_a_fresh_report (exactly one forced request; plain loads never force)", async () => {
    const daemon = new FakeUsageDaemon([claudeAccount()]);
    renderSection(daemon);
    await flush();
    expect(daemon.count("refresh")).toBe(0);
    daemon.onRequest = (p) =>
      p.mode === "refresh"
        ? [claudeAccount({ report: { ...claudeAccount().report!, fetchedAt: "2026-10-12T12:20:00Z", windows: [{ id: "five_hour", label: "5-hour", usedPct: 64, remainingPct: 36 }] } })]
        : undefined;
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Refresh all" }));
    });
    await flush();
    expect(daemon.count("refresh")).toBe(1);
    expect(screen.getByText("64%")).toBeInTheDocument();
  });

  it("opening Settings -> Usage sends one touch and nothing else", async () => {
    const daemon = new FakeUsageDaemon([claudeAccount()]);
    renderSection(daemon);
    await flush();
    expect(daemon.modes()).toEqual(["touch"]);
  });

  it("usage_pace_no_extra_fetch_or_routing_change", async () => {
    // The same report with and without estimates (a stale report shows none) makes the same calls: the
    // estimate is drawn from the cached report alone, and touches no fetch, routing or gate RPC.
    const callsFor = async (stale: boolean) => {
      const daemon = new FakeUsageDaemon([claudeAccount({ stale }, Date.now())]);
      const view = renderSection(daemon, NARROW_DETAIL);
      await flush();
      const paces = screen.queryAllByTestId("usage-window-pace").map((p) => p.textContent);
      view.unmount();
      return { paces, modes: daemon.modes(), methods: daemon.calls.map((c) => c.method) };
    };
    const withPace = await callsFor(false);
    const without = await callsFor(true);
    expect(withPace.paces).toEqual([
      "Estimate: on track · sampled 3m ago",
      "Estimate: tight by reset · sampled 3m ago",
    ]);
    expect(without.paces).toEqual([]);
    expect(withPace.modes).toEqual(["touch"]);
    expect(withPace.methods).toEqual(without.methods);
  });

  it("asks_to_update_a_daemon_without_account_usage_and_never_calls_it_again", async () => {
    const daemon = new FakeUsageDaemon([]);
    daemon.makeOld();
    renderSection(daemon);
    await flush();
    expect(screen.getByTestId("usage-unavailable")).toHaveTextContent("Update the daemon to see plan usage");
    expect(daemon.requests).toHaveLength(1);
    expect(screen.queryByRole("button", { name: "Refresh all" })).not.toBeInTheDocument();
  });

  it("polling disabled shows the disabled message in the block", async () => {
    const daemon = new FakeUsageDaemon([]);
    daemon.enabled = false;
    renderSection(daemon);
    await flush();
    expect(within(screen.getByTestId("settings-plan-usage")).getByTestId("usage-disabled")).toBeInTheDocument();
  });

  it("a section with no client makes no account.usage call", async () => {
    const daemon = new FakeUsageDaemon([claudeAccount()]);
    render(<>{usageSection().render({ client: null, events: null })}</>);
    await flush();
    expect(daemon.requests).toHaveLength(0);
  });
});
