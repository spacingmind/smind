import type { RunCarry } from "@/lib/types";

/** Where a chat's turns move to another provider (#1147). */
export interface ProviderBoundary {
  /** The provider the turn starts on. */
  provider: string;
  /** How that turn's session began; undefined until the daemon has recorded it. */
  carry?: RunCarry;
}

/**
 * The boundary before runs[index]: set when that turn ran on a different
 * provider than the turn before it, null otherwise (the first turn, or the
 * same provider). Pure, so the timeline and the HTML export agree.
 */
export function providerBoundaryAt(runs: readonly { provider?: string; carry?: RunCarry }[], index: number): ProviderBoundary | null {
  if (index <= 0 || index >= runs.length) return null;
  const prev = runs[index - 1]?.provider;
  const run = runs[index];
  if (!run?.provider || !prev || prev === run.provider) return null;
  return run.carry ? { provider: run.provider, carry: run.carry } : { provider: run.provider };
}

/** The carry mode in words, lower case so it reads after "Continued on <provider> · ". */
export function carryLabel(carry: RunCarry | undefined): string | null {
  switch (carry) {
    case "native":
      return "resumed its own session";
    case "summary":
      return "earlier turns carried as a summary";
    case "none":
      return "earlier turns not carried";
    default:
      return null;
  }
}

/** The boundary's one-line text: "Continued on <provider>", then the carry mode when known. */
export function providerBoundaryText(providerLabel: string, carry: RunCarry | undefined): string {
  const mode = carryLabel(carry);
  return mode ? `Continued on ${providerLabel} · ${mode}` : `Continued on ${providerLabel}`;
}
