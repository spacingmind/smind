import { act } from "react";
import { fireEvent, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, beforeAll } from "vitest";

import { FakeUsageDaemon } from "@/test/usage-test-client";
import { renderWithDaemon } from "@/test/render-with-daemon";
import { ProvidersScreen } from "@/components/providers/providers-screen";
import { useProvidersViewStore } from "@/stores/providers-view-store";
import { queryKeys } from "@/lib/query-keys";
import type { ProviderListResult } from "@/lib/types";
import { preloadProviderDetail } from "@/components/providers/providers-screen";
import { preloadAddProviderDialogs } from "@/components/settings/providers-section";
beforeAll(async () => {
  // The detail page and the Add provider panels are code-split: load them so the first render shows them.
  await Promise.all([preloadProviderDetail(), preloadAddProviderDialogs()]);
});

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

function emptyDaemon(providers: unknown[]): FakeUsageDaemon {
  const d = new FakeUsageDaemon([]);
  d.providers = { providers } as unknown as ProviderListResult;
  d.accounts = [];
  return d;
}

describe("FirstAccountCard", () => {
  beforeEach(() => useProvidersViewStore.getState().reset());

  it("empty_state_one_card_per_provider_with_state_and_action", async () => {
    const d = emptyDaemon([
      { id: "claude-native", label: "Claude Code", kind: "cli", credentialKind: "oauth", accountProvider: "anthropic" },
      { id: "glm", label: "GLM", kind: "cli" },
      { id: "kimi", label: "Kimi", credentialKind: "api-key", accountProvider: "kimi" },
    ]);
    const view = renderWithDaemon(<ProvidersScreen client={d.client} />, d);
    await flush();
    await flush();
    await act(async () => {
      view.queryClient().setQueryData(queryKeys.providerTest("claude-native"), { ok: false, detail: "not signed in" });
      view.queryClient().setQueryData(queryKeys.providerTest("glm"), { ok: false, detail: "executable file not found in $PATH" });
      view.queryClient().setQueryData(queryKeys.providerTest("kimi"), { ok: false, detail: "no account configured" });
    });
    // One card per provider, each with its own state line and action.
    for (const id of ["claude-native", "glm", "kimi"]) {
      expect(screen.getByTestId(`provider-empty-card-${id}`)).toBeInTheDocument();
      expect(screen.getByTestId(`provider-empty-state-${id}`).textContent).not.toBe("");
    }
    expect(screen.getByTestId("first-account-connect-kimi")).toHaveTextContent("Add Kimi key");
    expect(screen.getByTestId("first-account-connect-claude-native")).toHaveTextContent("Connect Claude Code");
    expect(screen.getByTestId("provider-empty-state-glm")).toHaveTextContent("Not installed");
    expect(screen.getByTestId("first-account-guide-glm")).toHaveTextContent("Install guide");
    expect(screen.queryByTestId("first-account-connect-glm")).not.toBeInTheDocument();

    await act(async () => {
      fireEvent.click(screen.getByTestId("first-account-connect-kimi"));
    });
    const state = useProvidersViewStore.getState();
    expect(state.selectedProviderId).toBe("kimi");
    expect(state.connectProviderId).toBe("kimi");
    expect(state.view).toBe("detail");
  });

  it("shows a message instead of cards for an empty catalog", async () => {
    const d = emptyDaemon([]);
    renderWithDaemon(<ProvidersScreen client={d.client} />, d);
    await flush();
    await flush();
    expect(screen.getByTestId("first-account-card")).toHaveTextContent(/No providers available|Loading providers|Your providers/);
  });
});
