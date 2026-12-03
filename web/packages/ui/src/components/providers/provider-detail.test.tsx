import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";

import { FakeWsClient } from "@/test/fake-ws-client";

import { ProviderDetail } from "@/components/providers/provider-detail";
import type { ProviderNavItem } from "@/lib/providers-view";
import { FakeUsageDaemon } from "@/test/usage-test-client";
import { renderWithDaemon } from "@/test/render-with-daemon";
import { useProvidersViewStore } from "@/stores/providers-view-store";
import { queryKeys } from "@/lib/query-keys";
import type { Account, ProviderListResult, ProviderTestResult } from "@/lib/types";
import type { ProviderTestResult as PT } from "@/lib/types";

const PROVIDERS = [
  { id: "claude-native", label: "Claude Code", credentialKind: "oauth", accountProvider: "anthropic", models: [{ id: "sonnet", label: "Sonnet" }, { id: "opus", label: "Opus", default: true }], modelsDiscovered: true },
  { id: "codex-native", label: "Codex", credentialKind: "oauth", accountProvider: "openai" },
  { id: "kimi", label: "Kimi", credentialKind: "api-key", accountProvider: "kimi" },
  { id: "glm", label: "GLM", kind: "cli" },
];

function account(id: number, provider: string): Account {
  return { id, provider, label: `Account ${id}`, credentialType: "oauth", createdAt: "", updatedAt: "" };
}

function item(over: Partial<ProviderNavItem> = {}): ProviderNavItem {
  return { id: "claude-native", label: "Claude Code", kind: "oauth", accountProvider: "anthropic", accountIds: [], tone: "neutral", connected: false, ...over };
}

function daemon(accounts: Account[], tests: Record<string, PT> = {}): FakeUsageDaemon {
  const d = new FakeUsageDaemon([]);
  d.providers = { providers: PROVIDERS } as unknown as ProviderListResult;
  d.accounts = accounts;
  d.testResults = tests;
  return d;
}

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

function openTestResult(ok: boolean): PT {
  return { ok, detail: ok ? "ok" : "boom" } as unknown as ProviderTestResult;
}

