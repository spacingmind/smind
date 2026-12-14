import { useEffect } from "react";

import { SettingsGroup, SettingsRow } from "@/components/settings/settings-layout";
import { StepGroup } from "@/components/ui/step-group";
import {
  UI_ZOOM_STEPS,
  applyLayoutPreferences,
  type Density,
  type LayoutPreferences,
  type TranscriptDensity,
} from "@/lib/layout-density";
import { isDesktop } from "@/lib/platform";
import { useLayoutPreferencesStore } from "@/stores/layout-preferences-store";

const DENSITY_OPTIONS: { value: Density; label: string }[] = [
  { value: "compact", label: "Compact" },
  { value: "comfortable", label: "Comfortable" },
  { value: "spacious", label: "Spacious" },
];

const TRANSCRIPT_OPTIONS: { value: TranscriptDensity; label: string }[] = [
  { value: "compact", label: "Compact" },
  { value: "comfortable", label: "Comfortable" },
  { value: "spacious", label: "Spacious" },
];

const ZOOM_OPTIONS: { value: string; label: string }[] = UI_ZOOM_STEPS.map((step) => ({ value: String(step), label: `${step}%` }));

/**
 * Settings > Appearance > Layout (#1158): app-wide density, UI zoom and transcript density, stored per device
 * (`lib/layout-density.ts`, `stores/layout-preferences-store.ts`). On the desktop app the zoom row points to the View
 * menu's zoom level instead, so the two zooms never compound.
 */
export function LayoutDensityGroup() {
  const prefs = useLayoutPreferencesStore((s) => s.value);
  const setPrefs = useLayoutPreferencesStore((s) => s.set);

  useEffect(() => {
    applyLayoutPreferences(prefs, { applyZoom: !isDesktop });
  }, [prefs]);

  const update = (patch: Partial<LayoutPreferences>) => setPrefs({ ...useLayoutPreferencesStore.getState().value, ...patch });

  return (
    <SettingsGroup title="Layout" testId="settings-layout-density">
      <SettingsRow
        label="Density"
        description="Spacing across the app: tighter to fit more on screen, roomier to give everything more air."
        control={
          <StepGroup
            groupLabel="density"
            options={DENSITY_OPTIONS}
            value={prefs.density}
            onChange={(density) => update({ density })}
          />
        }
      />
      <SettingsRow
        label="Zoom"
        description={
          isDesktop
            ? "The desktop app zooms from View, Zoom In and Zoom Out (Ctrl or Cmd with + and -)."
            : "Scales the whole interface. The phone layout still starts at the same window width."
        }
        control={
          isDesktop ? undefined : (
            <StepGroup
              groupLabel="ui-zoom"
              options={ZOOM_OPTIONS}
              value={String(prefs.zoom)}
              onChange={(zoom) => update({ zoom: Number(zoom) })}
            />
          )
        }
      />
      <SettingsRow
        label="Transcript"
        description="Compact tightens messages, widens prompt bubbles and hides the routine details under a finished run. Spacious adds room between messages."
        control={
          <StepGroup
            groupLabel="transcript-density"
            options={TRANSCRIPT_OPTIONS}
            value={prefs.transcript}
            onChange={(transcript) => update({ transcript })}
          />
        }
      />
    </SettingsGroup>
  );
}
