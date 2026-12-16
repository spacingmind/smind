import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import type { WsClient } from "@/lib/ws-client";

/**
 * The scoped agent memory (#1293) on the shared React Query cache: `memory.list` reads, and the
 * Human-only `memory.set` / `memory.activate` / `memory.delete` writes. The `memory.changed` event
 * (ids and status only, never the text) re-reads every list through the event bridge, so an agent's
 * write or another client's edit shows without a refresh; each mutation also invalidates the lists
 * itself, for a connection whose subscribe failed.
 */

export type MemoryKind = "fact" | "preference" | "decision" | "open_question";
export type MemoryStatus = "active" | "pending";

export const MEMORY_KINDS: readonly MemoryKind[] = ["fact", "preference", "decision", "open_question"];

/** The store's limit on one entry's body (store.MemoryBodyMaxBytes). */
export const MEMORY_BODY_MAX_BYTES = 2000;

export interface MemoryEntry {
  id: number;
  workspaceId: number;
  /** The scope's task; absent for a workspace-scoped entry. */
  taskId?: number;
  scope: "workspace" | "task";
  kind: MemoryKind;
  body: string;
  status: MemoryStatus;
  version: number;
  /** "human" or "agent:task:<id>". */
  author: string;
  sourceTaskId?: number;
  sourceRunId?: string;
  createdAt: string;
  updatedAt: string;
}

function useClient(): WsClient | null {
  return useDaemonConnection().client;
}

function requireClient(client: WsClient | null): WsClient {
  if (!client) throw new Error("no daemon connection");
  return client;
}

/** One workspace's entries in one status (both scopes), newest first as the daemon orders them. */
export function useMemoryEntries(workspaceId: number, status: MemoryStatus, query: string) {
  const client = useClient();
  return useQuery({
    queryKey: queryKeys.agentMemoryList(workspaceId, status, query),
    enabled: client !== null && workspaceId > 0,
    retry: false,
    // Typing in the search box keeps the last answer on screen instead of flashing the loading rows; another
    // workspace or tab never shows this one's entries.
    placeholderData: (previous, previousQuery) => {
      const k = previousQuery?.queryKey;
      return k && k[1] === workspaceId && k[2] === status ? previous : undefined;
    },
    queryFn: async (): Promise<MemoryEntry[]> => {
      const out = await requireClient(client).call<{ entries: MemoryEntry[] | null } | null>("memory.list", {
        workspaceId,
        status,
        ...(query ? { query } : {}),
      });
      return out?.entries ?? [];
    },
  });
}

export interface MemorySetParams {
  /** With version: edit this entry (compare-and-set). Without: create one in workspaceId. */
  id?: number;
  version?: number;
  workspaceId?: number;
  kind: MemoryKind;
  body: string;
}

function useMemoryMutation<P>(method: string, toParams: (p: P) => Record<string, unknown>) {
  const client = useClient();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (p: P) => requireClient(client).call<unknown>(method, toParams(p)),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: queryKeys.agentMemoryAll() }),
  });
}

/** The Human's create (scope workspace) or edit of an entry. A stale version is refused by the daemon. */
export function useSetMemory() {
  return useMemoryMutation<MemorySetParams>("memory.set", (p) =>
    p.id ? { id: p.id, version: p.version, kind: p.kind, body: p.body } : { workspaceId: p.workspaceId, scope: "workspace", kind: p.kind, body: p.body },
  );
}

/** Make a pending entry active, at the version the Human reviewed. */
export function useActivateMemory() {
  return useMemoryMutation<{ id: number; version: number }>("memory.activate", (p) => ({ id: p.id, version: p.version }));
}

/** Remove an entry and its history for good. */
export function useDeleteMemory() {
  return useMemoryMutation<{ id: number }>("memory.delete", (p) => ({ id: p.id }));
}
