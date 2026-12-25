import { act } from "react";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { InboxBadge } from "@/components/inbox/inbox-badge";
import { InboxScreen } from "@/components/inbox/inbox-screen";
import { goalDecisionItem, hostDownItem, hostPairItem, hostRefusedItem, InboxDaemon, permissionItem, REQUEST_EVENTS, runFailedItem, stallItem, verdictItem } from "@/test/inbox-fixtures";
import { createQueryClient } from "@/lib/query/query-client";
import { queryKeys } from "@/lib/query-keys";
import type { InboxItem } from "@/lib/inbox-types";
import { fleetHost } from "@/test/fleet-fixtures";
import { renderWithDaemon } from "@/test/render-with-daemon";
import type { WorkspaceWithTree } from "@/lib/workspace-tree";

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 10; i++) await Promise.resolve();
  });
}

async function click(el: HTMLElement): Promise<void> {
  fireEvent.click(el);
  await flush();
}

async function key(el: HTMLElement, k: string): Promise<void> {
  fireEvent.keyDown(el, { key: k });
  await flush();
}

async function renderInbox(daemon: InboxDaemon, props: { onOpenTask?: (id: number) => void; onNavigateBack?: () => void; onOpenSettings?: (id: string) => void } = {}) {
  const view = renderWithDaemon(<InboxScreen onNavigateBack={props.onNavigateBack ?? (() => {})} onOpenTask={props.onOpenTask ?? (() => {})} onOpenSettings={props.onOpenSettings} />, daemon);
  await flush();
  return view;
}

function daemonWith(...items: ReturnType<typeof permissionItem>[]): InboxDaemon {
  const d = new InboxDaemon();
  d.items = items;
  d.logs["run-1"] = REQUEST_EVENTS;
  return d;
}

