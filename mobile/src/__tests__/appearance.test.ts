// appearance.test.ts: issue #1163's test scenarios at the logic layer (no rendering, as in the rest of this suite):
// the Appearance screen is a route reachable from the Connection sheet, the theme picker offers light/dark/system and
// the installed plugin themes, the interface/content/code font sizes scale the right type roles, reduced motion and
// high contrast are honoured, and the preferences persist per device and come back at launch.

import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { beforeEach, describe, expect, it } from 'vitest';
import { APPEARANCE_HREF } from '../navigation/routes';
import { applyPluginTheme, mobileColorsFor } from '../plugins/themeMap';
import { PLUGIN_THEME_TOKENS } from '../plugins/themeTokens';
import { AppTheme, darkTheme, lightTheme, resolveAppTheme } from '../theme';
import {
  AppearancePrefs,
  AppearanceStorage,
  appearanceStore,
  applyAppearance,
  applyHighContrast,
  DEFAULT_APPEARANCE,
  effectiveReducedMotion,
  effectiveScheme,
  FONT_SIZE_AXES,
  FONT_SIZE_OPTIONS,
  fontSizePatch,
  MOTION_OPTIONS,
  parseAppearance,
  restoreAppearance,
  scaleType,
  SCHEME_OPTIONS,
  serializeAppearance,
  TYPE_ROLE_AXIS,
  updateAppearance,
} from '../theme/appearance';

const ROOT = join(__dirname, '..', '..');
const read = (...p: string[]) => readFileSync(join(ROOT, ...p), 'utf8');

/** An in-memory stand-in for the device's secure store. */
function memoryStorage(initial: string | null = null): AppearanceStorage & { raw: string | null; saves: number } {
  const s = {
    raw: initial,
    saves: 0,
    async load() {
      return s.raw;
    },
    async save(raw: string) {
      s.raw = raw;
      s.saves += 1;
    },
  };
  return s;
}

beforeEach(() => appearanceStore.reset());

describe('mobile_appearance_screen_reachable', () => {
  it('lives at /appearance, in the app group of the root stack', () => {
    expect(APPEARANCE_HREF).toBe('/appearance');
    const layout = read('app', '_layout.tsx');
    const appGroup = layout.slice(layout.indexOf("guard={gate === 'app'}"));
    expect(appGroup).toContain('<Stack.Screen name="appearance"');
  });

  it('the route renders the Appearance screen', () => {
    const route = read('app', 'appearance.tsx');
    expect(route).toContain("from '../src/screens/AppearanceScreen'");
    expect(route).toContain('<AppearanceScreen />');
  });

  it('the Connection sheet (the app’s settings sheet) has an Appearance row that opens it', () => {
    const sheet = read('src', 'screens', 'tasks', 'ConnectionSheet.tsx');
    expect(sheet).toContain('>Appearance</Text>');
    expect(sheet).toContain('onOpenAppearance');
    const index = read('app', 'index.tsx');
    expect(index).toContain('onOpenAppearance={() => router.push(APPEARANCE_HREF)}');
  });

  it('the screen offers every group of the first slice', () => {
    const screen = read('src', 'screens', 'AppearanceScreen.tsx');
    for (const title of ['Theme', 'Text size', 'Accessibility']) expect(screen).toContain(`<SectionHeader title="${title}" />`);
    expect(screen).toContain('<ThemePicker');
    expect(screen).toContain('High contrast');
  });
});

