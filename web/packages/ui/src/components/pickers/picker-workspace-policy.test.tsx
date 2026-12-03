import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ProviderModelPicker, type PickerProfileRow } from "@/components/pickers/provider-model-picker";
import { buildBrowserProviders } from "@/lib/model-browser";
import type { ProviderInfo } from "@/lib/types";

const finePointerMatchMedia = ((q: string) => ({
  matches: q === "(pointer: fine)", media: q, onchange: null,
  addListener: () => {}, removeListener: () => {}, addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
})) as unknown as typeof window.matchMedia;

vi.mock("@/hooks/use-mobile", () => ({ useIsMobile: () => false }));

const INFOS: ProviderInfo[] = [
  { id: "glm", label: "GLM", models: [{ id: "m1", label: "M1" }, { id: "m2", label: "M2" }] },
];

const PROFILES: PickerProfileRow[] = [
  { id: "1", name: "Allowed", summary: "ok", provider: "glm", model: "m1" },
  { id: "2", name: "Denied", summary: "no", provider: "glm", model: "m1", unavailableReason: "denied by workspace policy" },
];

describe("picker workspace policy", () => {
  it("shows disallowed profile disabled with reason", () => {
    window.matchMedia = finePointerMatchMedia;
    render(
      <ProviderModelPicker
        providers={buildBrowserProviders(INFOS, {})}
        selectedProvider="glm"
        selectedModel="m1"
        boundProvider={null}
        disabled={false}
        profileRows={PROFILES}
        baseAgentId={null}
        custom={false}
        onSelect={vi.fn()}
        onApplyProfile={vi.fn()}
        onClearAgent={vi.fn()}
      />
    );
    // open the picker and navigate to root so profile rows are visible
    fireEvent.click(screen.getByTestId("composer-model-picker"));
    const back = screen.queryByTestId("model-picker-back");
    if (back) fireEvent.click(back);
    expect(screen.getByTestId("model-profile-row-2")).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByTestId("model-profile-reason-2")).toHaveTextContent("denied by workspace policy");
  });
});
