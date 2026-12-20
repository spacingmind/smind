import { act, create, type ReactTestRenderer } from 'react-test-renderer';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ProviderInfo } from '../api';
import { NewTaskScreen } from '../screens/NewTaskScreen';
import { darkTheme, lightTheme } from '../theme';
import { fakeConnection } from './pluginFixtures';

// Keep the form, GateNotice, Badge and TextButton real. Stop at the native controls.
vi.mock('react-native', () => ({
  StyleSheet: { create: (styles: unknown) => styles },
  ScrollView: 'ScrollView', View: 'View', Text: 'Text',
}));
vi.mock('@expo/ui', () => ({
  Host: 'Host', Button: 'Button', Text: 'NativeText', TextInput: 'TextInput',
  Picker: Object.assign(({ children }: React.PropsWithChildren) => children, { Item: 'PickerItem' }),
  useNativeState: (value: string) => ({ value }),
}));
vi.mock('expo-router', () => ({ useRouter: () => ({}) }));
vi.mock('../haptics', () => ({ hapticFor: vi.fn() }));
vi.mock('../screens/newtask/StartModeField', () => ({ StartModeField: () => null }));
vi.mock('../theme/ThemeProvider', () => ({ useAppTheme: () => theme }));

let theme = lightTheme;
let tree: ReactTestRenderer;
afterEach(async () => {
  await act(async () => tree?.unmount());
  vi.unstubAllGlobals();
  theme = lightTheme;
});

const open: ProviderInfo = { id: 'glm', label: 'GLM', models: [{ id: 'fast', label: 'Fast' }] };
const cooling: ProviderInfo = {
  ...open,
  gate: { reason: 'cooling_down', action: { kind: 'clear_cooldown', target: 'glm-work', label: 'Clear' } },
};

async function render(providers: ProviderInfo[], clear = vi.fn(async () => {})) {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  const { conn, calls } = fakeConnection((method) => {
    switch (method) {
      case 'workspace.list': return [{ ID: 1, Title: 'One' }, { ID: 2, Title: 'Two' }];
      case 'space.list': return [];
      case 'provider.list': return { providers: [...providers] };
      case 'provider.clearCooldown': return clear();
      default: throw new Error(method);
    }
  });
  await act(async () => { tree = create(<NewTaskScreen conn={conn} />); });
  await act(async () => tree.root.findByProps({ placeholder: 'Task title' }).props.onChangeText('Test'));
  return calls;
}

const createButton = () => tree.root.findByProps({ label: 'Create task' });
const notice = () => tree.root.findAllByProps({ testID: 'gate-notice' });
const message = () => tree.root.findByProps({ testID: 'gate-notice-text' });
const button = (label: string) => tree.root.findByProps({ children: label }).parent!;
const choose = async (from: string | number, to: string | number) => {
  await act(async () => tree.root.findByProps({ selectedValue: from }).props.onValueChange(to));
};

