import { fireEvent, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { PROVIDER_INSTALL_DOC_URL, ProviderStatusBanner } from "@/components/providers/provider-status-banner";
import type { ProviderStatusBannerItem } from "@/components/providers/provider-status-banner";
import { providerSummary, type ProviderSummary, type ProviderSummaryInput } from "@/lib/provider-list-model";
import { FakeUsageDaemon } from "@/test/usage-test-client";
import { renderWithDaemon } from "@/test/render-with-daemon";
import { useProvidersViewStore } from "@/stores/providers-view-store";

function summaryOf(over: Partial<ProviderSummary>): ProviderSummary {
  return { state: "ready", status: "Ready", text: "Ready", tone: "success", group: "ready", ...over };
}

function inputOf(over: Partial<ProviderSummaryInput>): ProviderSummaryInput {
  return {
    id: "glm",
    label: "GLM",
    kind: "cli",
    usesCliLogin: true,
    accountsCount: 0,
    modelsCount: 0,
    rpcFailed: false,
    cooldownUntil: null,
    ...over,
  };
}

function renderBanner(item: ProviderStatusBannerItem, summary: ProviderSummary, actions: {
  connect?: () => void;
  retry?: () => void;
  clearCooldown?: () => void;
  retrying?: boolean;
} = {}) {
  const daemon = new FakeUsageDaemon([]);
  return renderWithDaemon(<ProviderStatusBanner item={item} summary={summary} actions={actions} />, daemon);
}

const CLI_ITEM: ProviderStatusBannerItem = { id: "glm", label: "GLM", kind: "cli", usesCliLogin: true };
const KIMI_ITEM: ProviderStatusBannerItem = { id: "kimi", label: "Kimi", kind: "api-key", usesCliLogin: false };

describe("ProviderStatusBanner", () => {
  beforeEach(() => {
    useProvidersViewStore.getState().reset();
  });

  it("status_banner_action_per_state", () => {
    const connect = vi.fn();
    const retry = vi.fn();
    const clearCooldown = vi.fn();

    // not_signed_in + credential kind: Sign in, wired to connect.
    const kimi = renderBanner(
      KIMI_ITEM,
      summaryOf({ state: "not_signed_in", status: "Not signed in", text: "Not signed in", tone: "neutral", group: "setup" }),
      { connect },
    );
    expect(screen.getByTestId("provider-status-banner-kimi")).toHaveTextContent("Kimi is not signed in");
    expect(screen.getAllByTestId("provider-status-action-kimi")).toHaveLength(1);
    expect(screen.getByTestId("provider-status-action-kimi")).toHaveTextContent("Sign in");
    fireEvent.click(screen.getByTestId("provider-status-action-kimi"));
    expect(connect).toHaveBeenCalledTimes(1);
    kimi.unmount();

    // not_signed_in + CLI login: a "How to sign in" link (not "Install guide": it is installed), not a sign-in button (sign-in happens in the CLI itself).
    const cli = renderBanner(
      CLI_ITEM,
      summaryOf({ state: "not_signed_in", status: "Not signed in", text: "Not signed in", tone: "neutral", group: "setup" }),
    );
    expect(screen.getAllByTestId("provider-status-action-glm")).toHaveLength(1);
    const guide = screen.getByTestId("provider-status-action-glm");
    expect(guide).toHaveTextContent("How to sign in");
    expect(guide).toHaveAttribute("href", PROVIDER_INSTALL_DOC_URL);
    cli.unmount();

    // not_installed: the same install-guide link.
    const notInstalled = renderBanner(
      CLI_ITEM,
      summaryOf({ state: "not_installed", status: "Not installed", text: "Not installed", tone: "neutral", group: "setup" }),
    );
    expect(screen.getByTestId("provider-status-banner-glm")).toHaveTextContent("GLM is not installed");
    expect(screen.getAllByTestId("provider-status-action-glm")).toHaveLength(1);
    expect(screen.getByTestId("provider-status-action-glm")).toHaveAttribute("href", PROVIDER_INSTALL_DOC_URL);
    notInstalled.unmount();

    // error: Retry check, disabled while a check is in flight.
    const error = renderBanner(
      CLI_ITEM,
      summaryOf({ state: "error", status: "Error", text: "quota exceeded", tone: "danger", group: "attention" }),
      { retry },
    );
    expect(screen.getByTestId("provider-status-banner-glm")).toHaveTextContent("GLM: quota exceeded");
    expect(screen.getAllByTestId("provider-status-action-glm")).toHaveLength(1);
    expect(screen.getByTestId("provider-status-action-glm")).toHaveTextContent("Retry check");
    expect(screen.getByTestId("provider-status-action-glm")).toBeEnabled();
    fireEvent.click(screen.getByTestId("provider-status-action-glm"));
    expect(retry).toHaveBeenCalledTimes(1);
    error.unmount();

    const retrying = renderBanner(
      CLI_ITEM,
      summaryOf({ state: "error", status: "Error", text: "quota exceeded", tone: "danger", group: "attention" }),
      { retry, retrying: true },
    );
    expect(screen.getByTestId("provider-status-action-glm")).toBeDisabled();
    retrying.unmount();

    // cooldown: the existing clear-cooldown flow.
    const cooldown = renderBanner(
      CLI_ITEM,
      summaryOf({ state: "cooldown", status: "Cooling down", text: "Cooling down until 3:04 PM", tone: "warning", group: "attention" }),
      { clearCooldown },
    );
    expect(screen.getByTestId("provider-status-banner-glm")).toHaveTextContent("GLM is cooling down until 3:04 PM");
    expect(screen.getAllByTestId("provider-status-action-glm")).toHaveLength(1);
    expect(screen.getByTestId("provider-status-action-glm")).toHaveTextContent("I reset my quota, retry now");
    fireEvent.click(screen.getByTestId("provider-status-action-glm"));
    expect(clearCooldown).toHaveBeenCalledTimes(1);
    cooldown.unmount();

    // checking: Check now.
    const checking = renderBanner(
      CLI_ITEM,
      summaryOf({ state: "checking", status: "Checking", text: "Checking…", tone: "neutral", group: "setup" }),
      { retry },
    );
    expect(screen.getByTestId("provider-status-banner-glm")).toHaveTextContent("Checking…");
    expect(screen.getAllByTestId("provider-status-action-glm")).toHaveLength(1);
    expect(screen.getByTestId("provider-status-action-glm")).toHaveTextContent("Check now");
    checking.unmount();

    // ready: the sentence only, no action at all.
    renderBanner(
      CLI_ITEM,
      summaryOf({ state: "ready", status: "Ready", text: "Ready · CLI login", tone: "success", group: "ready" }),
    );
    expect(screen.getByTestId("provider-status-banner-glm")).toHaveTextContent("GLM is ready · CLI login");
    expect(screen.queryByTestId("provider-status-action-glm")).toBeNull();
  });

  it("status_banner_failed_test_never_ready", () => {
    // The RPC itself failed (no verdict): the chain answers "Couldn't check", never ready text.
    const summary = providerSummary(inputOf({ rpcFailed: true, test: { ok: true, detail: "ok" } }));
    expect(summary.state).toBe("error");
    renderBanner(CLI_ITEM, summary, {});
    const banner = screen.getByTestId("provider-status-banner-glm");
    expect(banner).toHaveTextContent("Couldn't check");
    expect(banner.textContent).not.toMatch(/ready/i);
    // The one action for a failed check is Retry check.
    expect(screen.getByTestId("provider-status-action-glm")).toHaveTextContent("Retry check");
  });

  it("the dot carries the summary's tone", () => {
    renderBanner(
      KIMI_ITEM,
      summaryOf({ state: "cooldown", status: "Cooling down", text: "Cooling down until 3:04 PM", tone: "warning", group: "attention" }),
    );
    expect(screen.getByTestId("provider-status-banner-kimi").querySelector("[data-slot=status-dot]")).toHaveAttribute(
      "data-status",
      "warning",
    );
  });
});
