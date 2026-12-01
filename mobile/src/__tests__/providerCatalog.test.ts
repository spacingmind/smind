// providerCatalog.test.ts covers M6's pure selection logic: remembered
// wins / falls back when the remembered id left the catalog, per-provider
// re-resolution on provider switch, option lists, and what wireModelMode
// omits (the daemon default).

import { describe, expect, it } from 'vitest';
import { ProviderInfo } from '../api';
import {
  FALLBACK_PROVIDERS,
  catalogOrFallback,
  defaultSelection,
  effortOptions,
  modeOptions,
  modelOptions,
  providerLabel,
  providerNote,
  selectModelChecked,
  selectProvider,
  selectProviderChecked,
  wireModelMode,
} from '../providerCatalog';

const glm: ProviderInfo = {
  id: 'glm',
  label: 'GLM',
  defaultMode: 'default',
  modes: [
    { id: 'default', label: 'Default' },
    { id: 'acceptEdits', label: 'Accept edits', autoApproves: true },
  ],
  models: [
    { id: 'glm-4.7', label: 'GLM 4.7', default: true },
    { id: 'glm-air', label: 'GLM Air' },
  ],
};
const claude: ProviderInfo = {
  id: 'claude-native',
  modes: [{ id: 'plan', label: 'Plan' }, { id: 'bypassPermissions', label: 'Bypass', autoApproves: true }],
  defaultMode: 'plan',
  models: [{ id: 'sonnet', label: 'Sonnet', default: true }],
};

describe('defaultSelection', () => {
  it('first provider with its default model and defaultMode when nothing is remembered', () => {
    expect(defaultSelection([glm, claude])).toEqual({ provider: 'glm', model: 'glm-4.7', mode: 'default', effort: '' });
  });

  it('remembered provider wins when it is in the catalog, with its remembered model/mode', () => {
    const remembered = { provider: 'claude-native', byProvider: { 'claude-native': { model: 'sonnet', mode: 'bypassPermissions' } } };
    expect(defaultSelection([glm, claude], remembered)).toEqual({ provider: 'claude-native', model: 'sonnet', mode: 'bypassPermissions', effort: '' });
  });

  it('an unknown remembered provider falls back to the first provider', () => {
    expect(defaultSelection([glm], { provider: 'gone' })).toEqual({ provider: 'glm', model: 'glm-4.7', mode: 'default', effort: '' });
  });

  it('remembered model/mode ignored when no longer in the catalog', () => {
    const remembered = { provider: 'glm', byProvider: { glm: { model: 'glm-5', mode: 'deleted' } } };
    expect(defaultSelection([glm], remembered)).toEqual({ provider: 'glm', model: 'glm-4.7', mode: 'default', effort: '' });
  });

  it('a provider without models/modes yields "" for both', () => {
    const bare: ProviderInfo = { id: 'bare' };
    expect(defaultSelection([bare])).toEqual({ provider: 'bare', model: '', mode: '', effort: '' });
  });

  it('empty catalog returns null', () => {
    expect(defaultSelection([])).toBeNull();
  });
});

describe('selectProvider', () => {
  it('re-resolves model+mode for the new provider (remembered else defaults)', () => {
    const remembered = { byProvider: { glm: { model: 'glm-air' } } };
    expect(selectProvider([glm, claude], 'claude-native', remembered)).toEqual({ provider: 'claude-native', model: 'sonnet', mode: 'plan', effort: '' });
    expect(selectProvider([glm, claude], 'glm', remembered)).toEqual({ provider: 'glm', model: 'glm-air', mode: 'default', effort: '' });
  });

  it('an unknown provider id yields empty model/mode', () => {
    expect(selectProvider([glm], 'nope')).toEqual({ provider: 'nope', model: '', mode: '', effort: '' });
  });
});

