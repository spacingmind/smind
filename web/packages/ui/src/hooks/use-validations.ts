import { useQuery } from "@tanstack/react-query";

import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import type { ValidationView } from "@/lib/validation-types";

export function useValidations(taskId: number | null | undefined) {
  const { client } = useDaemonConnection();
  return useQuery<ValidationView[]>({
    queryKey: queryKeys.validationList(taskId ?? -1),
    enabled: client !== null && typeof taskId === "number" && taskId > 0,
    queryFn: async () => {
      if (!client || !taskId) throw new Error("no daemon connection");
      const res = await client.call<ValidationView[]>("validation.list", { taskId });
      return Array.isArray(res) ? res : [];
    },
    staleTime: 30_000,
  });
}
