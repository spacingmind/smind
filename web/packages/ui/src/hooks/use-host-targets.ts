import { useQuery } from "@tanstack/react-query";

import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import { readStored, STORAGE_KEYS, writeStored } from "@/lib/storage";

/**
 * One connected host as a new task's "Runs on" picker shows it (`remote.targets`, issue 1142). `create` is the host's
 * own grant read over a live link: a host that would refuse the create is listed with `reason` and never offered.
 */
export interface HostTarget {
  alias: string;
  hostId: string;
  create: boolean;
  code?: string;
  reason?: string;
  /** Folders "Add project" may make a new project under on this host (its grant's project op, issue 1142). */
  projectRoots?: string[];
}

const NO_TARGETS: HostTarget[] = [];

/**
 * The connected hosts a new task may run on, read each time a new-task form opens. A daemon with connected hosts off
 * (no `remote.targets`), a relay session (refused) or any failure reads as none: the picker then stays hidden and the
 * task runs on this host, as before.
 */
export function useHostTargets(enabled: boolean): HostTarget[] {
  const { client } = useDaemonConnection();
  const query = useQuery({
    queryKey: queryKeys.remoteTargets(),
    enabled: enabled && client !== null,
    staleTime: 0,
    retry: false,
    queryFn: async (): Promise<HostTarget[]> => {
      if (!client) throw new Error("no daemon connection");
      try {
        const res = await client.call<{ hosts?: HostTarget[] }>("remote.targets", {});
        return res?.hosts ?? [];
      } catch {
        return [];
      }
    },
  });
  return query.data ?? NO_TARGETS;
}

/** This client's remembered default for new sub-tasks: a connected host's id, or "" for this host. */
export function readNewTaskHost(): string {
  return readStored(STORAGE_KEYS.newTaskHost, "", (v): v is string => typeof v === "string");
}

/** Remembers the person's pick; "" (this host) clears the key. */
export function writeNewTaskHost(hostId: string): void {
  writeStored(STORAGE_KEYS.newTaskHost, hostId === "" ? undefined : hostId);
}

/** The pick a new sub-task form opens with: the remembered host while it still takes creates, else this host. */
export function initialNewTaskHost(targets: HostTarget[], remembered: string): string {
  return targets.some((t) => t.hostId === remembered && t.create) ? remembered : "";
}
