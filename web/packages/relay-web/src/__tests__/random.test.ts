import { afterEach, expect, it } from 'vitest';
import { installRandomSource, randomBytes, CsprngUnavailableError } from '@smind/relay-client/src/random';
import { UnsupportedBrowserError } from '../identity';
import { installWebRandomSource } from '../random';

afterEach(() => {
  // setup.ts installs the node source for the other tests; restore a working one
  installWebRandomSource();
});

it('web_random_source_fills_from_webcrypto', () => {
  installRandomSource(null);
  expect(() => randomBytes(32)).toThrow(CsprngUnavailableError);
  installWebRandomSource();
  const a = randomBytes(32);
  const b = randomBytes(32);
  expect(a).toHaveLength(32);
  expect(Buffer.from(a).equals(Buffer.from(b))).toBe(false);
});

it('web_random_source_refuses_a_browser_without_getrandomvalues', () => {
  expect(() => installWebRandomSource({} as Crypto)).toThrow(UnsupportedBrowserError);
  expect(() => installWebRandomSource(null)).toThrow(UnsupportedBrowserError);
});
