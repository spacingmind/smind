import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { RelayHostURL } from "@/components/settings/relay-host-url";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import type { WsClient } from "@/lib/ws-client";

const secret = "cd".repeat(32);
const grpcURL = `relay://relay.spacingmind.com/phone?secret=${secret}&method=grpc`;
const socketURL = `relay://127.0.0.1:7401/phone?secret=${secret}&method=socket`;

afterEach(() => {
  cleanup();
});

describe("relay host choice", () => {
  it("relay_host_choice_uses_the_sentences", async () => {
    const call = vi.fn(async () => ({ grpcUrl: grpcURL, socketUrl: socketURL, method: "grpc" }));
    const client = { call } as unknown as WsClient;
    render(
      <DaemonQueryProvider queryClient={createQueryClient()} client={client} events={null}>
        <RelayHostURL />
      </DaemonQueryProvider>,
    );

    expect(
      screen.getByText(
        "Desktop. Speaks native gRPC directly to the relay. Less overhead, so it is the faster choice for the desktop app.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        "Mobile and web. Uses a WebSocket so browsers and phones can connect, including through a proxy.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByTestId("relay-host-method-grpc")).toBeChecked();
    expect(call).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText("Host id"), { target: { value: "phone" } });
    fireEvent.click(screen.getByTestId("relay-host-create"));
    await vi.waitFor(() => expect(screen.getByTestId("relay-host-url")).toBeInTheDocument());
    expect(screen.getByTestId("relay-host-url")).toHaveValue(grpcURL);
    expect(call).toHaveBeenCalledTimes(1);
    expect(call).toHaveBeenCalledWith("relay.host.url", { id: "phone", method: "grpc" });

    fireEvent.click(screen.getByTestId("relay-host-method-socket"));
    expect(screen.getByTestId("relay-host-url")).toHaveValue(socketURL);
    expect(call).toHaveBeenCalledTimes(1);
    expect(socketURL).toContain("method=socket");
    expect(socketURL).not.toContain(":7402");
    expect(socketURL).not.toContain(":444");
  });
});
