import { fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { AppearanceSection } from "@/components/settings/appearance-section";
import { readCelebrateFinishedWork } from "@/hooks/use-celebrate-finished-work";
import { reloadAllPreferenceStores } from "@/stores/create-preference-store";
import { renderWithClientProp as render } from "@/test/render-with-daemon";

/** Extracts the one `text-ui-*` font-size utility present in a className string, if any. */
function textUiSize(className: string): string | undefined {
  return className.match(/\btext-ui-(?:xl|lg|base|caption|sm|xs)\b/)?.[0];
}

afterEach(() => {
  window.localStorage.clear();
  reloadAllPreferenceStores();
  document.documentElement.className = "";
  document.documentElement.style.cssText = "";
  delete document.documentElement.dataset.reducedMotion;
  delete document.documentElement.dataset.highContrast;
  window.matchMedia = ((query: string) =>
    ({
      matches: false,
      media: query,
      addEventListener() {},
      removeEventListener() {},
      addListener() {},
      removeListener() {},
      dispatchEvent: () => false,
      onchange: null,
    }) as unknown as MediaQueryList) as unknown as typeof window.matchMedia;
});

/**
 * Regression coverage for the tailwind-merge bug lib/utils.ts's cn() comment
 * describes: before `text-ui-*` was registered under tailwind-merge's
 * `font-size` group, appending a bare `text-{color}` utility after a
 * `text-ui-*` size class in the same cn() call silently dropped the size
 * (mis-resolved as a `text-color` conflict). The StepGroup segmented
 * control's selected button is exactly this shape -- its Button base
 * classes include `text-ui-base`, and the selected variant appends
 * `bg-selected` (no color class, so it's safe today), but the *un*selected
 * siblings and the selected one must still land on the identical
 * `text-ui-*` token, not one inherited from ambient context.
 */
describe("AppearanceSection StepGroup", () => {
  it("gives the selected and unselected theme step buttons the same text-ui-* size", () => {
    render(<AppearanceSection />);

    const selected = screen.getByTestId("settings-theme-system"); // default preference is "system"
    const unselected = screen.getByTestId("settings-theme-light");

    expect(selected).toHaveAttribute("aria-pressed", "true");
    expect(unselected).toHaveAttribute("aria-pressed", "false");

    const selectedSize = textUiSize(selected.className);
    const unselectedSize = textUiSize(unselected.className);

    expect(selectedSize).toBeDefined();
    expect(selectedSize).toBe(unselectedSize);
  });

  it("gives every font-size axis's step buttons the same text-ui-* size regardless of which is selected", () => {
    render(<AppearanceSection />);

    for (const axis of ["interface", "content", "code"]) {
      const small = screen.getByTestId(`settings-font-size-${axis}-small`);
      const medium = screen.getByTestId(`settings-font-size-${axis}-medium`);
      const large = screen.getByTestId(`settings-font-size-${axis}-large`);
      const sizes = [small, medium, large].map((el) => textUiSize(el.className));

      expect(sizes.every((s) => s !== undefined)).toBe(true);
      expect(new Set(sizes).size).toBe(1);
    }
  });
});

describe("AppearanceSection celebrate switch", () => {
  it("appearance_has_the_celebrate_switch_off_by_default", () => {
    render(<AppearanceSection />);
    const sw = screen.getByRole("switch", { name: "Celebrate finished work" });
    expect(sw).toHaveAttribute("aria-checked", "false");
    fireEvent.click(sw);
    expect(screen.getByRole("switch", { name: "Celebrate finished work" })).toHaveAttribute("aria-checked", "true");
    expect(readCelebrateFinishedWork()).toBe(true);
  });
});

describe("AppearanceSection accent picker", () => {
  it("shows six accent swatches and persists the choice", () => {
    render(<AppearanceSection />);
    const group = screen.getByRole("radiogroup", { name: "Accent colour" });
    expect(group).toBeInTheDocument();
    const radios = screen.getAllByRole("radio");
    // 6 accent swatches; other controls may not be radios
    const accentRadios = radios.filter((r) => r.getAttribute("data-testid")?.startsWith("settings-accent-"));
    expect(accentRadios).toHaveLength(6);
    expect(screen.getByTestId("settings-accent-neutral")).toHaveAttribute("aria-checked", "true");

    fireEvent.click(screen.getByTestId("settings-accent-blue"));
    expect(screen.getByTestId("settings-accent-blue")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("settings-accent-neutral")).toHaveAttribute("aria-checked", "false");
    expect(window.localStorage.getItem("smind:accent")).toBe("blue");
  });
});

function setReducedMotion(reduce: boolean) {
  window.matchMedia = ((query: string) =>
    ({
      matches: query.includes("prefers-reduced-motion") ? reduce : false,
      media: query,
      addEventListener() {},
      removeEventListener() {},
      addListener() {},
      removeListener() {},
      dispatchEvent: () => false,
      onchange: null,
    }) as unknown as MediaQueryList) as unknown as typeof window.matchMedia;
}

describe("AppearanceSection accessibility", () => {
  it("appearance_reduced_motion_default_from_os", () => {
    setReducedMotion(true);
    render(<AppearanceSection />);
    expect(document.documentElement.dataset.reducedMotion).toBe("true");
    expect(screen.getByTestId("settings-motion-system")).toHaveAttribute("aria-pressed", "true");
  });

  it("appearance_reduced_motion_override", () => {
    setReducedMotion(true);
    render(<AppearanceSection />);
    fireEvent.click(screen.getByTestId("settings-motion-no-preference"));
    expect(document.documentElement.dataset.reducedMotion).toBe("false");
    fireEvent.click(screen.getByTestId("settings-motion-reduce"));
    expect(document.documentElement.dataset.reducedMotion).toBe("true");
  });

  it("appearance_high_contrast_light_and_dark", () => {
    render(<AppearanceSection />);
    const sw = screen.getByRole("switch", { name: "High contrast" });
    expect(sw).toHaveAttribute("aria-checked", "false");
    fireEvent.click(sw);
    expect(document.documentElement.dataset.highContrast).toBe("true");
    document.documentElement.classList.add("dark");
    expect(document.documentElement.dataset.highContrast).toBe("true");
    fireEvent.click(screen.getByRole("switch", { name: "High contrast" }));
    expect(document.documentElement.dataset.highContrast).toBeUndefined();
  });

  it("appearance_animations_respect_preference", () => {
    setReducedMotion(false);
    render(<AppearanceSection />);
    expect(document.documentElement.dataset.reducedMotion).toBe("false");
    fireEvent.click(screen.getByTestId("settings-motion-reduce"));
    expect(document.documentElement.dataset.reducedMotion).toBe("true");
    fireEvent.click(screen.getByTestId("settings-motion-no-preference"));
    expect(document.documentElement.dataset.reducedMotion).toBe("false");
  });
});
