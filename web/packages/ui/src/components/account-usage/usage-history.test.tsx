import { act } from "react";
import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { listSettingsSections } from "@/components/settings/settings-registry";
import "@/components/settings/usage-section";
import { RpcError } from "@/lib/ws-client";
import type { UsageSummaryRow } from "@/lib/types";
import { FakeWsClient } from "@/test/fake-ws-client";
import { renderWithClientProp as render } from "@/test/render-with-daemon";

function row(overrides: Partial<UsageSummaryRow> = {}): UsageSummaryRow {
  return {
    scope: "runs",
    key: "claude-native",
    count: 1,
    inputTokens: 1000,
    outputTokens: 200,
    cacheReadTokens: 3000,
    cacheWriteTokens: 0,
    reasoningTokens: 0,
    costUsd: 1.25,
    ...overrides,
  };
}

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 6; i++) await Promise.resolve();
  });
}

function renderHistory(client: FakeWsClient | null) {
  const section = listSettingsSections().find((s) => s.id === "usage");
  if (!section) throw new Error("usage section did not register");
  render(<>{section.render({ client: client as never, events: null })}</>);
  fireEvent.click(screen.getByTestId("usage-tab-history"));
}

function summaryCalls(client: FakeWsClient) {
  return client.calls.filter((c) => c.method === "usage.summary");
}

/** Answers the summary calls from `from` on, one answer per day (or the same answer for each). */
async function answerDays(client: FakeWsClient, from: number, answer: (day: number) => UsageSummaryRow[] | Error) {
  const calls = summaryCalls(client).slice(from, from + 7);
  calls.forEach((call, day) => {
    const value = answer(day);
    if (value instanceof Error) call.reject(value);
    else call.resolve(value);
  });
  await flush();
}

/** account.usage / provider.usage calls that would reach upstream (touch or refresh), not cache reads. */
function upstreamPlanCalls(client: FakeWsClient) {
  return client.calls.filter(
    (c) => (c.method === "account.usage" || c.method === "provider.usage") && ["touch", "refresh"].includes((c.params as { mode?: string } | undefined)?.mode ?? ""),
  );
}

