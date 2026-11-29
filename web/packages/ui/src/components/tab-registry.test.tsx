import { act } from "react";
import { fireEvent, screen } from "@testing-library/react";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import { afterEach, describe, expect, it } from "vitest";

import { editorViewRegistry } from "@/components/code-mirror-editor";
import { FileEditorPane } from "@/components/file-editor-pane";
import {
  TabLabel,
  TabsEmptyState,
  NewTabButton,
  BASE_TAB_KINDS,
  baseTabForKind,
  chatTab,
  chatTabKey,
  defaultTabsForTask,
  fileTab,
  fileTabKey,
  filePathFromTabKey,
  isLegacyTaskTab,
  nextTerminalTab,
  parsePluginTabKey,
  pluginTab,
  pluginTabKey,
  terminalTab,
  type BaseTabKind,
} from "@/components/tab-registry";
import { resetDirtyBuffers } from "@/lib/dirty-buffers";
import type { PluginPanel } from "@/lib/plugin-panel-types";
import { clearTerminalActivity, markTerminalActivity, resetTerminalSessions } from "@/lib/terminal-sessions";
import { FakeWsClient } from "@/test/fake-ws-client";
import type { Task } from "@/lib/types";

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

const PATH = "cmd/smind/main.go";

afterEach(() => {
  resetDirtyBuffers();
  resetTerminalSessions();
});

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

/** See file-editor-pane.test.tsx's identical helper for why edits are driven through a real CodeMirror transaction. */
function typeInEditor(newContent: string): void {
  const container = screen.getByTestId("file-editor");
  const view = editorViewRegistry.get(container);
  if (!view) throw new Error("no CodeMirror view registered for file-editor");
  act(() => {
    view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: newContent } });
  });
}

describe("tab keys", () => {
  it("round-trips a file path through its tab key", () => {
    const key = fileTabKey(TASK.ID, PATH);
    expect(key).toBe("1:file:cmd/smind/main.go");
    expect(filePathFromTabKey(key)).toBe(PATH);
    expect(fileTab(TASK.ID, PATH).path).toBe(PATH);
  });

  it("returns an empty path for a non-file tab key", () => {
    expect(filePathFromTabKey("1:diff")).toBe("");
  });
});

describe("TabLabel", () => {
  it("renders each base tab's kind icon", () => {
    for (const entry of defaultTabsForTask(TASK.ID)) {
      const { unmount } = render(<TabLabel entry={entry} />);
      expect(screen.getByTestId("tab-icon")).toHaveAttribute("data-icon", entry.kind);
      unmount();
    }
  });

  it("renders a file tab's file-type icon rather than the generic kind icon", () => {
    render(<TabLabel entry={fileTab(TASK.ID, PATH)} />);
    expect(screen.getByTestId("file-icon")).toHaveAttribute("data-icon", "go");
    expect(screen.queryByTestId("tab-icon")).not.toBeInTheDocument();
  });

  it("marks the tab while its editor's buffer is dirty, and clears the marker on save", async () => {
    const client = new FakeWsClient();
    const entry = fileTab(TASK.ID, PATH);
    render(
      <>
        <TabLabel entry={entry} />
        <FileEditorPane client={client} task={TASK} path={PATH} />
      </>,
    );
    client.nth("file.read", 0).resolve({ content: "package main\n", mtime: "t0" });
    await flush();

    expect(screen.queryByTestId("tab-dirty-marker")).not.toBeInTheDocument();

    typeInEditor("package main // edited\n");
    await flush();

    const marker = screen.getByTestId("tab-dirty-marker");
    expect(marker).toHaveAttribute("data-tab-key", entry.key);
    expect(marker).toHaveAccessibleName("unsaved changes");

    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    client.nth("file.write", 0).resolve({ mtime: "t1" });
    await flush();

    expect(screen.queryByTestId("tab-dirty-marker")).not.toBeInTheDocument();
  });

  it("clears the marker when the editor unmounts with the buffer still dirty", async () => {
    const client = new FakeWsClient();
    const entry = fileTab(TASK.ID, PATH);

    function Harness({ editorOpen }: { editorOpen: boolean }) {
      return (
        <>
          <TabLabel entry={entry} />
          {editorOpen && <FileEditorPane client={client} task={TASK} path={PATH} />}
        </>
      );
    }

    const { rerender } = render(<Harness editorOpen />);
    client.nth("file.read", 0).resolve({ content: "package main\n", mtime: "t0" });
    await flush();

    typeInEditor("dirty\n");
    await flush();
    expect(screen.getByTestId("tab-dirty-marker")).toBeInTheDocument();

    rerender(<Harness editorOpen={false} />);
    await flush();

    expect(screen.queryByTestId("tab-dirty-marker")).not.toBeInTheDocument();
  });

  it("marks only the tab whose own buffer is dirty", async () => {
    const client = new FakeWsClient();
    const mine = fileTab(TASK.ID, PATH);
    const other = fileTab(TASK.ID, "README.md");
    render(
      <>
        <TabLabel entry={mine} />
        <TabLabel entry={other} />
        <FileEditorPane client={client} task={TASK} path={PATH} />
      </>,
    );
    client.nth("file.read", 0).resolve({ content: "package main\n", mtime: "t0" });
    await flush();

    typeInEditor("dirty\n");
    await flush();

    const markers = screen.getAllByTestId("tab-dirty-marker");
    expect(markers).toHaveLength(1);
    expect(markers[0]).toHaveAttribute("data-tab-key", mine.key);
  });
});

