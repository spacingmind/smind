import { getRelayController } from "@/lib/relay-web/controller";
import { WsClient } from "@/lib/ws-client";

export async function connectHosted(): Promise<WsClient> {
  const controller = await getRelayController();
  const socket = await controller.socket();
  return new WsClient(socket);
}
