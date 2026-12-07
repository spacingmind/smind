import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { RightPanel } from "@/components/right-panel/right-panel";
import { TooltipProvider } from "@/components/ui/tooltip";
import { setBufferDirty, resetDirtyBuffers } from "@/lib/dirty-buffers";
import { rightPanel } from "@/lib/right-panel";
import type { Task } from "@/lib/types";

vi.mock("@/components/file-explorer-pane", () => ({
  FileExplorerPane: ({ onOpenFile, onRevealInDiff }: { onOpenFile?: (p: string) => void; onRevealInDiff?: (p: string) => void }) => (
    <div data-testid="explorer">
      <button onClick={() => onOpenFile?.("src/a.ts")}>open a.ts</button>
      {onRevealInDiff && <button onClick={() => onRevealInDiff("src/a.ts")}>reveal</button>}
    </div>
  ),
}));
vi.mock("@/components/diff-viewer-pane", () => ({ DiffViewerPane: () => <div data-testid="diff-pane" /> }));
vi.mock("@/components/file-editor-pane", () => ({ FileEditorPane: ({ path }: { path: string }) => <div data-testid="editor">{path}</div> }));

const base = { ID: 7, WorkspaceID: 1, SpaceID: null, Title: "T", Status: "active", WorktreePath: "/w", Branch: "b", CreatedAt: "", UpdatedAt: "", ArchivedAt: null };
const gitTask = { ...base, inPlace: false, worktreeMode: "git" } as unknown as Task;
const plainTask = { ...base, inPlace: true, worktreeMode: "none", Branch: "" } as unknown as Task;

function mount(task: Task, compact = false) {
  return render(
    <TooltipProvider>
      <RightPanel client={null} task={task} chats={null} compact={compact} />
    </TooltipProvider>,
  );
}

beforeEach(() => {
  window.localStorage.clear();
  rightPanel.resetForTests();
});
afterEach(() => {
  cleanup();
  resetDirtyBuffers();
  window.localStorage.clear();
  rightPanel.resetForTests();
});

