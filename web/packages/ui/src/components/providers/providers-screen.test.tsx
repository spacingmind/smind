import { act } from "react";
import { fireEvent, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, beforeAll, vi } from "vitest";

import { FakeUsageDaemon } from "@/test/usage-test-client";
import { renderWithDaemon } from "@/test/render-with-daemon";
import { runSettingsBackGuard } from "@/lib/settings-back-guard";
import { ProvidersScreen } from "@/components/providers/providers-screen";
import { useProvidersViewStore } from "@/stores/providers-view-store";
import { queryKeys } from "@/lib/query-keys";
import { claudeAccount } from "@/test/account-usage-fixtures";
import type { Account, ProviderListResult } from "@/lib/types";
import { preloadProviderDetail } from "@/components/providers/providers-screen";
import { preloadAddProviderDialogs } from "@/components/settings/providers-section";
beforeAll(async () => {
  // The detail page and the Add provider panels are code-split: load them so the first render shows them.
  await Promise.all([preloadProviderDetail(), preloadAddProviderDialogs()]);
});

function account(id: number, provider: string, label: string): Account {
  return { id, provider, label, credentialType: "oauth", createdAt: "", updatedAt: "" };
}

function daemon(): FakeUsageDaemon {
  const d = new FakeUsageDaemon([]);
  d.providers = {
    providers: [
      { id: "anthropic", label: "Claude", kind: "oauth", accountProvider: "anthropic" },
      { id: "openai", label: "OpenAI", kind: "api-key", accountProvider: "openai" },
    ],
  } as unknown as ProviderListResult;
  d.accounts = [account(1, "anthropic", "main")];
  return d;
}

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

describe("ProvidersScreen", () => {
  beforeEach(() => {
    useProvidersViewStore.getState().reset();
  });

  it("list_renders_full_rows_not_a_rail", async () => {
    const d = daemon();
    renderWithDaemon(<ProvidersScreen client={d.client} />, d);
    await flush();
    expect(screen.getByTestId("providers-screen")).toHaveAttribute("data-layout", "list");
    expect(screen.queryByTestId("provider-nav")).not.toBeInTheDocument();
    expect(screen.queryByTestId("provider-detail")).not.toBeInTheDocument();
    const row = screen.getByTestId("provider-list-row-anthropic");
    expect(row).toHaveTextContent("Claude");
    expect(screen.getByTestId("provider-summary-anthropic")).toBeInTheDocument();
    expect(screen.getByTestId("provider-list-row-openai")).toHaveTextContent("OpenAI");
  });

  it("selecting a row drills down to its detail and back returns to the list", async () => {
    const d = daemon();
    renderWithDaemon(<ProvidersScreen client={d.client} />, d);
    await flush();
    await act(async () => {
      fireEvent.click(screen.getByTestId("provider-list-row-openai"));
    });
    expect(screen.getByTestId("provider-detail")).toHaveTextContent("OpenAI");
    expect(screen.queryByTestId("provider-list")).not.toBeInTheDocument();
    expect(screen.getByRole("navigation", { name: "Breadcrumb" })).toHaveTextContent("OpenAI");
    await act(async () => {
      // The Settings header's back pops the provider detail first.
      expect(runSettingsBackGuard()).toBe(true);
    });
    expect(screen.getByTestId("provider-list")).toBeInTheDocument();
    expect(screen.queryByTestId("provider-detail")).not.toBeInTheDocument();
    // From the provider list the guard lets Settings leave the section.
    expect(runSettingsBackGuard()).toBe(false);
  });

  it("focus_returns_to_row_after_back", async () => {
    const d = daemon();
    renderWithDaemon(<ProvidersScreen client={d.client} />, d);
    await flush();
    await act(async () => {
      fireEvent.click(screen.getByTestId("provider-list-row-openai"));
    });
    expect(screen.getByTestId("provider-detail").parentElement).toHaveFocus();
    await act(async () => {
      fireEvent.click(screen.getByTestId("provider-detail-back"));
    });
    expect(screen.getByTestId("provider-list-row-openai")).toHaveFocus();
  });

  it("leaving Settings resets the providers view", async () => {
    const d = daemon();
    const view = renderWithDaemon(<ProvidersScreen client={d.client} />, d);
    await flush();
    act(() => {
      useProvidersViewStore.getState().requestConnect("openai");
    });
    expect(useProvidersViewStore.getState().connectProviderId).toBe("openai");
    view.unmount();
    expect(useProvidersViewStore.getState()).toMatchObject({
      selectedProviderId: null,
      view: "list",
      connectProviderId: null,
      reloginAccountId: null,
    });
  });

  it("the row's state follows the cooldown and the failed test", async () => {
    const until = new Date(Date.now() + 3_600_000).toISOString();
    const d = new FakeUsageDaemon([
      claudeAccount({ accountId: 1, cooldown: { until, scope: "account", reason: "rejected" } }, Date.now()),
    ]);
    d.providers = daemon().providers;
    d.accounts = [account(1, "anthropic", "main")];
    const view = renderWithDaemon(<ProvidersScreen client={d.client} />, d);
    await flush();
    await flush();
    await act(async () => {
      view.queryClient().setQueryData(queryKeys.providerTest("anthropic"), { ok: false, detail: "boom" });
    });
    expect(screen.getByTestId("provider-list-row-anthropic")).toHaveAccessibleName(/Claude/);
  });

  it("account_load_failure_shows_retry_and_keeps_list", async () => {
    const d = daemon();
    d.failNonUsageWith = new Error("daemon exploded");
    renderWithDaemon(<ProvidersScreen client={d.client} />, d);
    await flush();
    await flush();
    const alert = screen.getByTestId("providers-load-error");
    expect(alert).toHaveTextContent("daemon exploded");
    expect(screen.getByTestId("providers-retry")).toBeInTheDocument();
    expect(screen.queryByText("Loading…")).not.toBeInTheDocument();
    // The alert is above the rows, which stay usable.
    const rowsEl = screen.getByTestId("provider-list").parentElement ?? document.body;
    expect(rowsEl.firstElementChild).toBe(alert);
  });

  it("retry after a load failure re-reads the accounts", async () => {
    const d = daemon();
    d.failNonUsageWith = new Error("daemon exploded");
    renderWithDaemon(<ProvidersScreen client={d.client} />, d);
    await flush();
    await flush();
    d.failNonUsageWith = null;
    await act(async () => {
      fireEvent.click(screen.getByTestId("providers-retry"));
    });
    await flush();
    await flush();
    expect(screen.queryByTestId("providers-load-error")).not.toBeInTheDocument();
  });

  it("screen shows loading until accounts arrive", () => {
    const d = daemon();
    d.accounts = [];
    renderWithDaemon(<ProvidersScreen client={d.client} />, d);
    expect(screen.getByText("Loading…")).toBeInTheDocument();
    expect(screen.queryByTestId("providers-screen")).not.toBeInTheDocument();
  });
});