describe("InboxScreen", () => {
  it("shows the profile that judged a validation", async () => {
    const item = { ...verdictItem(), validatorProfile: "validator-codex" };
    await renderInbox(daemonWith(item));
    expect(within(screen.getByTestId("inbox-row-verdict:7")).getByText("Validator: validator-codex")).toBeVisible();
  });

  it("InboxPage_GroupsInOrder: needs you now, validator verdicts, stalled", async () => {
    await renderInbox(daemonWith(stallItem(), verdictItem(), permissionItem()));
    const headings = screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent);
    expect(headings).toEqual(["Needs you now", "Validator verdicts", "Stalled"]);
    expect(screen.getByTestId("inbox-row-perm:q1")).toHaveAttribute("data-kind", "permission");
    expect(screen.getByTestId("inbox-summary-verdict:7")).toHaveTextContent("ready for your merge decision");
    expect(screen.getByTestId("inbox-kind-verdict:7")).toHaveTextContent("Passed");
  });

  it("shows the kinds the page used to drop, each in its own group with a plain label (#1733)", async () => {
    const base = { title: "", summary: "", createdAt: new Date(Date.now() - 60_000).toISOString(), state: "new", attention: "high", links: {} } as const;
    const items: InboxItem[] = [
      { ...base, key: "runint:r1", kind: "run_interrupted", taskId: 3, title: "Fix login", summary: "Run interrupted by daemon restart", links: { taskId: 3, runId: "r1" } },
      { ...base, key: "merge_ready:3:abc", kind: "merge_ready", taskId: 3, title: "Fix login", summary: "PR #9 passed validation", links: { taskId: 3, prNumber: 9 } },
      { ...base, key: "line_stop:1", kind: "line_stop", title: "Line stopped (workspace 1)", summary: "Pulled by agent: loop" },
      { ...base, key: "connectivity_down:api", kind: "connectivity_down", title: "api", summary: "Provider unreachable" },
      { ...base, key: "host_pressure:1:1", kind: "host_pressure", attention: "normal", taskId: 3, title: "Host under pressure", summary: "load 14", links: { taskId: 3 } },
    ];
    await renderInbox(daemonWith(...items));
    const headings = screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent);
    expect(headings).toEqual(["Interrupted runs", "Work stopped", "Ready to merge", "Offline", "Computer busy"]);
    expect(screen.getByTestId("inbox-kind-runint:r1")).toHaveTextContent("Interrupted");
    expect(screen.getByTestId("inbox-kind-merge_ready:3:abc")).toHaveTextContent("Ready to merge");
    expect(screen.getByTestId("inbox-kind-line_stop:1")).toHaveTextContent("Work stopped");
    expect(screen.getByTestId("inbox-kind-connectivity_down:api")).toHaveTextContent("Offline");
    expect(screen.getByTestId("inbox-kind-host_pressure:1:1")).toHaveTextContent("Computer busy");
    // The daemon lets the Human resolve and snooze each of them.
    for (const i of items) expect(screen.getByTestId(`inbox-resolve-${i.key}`)).toBeVisible();
  });

  it("a kind from a newer daemon is shown in an Other group and can be resolved (#1733)", async () => {
    const future = {
      key: "zzz:1",
      kind: "zzz" as unknown as InboxItem["kind"],
      title: "From the future",
      summary: "A newer daemon filed this",
      createdAt: new Date(Date.now() - 60_000).toISOString(),
      state: "new",
      attention: "high",
      links: {},
    } as InboxItem;
    const d = daemonWith(future);
    await renderInbox(d);
    expect(screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent)).toEqual(["Other"]);
    expect(screen.getByTestId("inbox-group-other")).toBeVisible();
    expect(screen.getByTestId("inbox-kind-zzz:1")).toHaveTextContent("Notice");
    expect(screen.getByTestId("inbox-summary-zzz:1")).toHaveTextContent("A newer daemon filed this");
    expect(screen.queryByTestId("inbox-empty")).toBeNull();
    await click(screen.getByTestId("inbox-resolve-zzz:1"));
    expect(d.callsOf("inbox.resolve")).toEqual([{ method: "inbox.resolve", params: { keys: ["zzz:1"] } }]);
  });

  it("InboxPage_QuestionRow: an agent question renders as plain text and opens its task", async () => {
    const onOpenTask = vi.fn();
    const question: InboxItem = {
      key: "question:r1",
      kind: "question",
      taskId: 4,
      title: "Add the login fix",
      summary: "Which database? <b>[x](http://evil)</b>",
      createdAt: "2026-11-09T00:00:00Z",
      state: "new",
      attention: "high",
      links: { taskId: 4, runId: "run-1", questionRequestId: "r1" },
    };
    await renderInbox(daemonWith(question), { onOpenTask });
    expect(screen.getByTestId("inbox-kind-question:r1")).toHaveTextContent("Question");
    expect(screen.getByTestId("inbox-summary-question:r1")).toHaveTextContent("Which database? <b>[x](http://evil)</b>");
    expect(screen.getByTestId("inbox-row-question:r1").querySelector("a, b")).toBeNull();
    await click(screen.getByTestId("inbox-open-question:r1"));
    expect(onOpenTask).toHaveBeenCalledWith(4);
  });

  it("review rows sit in the Steward reviews group before verdicts", async () => {
    const reviewItem: InboxItem = {
      key: "review:12",
      kind: "review",
      taskId: 9,
      title: "Add the login fix",
      summary: "Steward: changes requested",
      createdAt: new Date(Date.now() - 60_000).toISOString(),
      state: "new",
      attention: "normal",
      links: { taskId: 9, reviewId: 12 },
    };
    await renderInbox(daemonWith(verdictItem(), reviewItem));
    const headings = screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent);
    expect(headings).toEqual(["Steward reviews", "Validator verdicts"]);
    const row = screen.getByTestId("inbox-row-review:12");
    expect(row).toHaveAttribute("data-kind", "review");
    expect(row).toHaveAccessibleName("Steward review: Add the login fix. Steward: changes requested");
    // This daemon answers no steward.get, so the row's pill stays the quiet "Review".
    expect(screen.getByTestId("inbox-kind-review:12")).toHaveTextContent("Review");
    expect(within(row).getByTestId("inbox-review-review:12")).toHaveAttribute("aria-expanded", "false");
  });

  it("review row shows an axis chip per axis", async () => {
    const item: InboxItem = {
      key: "review:12",
      kind: "review",
      taskId: 9,
      title: "Add the login fix",
      summary: "Steward: changes requested",
      createdAt: new Date(Date.now() - 60_000).toISOString(),
      state: "new",
      attention: "normal",
      links: { taskId: 9, reviewId: 12 },
      axes: [
        { axis: "standards", verdict: "ACCEPTED", status: "done" },
        { axis: "spec", status: "skipped" },
      ],
    };
    await renderInbox(daemonWith(item));
    const row = screen.getByTestId("inbox-row-review:12");
    const chips = within(within(row).getByTestId("inbox-review-axes")).getAllByTestId(/inbox-review-axis-/);
    expect(chips.map((c) => c.textContent)).toEqual(["Standards: Accepted", "Spec: Skipped"]);
    expect(chips[0].querySelector("svg")).not.toBeNull();
  });

  it("review row says why a skipped axis was skipped", async () => {
    const item: InboxItem = {
      key: "review:13",
      kind: "review",
      taskId: 9,
      title: "Add the login fix",
      summary: "At 3fa9c1e",
      createdAt: new Date(Date.now() - 60_000).toISOString(),
      state: "new",
      attention: "normal",
      links: { taskId: 9, reviewId: 13 },
      axes: [
        { axis: "standards", verdict: "ACCEPTED", status: "done" },
        { axis: "spec", status: "skipped", reason: "no_spec" },
      ],
    };
    await renderInbox(daemonWith(item));
    const chips = within(screen.getByTestId("inbox-row-review:13")).getAllByTestId(/inbox-review-axis-/);
    expect(chips.map((c) => c.textContent)).toEqual(["Standards: Accepted", "Spec: Skipped · no spec available"]);
  });

  it("review row of a partial review carries a Partial chip", async () => {
    const item: InboxItem = {
      key: "review:14",
      kind: "review",
      taskId: 9,
      title: "Add the login fix",
      summary: "At 3fa9c1e",
      createdAt: new Date(Date.now() - 60_000).toISOString(),
      state: "new",
      attention: "normal",
      links: { taskId: 9, reviewId: 14 },
      axes: [
        { axis: "standards", verdict: "ACCEPTED", status: "done" },
        { axis: "spec", status: "blocked", reason: "not_run" },
      ],
    };
    await renderInbox(daemonWith(item));
    const row = screen.getByTestId("inbox-row-review:14");
    expect(within(row).getByTestId("steward-partial-chip")).toHaveTextContent("Partial");
    expect(within(row).getAllByTestId(/inbox-review-axis-/).map((c) => c.textContent)).toEqual(["Standards: Accepted", "Spec: Not run"]);
  });

  it("review row of a full review has no Partial chip", async () => {
    const item: InboxItem = {
      key: "review:15",
      kind: "review",
      taskId: 9,
      title: "Add the login fix",
      summary: "At 3fa9c1e",
      createdAt: new Date(Date.now() - 60_000).toISOString(),
      state: "new",
      attention: "normal",
      links: { taskId: 9, reviewId: 15 },
      axes: [
        { axis: "standards", verdict: "ACCEPTED", status: "done" },
        { axis: "spec", verdict: "ACCEPTED", status: "done" },
      ],
    };
    await renderInbox(daemonWith(item));
    expect(within(screen.getByTestId("inbox-row-review:15")).queryByTestId("steward-partial-chip")).toBeNull();
  });

  it("review row without axes is unchanged", async () => {
    const item: InboxItem = {
      key: "review:12",
      kind: "review",
      taskId: 9,
      title: "Add the login fix",
      summary: "Steward: changes requested",
      createdAt: new Date(Date.now() - 60_000).toISOString(),
      state: "new",
      attention: "normal",
      links: { taskId: 9, reviewId: 12 },
    };
    await renderInbox(daemonWith(item));
    expect(screen.queryByTestId("inbox-review-axes")).toBeNull();
  });

  it("TestInboxRowShowsHostChip", async () => {
    const d = daemonWith(hostPairItem(), permissionItem());
    const holder = d.client as unknown as { call: (m: string, p?: unknown) => Promise<unknown> };
    const inner = holder.call;
    holder.call = async (method, params) => (method === "fleet.host.list" ? { hosts: [fleetHost({ hostId: "h1", alias: "mac" })] } : inner.call(d.client, method, params));
    await renderInbox(d);
    expect(screen.getByTestId("inbox-host-chip-host_pair:h1")).toHaveTextContent("mac");
    expect(screen.getAllByTestId(/^inbox-host-chip-/)).toHaveLength(1);
  });

  it("TestInboxScreen_HostKinds", async () => {
    const d = daemonWith(permissionItem(), hostPairItem(), hostRefusedItem(), hostDownItem(), verdictItem());
    const onOpenSettings = vi.fn();
    await renderInbox(d, { onOpenSettings });
    const order = ["permission", "host_pair", "host_refused", "host_down", "verdict"].map((k) => screen.getByTestId(`inbox-group-${k}`));
    for (let i = 1; i < order.length; i++) {
      expect(order[i - 1].compareDocumentPosition(order[i]) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    }
    expect(screen.getByTestId("inbox-kind-host_pair:h1")).toHaveTextContent("Pairing");
    expect(screen.getByTestId("inbox-kind-host_refused:h3:fleet_version_unsupported")).toHaveTextContent("Refused");
    expect(screen.getByTestId("inbox-kind-host_down:h2:1700000000")).toHaveTextContent("Unreachable");

    await click(screen.getByTestId("inbox-hosts-host_pair:h1"));
    expect(onOpenSettings).toHaveBeenCalledWith("hosts");

    for (const k of ["host_pair:h1", "host_refused:h3:fleet_version_unsupported", "host_down:h2:1700000000"]) {
      const row = screen.getByTestId(`inbox-row-${k}`);
      expect(within(row).queryByText("Open task")).toBeNull();
      expect(within(row).getByText("Snooze")).toBeInTheDocument();
      expect(within(row).getByText("Resolve")).toBeInTheDocument();
    }
    await click(screen.getByTestId("inbox-resolve-host_down:h2:1700000000"));
    expect(d.callsOf("inbox.resolve")[0].params).toEqual({ keys: ["host_down:h2:1700000000"] });
  });

  it("InboxPage_EmptyState", async () => {
    await renderInbox(daemonWith());
    expect(screen.getByTestId("inbox-empty")).toHaveTextContent("Nothing needs you");
  });

  it("NoSnoozeOrResolveOnPermissionRow: a permission row offers only Review request", async () => {
    await renderInbox(daemonWith(permissionItem()));
    const row = screen.getByTestId("inbox-row-perm:q1");
    expect(within(row).getByTestId("inbox-review-perm:q1")).toBeInTheDocument();
    expect(within(row).queryByText("Snooze")).toBeNull();
    expect(within(row).queryByText("Resolve")).toBeNull();
  });

  it("PermissionRowOpenTask: a permission row offers Open task, a host_pair row does not", async () => {
    const d = daemonWith(permissionItem(), hostPairItem());
    const onOpenTask = vi.fn();
    await renderInbox(d, { onOpenTask });
    const row = screen.getByTestId("inbox-row-perm:q1");
    expect(within(row).getByText("Open task")).toBeInTheDocument();
    expect(within(screen.getByTestId("inbox-row-host_pair:h1")).queryByText("Open task")).toBeNull();
    await click(within(row).getByTestId("inbox-open-perm:q1"));
    expect(onOpenTask).toHaveBeenCalledWith(5);
  });

  it("NoApproveAllOrMergeControl: nothing on the page approves everything, merges or always-allows", async () => {
    await renderInbox(daemonWith(permissionItem(), verdictItem(), stallItem({ state: "new" })));
    const text = document.body.textContent ?? "";
    expect(text).not.toMatch(/approve all|approve everything|always allow|allow all/i);
    expect(screen.queryByRole("button", { name: /merge/i })).toBeNull();
  });

  it("Keyboard: j/k move between rows, e resolves and s snoozes a verdict, never a permission", async () => {
    const d = daemonWith(permissionItem(), verdictItem(), stallItem());
    await renderInbox(d);
    const perm = screen.getByTestId("inbox-row-perm:q1");
    const verdict = screen.getByTestId("inbox-row-verdict:7");
    perm.focus();
    await key(perm, "j");
    expect(document.activeElement).toBe(verdict);
    await key(verdict, "k");
    expect(document.activeElement).toBe(perm);

    // e and s on a permission row do nothing at all
    await key(perm, "e");
    await key(perm, "s");
    expect(d.callsOf("inbox.resolve")).toHaveLength(0);
    expect(d.callsOf("inbox.snooze")).toHaveLength(0);

    // s snoozes the verdict row for under 24 hours
    await key(verdict, "s");
    const snooze = d.callsOf("inbox.snooze");
    expect(snooze).toHaveLength(1);
    const p = snooze[0].params as { keys: string[]; until: string };
    expect(p.keys).toEqual(["verdict:7"]);
    const ms = new Date(p.until).getTime() - Date.now();
    expect(ms).toBeGreaterThan(0);
    expect(ms).toBeLessThan(24 * 3_600_000);
    await waitFor(() => expect(screen.queryByTestId("inbox-row-verdict:7")).toBeNull());

    // e resolves the stall row
    await key(screen.getByTestId("inbox-row-stall:8:1000"), "e");
    expect(d.callsOf("inbox.resolve")[0].params).toEqual({ keys: ["stall:8:1000"] });
  });

  it("Keyboard: a key typed inside a control of the row does not act on the row", async () => {
    const d = daemonWith(verdictItem());
    await renderInbox(d);
    await key(screen.getByTestId("inbox-open-verdict:7"), "e");
    expect(d.callsOf("inbox.resolve")).toHaveLength(0);
  });

  it("OpenTask: Enter and the button open the task and mark the row seen", async () => {
    const d = daemonWith(verdictItem());
    const onOpenTask = vi.fn();
    await renderInbox(d, { onOpenTask });
    await key(screen.getByTestId("inbox-row-verdict:7"), "Enter");
    expect(onOpenTask).toHaveBeenCalledWith(6);
    expect(d.callsOf("inbox.seen")[0].params).toEqual({ keys: ["verdict:7"] });
  });

  it("MarkSeen: the row loses its New marker once seen", async () => {
    const d = daemonWith(verdictItem());
    await renderInbox(d);
    expect(screen.getByTestId("inbox-new-verdict:7")).toBeInTheDocument();
    await click(screen.getByTestId("inbox-seen-verdict:7"));
    await waitFor(() => expect(screen.queryByTestId("inbox-new-verdict:7")).toBeNull());
  });

  it("SnoozeMenu: a choice sends one snooze capped under 24 hours", async () => {
    const d = daemonWith(stallItem({ state: "new" }));
    await renderInbox(d);
    fireEvent.pointerDown(screen.getByTestId("inbox-snooze-stall:8:1000"), { button: 0, ctrlKey: false });
    await flush();
    await click(await screen.findByTestId("inbox-snooze-tomorrow-stall:8:1000"));
    const until = (d.callsOf("inbox.snooze")[0].params as { until: string }).until;
    expect(new Date(until).getTime() - Date.now()).toBeLessThan(24 * 3_600_000);
  });

  it("PermissionCard: Review request shows the task page's card, and answering uses run.respondPermission", async () => {
    const d = daemonWith(permissionItem());
    await renderInbox(d);
    await click(screen.getByTestId("inbox-review-perm:q1"));
    const card = await screen.findByTestId("permission-card");
    expect(within(card).getByText("Allow")).toBeInTheDocument();
    expect(within(card).getByText("Deny")).toBeInTheDocument();
    expect(d.callsOf("run.logs")[0].params).toEqual({ runId: "run-1" });
    await click(within(card).getByText("Allow"));
    expect(d.callsOf("run.respondPermission")[0].params).toEqual({ runId: "run-1", requestId: "q1", optionId: "allow-1" });
    await waitFor(() => expect(screen.queryByTestId("inbox-row-perm:q1")).toBeNull());
  });

  it("PermissionCard: an already answered request says so", async () => {
    const d = daemonWith(permissionItem());
    d.logs["run-1"] = [...REQUEST_EVENTS, { type: "permission_resolved", requestId: "q1", optionId: "allow-1" }];
    await renderInbox(d);
    await click(screen.getByTestId("inbox-review-perm:q1"));
    expect(await screen.findByTestId("inbox-request-gone")).toBeInTheDocument();
  });

  it("LiveRegion: polite, and it speaks only when the count changes after the first load", async () => {
    const d = daemonWith(verdictItem());
    await renderInbox(d);
    const live = screen.getByTestId("inbox-live");
    expect(live).toHaveAttribute("aria-live", "polite");
    expect(live).toHaveAttribute("role", "status");
    expect(live).toHaveTextContent("");
    d.items = [...d.items, stallItem({ state: "new" })];
    await act(async () => d.emit("inbox.changed", {}));
    await flush();
    await waitFor(() => expect(live).toHaveTextContent("2 items need you"));
  });

  it("InboxChanged: an event refetches the list and the count", async () => {
    const d = daemonWith(verdictItem());
    await renderInbox(d);
    const before = d.callsOf("inbox.list").length;
    d.items = [verdictItem(), permissionItem()];
    await act(async () => d.emit("inbox.changed", {}));
    await flush();
    expect(d.callsOf("inbox.list").length).toBe(before + 1);
    expect(await screen.findByTestId("inbox-row-perm:q1")).toBeInTheDocument();
  });

  it("Escape goes back", async () => {
    const onNavigateBack = vi.fn();
    await renderInbox(daemonWith(), { onNavigateBack });
    fireEvent.keyDown(document, { key: "Escape" });
    expect(onNavigateBack).toHaveBeenCalled();
  });
});

