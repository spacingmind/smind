import { act } from "react";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { InboxScreen } from "@/components/inbox/inbox-screen";
import { PrFollowUpEntry } from "@/components/pr-watch/pr-follow-up";
import { PrWatchToggle } from "@/components/pr-watch/pr-watch-toggle";
import type { AutomationView } from "@/lib/automation-types";
import { RpcError } from "@/lib/ws-client";
import { InboxDaemon } from "@/test/inbox-fixtures";
import { prInboxItem, prWatch, PrWatchDaemon } from "@/test/pr-watch-fixtures";
import { renderWithDaemon } from "@/test/render-with-daemon";

const relay = vi.hoisted(() => ({ on: false }));
vi.mock("@/hooks/use-via-relay", () => ({ useViaRelay: () => ({ viaRelay: relay.on, ready: true }) }));

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 12; i++) await Promise.resolve();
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

function followUp(over: Partial<AutomationView> = {}): AutomationView {
  return {
    id: 9,
    name: "PR #42 follow-up",
    workspaceId: 1,
    signal: { kind: "github.pr" },
    template: { promptTemplate: "Fix it", titleTemplate: "PR #42 follow-up", budgetUsd: 3, maxRunMinutes: 45 },
    rails: { maxRunsPerHour: 1, dedupeWindowMinutes: 1440, pauseAfterFailures: 3 },
    target: { taskId: 5, chatId: 11 },
    enabled: true,
    status: "active",
    pausedReason: "",
    pausedAt: null,
    consecutiveFailures: 0,
    budgetBlocked: false,
    lastFiredAt: null,
    nextRunAt: null,
    memoryEnabled: false,
    createdAt: "2026-12-08T00:00:00Z",
    updatedAt: "2026-12-08T00:00:00Z",
    ...over,
  } as unknown as AutomationView;
}

