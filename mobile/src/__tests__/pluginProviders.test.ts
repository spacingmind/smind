import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { listProviders, ProviderGate, ProviderInfo } from '../api';
import { defaultSelection, providerLabel, providerNote, providerOptions, selectModelChecked, selectProviderChecked } from '../providerCatalog';
import { gateNotice, isHardGate, selectionGate } from '../providerGate';
import { fakeConnection } from './pluginFixtures';

// Wire-shaped fixtures keep optional slot fields and unexpected secret values covered.
const plugin = {
  id: 'acme/agent', label: 'Acme Agent', plugin: 'acme', runner: 'acp',
  secretSlots: [{ name: 'token', label: 'API token', required: true }, { name: 'extra', label: 'Extra key', required: false }, { name: 'region' }],
  secrets: [{ name: 'token', env: 'TOKEN', set: true, fingerprint: 'ab12', ...{ value: 'private-test-value' } }],
} satisfies ProviderInfo & Record<string, unknown>;
const builtin: ProviderInfo = { id: 'codex-native', label: 'Codex' };
const current = { provider: builtin.id, model: '', mode: '', effort: '' };
const NOW = Date.parse('2026-12-01T00:00:00Z');

function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const path = join(dir, entry.name);
    return entry.isDirectory() ? (entry.name === '__tests__' ? [] : sources(path)) : /\.[jt]sx?$/.test(path) ? [path] : [];
  });
}

describe('AD21 mobile plugin providers', () => {
  it('labels picker options with plugin ownership while preserving built-ins and slash ids', () => {
    expect(providerLabel(plugin)).toBe('Acme Agent · plugin acme');
    expect(providerOptions([plugin, builtin], NOW)).toEqual([
      { value: 'acme/agent', label: 'Acme Agent · plugin acme' }, { value: builtin.id, label: 'Codex' },
    ]);
    expect(providerLabel({ ...plugin, label: undefined })).toBe('acme/agent · plugin acme');
  });

  it('shows active state and every read-only slot with required/optional and set/unset, never values', () => {
    const note = providerNote(plugin);
    expect(note).toContain('Active');
    expect(note).toContain('API token (token) · Required · Set');
    expect(note).toContain('Extra key (extra) · Optional · Not set');
    expect(note).toContain('region · Optional · Not set');
    expect(note).not.toContain('private-test-value');
    expect(note).not.toContain('ab12');
    expect(providerNote(builtin)).toBeNull();
  });

  it.each(['disabled', 'global_off'] as const)('derives a hard %s gate and enable hint even without a daemon gate', (pluginState) => {
    const p = { ...plugin, inactive: true, pluginState };
    const note = providerNote(p);
    expect(note).toContain(pluginState === 'global_off' ? 'Plugins are off' : 'Plugin disabled');
    expect(note).toContain('web Settings > Plugins');
    const gate = selectionGate(p, '', NOW)!;
    expect(gate.reason).toBe('plugin_unavailable');
    expect(isHardGate(gate)).toBe(true);
    expect(gateNotice(gate, NOW, true).action).toEqual({ kind: 'hint', text: expect.stringContaining('web Settings > Plugins') });
    expect(providerOptions([p], NOW)[0].label).toContain('plugin unavailable');
    expect(defaultSelection([p, builtin], { provider: p.id }, NOW)?.provider).toBe(builtin.id);
    expect(selectProviderChecked([p, builtin], p.id, current, undefined, NOW)).toBe(current);
    const model = { ...current, provider: p.id };
    expect(selectModelChecked({ ...p, modelGates: { fast: { reason: 'out_of_plan', advisory: true } } }, model, 'fast', NOW)).toBe(model);
  });

  it('keeps plugin_unavailable hard and offers the enable hint without an action payload', () => {
    const gate: ProviderGate = { reason: 'plugin_unavailable', advisory: true };
    expect(isHardGate(gate)).toBe(true);
    expect(gateNotice(gate, NOW, true)).toMatchObject({ badge: 'Plugin unavailable', hard: true, action: { kind: 'hint', text: expect.stringContaining('web Settings > Plugins') } });
  });

  it('blocks every model for a daemon plugin gate and tolerates partial inactive metadata', () => {
    const gate: ProviderGate = { reason: 'plugin_unavailable', action: { kind: 'enable_plugin', label: 'Enable plugin acme' } };
    const p = { ...plugin, gate, modelGates: { fast: { reason: 'out_of_plan', advisory: true } } };
    expect(selectionGate(p, 'fast', NOW)).toEqual(gate);
    expect(selectProviderChecked([p, builtin], p.id, current, undefined, NOW)).toBe(current);
    expect(selectionGate({ ...plugin, pluginState: 'global_off' }, '', NOW)?.reason).toBe('plugin_unavailable');
    expect(selectionGate({ ...plugin, inactive: true }, '', NOW)?.reason).toBe('plugin_unavailable');
  });

  it('routes plugin secret sign-in to web Providers or CLI and derives missing required secrets', () => {
    const p = { ...plugin, secrets: [] };
    const gate = selectionGate(p, '', NOW)!;
    expect(gate.reason).toBe('not_signed_in');
    // A wire sign_in action uses the same read-only mobile hint.
    const notice = gateNotice({ reason: 'not_signed_in', action: { kind: 'sign_in', target: 'settings:providers?provider=acme%2Fagent', label: 'Set API token' } }, NOW, true, p);
    expect(notice.action).toEqual({ kind: 'hint', text: expect.stringMatching(/web Settings > Providers.*CLI.*provider set-secret/) });
    expect(notice.action).not.toHaveProperty('provider');
    expect(defaultSelection([p, builtin], undefined, NOW)?.provider).toBe(builtin.id);
    expect(selectionGate(plugin, '', NOW)).toBeUndefined(); // Unset optional slots do not block.
  });

  it('requests inactive rows from provider.list and preserves their metadata', async () => {
    const row = { ...plugin, inactive: true, pluginState: 'disabled' };
    const { conn, calls } = fakeConnection(() => ({ providers: [row] }));
    expect(await listProviders(conn)).toEqual([row]);
    expect(calls).toEqual([['provider.list', { includeInactive: true }]]);
  });

  it('connects the native picker, ownership Badge, note and GateNotice to guarded create and retry', () => {
    const screen = readFileSync(join(__dirname, '..', 'screens', 'NewTaskScreen.tsx'), 'utf8');
    expect(screen).toContain("from '@expo/ui'");
    expect(screen).toContain('providerOptions(providers)');
    expect(screen).toMatch(/<Badge[^>]*>\{`plugin \$\{provider\.plugin\}`\}<\/Badge>/);
    expect(screen).toContain('providerNote(provider)');
    expect(screen).toMatch(/gateNotice\(gate, Date.now\(\), true, provider\)/);
    expect(screen).toMatch(/const selectionGuard =/);
    expect(screen).toMatch(/handleCreate[^]*?if \(!selectionGuard\(\)\) return;[^]*?submitNewTask/);
    expect(screen).toMatch(/handleRetry[^]*?if \(!selectionGuard\(\)\) return;[^]*?retryFirstRun/);
  });

  it('never names provider.setSecret in mobile production sources', () => {
    const root = join(__dirname, '..', '..');
    const hits = [...sources(join(root, 'src')), ...sources(join(root, 'app'))].filter((path) => /provider\.setSecret\b/.test(readFileSync(path, 'utf8').replace(/\/\/[^\n]*|\/\*[^]*?\*\//g, '')));
    expect(hits).toEqual([]);
  });
});