describe('mobile_theme_picker_light_dark_system', () => {
  it('offers Light, Dark and System', () => {
    expect(SCHEME_OPTIONS.map((o) => o.value)).toEqual(['light', 'dark', 'system']);
    expect(SCHEME_OPTIONS.map((o) => o.label)).toEqual(['Light', 'Dark', 'System']);
  });

  it('System follows the phone; Light and Dark pin the scheme whatever the phone says', () => {
    expect(effectiveScheme('system', 'dark')).toBe('dark');
    expect(effectiveScheme('system', 'light')).toBe('light');
    expect(effectiveScheme('system', 'unspecified')).toBe('light');
    expect(effectiveScheme('system', null)).toBe('light');
    expect(effectiveScheme('light', 'dark')).toBe('light');
    expect(effectiveScheme('dark', 'light')).toBe('dark');
    expect(resolveAppTheme(effectiveScheme('dark', 'light'))).toBe(darkTheme);
  });

  it('the default respects the system', () => {
    expect(DEFAULT_APPEARANCE.scheme).toBe('system');
    expect(DEFAULT_APPEARANCE.motion).toBe('system');
  });

  it('a plugin theme applies in the pinned scheme, and the appearance layer keeps its colours', () => {
    const set = Object.fromEntries(PLUGIN_THEME_TOKENS.map((t) => [t, '#0a0b0c']));
    expect(mobileColorsFor(set)).not.toBeNull();
    const plugin = { plugin: 'acme', id: 'dusk', qualified: 'acme:dusk', label: 'Dusk', schemes: { dark: set } };
    const scheme = effectiveScheme('dark', 'light');
    const out = applyAppearance(applyPluginTheme(resolveAppTheme(scheme), plugin, scheme), DEFAULT_APPEARANCE);
    expect(out.mode).toBe('dark');
    expect(out.background).toBe('#0a0b0c');
    // The same theme does not leak into light.
    const light = applyAppearance(applyPluginTheme(resolveAppTheme('light'), plugin, 'light'), DEFAULT_APPEARANCE);
    expect(light.background).toBe(lightTheme.background);
  });

  it('the screen lists the plugin themes the daemon offers through the shared plugin theme store', () => {
    const screen = read('src', 'screens', 'AppearanceScreen.tsx');
    expect(screen).toContain('themes={plugin.themes}');
    expect(screen).toContain('pluginThemeStore.select(id)');
    expect(screen).toContain('securePluginThemePrefs.save(id)');
  });
});

describe('mobile_font_size_control', () => {
  it('has interface, content and code axes with Small, Medium and Large', () => {
    expect(FONT_SIZE_AXES.map((a) => a.axis)).toEqual(['interface', 'content', 'code']);
    expect(FONT_SIZE_OPTIONS.map((o) => o.value)).toEqual(['small', 'medium', 'large']);
  });

  it('every type role belongs to one axis: reading is content, mono is code, the rest is interface', () => {
    expect(Object.keys(TYPE_ROLE_AXIS).sort()).toEqual(Object.keys(lightTheme.type).sort());
    expect(TYPE_ROLE_AXIS.reading).toBe('content');
    expect(TYPE_ROLE_AXIS.mono).toBe('code');
    expect(TYPE_ROLE_AXIS.body).toBe('interface');
  });

  it('all medium leaves the type roles untouched', () => {
    expect(scaleType(lightTheme.type, DEFAULT_APPEARANCE.fontSizes)).toBe(lightTheme.type);
    expect(applyAppearance(lightTheme, DEFAULT_APPEARANCE)).toBe(lightTheme);
  });

  it('each axis scales only its own roles, size and line height together', () => {
    const big = scaleType(lightTheme.type, { interface: 'large', content: 'medium', code: 'small' });
    expect(big.body.fontSize).toBe(Math.round(14 * 1.15));
    expect(big.body.lineHeight).toBe(Math.round(20 * 1.15));
    expect(big.heading1.fontSize).toBeGreaterThan(lightTheme.type.heading1.fontSize);
    expect(big.reading).toEqual(lightTheme.type.reading);
    expect(big.mono.fontSize).toBeLessThan(lightTheme.type.mono.fontSize);
    expect(big.mono.fontFamily).toBe('monospace');
    expect(big.label.fontWeight).toBe(lightTheme.type.label.fontWeight);
  });

  it('a change to one axis keeps the other two', async () => {
    const storage = memoryStorage();
    await updateAppearance(fontSizePatch('content', 'large'), storage);
    await updateAppearance(fontSizePatch('code', 'small'), storage);
    expect(appearanceStore.get().fontSizes).toEqual({ interface: 'medium', content: 'large', code: 'small' });
    const theme = applyAppearance(darkTheme, appearanceStore.get());
    expect(theme.type.reading.fontSize).toBe(Math.round(14 * 1.15));
    expect(theme.type.body).toEqual(darkTheme.type.body);
  });
});

