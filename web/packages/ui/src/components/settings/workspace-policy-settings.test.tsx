import { screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { listSettingsSections } from "@/components/settings/settings-registry";
import "@/components/settings/workspace-policy-section";
import { browserDaemon } from "@/test/browser-test-client";
import { renderWithDaemon } from "@/test/render-with-daemon";

function renderSection(handler: (method: string, params: unknown) => unknown) {
  const d = browserDaemon(handler);
  // extend browserDaemon call to handle workspace policy and profiles
  const base = d.client.call.bind(d.client);
  (d.client as any).call = async (method: string, params?: unknown) => {
    if (method === "workspace.policy.get" || method === "workspace.policy.set" || method === "profile.list") {
      d.calls.push({ method, params });
      return handler(method, params);
    }
    return base(method, params);
  };
  const section = listSettingsSections().find((s) => s.id === "workspace-policy");
  if (!section) throw new Error("workspace-policy section did not register");
  renderWithDaemon(<>{section.render({ client: d.client as never, events: null })}</>, d);
  return d;
}

describe("workspace policy settings", () => {
  it("registers in Safety & usage", () => {
    const s = listSettingsSections().find((x) => x.id === "workspace-policy");
    expect(s?.label).toBe("Workspace policy");
    expect(s?.groupLabel).toBe("Safety & usage");
  });

  it("loads and saves policy", async () => {
    let pol: any = { dataClass: "private", allowProfiles: [], denyProfiles: [], allowProviders: [], denyProviders: [], allowModels: [], denyModels: [], defaultProfileId: null, defaultModel: "" };
    const d = renderSection((method, params: any) => {
      if (method === "profile.list") return [];
      if (method === "workspace.policy.get") return pol;
      if (method === "workspace.policy.set") { pol = params.policy; return pol; }
      return undefined;
    });
    await waitFor(() => expect(screen.getByTestId("workspace-policy-data-class")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("workspace-policy-save"));
    await waitFor(() => expect(d.calls.some((c) => c.method === "workspace.policy.set")).toBe(true));
  });
});
