// policySafety.test.ts: the permission policy screens are read-only -- no control that merges,
// approves or always allows, and daemon text is drawn only as Text.

import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

const ROOT = join(__dirname, '..', '..');
function files(dir: string): string[] {
  return readdirSync(dir).flatMap((e) => {
    const full = join(dir, e);
    return statSync(full).isDirectory() ? files(full) : /\.(ts|tsx)$/.test(e) ? [full] : [];
  });
}
const strip = (s: string) => s.replace(/\/\*[\s\S]*?\*\//g, '').replace(/(^|[^:])\/\/[^\n]*/g, '$1');
const SOURCES = [
  ...files(join(ROOT, 'src', 'policy')),
  join(ROOT, 'src/screens/PolicyScreen.tsx'),
  join(ROOT, 'src/screens/task/PermissionPolicyLine.tsx'),
  join(ROOT, 'src/transcript/permissionPolicyLine.ts'),
  join(ROOT, 'app/policy.tsx'),
];

describe('policy mobile safety', () => {
  it('policy sources have no merge or approve control', () => {
    expect(SOURCES.length).toBeGreaterThanOrEqual(8);
    for (const f of SOURCES) {
      expect(strip(readFileSync(f, 'utf8')), f).not.toMatch(/merge|approve|always[ _-]?allow|alwaysAllow/i);
    }
  });

  it('policy sources draw daemon text only as Text and never open links or run code', () => {
    for (const f of SOURCES) {
      expect(
        strip(readFileSync(f, 'utf8')),
        f,
      ).not.toMatch(/dangerouslySetInnerHTML|innerHTML|WebView|\bfetch\s*\(|Linking\.openURL|\beval\s*\(|new\s+Function|Markdown/);
    }
  });

  it('the scanner catches a planted always-allow control', () => {
    expect(strip('<Button label="Always allow" />')).toMatch(/merge|approve|always[ _-]?allow|alwaysAllow/i);
    expect(strip('// merge\nconst x = 1')).not.toMatch(/merge|approve|always[ _-]?allow|alwaysAllow/i);
  });
});
