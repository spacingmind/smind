import { act } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { PluginThemeApplier } from "@/components/plugin-theme-applier";
import { AppearanceSection } from "@/components/settings/appearance-section";
import { readThemeFiles } from "@/components/settings/imported-themes-group";
import { ThemeProvider } from "@/hooks/use-theme";
import { IMPORTED_THEMES_STORAGE_KEY, IMPORTED_THEME_PREFIX } from "@/lib/imported-themes";
import { PLUGIN_THEME_TOKENS } from "@/lib/plugin-contrib";
import { reloadAllPreferenceStores } from "@/stores/create-preference-store";
import { useImportedThemesStore } from "@/stores/imported-themes-store";
import { usePluginThemeStore } from "@/stores/plugin-theme-store";
import { renderWithClientProp as render } from "@/test/render-with-daemon";

const set = (value: string) => Object.fromEntries(PLUGIN_THEME_TOKENS.map((t) => [t, value]));
const bg = () => document.documentElement.style.getPropertyValue("--background");

function themeFile(name: string, body: unknown): File {
  return new File([JSON.stringify(body)], name, { type: "application/json" });
}

function blobText(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result));
    reader.onerror = () => reject(reader.error);
    reader.readAsText(blob);
  });
}

async function pick(testId: string, files: File[]) {
  const input = screen.getByTestId(testId) as HTMLInputElement;
  await act(async () => {
    fireEvent.change(input, { target: { files } });
  });
}

function mount() {
  return render(
    <ThemeProvider>
      <PluginThemeApplier />
      <AppearanceSection />
    </ThemeProvider>,
  );
}

afterEach(() => {
  window.localStorage.clear();
  reloadAllPreferenceStores();
  document.documentElement.className = "";
  document.documentElement.style.cssText = "";
  vi.restoreAllMocks();
});

describe("ImportedThemesGroup", () => {
  it("appearance_theme_import_valid_file: imports a file, shows it supported, lists it in the picker and applies it", async () => {
    mount();
    await pick("imported-theme-file-input", [themeFile("dusk.json", { id: "dusk", label: "Dusk", light: set("#aabbcc"), dark: set("#112233") })]);
    await waitFor(() => expect(screen.getByTestId("imported-theme-result")).toHaveAttribute("data-supported", "true"));
    expect(screen.getByTestId("imported-theme-dusk")).toBeInTheDocument();
    expect(screen.getByTestId("imported-theme-preview-dusk-light")).toBeInTheDocument();
    expect(window.localStorage.getItem(IMPORTED_THEMES_STORAGE_KEY)).toContain("dusk");

    fireEvent.click(screen.getByTestId(`settings-plugin-theme-${IMPORTED_THEME_PREFIX}dusk`));
    expect(usePluginThemeStore.getState().value?.id).toBe(`${IMPORTED_THEME_PREFIX}dusk`);
    await waitFor(() => expect(bg()).toBe("#aabbcc"));
  });

  it("appearance_theme_import_invalid_rejected: an invalid file is reported unsupported with its reasons and not added", async () => {
    mount();
    await pick("imported-theme-file-input", [themeFile("bad.json", { light: { "--background": "url(x)" } })]);
    await waitFor(() => expect(screen.getByTestId("imported-theme-result")).toHaveAttribute("data-supported", "false"));
    expect(screen.getByTestId("imported-theme-results")).toHaveTextContent("Unsupported");
    expect(screen.getByTestId("imported-theme-results")).toHaveTextContent("missing");
    expect(useImportedThemesStore.getState().value).toEqual([]);
  });

  it("appearance_theme_import_missing_scheme_fallback: a dark-only theme notes the missing light variant and leaves light alone", async () => {
    mount();
    await pick("imported-theme-file-input", [themeFile("night.json", { id: "night", label: "Night", dark: set("#010203") })]);
    await waitFor(() => expect(screen.getByTestId("imported-theme-night")).toBeInTheDocument());
    expect(screen.getByTestId("imported-theme-night")).toHaveTextContent("No light variant: the default light theme stays.");
    fireEvent.click(screen.getByTestId("imported-theme-use-night"));
    expect(usePluginThemeStore.getState().value?.id).toBe(`${IMPORTED_THEME_PREFIX}night`);
    // Light is the resolved scheme here and the theme declares only dark: nothing is applied.
    expect(bg()).toBe("");
    expect(screen.getByTestId("settings-plugin-theme-note")).toHaveTextContent("Night has no light variant");
  });

  it("appearance_theme_remove_and_disable: disabling drops it from the picker and the page; removing deletes it", async () => {
    mount();
    await pick("imported-theme-file-input", [themeFile("dusk.json", { id: "dusk", label: "Dusk", light: set("#aabbcc") })]);
    await waitFor(() => expect(screen.getByTestId("imported-theme-dusk")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("imported-theme-use-dusk"));
    await waitFor(() => expect(bg()).toBe("#aabbcc"));

    fireEvent.click(screen.getByTestId("imported-theme-enabled-dusk"));
    expect(useImportedThemesStore.getState().value[0]?.enabled).toBe(false);
    expect(usePluginThemeStore.getState().value).toBeNull();
    await waitFor(() => expect(bg()).toBe(""));
    expect(screen.queryByTestId(`settings-plugin-theme-${IMPORTED_THEME_PREFIX}dusk`)).toBeNull();
    expect(screen.getByTestId("imported-theme-use-dusk")).toBeDisabled();

    fireEvent.click(screen.getByTestId("imported-theme-enabled-dusk"));
    expect(screen.getByTestId(`settings-plugin-theme-${IMPORTED_THEME_PREFIX}dusk`)).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("imported-theme-remove-dusk"));
    expect(screen.queryByTestId("imported-theme-dusk")).toBeNull();
    expect(window.localStorage.getItem(IMPORTED_THEMES_STORAGE_KEY)).toBeNull();
  });

  it("appearance_theme_export_roundtrip: exports the theme in use and the file imports back unchanged", async () => {
    mount();
    expect(screen.getByTestId("imported-theme-export")).toBeDisabled();
    const original = { smindTheme: 1, id: "dusk", label: "Dusk", light: set("#aabbcc"), dark: set("#112233") };
    await pick("imported-theme-file-input", [themeFile("dusk.json", original)]);
    await waitFor(() => expect(screen.getByTestId("imported-theme-dusk")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("imported-theme-use-dusk"));

    const saved: Blob[] = [];
    const create = vi.fn((blob: Blob) => {
      saved.push(blob);
      return "blob:theme";
    });
    Object.assign(URL, { createObjectURL: create, revokeObjectURL: vi.fn() });
    fireEvent.click(screen.getByTestId("imported-theme-export"));
    expect(create).toHaveBeenCalledTimes(1);
    const text = await blobText(saved[0]!);
    expect(JSON.parse(text)).toEqual(original);

    const [again] = await readThemeFiles([new File([text], "dusk.smind-theme.json")], false);
    expect(again?.ok).toBe(true);
  });

  it("a folder import reads only its .json files", async () => {
    const results = await readThemeFiles(
      [themeFile("a.json", { id: "a", light: set("#fff") }), new File(["# readme"], "README.md")],
      true,
    );
    expect(results.map((r) => [r.fileName, r.ok])).toEqual([["a.json", true]]);
  });
});
