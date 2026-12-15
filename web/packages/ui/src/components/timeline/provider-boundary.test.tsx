import { act } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ProviderBoundary } from "@/components/timeline/provider-boundary";

function renderBoundary(carry: "native" | "summary" | "none" | undefined, loadSummary?: (runId: string) => Promise<string>) {
  return render(
    <ul>
      <ProviderBoundary runId="run-3" boundary={carry ? { provider: "glm", carry } : { provider: "glm" }} providerLabel="GLM" loadSummary={loadSummary} />
    </ul>,
  );
}

function details(): HTMLDetailsElement {
  return screen.getByText("Show the summary").closest("details") as HTMLDetailsElement;
}

/** Expands (or collapses) the block; the element fires its own toggle event. */
async function setOpen(open: boolean) {
  await act(async () => {
    details().open = open;
    await new Promise((r) => setTimeout(r, 0));
  });
}

describe("ProviderBoundary (#1147)", () => {
  it("chat_provider_boundary_marker_native_resume: names the provider and native resume, with no summary block", () => {
    const loadSummary = vi.fn();
    renderBoundary("native", loadSummary);
    const divider = screen.getByTestId("provider-boundary-divider");
    expect(divider).toHaveAttribute("role", "separator");
    expect(divider).toHaveAccessibleName("Continued on GLM · resumed its own session");
    expect(screen.queryByTestId("provider-boundary-summary")).toBeNull();
    expect(screen.queryByText("Summary sent to the agent")).toBeNull();
    expect(loadSummary).not.toHaveBeenCalled();
  });

  it("chat_provider_boundary_marker_carried_summary: names the carried summary with the seeded-fork wording", () => {
    renderBoundary("summary", vi.fn());
    expect(screen.getByTestId("provider-boundary-divider")).toHaveAccessibleName("Continued on GLM · earlier turns carried as a summary");
    const card = screen.getByTestId("provider-boundary-summary");
    expect(card).toHaveAccessibleName("Summary sent to the agent");
    expect(card).toHaveTextContent("Summary sent to the agent");
    expect(card).toHaveTextContent("does not remember tool calls or reasoning");
  });

  it("chat_provider_boundary_summary_collapsible: collapsed until opened, fetched once on first open", async () => {
    let resolve!: (s: string) => void;
    const loadSummary = vi.fn(() => new Promise<string>((r) => (resolve = r)));
    renderBoundary("summary", loadSummary);
    expect(details().open).toBe(false);
    expect(loadSummary).not.toHaveBeenCalled();
    await setOpen(true);
    expect(loadSummary).toHaveBeenCalledWith("run-3");
    expect(screen.getByText("Loading the summary…")).toBeInTheDocument();
    await act(async () => resolve("User: fix the bug\nAssistant: fixed"));
    expect(screen.getByText(/User: fix the bug/)).toBeInTheDocument();
    await setOpen(false);
    await setOpen(true);
    expect(loadSummary).toHaveBeenCalledTimes(1);
  });

  it("says so when the summary cannot be loaded, and tries again on the next open", async () => {
    const loadSummary = vi.fn().mockRejectedValueOnce(new Error("daemon down")).mockResolvedValueOnce("the summary");
    renderBoundary("summary", loadSummary);
    await setOpen(true);
    expect(screen.getByTestId("provider-boundary-summary-error")).toHaveTextContent("The summary could not be loaded.");
    await setOpen(false);
    await setOpen(true);
    expect(screen.queryByTestId("provider-boundary-summary-error")).toBeNull();
    expect(screen.getByText("the summary")).toBeInTheDocument();
  });

  it("is read-only: no buttons or links, for every carry mode", () => {
    for (const carry of ["native", "summary", "none", undefined] as const) {
      const { container, unmount } = renderBoundary(carry, vi.fn());
      expect(container.querySelectorAll("button, a, input, textarea")).toHaveLength(0);
      unmount();
    }
  });

  it("an unrecorded carry names the provider alone; a fresh start says nothing was carried", () => {
    const { unmount } = renderBoundary(undefined);
    expect(screen.getByTestId("provider-boundary-divider")).toHaveAccessibleName("Continued on GLM");
    unmount();
    renderBoundary("none");
    expect(screen.getByTestId("provider-boundary-divider")).toHaveAccessibleName("Continued on GLM · earlier turns not carried");
    expect(screen.queryByTestId("provider-boundary-summary")).toBeNull();
  });

  it("shows fallback wording and calls onRewind with boundary id (#1295)", async () => {
    const onRewind = vi.fn().mockResolvedValue(undefined);
    render(
      <ul>
        <ProviderBoundary
          runId="run-3"
          boundary={{ id: 7, provider: "glm", carry: "summary", reason: "fallback" }}
          providerLabel="GLM"
          loadSummary={vi.fn()}
          onRewind={onRewind}
        />
      </ul>,
    );
    expect(screen.getByTestId("provider-boundary-divider")).toHaveAccessibleName(
      "Continued on GLM (fallback) · earlier turns carried as a summary",
    );
    const btn = screen.getByTestId("provider-boundary-rewind");
    expect(btn).toHaveTextContent("Rewind to here");
    await act(async () => {
      fireEvent.click(btn);
      await Promise.resolve();
    });
    expect(onRewind).toHaveBeenCalledWith(7);
  });
});
