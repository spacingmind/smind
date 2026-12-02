import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { RelayConnectField } from "@/components/settings/relay-connect-field";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import type { WsClient } from "@/lib/ws-client";

const secret = "ab".repeat(32);

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function renderField(call: unknown) {
  const client = { call } as unknown as WsClient;
  render(
    <DaemonQueryProvider queryClient={createQueryClient()} client={client} events={null}>
      <RelayConnectField />
    </DaemonQueryProvider>,
  );
  return client;
}

describe("relay connect paste", () => {
  it("relay_connect_preview_does_not_render_the_secret", async () => {
    const fetchSpy = vi.spyOn(globalThis, "fetch");
    const call = vi.fn(async () => ({ trust: "certificate verified by system roots; no fingerprint to pin" }));
    renderField(call);
    const input = screen.getByLabelText("Relay link");
    fireEvent.change(input, {
      target: { value: `relay://127.0.0.1:7401/homelab?secret=${secret}&method=socket` },
    });
    fireEvent.click(screen.getByTestId("relay-connect-review"));
    const preview = screen.getByTestId("relay-connect-preview");
    expect(preview).toHaveTextContent("127.0.0.1:7401");
    expect(preview).toHaveTextContent("homelab");
    expect(screen.getByTestId("relay-connect-method")).toHaveTextContent("WebSocket");
    expect(preview.innerHTML).not.toContain(secret);
    expect((input as HTMLInputElement).value).toBe("");
    expect(fetchSpy).not.toHaveBeenCalled();

    fireEvent.click(screen.getByTestId("relay-connect-confirm"));
    await vi.waitFor(() => expect(call).toHaveBeenCalledTimes(1));
    expect(call).toHaveBeenCalledWith("relay.client.connect", {
      url: `relay://127.0.0.1:7401/homelab?secret=${secret}&method=socket`,
    });
    expect(preview.innerHTML).not.toContain(secret);
  });

  it("shows native gRPC when method is absent and hides the secret", () => {
    renderField(vi.fn());
    fireEvent.change(screen.getByLabelText("Relay link"), {
      target: { value: `relay://relay.spacingmind.com/phone?secret=${secret}` },
    });
    fireEvent.click(screen.getByTestId("relay-connect-review"));
    expect(screen.getByTestId("relay-connect-method")).toHaveTextContent("native gRPC");
    expect(screen.getByTestId("relay-connect-preview")).toHaveTextContent("relay.spacingmind.com:443");
    expect(screen.getByTestId("relay-connect-preview").innerHTML).not.toContain(secret);
    expect(screen.getByTestId("relay-connect-preview")).toHaveTextContent("Not in the link");
  });
});
