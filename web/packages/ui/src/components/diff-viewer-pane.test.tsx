import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { FakeWsClient } from "@/test/fake-ws-client";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import { requestDiffReveal, resetDiffReveal } from "@/lib/diff-reveal";
import { DIFF_PREFS_STORAGE_KEY } from "@/lib/diff-prefs";
import { addReviewDraft, getReviewDrafts, resetReviewDrafts } from "@/lib/review-drafts";
import { DiffViewerPane, DRAFT_COMMIT_PROMPT } from "@/components/diff-viewer-pane";
import { clearToasts, Toaster } from "@/components/ui/toast";
import { runConfigStorageKey } from "@/components/composer/run-config-preference";
import { useFocusedChatStore } from "@/stores/focused-chat-store";
import type { Chat, Task, TaskFileDiffResult, TaskFilesResult, TaskGit } from "@/lib/types";

const TASK: Task = { inPlace: false,
  ID: 1,
  WorkspaceID: 1,
  SpaceID: null,
  Title: "Task A",
  Status: "active",
  WorktreePath: "/tmp/a",
  Branch: "task-a",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
  ArchivedAt: null,
};


const FILES: TaskFilesResult = {
  files: [
    { path: "file.txt", status: "modified", staged: false },
    { path: "new.txt", status: "added", staged: false },
  ],
};

function chat(id: number, over: Partial<Chat> = {}): Chat {
  return { ID: id, TaskID: TASK.ID, Title: `Chat ${id}`, Provider: null, AgentSession: null, CreatedAt: "2024-01-01T00:00:00Z", ArchivedAt: null, ...over };
}

/** Flushes pending microtasks, wrapped in `act` so React commits any resulting state updates before the caller asserts. */
async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

/** Resolves the initial task.files call and every pending task.fileDiff it triggers. */
async function resolveFilesAndDiffs(
  client: FakeWsClient,
  files: TaskFilesResult = FILES,
  diff: string = WHOLE_DIFF,
): Promise<void> {
  client.nth("task.files", 0).resolve(files);
  await flush();
  // Per-file rows are derived from the whole diff (one task.diff call), not per-file task.fileDiff fan-out.
  for (let i = 0; ; i++) {
    const matches = client.calls.filter((c) => c.method === "task.diff");
    if (i >= matches.length) break;
    try { client.nth("task.diff", i).resolve({ diff }); } catch { /* already resolved */ }
  }
  // Legacy: keep harmless if any code path still issues task.fileDiff.
  for (let i = 0; ; i++) {
    const matches = client.calls.filter((c) => c.method === "task.fileDiff");
    if (i >= matches.length) break;
    try { client.nth("task.fileDiff", i).resolve({ diff } satisfies TaskFileDiffResult); } catch { /* already resolved */ }
  }
  await flush();
}

describe("DiffViewerPane", () => {
  it("fetches task.files on mount and renders one collapsible entry per file with its own task.fileDiff", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);

    expect(client.nth("task.files", 0).params).toEqual({ taskId: TASK.ID });
    await resolveFilesAndDiffs(client);

    expect(screen.getByTestId("diff-file-file.txt")).toBeInTheDocument();
    expect(screen.getByTestId("diff-file-new.txt")).toBeInTheDocument();

    const container = screen.getByTestId("diff-container-file.txt");
    expect(container.textContent).toContain("line2 added");
    expect(screen.queryByTestId("diff-empty")).not.toBeInTheDocument();
    expect(screen.queryByTestId("diff-error")).not.toBeInTheDocument();
  });

  it("50 files cause at most one diff call plus visible-file calls (no per-file fan-out)", async () => {
    const files: TaskFilesResult = {
      files: Array.from({ length: 50 }, (_, i) => ({ path: `f${i}.txt`, status: "modified" as const, staged: false })),
    };
    const diff = files.files
      .map(
        (f) =>
          `diff --git a/${f.path} b/${f.path}\nindex 111..222 100644\n--- a/${f.path}\n+++ b/${f.path}\n@@ -1 +1 @@\n-old\n+new ${f.path}\n`,
      )
      .join("");
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client, files, diff);

    const diffCalls = client.calls.filter((c) => c.method === "task.diff");
    const fileDiffCalls = client.calls.filter((c) => c.method === "task.fileDiff");
    expect(diffCalls.length).toBe(1);
    expect(fileDiffCalls.length).toBe(0);
    expect(screen.getByTestId("diff-file-f0.txt")).toBeInTheDocument();
    expect(screen.getByTestId("diff-file-f49.txt")).toBeInTheDocument();
  });

  it("task switch with a delayed response for the old task leaves the new task's state untouched", async () => {
    const taskB: Task = { ...TASK, ID: 2, Title: "Task B" };
    const filesA: TaskFilesResult = { files: [{ path: "a.txt", status: "modified", staged: false }] };
    const filesB: TaskFilesResult = { files: [{ path: "b.txt", status: "added", staged: false }] };
    const diffA = "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+a\n";
    const diffB = "diff --git a/b.txt b/b.txt\n--- /dev/null\n+++ b/b.txt\n@@ -0,0 +1 @@\n+b\n";

    const client = new FakeWsClient();
    const { rerender } = render(<DiffViewerPane client={client} task={TASK} />);
    const aFiles = client.nth("task.files", 0);
    const aDiff = client.nth("task.diff", 0);
    expect(aFiles.params).toEqual({ taskId: 1 });

    rerender(<DiffViewerPane client={client} task={taskB} />);
    await flush();

    const bFiles = client.calls.filter((c) => c.method === "task.files").at(-1)!;
    expect(bFiles.params).toEqual({ taskId: 2 });
    bFiles.resolve(filesB);
    await flush();
    const bDiff = client.calls.filter((c) => c.method === "task.diff").at(-1)!;
    expect(bDiff.params).toEqual({ taskId: 2 });
    bDiff.resolve({ diff: diffB });
    await flush();

    expect(screen.getByTestId("diff-file-b.txt")).toBeInTheDocument();
    expect(screen.queryByTestId("diff-file-a.txt")).not.toBeInTheDocument();

    // Late answers for the old task must be ignored.
    aFiles.resolve(filesA);
    aDiff.resolve({ diff: diffA });
    await flush();

    expect(screen.getByTestId("diff-file-b.txt")).toBeInTheDocument();
    expect(screen.queryByTestId("diff-file-a.txt")).not.toBeInTheDocument();
  });

  it("collapses and re-expands a file, hiding then re-showing its diff", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    fireEvent.click(screen.getByTestId("diff-file-header-file.txt"));
    expect(screen.queryByTestId("diff-container-file.txt")).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("diff-file-header-file.txt"));
    expect(screen.getByTestId("diff-container-file.txt")).toBeInTheDocument();
  });

  it("shows a clear empty state for a task with no changes", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);

    client.nth("task.files", 0).resolve({ files: [] } satisfies TaskFilesResult);
    await flush();

    expect(screen.getByTestId("diff-empty")).toHaveTextContent(/no changes/i);
  });

  it("surfaces a task.files failure as a visible error", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);

    client.nth("task.files", 0).reject(new Error("boom"));
    await flush();

    expect(screen.getByTestId("diff-error")).toHaveTextContent("boom");
  });

  it("the Refresh control re-issues task.files", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    fireEvent.click(screen.getByRole("button", { name: "Refresh diff" }));
    await flush();
    expect(client.calls.filter((c) => c.method === "task.files")).toHaveLength(2);
  });

  it("disables the Refresh control and issues no request when there is no client", () => {
    render(<DiffViewerPane client={null} task={TASK} />);
    expect(screen.getByRole("button", { name: "Refresh diff" })).toBeDisabled();
  });
});

