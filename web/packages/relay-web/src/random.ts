// random.ts installs the browser's CSPRNG for the shared relay client: relay-client/src/random.ts deliberately has no
// default source (a missing CSPRNG must stop the connection, never weaken a key), so a web entry installs
// crypto.getRandomValues once at startup, the way mobile installs expo-crypto.

import { installRandomSource } from '@smind/relay-client/src/random';
import { UnsupportedBrowserError } from './identity';

export function installWebRandomSource(c: Pick<Crypto, 'getRandomValues'> | null | undefined = globalThis.crypto): void {
  if (!c || typeof c.getRandomValues !== 'function') throw new UnsupportedBrowserError();
  installRandomSource((bytes) => {
    c.getRandomValues(bytes);
  });
}
