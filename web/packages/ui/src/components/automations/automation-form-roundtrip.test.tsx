import { act } from "react";
import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { AutomationsPage } from "@/components/automations/automations-page";
import type { AutomationView } from "@/lib/automation-types";
import { renderWithDaemon } from "@/test/render-with-daemon";
import { AutomationDaemon, automation, ciAutomation } from "@/test/automation-fixtures";

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 8; i++) await Promise.resolve();
  });
}

async function click(el: HTMLElement): Promise<void> {
  fireEvent.click(el);
  await flush();
}

async function type(el: HTMLElement, value: string): Promise<void> {
  fireEvent.change(el, { target: { value } });
  await flush();
}

/** What the daemon would read back: the human-authored part of a stored automation. */
function definitionOf(a: AutomationView) {
  return { name: a.name, workspaceId: a.workspaceId, signal: a.signal, template: a.template, rails: a.rails, ...(a.target ? { target: a.target } : {}) };
}

const FULL_RAILS = { maxRunsPerHour: 4, dedupeWindowMinutes: 30, pauseAfterFailures: 5, memoryEnabled: true, memoryMaxBytes: 4096, pollMinutes: 7, archiveWhenDone: false };

// Every field the form does not show, set to a value the form's own defaults would not produce.
const STORED: Record<string, AutomationView> = {
  "a cron automation with every optional field": automation({
    template: { profileId: 3, model: "haiku", mode: "plan", autoAccept: true, titleTemplate: "T", promptTemplate: "P", budgetUsd: 2.5, maxRunMinutes: 30, baseRef: "release/1", worktree: "git" },
    rails: FULL_RAILS,
  }),
  "a workflow_run automation with a base ref": ciAutomation({
    template: { profileId: 3, model: "haiku", mode: "acceptEdits", autoAccept: true, titleTemplate: "T", promptTemplate: "P", budgetUsd: 1, maxRunMinutes: 20, baseRef: "develop" },
    rails: FULL_RAILS,
  }),
  "a smind.event automation": automation({
    id: 3,
    signal: { kind: "smind.event", eventKinds: ["run.failed", "handoff_blocked"] },
    template: { profileId: 3, model: "haiku", mode: "default", titleTemplate: "T", promptTemplate: "P", budgetUsd: 1, maxRunMinutes: 20 },
    rails: FULL_RAILS,
  }),
  "a github.pr follow-up with a target chat": automation({
    id: 4,
    signal: { kind: "github.pr", prEvents: ["check_failed", "review"] },
    template: { profileId: 0, model: "", mode: "", titleTemplate: "T", promptTemplate: "P", budgetUsd: 1, maxRunMinutes: 20 },
    rails: { maxRunsPerHour: 1, dedupeWindowMinutes: 0, pauseAfterFailures: 3, memoryEnabled: false, memoryMaxBytes: 16384 },
    target: { taskId: 5, chatId: 6 },
  }),
  "an agent's schedule without a profile": automation({
    id: 5,
    template: { profileId: 0, provider: "codex-native", model: "", mode: "default", titleTemplate: "T", promptTemplate: "P", budgetUsd: 1, maxRunMinutes: 20 },
    rails: FULL_RAILS,
  }),
  "an agent's heartbeat": automation({
    id: 6,
    template: { profileId: 0, model: "", mode: "default", titleTemplate: "T", promptTemplate: "P", budgetUsd: 1, maxRunMinutes: 20 },
    rails: FULL_RAILS,
    target: { taskId: 5, chatId: 6 },
  }),
};

describe("automation form round trip (#1735)", () => {
  it.each(Object.entries(STORED))("renaming %s sends back every field it did not change", async (_label, stored) => {
    const daemon = new AutomationDaemon();
    daemon.listing = { enabled: true, paused: false, automations: [stored] };
    renderWithDaemon(<AutomationsPage onNavigateBack={() => {}} closeSettings={() => {}} />, daemon);
    await flush();

    await click(screen.getByTestId(`automation-edit-${stored.id}`));
    await type(await screen.findByTestId("automation-name"), "Renamed");
    await click(screen.getByTestId("automation-form-submit"));

    const sent = daemon.calls.filter((c) => c.method === "automation.update").map((c) => c.params);
    expect(sent).toHaveLength(1);
    expect(sent[0]).toEqual({ id: stored.id, ...definitionOf(stored), name: "Renamed" });
  });

  it("shows a signal it cannot edit as it is", async () => {
    const daemon = new AutomationDaemon();
    daemon.listing = { enabled: true, paused: false, automations: [STORED["a smind.event automation"]] };
    renderWithDaemon(<AutomationsPage onNavigateBack={() => {}} closeSettings={() => {}} />, daemon);
    await flush();
    await click(screen.getByTestId("automation-edit-3"));
    expect(await screen.findByTestId("automation-signal-readonly")).toHaveTextContent("smind.event");
    expect(screen.getByTestId("automation-signal-readonly")).toHaveTextContent("run.failed, handoff_blocked");
  });

  it("switching the signal of a schedule starts a fresh workflow_run signal", async () => {
    const stored = STORED["a cron automation with every optional field"];
    const daemon = new AutomationDaemon();
    daemon.listing = { enabled: true, paused: false, automations: [stored] };
    renderWithDaemon(<AutomationsPage onNavigateBack={() => {}} closeSettings={() => {}} />, daemon);
    await flush();
    await click(screen.getByTestId("automation-edit-1"));
    await click(await screen.findByTestId("automation-kind-github.workflow_run"));
    await type(screen.getByTestId("automation-workflow"), "ci");
    await click(screen.getByTestId("automation-form-submit"));
    const sent = daemon.calls.find((c) => c.method === "automation.update")?.params as { signal: unknown; template: unknown; rails: unknown };
    expect(sent.signal).toEqual({ kind: "github.workflow_run", workflow: "ci", branch: "develop", conclusions: ["failure"] });
    expect(sent.template).toMatchObject({ baseRef: "release/1", autoAccept: true });
    expect(sent.rails).toMatchObject({ pollMinutes: 7 });
  });
});
