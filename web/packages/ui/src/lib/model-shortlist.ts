/**
 * The model picker's "shown first" shortlist (issue 1130): per daemon and per provider, the model ids the person
 * marked to sit above the rest. A display preference of this client only -- it never touches the daemon's model
 * catalog, a profile or a provider default, and it never selects anything. Same read/validate/write contract as every
 * other localStorage preference (lib/storage.ts): reads never throw and fall back to "nothing marked".
 *
 * Stored shape: `{ [daemonScope]: { [providerId]: modelId[] } }`. An id the catalog no longer lists stays stored (a
 * catalog refresh or a provider that is briefly gone must not lose the person's marks); it is simply not shown.
 */

import { readStored, writeStored, STORAGE_KEYS } from "@/lib/storage";

export type ModelShortlists = Record<string, Record<string, string[]>>;

function isStringArray(value: unknown): value is string[] {
  return Array.isArray(value) && value.every((v) => typeof v === "string");
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function isModelShortlists(value: unknown): value is ModelShortlists {
  return isRecord(value) && Object.values(value).every((byProvider) => isRecord(byProvider) && Object.values(byProvider).every(isStringArray));
}

const EMPTY: ModelShortlists = {};
const NONE: readonly string[] = [];

export function readModelShortlists(): ModelShortlists {
  return readStored<ModelShortlists>(STORAGE_KEYS.modelShortlist, EMPTY, isModelShortlists);
}

export function writeModelShortlists(value: ModelShortlists): void {
  // Nothing marked anywhere removes the key rather than persisting "{}".
  writeStored(STORAGE_KEYS.modelShortlist, Object.keys(value).length === 0 ? undefined : value);
}

/** The ids marked for one daemon and provider, in the order they were marked. */
export function shortlistFor(all: ModelShortlists, scope: string, provider: string): readonly string[] {
  return all[scope]?.[provider] ?? NONE;
}

/** `all` with one provider's list replaced; an empty list drops the provider (and an emptied daemon) entirely. */
function withList(all: ModelShortlists, scope: string, provider: string, list: string[]): ModelShortlists {
  const byProvider = { ...(all[scope] ?? {}) };
  if (list.length === 0) delete byProvider[provider];
  else byProvider[provider] = list;
  const next = { ...all };
  if (Object.keys(byProvider).length === 0) delete next[scope];
  else next[scope] = byProvider;
  return next;
}

/** Marks (or unmarks) one model. The provider's synthetic default row ("") is never marked. */
export function withModelShownFirst(all: ModelShortlists, scope: string, provider: string, modelId: string, shown: boolean): ModelShortlists {
  if (modelId === "") return all;
  const current = shortlistFor(all, scope, provider);
  const has = current.includes(modelId);
  if (has === shown) return all;
  return withList(all, scope, provider, shown ? [...current, modelId] : current.filter((id) => id !== modelId));
}

/** Reset: the provider goes back to the catalog's own order. */
export function withShortlistReset(all: ModelShortlists, scope: string, provider: string): ModelShortlists {
  return withList(all, scope, provider, []);
}

/**
 * Splits catalog rows into the marked ones and the rest, both in catalog order. Marked ids the rows do not list are
 * ignored here (kept in storage). With nothing marked that the rows list, `first` is empty and `rest` is the catalog
 * unchanged -- the default view is the catalog's order.
 */
export function splitByShortlist<T extends { modelId: string }>(rows: readonly T[], shortlist: readonly string[]): { first: T[]; rest: T[] } {
  if (shortlist.length === 0) return { first: [], rest: [...rows] };
  const marked = new Set(shortlist);
  const first: T[] = [];
  const rest: T[] = [];
  for (const row of rows) {
    if (row.modelId !== "" && marked.has(row.modelId)) first.push(row);
    else rest.push(row);
  }
  return { first, rest };
}