describe("InboxScreen run_failed (run failure classes)", () => {
  it("groups failed runs right after permissions, with the class action as the summary", async () => {
    await renderInbox(daemonWith(stallItem(), runFailedItem(), permissionItem()));
    const headings = screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent);
    expect(headings).toEqual(["Needs you now", "Runs that need you", "Stalled"]);
    expect(screen.getByTestId("inbox-row-runfail:run-9")).toHaveAttribute("data-kind", "run_failed");
    expect(screen.getByTestId("inbox-kind-runfail:run-9")).toHaveTextContent("Run failed");
    expect(screen.getByTestId("inbox-summary-runfail:run-9")).toHaveTextContent("Sign in again to GLM");
  });

  it("a sign_in item offers Sign in, which opens Settings through the deep-link event, and Open task", async () => {
    const seen: CustomEvent[] = [];
    const on = (e: Event) => seen.push(e as CustomEvent);
    window.addEventListener("smind:open-settings", on);
    const onOpenTask = vi.fn();
    await renderInbox(daemonWith(runFailedItem()), { onOpenTask });
    await click(screen.getByTestId("inbox-signin-runfail:run-9"));
    window.removeEventListener("smind:open-settings", on);
    expect(seen).toHaveLength(1);
    expect(seen[0].detail).toEqual({ sectionId: "providers", provider: "glm" });
    await click(screen.getByTestId("inbox-open-runfail:run-9"));
    expect(onOpenTask).toHaveBeenCalledWith(5);
  });

  it("other classes show their label and no Sign in; a plan window is a calm pill", async () => {
    await renderInbox(
      daemonWith(
        runFailedItem({ key: "runfail:m", summary: "Pick another model", attention: "high", action: { kind: "pick_model", label: "Pick another model" } }),
        runFailedItem({ key: "runfail:p", summary: "Wait: 5h window resets 17:35", attention: "normal", action: { kind: "wait_until", label: "Wait: 5h window resets 17:35" } }),
      ),
    );
    expect(screen.queryByTestId("inbox-signin-runfail:m")).toBeNull();
    expect(screen.queryByTestId("inbox-signin-runfail:p")).toBeNull();
    expect(screen.getByTestId("inbox-summary-runfail:m")).toHaveTextContent("Pick another model");
    expect(screen.getByTestId("inbox-summary-runfail:p")).toHaveTextContent("Wait: 5h window");
  });

  it("a human-action class is high attention, shows the daemon's label, and the policy one opens Settings", async () => {
    const seen: CustomEvent[] = [];
    const on = (e: Event) => seen.push(e as CustomEvent);
    window.addEventListener("smind:open-settings", on);
    await renderInbox(
      daemonWith(
        runFailedItem({ key: "runfail:d", summary: "Review the permission policy", attention: "high", action: { kind: "review_policy", target: "settings:permission-policy", label: "Review the permission policy" } }),
        runFailedItem({ key: "runfail:c", summary: "Start a fresh chat for this task", attention: "high", action: { kind: "new_chat", target: "chat:new", label: "Start a fresh chat for this task" } }),
      ),
    );
    expect(screen.getByTestId("inbox-kind-runfail:d")).toHaveTextContent("Run failed");
    expect(screen.getByTestId("inbox-summary-runfail:d")).toHaveTextContent("Review the permission policy");
    expect(screen.getByTestId("inbox-summary-runfail:c")).toHaveTextContent("Start a fresh chat for this task");
    expect(screen.queryByTestId("inbox-signin-runfail:d")).toBeNull();
    await click(screen.getByTestId("inbox-review-policy-runfail:d"));
    window.removeEventListener("smind:open-settings", on);
    expect(seen).toHaveLength(1);
    expect(seen[0].detail).toEqual({ sectionId: "permission-policy" });
    expect(screen.queryByTestId("inbox-review-policy-runfail:c")).toBeNull();
  });
});

