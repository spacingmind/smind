
import { registerSettingsSection } from "@/components/settings/settings-registry";
import { SettingsGroup, SettingsRow } from "@/components/settings/settings-layout";
import { StepGroup } from "@/components/ui/step-group";
import { Switch } from "@/components/ui/switch";
import { useAccentStore } from "@/stores/accent-store";
import { useAppearanceAccessibility } from "@/hooks/use-appearance-accessibility";
import { useCelebrateFinishedWork } from "@/hooks/use-celebrate-finished-work";
import { useFontSizes } from "@/hooks/use-font-sizes";
import { usePluginThemes } from "@/hooks/use-plugin-contributions";
import { applyWindowOpacity, useTheme } from "@/hooks/use-theme";
import { desktop, isDesktop, type DesktopAppearance, type TaskWindowTheme, type VibrancyMaterial } from "@/lib/platform";
import { useEffect, useState } from "react";
import { ACCENT_SWATCHES } from "@/lib/accent";
import { usePluginThemeStore } from "@/stores/plugin-theme-store";
import { ImportedThemesGroup } from "@/components/settings/imported-themes-group";
import { AppearanceSyncGroup } from "@/components/settings/appearance-sync-group";
import { LayoutDensityGroup } from "@/components/settings/layout-density-group";
import { TerminalAppearanceGroup } from "@/components/settings/terminal-appearance-group";
import { useEnabledImportedThemes } from "@/stores/imported-themes-store";
import type { FontSizes, FontSizeStep, MotionPreference } from "@/lib/settings-preferences";
import type { ThemePreference } from "@/lib/theme";
import { Icons } from "@/lib/icons";
import { cn } from "@/lib/utils";

const THEME_OPTIONS: { value: ThemePreference; label: string }[] = [
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
  { value: "system", label: "System" },
];

const MATERIAL_OPTIONS: { value: VibrancyMaterial; label: string }[] = [
  { value: "sidebar", label: "Sidebar" },
  { value: "window", label: "Window" },
  { value: "hud", label: "HUD" },
  { value: "menu", label: "Menu" },
];