describe("usage history tab", () => {
  it("usage_history_daily_timezone_and_day_edges: one runs-scope read per local day, half-open and contiguous", () => {
    const client = new FakeWsClient();
    renderHistory(client);
    const calls = summaryCalls(client);
    expect(calls).toHaveLength(7);
    const params = calls.map((c) => c.params as { scope: string; groupBy: string; since: string; until: string });
    for (let i = 0; i < params.length; i++) {
      expect(params[i].scope).toBe("runs");
      expect(params[i].groupBy).toBe("provider");
      const since = new Date(params[i].since);
      expect(since.getHours()).toBe(0);
      expect(since.getMinutes()).toBe(0);
      if (i > 0) expect(params[i].since).toBe(params[i - 1].until);
    }
    const now = Date.now();
    expect(new Date(params[6].since).getTime()).toBeLessThanOrEqual(now);
    expect(new Date(params[6].until).getTime()).toBeGreaterThan(now);
    expect(screen.getByTestId("usage-history-scope")).toHaveTextContent("midnight to midnight");
    // The final structure is reserved while the first answer is pending.
    expect(screen.getByTestId("usage-history-daily-loading")).toBeTruthy();
    expect(screen.getByTestId("usage-history-recent")).toBeTruthy();
  });

  it("usage_history_provider_range_and_scope_consistency: switching provider re-slices the same answers without a new read", async () => {
    const client = new FakeWsClient();
    renderHistory(client);
    await answerDays(client, 0, () => [row(), row({ key: "codex-native", inputTokens: 5, cacheReadTokens: 0, outputTokens: 1 })]);

    const scopeBefore = screen.getByTestId("usage-history-scope").textContent ?? "";
    fireEvent.click(screen.getByTestId("settings-usage-history-provider-codex-native"));
    await flush();
    expect(summaryCalls(client)).toHaveLength(7);
    const scopeAfter = screen.getByTestId("usage-history-scope").textContent ?? "";
    // Same window and source in both panes; only the provider name changes.
    expect(scopeAfter.replace(/^Showing .*?, last/, "")).toBe(scopeBefore.replace(/^Showing .*?, last/, ""));
    expect(screen.getByTestId("usage-history-plan-section")).toBeTruthy();
    expect(screen.queryByTestId("settings-usage-history-provider-all")).toBeTruthy();
  });

  it("usage_history_unknown_cache_share_and_partial_tokens: failed days are unavailable and unreported counts are not 0", async () => {
    const client = new FakeWsClient();
    renderHistory(client);
    await answerDays(client, 0, (day) => (day === 0 ? new Error("boom") : day === 1 ? [] : [row({ unreported: ["cacheReadTokens"] }), row({ key: "codex-native" })]));

    const statuses = screen.getAllByTestId("usage-history-day-status").map((el) => el.textContent);
    expect(statuses[0]).toMatch(/Unavailable/);
    expect(statuses[1]).toMatch(/No recorded usage/);
    expect(statuses[2]).toMatch(/Partial/);
    expect(screen.getByTestId("usage-history-daily-partial-failure")).toBeTruthy();
    expect(screen.getByTestId("usage-history-daily-partial-note")).toBeTruthy();
  });

  it("usage_history_refresh_preserves_last_good_view: a refresh keeps the chart and a failed one says so", async () => {
    const client = new FakeWsClient();
    renderHistory(client);
    await answerDays(client, 0, () => [row()]);
    expect(screen.getByTestId("usage-history-chart")).toBeTruthy();

    fireEvent.click(screen.getByTestId("usage-history-refresh"));
    await flush();
    expect(summaryCalls(client)).toHaveLength(14);
    expect(screen.getByTestId("usage-history-chart")).toBeTruthy();
    expect(within(screen.getByTestId("usage-history-daily")).getByText("Refreshing…")).toBeTruthy();

    await answerDays(client, 7, () => new Error("socket closed"));
    expect(screen.getByTestId("usage-history-chart")).toBeTruthy();
    expect(screen.getByTestId("usage-history-daily-stale")).toHaveTextContent("socket closed");
  });

  it("usage_history_late_response_provider_isolation: an earlier load answering late never replaces a newer one", async () => {
    const client = new FakeWsClient();
    renderHistory(client);
    fireEvent.click(screen.getByTestId("usage-history-refresh"));
    await flush();
    expect(summaryCalls(client)).toHaveLength(14);

    await answerDays(client, 7, () => [row({ key: "codex-native" })]);
    await answerDays(client, 0, () => [row({ key: "late-provider" })]);
    expect(screen.queryByTestId("settings-usage-history-provider-late-provider")).toBeNull();
    expect(screen.getByTestId("settings-usage-history-provider-codex-native")).toBeTruthy();
  });

  it("usage_history_no_extra_plan_calls_or_duplicate_pace: the history tab and its provider panes add no upstream usage call", async () => {
    const client = new FakeWsClient();
    const section = listSettingsSections().find((s) => s.id === "usage");
    if (!section) throw new Error("usage section did not register");
    render(<>{section.render({ client: client as never, events: null })}</>);
    await flush();
    const before = upstreamPlanCalls(client).length;

    fireEvent.click(screen.getByTestId("usage-tab-history"));
    await answerDays(client, 0, () => [row()]);
    fireEvent.click(screen.getByTestId("settings-usage-history-provider-claude-native"));
    await flush();
    expect(upstreamPlanCalls(client)).toHaveLength(before);
    expect(screen.queryByText(/Estimate:/)).toBeNull();
  });

  it("usage_history_estimated_cost_only_in_overview: the history tab shows no cost", async () => {
    const client = new FakeWsClient();
    renderHistory(client);
    await answerDays(client, 0, () => [row({ costUsd: 12.5 })]);
    const tab = screen.getByTestId("settings-usage-history");
    expect(tab.textContent).not.toMatch(/\$\d/);
    expect(within(tab).queryByTestId("usage-cost-estimate")).toBeNull();
  });

  it("distinguishes an unsupported host and a disconnected one", async () => {
    const client = new FakeWsClient();
    renderHistory(client);
    await answerDays(client, 0, () => new RpcError("unknown method: usage.summary"));
    expect(screen.getByTestId("usage-history-unsupported")).toBeTruthy();
  });

  it("a provider pane shows a failed plan usage read with its retry, not as no plan usage", async () => {
    const client = new FakeWsClient();
    renderHistory(client);
    await answerDays(client, 0, () => [row()]);
    fireEvent.click(screen.getByTestId("settings-usage-history-provider-claude-native"));
    await flush();
    const cached = client.calls.find((c) => c.method === "account.usage" && (c.params as { mode?: string } | undefined)?.mode === "cached");
    if (!cached) throw new Error("no cached account.usage read");
    cached.reject(new Error("daemon busy"));
    await flush();
    expect(screen.getByTestId("usage-history-plan-error")).toHaveTextContent("daemon busy");
    expect(screen.queryByTestId("usage-history-no-plan")).toBeNull();
  });

  it("shows the disconnected state with no client", () => {
    renderHistory(null);
    expect(screen.getByTestId("usage-history-disconnected")).toBeTruthy();
  });

  it("usage_history_retention_cap_not_complete_history: recent sessions say they are a capped in-memory sample", async () => {
    const client = new FakeWsClient();
    renderHistory(client);
    await answerDays(client, 0, () => []);
    // The shared run.list entry answers empty in tests: the empty state names the in-memory cap.
    expect(screen.getByTestId("usage-history-sessions-empty")).toHaveTextContent("200 finished runs");
    expect(screen.getByTestId("usage-history-daily-empty")).toBeTruthy();
  });
});
