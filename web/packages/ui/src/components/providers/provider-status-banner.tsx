import type { JSX } from "react";

import type { ProviderSummary } from "@/lib/provider-list-model";
import { externalLinkProps } from "@/lib/external-link";
import { Icons } from "@/lib/icons";
import { Button } from "@/components/ui/button";
import { StatusDot } from "@/components/ui/status-dot";

/** The install guide the banner (and the empty state's card) links to: sign-in for CLI-login providers happens in the CLI itself. */
export const PROVIDER_INSTALL_DOC_URL = "https://www.spacingmind.com/docs/providers";

export interface ProviderStatusBannerActions {
  /** Opens the sign-in flow (the view store's requestConnect). */
  connect?: () => void;
  /** Re-runs `provider.test` for this provider. */
  retry?: () => void;
  /** The existing clear-cooldown flow. */
  clearCooldown?: () => void;
  /** A `provider.test` call is in flight. */
  retrying?: boolean;
}

export interface ProviderStatusBannerItem {
  id: string;
  label: string;
  kind: "oauth" | "api-key" | "cli" | "other";
  usesCliLogin: boolean;
}

function lowerFirst(text: string): string {
  return text.charAt(0).toLowerCase() + text.slice(1);
}

/** The banner's one sentence: the summary's answer, phrased with the provider's name where that reads better. */
function sentence(label: string, summary: ProviderSummary): string {
  switch (summary.state) {
    case "ready":
    case "cooldown":
    case "not_installed":
    case "not_signed_in":
      return `${label} is ${lowerFirst(summary.text)}`;
    case "error":
      return `${label}: ${summary.text}`;
    case "checking":
      return summary.text;
  }
}

function installGuideAction(id: string, label = "Install guide"): JSX.Element {
  return (
    <Button asChild size="xs" data-testid={`provider-status-action-${id}`}>
      <a {...externalLinkProps(PROVIDER_INSTALL_DOC_URL)}>
        {label}
        <Icons.externalLink aria-hidden className="size-3" />
      </a>
    </Button>
  );
}

/**
 * The detail's status banner (issue 1080 AC5): the ONE state sentence with
 * its dot, plus exactly ONE primary action for that state -- Sign in,
 * Install guide, Retry check, Clear cooldown or Check now. Ready shows the
 * sentence only. A failed `provider.test` RPC is an error ("Couldn't
 * check"), never ready text.
 */
export function ProviderStatusBanner({ item, summary, actions }: {
  item: ProviderStatusBannerItem;
  summary: ProviderSummary;
  actions: ProviderStatusBannerActions;
}): JSX.Element {
  const id = item.id;
  let action: JSX.Element | null;
  switch (summary.state) {
    case "not_signed_in":
      // Sign-in for a CLI-login provider happens in the CLI itself; the doc says so.
      action =
        item.kind === "cli" || item.usesCliLogin ? (
          installGuideAction(id, "How to sign in")
        ) : (
          <Button size="xs" data-testid={`provider-status-action-${id}`} onClick={() => actions.connect?.()}>
            Sign in
          </Button>
        );
      break;
    case "not_installed":
      action = installGuideAction(id);
      break;
    case "error":
      action = (
        <Button size="xs" disabled={actions.retrying} data-testid={`provider-status-action-${id}`} onClick={() => actions.retry?.()}>
          Retry check
        </Button>
      );
      break;
    case "cooldown":
      action = (
        <Button size="xs" data-testid={`provider-status-action-${id}`} onClick={() => actions.clearCooldown?.()}>
          I reset my quota, retry now
        </Button>
      );
      break;
    case "checking":
      action = (
        <Button size="xs" data-testid={`provider-status-action-${id}`} onClick={() => actions.retry?.()}>
          Check now
        </Button>
      );
      break;
    case "ready":
      action = null;
      break;
  }
  return (
    <div data-testid={`provider-status-banner-${id}`} className="flex flex-wrap items-center gap-2">
      <p className="flex items-center gap-1.5 text-ui-sm text-muted-foreground">
        <StatusDot status={summary.tone} className="size-2" />
        {sentence(item.label, summary)}
      </p>
      {action}
    </div>
  );
}