const TASK_THEME_OPTIONS: { value: TaskWindowTheme; label: string }[] = [
  { value: "inherit", label: "Same as app" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
  { value: "system", label: "System" },
];

/** Desktop-only native chrome controls (#1160): vibrancy, its material, window opacity, task-window theme. */
function DesktopWindowGroup() {
  const [appearance, setAppearance] = useState<DesktopAppearance | null>(null);
  useEffect(() => {
    desktop.appearanceGet().then(setAppearance).catch(() => {});
  }, []);
  if (!appearance) return null;
  const update = (patch: Parameters<typeof desktop.appearanceSet>[0]) => {
    desktop
      .appearanceSet(patch)
      .then((next) => {
        setAppearance(next);
        if (next.supported) applyWindowOpacity(next.opacity);
      })
      .catch(() => {});
  };
  return (
    <SettingsGroup title="Desktop window">
      {appearance.supported ? (
        <>
          <SettingsRow
            label="Vibrancy"
            description="Let the desktop show through the sidebar."
            control={
              <Switch
                checked={appearance.vibrancy}
                onCheckedChange={(vibrancy) => update({ vibrancy })}
                aria-label="Vibrancy"
                data-testid="appearance-vibrancy-switch"
              />
            }
          />
          {appearance.vibrancy ? (
            <SettingsRow
              label="Vibrancy material"
              description="How strongly the blur tints."
              control={
                <StepGroup
                  groupLabel="vibrancy material"
                  options={MATERIAL_OPTIONS}
                  value={appearance.material}
                  onChange={(material) => update({ material })}
                />
              }
            />
          ) : null}
          <SettingsRow
            label="Window opacity"
            description="60% to 100%. Lower values need vibrancy to stay readable."
            control={
              <input
                type="range"
                min={60}
                max={100}
                step={5}
                value={Math.round(appearance.opacity * 100)}
                onChange={(e) => update({ opacity: Number(e.target.value) / 100 })}
                aria-label="Window opacity"
                data-testid="appearance-opacity-range"
              />
            }
          />
        </>
      ) : null}
      <SettingsRow
        label="Task window theme"
        description="Task windows can use a different theme from the main window."
        control={
          <StepGroup
            groupLabel="task window theme"
            options={TASK_THEME_OPTIONS}
            value={appearance.taskTheme}
            onChange={(taskTheme) => update({ taskTheme })}
          />
        }
      />
    </SettingsGroup>
  );
}

const FONT_SIZE_OPTIONS: { value: FontSizeStep; label: string }[] = [
  { value: "small", label: "Small" },
  { value: "medium", label: "Medium" },
  { value: "large", label: "Large" },
];

const FONT_SIZE_AXES: { axis: keyof FontSizes; label: string; description: string }[] = [
  { axis: "interface", label: "Interface", description: "Sidebar, menus and other UI chrome" },
  { axis: "content", label: "Content", description: "Chat and task prose" },
  { axis: "code", label: "Code", description: "Diffs, file contents and the terminal" },
];

const MOTION_OPTIONS: { value: MotionPreference; label: string }[] = [
  { value: "system", label: "System" },
  { value: "reduce", label: "Reduce" },
  { value: "no-preference", label: "Allow" },
];

/**
 * Item 13's Appearance section: theme plus the interface/content/code
 * font-size split (audit-workbench.md §6 -- "the one that actually matters
 * for an app that mixes chat prose, UI chrome and code"). Registers
 * itself at import time (see settings-registry.ts's doc comment); the
 * settings screen never references this file directly.
 */
export function AppearanceSection() {
  const { preference, resolved, setPreference } = useTheme();
  const accent = useAccentStore((s) => s.value);
  const setAccent = useAccentStore((s) => s.set);
  // Plugin themes plus enabled themes imported from files (#1157): one picker for both.
  const pluginThemes = [...usePluginThemes(), ...useEnabledImportedThemes()];
  const selectedTheme = usePluginThemeStore((state) => state.value);
  const setSelectedTheme = usePluginThemeStore((state) => state.set);
  const themeOptions = [
    { value: "", label: "Default" },
    ...pluginThemes.map((t) => ({ value: t.qualified, label: `${t.label} · ${t.plugin}` })),
  ];
  const chosen = pluginThemes.find((t) => t.qualified === selectedTheme?.id);
  const lacksScheme = chosen !== undefined && chosen.schemes[resolved] === undefined;
  const { fontSizes, setFontSize } = useFontSizes();
  const { enabled: celebrate, setEnabled: setCelebrate } = useCelebrateFinishedWork();
  const { motionPreference, setMotionPreference, highContrast, setHighContrast } = useAppearanceAccessibility();

  return (
    <div className="flex flex-col gap-6" data-testid="settings-section-appearance">
      <SettingsGroup title="Interface">
        <SettingsRow
          label="App theme"
          description="Choose light, dark, or follow the system theme."
          control={<StepGroup groupLabel="theme" options={THEME_OPTIONS} value={preference} onChange={setPreference} />}
        />
        <SettingsRow
          label="Accent color"
          description="Used for buttons, links and focus rings."
          control={
            <div role="radiogroup" aria-label="Accent color" className="flex flex-wrap gap-2" data-testid="settings-accent-swatches">
              {ACCENT_SWATCHES.map((swatch) => {
                const selected = accent === swatch.id;
                return (
                  <button
                    key={swatch.id}
                    type="button"
                    role="radio"
                    aria-checked={selected}
                    aria-label={swatch.label}
                    data-testid={`settings-accent-${swatch.id}`}
                    title={swatch.label}
                    onClick={() => setAccent(swatch.id)}
                    className={cn(
                      "size-8 rounded-full border-2 transition outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background",
                      selected ? "border-foreground" : "border-transparent hover:border-border-hover",
                    )}
                  >
                    <span
                      className="block size-full rounded-full border border-black/10 dark:border-white/10"
                      style={{ backgroundColor: swatch.swatch }}
                    />
                  </button>
                );
              })}
            </div>
          }
        />
        <SettingsRow
          label="Celebrate finished work"
          description="A calm check mark draws itself when a task finishes or your pull request merges. Off by default. Never shown when motion is reduced."
          control={
            <Switch
              checked={celebrate}
              onCheckedChange={setCelebrate}
              aria-label="Celebrate finished work"
              data-testid="appearance-celebrate-switch"
            />
          }
        />
      </SettingsGroup>

      {isDesktop ? <DesktopWindowGroup /> : null}

      <SettingsGroup title="Accessibility">
        <SettingsRow
          label="Motion"
          description="Honor the system reduced-motion setting by default, or override it for less or more motion."
          control={
            <StepGroup
              groupLabel="motion"
              options={MOTION_OPTIONS}
              value={motionPreference}
              onChange={setMotionPreference}
            />
          }
        />
        <SettingsRow
          label="Pause animations"
          description="Stop non-essential animations and transitions."
          control={
            <Switch
              checked={motionPreference === "reduce"}
              onCheckedChange={(checked) => setMotionPreference(checked ? "reduce" : "system")}
              aria-label="Pause animations"
              data-testid="appearance-pause-animations-switch"
            />
          }
        />
        <SettingsRow
          label="High contrast"
          description="Increase contrast in light and dark themes. Accent and density stay the same."
          control={
            <Switch
              checked={highContrast}
              onCheckedChange={setHighContrast}
              aria-label="High contrast"
              data-testid="appearance-high-contrast-switch"
            />
          }
        />
      </SettingsGroup>

      {pluginThemes.length > 0 && (
        <SettingsGroup testId="settings-plugin-themes">
          <SettingsRow label="Plugin or custom theme" className="sm:flex-col sm:items-stretch">
            <div className="flex flex-col gap-2">
              <StepGroup
                wrap
                groupLabel="plugin-theme"
                options={themeOptions}
                value={chosen?.qualified ?? ""}
                onChange={(id) => {
                  const theme = pluginThemes.find((t) => t.qualified === id);
                  setSelectedTheme(theme ? { id: theme.qualified, theme } : null);
                }}
              />
              {lacksScheme && (
                <p className="text-ui-sm text-muted-foreground" data-testid="settings-plugin-theme-note">
                  {chosen.label} has no {resolved} variant, so the default {resolved} theme stays.
                </p>
              )}
            </div>
          </SettingsRow>
        </SettingsGroup>
      )}

      <ImportedThemesGroup />

      <SettingsGroup title="Font size">
        {FONT_SIZE_AXES.map(({ axis, label, description }) => (
          <SettingsRow
            key={axis}
            label={label}
            description={description}
            control={
              <StepGroup
                groupLabel={`font-size-${axis}`}
                options={FONT_SIZE_OPTIONS}
                value={fontSizes[axis]}
                onChange={(step) => setFontSize(axis, step)}
              />
            }
          />
        ))}
      </SettingsGroup>

      <LayoutDensityGroup />
      <AppearanceSyncGroup />

      <TerminalAppearanceGroup appThemes={pluginThemes} />
    </div>
  );
}

registerSettingsSection({
  id: "appearance",
  label: "Appearance",
  description: "Theme, font sizes and layout density.",
  order: 100,
  icon: <Icons.appearance aria-hidden className="size-3.5" />,
  render: () => <AppearanceSection />,
});
