import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ProvidersScreen, preloadProviderDetail } from "@/components/providers/providers-screen";
import { listSettingsSections } from "@/components/settings/settings-registry";
import "@/components/settings/plugins-section";
import { plugin as pluginFixture, PluginDaemon } from "@/test/plugin-fixtures";
import { ProviderDetail } from "@/components/providers/provider-detail";
import { ProviderRow } from "@/components/providers/provider-row";
import { ProviderIcon } from "@/components/provider-icon";
import { providerSettingsTarget, providerLabel } from "@/lib/provider-catalog";
import { parseSettingsTarget } from "@/lib/failure-class";
import { takePluginFocus } from "@/lib/plugin-focus";
import { buildProviderRows } from "@/lib/provider-rows";
import { buildProviderNav } from "@/lib/providers-view";
import type { ProviderInfo } from "@/lib/types";
import { renderWithDaemon } from "@/test/render-with-daemon";
import { FakeUsageDaemon } from "@/test/usage-test-client";

const provider: ProviderInfo = {
  id: "acme/agent", label: "Acme Agent", plugin: "acme", custom: true, kind: "cli", runner: "acp",
  pluginCommand: ["acme-agent", "--acp"], pluginEnvKeys: ["ACME_REGION"],
  secretSlots: [{ name: "token", label: "API token", required: true }, { name: "extra", label: "Extra key", required: false }],
  secrets: [{ name: "token", env: "ACME_TOKEN", set: true, fingerprint: "ab12" }],
};
function setup(over: Partial<ProviderInfo> = {}) {
  const info = { ...provider, ...over };
  const daemon = new FakeUsageDaemon([]);
  daemon.providers = { providers: [info] };
  const item = buildProviderNav({ providers: [info], accounts: [], toneOf: () => undefined })[0]!;
  renderWithDaemon(<ProviderDetail item={item} client={daemon.client} />, daemon);
  return daemon;
}

