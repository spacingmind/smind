import { fireEvent, render, screen } from "@testing-library/react";
import type { ControllerState } from "@smind/relay-web";
import { expect, it, vi } from "vitest";

import { RelayStatusCard } from "./relay-status-card";

function callbacks() {
  return { onSubmitPassword: vi.fn(), onUnpair: vi.fn(), onRepair: vi.fn(), onRetry: vi.fn() };
}

it.each<[ControllerState, string | null]>([
  [{ kind: "unpaired" }, null],
  [{ kind: "needs-repair" }, "Pairing key missing"],
  [{ kind: "connecting" }, "Connecting to your sMind…"],
  [{ kind: "connected" }, null],
  [{ kind: "reconnecting", attempt: 3 }, "Connection lost. Reconnecting… (attempt 3)"],
  [{ kind: "pending", deviceId: "device-1", label: "Web · Firefox on Linux" }, "Waiting for approval"],
  [{ kind: "revoked" }, "This browser was removed"],
  [{ kind: "password", reason: "required" }, "This daemon requires a password"],
  [{ kind: "failed", message: "The relay is unreachable" }, "Can't connect"],
])("status_card_renders_every_state", (state, text) => {
  const { container } = render(<RelayStatusCard state={state} {...callbacks()} />);
  if (text === null) {
    expect(container).toBeEmptyDOMElement();
  } else {
    expect(screen.getByTestId("relay-status").tagName).toBe("MAIN");
    expect(screen.getByText(text)).toBeInTheDocument();
    if (state.kind === "connecting" || state.kind === "reconnecting") {
      expect(screen.getByRole("status")).toHaveTextContent(text);
    }
  }
});

it("status_card_pending_shows_the_approve_command", () => {
  render(<RelayStatusCard state={{ kind: "pending", deviceId: "browser-42", label: "Web · Safari on iOS" }} {...callbacks()} />);
  expect(screen.getByText("Approve this browser on your machine:")).toBeInTheDocument();
  expect(screen.getByTestId("relay-pending-command").textContent).toBe("smind relay devices approve browser-42");
  expect(screen.getByText("Device: Web · Safari on iOS")).toBeInTheDocument();
  expect(screen.queryByRole("button")).not.toBeInTheDocument();
});

it("status_card_password_submits_and_clears_the_field", () => {
  const handlers = callbacks();
  const { rerender } = render(<RelayStatusCard state={{ kind: "password", reason: "required" }} {...handlers} />);
  const input = screen.getByLabelText("Password") as HTMLInputElement;
  expect(input).toHaveAttribute("type", "password");
  expect(input).toHaveAttribute("autocomplete", "current-password");
  fireEvent.submit(input.form!);
  expect(handlers.onSubmitPassword).not.toHaveBeenCalled();
  fireEvent.change(input, { target: { value: "secret password" } });
  fireEvent.submit(input.form!);
  expect(handlers.onSubmitPassword).toHaveBeenCalledExactlyOnceWith("secret password");
  expect(input.value).toBe("");
  rerender(<RelayStatusCard state={{ kind: "password", reason: "incorrect" }} {...handlers} />);
  expect(screen.getByRole("alert")).toHaveTextContent("Wrong password");
  expect(input).toHaveAttribute("aria-invalid", "true");
  expect(screen.queryByText("This daemon requires a password")).not.toBeInTheDocument();
});

it("status_card_revoked_and_needs_repair_offer_repair", () => {
  const handlers = callbacks();
  const { rerender } = render(<RelayStatusCard state={{ kind: "revoked" }} {...handlers} />);
  expect(screen.getByText("Pair again to reconnect.")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Pair again" }));
  expect(handlers.onRepair).toHaveBeenCalledTimes(1);
  rerender(<RelayStatusCard state={{ kind: "needs-repair" }} {...handlers} />);
  expect(screen.getByText("This browser's pairing key is gone.")).toBeInTheDocument();
  expect(screen.queryByText("This browser was removed")).not.toBeInTheDocument();
  fireEvent.click(screen.getByTestId("relay-repair"));
  expect(handlers.onRepair).toHaveBeenCalledTimes(2);
  expect(handlers.onUnpair).not.toHaveBeenCalled();
});

it("status_card_failed_offers_retry_and_unpair", () => {
  const handlers = callbacks();
  const { rerender } = render(<RelayStatusCard state={{ kind: "failed", message: "Connection failed" }} {...handlers} />);
  expect(screen.getByRole("alert").textContent).toBe("Connection failed");
  expect(screen.queryByText("Update sMind on your machine or reload this page.")).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Try again" }));
  fireEvent.click(screen.getByRole("button", { name: "Remove pairing" }));
  expect(handlers.onRetry).toHaveBeenCalledTimes(1);
  expect(handlers.onUnpair).toHaveBeenCalledTimes(1);
  rerender(<RelayStatusCard state={{ kind: "failed", message: "Incompatible version", versionMismatch: true }} {...handlers} />);
  expect(screen.getByRole("alert").textContent).toBe("Incompatible version");
  expect(screen.getByText("Update sMind on your machine or reload this page.")).toBeInTheDocument();
});

it("status_card_compact_mode_omits_full_viewport_surface", () => {
  render(<RelayStatusCard state={{ kind: "reconnecting", attempt: 2 }} compact {...callbacks()} />);
  const el = screen.getByTestId("relay-status");
  expect(el.tagName).toBe("DIV");
  expect(el.className).not.toContain("min-h-svh");
  expect(el.className).not.toContain("bg-background");
  expect(screen.getByRole("status")).toHaveTextContent("Connection lost. Reconnecting… (attempt 2)");
});