describe("RightPanel docked", () => {
  it("is a closed zero-width aside that holds no content until first opened", () => {
    mount(gitTask);
    const aside = screen.getByTestId("right-panel");
    expect(aside).toHaveAttribute("data-state", "closed");
    expect(aside.classList.contains("w-0")).toBe(true);
    expect(aside).toHaveAttribute("aria-hidden", "true");
    expect(screen.queryByTestId("explorer")).toBeNull();
  });

  it("opens on Files, switches to Changes, and keeps its content mounted when closed", () => {
    mount(gitTask);
    act(() => rightPanel.show("files"));
    expect(screen.getByTestId("right-panel")).toHaveAttribute("data-state", "open");
    expect(screen.getByTestId("explorer")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("right-panel-tab-changes"));
    expect(screen.getByTestId("diff-pane")).toBeInTheDocument();
    expect(rightPanel.get().tab).toBe("changes");
    fireEvent.click(screen.getByTestId("right-panel-close"));
    expect(screen.getByTestId("right-panel")).toHaveAttribute("data-state", "closed");
    expect(screen.getByTestId("diff-pane")).toBeInTheDocument();
  });

  it("opens a file inside the panel, and Back returns to the tree", () => {
    mount(gitTask);
    act(() => rightPanel.show("files"));
    fireEvent.click(screen.getByText("open a.ts"));
    expect(screen.getByTestId("editor")).toHaveTextContent("src/a.ts");
    fireEvent.click(screen.getByTestId("right-panel-back"));
    expect(screen.getByTestId("explorer")).toBeInTheDocument();
  });

  it("asks before Back drops unsaved edits, and keeps the file when cancelled", () => {
    mount(gitTask);
    act(() => rightPanel.openFile("src/a.ts"));
    act(() => setBufferDirty("7:file:src/a.ts", true));
    fireEvent.click(screen.getByTestId("right-panel-back"));
    expect(screen.getByTestId("editor")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("right-panel-discard-cancel"));
    expect(screen.getByTestId("editor")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("right-panel-back"));
    fireEvent.click(screen.getByTestId("right-panel-discard-confirm"));
    expect(screen.getByTestId("explorer")).toBeInTheDocument();
  });

  it("keeps a file opened before mount (a deep link), and drops it when the task changes", () => {
    rightPanel.openFile("src/a.ts");
    const { rerender } = mount(gitTask);
    expect(screen.getByTestId("editor")).toHaveTextContent("src/a.ts");
    rerender(
      <TooltipProvider>
        <RightPanel client={null} task={{ ...gitTask, ID: 8 }} chats={null} compact={false} />
      </TooltipProvider>,
    );
    expect(rightPanel.get().filePath).toBeNull();
    expect(screen.getByTestId("explorer")).toBeInTheDocument();
  });

  it("reveal-in-diff from the tree switches to Changes", () => {
    mount(gitTask);
    act(() => rightPanel.show("files"));
    fireEvent.click(screen.getByText("reveal"));
    expect(rightPanel.get().tab).toBe("changes");
  });

  it("offers Files only for a task without git, even if Changes was the stored tab", () => {
    act(() => rightPanel.show("changes"));
    mount(plainTask);
    expect(screen.queryByTestId("right-panel-tab-changes")).toBeNull();
    expect(screen.getByTestId("explorer")).toBeInTheDocument();
    expect(screen.queryByTestId("diff-pane")).toBeNull();
  });

  it("clamps and persists a keyboard resize, and the handle sits only while open", () => {
    mount(gitTask);
    expect(screen.queryByTestId("right-panel-resize-handle")).toBeNull();
    act(() => rightPanel.show("files"));
    const handle = screen.getByTestId("right-panel-resize-handle");
    fireEvent.keyDown(handle, { key: "ArrowLeft" });
    expect(rightPanel.get().width).toBe(436);
    fireEvent.keyDown(handle, { key: "Home" });
    expect(rightPanel.get().width).toBe(320);
    expect(screen.getByTestId("right-panel").style.getPropertyValue("--right-panel-width")).toBe("320px");
  });

  it("a drag commits one width on release and moves left to grow", () => {
    mount(gitTask);
    act(() => rightPanel.show("files"));
    const handle = screen.getByTestId("right-panel-resize-handle");
    fireEvent.pointerDown(handle, { button: 0, clientX: 800, pointerId: 1 });
    fireEvent.pointerMove(handle, { clientX: 700, pointerId: 1 });
    expect(rightPanel.get().width).toBe(420);
    fireEvent.pointerUp(handle, { clientX: 700, pointerId: 1 });
    expect(rightPanel.get().width).toBe(520);
  });
});

describe("RightPanel resize handle geometry (#1355 item 9)", () => {
  it("sits outside the clipping aside, at least 8px wide, straddling the border", () => {
    mount(gitTask);
    act(() => rightPanel.show("files"));
    const handle = screen.getByTestId("right-panel-resize-handle");
    // The aside is overflow-hidden: a handle inside it keeps only the sliver within the border.
    expect(screen.getByTestId("right-panel").contains(handle)).toBe(false);
    expect(handle.className).toMatch(/\bw-2\b/);
    expect(handle.className).toMatch(/-left-1\b/);
    expect(handle.className).toContain("cursor-col-resize");
  });

  it("double-click resets the default width", () => {
    mount(gitTask);
    act(() => rightPanel.show("files"));
    const handle = screen.getByTestId("right-panel-resize-handle");
    fireEvent.keyDown(handle, { key: "Home" });
    expect(rightPanel.get().width).toBe(320);
    fireEvent.doubleClick(handle);
    expect(rightPanel.get().width).toBe(420);
  });
});

describe("RightPanel compact", () => {
  it("is a full-screen sheet with a close button, and closing clears the open state", () => {
    mount(gitTask, true);
    expect(screen.queryByTestId("right-panel-sheet")).toBeNull();
    act(() => rightPanel.show("changes"));
    const sheet = screen.getByTestId("right-panel-sheet");
    expect(sheet.className).toContain("data-[side=right]:w-full");
    expect(screen.getByTestId("diff-pane")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("right-panel-close"));
    expect(rightPanel.get().open).toBe(false);
    expect(screen.queryByTestId("right-panel-sheet")).toBeNull();
  });
});