describe("plugin providers", () => {
  it("requests inactive providers in Settings and navigates a slash id", async () => {
    await preloadProviderDetail();
    const daemon = new FakeUsageDaemon([]);
    daemon.providers = { providers: [{ ...provider, inactive: true, pluginState: "disabled" }] };
    renderWithDaemon(<ProvidersScreen client={daemon.client} />, daemon);
    const row = await screen.findByTestId("provider-empty-card-acme/agent");
    expect(row).toHaveTextContent("Plugin disabled");
    expect(daemon.calls.some((call) => call.method === "provider.list" && (call.params as { includeInactive?: boolean })?.includeInactive)).toBe(true);
    expect(screen.getByRole("button", { name: /from plugin acme/ })).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("first-account-open-acme/agent"));
    await screen.findByText("Plugin ACP provider · inactive");
  });
  it("lists contributed provider ids, states and secret slots in plugin details", async () => {
    const daemon = new PluginDaemon();
    daemon.listing = { globalEnabled: true, plugins: [pluginFixture({ id: "acme", enabled: true, active: true })] };
    daemon.providers = { providers: [provider] };
    const section = listSettingsSections().find((section) => section.id === "plugins")!;
    renderWithDaemon(<>{section.render({ client: daemon.client, events: daemon.events })}</>, daemon);
    fireEvent.click(await screen.findByTestId("plugin-toggle-acme"));
    await waitFor(() => expect(screen.getByTestId("plugin-providers-acme")).toHaveTextContent("acme/agent · Acme Agent · Active"));
    expect(screen.getByTestId("plugin-providers-acme")).toHaveTextContent("API token (token) · Required");
  });
  it("keeps missing required plugin keys ahead of a successful executable health check", async () => {
    const info = { ...provider, gate: { reason: "not_signed_in" }, secrets: [] };
    const daemon = new FakeUsageDaemon([]);
    daemon.providers = { providers: [info] };
    renderWithDaemon(<ProvidersScreen client={daemon.client} />, daemon);
    expect(await screen.findByTestId("provider-empty-state-acme/agent")).toHaveTextContent("Key not set");
    expect(screen.queryByText(/CLI login$/, { selector: "a" })).toBeNull();
    expect(screen.getByTestId("first-account-open-acme/agent")).toBeInTheDocument();
  });
  it("labels slots with omitted required metadata as Optional", async () => {
    setup({ secretSlots: [{ name: "extra", label: "Extra key" }] });
    await screen.findByText("Plugin ACP provider");
    expect(screen.getByTestId("provider-secret-acme/agent-extra")).toHaveTextContent("Extra key · Optional");
  });
  it("links ownership on the list row without nesting buttons", () => {
    const items = buildProviderNav({ providers: [provider], accounts: [], toneOf: () => undefined });
    const [row] = buildProviderRows({ items, providers: [provider], health: {}, rpcFailed: new Set() });
    const select = vi.fn();
    render(<ProviderRow item={row!} onSelect={select} />);
    fireEvent.click(screen.getByRole("button", { name: /from plugin acme/ }));
    expect(takePluginFocus()).toBe("acme");
    expect(select).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("provider-list-row-acme/agent"));
    expect(select).toHaveBeenCalledWith("acme/agent");
  });
  it("shows manifest configuration, secret slot metadata and writes a password without redisplaying it", async () => {
    const daemon = setup();
    await screen.findByText("Plugin ACP provider");
    fireEvent.click(screen.getByRole("button", { name: /from plugin acme/ }));
    expect(takePluginFocus()).toBe("acme");
    expect(screen.getByText(/"acme-agent" "--acp"/)).toBeInTheDocument();
    expect(screen.getByText("ACME_REGION")).toBeInTheDocument();
    expect(screen.getByTestId("provider-secret-acme/agent-token")).toHaveTextContent("API token · RequiredSet · ••••ab12");
    expect(screen.getByTestId("provider-secret-acme/agent-extra")).toHaveTextContent("Extra key · OptionalNot set");
    fireEvent.click(screen.getByTestId("provider-secret-replace-extra"));
    expect(screen.getByTestId("provider-secret-input")).toHaveAttribute("type", "password");
    fireEvent.change(screen.getByTestId("provider-secret-input"), { target: { value: "private-test-value" } });
    await act(async () => fireEvent.click(screen.getByTestId("provider-secret-save")));
    await waitFor(() => expect(daemon.calls.filter((c) => c.method === "provider.setSecret").map((c) => c.params)).toEqual([
      { instanceId: "acme/agent", name: "extra", value: "private-test-value" },
    ]));
    await waitFor(() => expect(screen.queryByTestId("provider-secret-input")).toBeNull());
    expect(document.body.textContent).not.toContain("private-test-value");
    expect(screen.queryByText("Default model")).toBeNull();
    expect(screen.queryByText("Managed externally via CLI")).toBeNull();
    expect(screen.queryByTestId("provider-instance-editors-acme/agent")).toBeNull();
  });
  it.each(["disabled", "global_off"] as const)("shows %s as inactive and disables secret writes", async (pluginState) => {
    setup({ inactive: true, pluginState });
    await screen.findByText("Plugin ACP provider · inactive");
    expect(screen.getByTestId("plugin-provider-inactive")).toHaveTextContent(pluginState === "global_off" ? "Plugins are off" : "Plugin disabled");
    expect(screen.getByTestId("provider-secret-replace-token")).toBeDisabled();
    expect(screen.getByRole("button", { name: pluginState === "global_off" ? "Enable plugins" : "Enable plugin acme" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: pluginState === "global_off" ? "Enable plugins" : "Enable plugin acme" }));
    expect(takePluginFocus()).toBe("acme");
  });
  it("uses a generic glyph and safely round-trips a stale slash id in a settings URL", () => {
    render(<ProviderIcon provider="acme/agent" />);
    expect(screen.getByTestId("provider-glyph")).toHaveClass("lucide-blocks");
    expect(providerLabel("acme/agent", [])).toBe("acme/agent");
    expect(providerSettingsTarget("acme/agent")).toBe("settings:providers?provider=acme%2Fagent");
    expect(parseSettingsTarget(providerSettingsTarget('acme/agent"[x]'))).toEqual({ sectionId: "providers", provider: 'acme/agent"[x]' });
  });
});
