import { useQuery } from "@tanstack/react-query";

import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import { RpcError } from "@/lib/ws-client";

/** One optional tool set returned by `tools.list`. */
export interface ToolSet {
  id: string;
  title: string;
  summary: string;
  key: string;
  enabled: boolean;
  restart: boolean;
  tools: string[];
  /** The set lifts a protection: turning it on asks first, with `confirm`. An older daemon sends neither. */
  loosens?: boolean;
  confirm?: string;
}

export interface ToolsListResult {
  sets: ToolSet[];
}

/** True when the daemon does not recognise the RPC method (too old to implement `tools.list`). */
export function isUnknownMethodError(err: unknown): boolean {
  if (err instanceof RpcError && err.code === "method_not_found") return true;
  const message = err instanceof Error ? err.message : String(err);
  return /unknown method|method not found|not implemented/i.test(message);
}

/** Reads the daemon's optional tool sets (`tools.list`). */
export function useToolsList() {
  const { client } = useDaemonConnection();
  return useQuery({
    queryKey: queryKeys.toolsList(),
    enabled: client !== null,
    retry: false,
    queryFn: () => {
      if (!client) throw new Error("no daemon connection");
      return client.call<ToolsListResult>("tools.list", {});
    },
  });
}
