import { useQuery, useQueryClient } from "@tanstack/react-query";

import { isFleetOff, normalizeSas, type FleetAuditEntry, type FleetGrant, type FleetHost, type FleetHostList } from "@/lib/fleet-types";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";

/**
 * The connected hosts (`fleet.host.list`, ADR-0048), ONE cache entry per connection; the event bridge refetches it on
 * `fleet.hosts.changed`. A daemon without the fleet methods answers "method not found": that reads as `off`, not an error.
 */
export function useFleetHosts() {
  const { client } = useDaemonConnection();
  return useQuery({
    queryKey: queryKeys.fleetHosts(),
    enabled: client !== null,
    staleTime: Infinity,
    retry: false,
    retryOnMount: false,
    queryFn: async (): Promise<FleetHostList> => {
      if (!client) throw new Error("no daemon connection");
      try {
        const res = await client.call<{ hosts?: FleetHost[] }>("fleet.host.list", {});
        return { off: false, hosts: res?.hosts ?? [] };
      } catch (err) {
        if (isFleetOff(err)) return { off: true, hosts: [] };
        throw err;
      }
    },
  });
}

/** How many audit rows a host's Activity row shows. */
export const HOST_ACTIVITY_LIMIT = 20;

/**
 * One host's latest fleet exchanges (`fleet.host.audit`, human-only and read-only). Off until `enabled` (the Activity
 * row is opened); always refetched on open so it is current, and refetchable by hand.
 */
export function useFleetHostAudit(hostId: string, enabled: boolean) {
  const { client } = useDaemonConnection();
  return useQuery({
    queryKey: queryKeys.fleetHostAudit(hostId),
    enabled: enabled && client !== null,
    staleTime: 0,
    retry: false,
    queryFn: async (): Promise<FleetAuditEntry[]> => {
      if (!client) throw new Error("no daemon connection");
      const res = await client.call<{ rows?: FleetAuditEntry[] }>("fleet.host.audit", { hostId, limit: HOST_ACTIVITY_LIMIT });
      return res?.rows ?? [];
    },
  });
}

/** The fleet.host.* mutations. Each re-reads the host list afterwards, whether it succeeded or not. */
export function useFleetHostActions() {
  const { client } = useDaemonConnection();
  const queryClient = useQueryClient();
  const call = async <T,>(method: string, params: unknown): Promise<T> => {
    if (!client) throw new Error("no daemon connection");
    try {
      return await client.call<T>(method, params);
    } finally {
      void queryClient.invalidateQueries({ queryKey: queryKeys.fleetHosts() });
    }
  };
  return {
    invite: (windowMinutes?: number): Promise<{ invite: string; expiresAt: string }> =>
      call("fleet.host.invite", windowMinutes === undefined ? {} : { window: `${windowMinutes}m` }),
    /** `password` is the OTHER daemon's, needed only when it has one; it goes in the call's params and nowhere else. */
    add: async (invite: string, alias?: string, allowCleartext?: boolean, password?: string): Promise<FleetHost> => {
      const params: Record<string, unknown> = { invite };
      if (alias) params.alias = alias;
      if (allowCleartext) params.allowCleartext = true;
      if (password) params.password = password;
      return (await call<{ host: FleetHost }>("fleet.host.add", params)).host;
    },
    approve: (hostId: string, sas: string, grant: FleetGrant): Promise<unknown> =>
      call("fleet.host.approve", { hostId, sas: normalizeSas(sas), grant }),
    reject: (hostId: string): Promise<unknown> => call("fleet.host.reject", { hostId }),
    remove: (hostId: string): Promise<unknown> => call("fleet.host.rm", { hostId }),
    revoke: (hostId: string): Promise<unknown> => call("fleet.host.revoke", { hostId }),
    /** Merge `set` into and drop `remove` from this host's labels; the daemon validates and answers the resulting set. */
    setLabels: (hostId: string, change: { set?: Record<string, string>; remove?: string[] }): Promise<{ labels: Record<string, string> }> =>
      call("fleet.host.labels", { hostId, ...change }),
    rename: (hostId: string, alias: string): Promise<unknown> => call("fleet.host.rename", { hostId, alias }),
    setGrant: (hostId: string, grant: FleetGrant): Promise<unknown> => call("fleet.host.grant", { hostId, grant }),
    enableReverse: (hostId: string): Promise<unknown> => call("fleet.host.enable_reverse", { hostId }),
    disableReverse: (hostId: string): Promise<unknown> => call("fleet.host.disable_reverse", { hostId }),
  };
}