describe('labels and options', () => {
  it('providerLabel is label ?? id', () => {
    expect(providerLabel(glm)).toBe('GLM');
    expect(providerLabel({ id: 'kimi' })).toBe('kimi');
  });

  it('modelOptions starts with the synthetic Default, then the catalog', () => {
    expect(modelOptions(glm)).toEqual([
      { value: '', label: 'Default' },
      { value: 'glm-4.7', label: 'GLM 4.7' },
      { value: 'glm-air', label: 'GLM Air' },
    ]);
    expect(modelOptions(undefined)).toEqual([{ value: '', label: 'Default' }]);
  });

  it('modeOptions lists the catalog and appends " (auto-approves)", with no synthetic Default', () => {
    expect(modeOptions(glm)).toEqual([
      { value: 'default', label: 'Default' },
      { value: 'acceptEdits', label: 'Accept edits (auto-approves)' },
    ]);
    expect(modeOptions(undefined)).toEqual([]);
  });

  it('a disabled mode stays listed with its reason and is not selectable', () => {
    const reason = 'auto mode needs a safety check this gateway cannot answer';
    expect(modeOptions({ id: 'gw', modes: [{ id: 'auto', label: 'Auto mode', autoApproves: true, disabled: true, disabledReason: reason }] })).toEqual([
      { value: 'auto', label: `Auto mode (auto-approves) — ${reason}`, enabled: false },
    ]);
  });
});

describe('wireModelMode', () => {
  it("omits '' (daemon default model) and the provider's defaultMode", () => {
    expect(wireModelMode(glm, { provider: 'glm', model: '', mode: 'default', effort: '' })).toEqual({});
  });

  it('sends a chosen model and a non-default mode', () => {
    expect(wireModelMode(glm, { provider: 'glm', model: 'glm-air', mode: 'acceptEdits', effort: '' })).toEqual({ model: 'glm-air', permissionMode: 'acceptEdits' });
  });

  it('with no provider entry, any non-empty selection still goes out', () => {
    expect(wireModelMode(undefined, { provider: 'x', model: 'm', mode: 'acceptEdits', effort: '' })).toEqual({ model: 'm', permissionMode: 'acceptEdits' });
  });
});

// ADR-0042 AC31: ids are strings, the daemon's list is the single source, the four built-ins are only the offline fallback.
describe('custom providers and the offline fallback', () => {
  const instance: ProviderInfo = { id: 'claude-work', label: 'Claude work', runner: 'claude-native', extends: 'claude-native', custom: true, defaultMode: 'default' };
  const acp: ProviderInfo = { id: 'my-acp', runner: 'acp', custom: true };

  it('takes an unknown id through selection and labels without any table: the label is the catalog label, else the raw id', () => {
    const catalog = [claude, instance, acp];
    expect(selectProvider(catalog, 'claude-work').provider).toBe('claude-work');
    expect(providerLabel(instance)).toBe('Claude work');
    expect(providerLabel(acp)).toBe('my-acp');
    expect(defaultSelection(catalog, { provider: 'my-acp' })?.provider).toBe('my-acp');
  });

  it('serves the daemon list as is when it answered: no built-in is back-filled', () => {
    const served = [instance, acp];
    expect(catalogOrFallback(served)).toBe(served);
    expect(catalogOrFallback(served).map((p) => p.id)).toEqual(['claude-work', 'my-acp']);
  });

  it('falls back to the four built-ins only when the fetch failed or listed nothing', () => {
    const ids = ['claude-native', 'codex-native', 'glm', 'kimi'];
    expect(catalogOrFallback(null).map((p) => p.id)).toEqual(ids);
    expect(catalogOrFallback([]).map((p) => p.id)).toEqual(ids);
    expect(FALLBACK_PROVIDERS.map((p) => providerLabel(p))).toEqual(['Claude Code', 'Codex', 'GLM', 'Kimi']);
  });
});

