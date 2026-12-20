import type { Workspace } from "@/lib/types";

/**
 * The sidebar's "Only workspaces added here" filter (issue 1142). A workspace is another client's when the daemon
 * labelled it with a client and that client is not this connection's `principal` (`client.whoami`). Unlabelled
 * workspaces (older rows, the CLI, an agent) are never hidden, and without a known principal nothing is.
 */
export function isOtherClients(ws: Pick<Workspace, "createdByClient">, principal: string | null): boolean {
  return !!principal && !!ws.createdByClient && ws.createdByClient !== principal;
}

/** Whether the filter has anything to hide, so the sidebar shows its toggle only then. */
export function hasOtherClients(workspaces: readonly Pick<Workspace, "createdByClient">[] | null, principal: string | null): boolean {
  return (workspaces ?? []).some((ws) => isOtherClients(ws, principal));
}

/** Whether any workspace carries a client label at all: until one does, the sidebar never asks who it is. */
export function anyClientLabel(workspaces: readonly Pick<Workspace, "createdByClient">[] | null): boolean {
  return (workspaces ?? []).some((ws) => !!ws.createdByClient);
}
