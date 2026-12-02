import { formatCooldownUntil } from "@/lib/account-usage/format";
import { formatProviderReason } from "@/lib/provider-reason";

/**
 * The list page's model (issue 1080): every provider row shows ONE summary
 * line chosen by a fixed precedence chain, a short status word, and lands in
 * exactly one group (Needs attention / Ready / Not set up). Pure data in,
 * plain strings out: the row, the list and the detail's status banner all
 * read the same answer so no two surfaces disagree.
 */
export type ProviderListState =
  | "cooldown"
  | "not_installed"
  | "not_signed_in"
  | "error"
  | "checking"
  | "ready";

export type ProviderListGroup = "attention" | "ready" | "setup";

export type ProviderListTone = "success" | "warning" | "danger" | "neutral";

export interface ProviderSummaryInput {
  id: string;
  label: string;
  inactive?: boolean;
  /** A plugin required slot is unset; an executable health probe cannot make it ready. */
  pluginSecretMissing?: boolean;
  pluginState?: "disabled" | "global_off";
  /** The nav kind: "cli" for CLI-login providers, "oauth"/"api-key" for account-backed ones, "other" for the unmapped bucket. */
  kind: "oauth" | "api-key" | "cli" | "other";
  /** An instance made from a catalog recipe. */
  recipe?: boolean;
  /** The provider this instance extends, already resolved to a display label ("Claude Code"). */
  extendsLabel?: string | null;
  /** Runs on this provider use the CLI's own login (kind "cli", an instance, or a proxy-consumed account provider). */
  usesCliLogin: boolean;
  accountsCount: number;
  modelsCount: number;
  /** The cached `provider.test` answer, when one exists. */
  test?: { ok: boolean; detail: string } | undefined;
  /** True when the `provider.test` RPC itself failed (no verdict, only "couldn't check"). */
  rpcFailed: boolean;
  /** Live cooldown end (epoch ms, in the future), or null. */
  cooldownUntil: number | null;
  now?: number;
}

export interface ProviderSummary {
  state: ProviderListState;
  /** The right-side status word ("Ready", "Cooling down", ...): the text next to the dot. */
  status: string;
  /** The row's ONE summary line (the precedence chain's answer). */
  text: string;
  tone: ProviderListTone;
  group: ProviderListGroup;
}

/** Provider ids the search field only appears above (issue decision 5: keep the screen quiet below that). */
export const PROVIDER_SEARCH_THRESHOLD = 8;

/**
 * "Not installed" is derived in the UI (issue decision 2: the daemon exposes
 * no installed flag): the CLI provider's PATH/config check comes back with
 * the executable or its directory missing. Anything else that fails is an
 * error, and "not signed in" is its own detail string.
 */
export function isNotInstalledDetail(detail: string): boolean {
  return (
    detail.includes("executable file not found") ||
    detail.includes("not found on PATH") ||
    detail.includes("binary not found")
  );
}

export function isNotSignedInDetail(detail: string): boolean {
  return detail.includes("not signed in") || detail.includes("no account configured");
}

function readyText(input: ProviderSummaryInput): string {
  const parts: string[] = ["Ready"];
  if (input.usesCliLogin) parts.push("CLI login");
  if (input.accountsCount > 0) parts.push(`${input.accountsCount} account${input.accountsCount === 1 ? "" : "s"}`);
  if (!input.usesCliLogin && input.modelsCount > 0) parts.push(`${input.modelsCount} model${input.modelsCount === 1 ? "" : "s"}`);
  return parts.join(" · ");
}

/**
 * The precedence chain (issue 1080): cooling down until T > not installed >
 * not signed in > error text > checking > ready. A failed `provider.test`
 * RPC ("couldn't check") never reads as ready; without a test answer a
 * credential provider with no account is "Not signed in", everything else
 * is still "Checking".
 */
export function providerSummary(input: ProviderSummaryInput): ProviderSummary {
  if (input.inactive) return {
    state: "error", status: "Inactive",
    text: input.pluginState === "global_off" ? "Plugins are off" : "Plugin disabled",
    tone: "danger", group: "attention",
  };
  if (input.pluginSecretMissing) return {
    state: "not_signed_in", status: "Key not set", text: "Key not set",
    tone: "warning", group: "attention",
  };
  const now = input.now ?? Date.now();
  if (input.cooldownUntil !== null && input.cooldownUntil > now) {
    return {
      state: "cooldown",
      status: "Cooling down",
      text: `Cooling down until ${formatCooldownUntil(input.cooldownUntil, now)}`,
      tone: "warning",
      group: "attention",
    };
  }
  if (input.rpcFailed) {
    return { state: "error", status: "Couldn't check", text: "Couldn't check", tone: "danger", group: "attention" };
  }
  if (input.test !== undefined) {
    if (input.test.ok) {
      return { state: "ready", status: "Ready", text: readyText(input), tone: "success", group: "ready" };
    }
    if (isNotInstalledDetail(input.test.detail)) {
      return { state: "not_installed", status: "Not installed", text: "Not installed", tone: "neutral", group: "setup" };
    }
    if (isNotSignedInDetail(input.test.detail)) {
      return { state: "not_signed_in", status: "Not signed in", text: "Not signed in", tone: "neutral", group: "setup" };
    }
    return {
      state: "error",
      status: "Error",
      text: formatProviderReason(input.test.detail),
      tone: "danger",
      group: "attention",
    };
  }
  if (input.kind !== "cli" && input.kind !== "other" && input.accountsCount === 0) {
    return { state: "not_signed_in", status: "Not signed in", text: "Not signed in", tone: "neutral", group: "setup" };
  }
  return { state: "checking", status: "Checking", text: "Checking…", tone: "neutral", group: "setup" };
}

export interface ProviderGroupInfo<T> {
  id: ProviderListGroup;
  label: string;
  count: number;
  items: T[];
}

const GROUP_ORDER: { id: ProviderListGroup; label: string }[] = [
  { id: "attention", label: "Needs attention" },
  { id: "ready", label: "Ready" },
  { id: "setup", label: "Not set up" },
];

/** Groups the items by their summary's group, in Needs attention / Ready / Not set up order, hiding empty groups. */
export function buildProviderGroups<T>(items: T[], groupOf: (item: T) => ProviderListGroup): ProviderGroupInfo<T>[] {
  const buckets = new Map<ProviderListGroup, T[]>([
    ["attention", []],
    ["ready", []],
    ["setup", []],
  ]);
  for (const item of items) {
    const bucket = buckets.get(groupOf(item));
    if (bucket) bucket.push(item);
  }
  return GROUP_ORDER.flatMap(({ id, label }) => {
    const grouped = buckets.get(id) ?? [];
    if (grouped.length === 0) return [];
    return [{ id, label, count: grouped.length, items: grouped }];
  });
}

/** Whether the row matches the list's search query: id, label or the recipe name, case-insensitive substring. */
export function matchesProviderQuery(input: {
  id: string;
  label: string;
  recipe?: string | undefined;
}, query: string): boolean {
  const needle = query.trim().toLowerCase();
  if (needle === "") return true;
  const haystacks = [input.id, input.label, input.recipe ?? ""].map((value) => value.toLowerCase());
  return haystacks.some((value) => value.includes(needle));
}
