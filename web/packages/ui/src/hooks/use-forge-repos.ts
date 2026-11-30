import { useInfiniteQuery } from "@tanstack/react-query";

import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import type { ForgeReposResult } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";

const REPO_LIST_STALE_MS = 60_000;
const REPO_LIST_GC_MS = 5 * 60_000;

/** Repository pages share one cache entry per settled search on the connected host. */
export function useForgeRepos({ query, enabled = true, client }: { query: string; enabled?: boolean; client?: WsClient | null }) {
  const connection = useDaemonConnection();
  const activeClient = client === undefined ? connection.client : client;
  const normalizedQuery = query.trim();
  return useInfiniteQuery({
    queryKey: queryKeys.forgeRepos(normalizedQuery),
    initialPageParam: undefined as string | undefined,
    enabled: enabled && activeClient !== null,
    staleTime: REPO_LIST_STALE_MS,
    gcTime: REPO_LIST_GC_MS,
    retry: false,
    retryOnMount: false,
    refetchOnMount: true,
    queryFn: async ({ pageParam: cursor }) => {
      if (!activeClient) throw new Error("no daemon connection");
      return activeClient.call<ForgeReposResult>("forge.repos", {
        ...(normalizedQuery ? { query: normalizedQuery } : {}),
        ...(cursor ? { cursor } : {}),
        limit: 30,
      });
    },
    getNextPageParam: (lastPage) => (lastPage.hasMore && lastPage.nextCursor ? lastPage.nextCursor : undefined),
  });
}