describe("terminal tabs (Item 20)", () => {
  it("assigns increasing indices starting at 2, the base terminal tab being index 1 implicitly", () => {
    const base = defaultTabsForTask(TASK.ID).find((t) => t.kind === "terminal")!;
    expect(base.key).toBe(`${TASK.ID}:terminal`);
    // Item 3: tabs are user-owned -- the base terminal tab is closable
    // like every other tab; only *additional* terminals need an index.
    expect(base.closable).toBe(true);

    const second = nextTerminalTab(TASK.ID, [base]);
    expect(second).toEqual(terminalTab(TASK.ID, 2));
    expect(second.closable).toBe(true);

    const third = nextTerminalTab(TASK.ID, [base, second]);
    expect(third.key).toBe(`${TASK.ID}:terminal:3`);
  });

  it("reuses an index freed by closing a tab, rather than counting forever", () => {
    const base = defaultTabsForTask(TASK.ID).find((t) => t.kind === "terminal")!;
    const second = terminalTab(TASK.ID, 2);
    const third = terminalTab(TASK.ID, 3);

    // Tab 2 was closed; only base and tab 3 remain open.
    const next = nextTerminalTab(TASK.ID, [base, third]);
    expect(next.key).toBe(second.key);
  });

  it("marks a terminal tab with an activity dot, distinct from the dirty marker", () => {
    const entry = terminalTab(TASK.ID, 2);
    markTerminalActivity(entry.key);

    render(<TabLabel entry={entry} />);
    const marker = screen.getByTestId("tab-activity-marker");
    expect(marker).toHaveAttribute("data-tab-key", entry.key);
    expect(marker).toHaveAccessibleName("new output");
    expect(screen.queryByTestId("tab-dirty-marker")).not.toBeInTheDocument();

    clearTerminalActivity(entry.key);
  });
});

