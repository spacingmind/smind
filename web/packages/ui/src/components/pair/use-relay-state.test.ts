import { act, renderHook } from "@testing-library/react";
import type { ControllerState, RelayController } from "@smind/relay-web";
import { expect, it } from "vitest";

import { useRelayState } from "./use-relay-state";

it("use_relay_state_follows_the_controller", () => {
  const listeners = new Set<(state: ControllerState) => void>();
  const controller: Pick<RelayController, "state" | "onState"> = {
    state: { kind: "unpaired" },
    onState: (listener) => {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
  };
  function emit(state: ControllerState) {
    Object.assign(controller, { state });
    for (const listener of listeners) listener(state);
  }

  const { result, rerender, unmount } = renderHook(
    ({ source }: { source: Pick<RelayController, "state" | "onState"> | null }) => useRelayState(source),
    { initialProps: { source: null as Pick<RelayController, "state" | "onState"> | null } },
  );
  const unpaired = result.current;
  rerender({ source: null });
  expect(result.current).toBe(unpaired);
  rerender({ source: controller });
  expect(result.current).toBe(controller.state);
  expect(listeners.size).toBe(1);
  for (const state of [
    { kind: "connecting" },
    { kind: "pending", deviceId: "device-1", label: "Web" },
    { kind: "connected" },
    { kind: "reconnecting", attempt: 2 },
  ] satisfies ControllerState[]) {
    act(() => emit(state));
    expect(result.current).toBe(state);
  }
  rerender({ source: null });
  expect(result.current).toBe(unpaired);
  expect(listeners.size).toBe(0);
  rerender({ source: controller });
  expect(result.current).toBe(controller.state);
  unmount();
  expect(listeners.size).toBe(0);
});