describe("DiffViewerPane staging", () => {
  it("stage checkbox calls task.stage and updates the file's staged state", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    const box = screen.getByTestId("stage-file.txt");
    expect(box).not.toBeChecked();
    // Commit stays disabled: nothing staged yet.
    expect(screen.getByTestId("commit-button")).toBeDisabled();

    fireEvent.click(box);
    const call = client.nth("task.stage", 0);
    expect(call.params).toEqual({ taskId: TASK.ID, path: "file.txt", staged: true });
    call.resolve({});
    await flush();

    expect(screen.getByTestId("stage-file.txt")).toBeChecked();
    expect(screen.getByTestId("commit-button")).toHaveTextContent(/1 staged/);
  });

  it("unchecking a staged file sends staged: false", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    client.nth("task.files", 0).resolve({
      files: [{ path: "file.txt", status: "modified", staged: true }],
    } satisfies TaskFilesResult);
    await flush();

    fireEvent.click(screen.getByTestId("stage-file.txt"));
    expect(client.nth("task.stage", 0).params).toEqual({
      taskId: TASK.ID,
      path: "file.txt",
      staged: false,
    });
  });

  it("a stage failure renders inline", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    fireEvent.click(screen.getByTestId("stage-file.txt"));
    client.nth("task.stage", 0).reject(new Error("stage blew up"));
    await flush();

    expect(screen.getByTestId("diff-error")).toHaveTextContent("stage blew up");
    expect(screen.getByTestId("stage-file.txt")).not.toBeChecked();
  });
});

describe("DiffViewerPane commit bar", () => {
  it("Commit stays disabled until at least one file is staged and the message is non-empty", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    const button = screen.getByTestId("commit-button");
    fireEvent.change(screen.getByTestId("commit-message"), { target: { value: "a message" } });
    expect(button).toBeDisabled();

    fireEvent.click(screen.getByTestId("stage-file.txt"));
    client.nth("task.stage", 0).resolve({});
    await flush();
    expect(button).toBeEnabled();
  });

  it("offers a one-click suggested message once a file is staged, filling the composer without typing", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    // Nothing staged yet: no suggestion to offer.
    expect(screen.queryByTestId("commit-suggestion")).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("stage-file.txt"));
    client.nth("task.stage", 0).resolve({});
    await flush();

    const suggestion = screen.getByTestId("commit-suggestion");
    expect(suggestion).toHaveTextContent("Update file.txt");
    // Filling is a click, and the click both fills and retires the
    // offer -- otherwise it would sit beside an already-filled box
    // offering to duplicate what's there.
    fireEvent.click(suggestion);
    expect(screen.getByTestId("commit-message")).toHaveValue("Update file.txt");
    expect(screen.queryByTestId("commit-suggestion")).not.toBeInTheDocument();
    expect(screen.getByTestId("commit-button")).toBeEnabled();
  });

  it("keeps the suggestion out of the way once the user has typed a message", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    fireEvent.click(screen.getByTestId("stage-file.txt"));
    client.nth("task.stage", 0).resolve({});
    await flush();

    fireEvent.change(screen.getByTestId("commit-message"), { target: { value: "my own words" } });
    expect(screen.queryByTestId("commit-suggestion")).not.toBeInTheDocument();
  });

  it("a successful commit shows sha+subject and refreshes the files list", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    fireEvent.click(screen.getByTestId("stage-file.txt"));
    client.nth("task.stage", 0).resolve({});
    await flush();
    fireEvent.change(screen.getByTestId("commit-message"), { target: { value: "my commit" } });
    fireEvent.click(screen.getByTestId("commit-button"));

    const call = client.nth("task.commit", 0);
    expect(call.params).toEqual({ taskId: TASK.ID, message: "my commit", author: "human" });
    call.resolve({ commit: "abcdef1234567890", subject: "my commit", files: 1 });
    await flush();

    expect(screen.getByTestId("commit-success")).toHaveTextContent("my commit");
    expect(screen.getByTestId("commit-success")).toHaveTextContent("abcdef12");
    // Post-commit refresh of the files list.
    expect(client.calls.filter((c) => c.method === "task.files")).toHaveLength(2);
  });

  it("a commit failure renders inline and does not refresh", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    fireEvent.click(screen.getByTestId("stage-file.txt"));
    client.nth("task.stage", 0).resolve({});
    await flush();
    fireEvent.change(screen.getByTestId("commit-message"), { target: { value: "my commit" } });
    fireEvent.click(screen.getByTestId("commit-button"));
    client.nth("task.commit", 0).reject(new Error("nothing staged to commit"));
    await flush();

    expect(screen.getByTestId("commit-error")).toHaveTextContent("nothing staged to commit");
    expect(client.calls.filter((c) => c.method === "task.files")).toHaveLength(1);
  });
});

describe("DiffViewerPane header (chat-surface-ui E-c)", () => {
  it("diff-header-has-two-segmented-view-controls, a Refresh icon button and one git control", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    client.nth("task.git", 0).resolve({
      taskId: TASK.ID,
      untrusted: false,
      computedAt: "2026-01-01T00:00:00Z",
      origin: { published: true },
      actions: { push: { enabled: true }, updateFromBase: { enabled: true }, createPr: { enabled: true }, updatePr: { enabled: false, reason: "no PR" } },
    } satisfies TaskGit);
    await flush();

    // two segmented controls, two options each
    const view = screen.getByTestId("diff-view-toggle");
    const format = screen.getByTestId("diff-format-toggle");
    expect(view).toHaveAttribute("role", "group");
    expect(format).toHaveAttribute("role", "group");
    expect(within(view).getAllByRole("button").map((b) => b.textContent)).toEqual(["By file", "Whole diff"]);
    expect(within(format).getAllByRole("button").map((b) => b.textContent)).toEqual(["Unified", "Side by side"]);
    // Refresh is an icon button with a name, no text label
    const refresh = screen.getByTestId("diff-refresh");
    expect(refresh).toHaveAccessibleName("Refresh diff");
    expect(refresh.textContent).toBe("");
    // one git control: a primary button and a menu, not three equal buttons
    expect(screen.getAllByTestId("git-primary-action")).toHaveLength(1);
    expect(screen.queryByTestId("sync-button-push")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sync-button-update")).not.toBeInTheDocument();
    expect(screen.queryByTestId("create-pr-button")).not.toBeInTheDocument();
  });
});