describe('mobile_reduced_motion_toggle', () => {
  it('offers System, Reduce and Allow', () => {
    expect(MOTION_OPTIONS.map((o) => [o.value, o.label])).toEqual([
      ['system', 'System'],
      ['reduce', 'Reduce'],
      ['no-preference', 'Allow'],
    ]);
  });

  it('System follows the OS; Reduce and Allow override it', () => {
    expect(effectiveReducedMotion('system', true)).toBe(true);
    expect(effectiveReducedMotion('system', false)).toBe(false);
    expect(effectiveReducedMotion('reduce', false)).toBe(true);
    expect(effectiveReducedMotion('no-preference', true)).toBe(false);
  });

  it('the animated components read the app preference, not the OS alone', () => {
    for (const file of [['src', 'ui', 'Banner.tsx'], ['src', 'screens', 'QueuedPrompts.tsx']]) {
      const src = read(...file);
      expect(src, file.join('/')).toContain('useReducedMotionPreference()');
      expect(src, file.join('/')).not.toMatch(/\buseReducedMotion\b/);
      expect(src, file.join('/')).toContain('ReduceMotion.Never');
    }
    expect(read('src', 'screens', 'TaskDetailScreen.tsx')).toContain('scrollToEnd({ animated: !reduceMotion })');
    expect(read('app', '_layout.tsx')).toContain("animation: reduceMotion ? 'fade' : 'default'");
  });
});

