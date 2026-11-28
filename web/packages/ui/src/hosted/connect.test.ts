import { RelayStateError, type RelayController } from "@smind/relay-web";
import { afterEach, expect, it, vi } from "vitest";

import { setRelayControllerForTests } from "@/lib/relay-web/controller";
import { WsClient } from "@/lib/ws-client";
import { FakeSocket } from "@/test/fake-socket";
import { connectHosted } from "./connect";

afterEach(() => setRelayControllerForTests(null));

it("connect_hosted_returns_a_wsclient_over_the_controller_socket", async () => {
  const socket = new FakeSocket();
  const controller = { socket: vi.fn().mockResolvedValue(socket) };
  setRelayControllerForTests(controller as unknown as RelayController);

  const client = await connectHosted();
  expect(client).toBeInstanceOf(WsClient);
  expect(controller.socket).toHaveBeenCalledExactlyOnceWith();
  const result = client.call("workspace.list");
  expect(socket.sent).toEqual([{ id: "1", method: "workspace.list", params: null }]);
  socket.emit({ id: "1", result: [] });
  await expect(result).resolves.toEqual([]);
  const onClose = vi.fn();
  client.onClose(onClose);
  socket.emitClose();
  expect(onClose).toHaveBeenCalledOnce();
});

it("connect_hosted_rejects_with_the_state_when_a_person_is_needed", async () => {
  const error = new RelayStateError({ kind: "password", reason: "required" });
  const controller = { socket: vi.fn().mockRejectedValue(error) };
  setRelayControllerForTests(controller as unknown as RelayController);

  await expect(connectHosted()).rejects.toBe(error);
  expect(error.state).toEqual({ kind: "password", reason: "required" });
});
