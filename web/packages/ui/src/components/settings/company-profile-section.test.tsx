import { screen, waitFor, fireEvent } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { listSettingsSections } from "@/components/settings/settings-registry";
import "@/components/settings/company-profile-section";
import { browserDaemon } from "@/test/browser-test-client";
import { renderWithDaemon } from "@/test/render-with-daemon";
import type { CompanyProfile, CompanyProfileView } from "@/lib/types";

const EMPTY: CompanyProfile = { product: "", customers: "", voice: "", neverDo: "", links: "" };

function previewFor(p: CompanyProfile): string {
  const parts = [
    ["Product", p.product],
    ["Customers", p.customers],
    ["Voice", p.voice],
    ["Never do", p.neverDo],
    ["Links", p.links],
  ].filter(([, v]) => v.trim() !== "");
  if (parts.length === 0) return "";
  return `[Company profile from the Human]\n${parts.map(([l, v]) => `${l}:\n${v.trim()}\n`).join("")}[End of company profile]\n`;
}

function view(p: CompanyProfile): CompanyProfileView {
  return { profile: p, preview: previewFor(p), maxFieldBytes: 4096, maxBytes: 8192, promptCapBytes: 3072 };
}

function renderSection(handler: (method: string, params: any) => unknown) {
  const d = browserDaemon(handler);
  const base = d.client.call.bind(d.client);
  (d.client as any).call = async (method: string, params?: unknown) => {
    if (method.startsWith("company.profile.")) {
      d.calls.push({ method, params });
      return handler(method, params);
    }
    return base(method, params);
  };
  const section = listSettingsSections().find((s) => s.id === "company-profile");
  if (!section) throw new Error("company-profile section did not register");
  renderWithDaemon(<>{section.render({ client: d.client as never, events: null })}</>, d);
  return d;
}

describe("company profile settings", () => {
  it("registers in Agents", () => {
    const s = listSettingsSections().find((x) => x.id === "company-profile");
    expect(s?.label).toBe("Company profile");
    expect(s?.groupLabel).toBe("Agents");
  });

  it("shows nothing for an empty profile, then saves fields and shows the daemon's preview", async () => {
    let stored = EMPTY;
    const d = renderSection((method, params) => {
      if (method === "company.profile.set") stored = { ...EMPTY, ...params.profile };
      return view(stored);
    });
    await waitFor(() => expect(screen.getByTestId("company-profile-preview-empty")).toBeInTheDocument());
    expect(screen.getByTestId("company-profile-save")).toBeDisabled();

    fireEvent.change(screen.getByTestId("company-profile-product"), { target: { value: "Invoicing for bakeries" } });
    fireEvent.change(screen.getByTestId("company-profile-neverDo"), { target: { value: "Promise refunds." } });
    fireEvent.click(screen.getByTestId("company-profile-save"));

    await waitFor(() => expect(screen.getByTestId("company-profile-preview")).toHaveTextContent("Invoicing for bakeries"));
    expect(screen.getByTestId("company-profile-preview")).toHaveTextContent("Never do:");
    const set = d.calls.find((c) => c.method === "company.profile.set");
    expect((set?.params as { profile: CompanyProfile }).profile).toEqual({ ...EMPTY, product: "Invoicing for bakeries", neverDo: "Promise refunds." });
  });

  it("blocks a field over the cap and shows a save error", async () => {
    renderSection((method) => {
      if (method === "company.profile.set") throw new Error("company.profile.set is not available to agents");
      return view(EMPTY);
    });
    await waitFor(() => expect(screen.getByTestId("company-profile-voice")).toBeInTheDocument());

    fireEvent.change(screen.getByTestId("company-profile-voice"), { target: { value: "x".repeat(4097) } });
    expect(screen.getByTestId("company-profile-field-over")).toHaveTextContent("Voice is over the 4096 byte limit.");
    expect(screen.getByTestId("company-profile-save")).toBeDisabled();

    fireEvent.change(screen.getByTestId("company-profile-voice"), { target: { value: "Warm and short." } });
    fireEvent.click(screen.getByTestId("company-profile-save"));
    await waitFor(() => expect(screen.getByTestId("company-profile-save-error")).toHaveTextContent("not available to agents"));
  });
});
