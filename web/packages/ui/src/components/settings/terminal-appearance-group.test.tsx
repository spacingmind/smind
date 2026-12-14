import { act } from "react";
import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { AppearanceSection } from "@/components/settings/appearance-section";
import { PLUGIN_THEME_TOKENS } from "@/lib/plugin-contrib";
import { CODE_FONT_FAMILY, TERMINAL_APPEARANCE_STORAGE_KEY } from "@/lib/terminal-appearance";
import { reloadAllPreferenceStores } from "@/stores/create-preference-store";
import { useImportedThemesStore } from "@/stores/imported-themes-store";
import { usePluginThemeStore } from "@/stores/plugin-theme-store";
import { useTerminalAppearanceStore } from "@/stores/terminal-appearance-store";
import { renderWithClientProp as render } from "@/test/render-with-daemon";

const preview = () => screen.getByTestId("terminal-appearance-preview");
const followSwitch = () => screen.getByRole("switch", { name: "Follow code font" });
const set = (value: string) => Object.fromEntries(PLUGIN_THEME_TOKENS.map((t) => [t, value]));

function importDusk() {
  act(() =>
    useImportedThemesStore.getState().set([
      {
        enabled: true,
        theme: { plugin: "imported", id: "dusk", qualified: "@imported:dusk", label: "Dusk", schemes: { light: set("#aabbcc"), dark: set("#112233") } },
      },
    ]),
  );
}

describe("TerminalAppearanceGroup (#1159)", () => {
  it("appearance_terminal_follows_code_font: on by default, the preview tracks the Code size step", () => {
    render(<AppearanceSection />);
    expect(followSwitch()).toHaveAttribute("aria-checked", "true");
    expect(screen.queryByRole("textbox", { name: "Terminal font family" })).toBeNull();
    expect(preview()).toHaveAttribute("data-font-family", CODE_FONT_FAMILY);
    expect(preview()).toHaveAttribute("data-font-size", "13");

    fireEvent.click(screen.getByTestId("settings-font-size-code-large"));
    expect(preview()).toHaveAttribute("data-font-size", "15");
  });

  it("appearance_terminal_font_independent_of_code: its own family and size, unaffected by the Code step", () => {
    render(<AppearanceSection />);
    fireEvent.click(followSwitch());
    expect(followSwitch()).toHaveAttribute("aria-checked", "false");

    fireEvent.change(screen.getByRole("textbox", { name: "Terminal font family" }), { target: { value: "JetBrains Mono" } });
    fireEvent.change(screen.getByRole("spinbutton", { name: "Terminal font size" }), { target: { value: "18" } });
    expect(preview()).toHaveAttribute("data-font-family", `JetBrains Mono, ${CODE_FONT_FAMILY}`);
    expect(preview()).toHaveAttribute("data-font-size", "18");

    fireEvent.click(screen.getByTestId("settings-font-size-code-small"));
    expect(preview()).toHaveAttribute("data-font-size", "18");
    expect(preview()).toHaveAttribute("data-font-family", `JetBrains Mono, ${CODE_FONT_FAMILY}`);

    // Back on: the terminal follows the code font again.
    fireEvent.click(followSwitch());
    expect(preview()).toHaveAttribute("data-font-family", CODE_FONT_FAMILY);
    expect(preview()).toHaveAttribute("data-font-size", "12");
  });

  it("an out-of-range size is not stored while typing and is clamped on blur", () => {
    render(<AppearanceSection />);
    fireEvent.click(followSwitch());
    const size = screen.getByRole("spinbutton", { name: "Terminal font size" });
    fireEvent.change(size, { target: { value: "99" } });
    expect(useTerminalAppearanceStore.getState().value.fontSize).toBe(13);
    fireEvent.blur(size);
    expect(useTerminalAppearanceStore.getState().value.fontSize).toBe(32);
  });

  it("appearance_terminal_theme_select_and_preview: picking a palette updates the preview at once", () => {
    render(<AppearanceSection />);
    expect(preview()).toHaveAttribute("data-theme-id", "");
    expect(screen.getByTestId("settings-terminal-theme-")).toHaveAttribute("aria-pressed", "true");

    fireEvent.click(screen.getByTestId("settings-terminal-theme-builtin:dark"));
    expect(preview()).toHaveAttribute("data-theme-id", "builtin:dark");
    expect(screen.getByTestId("settings-terminal-theme-builtin:dark")).toHaveAttribute("aria-pressed", "true");
    expect(useTerminalAppearanceStore.getState().value.theme?.id).toBe("builtin:dark");

    fireEvent.click(screen.getByTestId("settings-terminal-theme-"));
    expect(preview()).toHaveAttribute("data-theme-id", "");
    expect(useTerminalAppearanceStore.getState().value.theme).toBeNull();
  });

  it("an imported theme is offered as a terminal theme and keeps working after it is removed", () => {
    importDusk();
    render(<AppearanceSection />);
    fireEvent.click(screen.getByTestId("settings-terminal-theme-@imported:dusk"));
    expect(preview()).toHaveAttribute("data-theme-id", "@imported:dusk");

    act(() => useImportedThemesStore.getState().set([]));
    expect(screen.getByTestId("settings-terminal-theme-@imported:dusk")).toHaveAttribute("aria-pressed", "true");
    expect(preview()).toHaveAttribute("data-theme-id", "@imported:dusk");
  });

  it("appearance_syntax_theme_independent: the terminal theme never touches the app theme or the syntax tokens", () => {
    importDusk();
    render(<AppearanceSection />);
    fireEvent.click(screen.getByTestId("settings-terminal-theme-@imported:dusk"));
    expect(usePluginThemeStore.getState().value).toBeNull();
    expect(document.documentElement.style.getPropertyValue("--syntax-keyword")).toBe("");
    expect(document.documentElement.style.getPropertyValue("--terminal-bg")).toBe("");

    // And the other way round: choosing an app theme leaves the terminal's own choice alone.
    fireEvent.click(screen.getByTestId("settings-terminal-theme-builtin:light"));
    fireEvent.click(screen.getByTestId("settings-plugin-theme-@imported:dusk"));
    expect(usePluginThemeStore.getState().value?.id).toBe("@imported:dusk");
    expect(useTerminalAppearanceStore.getState().value.theme?.id).toBe("builtin:light");
  });

  it("appearance_terminal_settings_persist: the choices survive a reload", () => {
    const { unmount } = render(<AppearanceSection />);
    fireEvent.click(followSwitch());
    fireEvent.change(screen.getByRole("textbox", { name: "Terminal font family" }), { target: { value: "Iosevka" } });
    fireEvent.change(screen.getByRole("spinbutton", { name: "Terminal font size" }), { target: { value: "16" } });
    fireEvent.click(screen.getByTestId("settings-terminal-theme-builtin:dark"));
    unmount();

    expect(JSON.parse(window.localStorage.getItem(TERMINAL_APPEARANCE_STORAGE_KEY)!)).toMatchObject({
      followCodeFont: false,
      fontFamily: "Iosevka",
      fontSize: 16,
      theme: { id: "builtin:dark" },
    });
    act(() => reloadAllPreferenceStores());
    render(<AppearanceSection />);
    expect(followSwitch()).toHaveAttribute("aria-checked", "false");
    expect(screen.getByRole("textbox", { name: "Terminal font family" })).toHaveValue("Iosevka");
    expect(screen.getByRole("spinbutton", { name: "Terminal font size" })).toHaveValue(16);
    expect(preview()).toHaveAttribute("data-theme-id", "builtin:dark");
  });
});
