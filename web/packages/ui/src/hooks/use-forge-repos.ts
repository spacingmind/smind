import { useInfiniteQuery } from "@tanstack/react-query";

import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import type { ForgeReposResult } from "@/lib/types";
import type { WsClient } from "@/lib/ws-client";

/** Repository pages share one cache entry per settled search on the connected host. */
export function useForgeRepos({ query, enabled = true, client }: { query: string; enabled?: boolean; client?: WsClient | null }) {
  const connection = useDaemonConnection();
  const activeClient = client === undefined ? connection.client : client;
  const normalizedQuery = query.trim();
  return useInfiniteQuery({
    queryKey: queryKeys.forgeRepos(normalizedQuery),
    initialPageParam: undefined as string | undefined,
    enabled: enabled && activeClient !== null,
    staleTime: 60_000,
    retry: false,
    queryFn: async ({ pageParam: cursor }) => {
      if (!activeClient) throw new Error("no daemon connection");
      return activeClient.call<ForgeReposResult>("forge.repos", {
        ...(normalizedQuery ? { query: normalizedQuery } : {}),
        ...(cursor ? { cursor } : {}),
        limit: 30,
      });
    },
    getNextPageParam: (lastPage) => lastPage.hasMore && lastPage.nextCursor ? lastPage.nextCursor : undefined,
  });
}