describe('new task picker gates', () => {
  it('labels blocked rows, rejects hard picks and shows an advisory only while selected', async () => {
    await render([{
      ...open,
      models: [{ id: 'fast', label: 'Fast', default: true }, { id: 'pro', label: 'Pro' }, { id: 'slow', label: 'Slow' }],
      modelGates: { pro: { reason: 'model_not_in_plan' }, slow: { reason: 'out_of_plan', advisory: true } },
    }, { id: 'other', label: 'Other', gate: { reason: 'not_signed_in' } }]);
    expect(tree.root.findByProps({ value: 'glm' }).props.label).toBe('GLM');
    expect(tree.root.findByProps({ value: 'other' }).props.label).toBe('Other — signed out');
    expect(tree.root.findByProps({ value: 'pro' }).props.label).toBe('Pro — not in plan');
    expect(tree.root.findByProps({ value: 'slow' }).props.label).toBe('Slow — plan used up');
    await choose('glm', 'other');
    expect(tree.root.findByProps({ selectedValue: 'glm' })).toBeDefined();
    await choose('fast', 'pro');
    expect(notice()).toHaveLength(0);
    await choose('fast', 'slow');
    expect(message().props.children).toBe('Plan used up');
    expect(createButton().props.disabled).toBe(false);
    await choose('slow', 'fast');
    expect(notice()).toHaveLength(0);
  });

  it('explains a hard default model gate until an open model is selected', async () => {
    await render([{ ...open, models: [{ id: 'pro', label: 'Pro', default: true }, ...open.models!],
      modelGates: { pro: { reason: 'model_not_in_plan' } } }]);
    expect(message().props.children).toBe('Not in your plan. Pick another model');
    expect(createButton().props.disabled).toBe(true);
    await choose('pro', 'fast');
    expect(notice()).toHaveLength(0);
    expect(createButton().props.disabled).toBe(false);
  });

  it('renders the sign-in hint without a Clear button when all providers are blocked', async () => {
    await render([{ ...open, gate: { reason: 'not_signed_in', action: { kind: 'sign_in', label: 'Connect GLM' } } }]);
    expect(message().props.children).toBe('Signed out. Connect GLM');
    expect(notice()[0].findByProps({ children: 'Sign in on the desktop app (Settings > Providers).' })).toBeDefined();
    expect(notice()[0].findAllByProps({ variant: 'text' })).toHaveLength(0);
    expect(createButton().props.disabled).toBe(true);
  });

  it('keeps a non-default selection and displays the gate returned by the refresh', async () => {
    const providers: ProviderInfo[] = [
      { id: 'other', label: 'Other' },
      { ...open, models: [{ id: 'base', label: 'Base', default: true }, ...open.models!],
        modelGates: { fast: { ...cooling.gate!, advisory: true } } },
    ];
    await render(providers);
    await choose('other', 'glm');
    await choose('base', 'fast');
    providers[1] = { ...providers[1], modelGates: { fast: { reason: 'model_not_in_plan' } } };
    await act(async () => button('Clear cooldown').props.onPress());
    expect(tree.root.findByProps({ selectedValue: 'glm' })).toBeDefined();
    expect(tree.root.findByProps({ selectedValue: 'fast' })).toBeDefined();
    expect(message().props.children).toBe('Not in your plan. Pick another model');
    expect(createButton().props.disabled).toBe(true);
  });

  it.each([lightTheme, darkTheme])('uses $mode tokens for the alert, badge and Clear target', async (palette) => {
    theme = palette;
    await render([cooling]);
    expect(notice()[0].props.accessibilityRole).toBe('alert');
    expect(message().props.children).toBe('Cooling down');
    expect(message().props.style.color).toBe(theme.foregroundSubtle);
    const badge = notice()[0].findByProps({ numberOfLines: 1 });
    expect(badge.props.children).toBe('Cooling down');
    expect(badge.props.style).toContainEqual({ color: theme.status.warning });
    expect(tree.root.findByProps({ children: 'Clear cooldown' }).props.textStyle.color).toBe(theme.foreground);
    expect(button('Clear cooldown').props.style.height).toBe(44);
  });

  it('keeps the gate after failure, then refreshes only providers and preserves the draft on retry', async () => {
    const providers = [cooling];
    let finish!: () => void;
    const pending = new Promise<void>((resolve) => { finish = resolve; });
    const clear = vi.fn(() => pending).mockRejectedValueOnce(new Error('Clear failed'));
    const calls = await render(providers, clear);
    await choose(1, 2);
    expect(tree.root.findByProps({ value: 'glm' }).props.label).toBe('GLM — cooling down');
    expect(createButton().props.disabled).toBe(true);
    await act(async () => button('Clear cooldown').props.onPress());
    expect(tree.root.findAllByProps({ children: 'Clear failed' })).toHaveLength(1);
    expect(button('Clear cooldown').props.disabled).toBe(false);
    await act(async () => button('Clear cooldown').props.onPress());
    expect(button('Clearing…').props.disabled).toBe(true);
    expect(calls.slice(-2)).toEqual(Array(2).fill(['provider.clearCooldown', { provider: 'glm-work' }]));
    providers[0] = open;
    await act(async () => finish());
    expect(calls.at(-1)).toEqual(['provider.list', { includeInactive: true }]);
    expect(tree.root.findAllByProps({ children: 'Clear failed' })).toHaveLength(0);
    expect(tree.root.findByProps({ selectedValue: 2 })).toBeDefined();
    expect(tree.root.findByProps({ value: 'glm' }).props.label).toBe('GLM');
    expect(notice()).toHaveLength(0);
    expect(createButton().props.disabled).toBe(false);
  });
});
