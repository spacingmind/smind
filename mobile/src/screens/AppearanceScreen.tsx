// AppearanceScreen (issue #1163): the mobile Appearance settings, web's Settings -> Appearance adapted to touch. The
// first slice is the Human's recommended one: the theme (Light / Dark / System plus the plugin themes the connected
// daemon offers), the interface/content/code font sizes, and the Accessibility group (motion and high contrast).
// Accent, density and terminal settings are not on mobile yet. Every choice applies at once and is saved on this
// device only (theme/native/secureAppearanceStorage.ts); nothing here talks to the daemon.

import { useCallback, useMemo, useSyncExternalStore } from 'react';
import { ScrollView, StyleSheet, Switch, Text, View } from 'react-native';
import { securePluginThemePrefs } from '../plugins/native/securePrefs';
import { themeSupport } from '../plugins/themeMap';
import { pluginThemeStore } from '../plugins/themeStore';
import { AppTheme } from '../theme';
import {
  AppearancePatch,
  ColorSchemePreference,
  FONT_SIZE_AXES,
  FONT_SIZE_OPTIONS,
  fontSizePatch,
  FontSizeStep,
  MOTION_OPTIONS,
  MotionPreference,
  SCHEME_OPTIONS,
  updateAppearance,
} from '../theme/appearance';
import { secureAppearanceStorage } from '../theme/native/secureAppearanceStorage';
import { secureAppearanceSyncStorage } from '../theme/native/secureAppearanceSyncStorage';
import { appearanceSyncFlagsStore, MOBILE_SYNC_GROUP_META, MobileAppearanceSyncGroup, setSyncFlag } from '../theme/appearanceSync';
import { useAppearancePrefs, useAppTheme } from '../theme/ThemeProvider';
import { SegmentedChoice } from './appearance/SegmentedChoice';
import { ThemePicker } from './plugins/ThemePicker';
import { SectionHeader } from './tasks/SectionHeader';

export function AppearanceScreen() {
  const theme = useAppTheme();
  const styles = useMemo(() => makeStyles(theme), [theme]);
  const prefs = useAppearancePrefs();
  const syncFlags = useSyncExternalStore(appearanceSyncFlagsStore.subscribe, appearanceSyncFlagsStore.get);
  const plugin = useSyncExternalStore(pluginThemeStore.subscribe, pluginThemeStore.get);

  const update = useCallback((patch: AppearancePatch) => {
    void updateAppearance(patch, secureAppearanceStorage);
  }, []);
  const toggleSync = useCallback((group: MobileAppearanceSyncGroup, on: boolean) => {
    void setSyncFlag(group, on, secureAppearanceSyncStorage);
  }, []);
  const choosePluginTheme = useCallback((id: string | null) => {
    pluginThemeStore.select(id);
    void securePluginThemePrefs.save(id);
  }, []);

  return (
    <ScrollView style={styles.screen} contentInsetAdjustmentBehavior="automatic" contentContainerStyle={styles.content}>
      <SectionHeader title="Theme" />
      <View style={styles.card}>
        <View style={styles.block}>
          <Text style={styles.label}>Mode</Text>
          <SegmentedChoice<ColorSchemePreference>
            label="Colour mode"
            options={SCHEME_OPTIONS}
            value={prefs.scheme}
            onChange={(scheme) => update({ scheme })}
          />
          <Text style={styles.description}>System follows this phone’s light or dark setting.</Text>
        </View>
      </View>
      <ThemePicker themes={plugin.themes} selected={plugin.selected} support={themeSupport} onSelect={choosePluginTheme} />
      <Text style={styles.hint}>Plugin themes come from plugins enabled on the computer and apply in the modes they support.</Text>

      <SectionHeader title="Text size" />
      <View style={styles.card}>
        {FONT_SIZE_AXES.map((a, i) => (
          <View key={a.axis} style={[styles.block, i > 0 && styles.divider]}>
            <Text style={styles.label}>{a.label}</Text>
            <Text style={styles.description}>{a.description}</Text>
            <SegmentedChoice<FontSizeStep>
              label={`${a.label} text size`}
              options={FONT_SIZE_OPTIONS}
              value={prefs.fontSizes[a.axis]}
              onChange={(step) => update(fontSizePatch(a.axis, step))}
            />
          </View>
        ))}
      </View>
      <Text style={styles.hint}>These sizes add to the text size set for this phone.</Text>

      <SectionHeader title="Accessibility" />
      <View style={styles.card}>
        <View style={styles.block}>
          <Text style={styles.label}>Motion</Text>
          <Text style={styles.description}>System follows this phone’s Reduce Motion setting.</Text>
          <SegmentedChoice<MotionPreference> label="Motion" options={MOTION_OPTIONS} value={prefs.motion} onChange={(motion) => update({ motion })} />
        </View>
        <View style={[styles.switchRow, styles.divider]}>
          <View style={styles.texts}>
            <Text style={styles.label}>High contrast</Text>
            <Text style={styles.description}>Stronger secondary text and borders, in light and dark.</Text>
          </View>
          <Switch
            accessibilityLabel="High contrast"
            value={prefs.highContrast}
            onValueChange={(highContrast) => update({ highContrast })}
            trackColor={{ false: theme.secondary, true: theme.primary }}
            thumbColor={theme.card}
            ios_backgroundColor={theme.secondary}
          />
        </View>
      </View>

      <SectionHeader title="Sync across devices" />
      <View style={styles.card}>
        {MOBILE_SYNC_GROUP_META.map((item, i) => (
          <View key={item.group} style={[styles.switchRow, i > 0 && styles.divider]}>
            <View style={styles.texts}>
              <Text style={styles.label}>{item.label}</Text>
              <Text style={styles.description}>{item.description}</Text>
            </View>
            <Switch
              accessibilityLabel={`Sync ${item.label} across devices`}
              value={syncFlags[item.group]}
              onValueChange={(on) => toggleSync(item.group, on)}
              trackColor={{ false: theme.secondary, true: theme.primary }}
              thumbColor={theme.card}
              ios_backgroundColor={theme.secondary}
            />
          </View>
        ))}
      </View>
      <Text style={styles.hint}>Per-device by default. Turning a group on syncs it through the connected daemon.</Text>
    </ScrollView>
  );
}

function makeStyles(theme: AppTheme) {
  return StyleSheet.create({
    screen: { flex: 1, backgroundColor: theme.background },
    content: { padding: theme.spacing[4], paddingBottom: theme.spacing[8], gap: theme.spacing[3] },
    card: {
      backgroundColor: theme.card,
      borderWidth: 1,
      borderColor: theme.border,
      borderRadius: theme.radius.xl,
      borderCurve: 'continuous',
      overflow: 'hidden',
    },
    block: { gap: theme.spacing[2], padding: theme.spacing[3] },
    divider: { borderTopWidth: 1, borderTopColor: theme.border },
    switchRow: { flexDirection: 'row', alignItems: 'center', gap: theme.spacing[3], minHeight: 52, padding: theme.spacing[3] },
    texts: { flex: 1, gap: theme.spacing[0.5] },
    label: { ...theme.type.label, color: theme.foreground },
    description: { ...theme.type.small, color: theme.foregroundSubtle },
    hint: { ...theme.type.small, color: theme.foregroundSubtle },
  });
}