/** Parse '#rrggbb' or 'rgba(r, g, b, a)'. */
function parseColor(color: string): number[] {
  const rgba = color.match(/^rgba?\((\d+),\s*(\d+),\s*(\d+)(?:,\s*([\d.]+))?\)$/);
  if (rgba) return [Number(rgba[1]), Number(rgba[2]), Number(rgba[3]), rgba[4] === undefined ? 1 : Number(rgba[4])];
  const hex = color.match(/^#([0-9a-fA-F]{6})$/);
  if (!hex) throw new Error(`unparseable color: ${color}`);
  return [parseInt(hex[1].slice(0, 2), 16), parseInt(hex[1].slice(2, 4), 16), parseInt(hex[1].slice(4, 6), 16), 1];
}

function luminance(color: string, background: string): number {
  const [r, g, b, a] = parseColor(color);
  const [br, bg, bb] = parseColor(background);
  const lin = (c: number) => {
    const s = c / 255;
    return s <= 0.04045 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  };
  const mix = (c: number, d: number) => Math.round(c * a + d * (1 - a));
  return 0.2126 * lin(mix(r, br)) + 0.7152 * lin(mix(g, bg)) + 0.0722 * lin(mix(b, bb));
}

function contrast(fg: string, bg: string): number {
  const l1 = luminance(fg, bg);
  const l2 = luminance(bg, bg);
  const [hi, lo] = l1 >= l2 ? [l1, l2] : [l2, l1];
  return (hi + 0.05) / (lo + 0.05);
}

describe('high contrast (a modifier built from the existing tokens)', () => {
  it('raises secondary text and borders in light and dark, and leaves surfaces, status and primary alone', () => {
    for (const base of [lightTheme, darkTheme]) {
      const hc = applyHighContrast(base);
      expect(hc.mode).toBe(base.mode);
      for (const bg of [base.background, base.card]) {
        expect(contrast(hc.foregroundSubtle, bg)).toBeGreaterThan(contrast(base.foregroundSubtle, bg));
        expect(contrast(hc.foregroundSubtle, bg)).toBeGreaterThanOrEqual(6);
        expect(contrast(hc.foregroundSubtlest, bg)).toBeGreaterThanOrEqual(4);
        expect(contrast(hc.border, bg)).toBeGreaterThanOrEqual(3);
      }
      expect(hc.background).toBe(base.background);
      expect(hc.card).toBe(base.card);
      expect(hc.status).toBe(base.status);
      expect(hc.primary).toBe(base.primary);
      expect(hc.foreground).toBe(base.foreground);
      expect(Object.keys(hc).sort()).toEqual(Object.keys(base).sort());
    }
  });

  it('applies on top of a plugin theme and never throws on its colours', () => {
    const set = Object.fromEntries(PLUGIN_THEME_TOKENS.map((t) => [t, '#141e28']));
    const plugin = { plugin: 'acme', id: 'dusk', qualified: 'acme:dusk', label: 'Dusk', schemes: { light: set } };
    const themed = applyPluginTheme(lightTheme, plugin, 'light');
    const out = applyAppearance(themed, { ...DEFAULT_APPEARANCE, highContrast: true });
    expect(out.border).toBe('rgba(20, 30, 40, 0.45)');
    const odd: AppTheme = { ...lightTheme, foreground: 'black', border: 'transparent' };
    expect(() => applyHighContrast(odd)).not.toThrow();
    expect(applyHighContrast(odd).foregroundSubtle).toBe('black');
  });

  it('is off by default and only an exact true turns it on', () => {
    expect(DEFAULT_APPEARANCE.highContrast).toBe(false);
    expect(parseAppearance('{"highContrast":"true"}').highContrast).toBe(false);
    expect(parseAppearance('{"highContrast":true}').highContrast).toBe(true);
  });
});

describe('mobile_settings_persist', () => {
  const custom: AppearancePrefs = {
    scheme: 'dark',
    fontSizes: { interface: 'small', content: 'large', code: 'medium' },
    motion: 'reduce',
    highContrast: true,
  };

  it('round-trips through the stored string', () => {
    expect(parseAppearance(serializeAppearance(custom))).toEqual(custom);
    expect(parseAppearance(serializeAppearance(DEFAULT_APPEARANCE))).toEqual(DEFAULT_APPEARANCE);
  });

  it('every change applies at once and is saved on the device', async () => {
    const storage = memoryStorage();
    await updateAppearance({ scheme: 'light' }, storage);
    expect(appearanceStore.get().scheme).toBe('light');
    await updateAppearance({ motion: 'no-preference', highContrast: true }, storage);
    expect(storage.saves).toBe(2);
    expect(parseAppearance(storage.raw)).toEqual({ ...DEFAULT_APPEARANCE, scheme: 'light', motion: 'no-preference', highContrast: true });
  });

  it('restores the saved preferences on the next launch', async () => {
    const storage = memoryStorage(serializeAppearance(custom));
    await restoreAppearance(storage);
    expect(appearanceStore.get()).toEqual(custom);
  });

  it('a change made while the launch restore is still reading wins', async () => {
    let release: (raw: string | null) => void = () => {};
    const slow: AppearanceStorage = {
      load: () => new Promise<string | null>((resolve) => (release = resolve)),
      async save() {},
    };
    const restoring = restoreAppearance(slow);
    await updateAppearance({ scheme: 'light' }, slow);
    release(serializeAppearance(custom));
    await restoring;
    expect(appearanceStore.get().scheme).toBe('light');
  });

  it('nothing stored, unreadable storage and corrupt values fall back field by field', async () => {
    await restoreAppearance(memoryStorage(null));
    expect(appearanceStore.get()).toEqual(DEFAULT_APPEARANCE);
    await restoreAppearance({
      load: async () => {
        throw new Error('locked');
      },
      async save() {},
    });
    expect(appearanceStore.get()).toEqual(DEFAULT_APPEARANCE);
    expect(parseAppearance('not json')).toEqual(DEFAULT_APPEARANCE);
    expect(parseAppearance('[1]')).toEqual(DEFAULT_APPEARANCE);
    expect(parseAppearance('{"scheme":"sepia","fontSizes":{"interface":"huge","code":"large"},"motion":"reduce"}')).toEqual({
      ...DEFAULT_APPEARANCE,
      fontSizes: { interface: 'medium', content: 'medium', code: 'large' },
      motion: 'reduce',
    });
  });

  it('a failed save never undoes the change for this session', async () => {
    await updateAppearance({ scheme: 'dark' }, {
      load: async () => null,
      save: async () => {
        throw new Error('full');
      },
    });
    expect(appearanceStore.get().scheme).toBe('dark');
  });

  it('persists on the device through the secure store, under its own key', () => {
    const src = read('src', 'theme', 'native', 'secureAppearanceStorage.ts');
    expect(src).toContain("from 'expo-secure-store'");
    expect(src).toContain("'smind.appearance'");
    expect(read('src', 'theme', 'ThemeProvider.tsx')).toContain('restoreAppearance(secureAppearanceStorage)');
  });
});
