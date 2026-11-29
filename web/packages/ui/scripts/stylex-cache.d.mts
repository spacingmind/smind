import type { Plugin } from "vite";

export function cacheKey(input: { id: string; code: string; keyParts: unknown }): string;
export function stylexTransformCache(options: { cacheDir: string; rootDir?: string; keyParts: unknown }): {
  pre: Plugin;
  post: Plugin;
  stats: { hits: number; misses: number };
};
