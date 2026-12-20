import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { BrowserSessionIndicator } from "@/components/browser-session-indicator";
import { browserDaemon, browserView } from "@/test/browser-test-client";
import { renderWithDaemon } from "@/test/render-with-daemon";
import type { BrowserSettingsView } from "@/lib/browser-settings-types";
import type { FakeUsageDaemon } from "@/test/usage-test-client";

/** The daemon whose view is mutable: `browser.session.stop` ends the live session. */
function stateful(initial: Partial<BrowserSettingsView> = {}) {
  let view = browserView(initial);
  const handler = (method: string) => {
    if (method === "browser.settings.get") return view;
    if (method === "browser.session.stop") {
      view = { ...view, sessionLive: false, currentURL: "" };
      return {};
    }
    return undefined;
  };
  return { handler, set: (over: Partial<BrowserSettingsView>) => (view = { ...view, ...over }) };
}

function renderIndicator(handler: (method: string, params: unknown) => unknown): FakeUsageDaemon {
  const d = browserDaemon(handler);
  renderWithDaemon(<BrowserSessionIndicator workspaceId={1} />, d);
  return d;
}

/** The RPCs the indicator wrote, never counting the polling `get`. */
const writes = (d: { calls: { method: string; params?: unknown }[] }) =>
  d.calls.filter((c) => c.method.startsWith("browser.") && c.method !== "browser.settings.get");

describe("BrowserSessionIndicator (the task header's browser control)", () => {
  it("renders nothing when no session is live: default off, the control is absent (AC15)", async () => {
    const d = renderIndicator((m) => (m === "browser.settings.get" ? browserView() : undefined));
    // The view lands with sessionLive false.
    await waitFor(() => expect(d.calls.some((c) => c.method === "browser.settings.get")).toBe(true));
    expect(screen.queryByTestId("browser-session-indicator")).toBeNull();
    expect(writes(d)).toEqual([]);
  });

  it("shows the agent-browser text, the origin, and a Stop button that calls browser.session.stop", async () => {
    const d = renderIndicator((m) =>
      m === "browser.settings.get" ? browserView({ sessionLive: true, taskId: 42, runId: "run-12", currentURL: "http://127.0.0.1:3000" }) : undefined,
    );
    await waitFor(() => expect(screen.getByTestId("browser-session-indicator")).toBeInTheDocument());
    expect(screen.getByTestId("browser-session-text")).toHaveTextContent("agent is controlling the browser");
    expect(screen.getByText("Task #42")).toBeInTheDocument();
    expect(screen.getByText("Run run-12")).toBeInTheDocument();
    expect(screen.getByTestId("browser-session-origin")).toHaveTextContent("http://127.0.0.1:3000");
    expect(writes(d)).toEqual([]);
    fireEvent.click(screen.getByTestId("browser-session-stop"));
    await waitFor(() =>
      expect(writes(d)).toEqual([{ method: "browser.session.stop", params: { workspaceId: 1 } }]),
    );
  });

  it("the stop control ends the session: the view is re-read and the control disappears", async () => {
    const s = stateful({ enabled: true, sessionLive: true, currentURL: "http://localhost:4173" });
    const d = renderIndicator(s.handler);
    await waitFor(() => expect(screen.getByTestId("browser-session-stop")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("browser-session-stop"));
    await waitFor(() => expect(screen.queryByTestId("browser-session-indicator")).toBeNull());
    expect(writes(d)).toEqual([{ method: "browser.session.stop", params: { workspaceId: 1 } }]);
  });

  it("the origin is shown only when the daemon answers one; the text never carries a path", async () => {
    renderIndicator((m) => (m === "browser.settings.get" ? browserView({ sessionLive: true }) : undefined));
    await waitFor(() => expect(screen.getByTestId("browser-session-indicator")).toBeInTheDocument());
    expect(screen.queryByTestId("browser-session-origin")).toBeNull();
    expect(screen.getByTestId("browser-session-text")).toHaveTextContent("agent is controlling the browser");
  });

  it("a daemon that refuses the view (a remote daemon, say) shows nothing", async () => {
    const d = renderIndicator(() => {
      throw new Error("browser.settings.get: only available on this machine, not over the relay");
    });
    await waitFor(() => expect(d.calls.filter((c) => c.method === "browser.settings.get").length).toBeGreaterThan(0));
    expect(screen.queryByTestId("browser-session-indicator")).toBeNull();
  });
});
