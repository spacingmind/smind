import { act } from "react";
import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { FakeUsageDaemon } from "@/test/usage-test-client";
import { renderWithDaemon } from "@/test/render-with-daemon";
import { RemoveAccountDialog } from "@/components/providers/account-actions";
import type { Account, ProviderInfo } from "@/lib/types";

const account: Account = { id: 7, provider: "anthropic", label: "work-max", credentialType: "oauth", createdAt: "", updatedAt: "" };
const providers = [{ id: "claude-native", label: "Claude Code", kind: "cli", credentialKind: "oauth", accountProvider: "anthropic" }] as unknown as ProviderInfo[];

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

function open(usesCliLogin: boolean, accounts: Account[]): void {
  const d = new FakeUsageDaemon([]);
  renderWithDaemon(
    <RemoveAccountDialog
      client={d.client}
      account={account}
      providers={providers}
      accounts={accounts}
      usesCliLogin={usesCliLogin}
      onRemoved={() => {}}
      onOpenChange={() => {}}
    />,
    d,
  );
}

describe("RemoveAccountDialog", () => {
  it("remove_dialog_names_account_and_fallback", async () => {
    open(true, [account]);
    await flush();
    expect(screen.getByText("work-max")).toBeInTheDocument();
    expect(screen.getByTestId("provider-remove-fallback-7")).toHaveTextContent("the next run uses the CLI login");
  });

  it("says runs have no account after removing the last account of a key provider", async () => {
    open(false, [account]);
    await flush();
    expect(screen.getByTestId("provider-remove-fallback-7")).toHaveTextContent("runs on this provider have no account");
  });

  it("has no fallback line while a sibling account remains", async () => {
    open(true, [account, { ...account, id: 8, label: "second" }]);
    await flush();
    expect(screen.queryByTestId("provider-remove-fallback-7")).not.toBeInTheDocument();
  });
});
