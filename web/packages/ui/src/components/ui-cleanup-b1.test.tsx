// UI cleanup B1 ((removed 2026-12-09, see git history) H2): the redundant visual
// shortcut surfaces are gone while the shortcuts behind them keep working.
// The composer is mounted the way composer.test.tsx's renderComposer does
// (a WsClient prop under the daemon query provider) and the sidebar the way
// app-sidebar-memo.test.tsx mounts it, so no new harness here.
import { act } from "react";
import { fireEvent, screen } from "@testing-library/react";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import { beforeEach, describe, expect, it } from "vitest";

import { AppSidebar } from "@/components/app-sidebar";
import { Composer } from "@/components/composer/composer";
import { SidebarProvider } from "@/components/ui/sidebar";
import { FakeWsClient } from "@/test/fake-ws-client";
import { KeyboardProvider } from "@/keyboard/keyboard-provider";
import type { Task, Workspace } from "@/lib/types";

function composerProps(): React.ComponentProps<typeof Composer> {
  return {
    client: new FakeWsClient(),
    taskId: 1,
    chatId: 10,
    isDefaultChat: true,
    boundProvider: null,
    connected: true,
    runningRunId: null,
    queuedItems: [],
    onCancelQueued: async () => {},
    onSubmit: async () => ({ kind: "started", runId: "r" }),
    onStop: async () => {},
  };
}

function textarea(): HTMLTextAreaElement {
  return screen.getByLabelText("Prompt") as HTMLTextAreaElement;
}

const WORKSPACE: Workspace = { vcs: "git",
  ID: 1,
  Path: "/tmp/ws",
  Title: "W",
  RoutingPolicy: "",
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
};

const TASK: Task = { inPlace: false,
  ID: 1,
  WorkspaceID: 1,
  SpaceID: null,
  Title: "Task A",
  Status: "active",
  WorktreePath: null,
  Branch: null,
  CreatedAt: "2024-01-01T00:00:00Z",
  UpdatedAt: "2024-01-01T00:00:00Z",
  ArchivedAt: null,
};

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

async function mountSidebar(): Promise<FakeWsClient> {
  const client = new FakeWsClient();
  render(
    <SidebarProvider>
      <AppSidebar client={client as never} />
    </SidebarProvider>,
  );
  client.nth("workspace.list", 0).resolve([WORKSPACE]);
  await flush();
  client.nth("space.list", 0).resolve([]);
  client.nth("task.list", 0).resolve([TASK]);
  await flush();
  await screen.findAllByTestId("sidebar-task-row");
  return client;
}

describe("UI cleanup B1", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("ui_cleanup_composer_has_no_focus_hint", () => {
    render(<Composer {...composerProps()} />);
    expect(textarea()).toHaveValue("");
    expect(textarea()).not.toHaveFocus();
    expect(screen.queryByTestId("composer-focus-hint")).not.toBeInTheDocument();
    expect(screen.queryByText(/to focus/)).not.toBeInTheDocument();
  });

  it("ui_cleanup_composer_focus_keystroke_still_focuses", () => {
    render(
      <KeyboardProvider>
        <Composer {...composerProps()} />
      </KeyboardProvider>,
    );
    expect(textarea()).not.toHaveFocus();
    // Ctrl+L: jsdom is not a mac, so Mod resolves to Ctrl.
    fireEvent.keyDown(document, { key: "l", code: "KeyL", ctrlKey: true });
    expect(textarea()).toHaveFocus();
  });

  it("ui_cleanup_sidebar_plus_removed_quick_new_workspace", async () => {
    await mountSidebar();
    expect(screen.queryByTestId("sidebar-new-workspace-button")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sidebar-footer-add-workspace")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("sidebar-quick-new-workspace"));
    expect(await screen.findByLabelText("Path")).toBeInTheDocument();
  });

  it("ui_cleanup_sidebar_search_toggle_and_automation_filter_kept", async () => {
    await mountSidebar();
    expect(screen.getByTestId("sidebar-search-toggle")).toBeInTheDocument();
    expect(screen.getByTestId("sidebar-automation-filter")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("sidebar-search-toggle"));
    expect(screen.getByTestId("sidebar-search-input")).toBeInTheDocument();
  });
});