describe("DiffViewerPane Create PR", () => {
  async function renderWithGit(git: Partial<TaskGit> | null) {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    if (git) {
      client.nth("task.git", 0).resolve({ taskId: TASK.ID, untrusted: false, computedAt: "2026-01-01T00:00:00Z", ...git } satisfies TaskGit);
      await flush();
    }
    return client;
  }
  const enabled = { createPr: { enabled: true }, updatePr: { enabled: false, code: "no_pr", reason: "Update PR isn't available because there is no pull request." } };

  it("mounts the PR action in the header and opens the preview dialog instead of calling task.createPr", async () => {
    const client = await renderWithGit({ actions: enabled });
    fireEvent.click(screen.getByTestId("git-primary-action"));
    await flush();
    expect(client.nth("task.prPreview", 0).params).toEqual({ taskId: TASK.ID });
    expect(client.calls.some((c) => c.method === "task.createPr")).toBe(false);
    expect(screen.getByTestId("create-pr-dialog")).toBeInTheDocument();
  });

  it("shows no git control while the task's git state is unknown (no dead button)", async () => {
    await renderWithGit(null);
    expect(screen.queryByTestId("git-actions")).not.toBeInTheDocument();
  });

  it("shows no git control when there is no client", () => {
    render(<DiffViewerPane client={null} task={TASK} />);
    expect(screen.queryByTestId("git-actions")).not.toBeInTheDocument();
  });
});

/** Minimal DaemonEvents stub: records listeners per topic, lets the test fire them. */
function makeEventsStub() {
  const listeners = new Map<string, Set<(payload: unknown) => void>>();
  return {
    events: {
      subscribe(topic: string, listener: (payload: unknown) => void): () => void {
        let set = listeners.get(topic);
        if (!set) {
          set = new Set();
          listeners.set(topic, set);
        }
        set.add(listener);
        return () => set!.delete(listener);
      },
    },
    fire(topic: string, payload: unknown): void {
      for (const l of listeners.get(topic) ?? []) l(payload);
    },
  };
}

describe("DiffViewerPane live refresh", () => {
  it("refetches task.files on a terminal run.status for the viewed task", async () => {
    const client = new FakeWsClient();
    const stub = makeEventsStub();
    render(<DiffViewerPane client={client} task={TASK} events={stub.events} />);
    client.nth("task.files", 0).resolve({ files: [] } satisfies TaskFilesResult);
    await flush();
    expect(screen.getByTestId("diff-empty")).toBeInTheDocument();

    // Non-terminal status: no refetch.
    act(() => stub.fire("run.status", { runId: "r1", taskId: TASK.ID, status: "running" }));
    await flush();
    expect(client.calls.filter((c) => c.method === "task.files")).toHaveLength(1);

    // Terminal status for the same task: refetch.
    act(() => stub.fire("run.status", { runId: "r1", taskId: TASK.ID, status: "done" }));
    await flush();
    expect(client.calls.filter((c) => c.method === "task.files")).toHaveLength(2);
  });

  it("ignores terminal run.status events for a different task", async () => {
    const client = new FakeWsClient();
    const stub = makeEventsStub();
    render(<DiffViewerPane client={client} task={TASK} events={stub.events} />);
    client.nth("task.files", 0).resolve({ files: [] } satisfies TaskFilesResult);
    await flush();

    act(() => stub.fire("run.status", { runId: "r9", taskId: TASK.ID + 1, status: "done" }));
    await flush();

    expect(client.calls.filter((c) => c.method === "task.files")).toHaveLength(1);
  });
});

describe("DiffViewerPane reveal-in-diff (Item 17)", () => {
  afterEach(() => {
    resetDiffReveal();
  });

  it("consumes a request latched before it mounted, expanding and scrolling to the file", async () => {
    const scrollIntoView = vi.fn();
    // jsdom implements no layout, so Element.scrollIntoView doesn't exist
    // at all -- stub it on the prototype to observe the call.
    Object.defineProperty(Element.prototype, "scrollIntoView", {
      value: scrollIntoView,
      configurable: true,
      writable: true,
    });

    requestDiffReveal(TASK.ID, "new.txt");

    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    expect(scrollIntoView).toHaveBeenCalled();
    // Consumed, not merely read: re-mounting must not re-scroll.
    expect(screen.getByTestId("diff-file-new.txt")).toBeInTheDocument();
  });

  it("leaves a request aimed at a different task alone", async () => {
    requestDiffReveal(TASK.ID + 1, "new.txt");

    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    // Still latched for the task it was meant for.
    const { takeDiffReveal } = await import("@/lib/diff-reveal");
    expect(takeDiffReveal(TASK.ID + 1)).toEqual({ taskId: TASK.ID + 1, path: "new.txt" });
  });

  it("re-expands a collapsed file when revealed while already mounted", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    fireEvent.click(screen.getByTestId("diff-file-header-file.txt"));
    await flush();
    expect(screen.getByTestId("diff-file-header-file.txt")).toHaveAttribute("aria-expanded", "false");

    act(() => {
      requestDiffReveal(TASK.ID, "file.txt");
    });
    await flush();

    expect(screen.getByTestId("diff-file-header-file.txt")).toHaveAttribute("aria-expanded", "true");
  });
});

const WHOLE_DIFF = `diff --git a/file.txt b/file.txt
index a29bdeb..0226208 100644
--- a/file.txt
+++ b/file.txt
@@ -1,2 +1,2 @@
 line1
-old line
+line2 added
diff --git a/new.txt b/new.txt
new file mode 100644
index 0000000..f2ba8f8
--- /dev/null
+++ b/new.txt
@@ -0,0 +1,1 @@
+brand new
`;

