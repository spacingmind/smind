import { useEffect, useState } from "react";

import { SettingsGroup, SettingsRow } from "@/components/settings/settings-layout";
import { Switch } from "@/components/ui/switch";
import {
  APPEARANCE_GROUPS,
  APPEARANCE_SYNC_EVENT,
  forgetGroupCache,
  readSyncFlags,
  writeSyncFlag,
  type AppearanceGroup,
} from "@/lib/appearance-sync";

const LABELS: Record<AppearanceGroup, { label: string; description: string }> = {
  theme: { label: "Theme", description: "Light, dark or system." },
  accent: { label: "Accent color", description: "The accent swatch." },
  fonts: { label: "Font sizes", description: "Interface, content and code sizes." },
  density: { label: "Layout density", description: "Density, zoom and transcript density." },
  accessibility: { label: "Accessibility", description: "Motion and high contrast." },
};

/** Settings > Appearance > Sync across devices (#1300): per group, off (this device only) by default. */
export function AppearanceSyncGroup() {
  const [flags, setFlags] = useState(readSyncFlags);
  useEffect(() => {
    const on = () => setFlags(readSyncFlags());
    window.addEventListener(APPEARANCE_SYNC_EVENT, on);
    return () => window.removeEventListener(APPEARANCE_SYNC_EVENT, on);
  }, []);
  return (
    <SettingsGroup title="Sync across devices" testId="settings-appearance-sync">
      {APPEARANCE_GROUPS.map((g) => (
        <SettingsRow
          key={g}
          label={LABELS[g].label}
          description={flags[g] ? `${LABELS[g].description} Synced from this host.` : `${LABELS[g].description} This device only.`}
          control={
            <Switch
              checked={flags[g]}
              aria-label={`Sync ${LABELS[g].label} across devices`}
              data-testid={`settings-appearance-sync-${g}`}
              onCheckedChange={(on) => {
                if (!on) forgetGroupCache(g);
                writeSyncFlag(g, on);
              }}
            />
          }
        />
      ))}
    </SettingsGroup>
  );
}