describe("PrWatch", () => {
  it("PrWatch_Toggle: off, watching with cadence, pending, cap error, completed and ended", async () => {
    const d = new PrWatchDaemon();
    renderWithDaemon(<PrWatchToggle taskId={5} variant="panel" />, d);
    await flush();
    const sw = screen.getByRole("switch", { name: "Watch this PR" });
    expect(sw).not.toBeChecked();
    expect(screen.getByTestId("pr-watch-state")).toHaveTextContent("Get told when checks fail");

    // Turning it on: the call is made once and the row reads the cadence and the next poll.
    await click(sw);
    expect(d.callsOf("pr.watch")).toEqual([{ method: "pr.watch", params: { taskId: 5 } }]);
    expect(screen.getByRole("switch", { name: "Watch this PR" })).toBeChecked();
    expect(screen.getByTestId("pr-watch-state")).toHaveTextContent(/Watching · every 5 min · next check in \d+ min/);

    // Turning it off.
    await click(screen.getByRole("switch", { name: "Watch this PR" }));
    expect(d.callsOf("pr.unwatch")).toHaveLength(1);
    expect(screen.getByTestId("pr-watch-panel")).toHaveAttribute("data-phase", "ended");
    expect(screen.getByTestId("pr-watch-state")).toHaveTextContent("Stopped watching.");

    // The 20-watch cap is a message, never a silent no-op, and the switch stays off.
    d.watchError = new RpcError("pr.watch: 20 PR watches are already active; unwatch one first", "conflict");
    await click(screen.getByRole("switch", { name: "Watch this PR" }));
    expect(screen.getByTestId("pr-watch-error")).toHaveTextContent(/limit is 20/);
    expect(screen.getByRole("switch", { name: "Watch this PR" })).not.toBeChecked();

    // A finished watch says why; a `watch.pr` event re-reads it.
    d.watchError = null;
    d.watches.set(5, prWatch({ status: "completed" }));
    await act(async () => d.emit("watch.pr", { watchId: 1, taskId: 5, prNumber: 42, events: [{ id: "e1", event: "merged", headSha: "abc" }] }));
    await flush();
    expect(screen.getByTestId("pr-watch-state")).toHaveTextContent("Finished: the pull request merged or closed.");
  });

  it("PrWatch_Toggle: the switch rests while a call is in flight", async () => {
    const d = new PrWatchDaemon();
    renderWithDaemon(<PrWatchToggle taskId={5} variant="card" />, d);
    await flush();
    let release: () => void = () => {};
    const gate = new Promise<void>((r) => (release = r));
    const holder = d.client as unknown as { call: (m: string, p?: unknown) => Promise<unknown> };
    const inner = holder.call;
    holder.call = async (m, p) => {
      if (m === "pr.watch") await gate;
      return inner.call(d.client, m, p);
    };
    fireEvent.click(screen.getByRole("switch", { name: "Watch this PR" }));
    await flush();
    expect(screen.getByRole("switch", { name: "Watch this PR" })).toBeDisabled();
    expect(screen.getByTestId("pr-watch-spinner")).toBeInTheDocument();
    release();
    await flush();
    expect(screen.getByRole("switch", { name: "Watch this PR" })).not.toBeDisabled();
    expect(screen.getByRole("switch", { name: "Watch this PR" })).toBeChecked();
  });

  it("PrWatch_InboxGroup: a Pull requests group with a check-failed and a merged row; Resolve works", async () => {
    const d = new InboxDaemon();
    d.items = [
      prInboxItem(),
      prInboxItem({
        key: "pr:1:ev-2",
        summary: "#42 merged",
        attention: "normal",
        createdAt: new Date(Date.now() - 60_000).toISOString(),
      }),
    ];
    renderWithDaemon(<InboxScreen onNavigateBack={() => {}} onOpenTask={() => {}} />, d);
    await flush();
    const group = screen.getByTestId("inbox-group-pr");
    expect(within(group).getByRole("heading", { name: "Pull requests" })).toBeVisible();
    const failed = within(group).getByTestId("inbox-row-pr:1:ev-1");
    expect(failed).toHaveTextContent("Checks failed on #42");
    expect(within(failed).getByTestId("inbox-kind-pr:1:ev-1")).toHaveTextContent("PR #42");
    expect(within(group).getByTestId("inbox-row-pr:1:ev-2")).toHaveTextContent("#42 merged");

    await click(within(failed).getByTestId("inbox-resolve-pr:1:ev-1"));
    expect(d.callsOf("inbox.resolve")).toEqual([{ method: "inbox.resolve", params: { keys: ["pr:1:ev-1"] } }]);
    await waitFor(() => expect(screen.queryByTestId("inbox-row-pr:1:ev-1")).toBeNull());
    expect(screen.getByTestId("inbox-row-pr:1:ev-2")).toBeVisible();
  });

  it("PrWatch_FollowUpForm: creates a disabled github.pr automation then enables it, with rails and defaults", async () => {
    const d = new PrWatchDaemon();
    d.watches.set(5, prWatch());
    renderWithDaemon(<PrFollowUpEntry taskId={5} workspaceId={1} prNumber={42} watching />, d);
    await flush();
    await click(screen.getByTestId("pr-follow-up-open"));
    const form = await screen.findByTestId("pr-follow-up-form");
    // Defaults are visible before anything is typed, and the sentence about never merging is on the dialog.
    expect(within(form).getByTestId("pr-follow-up-max-runs")).toHaveAttribute("placeholder", "1");
    expect(within(form).getByTestId("pr-follow-up-dedupe")).toHaveAttribute("placeholder", "1440");
    expect(within(form).getByTestId("pr-follow-up-pause-after")).toHaveAttribute("placeholder", "3");
    expect(screen.getByTestId("pr-follow-up-dialog")).toHaveTextContent("never force-pushes or merges");
    expect(within(form).getByTestId("pr-follow-up-placeholders")).toHaveTextContent("{{signal.prNumber}}");
    expect(within(form).getByTestId("pr-follow-up-event-check_failed")).toBeChecked();
    expect(within(form).getByTestId("pr-follow-up-event-merged")).not.toBeChecked();

    // Over the cap: the save rests.
    await type(within(form).getByTestId("pr-follow-up-max-runs"), "9");
    expect(within(form).getByTestId("pr-follow-up-save")).toBeDisabled();
    await type(within(form).getByTestId("pr-follow-up-max-runs"), "2");
    await click(within(form).getByTestId("pr-follow-up-save"));

    const create = d.callsOf("automation.create");
    expect(create).toHaveLength(1);
    expect(create[0].params).toMatchObject({
      name: "PR #42 follow-up",
      workspaceId: 1,
      signal: { kind: "github.pr" },
      rails: { maxRunsPerHour: 2, dedupeWindowMinutes: 1440, pauseAfterFailures: 3 },
      target: { taskId: 5, chatId: 11 },
    });
    expect((create[0].params as { signal: object }).signal).not.toHaveProperty("prEvents");
    expect((create[0].params as { template: object }).template).not.toHaveProperty("profileId");
    expect(d.callsOf("automation.enable")).toEqual([{ method: "automation.enable", params: { id: 1 } }]);
    await waitFor(() => expect(screen.getByTestId("pr-follow-up-state")).toHaveTextContent("On"));
  });

  it("PrWatch_FollowUpForm: shows the daemon's refusal inline, and the pause reason", async () => {
    const d = new PrWatchDaemon();
    d.watches.set(5, prWatch());
    d.automationError = new RpcError("automation: mode acceptEdits is unattended and needs the opt-in", "invalid_params");
    renderWithDaemon(<PrFollowUpEntry taskId={5} workspaceId={1} prNumber={42} watching />, d);
    await flush();
    await click(screen.getByTestId("pr-follow-up-open"));
    await click(await screen.findByTestId("pr-follow-up-save"));
    expect(screen.getByTestId("pr-follow-up-error")).toHaveTextContent("needs the opt-in");
    expect(d.callsOf("automation.enable")).toHaveLength(0);
  });

  it("PrWatch_FollowUpForm: a paused follow-up says why and can be resumed", async () => {
    const d = new PrWatchDaemon();
    d.watches.set(5, prWatch());
    d.automations = [followUp({ status: "paused", pausedReason: "paused after 3 failures in a row" })];
    renderWithDaemon(<PrFollowUpEntry taskId={5} workspaceId={1} prNumber={42} watching />, d);
    await flush();
    expect(screen.getByTestId("pr-follow-up-state")).toHaveTextContent("Paused");
    await click(screen.getByTestId("pr-follow-up-open"));
    expect(await screen.findByText("paused after 3 failures in a row")).toBeVisible();
    expect(screen.getByTestId("pr-follow-up-resume")).toBeEnabled();
  });

  it("PrWatch_FollowUpForm: a relay session gets one line and no form", async () => {
    relay.on = true;
    try {
      const d = new PrWatchDaemon();
      d.watches.set(5, prWatch());
      renderWithDaemon(<PrFollowUpEntry taskId={5} workspaceId={1} prNumber={42} watching />, d);
      await flush();
      expect(screen.getByTestId("pr-follow-up-relay")).toHaveTextContent("only available on a direct connection");
      expect(screen.queryByTestId("pr-follow-up-open")).toBeNull();
    } finally {
      relay.on = false;
    }
  });
});