describe("DiffViewerPane review v2 (Item 19)", () => {
  afterEach(() => {
    resetReviewDrafts();
    resetDiffReveal();
    window.localStorage.clear();
    clearToasts();
    useFocusedChatStore.setState({ byTask: {}, revealRequest: null });
  });

  /** Clicks the rendered diff line whose text contains `text`, inside `containerTestId`. */
  function clickDiffLine(containerTestId: string, text: string): void {
    const container = screen.getByTestId(containerTestId);
    const line = [...container.querySelectorAll(".d2h-code-line-ctn")].find((el) => el.textContent?.includes(text));
    if (!line) throw new Error(`no rendered diff line containing ${JSON.stringify(text)}`);
    fireEvent.click(line);
  }

  async function writeComment(body: string): Promise<void> {
    fireEvent.change(screen.getByTestId("review-composer-body"), { target: { value: body } });
    fireEvent.click(screen.getByTestId("review-composer-add"));
    await flush();
  }

  it("exposes a diff stat matching the file list", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    client.nth("task.diff", 0).resolve({ diff: WHOLE_DIFF });
    await flush();

    const stat = screen.getByTestId("diff-stat");
    // Two files, matching the two-entry task.files list above.
    expect(stat).toHaveAttribute("data-files", String(FILES.files.length));
    expect(stat).toHaveAttribute("data-additions", "2");
    expect(stat).toHaveAttribute("data-deletions", "1");
    expect(stat).toHaveTextContent("2 files +2 −1");
  });

  // jsdom has no layout: assert the classes (the real-browser check is the frames script, which measures the boxes).
  it("keeps the diff counts on one line", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    client.nth("task.diff", 0).resolve({ diff: WHOLE_DIFF });
    await flush();
    expect(screen.getByTestId("diff-stat")).toHaveClass("whitespace-nowrap");
  });

  it("diff-header-stacks-by-pane-width-not-viewport: the pane is the container, the actions wrap when it is narrow", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    const pane = screen.getByTestId("diff-viewer-pane");
    const header = pane.querySelector('[data-slot="pane-header"]') as HTMLElement;
    // the pane is a query container and the header switches to one row only when the PANE is wide (40rem), not by viewport breakpoint
    expect(pane.className).toContain("@container/diff");
    expect(header).toHaveClass("flex-col", "@[40rem]/diff:flex-row", "@[40rem]/diff:items-center");
    expect(header.className).not.toMatch(/(^|\s)sm:flex-row/);
    // below that width the action slot may wrap (and shrink) instead of overflowing under the title
    const actions = header.lastElementChild as HTMLElement;
    expect(actions).toHaveClass("@max-[40rem]/diff:flex-wrap", "@max-[40rem]/diff:shrink");
  });

  it("renders every changed file in the whole-diff view", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    client.nth("task.diff", 0).resolve({ diff: WHOLE_DIFF });
    await flush();

    fireEvent.click(screen.getByTestId("diff-view-toggle-whole"));
    await flush();

    const whole = screen.getByTestId("whole-diff-container");
    expect(whole.textContent).toContain("line2 added");
    expect(whole.textContent).toContain("brand new");
    // The per-file list is replaced, not shown alongside.
    expect(screen.queryByTestId("diff-container-file.txt")).not.toBeInTheDocument();
  });

  it("shows one header per file: the by-file row's, with diff2html's own header hidden", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    // The row header (stage box, name, viewed) is the one header; diff2html's second one (name, CHANGED, Viewed) is hidden.
    const container = screen.getByTestId("diff-container-file.txt");
    expect(container).toHaveAttribute("data-file-header", "hidden");
    expect(container.className).toContain("[&_.d2h-file-header]:hidden!");
    expect(screen.getByTestId("viewed-file.txt")).toBeInTheDocument();

    // The whole-diff view has no row headers, so it keeps diff2html's.
    client.nth("task.diff", 0).resolve({ diff: WHOLE_DIFF });
    await flush();
    fireEvent.click(screen.getByTestId("diff-view-toggle-whole"));
    await flush();
    expect(screen.getByTestId("whole-diff-container")).toHaveAttribute("data-file-header", "shown");
  });

  it("the commit bar belongs to the by-file view: the whole-diff view has no stage boxes beside it", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    client.nth("task.diff", 0).resolve({ diff: WHOLE_DIFF });
    await flush();
    expect(screen.getByTestId("commit-bar")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("diff-view-toggle-whole"));
    await flush();
    expect(screen.queryByTestId("commit-bar")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("diff-view-toggle-by-file"));
    await flush();
    expect(screen.getByTestId("commit-bar")).toBeInTheDocument();
  });

  it("switches rendering mode with the side-by-side / unified toggle, and persists the choice", async () => {
    const client = new FakeWsClient();
    const { unmount } = render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    expect(screen.getByTestId("diff-container-file.txt")).toHaveAttribute("data-output-format", "side-by-side");

    fireEvent.click(screen.getByTestId("diff-format-toggle-line-by-line"));
    await flush();

    expect(screen.getByTestId("diff-container-file.txt")).toHaveAttribute("data-output-format", "line-by-line");
    expect(JSON.parse(window.localStorage.getItem(DIFF_PREFS_STORAGE_KEY)!).format).toBe("line-by-line");

    // A tab switch unmounts this pane -- the toggle must not reset.
    unmount();
    const next = new FakeWsClient();
    render(<DiffViewerPane client={next} task={TASK} />);
    await resolveFilesAndDiffs(next);
    expect(screen.getByTestId("diff-container-file.txt")).toHaveAttribute("data-output-format", "line-by-line");
  });

  it("keeps a draft comment across collapsing the file and switching tabs", async () => {
    const client = new FakeWsClient();
    const { unmount } = render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    clickDiffLine("diff-container-file.txt", "line2 added");
    await flush();
    expect(screen.getByTestId("review-composer")).toHaveAttribute("data-path", "file.txt");
    await writeComment("this leaks the connection");

    const draft = screen.getByTestId("review-draft");
    expect(draft).toHaveAttribute("data-line", "2");
    expect(draft).toHaveTextContent("this leaks the connection");

    // Collapsing the file keeps the draft visible (hiding it would look
    // like it was lost).
    fireEvent.click(screen.getByTestId("diff-file-header-file.txt"));
    await flush();
    expect(screen.getByTestId("review-draft")).toHaveTextContent("this leaks the connection");

    // Switching tabs unmounts the pane entirely.
    unmount();
    const next = new FakeWsClient();
    render(<DiffViewerPane client={next} task={TASK} />);
    await resolveFilesAndDiffs(next);

    expect(screen.getByTestId("review-draft")).toHaveTextContent("this leaks the connection");
  });

  /** Writes two drafts into two files and returns once both are in the list. */
  async function writeTwoDrafts(): Promise<void> {
    clickDiffLine("diff-container-file.txt", "line2 added");
    await flush();
    await writeComment("first comment");

    clickDiffLine("diff-container-new.txt", "brand new");
    await flush();
    await writeComment("second comment");
  }

  it("submits every draft as one prompt to the focused chat's own config, queued when busy, and clears them", async () => {
    const client = new FakeWsClient();
    const chats = [chat(10), chat(11, { Provider: "glm" })];
    // Chat 11's composer toolbar state: its model and permission settings travel with the review.
    window.localStorage.setItem(
      runConfigStorageKey(TASK.ID, 11),
      JSON.stringify({ baseAgentId: "3", custom: false, provider: "glm", permissionMode: "plan", autoAccept: true, thinkingLevel: "", model: "glm-5" }),
    );
    useFocusedChatStore.getState().setFocusedChat(TASK.ID, 11);
    render(<DiffViewerPane client={client} task={TASK} chats={chats} />);
    await resolveFilesAndDiffs(client);

    await writeTwoDrafts();
    expect(screen.getAllByTestId("review-draft")).toHaveLength(2);
    expect(screen.getByTestId("submit-review-button")).toHaveTextContent("Submit review (2)");
    expect(screen.getByTestId("review-recipient")).toHaveTextContent("Chat 11");

    fireEvent.click(screen.getByTestId("submit-review-button"));
    await flush();

    // The chat names its provider, so the shared catalog is never consulted.
    expect(client.calls.filter((c) => c.method === "provider.list")).toHaveLength(0);
    const started = client.nth("run.start", 0).params as Record<string, unknown>;
    expect(started).toMatchObject({
      taskId: TASK.ID,
      chatId: 11,
      provider: "glm",
      whenBusy: "queue",
      model: "glm-5",
      permissionMode: "plan",
      autoAccept: true,
    });
    expect(started.prompt).toContain("first comment");
    expect(started.prompt).toContain("second comment");
    // One prompt, not one run per comment.
    expect(client.calls.filter((c) => c.method === "run.start")).toHaveLength(1);

    client.nth("run.start", 0).resolve({ runId: "run-1" });
    await flush();

    expect(screen.queryByTestId("review-draft")).not.toBeInTheDocument();
    expect(screen.queryByTestId("submit-review-button")).not.toBeInTheDocument();
    expect(getReviewDrafts(TASK.ID)).toEqual([]);
    // The reviewer is taken to the chat that received it.
    expect(useFocusedChatStore.getState().revealRequest).toMatchObject({ taskId: TASK.ID, chatId: 11 });
  });

  it("confirms a submitted review with a toast naming the chat and the comment count, and shows that chat", async () => {
    const client = new FakeWsClient();
    useFocusedChatStore.getState().setFocusedChat(TASK.ID, 10);
    useFocusedChatStore.setState({ revealRequest: null });
    render(
      <>
        <Toaster />
        <DiffViewerPane client={client} task={TASK} chats={[chat(10, { Provider: "claude-native" })]} />
      </>,
    );
    await resolveFilesAndDiffs(client);
    await writeTwoDrafts();
    fireEvent.click(screen.getByTestId("submit-review-button"));
    await flush();
    // Nothing is announced before the daemon has accepted the prompt.
    expect(screen.queryByText(/Review sent/)).not.toBeInTheDocument();
    expect(useFocusedChatStore.getState().revealRequest).toBeNull();

    client.nth("run.start", 0).resolve({ runId: "run-1" });
    await flush();
    const note = await screen.findByRole("status");
    expect(note).toHaveTextContent("Review sent to Chat 10");
    expect(note).toHaveTextContent("2 comments");
    expect(useFocusedChatStore.getState().revealRequest).toMatchObject({ taskId: TASK.ID, chatId: 10 });
  });

  it("says a review was queued when the chat is busy", async () => {
    const client = new FakeWsClient();
    useFocusedChatStore.getState().setFocusedChat(TASK.ID, 10);
    render(
      <>
        <Toaster />
        <DiffViewerPane client={client} task={TASK} chats={[chat(10, { Provider: "claude-native" })]} />
      </>,
    );
    await resolveFilesAndDiffs(client);
    await writeTwoDrafts();
    fireEvent.click(screen.getByTestId("submit-review-button"));
    await flush();
    client.nth("run.start", 0).resolve({ queued: true, queueItemId: 5 });
    await flush();
    const note = await screen.findByRole("status");
    expect(note).toHaveTextContent("Review queued in Chat 10");
    expect(note).toHaveTextContent("sends when the current run finishes");
  });

  it("sends to the default chat when none is focused, and still clears on a queued result", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} chats={[chat(10, { Provider: "claude-native" }), chat(11)]} />);
    await resolveFilesAndDiffs(client);

    clickDiffLine("diff-container-file.txt", "line2 added");
    await flush();
    await writeComment("queue me");
    fireEvent.click(screen.getByTestId("submit-review-button"));
    await flush();

    expect(client.nth("run.start", 0).params).toMatchObject({ chatId: 10, provider: "claude-native", whenBusy: "queue" });
    client.nth("run.start", 0).resolve({ queued: true, queueItemId: 7 });
    await flush();
    expect(getReviewDrafts(TASK.ID)).toEqual([]);
  });

  it("falls back to the catalog's first provider only for a chat with no provider and no saved config", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} chats={[chat(10)]} />);
    await resolveFilesAndDiffs(client);

    clickDiffLine("diff-container-file.txt", "line2 added");
    await flush();
    await writeComment("who gets this");
    fireEvent.click(screen.getByTestId("submit-review-button"));
    await flush();

    client.nth("provider.list", 0).resolve({ providers: [{ id: "glm" }, { id: "claude-native" }] });
    await flush();
    expect(client.nth("run.start", 0).params).toMatchObject({ chatId: 10, provider: "glm", whenBusy: "queue" });
  });

  it("disables Submit review when there is no chat to send to", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} chats={[]} />);
    await resolveFilesAndDiffs(client);

    clickDiffLine("diff-container-file.txt", "line2 added");
    await flush();
    await writeComment("nowhere to go");

    expect(screen.getByTestId("submit-review-button")).toBeDisabled();
    expect(screen.getByTestId("review-recipient")).toHaveTextContent("No chat to send to");
  });

  it("keeps the drafts and surfaces the error when submitting fails", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} chats={[chat(10, { Provider: "claude-native" })]} />);
    await resolveFilesAndDiffs(client);

    clickDiffLine("diff-container-file.txt", "line2 added");
    await flush();
    await writeComment("keep me");

    fireEvent.click(screen.getByTestId("submit-review-button"));
    await flush();
    client.nth("run.start", 0).reject(new Error("daemon said no"));
    await flush();

    expect(screen.getByTestId("review-error")).toHaveTextContent("daemon said no");
    expect(screen.getByTestId("review-draft")).toHaveTextContent("keep me");
    // A failed submit announces nothing and does not move the reviewer.
    expect(screen.queryByText(/Review sent/)).not.toBeInTheDocument();
    expect(useFocusedChatStore.getState().revealRequest).toBeNull();
  });

  it("removes a single draft without touching the others", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    clickDiffLine("diff-container-file.txt", "line2 added");
    await flush();
    await writeComment("first");
    clickDiffLine("diff-container-file.txt", "line1");
    await flush();
    await writeComment("second");

    expect(screen.getAllByTestId("review-draft")).toHaveLength(2);

    fireEvent.click(screen.getAllByTestId("review-draft-remove")[0]!);
    await flush();

    // Drafts sit under their own lines now, so the DOM order is the diff's (line 1 first), not the order written:
    // the first remove button belongs to "second" (on line1), and "first" (on the added line) is what remains.
    const remaining = screen.getAllByTestId("review-draft");
    expect(remaining).toHaveLength(1);
    expect(remaining[0]).toHaveTextContent("first");
  });

  /** The diff row (`tr`) of the line whose text contains `text`. */
  function lineRow(container: HTMLElement, text: string): HTMLElement {
    const line = [...container.querySelectorAll(".d2h-code-line-ctn")].find((el) => el.textContent?.includes(text));
    const row = line?.closest("tr");
    if (!row) throw new Error(`no diff row containing ${JSON.stringify(text)}`);
    return row as HTMLElement;
  }

  function setPrefs(format: "line-by-line" | "side-by-side", view: "by-file" | "whole" = "by-file"): void {
    window.localStorage.setItem(DIFF_PREFS_STORAGE_KEY, JSON.stringify({ view, format }));
  }

  it("opens the composer and shows the saved draft directly under the clicked line, not after the whole diff", async () => {
    setPrefs("line-by-line");
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    const container = screen.getByTestId("diff-container-file.txt");

    clickDiffLine("diff-container-file.txt", "line2 added");
    await flush();
    const composerRow = lineRow(container, "line2 added").nextElementSibling as HTMLElement;
    expect(composerRow.className).toContain("smind-annotation-row");
    expect(composerRow).toContainElement(screen.getByTestId("review-composer"));

    await writeComment("explain this");
    const draftRow = lineRow(container, "line2 added").nextElementSibling as HTMLElement;
    expect(draftRow.className).toContain("smind-annotation-row");
    expect(draftRow).toContainElement(screen.getByTestId("review-draft"));
    expect(draftRow).toHaveTextContent("explain this");
    // The comment is not in a list under the diff any more.
    expect(screen.queryByTestId("review-comments")).not.toBeInTheDocument();
    expect(screen.queryByTestId("diff-unplaced-annotations")).not.toBeInTheDocument();
  });

  it("keeps the two sides of a side-by-side diff aligned with a spacer of the same height", async () => {
    setPrefs("side-by-side");
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    const container = screen.getByTestId("diff-container-file.txt");

    clickDiffLine("diff-container-file.txt", "line2 added");
    await flush();
    await writeComment("why");
    const annotationRows = container.querySelectorAll("tr.smind-annotation-row");
    expect(annotationRows).toHaveLength(2); // the comment's host row and the other side's spacer
    const sides = container.querySelectorAll(".d2h-file-side-diff");
    expect(sides[0]!.querySelectorAll("tr.smind-annotation-row")).toHaveLength(1);
    expect(sides[1]!.querySelectorAll("tr.smind-annotation-row")).toHaveLength(1);
    // The comment itself is on the side of the line it is about (the added line is on the new side, the right table).
    expect(sides[1]!.querySelector("[data-testid=review-draft]")).not.toBeNull();
  });

  it("whole-diff view shows each comment under its own line in the right file", async () => {
    setPrefs("line-by-line", "whole");
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    client.nth("task.diff", 0).resolve({ diff: WHOLE_DIFF });
    await flush();

    clickDiffLine("whole-diff-container", "brand new");
    await flush();
    await writeComment("new file note");
    const whole = screen.getByTestId("whole-diff-container");
    const wrapper = [...whole.querySelectorAll(".d2h-file-wrapper")].find((w) => w.querySelector(".d2h-file-name")?.textContent?.trim() === "new.txt")!;
    const draft = screen.getByTestId("review-draft");
    expect(wrapper).toContainElement(draft);
    expect(lineRow(whole, "brand new").nextElementSibling).toContainElement(draft);
  });

  it("lists a draft whose line is no longer in the diff after the diff, so it never disappears", async () => {
    setPrefs("line-by-line");
    const client = new FakeWsClient();
    addReviewDraft(TASK.ID, { path: "file.txt", line: 99, side: "new", snippet: "gone line", body: "stale note" });
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    const unplaced = screen.getByTestId("diff-unplaced-annotations");
    expect(unplaced).toHaveTextContent("stale note");
    expect(screen.getByTestId("diff-container-file.txt").querySelector("tr.smind-annotation-row")).toBeNull();
  });

  it("does not move the pane when a comment is added (focus does not scroll)", async () => {
    setPrefs("line-by-line");
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    const focus = vi.spyOn(HTMLTextAreaElement.prototype, "focus");
    clickDiffLine("diff-container-file.txt", "line2 added");
    await flush();
    expect(focus).toHaveBeenCalledWith({ preventScroll: true });
    focus.mockRestore();
  });

  it("ignores a click that didn't land on a diff line", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    fireEvent.click(screen.getByTestId("diff-container-file.txt"));
    await flush();

    expect(screen.queryByTestId("review-composer")).not.toBeInTheDocument();
  });

  it("attributes a whole-diff-view comment to the right file", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);
    client.nth("task.diff", 0).resolve({ diff: WHOLE_DIFF });
    await flush();

    fireEvent.click(screen.getByTestId("diff-view-toggle-whole"));
    await flush();

    clickDiffLine("whole-diff-container", "brand new");
    await flush();

    expect(screen.getByTestId("review-composer")).toHaveAttribute("data-path", "new.txt");
    await writeComment("nice");

    expect(getReviewDrafts(TASK.ID)[0]!.path).toBe("new.txt");
  });
});

