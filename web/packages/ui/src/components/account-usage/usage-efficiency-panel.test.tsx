import { act } from "react";
import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { UsageEfficiencyPanel } from "@/components/account-usage/usage-efficiency-panel";
import { listSettingsSections } from "@/components/settings/settings-registry";
import "@/components/settings/usage-section";
import { RunEfficiencyPopover } from "@/components/timeline/run-efficiency-popover";
import type { EfficiencyAggregate, RunEfficiency, RunsEfficiencyReport } from "@/lib/types";
import { FakeWsClient } from "@/test/fake-ws-client";
import { renderWithClientProp as render } from "@/test/render-with-daemon";

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

function sampleAggregate(overrides: Partial<EfficiencyAggregate> = {}): EfficiencyAggregate {
  return {
    groupBy: "profile",
    key: "1",
    label: "Builder",
    provider: "claude-native",
    runs: 4,
    runsWithUsage: 4,
    runsWithEvents: 4,
    avgTurns: 3.5,
    ttftMedianMs: 650,
    ttftP90Ms: 1400,
    ttftEstimated: true,
    avgToolCallsPerTurn: 1.75,
    totalToolCalls: 24,
    sameFileEditSplits: 2,
    readOnlyShellSearches: 5,
    readBytes: 24576,
    cacheHitRatio: 0.842,
    longGaps: 1,
    gapCacheMisses: 1,
    ...overrides,
  };
}

function sampleRun(overrides: Partial<RunEfficiency> = {}): RunEfficiency {
  return {
    runId: "run-1",
    taskId: 10,
    provider: "claude-native",
    model: "claude-sonnet-4-5",
    profileId: 1,
    profileName: "Builder",
    status: "done",
    startedAt: "2026-12-10T10:00:00Z",
    finishedAt: "2026-12-10T10:00:30Z",
    durationMs: 30000,
    usageReported: true,
    perTurnUsageReported: true,
    turns: 4,
    ttftMedianMs: 650,
    ttftP90Ms: 1400,
    ttftEstimated: true,
    toolCalls: 7,
    toolCallsPerTurn: 1.75,
    sameFileEditSplits: 1,
    readOnlyShellSearches: 2,
    readBytes: 8192,
    cacheHitRatio: 0.842,
    longGaps: 1,
    maxGapMs: 90000,
    gapCacheMisses: 1,
    ...overrides,
  };
}

describe("usage-efficiency-panel", () => {
  it("loads per-profile aggregates by default, switches to provider, and exports JSON", async () => {
    const client = new FakeWsClient();
    const onExport = vi.fn();
    render(<UsageEfficiencyPanel client={client as never} onExportJson={onExport} />);

    const firstParams = client.nth("runs.efficiency").params as Record<string, unknown>;
    expect(firstParams.groupBy).toBe("profile");
    expect(typeof firstParams.since).toBe("string");

    const report: RunsEfficiencyReport = {
      groupBy: "profile",
      aggregates: [sampleAggregate()],
      runs: [sampleRun()],
    };
    client.nth("runs.efficiency").resolve(report);
    await flush();

    const row = screen.getByTestId("efficiency-row-1");
    expect(within(row).getByText("Builder")).toBeTruthy();
    expect(within(row).getByText("650ms / 1.4s (est.)")).toBeTruthy();
    expect(within(row).getByText("84.2%")).toBeTruthy();
    expect(within(row).getByText("24.0 KiB")).toBeTruthy();
    expect(within(row).getByTestId("efficiency-gap-misses-1").textContent).toBe("1");

    // Export JSON produces valid parseable JSON with aggregates and runs.
    fireEvent.click(screen.getByTestId("efficiency-export-json"));
    expect(onExport).toHaveBeenCalledTimes(1);
    const [jsonText, filename] = onExport.mock.calls[0]!;
    expect(filename).toBe("smind-efficiency-profile-7d.json");
    const parsed = JSON.parse(jsonText) as RunsEfficiencyReport;
    expect(parsed.aggregates).toHaveLength(1);
    expect(parsed.runs[0]?.runId).toBe("run-1");

    // Switch grouping to Provider.
    fireEvent.click(screen.getByTestId("settings-efficiency-group-by-provider"));
    await flush();
    const secondParams = client.nth("runs.efficiency", 1).params as Record<string, unknown>;
    expect(secondParams.groupBy).toBe("provider");
  });

  it("renders Unknown (never 0 or 0%) when usage or per-turn gap metrics are absent", async () => {
    const client = new FakeWsClient();
    render(<UsageEfficiencyPanel client={client as never} />);

    const noUsageAgg = sampleAggregate({
      key: "acp-custom",
      label: "acp-custom",
      runs: 2,
      runsWithUsage: 0,
      ttftMedianMs: 420,
      ttftP90Ms: 900,
      ttftEstimated: false,
      cacheHitRatio: null,
      gapCacheMisses: null,
    });
    const noUsageRun = sampleRun({
      usageReported: false,
      perTurnUsageReported: false,
      ttftMedianMs: 420,
      ttftP90Ms: 900,
      ttftEstimated: false,
      cacheHitRatio: null,
      gapCacheMisses: null,
    });
    client.nth("runs.efficiency").resolve({
      groupBy: "profile",
      aggregates: [noUsageAgg],
      runs: [noUsageRun],
    });
    await flush();

    expect(screen.getByTestId("efficiency-ttft-acp-custom").textContent).toBe("420ms / 900ms");
    expect(screen.getByTestId("efficiency-cache-acp-custom").textContent).toBe("Unknown");
    expect(screen.getByTestId("efficiency-gap-misses-acp-custom").textContent).toBe("Unknown");
    expect(screen.getByTestId("efficiency-card-acp-custom").textContent).toContain("Unknown");
  });

  it("renders empty, unsupported, and error states cleanly", async () => {
    const client = new FakeWsClient();
    render(<UsageEfficiencyPanel client={client as never} />);
    client.nth("runs.efficiency").resolve({ groupBy: "profile", aggregates: [], runs: [] });
    await flush();
    expect(screen.getByTestId("efficiency-empty")).toBeTruthy();

    fireEvent.click(screen.getByTestId("efficiency-refresh"));
    await flush();
    client.nth("runs.efficiency", 1).reject(new Error("unknown method: runs.efficiency"));
    await flush();
    expect(screen.getByTestId("efficiency-error").textContent).toContain("does not report run efficiency");
  });

  it("wires the Efficiency tab inside Settings -> Usage", async () => {
    const client = new FakeWsClient();
    const section = listSettingsSections().find((s) => s.id === "usage");
    if (!section) throw new Error("usage section not registered");
    render(<>{section.render({ client: client as never, events: null })}</>);

    fireEvent.click(screen.getByTestId("usage-tab-efficiency"));
    await flush();
    expect(screen.getByTestId("usage-efficiency-panel")).toBeTruthy();
  });

  it("loads single-run efficiency lazily inside RunEfficiencyPopover", async () => {
    const load = vi.fn().mockResolvedValue(sampleRun({ cacheHitRatio: null, gapCacheMisses: null }));
    render(<RunEfficiencyPopover runId="run-99" onLoadEfficiency={load} />);

    expect(load).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("run-efficiency-trigger"));
    await flush();
    expect(load).toHaveBeenCalledWith("run-99");
    const popover = screen.getByTestId("run-efficiency-popover");
    expect(popover.textContent).toContain("650ms / 1.4s (est.)");
    expect(popover.textContent).toContain("8.0 KiB");
    expect(popover.textContent).toContain("Unknown");
  });
});