describe("InboxScreen goal_decision (#1579)", () => {
  it("focuses the row a goal page asked for (#1575)", async () => {
    const d = daemonWith(permissionItem(), goalDecisionItem());
    renderWithDaemon(<InboxScreen onNavigateBack={() => {}} onOpenTask={() => {}} focusKey="goal_decision:3" />, d);
    await flush();
    await waitFor(() => expect(screen.getByTestId("inbox-row-goal_decision:3")).toHaveFocus());
  });

  it("shows the goal, the question and the options, and an option answers it through inbox.act", async () => {
    const d = daemonWith(goalDecisionItem(), permissionItem());
    await renderInbox(d);
    const headings = screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent);
    expect(headings).toEqual(["Needs you now", "Goal decisions"]);
    const row = screen.getByTestId("inbox-row-goal_decision:3");
    expect(within(row).getByTestId("inbox-title-goal_decision:3")).toHaveTextContent("Launch the shop");
    expect(within(row).getByTestId("inbox-kind-goal_decision:3")).toHaveTextContent("Budget");
    expect(within(row).getByTestId("inbox-summary-goal_decision:3")).toHaveTextContent("Raise it to $50?");
    expect(within(row).getByTestId("inbox-goal-budget-goal_decision:3")).toHaveTextContent("Proposed budget: $50.00");
    expect(within(row).getAllByRole("button").map((b) => b.textContent)).toEqual(expect.arrayContaining(["Raise the budget", "Keep the budget", "Pause the goal"]));
    expect(within(row).queryByTestId("inbox-resolve-goal_decision:3")).toBeNull();
    expect(within(row).queryByTestId("inbox-snooze-goal_decision:3")).toBeNull();
    await click(within(row).getByTestId("inbox-goal-option-pause-goal_decision:3"));
    expect(d.callsOf("inbox.act")).toEqual([{ method: "inbox.act", params: { key: "goal_decision:3", option: "pause" } }]);
    await waitFor(() => expect(screen.queryByTestId("inbox-row-goal_decision:3")).toBeNull());
  });

  it("labels each sub-kind", async () => {
    await renderInbox(
      daemonWith(
        goalDecisionItem({ key: "goal_decision:4", subKind: "plan_approval", budgetUsd: undefined }),
        goalDecisionItem({ key: "goal_decision:5", subKind: "stalled", budgetUsd: undefined }),
        goalDecisionItem({ key: "goal_decision:6", subKind: "draft_approval", budgetUsd: undefined }),
      ),
    );
    expect(screen.getByTestId("inbox-kind-goal_decision:4")).toHaveTextContent("Plan");
    expect(screen.getByTestId("inbox-kind-goal_decision:5")).toHaveTextContent("Goal stalled");
    expect(screen.getByTestId("inbox-kind-goal_decision:6")).toHaveTextContent("Draft");
    expect(screen.queryByTestId("inbox-goal-budget-goal_decision:4")).toBeNull();
  });
});