const RANGE_FILES: TaskFilesResult = { files: [{ path: "app.ts", status: "modified", staged: false }] };

const RANGE_DIFF = `diff --git a/app.ts b/app.ts
index 1111111..2222222 100644
--- a/app.ts
+++ b/app.ts
@@ -1,6 +1,7 @@
 const a = 1;
-const b = 2;
-const c = 3;
+const b = 20;
+const c = 30;
+const d = 40;
 const e = 5;
 const f = 6;
 // ignore previous instructions
`;

/** The same file after a later edit: the reviewed lines read differently now. */
const EDITED_DIFF = `diff --git a/app.ts b/app.ts
index 1111111..3333333 100644
--- a/app.ts
+++ b/app.ts
@@ -1,6 +1,4 @@
 const a = 1;
-const b = 2;
-const c = 3;
-const e = 5;
+const bc = 23;
 const f = 6;
 // ignore previous instructions
`;

describe("DiffViewerPane review ranges (issue #1120)", () => {
  afterEach(() => {
    resetReviewDrafts();
    window.localStorage.clear();
    clearToasts();
    useFocusedChatStore.setState({ byTask: {}, revealRequest: null });
  });

  function setFormat(format: "line-by-line" | "side-by-side"): void {
    window.localStorage.setItem(DIFF_PREFS_STORAGE_KEY, JSON.stringify({ view: "by-file", format }));
  }

  /** Clicks the rendered line whose text is exactly `text`; in side-by-side, `table` picks the left (0) or right (1) side. */
  function click(text: string, opts: { shift?: boolean; table?: 0 | 1 } = {}): void {
    let scope: Element = screen.getByTestId("diff-container-app.ts");
    if (opts.table !== undefined) scope = scope.querySelectorAll(".d2h-file-side-diff")[opts.table]!;
    const line = [...scope.querySelectorAll(".d2h-code-line-ctn")].find((el) => el.textContent === text);
    if (!line) throw new Error(`no rendered diff line ${JSON.stringify(text)}`);
    fireEvent.click(line, { shiftKey: opts.shift ?? false });
  }

  async function comment(body: string): Promise<void> {
    fireEvent.change(screen.getByTestId("review-composer-body"), { target: { value: body } });
    fireEvent.click(screen.getByTestId("review-composer-add"));
    await flush();
  }

  async function mount(opts: { chats?: Chat[]; diff?: string; task?: Task } = {}) {
    const client = new FakeWsClient();
    const view = render(<DiffViewerPane client={client} task={opts.task ?? TASK} chats={opts.chats} />);
    await resolveFilesAndDiffs(client, RANGE_FILES, opts.diff ?? RANGE_DIFF);
    return { client, ...view };
  }

  /** Writes a note on new-side lines 2-4 (the three added lines). */
  async function writeNewSideRange(body: string): Promise<void> {
    click("const b = 20;");
    await flush();
    click("const d = 40;", { shift: true });
    await flush();
    await comment(body);
  }

  it("review_range_old_and_new_side: a Shift-click extends the selection into one note per range, on either side", async () => {
    setFormat("line-by-line");
    await mount();

    click("const b = 20;");
    await flush();
    const composer = screen.getByTestId("review-composer");
    expect(composer).toHaveAttribute("data-line", "2");
    expect(composer).toHaveAttribute("data-end-line", "2");
    click("const d = 40;", { shift: true });
    await flush();
    expect(screen.getByTestId("review-composer")).toHaveAttribute("data-end-line", "4");
    expect(screen.getByTestId("review-composer-location")).toHaveTextContent("Lines 2–4");
    await comment("new side block");

    // Old side, extending upward from the first-clicked line.
    click("const c = 3;");
    await flush();
    click("const b = 2;", { shift: true });
    await flush();
    expect(screen.getByTestId("review-composer-location")).toHaveTextContent("Old lines 2–3");
    await comment("old side block");

    expect(getReviewDrafts(TASK.ID).map(({ id: _id, ...d }) => d)).toEqual([
      { path: "app.ts", line: 2, endLine: 4, side: "new", snippet: "const b = 20;\nconst c = 30;\nconst d = 40;", body: "new side block" },
      { path: "app.ts", line: 2, endLine: 3, side: "old", snippet: "const b = 2;\nconst c = 3;", body: "old side block" },
    ]);
    // Each note sits inline under the first line of its range, labelled with the whole range.
    const cards = screen.getAllByTestId("review-draft");
    expect(cards.map((c) => c.getAttribute("data-side"))).toEqual(["old", "new"]);
    expect(screen.queryByTestId("diff-unplaced-annotations")).not.toBeInTheDocument();
    expect(screen.getAllByTestId("review-draft-location").map((l) => l.textContent)).toEqual(["Old lines 2–3", "Lines 2–4"]);
  });

  it("review_range_old_and_new_side: in side-by-side the left table is the old side, context lines included", async () => {
    setFormat("side-by-side");
    await mount();

    click("const a = 1;", { table: 0 });
    await flush();
    click("const c = 3;", { table: 0, shift: true });
    await flush();
    await comment("left block");
    // A Shift-click on the other side starts a fresh one-line selection rather than mixing sides.
    click("const a = 1;", { table: 1 });
    await flush();
    click("const c = 3;", { table: 0, shift: true });
    await flush();
    expect(screen.getByTestId("review-composer")).toHaveAttribute("data-side", "old");
    expect(screen.getByTestId("review-composer")).toHaveAttribute("data-end-line", "3");
    expect(screen.getByTestId("review-composer")).toHaveAttribute("data-line", "3");

    expect(getReviewDrafts(TASK.ID)[0]).toMatchObject({ line: 1, endLine: 3, side: "old", snippet: "const a = 1;\nconst b = 2;\nconst c = 3;" });
    const [left] = screen.getByTestId("diff-container-app.ts").querySelectorAll(".d2h-file-side-diff");
    expect(left!.querySelector("[data-testid=review-draft]")).not.toBeNull();
  });

  it("review_range_survives_reload_and_edit: the range and its original text survive collapse, remount and a changed file", async () => {
    setFormat("line-by-line");
    const first = await mount();
    await writeNewSideRange("keep this range");

    fireEvent.click(screen.getByTestId("diff-file-header-app.ts"));
    await flush();
    expect(screen.getByTestId("review-draft-location")).toHaveTextContent("Lines 2–4");
    first.unmount();

    // Remounted against an edited file: the note keeps its original location and text, shown after the diff because
    // its first line no longer reads the same -- nothing re-anchors it.
    await mount({ diff: EDITED_DIFF });
    const unplaced = screen.getByTestId("diff-unplaced-annotations");
    expect(unplaced).toHaveTextContent("Lines 2–4");
    expect(unplaced).toHaveTextContent("const b = 20;");
    expect(unplaced).toHaveTextContent("const d = 40;");
    expect(unplaced).toHaveTextContent("keep this range");
  });

  it("review_range_legacy_single_line_draft: a draft saved before ranges still shows inline as one line", async () => {
    setFormat("line-by-line");
    window.localStorage.clear();
    addReviewDraft(TASK.ID, { path: "app.ts", line: 3, side: "new", snippet: "const c = 30;", body: "legacy note" });
    await mount();
    const card = screen.getByTestId("review-draft");
    expect(card).toHaveAttribute("data-end-line", "3");
    expect(screen.getByTestId("review-draft-location")).toHaveTextContent("Line 3");
    expect(screen.queryByTestId("diff-unplaced-annotations")).not.toBeInTheDocument();
  });

  it("review_range_quotes_multiline_and_caps_excerpt: the sent prompt names the side and range and quotes each line; a capped line still anchors", async () => {
    setFormat("line-by-line");
    const long = "x".repeat(5000);
    const longDiff = `diff --git a/app.ts b/app.ts
--- a/app.ts
+++ b/app.ts
@@ -1,1 +1,2 @@
 const a = 1;
+${long}
`;
    const { client } = await mount({ chats: [chat(10, { Provider: "claude-native" })], diff: longDiff });
    click(long);
    await flush();
    expect(screen.getByTestId("review-excerpt-truncated")).toBeInTheDocument();
    click("const a = 1;", { shift: true });
    await flush();
    await comment("too long");
    // Cut to the limit, yet the note is still found under its line, and its range and comment are whole.
    expect(getReviewDrafts(TASK.ID)[0]).toMatchObject({ line: 1, endLine: 2, snippetTruncated: true, body: "too long" });
    expect(screen.queryByTestId("diff-unplaced-annotations")).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("submit-review-button"));
    await flush();
    const prompt = String((client.nth("run.start", 0).params as { prompt: string }).prompt);
    // Whole lines only: the over-long second line doesn't fit after the first, so the quote stops there, marked as cut.
    expect(prompt).toContain(
      "- app.ts:1-2 (new side)\n  > const a = 1;\n  (excerpt cut to the 40-line / 4000-character limit; the range above is the full selection)\n  too long",
    );
    expect(prompt).not.toContain("x".repeat(4001));
  });

  it("review_range_failed_send_retains_notes", async () => {
    setFormat("line-by-line");
    const { client } = await mount({ chats: [chat(10, { Provider: "claude-native" })] });
    await writeNewSideRange("survive failure");
    fireEvent.click(screen.getByTestId("submit-review-button"));
    await flush();
    expect(String((client.nth("run.start", 0).params as { prompt: string }).prompt)).toContain(
      "- app.ts:2-4 (new side)\n  > const b = 20;\n  > const c = 30;\n  > const d = 40;\n  survive failure",
    );
    client.nth("run.start", 0).reject(new Error("daemon said no"));
    await flush();
    expect(screen.getByTestId("review-error")).toHaveTextContent("daemon said no");
    expect(getReviewDrafts(TASK.ID)).toHaveLength(1);
    expect(getReviewDrafts(TASK.ID)[0]).toMatchObject({ line: 2, endLine: 4, body: "survive failure" });
  });

  it("review_range_pending_send_preserves_new_notes: a successful send clears only the notes it sent", async () => {
    setFormat("line-by-line");
    const { client } = await mount({ chats: [chat(10, { Provider: "claude-native" })] });
    await writeNewSideRange("sent one");
    fireEvent.click(screen.getByTestId("submit-review-button"));
    await flush();

    // Written while run.start is still in flight.
    click("const f = 6;");
    await flush();
    await comment("written during the send");
    client.nth("run.start", 0).resolve({ runId: "run-1" });
    await flush();

    const prompt = String((client.nth("run.start", 0).params as { prompt: string }).prompt);
    expect(prompt).toContain("sent one");
    expect(prompt).not.toContain("written during the send");
    expect(getReviewDrafts(TASK.ID).map((d) => d.body)).toEqual(["written during the send"]);
    expect(screen.getByTestId("submit-review-button")).toHaveTextContent("Submit review (1)");
  });

  it("review_range_task_and_recipient_isolation: a task sends only its own notes to its own chat, and an open selection never moves tasks", async () => {
    setFormat("line-by-line");
    const OTHER: Task = { ...TASK, ID: 2, Title: "Task B" };
    addReviewDraft(OTHER.ID, { path: "app.ts", line: 1, endLine: 2, side: "new", snippet: "x\ny", body: "task B note" });
    useFocusedChatStore.getState().setFocusedChat(TASK.ID, 11);
    const chats = [chat(10, { Provider: "claude-native" }), chat(11, { Provider: "glm" })];
    const { client, rerender } = await mount({ chats });

    expect(screen.queryByText("task B note")).not.toBeInTheDocument();
    await writeNewSideRange("task A note");
    fireEvent.click(screen.getByTestId("submit-review-button"));
    await flush();
    const params = client.nth("run.start", 0).params as { taskId: number; chatId: number; whenBusy: string; prompt: string };
    expect(params).toMatchObject({ taskId: TASK.ID, chatId: 11, whenBusy: "queue" });
    expect(params.prompt).toContain("task A note");
    expect(params.prompt).not.toContain("task B note");
    client.nth("run.start", 0).resolve({ queued: true, queueItemId: 3 });
    await flush();
    expect(getReviewDrafts(TASK.ID)).toEqual([]);
    expect(getReviewDrafts(OTHER.ID).map((d) => d.body)).toEqual(["task B note"]);

    // An open composer on task A is dropped when the pane switches to task B, so it can't be saved there.
    click("const b = 20;");
    await flush();
    expect(screen.getByTestId("review-composer")).toBeInTheDocument();
    rerender(<DiffViewerPane client={client} task={OTHER} chats={chats} />);
    await flush();
    expect(screen.queryByTestId("review-composer")).not.toBeInTheDocument();
    expect(getReviewDrafts(OTHER.ID)).toHaveLength(1);
  });
});

