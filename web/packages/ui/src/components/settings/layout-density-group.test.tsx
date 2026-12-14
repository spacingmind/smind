import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { LayoutDensityGroup } from "@/components/settings/layout-density-group";
import { RunFooter } from "@/components/timeline/run-footer";
import { LAYOUT_PREFERENCES_STORAGE_KEY } from "@/lib/layout-density";
import { reloadAllPreferenceStores } from "@/stores/create-preference-store";
import { applyStoredLayoutPreferences } from "@/stores/layout-preferences-store";

afterEach(() => {
  window.localStorage.clear();
  reloadAllPreferenceStores();
  const root = document.documentElement;
  delete root.dataset.density;
  delete root.dataset.transcriptDensity;
  delete root.dataset.uiZoom;
  root.style.cssText = "";
});

describe("LayoutDensityGroup", () => {
  it("appearance_density_compact_comfortable_spacious: each density step lands on <html>", () => {
    render(<LayoutDensityGroup />);
    expect(screen.getByTestId("settings-density-comfortable")).toHaveAttribute("aria-pressed", "true");
    expect(document.documentElement.dataset.density).toBe("comfortable");
    for (const step of ["compact", "spacious", "comfortable"]) {
      fireEvent.click(screen.getByTestId(`settings-density-${step}`));
      expect(document.documentElement.dataset.density).toBe(step);
      expect(screen.getByTestId(`settings-density-${step}`)).toHaveAttribute("aria-pressed", "true");
    }
  });

  it("appearance_zoom_scales_interface: a zoom step sets the zoom factor, 100% clears it", () => {
    render(<LayoutDensityGroup />);
    fireEvent.click(screen.getByTestId("settings-ui-zoom-125"));
    expect(document.documentElement.dataset.uiZoom).toBe("125");
    expect(document.documentElement.style.getPropertyValue("--ui-zoom")).toBe("1.25");
    fireEvent.click(screen.getByTestId("settings-ui-zoom-100"));
    expect(document.documentElement.dataset.uiZoom).toBeUndefined();
  });

  it("appearance_transcript_density_compact: compact marks the document and a finished run's metadata is the part it hides", () => {
    render(<LayoutDensityGroup />);
    fireEvent.click(screen.getByTestId("settings-transcript-density-compact"));
    expect(document.documentElement.dataset.transcriptDensity).toBe("compact");

    const run = { id: "r", provider: "glm", status: "done" as const, startedAt: "2026-10-23T09:59:00Z", finishedAt: "2026-10-23T09:59:54Z", stopReason: "end_turn" };
    const { rerender } = render(<RunFooter run={run} />);
    expect(screen.getByTestId("run-meta")).toHaveAttribute("data-transcript-meta", "routine");
    // An abnormal ending carries a sentence (and maybe an action): never hidden.
    rerender(<RunFooter run={{ ...run, status: "error", err: "boom" }} />);
    expect(screen.getByTestId("run-meta")).not.toHaveAttribute("data-transcript-meta");
  });

  it("appearance_density_persists_per_device: the choice is stored and restored on the next launch", () => {
    render(<LayoutDensityGroup />);
    fireEvent.click(screen.getByTestId("settings-density-compact"));
    fireEvent.click(screen.getByTestId("settings-transcript-density-spacious"));
    fireEvent.click(screen.getByTestId("settings-ui-zoom-90"));
    expect(JSON.parse(window.localStorage.getItem(LAYOUT_PREFERENCES_STORAGE_KEY)!)).toEqual({
      density: "compact",
      zoom: 90,
      transcript: "spacious",
    });

    // A new launch: the document starts bare and main.tsx's pre-paint restores it from storage.
    const root = document.documentElement;
    delete root.dataset.density;
    delete root.dataset.transcriptDensity;
    delete root.dataset.uiZoom;
    root.style.cssText = "";
    reloadAllPreferenceStores();
    applyStoredLayoutPreferences();
    expect(root.dataset.density).toBe("compact");
    expect(root.dataset.transcriptDensity).toBe("spacious");
    expect(root.dataset.uiZoom).toBe("90");
  });

  it("appearance_density_does_not_break_mobile_breakpoint: density and zoom change no viewport width the layout switches at", () => {
    const before = window.innerWidth;
    render(<LayoutDensityGroup />);
    fireEvent.click(screen.getByTestId("settings-density-spacious"));
    fireEvent.click(screen.getByTestId("settings-ui-zoom-125"));
    // Only attributes and the zoom factor change: nothing resizes the viewport the breakpoints are measured against.
    expect(window.innerWidth).toBe(before);
    expect(document.documentElement.style.width).toBe("");
    expect(document.documentElement.style.minWidth).toBe("");
  });
});