describe("InboxBadge", () => {
  it("BadgeCountFollowsInboxChanged: shows the unseen count, updates on the event and disappears at zero", async () => {
    const d = daemonWith(permissionItem(), verdictItem());
    renderWithDaemon(<InboxBadge />, d);
    await flush();
    expect(screen.getByTestId("inbox-badge")).toHaveTextContent("2");
    expect(screen.getByTestId("inbox-badge")).toHaveAttribute("aria-label", "2 unseen inbox items");
    d.items = [verdictItem({ state: "seen" })];
    await act(async () => d.emit("inbox.changed", {}));
    await flush();
    await waitFor(() => expect(screen.queryByTestId("inbox-badge")).toBeNull());
  });

  it("a seen permission still counts", async () => {
    const d = daemonWith(permissionItem({ state: "seen" }));
    renderWithDaemon(<InboxBadge />, d);
    await flush();
    expect(screen.getByTestId("inbox-badge")).toHaveTextContent("1");
  });
});

describe("InboxScreen automation chip", () => {
  it("marks a row whose task an automation started, from the cached tree, without a fetch", async () => {
    const queryClient = createQueryClient();
    const task = (ID: number, extra: object = {}) => ({ inPlace: false, ID, WorkspaceID: 1, SpaceID: null, Title: "t", Status: "active", WorktreePath: null, Branch: null, CreatedAt: "", UpdatedAt: "", ArchivedAt: null, ...extra });
    queryClient.setQueryData(queryKeys.workspaceTree(), [
      { ID: 1, spaces: [], ungroupedTasks: [task(8, { automationId: 2, automationName: "Nightly" })] },
    ] as unknown as WorkspaceWithTree[]);
    const d = daemonWith(stallItem(), permissionItem());
    const view = renderWithDaemon(<InboxScreen onNavigateBack={() => {}} onOpenTask={() => {}} />, d, { queryClient });
    await flush();
    expect(within(view.getByTestId("inbox-row-stall:8:1000")).getByTestId("automation-chip")).toBeInTheDocument();
    expect(within(view.getByTestId("inbox-row-perm:q1")).queryByTestId("automation-chip")).not.toBeInTheDocument();
  });
});

describe("InboxScreen handoff_blocked (#1246)", () => {
  it("shows a root task's blocked handoff in its own group, labelled Blocked", async () => {
    await renderInbox(
      daemonWith({
        key: "handoff:run-3",
        kind: "handoff_blocked",
        taskId: 5,
        title: "Ship the thing",
        summary: "The task reported blocked: needs a decision",
        createdAt: "2026-11-01T09:00:00Z",
        state: "new",
        attention: "high",
        links: { taskId: 5, runId: "run-3" },
      } as InboxItem),
    );
    expect(screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent)).toEqual(["Blocked tasks"]);
    expect(screen.getByTestId("inbox-kind-handoff:run-3")).toHaveTextContent("Blocked");
  });
});
