import { act, cleanup, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { PRPanelPane } from "@/components/pr-panel/pr-panel-pane";
import { clearToasts } from "@/components/ui/toast";
import type { PRDetails, TaskGit, TaskGitPr } from "@/lib/types";
import { useComposerAttachmentsStore } from "@/stores/composer-attachments-store";
import { useFocusedChatStore } from "@/stores/focused-chat-store";
import { FakeWsClient } from "@/test/fake-ws-client";
import { prDetails } from "@/test/pr-details-fixture";
import { renderWithClientProp } from "@/test/render-with-daemon";

const gitPr = (): TaskGitPr => ({
  number: 7,
  repo: "o/r",
  url: "https://github.com/o/r/pull/7",
  title: "Add thing",
  state: "open",
  draft: false,
  headRef: "b",
  headSha: "aaa",
  baseRef: "main",
  fromFork: false,
  mergeable: "mergeable",
  reviewDecision: "none",
  fetchedAt: "2026-10-23T00:00:00Z",
  stale: "",
  refreshAvailableAt: "",
});
const gitWith = (pr?: TaskGitPr): TaskGit => ({ taskId: 1, untrusted: false, computedAt: "2026-10-23T00:00:00Z", pr });

function Harness({ focused = true }: { client: FakeWsClient; focused?: boolean }) {
  return <PRPanelPane taskId={1} focused={focused} />;
}

async function load(client: FakeWsClient, details: PRDetails) {
  await waitFor(() => client.nth("task.git", 0));
  await act(async () => client.nth("task.git", 0).resolve(gitWith(gitPr())));
  await waitFor(() => client.nth("task.prDetailsFocus", 0));
  await act(async () => client.nth("task.prDetailsFocus", 0).resolve({}));
  await waitFor(() => client.nth("task.prDetails", 0));
  await act(async () => client.nth("task.prDetails", 0).resolve(details));
  await screen.findByTestId("pr-header");
  // validation.list may be called; resolve if present
  const vcall = client.calls.find((c) => c.method === "validation.list");
  if (vcall) await act(async () => (vcall as any).resolve([{ id: 1, taskId: 1, contractId: 1, contractVersion: 1, commitSha: "a".repeat(40), status: "pass", mergeReady: true, createdAt: "2026-01-01T00:00:00Z" }]));
}

beforeEach(() => {
  useComposerAttachmentsStore.setState({ byKey: {}, mentions: {}, pendingInserts: {}, pendingTexts: {} });
  useFocusedChatStore.setState({ byTask: { 1: 10 }, revealRequest: null });
});
afterEach(() => {
  cleanup();
  clearToasts();
});

describe("PRPanelValidationBadge", () => {
  it("shows badge", async () => {
    const client = new FakeWsClient();
    renderWithClientProp(<Harness client={client} focused={true} />);
    await load(client, prDetails({}));
    await waitFor(() => expect(screen.getByTestId("pr-validation-badge")).toBeTruthy());
  });
});