describe("ProviderDetail", () => {
  beforeEach(() => {
    useProvidersViewStore.getState().reset();
  });

  it("the detail shows the current status in one place: the banner, not a second line under the title", async () => {
    const d = daemon([account(1, "anthropic"), account(2, "anthropic"), account(3, "anthropic")]);
    const view = renderWithDaemon(<ProviderDetail item={item({ accountIds: [1, 2, 3], tone: "danger", connected: true })} client={d.client} />, d);
    view.queryClient().setQueryData(queryKeys.providerTest("anthropic"), openTestResult(true));
    await flush();
    // Under the title: what the provider IS (kind), never "all healthy" or an account count.
    const subtitle = screen.getByTestId("provider-detail").querySelector("p.text-ui-sm");
    expect(subtitle).toHaveTextContent("OAuth account");
    expect(screen.queryByTestId("provider-detail-summary")).not.toBeInTheDocument();
    expect(screen.queryByText(/all healthy/)).not.toBeInTheDocument();
    expect(screen.queryByText(/need attention/)).not.toBeInTheDocument();
    // The banner is the one status line: ready, with the account count in the same sentence.
    expect(screen.getByTestId("provider-status-banner-claude-native")).toHaveTextContent(/Claude Code is ready/);
    expect(screen.getByTestId("provider-status-banner-claude-native")).toHaveTextContent(/3 accounts/);
    // The account rows still carry their own per-account state.
    expect(screen.getAllByTestId(/^provider-row-dot-\d$/).length).toBe(3);
  });

  it("detail shows the cli card for managed providers", async () => {
    const d = daemon([]);
    renderWithDaemon(<ProviderDetail item={item({ id: "glm", label: "GLM", kind: "cli", accountIds: [], tone: "neutral", connected: false })} client={d.client} />, d);
    await flush();
    const card = screen.getByTestId("provider-external-glm");
    expect(card).toHaveTextContent("Managed externally via CLI");
    expect(within(card).getByTestId("provider-test-glm")).toBeInTheDocument();
  });

  it("detail shows the not-connected block with a connect button", async () => {
    const d = daemon([]);
    renderWithDaemon(<ProviderDetail item={item({ accountIds: [], tone: "neutral", connected: false })} client={d.client} />, d);
    await flush();
    const block = screen.getByTestId("provider-not-connected-claude-native");
    expect(block).toHaveTextContent("No proxy account");
    expect(block).not.toHaveTextContent("Not connected");
    expect(within(block).getByTestId("provider-connect-claude-native")).toHaveTextContent("Connect Claude Code");
  });

  it("cli_login_pinned_card_and_accounts_optional_copy", async () => {
    const d = daemon([]);
    const view = renderWithDaemon(
      <ProviderDetail item={item({ id: "glm", label: "GLM", kind: "cli", accountIds: [], tone: "neutral", connected: false })} client={d.client} />,
      d,
    );
    await flush();
    // A CLI provider pins the card above its managed-externally block.
    const card = screen.getByTestId("provider-cli-login-card-glm");
    expect(card).toHaveTextContent("Use the CLI's own login");
    expect(within(card).getByText("Default")).toBeInTheDocument();
    expect(card).toHaveTextContent("Accounts are optional — they only route sMind's /v1 proxy; runs use the CLI's own login.");
    // A proxy-consumed account provider pins it above its not-connected block.
    view.rerenderWith(d, <ProviderDetail item={item({ accountIds: [], tone: "neutral", connected: false })} client={d.client} />);
    await flush();
    expect(screen.getByTestId("provider-cli-login-card-claude-native")).toBeInTheDocument();
    expect(screen.getByTestId("provider-not-connected-claude-native")).toHaveTextContent("No proxy account");
    // A credential-only provider does not: its accounts are the login.
    view.rerenderWith(
      d,
      <ProviderDetail item={item({ id: "kimi", label: "Kimi", kind: "api-key", accountProvider: "kimi", accountIds: [], tone: "neutral", connected: false })} client={d.client} />,
    );
    await flush();
    expect(screen.queryByTestId("provider-cli-login-card-kimi")).toBeNull();
  });

  it("diagnostics offers Re-run check, which re-runs provider.test for the provider", async () => {
    const d = daemon([account(1, "anthropic")]);
    renderWithDaemon(<ProviderDetail item={item({ accountIds: [1], tone: "ok", connected: true })} client={d.client} />, d);
    await flush();
    fireEvent.click(screen.getByTestId("provider-diagnostics-toggle"));
    expect(screen.getByTestId("provider-diagnostics-rerun")).toHaveTextContent("Re-run check");
    const before = d.calls.filter((c) => c.method === "provider.test").length;
    await act(async () => {
      fireEvent.click(screen.getByTestId("provider-diagnostics-rerun"));
    });
    await flush();
    expect(d.calls.filter((c) => c.method === "provider.test").length).toBeGreaterThan(before);
    expect(d.calls.filter((c) => c.method === "provider.test").map((c) => c.params)).toContainEqual({ provider: "claude-native" });
  });

  it("a claude-native provider with no accounts is Ready (CLI login) with No proxy account; kimi stays Not connected", async () => {
    const d = daemon([]);
    const view = renderWithDaemon(<ProviderDetail item={item({ accountIds: [], tone: "neutral", connected: false })} client={d.client} />, d);
    await flush();
    await waitFor(() => expect(screen.getByTestId("provider-status-banner-claude-native")).toHaveTextContent("Claude Code is ready · CLI login"));
    // Ready is the sentence only: no primary action on the banner.
    expect(screen.queryByTestId("provider-status-action-claude-native")).toBeNull();
    expect(screen.getByTestId("provider-not-connected-claude-native")).toHaveTextContent("No proxy account");
    view.rerenderWith(
      d,
      <ProviderDetail item={item({ id: "kimi", label: "Kimi", kind: "api-key", accountProvider: "kimi", accountIds: [], tone: "neutral", connected: false })} client={d.client} />,
    );
    await flush();
    await waitFor(() => expect(screen.getByTestId("provider-status-banner-kimi")).toHaveTextContent("Kimi is ready"));
    expect(screen.getByTestId("provider-not-connected-kimi")).toHaveTextContent("Not connected");
  });

  it("status banner: a failed test shows its reason, a failed RPC shows Couldn't check, and only a retry action", async () => {
    const d = daemon([], { "claude-native": { ok: false, detail: "claude not on PATH" } as PT });
    d.testRpcErrors = { codex: new Error("boom"), "codex-native": new Error("boom") };
    const view = renderWithDaemon(<ProviderDetail item={item()} client={d.client} />, d);
    // Before any answer lands, a proxy-consumed provider with no account reads Not signed in;
    // its one action is the sign-in guide (sign-in for these happens in the CLI itself).
    expect(screen.getByTestId("provider-status-banner-claude-native")).toHaveTextContent("Claude Code is not signed in");
    expect(screen.getByTestId("provider-status-action-claude-native")).toHaveTextContent("How to sign in");
    expect(screen.getByTestId("provider-status-action-claude-native")).toHaveAttribute("href", "https://spacingmind.com/docs/providers");
    await flush();
    await waitFor(() => expect(screen.getByTestId("provider-status-banner-claude-native")).toHaveTextContent("claude not on PATH"));
    expect(screen.getByTestId("provider-status-banner-claude-native").querySelector("[data-slot=status-dot]")).toHaveAttribute("data-status", "danger");
    expect(screen.getByTestId("provider-status-action-claude-native")).toHaveTextContent("Retry check");
    view.rerenderWith(
      d,
      <ProviderDetail item={item({ id: "codex-native", label: "Codex", accountProvider: "openai" })} client={d.client} />,
    );
    await flush();
    await waitFor(() => expect(screen.getByTestId("provider-status-banner-codex-native")).toHaveTextContent("Couldn't check"));
    expect(screen.getByTestId("provider-status-action-codex-native")).toHaveTextContent("Retry check");
  });

  it("the status banner is not shown for the other bucket", async () => {
    const d = daemon([account(3, "xai")]);
    renderWithDaemon(<ProviderDetail item={item({ id: "other", label: "Other accounts", kind: "other", accountProvider: undefined, accountIds: [3], connected: true })} client={d.client} />, d);
    await flush();
    expect(screen.queryByTestId("provider-status-banner-other")).toBeNull();
  });

  it("detail connect button requests a connect for that provider", async () => {
    const d = daemon([]);
    renderWithDaemon(<ProviderDetail item={item({ accountIds: [], tone: "neutral", connected: false })} client={d.client} />, d);
    await flush();
    await act(async () => {
      fireEvent.click(screen.getByTestId("provider-connect-claude-native"));
    });
    expect(useProvidersViewStore.getState().connectProviderId).toBe("claude-native");
    expect(useProvidersViewStore.getState().selectedProviderId).toBe("claude-native");
  });

  it("detail shows the proxy note for claude and codex only", async () => {
    const d = daemon([]);
    const { rerenderWith } = renderWithDaemon(
      <ProviderDetail item={item({ accountIds: [1], tone: "ok", connected: true })} client={d.client} />,
      d,
    );
    await flush();
    expect(screen.getByTestId("provider-group-note-claude-native")).toHaveTextContent(
      "Accounts here route sMind's /v1 proxy; agent runs use the CLI's own login.",
    );
    rerenderWith(
      d,
      <ProviderDetail
        item={item({ id: "codex-native", label: "Codex", accountProvider: "openai", accountIds: [], tone: "neutral", connected: false })}
        client={d.client}
      />,
    );
    await flush();
    expect(screen.getByTestId("provider-group-note-codex-native")).toBeInTheDocument();
    rerenderWith(
      d,
      <ProviderDetail
        item={item({ id: "kimi", label: "Kimi", kind: "api-key", accountProvider: "kimi", accountIds: [], tone: "neutral", connected: false })}
        client={d.client}
      />,
    );
    await flush();
    expect(screen.queryByTestId("provider-group-note-kimi")).toBeNull();
  });

  it("detail shows models and a collapsed diagnostics block", async () => {
    const d = daemon([account(1, "anthropic")]);
    renderWithDaemon(<ProviderDetail item={item({ accountIds: [1], tone: "ok", connected: true })} client={d.client} />, d);
    await flush();
    const models = screen.getByTestId("provider-models");
    expect(models).toHaveTextContent("Sonnet");
    expect(models).toHaveTextContent("Reported by the agent");
    expect(screen.getByTestId("provider-diagnostics-toggle").getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByTestId("provider-diagnostics-text")).toBeNull();
  });

  it("detail diagnostics reflects the account health", async () => {
    const d = daemon([account(1, "anthropic")]);
    renderWithDaemon(<ProviderDetail item={item({ accountIds: [1], tone: "ok", connected: true })} client={d.client} />, d);
    await flush();
    fireEvent.click(screen.getByTestId("provider-diagnostics-toggle"));
    const text = screen.getByTestId("provider-diagnostics-text").textContent ?? "";
    expect(text).toContain("Account 1");
    expect(text).toContain("health=");
  });

  it("detail survives item going from null to a provider", async () => {
    const d = daemon([]);
    const view = renderWithDaemon(<ProviderDetail item={null} client={d.client} />, d);
    expect(screen.getByTestId("provider-detail")).toHaveTextContent("Select a provider");
    view.rerenderWith(d, <ProviderDetail item={item({ accountIds: [1], tone: "ok", connected: true })} client={d.client} />);
    await flush();
    expect(screen.getByTestId("provider-detail")).toHaveTextContent("Claude Code");
  });

  it("relogin of another account remounts the panel and keeps its confirm", async () => {
    const ws = new FakeWsClient();
    const work = { ...account(1, "anthropic"), hasIdentity: true };
    const oldKey = { ...account(9, "anthropic"), label: "old-key", hasIdentity: false };
    const d = new FakeUsageDaemon([]);
    d.providers = { providers: PROVIDERS } as unknown as ProviderListResult;
    d.accounts = [work, oldKey];
    renderWithDaemon(
      <ProviderDetail item={item({ accountIds: [1, 9], tone: "ok", connected: true })} client={ws as never} />,
      d,
    );
    await flush();
    act(() => {
      useProvidersViewStore.getState().requestRelogin(1, "claude-native");
    });
    await flush();
    const first = await waitFor(() => ws.nth("account.oauthStart", 0));
    expect(first.params).toMatchObject({ accountId: 1 });
    act(() => {
      useProvidersViewStore.getState().requestRelogin(9, "claude-native");
    });
    await flush();
    expect(first.options?.signal?.aborted).toBe(true);
    expect(screen.getByTestId("relogin-confirm")).toHaveTextContent("old-key");
    await act(async () => {
      fireEvent.click(screen.getByTestId("relogin-confirm-continue"));
    });
    const second = await waitFor(() => ws.nth("account.oauthStart", 1));
    expect(second.params).toMatchObject({ accountId: 9, label: "old-key" });
    expect(second.options?.signal?.aborted).not.toBe(true);
  });

  it("models search is cleared when the provider changes", async () => {
    const withModels = [
      { ...PROVIDERS[0], models: Array.from({ length: 9 }, (_, i) => ({ id: `m-${i}`, label: `Model ${i}` })) },
      { id: "codex-native", label: "Codex", credentialKind: "oauth", accountProvider: "openai", models: Array.from({ length: 9 }, (_, i) => ({ id: `c-${i}`, label: `Codex Model ${i}` })) },
    ];
    const d = new FakeUsageDaemon([]);
    d.providers = { providers: withModels } as unknown as ProviderListResult;
    d.accounts = [];
    const view = renderWithDaemon(
      <ProviderDetail item={item({ accountIds: [], tone: "neutral", connected: false })} client={d.client} />,
      d,
    );
    await flush();
    fireEvent.change(screen.getByTestId("models-search"), { target: { value: "Model 3" } });
    expect(screen.getByTestId("models-search")).toHaveValue("Model 3");
    view.rerenderWith(
      d,
      <ProviderDetail
        item={item({ id: "codex-native", label: "Codex", accountProvider: "openai", accountIds: [], tone: "neutral", connected: false })}
        client={d.client}
      />,
    );
    await flush();
    expect(screen.getByTestId("models-search")).toHaveValue("");
  });

  describe("default model (U15)", () => {
    function setCalls(d: FakeUsageDaemon) {
      return d.calls.filter((c) => c.method === "provider.setDefaultModel").map((c) => c.params);
    }
    async function openPicker(): Promise<void> {
      await act(async () => {
        fireEvent.click(screen.getByTestId("provider-default-model-picker-claude-native"));
      });
    }

    it("picking a model sends provider.setDefaultModel and the line re-renders from provider.list", async () => {
      const d = daemon([]);
      renderWithDaemon(<ProviderDetail item={item()} client={d.client} />, d);
      await flush();
      expect(screen.getByTestId("provider-default-resolves")).toHaveTextContent("Runs use the CLI's own default");
      expect(screen.getByTestId("provider-default-model-picker-claude-native")).toHaveTextContent("CLI default");
      await openPicker();
      // Only this provider's models are offered, and the synthetic row reads "CLI default" with no "Currently ..." hint.
      expect(screen.getByTestId("model-row-claude-native:")).toHaveTextContent("CLI default");
      expect(screen.queryByTestId("model-row-codex-native:")).toBeNull();
      await act(async () => {
        fireEvent.click(screen.getByTestId("model-row-claude-native:sonnet"));
      });
      await flush();
      expect(setCalls(d)).toEqual([{ provider: "claude-native", model: "sonnet" }]);
      await waitFor(() => expect(screen.getByTestId("provider-default-resolves")).toHaveTextContent("Runs use Sonnet"));
      expect(screen.getByTestId("provider-default-model-picker-claude-native")).toHaveTextContent("Sonnet");
    });

    it("an id the catalog does not list shows the id; picking CLI default sends model \"\"", async () => {
      const d = daemon([]);
      d.providers = { providers: PROVIDERS.map((p) => (p.id === "claude-native" ? { ...p, defaultModel: "mystery-1" } : p)) } as unknown as ProviderListResult;
      renderWithDaemon(<ProviderDetail item={item()} client={d.client} />, d);
      await flush();
      await waitFor(() => expect(screen.getByTestId("provider-default-resolves")).toHaveTextContent("Runs use mystery-1"));
      await openPicker();
      await act(async () => {
        fireEvent.click(screen.getByTestId("model-row-claude-native:"));
      });
      await flush();
      expect(setCalls(d)).toEqual([{ provider: "claude-native", model: "" }]);
      await waitFor(() => expect(screen.getByTestId("provider-default-resolves")).toHaveTextContent("Runs use the CLI's own default"));
    });

    it("a failing RPC shows the error and leaves the line unchanged", async () => {
      const d = daemon([]);
      d.setDefaultModelError = new Error("model not in catalog");
      renderWithDaemon(<ProviderDetail item={item()} client={d.client} />, d);
      await flush();
      await openPicker();
      await act(async () => {
        fireEvent.click(screen.getByTestId("model-row-claude-native:opus"));
      });
      await flush();
      expect(await screen.findByRole("alert")).toHaveTextContent("model not in catalog");
      expect(screen.getByTestId("provider-default-resolves")).toHaveTextContent("Runs use the CLI's own default");
    });

    it("a provider.updated event refreshes the line", async () => {
      const d = daemon([]);
      renderWithDaemon(<ProviderDetail item={item()} client={d.client} />, d);
      await flush();
      expect(screen.getByTestId("provider-default-resolves")).toHaveTextContent("CLI's own default");
      d.providers = { providers: PROVIDERS.map((p) => (p.id === "claude-native" ? { ...p, defaultModel: "opus" } : p)) } as unknown as ProviderListResult;
      await act(async () => d.emit("provider.updated", { id: "claude-native", defaultModel: "opus" }));
      await flush();
      await waitFor(() => expect(screen.getByTestId("provider-default-resolves")).toHaveTextContent("Runs use Opus"));
    });

    it("is not offered for the other bucket", async () => {
      const d = daemon([account(3, "xai")]);
      renderWithDaemon(<ProviderDetail item={item({ id: "other", label: "Other accounts", kind: "other", accountProvider: undefined, accountIds: [3], connected: true })} client={d.client} />, d);
      await flush();
      expect(screen.queryByTestId("provider-default-resolves")).toBeNull();
    });
  });

  describe("cooldown banner (clear-provider-cooldown)", () => {
    function cooldownDaemon(cooldownUntil?: string): FakeUsageDaemon {
      const d = new FakeUsageDaemon([]);
      d.providers = {
        providers: PROVIDERS.map((p) => (p.id === "glm" ? { ...p, cooldownUntil } : p)),
      } as unknown as ProviderListResult;
      return d;
    }
    function glmItem(): ProviderNavItem {
      return item({ id: "glm", label: "GLM", kind: "cli", accountIds: [], tone: "neutral", connected: false });
    }
    function clearCalls(d: FakeUsageDaemon): unknown[] {
      return d.calls.filter((c) => c.method === "provider.clearCooldown").map((c) => c.params);
    }

    it("shows no cooldown sentence and no action without a cooldown", async () => {
      const d = cooldownDaemon();
      renderWithDaemon(<ProviderDetail item={glmItem()} client={d.client} />, d);
      await waitFor(() => expect(screen.getByTestId("provider-status-banner-glm")).toHaveTextContent("GLM is ready · CLI login"));
      expect(screen.queryByTestId("provider-status-action-glm")).toBeNull();
    });

    it("the banner shows the cooldown sentence with the reset action while the provider cools down", async () => {
      const d = cooldownDaemon("2099-01-01T00:00:00Z");
      renderWithDaemon(<ProviderDetail item={glmItem()} client={d.client} />, d);
      await flush();
      expect(screen.getByTestId("provider-status-banner-glm")).toHaveTextContent(/GLM is cooling down until \S+/);
      expect(screen.getByTestId("provider-status-action-glm")).toHaveTextContent("I reset my quota, retry now");
    });

    it("clicking the reset action sends provider.clearCooldown for that provider", async () => {
      const d = cooldownDaemon("2099-01-01T00:00:00Z");
      renderWithDaemon(<ProviderDetail item={glmItem()} client={d.client} />, d);
      await flush();
      await act(async () => {
        fireEvent.click(screen.getByTestId("provider-status-action-glm"));
      });
      await flush();
      expect(clearCalls(d)).toEqual([{ provider: "glm" }]);
    });
  });

  describe("recipe instances", () => {
    function recipeDaemon(extra: object): FakeUsageDaemon {
      const d = new FakeUsageDaemon([]);
      d.providers = {
        providers: [{ id: "zai-claude", label: "Z.ai", kind: "cli", custom: true, runner: "claude-native", extends: "claude-native", ...extra }],
      } as unknown as ProviderListResult;
      return d;
    }
    const zaiItem = (): ProviderNavItem => item({ id: "zai-claude", label: "Z.ai", kind: "cli", accountProvider: undefined });

    it("a recipe instance shows its recipe, unverified flag and key rows", async () => {
      const d = recipeDaemon({
        recipe: "zai-coding",
        unverified: true,
        secrets: [{ name: "api-key", env: "ANTHROPIC_AUTH_TOKEN", set: true, fingerprint: "ab12" }],
      });
      renderWithDaemon(<ProviderDetail item={zaiItem()} client={d.client} />, d);
      await flush();
      expect(screen.getByTestId("provider-recipe-zai-claude")).toHaveTextContent("zai-coding");
      expect(screen.getByTestId("provider-recipe-unverified")).toBeInTheDocument();
      expect(screen.getByTestId("provider-secret-zai-claude-api-key")).toHaveTextContent("Set · ••••ab12");
    });

    it("a plain instance shows no recipe or key rows", async () => {
      const d = recipeDaemon({});
      renderWithDaemon(<ProviderDetail item={zaiItem()} client={d.client} />, d);
      await flush();
      expect(screen.getByTestId("provider-detail")).toBeInTheDocument();
      expect(screen.queryByTestId("provider-recipe-zai-claude")).toBeNull();
      expect(screen.queryByTestId("provider-secrets-zai-claude")).toBeNull();
    });

    it("a recipe instance with a key set is ready without CLI-login wording or a pinned card", async () => {
      const d = recipeDaemon({
        recipe: "zai-coding",
        secrets: [{ name: "api-key", env: "ANTHROPIC_AUTH_TOKEN", set: true, fingerprint: "ab12" }],
      });
      renderWithDaemon(<ProviderDetail item={zaiItem()} client={d.client} />, d);
      await waitFor(() => expect(screen.getByTestId("provider-status-banner-zai-claude")).toHaveTextContent("Z.ai is ready"));
      const text = screen.getByTestId("provider-detail").textContent ?? "";
      expect(text).not.toMatch(/Ready \(CLI login\)|CLI login kept|Managed externally/);
      expect(screen.queryByTestId("provider-cli-login-card-zai-claude")).toBeNull();
    });

    it("a recipe instance without a key shows Not set in its secrets row", async () => {
      const d = recipeDaemon({
        recipe: "zai-coding",
        secrets: [{ name: "api-key", env: "ANTHROPIC_AUTH_TOKEN", set: false }],
      });
      renderWithDaemon(<ProviderDetail item={zaiItem()} client={d.client} />, d);
      await flush();
      expect(screen.getByTestId("provider-secret-zai-claude-api-key")).toHaveTextContent("Not set");
    });

    it("a recipe instance shows its private config dir and no env field", async () => {
      const d = recipeDaemon({ recipe: "zai-coding" });
      renderWithDaemon(<ProviderDetail item={zaiItem()} client={d.client} />, d);
      await flush();
      expect(screen.getByTestId("provider-config-dir-zai-claude")).toHaveTextContent("private (managed by smind)");
      expect(screen.queryByTestId("provider-env-zai-claude")).toBeNull();
      expect(screen.getByTestId("provider-external-zai-claude")).toHaveTextContent("Managed by smind");
    });

    it("a plain instance keeps the CLI-login wording and the pinned card", async () => {
      const d = recipeDaemon({});
      renderWithDaemon(<ProviderDetail item={zaiItem()} client={d.client} />, d);
      await waitFor(() => expect(screen.getByTestId("provider-status-banner-zai-claude")).toHaveTextContent("Z.ai is ready · CLI login"));
      expect(screen.getByTestId("provider-cli-login-card-zai-claude")).toBeInTheDocument();
      expect(screen.getByTestId("provider-external-zai-claude")).toHaveTextContent(
        "CLI login kept in its own config directory",
      );
      expect(screen.queryByTestId("provider-config-dir-zai-claude")).toBeNull();
    });

    it("a recipe instance hides the daemon-env config directory", async () => {
      const d = recipeDaemon({
        recipe: "zai-coding",
        envEffective: { CLAUDE_CONFIG_DIR: { path: "/Users/someone/real-home/.claude-demo", source: "environment", exists: false } },
      });
      renderWithDaemon(<ProviderDetail item={zaiItem()} client={d.client} />, d);
      await flush();
      expect(screen.queryByTestId("provider-custom-dir-zai-claude")).toBeNull();
      expect(screen.getByTestId("provider-detail").textContent).not.toContain("/Users/someone/real-home");
    });

    it("a plain instance still shows its config directory", async () => {
      const d = recipeDaemon({
        envEffective: { CLAUDE_CONFIG_DIR: { path: "/Users/someone/real-home/.claude-demo", source: "environment", exists: false } },
      });
      renderWithDaemon(<ProviderDetail item={zaiItem()} client={d.client} />, d);
      await flush();
      expect(screen.getByTestId("provider-custom-dir-zai-claude")).toBeInTheDocument();
      expect(screen.getByTestId("provider-custom-dir-zai-claude")).toHaveTextContent("/Users/someone/real-home/.claude-demo");
    });
  });
});
