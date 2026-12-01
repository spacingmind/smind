import type { JSX } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { ConnectAccountPanel } from "@/components/accounts-dialog";
import { AddFromRecipe } from "@/components/providers/add-from-recipe";
import { AddProviderInstance } from "@/components/providers/add-provider-instance";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { queryKeys } from "@/lib/query-keys";
import type { ProviderInfo } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";
import { useProvidersViewStore } from "@/stores/providers-view-store";

const COPY = {
  account: { title: "Connect an account", description: "Choose the provider, then sign in or paste a key." },
  instance: { title: "Add an instance", description: "A second login in its own config directory." },
  recipe: { title: "Add from a recipe", description: "Start from a ready-made compatible provider." },
} as const;

/**
 * The single Add provider menu's three panels as ONE dialog (issue 1080 AC4): the panel opens over the list instead of
 * pushing it down; at narrow widths the dialog is full width. "Connect an account" never pre-selects a provider.
 */
export function AddProviderDialogs({ client, providers }: { client: WsClient | null; providers: ProviderInfo[] }): JSX.Element | null {
  const kind = useProvidersViewStore((s) => s.addDialog);
  const close = useProvidersViewStore((s) => s.closeAddDialog);
  const queryClient = useQueryClient();
  if (kind === null) return null;
  const copy = COPY[kind];
  return (
    <Dialog open onOpenChange={(open) => !open && close()}>
      <DialogContent data-testid={`providers-dialog-${kind}`} showCloseButton={kind !== "account"} className="max-h-[85vh] w-full max-w-xl overflow-x-hidden overflow-y-auto max-sm:max-w-none">
        {/* The panels carry their own visible heading; the dialog keeps an accessible name and description. */}
        <DialogHeader className="sr-only">
          <DialogTitle>{copy.title}</DialogTitle>
          <DialogDescription>{copy.description}</DialogDescription>
        </DialogHeader>
        <div className="min-w-0 [&_*]:min-w-0 [&_p]:break-words">
        {kind === "account" ? (
          <ConnectAccountPanel
            client={client}
            providers={providers}
            onClose={close}
            onConnected={() => void queryClient.invalidateQueries({ queryKey: queryKeys.accountList() })}
          />
        ) : kind === "instance" ? (
          <AddProviderInstance hasClient={client !== null} />
        ) : (
          <AddFromRecipe hasClient={client !== null} onClose={close} />
        )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
