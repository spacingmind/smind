import { useCallback, useSyncExternalStore } from "react";
import type { ControllerState, RelayController } from "@smind/relay-web";

const UNPAIRED: ControllerState = { kind: "unpaired" };

export function useRelayState(controller: Pick<RelayController, "state" | "onState"> | null): ControllerState {
  const subscribe = useCallback(
    (onChange: () => void) => controller?.onState(onChange) ?? (() => {}),
    [controller],
  );
  const snapshot = useCallback(() => controller?.state ?? UNPAIRED, [controller]);
  return useSyncExternalStore(subscribe, snapshot, snapshot);
}