describe("flexible tabs (Item 3)", () => {
  it("seeds every default tab closable, so nothing is pinned anymore", () => {
    for (const entry of defaultTabsForTask(TASK.ID)) {
      expect(entry.closable).toBe(true);
    }
  });

  it("baseTabForKind builds the strip key for each reopenable kind", () => {
    for (const kind of BASE_TAB_KINDS) {
      expect(baseTabForKind(TASK.ID, kind)).toMatchObject({
        kind,
        key: `${TASK.ID}:${kind}`,
        taskId: TASK.ID,
        closable: true,
      });
    }
  });

  it("the empty state offers one reopen button per base kind", () => {
    const opened: BaseTabKind[] = [];
    render(<TabsEmptyState onOpen={(kind) => opened.push(kind)} />);

    const buttons = screen.getAllByTestId("tabs-empty-open");
    expect(buttons.map((b) => b.dataset.kind)).toEqual([...BASE_TAB_KINDS]);
    fireEvent.click(screen.getByRole("button", { name: "Open Terminal" }));
    expect(opened).toEqual(["terminal"]);
  });

  it("the + menu offers the same kinds as the empty state", async () => {
    const opened: BaseTabKind[] = [];
    render(<NewTabButton onOpen={(kind) => opened.push(kind)} />);

    // Radix's DropdownMenuTrigger opens on pointerdown (so touch
    // press-and-hold works), not click -- same as theme-toggle.test.tsx.
    fireEvent.pointerDown(screen.getByTestId("tabs-new-tab"), { button: 0 });
    const items = await screen.findAllByTestId("tabs-new-tab-item");
    expect(items.map((i) => i.dataset.kind)).toEqual([...BASE_TAB_KINDS]);

    fireEvent.click(screen.getByRole("menuitem", { name: "Open Terminal" }));
    expect(opened).toEqual(["terminal"]);
  });

  it("lists the offered plugin panels after the base kinds and opens one on click", async () => {
    const openedPanel: PluginPanel[] = [];
    const panels: PluginPanel[] = [
      { plugin: "acme", id: "usage", title: "Acme usage", where: "task", ui: 1 },
      { plugin: "zeta", id: "board", title: "Board", where: "palette", ui: 1 },
    ];
    render(
      <NewTabButton onOpen={() => {}} pluginPanels={panels} onOpenPluginPanel={(panel) => openedPanel.push(panel)} />,
    );

    fireEvent.pointerDown(screen.getByTestId("tabs-new-tab"), { button: 0 });
    const items = await screen.findAllByTestId("tabs-new-tab-plugin");
    expect(items.map((i) => [i.dataset.plugin, i.dataset.panel])).toEqual([
      ["acme", "usage"],
      ["zeta", "board"],
    ]);
    // After the base kinds, per the menu's own section order.
    const kinds = screen.getAllByTestId("tabs-new-tab-item");
    expect(items[0]!.compareDocumentPosition(kinds[kinds.length - 1]!)).toBe(Node.DOCUMENT_POSITION_PRECEDING);

    fireEvent.click(screen.getByRole("menuitem", { name: /Acme usage/ }));
    expect(openedPanel).toEqual([panels[0]]);
  });

  it("offers no plugin items without the panels prop", async () => {
    render(<NewTabButton onOpen={() => {}} />);
    fireEvent.pointerDown(screen.getByTestId("tabs-new-tab"), { button: 0 });
    await screen.findAllByTestId("tabs-new-tab-item");
    expect(screen.queryByTestId("tabs-new-tab-plugin")).not.toBeInTheDocument();
  });
});

