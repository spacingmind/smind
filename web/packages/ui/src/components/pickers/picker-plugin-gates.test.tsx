import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ProviderModelPicker } from "@/components/pickers/provider-model-picker";
import { GateActionBridge } from "@/components/gate-action-bridge";
import { buildBrowserProviders } from "@/lib/model-browser";
import { openFailureSettings, parseSettingsTarget } from "@/lib/failure-class";
import { takePluginFocus } from "@/lib/plugin-focus";
import type { ProviderGate, ProviderInfo } from "@/lib/types";
import { FakeUsageDaemon } from "@/test/usage-test-client";
import { renderWithDaemon } from "@/test/render-with-daemon";

vi.mock("@/hooks/use-mobile", () => ({ useIsMobile: () => true }));
const plugin: ProviderInfo = { id: "acme/agent", label: "Acme Agent", plugin: "acme", models: [{ id: "fast", label: "Fast" }] };
function picker(info: ProviderInfo | null, gate?: ProviderGate, withBridge = false, gatesBlock = true) {
  const onSelect = vi.fn();
  const onOpenProviderSettings = vi.fn();
  const element = <ProviderModelPicker
    providers={buildBrowserProviders(info ? [{ ...info, gate }] : [], {})}
    selectedProvider="acme/agent" selectedModel="" boundProvider={null} disabled={false}
    onSelect={onSelect} onOpenProviderSettings={onOpenProviderSettings} gatesBlock={gatesBlock}
  />;
  if (withBridge) renderWithDaemon(<><GateActionBridge />{element}</>, new FakeUsageDaemon([]));
  else render(element);
  return { onSelect, onOpenProviderSettings };
}
const open = () => fireEvent.click(screen.getByTestId("composer-model-picker"));

describe("plugin picker gates", () => {
  it("shows non-link owner badges on provider and model rows", () => {
    const providers = buildBrowserProviders([plugin, { id: "glm", label: "GLM" }], {});
    render(<ProviderModelPicker providers={providers} selectedProvider="acme/agent" selectedModel="" boundProvider={null} disabled={false} onSelect={vi.fn()} />);
    open();
    expect(screen.getAllByText("from acme").length).toBeGreaterThan(0);
    fireEvent.click(screen.getByTestId("model-picker-back"));
    expect(within(screen.getByTestId("model-provider-acme/agent")).getByText("from acme")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /from plugin acme/ })).toBeNull();
  });
  it("blocks selection and bridges enable_plugin to focused plugin settings", () => {
    const action = { kind: "enable_plugin", target: "settings:plugins?plugin=acme", label: "Enable plugin acme" };
    const { onSelect } = picker(plugin, { reason: "plugin_unavailable", action }, true);
    open();
    const row = screen.getByTestId("model-row-acme/agent:");
    expect(row).toHaveAttribute("aria-disabled", "true");
    expect(row).toHaveTextContent("Plugin unavailable");
    fireEvent.click(row);
    expect(onSelect).not.toHaveBeenCalled();
    fireEvent.click(within(row).getByRole("button", { name: /Enable plugin acme/ }));
    expect(takePluginFocus()).toBe("acme");
    expect(screen.queryByTestId("model-search-input")).toBeNull();
  });
  it("keeps plugin_unavailable hard even in a settings picker", () => {
    const { onSelect } = picker(plugin, { reason: "plugin_unavailable", action: { kind: "enable_plugin", target: "settings:plugins", label: "Enable plugins" } }, false, false);
    open();
    const row = screen.getByTestId("model-row-acme/agent:");
    expect(row).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(row);
    expect(onSelect).not.toHaveBeenCalled();
  });
  it("keeps the daemon's not_signed_in gate when a required plugin secret is unset", () => {
    const { onSelect, onOpenProviderSettings } = picker({ ...plugin, secretSlots: [{ name: "token", required: true }], secrets: [{ name: "token", env: "TOKEN", set: false }] }, {
      reason: "not_signed_in", action: { kind: "sign_in", target: "settings:providers?provider=acme%2Fagent", label: "Set API token" },
    });
    open();
    const row = screen.getByTestId("model-row-acme/agent:");
    expect(row).toHaveAttribute("aria-disabled", "true");
    expect(row).toHaveTextContent("Signed out");
    fireEvent.click(row);
    expect(onSelect).not.toHaveBeenCalled();
    fireEvent.click(within(row).getByRole("button", { name: /Sign in/ }));
    expect(onOpenProviderSettings).toHaveBeenCalledWith("acme/agent");
  });
  it("shows a stale slash id with the generic icon and plugin not installed label", () => {
    picker(null);
    const trigger = screen.getByTestId("composer-model-picker");
    expect(trigger).toHaveTextContent("acme/agent (plugin not installed)");
    expect(within(trigger).getByTestId("provider-glyph")).toHaveClass("lucide-blocks");
  });
  it("preserves the plugin gate instead of a stale health failure", () => {
    const [provider] = buildBrowserProviders([{ ...plugin, gate: { reason: "plugin_unavailable" } }], { "acme/agent": { ok: false, detail: "provider not registered" } });
    expect(provider?.unavailableReason).toBeUndefined();
    expect(provider?.plugin).toBe("acme");
    expect(provider?.gate?.reason).toBe("plugin_unavailable");
  });
  it("supports general plugin settings and decodes focused plugin targets", () => {
    expect(parseSettingsTarget("settings:plugins?plugin=acme%2Ftools")).toEqual({ sectionId: "plugins", plugin: "acme/tools" });
    expect(openFailureSettings({ kind: "enable_plugin", target: "settings:plugins", label: "Enable plugins" })).toBe(true);
  });
});