// The read-only note over provider.list's new fields: recipe / unverified / key state.
describe('providerNote', () => {
  it('is null for a plain built-in and for undefined', () => {
    expect(providerNote(undefined)).toBeNull();
    expect(providerNote(claude)).toBeNull();
  });

  it('names the recipe, unverified and key state', () => {
    const p: ProviderInfo = {
      id: 'claude-work',
      recipe: 'zai-glm',
      unverified: true,
      secrets: [{ name: 'api-key', env: 'ANTHROPIC_AUTH_TOKEN', set: true, fingerprint: 'ab12' }],
    };
    expect(providerNote(p)).toBe('Recipe zai-glm · Unverified · Key set (…ab12)');
  });

  it('says key not set when any secret is unset', () => {
    const single: ProviderInfo = { id: 'x', secrets: [{ name: 'api-key', env: 'ANTHROPIC_AUTH_TOKEN', set: false }] };
    expect(providerNote(single)).toBe('Key not set');
    const multi: ProviderInfo = {
      id: 'y',
      secrets: [
        { name: 'api-key', env: 'A', set: true, fingerprint: 'ab12' },
        { name: 'refresh', env: 'B', set: false },
      ],
    };
    expect(providerNote(multi)).toBe('Key not set');
  });

  it('never includes anything but the fingerprint of a secret', () => {
    const p = {
      id: 'x',
      secrets: [{ name: 'api-key', env: 'ANTHROPIC_AUTH_TOKEN', set: true, fingerprint: 'ab12', value: 'sk-test-SENTINEL-0001' }],
    } as unknown as ProviderInfo;
    const note = providerNote(p);
    expect(note).toBe('Key set (…ab12)');
    expect(note).not.toContain('SENTINEL');
  });

  it('leaves the offline fallback list unchanged', () => {
    expect(FALLBACK_PROVIDERS.map((p) => p.id)).toEqual(['claude-native', 'codex-native', 'glm', 'kimi']);
    for (const p of FALLBACK_PROVIDERS) {
      expect(p.recipe).toBeUndefined();
      expect(p.secrets).toBeUndefined();
      expect(p.unverified).toBeUndefined();
    }
  });
});

