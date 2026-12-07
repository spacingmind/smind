import { screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { listSettingsSections } from "@/components/settings/settings-registry";
import "@/components/settings/permission-setup-section";
import { browserDaemon } from "@/test/browser-test-client";
import { renderWithDaemon } from "@/test/render-with-daemon";
import type { PermissionsView } from "@/lib/types";

const IDS = ["read", "write", "run", "git-local", "git-remote", "network", "packages", "host"];
const DEF: Record<string, [string, string]> = {
  "git-remote": ["ask", "allow"], network: ["ask", "ask"], packages: ["ask", "ask"], host: ["ask", "ask"],
};
function makeView(over: Partial<PermissionsView> = {}, stored: Record<string, string> = {}): PermissionsView {
  return {
    workspaceId: 1, mode: "supervised", preset: "", configured: Object.keys(stored).length > 0, rules: "version: 1\nrules: []\n", ruleCount: 0,
    presets: [
      { name: "solo", title: "Solo", description: "One lead.", mode: "supervised" },
      { name: "managed", title: "Managed", description: "A Supervisor merges.", mode: "steward" },
    ],
    floors: [{ id: "no-force-push", covers: "force pushes", level: "denied" }, { id: "money-infra", covers: "deploys", level: "human-only" }],
    scopes: IDS.map((id) => {
      const d = DEF[id] ?? ["allow", "allow"];
      const values = id === "host" ? ["ask", "deny"] : id === "network" || id === "packages" ? ["allow", "ask", "deny"] : ["allow", "ask"];
      return { id, title: id, covers: `covers ${id}`, values, defaults: { supervised: d[0], steward: d[1] }, value: stored[id] ?? d[0], stored: id in stored } as never;
    }),
    ...over,
  };
}

function render(handler: (method: string, params: any) => unknown) {
  const d = browserDaemon(handler as never);
  const base = d.client.call.bind(d.client);
  (d.client as any).call = async (method: string, params?: unknown) => {
    if (method.startsWith("workspace.permissions.")) {
      d.calls.push({ method, params });
      return handler(method, params);
    }
    return base(method, params);
  };
  const section = listSettingsSections().find((s) => s.id === "permission-setup");
  if (!section) throw new Error("permission-setup did not register");
  renderWithDaemon(<>{section.render({ client: d.client as never, events: null })}</>, d);
  return d;
}

async function next(times: number) {
  for (let i = 0; i < times; i++) fireEvent.click(await screen.findByTestId("permission-next"));
}

describe("permission setup wizard", () => {
  it("walks preset, mode, eight scopes, floors and summary, then applies every scope on a first run", async () => {
    const d = render((method) => (method === "workspace.permissions.apply" ? makeView({}, { read: "allow" }) : makeView()));
    fireEvent.click(await screen.findByTestId("permission-run"));
    expect(screen.getByTestId("permission-wizard")).toHaveAttribute("data-step", "preset");
    expect(screen.getByTestId("permission-next")).toBeDisabled();
    fireEvent.click(screen.getByTestId("permission-preset-managed"));
    expect(screen.getByTestId("permission-next")).toBeEnabled();
    await next(1);
    expect(screen.getByTestId("permission-mode-steward")).toHaveAttribute("aria-checked", "true");
    await next(1);
    for (const id of IDS) {
      expect(screen.getByTestId("permission-wizard")).toHaveAttribute("data-step", `scope-${id}`);
      if (id === "git-remote") expect(screen.getByTestId("permission-scope-git-remote-allow")).toHaveAttribute("aria-checked", "true");
      if (id === "network") fireEvent.click(screen.getByTestId("permission-scope-network-deny"));
      await next(1);
    }
    expect(screen.getByTestId("permission-floors")).toHaveTextContent("No force pushes");
    expect(screen.getByTestId("permission-floors")).not.toHaveTextContent("no-force-push");
    expect(screen.getByTestId("permission-floors")).toHaveTextContent("Human only");
    await next(1);
    expect(screen.getByTestId("permission-summary-network").closest("[data-slot=settings-row]")).toHaveClass("flex-row", "py-2");
    expect(screen.getByTestId("permission-summary-network")).toHaveTextContent("Deny");
    expect(screen.getByTestId("permission-summary-git-remote")).toHaveTextContent("Allow");
    fireEvent.click(screen.getByTestId("permission-apply"));
    await waitFor(() => expect(d.calls.some((c) => c.method === "workspace.permissions.apply")).toBe(true));
    const call = d.calls.find((c) => c.method === "workspace.permissions.apply")!.params as any;
    expect(call).toMatchObject({ preset: "managed", mode: "steward" });
    expect(Object.keys(call.scopes).sort()).toEqual([...IDS].sort());
    expect(call.scopes.network).toBe("deny");
  });

  it("on a re-run shows current values and sends only what changed", async () => {
    const stored = Object.fromEntries(IDS.map((id) => [id, (DEF[id] ?? ["allow"])[0]]));
    stored.network = "allow";
    const d = render(() => makeView({ preset: "solo" }, stored));
    expect(await screen.findByTestId("permission-current-network")).toHaveTextContent("Allow");
    fireEvent.click(screen.getByTestId("permission-run"));
    await next(2);
    expect(screen.getByTestId("permission-scope-read-allow")).toHaveAttribute("aria-checked", "true");
    await next(4);
    expect(screen.getByTestId("permission-wizard")).toHaveAttribute("data-step", "scope-git-remote");
    fireEvent.click(screen.getByTestId("permission-scope-git-remote-allow"));
    await next(1);
    expect(screen.getByTestId("permission-scope-network-allow")).toHaveAttribute("aria-checked", "true");
    await next(4);
    fireEvent.click(await screen.findByTestId("permission-apply"));
    await waitFor(() => expect(d.calls.some((c) => c.method === "workspace.permissions.apply")).toBe(true));
    const call = d.calls.find((c) => c.method === "workspace.permissions.apply")!.params as any;
    expect(call.scopes).toEqual({ "git-remote": "allow" });
  });

  it("offers no control for a fixed floor and never lists host as allow", async () => {
    render(() => makeView());
    fireEvent.click(await screen.findByTestId("permission-run"));
    fireEvent.click(await screen.findByTestId("permission-preset-solo"));
    await next(2 + 7);
    expect(screen.getByTestId("permission-wizard")).toHaveAttribute("data-step", "scope-host");
    expect(screen.queryByTestId("permission-scope-host-allow")).toBeNull();
    await next(1);
    expect(screen.getByTestId("permission-floors").querySelectorAll("button, input")).toHaveLength(0);
  });
});