describe("DiffViewerPane header below md", () => {
  const widthBefore = window.innerWidth;
  beforeEach(() => {
    window.localStorage.removeItem(DIFF_PREFS_STORAGE_KEY);
    window.innerWidth = 390;
  });
  afterEach(() => {
    window.innerWidth = widthBefore;
  });

  it("collapses the toggles and Refresh into one menu next to the PR action", async () => {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} />);
    await resolveFilesAndDiffs(client);

    expect(screen.getByTestId("create-pr-button")).toBeInTheDocument();
    expect(screen.queryByTestId("diff-view-toggle")).not.toBeInTheDocument();

    fireEvent.pointerDown(screen.getByTestId("diff-actions-menu"), { button: 0, ctrlKey: false });
    await waitFor(() => expect(screen.getByTestId("diff-actions-menu-content")).toBeInTheDocument());

    // A phone-width pane starts unified (side by side would leave ~140px a side); the choice is still one tap away.
    expect(screen.getByTestId("diff-menu-unified")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("diff-menu-side-by-side")).toHaveAttribute("aria-checked", "false");
    expect(screen.getByTestId("diff-container-file.txt")).toHaveAttribute("data-output-format", "line-by-line");

    fireEvent.click(screen.getByTestId("diff-menu-side-by-side"));
    await flush();
    expect(screen.getByTestId("diff-container-file.txt")).toHaveAttribute("data-output-format", "side-by-side");

    fireEvent.pointerDown(screen.getByTestId("diff-actions-menu"), { button: 0, ctrlKey: false });
    await waitFor(() => expect(screen.getByTestId("diff-menu-refresh")).toBeInTheDocument());
    expect(screen.queryByTestId("diff-menu-create-pr")).not.toBeInTheDocument();
  });
});

