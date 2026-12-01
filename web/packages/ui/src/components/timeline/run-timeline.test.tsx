import { act } from "react";
import { cleanup, fireEvent, render, renderHook, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { assistantMarkdown } from "@/components/timeline/timeline-text";
import { RunTimeline } from "@/components/timeline/run-timeline";
import { TimelineRow } from "@/components/timeline/timeline-row";
import { FOLLOW_THRESHOLD_PX, useAutoFollow } from "@/components/timeline/use-auto-follow";
import { buildTimeline, useRunTimeline, type RunEntry, type TimelineItem } from "@/hooks/use-run-timeline";
import { FakeWsClient } from "@/test/fake-ws-client";
import type { RunLogEvent, RunLogsResult, RunSummary } from "@/lib/types";

function run(events: RunLogEvent[], overrides: Partial<RunEntry> = {}): RunEntry {
  return {
    id: "run-1",
    provider: "claude-native",
    prompt: "do the thing",
    status: "done",
    startedAt: "2024-01-01T00:00:00Z",
    finishedAt: "2024-01-01T00:00:02Z",
    items: buildTimeline(events),
    permissionMode: "", autoAccept: false,
    thinkingLevel: "",
    ...overrides,
  };
}

describe("RunTimeline stop reason", () => {
  it("labels a max_turn_requests run as a hit tool-turn limit warning", () => {
    render(
      <ul>
        <RunTimeline run={run([{ type: "chunk", text: "x" }], { stopReason: "max_turn_requests" })} />
      </ul>,
    );
    const el = screen.getByTestId("run-stop-reason");
    expect(el.getAttribute("data-tone")).toBe("warning");
    expect(el.textContent).toBe("Hit the tool-turn limit");
  });

  it("shows other stop reasons as Ended and names a cancel", () => {
    const { unmount } = render(
      <ul>
        <RunTimeline run={run([{ type: "chunk", text: "x" }], { stopReason: "whatever" })} />
      </ul>,
    );
    const el = screen.getByTestId("run-stop-reason");
    expect(el.textContent).toBe("Ended: whatever");
    expect(el.getAttribute("data-tone")).toBe("neutral");
    unmount();
    render(
      <ul>
        <RunTimeline run={run([{ type: "chunk", text: "x" }], { stopReason: "cancelled" })} />
      </ul>,
    );
    expect(screen.getByTestId("run-stop-reason").textContent).toBe("Stopped by you");
  });

  it("hides the normal end_turn stop reason", () => {
    render(
      <ul>
        <RunTimeline run={run([{ type: "chunk", text: "x" }], { stopReason: "end_turn" })} />
      </ul>,
    );
    expect(screen.queryByTestId("run-stop-reason")).not.toBeInTheDocument();
  });
});

describe("RunTimeline", () => {
  it("renders each event kind as its own row", () => {
    render(
      <ul>
        <RunTimeline
          run={run([
            { type: "user_message", text: "my turn" },
            { type: "thinking", text: "reasoning" },
            { type: "chunk", text: "the answer" },
            { type: "tool_call", toolCallId: "t1", toolName: "Bash", title: "go test", status: "success" },
            { type: "todo_list" },
          ])}
        />
      </ul>,
    );

    expect(screen.getByTestId("timeline-user")).toHaveTextContent("my turn");
    expect(screen.getByTestId("timeline-thinking")).toHaveTextContent("reasoning");
    expect(screen.getByTestId("timeline-assistant")).toHaveTextContent("the answer");
    expect(screen.getByTestId("timeline-tool-call")).toHaveTextContent("Bash");
    expect(screen.getByTestId("timeline-unknown")).toHaveTextContent("todo_list");
  });

  it("a finished run shows model and duration and no \"done\"", () => {
    const { rerender } = render(
      <ul>
        <RunTimeline
          run={run([], {
            model: "claude-sonnet-4-5",
            usage: { inputTokens: 12345, outputTokens: 1234, costUsd: 0.032, source: "claude_result" },
          })}
          modelLabels={{ "claude-native/claude-sonnet-4-5": "Sonnet 4.5" }}
        />
      </ul>,
    );
    const footer = screen.getByTestId("run-footer");
    expect(within(footer).getByTestId("run-model")).toHaveTextContent("Sonnet 4.5");
    expect(within(footer).getByTestId("run-elapsed")).toHaveTextContent("2s");
    expect(footer.textContent).not.toContain("done");
    expect(footer.textContent).not.toContain("claude-native");
    // No stop-reason segment on a normal finish.
    expect(within(footer).queryByTestId("run-stop-reason")).not.toBeInTheDocument();

    // With no catalog and no model reported, the fallback is the raw
    // provider id humanised through the same pipeline -- still a label.
    rerender(
      <ul>
        <RunTimeline run={run([])} />
      </ul>,
    );
    expect(screen.getByTestId("run-model")).toHaveTextContent("claude-native");
  });

  it("a running run shows no footer state in the transcript (it lives under the composer)", () => {
    render(
      <ul>
        <RunTimeline run={run([], { status: "running", finishedAt: undefined })} />
      </ul>,
    );
    expect(screen.queryByTestId("run-footer")).toBeNull();
    expect(screen.queryByTestId("run-meta")).toBeNull();
    expect(screen.queryByText(/^Working…$/)).toBeNull();
    expect(screen.queryByTestId("run-working-elapsed")).toBeNull();
  });

  it("a running run blocked on a permission shows no footer state either", () => {
    render(
      <ul>
        <RunTimeline
          run={run([], {
            status: "running",
            finishedAt: undefined,
            pendingPermission: { requestId: "r1", summary: "run Bash", options: [{ id: "allow", label: "Allow", kind: "allow_once" }] },
          })}
        />
      </ul>,
    );
    expect(screen.queryByTestId("run-footer")).toBeNull();
    expect(screen.queryByText(/Waiting for you/)).toBeNull();
  });

  it.each([
    ["human", "You approved"],
    ["auto_accept", "Auto-accepted"],
    ["auto_safe", "Auto-approved (legacy)"],
    ["timeout", "Timed out"],
  ] as const)("renders a resolved permission's reason %s as %s", (reason, label) => {
    render(
      <ul>
        <RunTimeline run={run([{ type: "permission_resolved", requestId: "r1", optionId: "allow-1", reason }])} />
      </ul>,
    );

    expect(screen.getByTestId("timeline-permission")).toHaveTextContent(label);
  });

  it("a run whose history is a skeleton shows the note above the transcript", () => {
    render(
      <ul>
        <RunTimeline
          // The trailing chunk carries the daemon's omission marker (U+2026), so this skeleton really is trimmed.
          run={run([{ type: "chunk", text: "the trimmed answer" }, { type: "chunk", text: "\n…[8192 bytes omitted]…\n" }], { history: { source: "skeleton", reason: "rebuild_not_requested", canLoadFull: true } })}
          onLoadFullHistory={vi.fn()}
        />
      </ul>,
    );
    const note = screen.getByTestId("history-source-note");
    const list = screen.getByTestId("run-timeline");
    expect(note.textContent).toContain("Showing a summary: large tool output was trimmed.");
    expect(screen.getByTestId("history-load-full")).toBeTruthy();
    // The note explains the list, so it sits above it in the answer column.
    expect(note.compareDocumentPosition(list) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("a run with a full history shows no note", () => {
    render(
      <ul>
        <RunTimeline run={run([{ type: "chunk", text: "x" }], { history: { source: "full" } })} />
      </ul>,
    );
    expect(screen.queryByTestId("history-source-note")).toBeNull();
  });

  it("a person's Deny reads You denied, from the request's own option kinds (replayed log)", () => {
    const request = {
      type: "permission_request",
      requestId: "r1",
      summary: "run Bash",
      options: [
        { id: "allow", label: "Allow", kind: "allow_once" },
        { id: "deny", label: "Deny", kind: "reject_once" },
      ],
    };
    const { unmount } = render(
      <ul>
        <RunTimeline run={run([request, { type: "permission_resolved", requestId: "r1", optionId: "deny", reason: "human" }])} />
      </ul>,
    );
    expect(screen.getByTestId("timeline-permission")).toHaveTextContent("You denied");
    expect(screen.getByTestId("timeline-permission")).not.toHaveTextContent("You approved");
    unmount();
    render(
      <ul>
        <RunTimeline run={run([request, { type: "permission_resolved", requestId: "r1", optionId: "allow", reason: "human" }])} />
      </ul>,
    );
    expect(screen.getByTestId("timeline-permission")).toHaveTextContent("You approved");
  });

  it("renders a resolved permission with no reason (an older server payload) without crashing, and no reason label", () => {
    expect(() =>
      render(
        <ul>
          <RunTimeline run={run([{ type: "permission_resolved", requestId: "r1", optionId: "allow-1" }])} />
        </ul>,
      ),
    ).not.toThrow();

    const row = screen.getByTestId("timeline-permission");
    expect(row).toHaveTextContent("Permission resolved");
    expect(row).not.toHaveTextContent("You approved");
    expect(row).not.toHaveTextContent("Auto-approved");
    expect(row).not.toHaveTextContent("Timed out");
  });

  it("renders a resolved permission with a reason this build has never heard of as Resolved, never the raw text", () => {
    expect(() =>
      render(
        <ul>
          <RunTimeline
            run={run([{ type: "permission_resolved", requestId: "r1", optionId: "allow-1", reason: "some_future_reason" }])}
          />
        </ul>,
      ),
    ).not.toThrow();

    const row = screen.getByTestId("timeline-permission");
    expect(row).toHaveTextContent("Permission resolved");
    expect(row).toHaveTextContent("Resolved");
    expect(row).not.toHaveTextContent("some_future_reason");
    expect(row).not.toHaveTextContent("You approved");
    expect(row).not.toHaveTextContent("Auto-approved");
    expect(row).not.toHaveTextContent("Timed out");
  });

  it("renders assistant markdown as HTML, with a fenced block becoming pre > code", () => {
    render(
      <ul>
        <RunTimeline run={run([{ type: "chunk", text: "# Heading\n\n```go\nfmt.Println(1)\n```\n" }])} />
      </ul>,
    );

    const md = screen.getByTestId("timeline-markdown");
    expect(within(md).getByRole("heading", { level: 1 })).toHaveTextContent("Heading");
    const code = md.querySelector("pre > code");
    expect(code).not.toBeNull();
    expect(code).toHaveTextContent("fmt.Println(1)");
  });

  it("collapses reasoning by default", () => {
    render(
      <ul>
        <RunTimeline run={run([{ type: "thinking", text: "reasoning" }])} />
      </ul>,
    );
    const details = screen.getByTestId("timeline-thinking").querySelector("details");
    expect(details).not.toBeNull();
    expect(details).not.toHaveAttribute("open");
  });

  it("does not throw on an unknown event type and still renders the rows around it", () => {
    expect(() =>
      render(
        <ul>
          <RunTimeline
            run={run([{ type: "chunk", text: "before" }, { type: "from_the_future" }, { type: "chunk", text: "after" }])}
          />
        </ul>,
      ),
    ).not.toThrow();

    expect(screen.getAllByTestId("timeline-assistant")).toHaveLength(2);
    expect(screen.getByTestId("timeline-unknown")).toBeInTheDocument();
  });

  it("the relative time carries the absolute time as its title", () => {
    const finished = new Date(Date.now() - 2 * 60 * 60 * 1000);
    render(
      <ul>
        <RunTimeline run={run([], { startedAt: "2024-01-01T00:00:00Z", finishedAt: finished.toISOString() })} />
      </ul>,
    );
    const age = screen.getByTestId("run-age");
    expect(age).toHaveTextContent("2h ago");
    expect(age.getAttribute("title")).toBe(finished.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" }));
    // A fresh finish (< 1 min old) shows no age segment at all.
    cleanup();
    render(
      <ul>
        <RunTimeline run={run([], { startedAt: "2024-01-01T00:00:00Z", finishedAt: new Date().toISOString() })} />
      </ul>,
    );
    expect(screen.queryByTestId("run-age")).not.toBeInTheDocument();
  });

  function stubClipboard() {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    return writeText;
  }

  async function openCopyMenu() {
    const trigger = screen.getByTestId("run-copy-button");
    trigger.focus();
    fireEvent.keyDown(trigger, { key: "Enter" });
    return screen.findByTestId("run-copy-menu");
  }

  it("the open Copy menu exposes aria-expanded on its trigger, which keeps the bar visible", async () => {
    render(
      <ul>
        <RunTimeline run={run([{ type: "chunk", text: "the answer" }])} onRerun={() => {}} />
      </ul>,
    );
    await openCopyMenu();
    expect(screen.getByTestId("run-copy-button")).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("run-actions").className).toContain("has-[[aria-expanded=true]]:opacity-100");
  });

  it("shows the turn's elapsed time and copies the turn as plain text", async () => {
    const writeText = stubClipboard();

    render(
      <ul>
        <RunTimeline run={run([{ type: "chunk", text: "the answer" }])} />
      </ul>,
    );

    expect(screen.getByTestId("run-elapsed")).toHaveTextContent("2s");
    expect(screen.getByTestId("run-elapsed").getAttribute("title")).toBe("2.0 s");

    await openCopyMenu();
    await act(async () => {
      fireEvent.click(screen.getByRole("menuitem", { name: "Copy full turn (plain text)" }));
    });

    expect(writeText).toHaveBeenCalledWith("> do the thing\n\nthe answer\n");
    expect(screen.getByTestId("run-copy-button")).toHaveAttribute("aria-label", "Copy");
  });

  it("Copy menu: answer as Markdown copies only the assistant text; full turn copies the plain-text turn", async () => {
    const writeText = stubClipboard();
    render(
      <ul>
        <RunTimeline
          run={run([
            { type: "thinking", text: "hmm" },
            { type: "chunk", text: "# First" },
            { type: "tool_call", toolCallId: "t1", toolName: "Bash", title: "ls", status: "success" },
            { type: "chunk", text: "second" },
          ])}
        />
      </ul>,
    );

    await openCopyMenu();
    await act(async () => {
      fireEvent.click(screen.getByTestId("run-copy-answer"));
    });
    expect(writeText).toHaveBeenLastCalledWith("# First\n\nsecond");

    await openCopyMenu();
    await act(async () => {
      fireEvent.click(screen.getByTestId("run-copy-turn"));
    });
    expect(writeText.mock.lastCall?.[0]).toMatch(/^> do the thing\n\n\[thinking\] hmm/);
  });

  it("omits Copy answer when the run has no assistant text", async () => {
    stubClipboard();
    render(
      <ul>
        <RunTimeline run={run([{ type: "thinking", text: "hmm" }])} />
      </ul>,
    );
    await openCopyMenu();
    expect(screen.queryByTestId("run-copy-answer")).toBeNull();
    expect(screen.getByTestId("run-copy-turn")).toBeInTheDocument();
  });

  it("the user prompt bar offers Copy and Edit & resend; Edit calls onEditPrompt with the run", async () => {
    const writeText = stubClipboard();
    const onEditPrompt = vi.fn();
    const r = run([{ type: "chunk", text: "x" }]);
    const { rerender } = render(
      <ul>
        <RunTimeline run={r} onEditPrompt={onEditPrompt} />
      </ul>,
    );

    const bar = screen.getByTestId("run-prompt-actions");
    expect(bar.className).toContain("group-hover/prompt:opacity-100");
    expect(within(bar).getByRole("button", { name: "Edit & resend" })).toBeInTheDocument();
    await act(async () => {
      fireEvent.click(screen.getByTestId("run-prompt-copy"));
    });
    expect(writeText).toHaveBeenCalledWith("do the thing");

    fireEvent.click(screen.getByTestId("run-prompt-edit"));
    expect(onEditPrompt).toHaveBeenCalledWith(r);

    rerender(
      <ul>
        <RunTimeline run={r} />
      </ul>,
    );
    expect(screen.queryByTestId("run-prompt-edit")).toBeNull();
    expect(screen.getByTestId("run-prompt-copy")).toBeInTheDocument();
  });

  it("the prompt bar offers Edit & retry; a click calls onRetryPrompt with the run", () => {
    const onRetryPrompt = vi.fn();
    const r = run([{ type: "chunk", text: "x" }]);
    const { rerender } = render(
      <ul>
        <RunTimeline run={r} onRetryPrompt={onRetryPrompt} />
      </ul>,
    );
    fireEvent.click(screen.getByTestId("run-prompt-retry"));
    expect(onRetryPrompt).toHaveBeenCalledWith(r);

    rerender(
      <ul>
        <RunTimeline run={r} />
      </ul>,
    );
    expect(screen.queryByTestId("run-prompt-retry")).toBeNull();
  });

  it("Edit & retry is hidden while the run is running and on a child_event row", () => {
    const onRetryPrompt = vi.fn();
    const { rerender } = render(
      <ul>
        <RunTimeline run={run([{ type: "chunk", text: "x" }], { status: "running" })} onRetryPrompt={onRetryPrompt} />
      </ul>,
    );
    expect(screen.queryByTestId("run-prompt-retry")).toBeNull();
    rerender(
      <ul>
        <RunTimeline run={run([], { origin: "child_event" })} onRetryPrompt={onRetryPrompt} />
      </ul>,
    );
    expect(screen.queryByTestId("run-prompt-retry")).toBeNull();
  });

  it("a needs-continue disposition shows the not-finished warning and Continue, even for a cap this client does not know", () => {
    const onContinue = vi.fn();
    const r = run([{ type: "chunk", text: "x" }], { stopReason: "budget_exceeded", disposition: "needs-continue" });
    render(
      <ul>
        <RunTimeline run={r} isLatest onContinue={onContinue} />
      </ul>,
    );
    expect(screen.getByTestId("run-stop-reason")).toHaveTextContent("Stopped at the budget limit · not finished");
    expect(screen.getByTestId("run-meta")).toHaveAttribute("data-disposition", "needs-continue");
    expect(screen.getByTestId("run-meta")).toHaveAttribute("data-status", "done");
    fireEvent.click(screen.getByTestId("run-continue"));
    expect(onContinue).toHaveBeenCalledWith(r);
  });

  it("Continue appears on the latest max_tokens run and calls onContinue", () => {
    const onContinue = vi.fn();
    const r = run([{ type: "chunk", text: "x" }], { stopReason: "max_tokens" });
    const { rerender } = render(
      <ul>
        <RunTimeline run={r} isLatest onContinue={onContinue} />
      </ul>,
    );
    fireEvent.click(screen.getByTestId("run-continue"));
    expect(onContinue).toHaveBeenCalledWith(r);

    // Not the latest run, or no handler -- the button disappears.
    rerender(
      <ul>
        <RunTimeline run={r} isLatest={false} onContinue={onContinue} />
      </ul>,
    );
    expect(screen.queryByTestId("run-continue")).not.toBeInTheDocument();
    rerender(
      <ul>
        <RunTimeline run={r} isLatest />
      </ul>,
    );
    expect(screen.queryByTestId("run-continue")).not.toBeInTheDocument();
  });

  it("Continue and Retry are hidden on an older run", () => {
    render(
      <ul>
        <RunTimeline run={run([], { stopReason: "max_tokens" })} isLatest={false} onContinue={() => {}} />
      </ul>,
    );
    expect(screen.queryByTestId("run-continue")).not.toBeInTheDocument();
    cleanup();
    render(
      <ul>
        <RunTimeline run={run([], { status: "error", err: "boom" })} isLatest={false} onRerun={() => {}} />
      </ul>,
    );
    expect(screen.queryByTestId("run-retry")).not.toBeInTheDocument();
  });

  it("Retry on a failed latest run calls onRerun", () => {
    const onRerun = vi.fn();
    const r = run([], { status: "error", err: "boom" });
    render(
      <ul>
        <RunTimeline run={r} isLatest onRerun={onRerun} />
      </ul>,
    );
    fireEvent.click(screen.getByTestId("run-retry"));
    expect(onRerun).toHaveBeenCalledWith(r);
  });

  it("finished runs offer Re-run; a running run does not", () => {
    const onRerun = vi.fn();
    for (const status of ["done", "error", "stopped"] as const) {
      const r = run([], { status });
      const { unmount } = render(
        <ul>
          <RunTimeline run={r} onRerun={onRerun} />
        </ul>,
      );
      fireEvent.click(screen.getByTestId("run-rerun"));
      expect(onRerun).toHaveBeenLastCalledWith(r);
      unmount();
    }
    const { unmount } = render(
      <ul>
        <RunTimeline run={run([], { status: "running" })} onRerun={onRerun} />
      </ul>,
    );
    expect(screen.queryByTestId("run-rerun")).toBeNull();
    // The footer (and its hover action bar with it) shows nothing while the run is live.
    expect(screen.queryByTestId("run-copy-button")).toBeNull();
    unmount();
    render(
      <ul>
        <RunTimeline run={run([])} />
      </ul>,
    );
    expect(screen.queryByTestId("run-rerun")).toBeNull();
  });

  it("Re-run hides on a human-action failure (a person must act first), stays for every other error and for done runs", () => {
    const onRerun = vi.fn();
    for (const failureKind of ["context_window_exceeded", "session_budget_exceeded", "too_many_denials", "account_blocked"]) {
      const { unmount } = render(
        <ul>
          <RunTimeline run={run([], { status: "error", err: "boom", failureKind })} onRerun={onRerun} />
        </ul>,
      );
      expect(screen.queryByTestId("run-rerun")).toBeNull();
      unmount();
    }
    // After a sign-in or a model change, re-running the same prompt is exactly what the user wants.
    for (const failureKind of ["auth_expired", "model_not_in_plan", "transient_429", undefined]) {
      const { unmount } = render(
        <ul>
          <RunTimeline run={run([], { status: "error", err: "boom", failureKind })} onRerun={onRerun} />
        </ul>,
      );
      expect(screen.getByTestId("run-rerun")).toBeInTheDocument();
      unmount();
    }
    const { unmount } = render(
      <ul>
        <RunTimeline run={run([], { status: "done", failureKind: "context_window_exceeded" })} onRerun={onRerun} />
      </ul>,
    );
    expect(screen.getByTestId("run-rerun")).toBeInTheDocument();
    unmount();
  });

  it("only a done turn offers Fork from here; running, failed and prop-less turns do not", () => {
    const onFork = vi.fn();
    const done = run([], { status: "done" });
    const { unmount } = render(
      <ul>
        <RunTimeline run={done} onFork={onFork} />
      </ul>,
    );
    fireEvent.click(screen.getByTestId("run-fork"));
    expect(onFork).toHaveBeenCalledWith(done);
    unmount();
    for (const status of ["running", "error", "stopped"] as const) {
      const view = render(
        <ul>
          <RunTimeline run={run([], status === "error" ? { status, err: "boom" } : { status })} onFork={onFork} />
        </ul>,
      );
      expect(screen.queryByTestId("run-fork")).toBeNull();
      view.unmount();
    }
    render(
      <ul>
        <RunTimeline run={run([])} />
      </ul>,
    );
    expect(screen.queryByTestId("run-fork")).toBeNull();
  });

  it("undo_files_only_on_done_turn", () => {
    const onUndoFiles = vi.fn();
    const done = run([], { status: "done" });
    const { unmount } = render(
      <ul>
        <RunTimeline run={done} onUndoFiles={onUndoFiles} />
      </ul>,
    );
    fireEvent.click(screen.getByTestId("run-undo-files"));
    expect(onUndoFiles).toHaveBeenCalledWith(done);
    unmount();
    for (const status of ["running", "error", "stopped"] as const) {
      const view = render(
        <ul>
          <RunTimeline run={run([], status === "error" ? { status, err: "boom" } : { status })} onUndoFiles={onUndoFiles} />
        </ul>,
      );
      expect(screen.queryByTestId("run-undo-files")).toBeNull();
      view.unmount();
    }
    render(
      <ul>
        <RunTimeline run={run([], { status: "done" })} />
      </ul>,
    );
    expect(screen.queryByTestId("run-undo-files")).toBeNull();
  });

  it("assistantMarkdown joins assistant text items with a blank line and ignores tools and thinking", () => {
    const items = buildTimeline([
      { type: "thinking", text: "hmm" },
      { type: "chunk", text: "one" },
      { type: "tool_call", toolCallId: "t1", toolName: "Bash", title: "ls", status: "success" },
      { type: "chunk", text: "two\n" },
      { type: "from_the_future" },
    ]);
    expect(assistantMarkdown(items)).toBe("one\n\ntwo");
    expect(assistantMarkdown([])).toBe("");
  });
});

describe("RunTimeline borderless chrome", () => {
  /**
   * Allow-list: semantic borders that legitimately stay inside a message --
   * markdown tables/blockquotes (rendered under `.markdown`, timeline-markdown.tsx),
   * the expanded tool-call frame (tool-call-card.tsx: the border exists only while
   * the card is open, framing its detail body), and the shared Button primitive
   * (`border-transparent` is invisible; the retry button's outline variant is an
   * actionable control, not message chrome).
   */
  function borderOffenders(root: HTMLElement): string[] {
    const offenders: string[] = [];
    for (const el of root.querySelectorAll("*")) {
      // Radix `asChild` triggers overwrite data-slot, so the action-bar buttons (the same Button primitive) read as these.
      if (el.closest("[data-slot='button'], [data-slot='tooltip-trigger'], [data-slot='dropdown-menu-trigger']")) continue;
      if (el.closest(".markdown, [data-testid='timeline-assistant'], [data-testid='timeline-tool-call']")) continue;
      const tokens = (el.getAttribute("class") ?? "").split(/\s+/);
      if (tokens.some((t) => /^(border|divide)(-|$)/.test(t))) offenders.push(`${el.tagName} ${el.getAttribute("class")}`);
    }
    return offenders;
  }

  const richEvents: RunLogEvent[] = [
    { type: "thinking", text: "reasoning" },
    { type: "chunk", text: "# Title\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n> quote\n\n```go\nfmt.Println()\n```" },
    { type: "tool_call", toolCallId: "t1", toolName: "Bash", title: "go test", status: "success", input: { command: "go test" }, result: "ok" },
    { type: "tool_call", toolCallId: "t2", toolName: "Read", title: "a.go", status: "success", input: { file_path: "/w/a.go" }, result: "package a" },
    { type: "tool_call", toolCallId: "t3", toolName: "Edit", title: "b.go", status: "failure", input: { file_path: "/w/b.go", old_string: "x", new_string: "y" } },
    { type: "tool_call", toolCallId: "t4", toolName: "Mystery", title: "huh", status: "running", input: { a: 1 }, result: "r" },
    { type: "permission_resolved", requestId: "r1", optionId: "allow-1" },
    { type: "todo_list" },
    { type: "raw", kind: "plan", payload: { a: 1 } },
  ];

  for (const level of ["detailed", "overview"] as const) {
    it(`run entry carries no border or divide classes in ${level} level`, () => {
      render(
        <ul>
          <RunTimeline
            detailLevel={level}
            run={run(richEvents, {
              err: "boom",
              usage: { inputTokens: 1, outputTokens: 2, costUsd: 0.01, source: "claude_result" },
              model: "claude-opus-5-5",
              stopReason: "max_turn_requests",
            })}
          />
        </ul>,
      );
      // Expand everything so the detail bodies are swept too.
      for (const btn of [...screen.queryAllByTestId("tool-group-toggle")]) fireEvent.click(btn);
      for (const btn of [...screen.queryAllByTestId("tool-call-toggle")]) fireEvent.click(btn);
      for (const d of document.querySelectorAll("details")) d.setAttribute("open", "");

      expect(borderOffenders(screen.getByTestId("run-entry"))).toEqual([]);
    });
  }

  it("run footer is dimmed when finished and full strength when errored; absent while running", () => {
    const dimmed = (status: RunEntry["status"]) => {
      const { unmount } = render(
        <ul>
          <RunTimeline run={run([], { status })} />
        </ul>,
      );
      expect(screen.getByTestId("run-meta")).toHaveAttribute("data-status", status);
      const cls = screen.getByTestId("run-meta").className;
      unmount();
      return cls.split(/\s+/);
    };
    const done = dimmed("done");
    expect(done).toContain("opacity-70");
    expect(done).toContain("group-hover/answer:opacity-100");
    expect(done).toContain("group-has-[:focus-visible]/answer:opacity-100");
    for (const status of ["error", "stopped"] as const) {
      expect(dimmed(status)).not.toContain("opacity-70");
    }
    // A live run has no footer at all (its state lives under the composer).
    const { unmount } = render(
      <ul>
        <RunTimeline run={run([], { status: "running", finishedAt: undefined })} />
      </ul>,
    );
    expect(screen.queryByTestId("run-meta")).toBeNull();
    unmount();
  });
});

describe("TimelineRow memoization", () => {
  /**
   * A render probe that doesn't require touching the component under
   * test: TimelineRow reads `item.text` while rendering an assistant row,
   * and memo's shallow prop compare only looks at the `item` *reference*,
   * never its properties. So counting getter hits counts renders exactly.
   */
  function probeItem(id: string, text: string): { item: TimelineItem; renders: () => number } {
    let reads = 0;
    const item = {
      kind: "assistant" as const,
      id,
      get text() {
        reads += 1;
        return text;
      },
    };
    return { item, renders: () => reads };
  }

  it("does not re-render an earlier row when a chunk appends a new one", () => {
    const first = probeItem("assistant-0", "one");
    const second = probeItem("assistant-1", "two");

    function List({ items }: { items: TimelineItem[] }) {
      return (
        <ul>
          {items.map((item) => (
            <TimelineRow key={item.id} item={item} />
          ))}
        </ul>
      );
    }

    const { rerender } = render(<List items={[first.item]} />);
    expect(first.renders()).toBe(1);

    // Append a second row, passing the *same* object for the first --
    // exactly what appendTimelineEvent produces (see timeline-model.test).
    rerender(<List items={[first.item, second.item]} />);

    expect(second.renders()).toBe(1);
    expect(first.renders()).toBe(1); // memo bailed out
  });

  it("does re-render a row whose item object actually changed", () => {
    const first = probeItem("assistant-0", "one");
    const { rerender } = render(<TimelineRow item={first.item} />);
    expect(first.renders()).toBe(1);

    const changed = probeItem("assistant-0", "one and more");
    rerender(<TimelineRow item={changed.item} />);
    expect(changed.renders()).toBe(1);
  });
});

describe("RunTimeline memoization", () => {
  /** Same render-probe technique as TimelineRow's memo test above, one level up: RunTimeline reads `run.prompt` unconditionally while rendering, so counting getter hits counts renders exactly. */
  function probeRun(id: string, items: TimelineItem[]): { run: RunEntry; renders: () => number } {
    let reads = 0;
    const runEntry = {
      id,
      provider: "claude-native" as const,
      status: "done" as const,
      startedAt: "2024-01-01T00:00:00Z",
      get prompt() {
        reads += 1;
        return "do the thing";
      },
      items,
    };
    return { run: runEntry as RunEntry, renders: () => reads };
  }

  it("does not recompute an untouched run's timeline when a sibling run's items change", () => {
    const other = probeRun("run-other", buildTimeline([{ type: "chunk", text: "unrelated" }]));
    const active = probeRun("run-active", buildTimeline([{ type: "chunk", text: "a" }]));

    function List({ runs }: { runs: RunEntry[] }) {
      return (
        <ul>
          {runs.map((r) => (
            <RunTimeline key={r.id} run={r} />
          ))}
        </ul>
      );
    }

    const { rerender } = render(<List runs={[other.run, active.run]} />);
    expect(other.renders()).toBe(1);

    // Simulate use-run-timeline.ts's appendEvent: only the touched run gets
    // a new object, exactly as `{ ...r, items }` does there.
    const updatedActive = { ...active.run, items: buildTimeline([{ type: "chunk", text: "ab" }]) };
    rerender(<List runs={[other.run, updatedActive]} />);

    expect(other.renders()).toBe(1); // still 1 -- RunTimeline's own memo bailed
  });
});

describe("useAutoFollow", () => {
  function Harness({ revision }: { revision: number }) {
    const follow = useAutoFollow<HTMLDivElement>(revision);
    return (
      <>
        <div ref={follow.ref} onScroll={follow.onScroll} data-testid="scroller" data-following={follow.following} />
        {!follow.following && (
          <button type="button" data-testid="jump" onClick={follow.jumpToLatest}>
            Jump to latest
          </button>
        )}
      </>
    );
  }

  /** jsdom has no layout, so the scroll geometry is stubbed directly. */
  function stub(el: HTMLElement, { scrollHeight, clientHeight }: { scrollHeight: number; clientHeight: number }): void {
    Object.defineProperty(el, "scrollHeight", { value: scrollHeight, configurable: true });
    Object.defineProperty(el, "clientHeight", { value: clientHeight, configurable: true });
  }

  it("sticks to the bottom while streaming, releases on a scroll up, and re-follows on jump", () => {
    const { rerender } = render(<Harness revision={0} />);
    const el = screen.getByTestId("scroller");
    stub(el, { scrollHeight: 1000, clientHeight: 400 });

    // New content while following pins the view to the tail.
    rerender(<Harness revision={1} />);
    expect(el.scrollTop).toBe(1000);
    expect(el).toHaveAttribute("data-following", "true");
    expect(screen.queryByTestId("jump")).not.toBeInTheDocument();

    // The user scrolls up; the jump affordance appears.
    el.scrollTop = 100;
    fireEvent.scroll(el);
    expect(el).toHaveAttribute("data-following", "false");
    expect(screen.getByTestId("jump")).toBeInTheDocument();

    // Further content must not move them.
    stub(el, { scrollHeight: 1400, clientHeight: 400 });
    rerender(<Harness revision={2} />);
    expect(el.scrollTop).toBe(100);

    fireEvent.click(screen.getByTestId("jump"));
    expect(el.scrollTop).toBe(1400);
    expect(el).toHaveAttribute("data-following", "true");
  });

  it("treats a near-bottom position within the threshold as still following", () => {
    render(<Harness revision={0} />);
    const el = screen.getByTestId("scroller");
    stub(el, { scrollHeight: 1000, clientHeight: 400 });

    el.scrollTop = 600 - FOLLOW_THRESHOLD_PX;
    fireEvent.scroll(el);
    expect(el).toHaveAttribute("data-following", "true");

    el.scrollTop = 600 - FOLLOW_THRESHOLD_PX - 1;
    fireEvent.scroll(el);
    expect(el).toHaveAttribute("data-following", "false");
  });
});

describe("useRunTimeline mcpServers", () => {
  function summary(overrides: Partial<RunSummary> = {}): RunSummary {
    return {
      ID: "run-1",
      TaskID: 1,
      ChatID: 10,
      Provider: "claude-native",
      Prompt: "do the thing",
      Status: "done",
      StartedAt: "2024-01-01T00:00:00Z",
      FinishedAt: "2024-01-01T00:00:05Z",
      StopReason: "end_turn",
      Err: "",
      PermissionMode: "",
      AutoAccept: false,
      ThinkingLevel: "",
      ...overrides,
    };
  }

  it("RunEntry.origin is carried from run.list's lowercase origin key", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));
    client.nth("run.list", 0).resolve([summary({ origin: "child_event" }), summary({ ID: "run-2" })]);
    await act(async () => {});
    expect(result.current.runs?.map((r) => r.origin)).toEqual(["child_event", undefined]);
  });

  it("RunEntry.mcpServers folded from run.logs backfill", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));

    client.nth("run.list", 0).resolve([summary()]);
    await act(async () => {});
    await act(async () => {
      client.nth("run.logs", 0).resolve({
        runId: "run-1",
        status: "done",
        stopReason: "end_turn",
        events: [
          { type: "mcp_servers", mcpServers: [{ name: "a", transport: "stdio", status: "dropped", reason: "command_not_found" }] },
          { type: "mcp_servers", mcpServers: [{ name: "a", transport: "stdio", status: "active" }] },
        ],
      } satisfies RunLogsResult);
    });

    // Latest of the two events wins, never an accumulation.
    await waitFor(() => expect(result.current.runs?.[0]?.mcpServers).toEqual([{ name: "a", transport: "stdio", status: "active" }]));
  });

  it("RunEntry.mcpServers updated live from the run.attach stream, latest wins", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));

    client.nth("run.list", 0).resolve([summary({ Status: "running", FinishedAt: null })]);
    await act(async () => {});
    await act(async () => {
      client.emit("run.attach", 0, "mcp_servers", {
        mcpServers: [
          { name: "github", transport: "stdio", status: "failed", reason: "command_not_found" },
          { name: "search", transport: "http", status: "active" },
        ],
      });
    });
    expect(result.current.runs?.[0]?.mcpServers).toEqual([
      { name: "github", transport: "stdio", status: "failed", reason: "command_not_found" },
      { name: "search", transport: "http", status: "active" },
    ]);

    await act(async () => {
      client.emit("run.attach", 0, "mcp_servers", { mcpServers: [{ name: "search", transport: "http", status: "active" }] });
    });
    expect(result.current.runs?.[0]?.mcpServers).toEqual([{ name: "search", transport: "http", status: "active" }]);
  });

  it("a dropped config/command raw update bumps configRevision without adding a row; other benign updates do not", async () => {
    const client = new FakeWsClient();
    const { result } = renderHook(() => useRunTimeline(client, 1, 10));

    client.nth("run.list", 0).resolve([summary({ Status: "running", FinishedAt: null })]);
    await act(async () => {});
    await act(async () => {
      client.emit("run.attach", 0, "raw", { kind: "available_commands_update", payload: {} });
    });
    expect(result.current.runs?.[0]?.items).toEqual([]);
    expect(result.current.runs?.[0]?.configRevision).toBe(1);
    await act(async () => {
      client.emit("run.attach", 0, "raw", { kind: "config_option_update", payload: {} });
    });
    expect(result.current.runs?.[0]?.configRevision).toBe(2);
    await act(async () => {
      client.emit("run.attach", 0, "raw", { kind: "session_info_update", payload: {} });
    });
    expect(result.current.runs?.[0]?.configRevision).toBe(2);
    expect(result.current.runs?.[0]?.items).toEqual([]);
  });
});

