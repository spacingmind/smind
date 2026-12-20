import { useQuery } from "@tanstack/react-query";

import { clientId } from "@/lib/client-view";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";

/**
 * The principal this connection's new workspaces are labelled with (`client.whoami`, issue 1142): "local:<clientId>"
 * on a direct connection, "device:<id>" over the relay. An older daemon without the method, or any failure, reads as
 * null, and the sidebar then hides nothing.
 */
export function useClientPrincipal(enabled: boolean): string | null {
  const { client } = useDaemonConnection();
  const query = useQuery({
    queryKey: queryKeys.clientPrincipal(),
    enabled: enabled && client !== null,
    staleTime: Infinity,
    retry: false,
    queryFn: async (): Promise<string | null> => {
      if (!client) throw new Error("no daemon connection");
      try {
        const res = await client.call<{ principal?: string }>("client.whoami", { clientId: clientId() });
        return res?.principal || null;
      } catch {
        return null;
      }
    },
  });
  return query.data ?? null;
}
