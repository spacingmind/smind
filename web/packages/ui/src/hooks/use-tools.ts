import { useQuery } from "@tanstack/react-query";
import { useCallback } from "react";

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
    // `smind tools enable` only edits config.yaml, so no event says a set changed: re-read when the person comes back.
    refetchOnWindowFocus: "always",
    queryFn: () => {
      if (!client) throw new Error("no daemon connection");
      return client.call<ToolsListResult>("tools.list", {});
    },
  });
}

/**
 * Whether a tool set's entries are shown. False while the first answer is loading; true when the daemon cannot say
 * (no `tools.list`, or the read failed), so nothing disappears by mistake.
 */
export function useToolSetCheck(): (id: string) => boolean {
  const { data, errorUpdateCount } = useToolsList();
  return useCallback(
    (id: string) => (data !== undefined ? (data?.sets?.find((s) => s.id === id)?.enabled ?? true) : errorUpdateCount > 0),
    [data, errorUpdateCount],
  );
}

export function useToolSetOn(id: string): boolean {
  return useToolSetCheck()(id);
}