describe("RunTimeline model segment title", () => {
  it("keeps the exact requested model id one hover away (ADR-0025)", () => {
    render(
      <ul>
        <RunTimeline run={run([], { model: "claude-opus-5-5" })} modelLabels={{ "claude-native/claude-opus-5-5": "Opus 5.5" }} />
      </ul>,
    );
    const model = screen.getByTestId("run-model");
    expect(model).toHaveTextContent("Opus 5.5");
    expect(model).toHaveAttribute("title", "Requested model: claude-opus-5-5");
  });

  it("falls back to the reported model id for a default run", () => {
    render(
      <ul>
        <RunTimeline run={run([], { usage: { model: "claude-sonnet-4-5-20250929", source: "claude_result" } })} />
      </ul>,
    );
    const model = screen.getByTestId("run-model");
    expect(model).toHaveTextContent("Sonnet 4.5");
    expect(model).toHaveAttribute("title", "Reported model: claude-sonnet-4-5-20250929");
  });
});

describe("RunTimeline failed run", () => {
  const QUOTA = "429 Usage limit reached for 5 hour. Your limit will reset at 2026-10-27 22:44:59";
  const err = `${QUOTA} (taskrunner: glm prompt: acp: session/prompt: acp: rpc error -32603: Internal error)`;
  const failed = () =>
    run([{ type: "chunk", text: `[error] ${QUOTA}` }], {
      status: "error",
      err,
      failureKind: "rate_limited",
      failureWindow: "5h",
      failureResetAt: "2099-01-01T00:00:00Z",
    });

  it("states the failure once: no [error] transcript line, a plain box, raw text behind Details", () => {
    render(
      <ul>
        <RunTimeline run={failed()} />
      </ul>,
    );
    expect(screen.queryByTestId("run-timeline")).toBeNull();
    expect(screen.getByTestId("run-error").textContent).toBe("Usage limit reached for the 5-hour window.");
    expect(screen.queryByTestId("run-error-raw")).toBeNull();
    fireEvent.click(screen.getByTestId("run-error-details-toggle"));
    expect(screen.getByTestId("run-error-raw").textContent).toContain("rpc error -32603");
    expect(screen.getByTestId("run-error-raw").textContent).toContain("22:44:59");
  });

  const openDetails = (r: RunEntry) => {
    render(
      <ul>
        <RunTimeline run={r} />
      </ul>,
    );
    fireEvent.click(screen.getByTestId("run-error-details-toggle"));
  };

  it("names UTC+8 in the Details note for a GLM reset time", () => {
    openDetails({ ...failed(), provider: "glm", failureResetInferred: true, failureResetZone: "UTC+8" });
    expect(screen.getByTestId("run-error-zone-note").textContent).toContain("UTC+8");
  });

  it("names the zone Claude printed", () => {
    const text = "You've hit your session limit · resets 1pm (Asia/Saigon)";
    openDetails({ ...failed(), provider: "claude-native", err: `${text} (taskrunner: x: rpc error -32603: Internal error)`, failureResetAt: "2099-01-01T06:00:00Z", failureResetZone: "Asia/Saigon" });
    expect(screen.getByTestId("run-error-zone-note").textContent).toContain("Asia/Saigon");
  });

  it("an old row with a reset time but no stored zone renders no zone line", () => {
    openDetails({ ...failed(), provider: "glm", failureResetAt: "2099-01-01T06:00:00Z", failureResetInferred: true });
    expect(screen.getByTestId("run-error-raw")).toBeInTheDocument();
    expect(screen.queryByTestId("run-error-zone-note")).toBeNull();
  });

  it("names the daemon's zone for an assumed one", () => {
    openDetails({ ...failed(), provider: "claude-native", failureResetAt: "2099-01-01T06:00:00Z", failureResetInferred: true, failureResetZone: "daemon-local:Asia/Saigon" });
    expect(screen.getByTestId("run-error-zone-note").textContent).toContain("daemon's time zone (Asia/Saigon)");
  });

  it("no zone line at all when the daemon parsed no reset time", () => {
    openDetails({ ...failed(), provider: "glm", failureResetAt: undefined, failureResetZone: undefined });
    expect(screen.getByTestId("run-error-raw")).toBeInTheDocument();
    expect(screen.queryByTestId("run-error-zone-note")).toBeNull();
  });
});