describe('reasoning efforts', () => {
  const codex: ProviderInfo = {
    id: 'codex-native',
    defaultMode: 'default',
    modes: [{ id: 'default', label: 'Default' }],
    models: [
      { id: 'gpt-a', label: 'A', default: true, defaultEffort: 'medium', efforts: [{ id: 'low' }, { id: 'medium' }, { id: 'xhigh' }] },
      { id: 'gpt-b', label: 'B', defaultEffort: 'high', efforts: [{ id: 'high' }, { id: 'custom-deep' }] },
      { id: 'gpt-c', label: 'C' },
    ],
  };
  const sel = (model: string, effort: string) => ({ provider: 'codex-native', model, mode: '', effort });

  it('lists a Default row named after defaultEffort, then the model efforts; differs per model', () => {
    expect(effortOptions(codex, 'gpt-a')).toEqual([
      { value: '', label: 'Default (Medium)' },
      { value: 'low', label: 'Low' },
      { value: 'medium', label: 'Medium' },
      { value: 'xhigh', label: 'Extra high' },
    ]);
    expect(effortOptions(codex, 'gpt-b')).toEqual([
      { value: '', label: 'Default (High)' },
      { value: 'high', label: 'High' },
      { value: 'custom-deep', label: 'Custom-deep' },
    ]);
  });

  it("uses the provider's default model for '' and returns [] for a model or provider with none", () => {
    expect(effortOptions(codex, '')[0].label).toBe('Default (Medium)');
    expect(effortOptions(codex, 'gpt-c')).toEqual([]);
    expect(effortOptions(glm, 'glm-air')).toEqual([]);
    expect(effortOptions(undefined, '')).toEqual([]);
  });

  it('resets effort when the new model does not list it, keeps it when it does', () => {
    expect(selectModelChecked(codex, sel('gpt-a', 'xhigh'), 'gpt-b').effort).toBe('');
    expect(selectModelChecked(codex, sel('gpt-a', 'low'), 'gpt-c').effort).toBe('');
    expect(selectModelChecked(codex, sel('gpt-a', 'medium'), 'gpt-a').effort).toBe('medium');
    expect(selectModelChecked(codex, sel('gpt-b', 'high'), 'gpt-a').effort).toBe('');
  });

  it('resets effort on provider switch and starts selections with none', () => {
    expect(selectProvider([codex, glm], 'glm').effort).toBe('');
    expect(selectProviderChecked([codex, glm], 'glm', sel('gpt-a', 'low')).effort).toBe('');
    expect(defaultSelection([codex])?.effort).toBe('');
  });

  it('wireModelMode sends thinkingLevel only for a listed non-empty effort', () => {
    expect(wireModelMode(codex, sel('gpt-a', 'xhigh'))).toEqual({ model: 'gpt-a', thinkingLevel: 'xhigh' });
    expect(wireModelMode(codex, sel('gpt-a', ''))).toEqual({ model: 'gpt-a' });
    expect(wireModelMode(codex, sel('gpt-b', 'xhigh'))).toEqual({ model: 'gpt-b' });
    expect(wireModelMode(codex, sel('', 'medium'))).toEqual({ thinkingLevel: 'medium' });
    expect(wireModelMode(glm, { provider: 'glm', model: '', mode: 'default', effort: 'high' })).toEqual({});
  });

  it('lists Claude thinking words, then the model effort ids, and sends a listed one', () => {
    const claude: ProviderInfo = {
      id: 'claude-native',
      runner: 'claude-native',
      models: [
        { id: 'opus', label: 'Opus', default: true, efforts: [{ id: 'low' }, { id: 'medium' }, { id: 'high' }, { id: 'xhigh' }, { id: 'max' }] },
        { id: 'gw', label: 'Gateway', efforts: [{ id: 'low' }, { id: 'medium' }, { id: 'high' }] },
        { id: 'bare', label: 'Bare' },
      ],
    };
    const words = ['', 'off', 'standard', 'extended'];
    expect(effortOptions(claude, 'opus').map((o) => o.value)).toEqual([...words, 'low', 'medium', 'high', 'xhigh', 'max']);
    expect(effortOptions(claude, 'opus').map((o) => o.label)).toEqual(['Default', 'Off', 'Standard', 'Extended', 'Low', 'Medium', 'High', 'Extra high', 'Max']);
    expect(effortOptions(claude, 'gw').map((o) => o.value)).toEqual([...words, 'low', 'medium', 'high']);
    expect(effortOptions(claude, 'bare').map((o) => o.value)).toEqual(words);
    expect(effortOptions(claude, '').map((o) => o.value)).toEqual([...words, 'low', 'medium', 'high', 'xhigh', 'max']);
    const instance: ProviderInfo = { id: 'claude-work', runner: 'claude-native', extends: 'claude-native', models: [{ id: 'm', label: 'M', efforts: [{ id: 'low' }, { id: 'medium' }, { id: 'high' }] }] };
    expect(effortOptions(instance, 'm').map((o) => o.value)).toEqual([...words, 'low', 'medium', 'high']);
    expect(effortOptions({ id: 'claude-native', runner: 'claude-native', thinking: 'hidden' }, '')).toEqual([]);
    const claudeSel = (model: string, effort: string) => ({ provider: 'claude-native', model, mode: '', effort });
    expect(wireModelMode(claude, claudeSel('opus', 'max'))).toEqual({ model: 'opus', thinkingLevel: 'max' });
    expect(wireModelMode(claude, claudeSel('opus', 'standard'))).toEqual({ model: 'opus', thinkingLevel: 'standard' });
    expect(wireModelMode(claude, claudeSel('gw', 'xhigh'))).toEqual({ model: 'gw' });
    expect(wireModelMode(claude, claudeSel('opus', ''))).toEqual({ model: 'opus' });
  });
});