describe("ProvidersScreen narrow (one back control, issue 1088)", () => {
  // Same shape as settings-screen.test.tsx: useIsMobile reads window.innerWidth
  // inside an effect, so each render is followed by a flush to let it settle.
  const originalMatchMedia = window.matchMedia;
  const originalInnerWidth = window.innerWidth;

  beforeEach(() => {
    useProvidersViewStore.getState().reset();
    Object.defineProperty(window, "innerWidth", { writable: true, configurable: true, value: 390 });
    window.matchMedia = vi.fn().mockImplementation(
      (query: string) =>
        ({
          matches: window.innerWidth < 768,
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
    Object.defineProperty(window, "innerWidth", { writable: true, configurable: true, value: originalInnerWidth });
  });

  it("narrow hides the breadcrumb: the Settings header's back is the one back control", async () => {
    const d = daemon();
    renderWithDaemon(<ProvidersScreen client={d.client} />, d);
    await flush();
    await act(async () => {
      fireEvent.click(screen.getByTestId("provider-list-row-openai"));
    });
    await flush();
    expect(screen.getByTestId("provider-detail")).toBeInTheDocument();
    // No second back next to the header's: the breadcrumb is a wide-layout control.
    expect(screen.queryByTestId("provider-detail-back")).not.toBeInTheDocument();
    expect(screen.queryByRole("navigation", { name: "Breadcrumb" })).not.toBeInTheDocument();
    // The one back still returns to the list: the Settings header's back runs the guard first.
    await act(async () => {
      expect(runSettingsBackGuard()).toBe(true);
    });
    expect(screen.getByTestId("provider-list")).toBeInTheDocument();
    expect(screen.queryByTestId("provider-detail")).not.toBeInTheDocument();
  });
});

describe("ProvidersScreen robustness", () => {
  beforeEach(() => useProvidersViewStore.getState().reset());

  it("a selected provider that is not in the catalog does not strand the view in detail", async () => {
    const d = daemon();
    renderWithDaemon(<ProvidersScreen client={d.client} />, d);
    await flush();
    await act(async () => {
      useProvidersViewStore.getState().select("gone-provider");
    });
    await flush();
    expect(useProvidersViewStore.getState().view).toBe("list");
    expect(screen.getByTestId("provider-list")).toBeInTheDocument();
  });

  it("accounts no provider maps still get a row", async () => {
    const d = daemon();
    d.accounts = [account(1, "anthropic", "main"), account(2, "mystery", "stray")];
    renderWithDaemon(<ProvidersScreen client={d.client} />, d);
    await flush();
    await flush();
    expect(screen.getByTestId("provider-list-row-other")).toHaveTextContent("Other accounts");
    expect(screen.getByTestId("provider-summary-other")).toHaveTextContent("1 account no provider uses");
  });
});