describe("chat tabs (ADR-0016 P3)", () => {
  it("chatTab builds the strip key and title from a chat", () => {
    const entry = chatTab(TASK.ID, { ID: 7, Title: "Bugfix" });
    expect(entry).toMatchObject({
      kind: "chat",
      key: `${TASK.ID}:chat:7`,
      taskId: TASK.ID,
      title: "Bugfix",
      closable: true,
      chatId: 7,
    });
    expect(chatTabKey(TASK.ID, 7)).toBe(entry.key);
  });

  it("chatTab falls back to the default title for an untitled chat", () => {
    expect(chatTab(TASK.ID, { ID: 7, Title: "" }).title).toBe("Chat");
  });

  it("isLegacyTaskTab recognizes only the pre-ADR-0016 kind", () => {
    expect(isLegacyTaskTab({ kind: "task" })).toBe(true);
    expect(isLegacyTaskTab({ kind: "chat" })).toBe(false);
  });

  it("the + menu's chat section lists New chat plus every not-open chat, separately from the base kinds", async () => {
    const opened: number[] = [];
    let newChatClicked = false;
    render(
      <NewTabButton
        onOpen={() => {}}
        chats={[{ id: 1, title: "Chat" }, { id: 2, title: "Second chat" }]}
        onOpenChat={(id) => opened.push(id)}
        onNewChat={() => {
          newChatClicked = true;
        }}
      />,
    );

    fireEvent.pointerDown(screen.getByTestId("tabs-new-tab"), { button: 0 });
    expect(await screen.findByRole("menuitem", { name: "New chat" })).toBeInTheDocument();
    const reopenItems = screen.getAllByTestId("tabs-new-tab-open-chat");
    expect(reopenItems.map((i) => i.dataset.chatId)).toEqual(["1", "2"]);

    fireEvent.click(screen.getByRole("menuitem", { name: "Second chat" }));
    expect(opened).toEqual([2]);

    fireEvent.pointerDown(screen.getByTestId("tabs-new-tab"), { button: 0 });
    fireEvent.click(await screen.findByRole("menuitem", { name: "New chat" }));
    expect(newChatClicked).toBe(true);
  });

  it("the empty state's New chat button appears alongside the base-kind reopen buttons", () => {
    let newChatClicked = false;
    render(<TabsEmptyState onOpen={() => {}} onNewChat={() => (newChatClicked = true)} />);

    fireEvent.click(screen.getByRole("button", { name: "New chat" }));
    expect(newChatClicked).toBe(true);
    expect(screen.getAllByTestId("tabs-empty-open")).toHaveLength(BASE_TAB_KINDS.length);
  });
});

describe("plugin tabs (ADR-0042)", () => {
  const PANEL = { plugin: "acme", id: "usage", title: "Acme usage", where: "task", ui: 1 } as const;

  it("pluginTab builds the plugin tab from a panel, and the key round-trips", () => {
    const entry = pluginTab(TASK.ID, PANEL);
    expect(entry).toMatchObject({
      kind: "plugin",
      key: `${TASK.ID}:plugin:acme:usage`,
      taskId: TASK.ID,
      title: "Acme usage",
      closable: true,
      pluginId: "acme",
      panelId: "usage",
    });
    expect(pluginTabKey(TASK.ID, "acme", "usage")).toBe(entry.key);
    expect(parsePluginTabKey(entry.key)).toEqual({ taskId: TASK.ID, pluginId: "acme", panelId: "usage" });
  });

  it("parsePluginTabKey returns null for non-plugin or malformed keys", () => {
    expect(parsePluginTabKey("1:pr")).toBeNull();
    expect(parsePluginTabKey("1:plugin:a")).toBeNull();
    expect(parsePluginTabKey("x:plugin:a:b")).toBeNull();
  });

  it("TabLabel renders a plugin tab with the panel's title", () => {
    render(<TabLabel entry={pluginTab(TASK.ID, PANEL)} />);
    expect(screen.getByTestId("tab-icon")).toHaveAttribute("data-icon", "plugin");
    expect(screen.getByText("Acme usage")).toBeInTheDocument();
  });

  it("plugin tab shows the panel's own icon", () => {
    const { unmount } = render(
      <TabLabel entry={pluginTab(TASK.ID, { plugin: "a", id: "p", title: "T", icon: "Hand" })} />,
    );
    const icon = screen.getByTestId("tab-icon");
    expect(icon).toHaveAttribute("data-icon", "plugin");
    expect(icon.getAttribute("class")).toContain("lucide-hand");
    unmount();

    render(<TabLabel entry={pluginTab(TASK.ID, { plugin: "a", id: "p", title: "T" })} />);
    expect(screen.getByTestId("tab-icon").getAttribute("class")).toContain("lucide-puzzle");
  });
});
