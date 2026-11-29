/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** ADR-0013 AC1: set only by the desktop build (`build:desktop`); unset/absent in the daemon-embedded build. See `@/lib/platform`. */
  readonly VITE_SMIND_DESKTOP?: string;
}

/**
 * ADR-0052: true only in `vite build --mode hosted` (the hosted web client over the relay; replaced by `define`, so the
 * branches it guards are removed from every other bundle). A plain global under vitest, false in src/test/setup.ts.
 */
declare const __SMIND_HOSTED__: boolean;