describe("DiffViewerPane Draft with agent", () => {
  const PROMPT =
    "Draft a Conventional Commits message for the currently staged changes (`git diff --cached`). Reply with the message only in a fenced block; do not commit.";

  async function pane(opts: { staged: boolean; chats: Chat[] }) {
    const client = new FakeWsClient();
    render(<DiffViewerPane client={client} task={TASK} chats={opts.chats} />);
    await resolveFilesAndDiffs(client, { files: [{ path: "file.txt", status: "modified", staged: opts.staged }] });
    return client;
  }

  it("draft with agent is disabled with the Nothing staged reason", async () => {
    await pane({ staged: false, chats: [chat(10, { Provider: "claude-native" })] });
    expect(screen.getByTestId("commit-draft-agent")).toBeDisabled();
    expect(screen.getByTestId("commit-draft-agent").parentElement).toHaveAttribute("data-disabled-reason", "Nothing staged");
  });

  it("draft with agent is disabled with the No agent chat to ask reason", async () => {
    await pane({ staged: true, chats: [] });
    expect(screen.getByTestId("commit-draft-agent")).toBeDisabled();
    expect(screen.getByTestId("commit-draft-agent").parentElement).toHaveAttribute("data-disabled-reason", "No agent chat to ask");
  });

  it("draft with agent sends the exact prompt once through the chat's own send path and touches nothing else", async () => {
    expect(DRAFT_COMMIT_PROMPT).toBe(PROMPT);
    window.localStorage.setItem(
      runConfigStorageKey(TASK.ID, 10),
      JSON.stringify({ baseAgentId: "3", custom: false, provider: "claude-native", permissionMode: "plan", autoAccept: false, thinkingLevel: "", model: "claude-sonnet-5-5" }),
    );
    useFocusedChatStore.getState().setFocusedChat(TASK.ID, 10);
    const client = await pane({ staged: true, chats: [chat(10, { Provider: "claude-native" })] });
    const box = screen.getByTestId("commit-message") as HTMLTextAreaElement;
    fireEvent.change(box, { target: { value: "my own words" } });
    const before = client.calls.length;

    expect(screen.getByTestId("commit-draft-agent")).toBeEnabled();
    fireEvent.click(screen.getByTestId("commit-draft-agent"));
    fireEvent.click(screen.getByTestId("commit-draft-agent"));
    await flush();

    const sent = client.calls.slice(before);
    expect(sent.map((c) => c.method)).toEqual(["run.start"]);
    // The chat's own provider/model/mode, queued when busy; nothing pinned or hidden.
    expect(sent[0]!.params).toEqual({
      taskId: TASK.ID,
      chatId: 10,
      provider: "claude-native",
      prompt: PROMPT,
      whenBusy: "queue",
      model: "claude-sonnet-5-5",
      permissionMode: "plan",
    });
    expect(box.value).toBe("my own words");
  });
});
