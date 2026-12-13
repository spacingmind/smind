import { act } from "react";
import { useDefaultAgentStore } from "@/stores/default-agent-store";
import { fireEvent, screen, within } from "@testing-library/react";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { Composer } from "@/components/composer/composer";
import { TaskDetailPane } from "@/components/task-detail";
import type { DaemonEvents } from "@/hooks/use-daemon-events";
import type { ChatQueueItem, RunSummary, Task, TaskGit } from "@/lib/types";
import { autoGrow, isSubmitKey, MAX_COMPOSER_HEIGHT } from "@/components/composer/prompt-textarea";
import { draftStorageKey } from "@/components/composer/use-composer-draft";
import { RpcError } from "@/lib/ws-client";
import { FakeWsClient } from "@/test/fake-ws-client";
import { KeyboardProvider } from "@/keyboard/keyboard-provider";
import type { ThinkingLevel } from "@/lib/types";
import { clearToasts, Toaster } from "@/components/ui/toast";

interface Submission {
  provider: string;
  prompt: string;
  permissionMode: string;
  autoAccept: boolean;
  thinkingLevel?: ThinkingLevel;
}

/** provider.list with served mode catalogs (ADR-0019), GLM's being agent-discovered. */
const SERVED_PROVIDERS = {
  providers: [
    {
      id: "claude-native",
      label: "Claude Code",
      defaultMode: "acceptEdits",
      liveModeSwitch: true,
      modes: [
        { id: "acceptEdits", label: "Accept file edits", description: "Automatically approves edit-focused tools without prompting" },
        { id: "default", label: "Always ask" },
        { id: "plan", label: "Plan mode" },
        { id: "auto", label: "Auto mode", autoApproves: true },
        { id: "bypassPermissions", label: "Bypass", description: "Skip all permission prompts (use with caution)", autoApproves: true },
      ],
    },
    {
      id: "glm",
      label: "GLM",
      defaultMode: "default",
      modesDiscovered: true,
      supportsAutoAccept: true,
      liveModeSwitch: true,
      modes: [
        { id: "default", label: "Default" },
        { id: "accept_edits", label: "Accept Edits" },
        { id: "bypass_permissions", label: "Bypass Permissions", autoApproves: true },
      ],
    },
  ],
};

/** Flushes pending microtasks inside `act` so React commits before assertions. */
async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

function gitWithDiff(files: number, insertions: number, deletions: number): TaskGit {
  return { taskId: 1, untrusted: false, computedAt: "2026-10-22T00:00:00Z", diff: { files, insertions, deletions } };
}

function renderComposer(
  overrides: Partial<React.ComponentProps<typeof Composer>> = {},
): {
  submissions: Submission[];
  stops: string[];
  rerender: (props: Partial<React.ComponentProps<typeof Composer>>) => void;
  unmount: () => void;
} {
  const submissions: Submission[] = [];
  const stops: string[] = [];
  const props: React.ComponentProps<typeof Composer> = {
    client: new FakeWsClient(),
    taskId: 1,
    chatId: 10,
    isDefaultChat: true,
    boundProvider: null,
    connected: true,
    runningRunId: null,
    queuedItems: [],
    onCancelQueued: async () => {},
    onSubmit: async (provider, prompt, permission, thinkingLevel) => {
      submissions.push({ provider, prompt, ...permission, thinkingLevel });
      return { kind: "started", runId: "run-test" };
    },
    onStop: async (runId) => {
      stops.push(runId);
    },
    ...overrides,
  };
  const view = render(<Composer {...props} />);
  return {
    submissions,
    stops,
    rerender: (next) => view.rerender(<Composer {...props} {...next} />),
    unmount: view.unmount,
  };
}

/** Opens the combined model picker. */
function openPicker(): void {
  fireEvent.click(screen.getByTestId("composer-model-picker"));
}

/** Lets a just-closed Radix Select finish returning focus to its trigger: that late focus move would otherwise dismiss a popover opened in the same tick. */
async function settleSelect(): Promise<void> {
  await act(async () => {
    await new Promise((r) => setTimeout(r, 50));
  });
}

/** Opens the picker and goes Back to the root (it opens on the current provider's view): providers + every profile. */
async function openPickerRoot(): Promise<void> {
  await settleSelect();
  openPicker();
  { const profilesTab = screen.queryByTestId("model-profiles-tab"); if (profilesTab) fireEvent.click(profilesTab); }
}

/** Picks `modelId` ("" = the provider's default row) under `providerId`: opens the picker, drills into the provider if the root is showing, clicks the row. */
async function pickModel(providerId: string, modelId = ""): Promise<void> {
  await settleSelect();
  openPicker();
  // The popover opens inside the selected provider's view when a model is selected: go back to the root first if that is another provider's view.
  const back = screen.queryByTestId("model-picker-back");
  if (back && !screen.queryByTestId(`model-row-${providerId}:${modelId}`)) fireEvent.click(back);
  const drill = screen.queryByTestId(`model-provider-${providerId}`);
  if (drill) fireEvent.click(drill);
  fireEvent.click(await screen.findByTestId(`model-row-${providerId}:${modelId}`));
  await flush();
}

function textarea(): HTMLTextAreaElement {
  return screen.getByLabelText("Prompt") as HTMLTextAreaElement;
}

/** A minimal DaemonEvents fake: topic -> listeners, plus an emit helper. */
function fakeEvents(): DaemonEvents & { emit(topic: string, payload: unknown): void } {
  const listeners = new Map<string, Set<(payload: unknown) => void>>();
  return {
    subscribe(topic, listener) {
      let set = listeners.get(topic);
      if (!set) {
        set = new Set();
        listeners.set(topic, set);
      }
      set.add(listener);
      return () => set!.delete(listener);
    },
    emit(topic, payload) {
      for (const fn of listeners.get(topic) ?? []) fn(payload);
    },
  };
}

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

function queueItem(partial: Partial<ChatQueueItem> & { ID: number }): ChatQueueItem {
  return {
    ChatID: 10,
    Prompt: `prompt ${partial.ID}`,
    RunConfig: "{}",
    Source: "human",
    FromTaskID: null,
    FromChatID: null,
    Priority: 0,
    Status: "queued",
    RunID: null,
    CancelReason: "",
    CancelKind: "",
    CreatedAt: "2026-10-11T00:00:00Z",
    UpdatedAt: "2026-10-11T00:00:00Z",
    ...partial,
  };
}

function runningSummary(): RunSummary {
  return {
    ID: "run-live",
    TaskID: TASK.ID,
    ChatID: 10,
    Provider: "claude-native",
    Prompt: "first turn",
    Status: "running",
    StartedAt: "2024-01-01T00:00:00Z",
    FinishedAt: null,
    StopReason: "",
    Err: "",
    PermissionMode: "acceptEdits",
    AutoAccept: false,
    ThinkingLevel: "",
  };
}

/** Renders the whole pane (the real useChatQueue + composer wiring) against a fake client -- the integration harness for the server-queue tests. */
function renderPane(client: FakeWsClient, events: DaemonEvents, chatId = 10) {
  const chat = {
    ID: chatId,
    TaskID: TASK.ID,
    Title: "Chat",
    Provider: null,
    AgentSession: null,
    CreatedAt: "2024-01-01T00:00:00Z",
    ArchivedAt: null,
  };
  const view = render(<TaskDetailPane client={client} task={TASK} chat={chat} isDefaultChat events={events} />);
  return {
    rerender: (nextChatId: number) =>
      view.rerender(<TaskDetailPane client={client} task={TASK} chat={{ ...chat, ID: nextChatId }} isDefaultChat events={events} />),
    unmount: view.unmount,
  };
}

describe("Composer", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("submits on Enter and inserts a newline on Shift+Enter", async () => {
    const { submissions } = renderComposer();

    fireEvent.change(textarea(), { target: { value: "line one" } });
    fireEvent.keyDown(textarea(), { key: "Enter", shiftKey: true });
    await flush();
    // Shift+Enter is the browser's own default newline insertion -- the
    // composer's job is only to *not* submit.
    expect(submissions).toEqual([]);

    fireEvent.keyDown(textarea(), { key: "Enter" });
    await flush();
    expect(submissions).toEqual([{ provider: "claude-native", prompt: "line one", permissionMode: "", autoAccept: false }]);
  });

  it("Cmd+Enter is not a plain submit key", () => {
    // The alternate-send shortcut (ADR-0021 §9) owns modifier-held
    // Enters -- the textarea must not fire the plain submit underneath
    // the composer's own Cmd/Ctrl+Enter handler.
    const key = (over: object) => ({ shiftKey: false, metaKey: false, ctrlKey: false, nativeEvent: {}, ...over }) as never;
    expect(isSubmitKey(key({ key: "Enter", metaKey: true }))).toBe(false);
    expect(isSubmitKey(key({ key: "Enter", ctrlKey: true }))).toBe(false);
    expect(isSubmitKey(key({ key: "Enter" }))).toBe(true);
  });

  it("does not submit on the Enter that commits an IME composition", async () => {
    const { submissions } = renderComposer();

    fireEvent.change(textarea(), { target: { value: "にほんご" } });

    // The modern signal…
    fireEvent.keyDown(textarea(), { key: "Enter", isComposing: true });
    // …and the legacy one Safari/some Android IMEs send instead.
    fireEvent.keyDown(textarea(), { key: "Enter", keyCode: 229 });
    await flush();
    expect(submissions).toEqual([]);

    fireEvent.keyDown(textarea(), { key: "Enter" });
    await flush();
    expect(submissions).toHaveLength(1);
  });

  it("clears the draft on submit", async () => {
    renderComposer();

    fireEvent.change(textarea(), { target: { value: "do the thing" } });
    expect(window.localStorage.getItem(draftStorageKey(1))).toBe("do the thing");

    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();

    expect(textarea()).toHaveValue("");
    expect(window.localStorage.getItem(draftStorageKey(1))).toBeNull();
  });

  it("grows the textarea to its cap and then scrolls", () => {
    renderComposer();
    const el = textarea();
    expect(el.style.maxHeight).toBe(`${MAX_COMPOSER_HEIGHT}px`);

    // jsdom has no layout, so drive the sizing rule directly with a
    // stubbed scrollHeight -- see autoGrow's doc comment.
    Object.defineProperty(el, "scrollHeight", { value: 60, configurable: true });
    autoGrow(el);
    expect(el.style.height).toBe("60px");
    expect(el.style.overflowY).toBe("hidden");

    Object.defineProperty(el, "scrollHeight", { value: MAX_COMPOSER_HEIGHT + 400, configurable: true });
    autoGrow(el);
    expect(el.style.height).toBe(`${MAX_COMPOSER_HEIGHT}px`);
    expect(el.style.overflowY).toBe("auto");
  });

  it("keeps a per-task draft across a task switch and a remount", () => {
    const { rerender, unmount } = renderComposer({ taskId: 1 });

    fireEvent.change(textarea(), { target: { value: "task one draft" } });

    rerender({ taskId: 2 });
    expect(textarea()).toHaveValue("");
    fireEvent.change(textarea(), { target: { value: "task two draft" } });

    rerender({ taskId: 1 });
    expect(textarea()).toHaveValue("task one draft");

    // A remount (what App.tsx really does -- the tab strip is keyed by
    // task id) reads the same storage back.
    unmount();
    renderComposer({ taskId: 2 });
    expect(textarea()).toHaveValue("task two draft");
  });

  it("states why it is blocked in the placeholder", () => {
    const { rerender } = renderComposer({ connected: false });
    expect(textarea()).toHaveAttribute("placeholder", expect.stringContaining("Not connected"));
    expect(textarea()).toBeDisabled();

    rerender({ connected: true, taskId: null });
    expect(textarea()).toHaveAttribute("placeholder", "Select a task to send a prompt");
    expect(textarea()).toBeDisabled();

    rerender({ connected: true, taskId: 1, runningRunId: "run-1" });
    // A live run is not a block: it queues, and the placeholder says so.
    expect(textarea()).toHaveAttribute("placeholder", expect.stringContaining("Queue a follow-up"));
    expect(textarea()).not.toBeDisabled();

    rerender({ connected: true, taskId: 1, runningRunId: null });
    // Item 5: honest placeholder -- no @file/command claims.
    expect(textarea()).toHaveAttribute("placeholder", "Message the agent…");
  });

  it("stops the live run from the composer, on click and on Escape", async () => {
    const { stops } = renderComposer({ runningRunId: "run-7" });

    fireEvent.click(screen.getByTestId("chat-stop-button"));
    await flush();
    expect(stops).toEqual(["run-7"]);

    fireEvent.keyDown(textarea(), { key: "Escape" });
    await flush();
    expect(stops).toEqual(["run-7", "run-7"]);
  });

  it("freezes Stop while disconnected and the status line says Reconnecting… with no timer, and restores on reconnect (U14)", () => {
    const { rerender } = renderComposer({ runningRunId: "run-7", connected: true });
    expect(screen.getByTestId("chat-stop-button")).toBeEnabled();
    expect(screen.getByTestId("composer-working-chip")).toHaveTextContent("Working…");

    rerender({ runningRunId: "run-7", connected: false });
    expect(screen.getByTestId("chat-stop-button")).toBeDisabled();
    expect(screen.getByTestId("composer-working-chip")).toHaveTextContent("Reconnecting…");
    expect(screen.queryByTestId("run-working-elapsed")).toBeNull();

    rerender({ runningRunId: "run-7", connected: true });
    expect(screen.getByTestId("chat-stop-button")).toBeEnabled();
    expect(screen.getByTestId("composer-working-chip")).toHaveTextContent("Working…");
  });

  it("queue_item_shows_why_it_is_held", () => {
    const message = "On hold: the previous run was interrupted and may have changed things. Send a message to continue, or remove this prompt.";
    const held = queueItem({ ID: 8, heldFor: { runId: "run-1", reason: "interrupted_run" } });
    const { rerender } = renderComposer({ queuedItems: [held] });
    expect(screen.getByTestId("queue-held-for")).toHaveTextContent(message);
    expect(screen.getByTestId("queue-held-for")).toHaveAttribute("role", "status");
    expect(screen.queryByTestId("queue-waiting-for")).toBeNull();

    rerender({ queuedItems: [{ ...held, waitingFor: { taskId: 42, title: "Build" } }] });
    expect(screen.getByTestId("queue-held-for")).toHaveTextContent(message);
    expect(screen.queryByTestId("queue-waiting-for")).toBeNull();

    rerender({ queuedItems: [{ ...held, heldFor: undefined }] });
    expect(screen.queryByTestId("queue-held-for")).toBeNull();
    rerender({ queuedItems: [{ ...held, heldFor: undefined, waitingFor: { taskId: 42, title: "Build" } }] });
    expect(screen.queryByTestId("queue-held-for")).toBeNull();
    expect(screen.getByTestId("queue-waiting-for")).toBeInTheDocument();
  });

  it("composer treats a folder_busy RpcError as waiting", async () => {
    const title = "<Build & check>";
    const message = `Waiting for ${title}, which is using this folder.`;
    const queued = queueItem({ ID: 7, waitingFor: { taskId: 42, title } });
    const onSubmit = vi.fn().mockRejectedValue(new RpcError(message, "folder_busy", { taskId: 1, title }));
    const { rerender } = renderComposer({ queuedItems: [queued], onSubmit });
    expect(screen.getByTestId("queue-waiting-for")).toHaveTextContent(message);
    expect(screen.getByTestId("queue-waiting-for").querySelector("build")).toBeNull();
    rerender({ queuedItems: [{ ...queued, waitingFor: undefined }] });
    expect(screen.queryByTestId("queue-waiting-for")).toBeNull();

    fireEvent.change(textarea(), { target: { value: "do the thing" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();
    expect(screen.getByTestId("queue-waiting-for")).toHaveTextContent(message);
    expect(screen.getByTestId("queue-waiting-for")).toHaveAttribute("role", "status");
    expect(screen.queryByRole("alert")).toBeNull();
    expect(textarea()).toHaveValue("do the thing");

    onSubmit.mockResolvedValueOnce({ kind: "started", runId: "run-test" });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();
    expect(screen.queryByTestId("queue-waiting-for")).toBeNull();

    onSubmit.mockRejectedValueOnce(new Error("daemon said no"));
    fireEvent.change(textarea(), { target: { value: "try again" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();
    expect(screen.getByRole("alert")).toHaveTextContent("daemon said no");
  });

  it("composer does not treat the folder sentence without the code as waiting", async () => {
    const sentence = "Waiting for Fix login, which is using this folder.";
    const onSubmit = vi.fn().mockRejectedValue(new Error(sentence));
    renderComposer({ onSubmit });

    fireEvent.change(textarea(), { target: { value: "do the thing" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();

    expect(screen.getByRole("alert")).toHaveTextContent(sentence);
    expect(screen.getByRole("alert")).toHaveClass("text-destructive");
    expect(screen.queryByTestId("queue-waiting-for")).toBeNull();
    expect(textarea()).toHaveValue("do the thing");
  });

  it("does not lose the text when the submit fails", async () => {
    const onSubmit = vi.fn().mockRejectedValue(new Error("daemon said no"));
    renderComposer({ onSubmit });

    fireEvent.change(textarea(), { target: { value: "do the thing" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();

    expect(screen.getByText("daemon said no")).toBeInTheDocument();
    expect(textarea()).toHaveValue("do the thing");
  });

  it("the picker lists the providers from provider.list behind a labelled trigger", async () => {
    const client = new FakeWsClient();
    renderComposer({ client });

    client.nth("provider.list", 0).resolve({
      providers: [
        { id: "claude-native", label: "Claude Code" },
        { id: "glm", label: "GLM" },
      ],
    });
    await flush();

    // The trigger names the current selection, so the closed state still
    // says which provider a prompt would go to.
    const trigger = screen.getByTestId("composer-model-picker");
    expect(trigger).toHaveAttribute("aria-label", "Model: Claude Code");
    expect(trigger).toHaveTextContent("Claude Code");

    // The popover opens on the current provider's view; Back reaches the root with both providers.
    await openPickerRoot();
    expect(await screen.findByTestId("model-provider-claude-native")).toHaveAttribute("aria-label", "Claude Code");
    expect(screen.getByTestId("model-provider-glm")).toHaveAttribute("aria-label", "GLM");

    // Item 5: no visible <label> text in the card's toolbar.
    expect(screen.queryByText("Provider")).not.toBeInTheDocument();
    expect(screen.queryByText("Permission mode")).not.toBeInTheDocument();
  });

  it("picking a model under another provider is what the next prompt is sent with", async () => {
    const client = new FakeWsClient();
    const { submissions } = renderComposer({ client });

    client.nth("provider.list", 0).resolve({
      providers: [
        { id: "claude-native", label: "Claude Code" },
        { id: "glm", label: "GLM" },
      ],
    });
    await flush();

    await pickModel("glm");

    fireEvent.change(textarea(), { target: { value: "do the thing" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();

    expect(submissions).toEqual([{ provider: "glm", prompt: "do the thing", permissionMode: "", autoAccept: false }]);
  });

  it("the permission-mode trigger shows a keyboard focus ring (B-08; structural, jsdom has no focus rendering)", () => {
    renderComposer();
    expect(screen.getByLabelText("Permission mode").className).toContain("focus-visible:ring-");
  });

  it("task_composer_chip_labels_visible_below_sm", async () => {
    renderComposer();
    await flush();
    // The picker hides its label in a direct span; the Select pills hide theirs via the trigger class.
    expect(screen.getByTestId("composer-model-picker").querySelector(":scope > span")?.className).not.toContain("max-sm:hidden");
    for (const label of ["Thinking level", "Permission mode"]) {
      expect(screen.getByLabelText(label).className).not.toContain("max-sm:[&>span]:hidden!");
    }
  });

  it("the permission-mode dropdown lists the provider's own modes, in its own words, and submits the pick (W1)", async () => {
    const client = new FakeWsClient();
    const { submissions } = renderComposer({ client });
    client.nth("provider.list", 0).resolve(SERVED_PROVIDERS);
    await flush();

    fireEvent.click(screen.getByLabelText("Permission mode"));
    const options = await screen.findAllByRole("option");
    expect(options.map((o) => o.getAttribute("aria-label"))).toEqual(["Accept file edits", "Always ask", "Plan mode", "Auto mode", "Bypass"]);
    const bypass = options[4];
    expect(bypass).toHaveAttribute("title", expect.stringContaining("Skip all permission prompts"));

    fireEvent.click(bypass);
    await flush();

    fireEvent.change(textarea(), { target: { value: "go wild" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();

    expect(submissions).toEqual([{ provider: "claude-native", prompt: "go wild", permissionMode: "bypassPermissions", autoAccept: false }]);
  });

  it("before provider.list answers, the static catalog keeps the mode dropdown usable", async () => {
    renderComposer();
    fireEvent.click(screen.getByLabelText("Permission mode"));
    const options = await screen.findAllByRole("option");
    expect(options.map((o) => o.getAttribute("aria-label"))).toEqual(["Accept file edits", "Always ask", "Plan mode", "Bypass"]);
  });

  it("Shift+Tab in the composer cycles the provider's modes, wrapping, and submits the cycled-to value (W3)", async () => {
    const { submissions } = renderComposer();

    const trigger = () => screen.getByLabelText("Permission mode");
    expect(trigger()).toHaveTextContent("Accept file edits");

    fireEvent.keyDown(textarea(), { key: "Tab", shiftKey: true });
    expect(trigger()).toHaveTextContent("Always ask");

    fireEvent.keyDown(textarea(), { key: "Tab", shiftKey: true });
    fireEvent.keyDown(textarea(), { key: "Tab", shiftKey: true });
    expect(trigger()).toHaveTextContent("Bypass");

    // Wraps past the last mode back to the first.
    fireEvent.keyDown(textarea(), { key: "Tab", shiftKey: true });
    expect(trigger()).toHaveTextContent("Accept file edits");

    fireEvent.keyDown(textarea(), { key: "Tab", shiftKey: true });
    fireEvent.change(textarea(), { target: { value: "ask me" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();

    expect(submissions).toEqual([{ provider: "claude-native", prompt: "ask me", permissionMode: "default", autoAccept: false }]);
  });

  it("a plain Tab (no Shift) in the composer does not touch the permission mode", async () => {
    renderComposer();
    const trigger = () => screen.getByLabelText("Permission mode");

    fireEvent.keyDown(textarea(), { key: "Tab" });

    expect(trigger()).toHaveTextContent("Accept file edits");
  });

  it("switching provider resets to that provider's own default mode; an ACP provider adds the Auto-accept toggle (W1)", async () => {
    const client = new FakeWsClient();
    const { submissions } = renderComposer({ client });
    client.nth("provider.list", 0).resolve(SERVED_PROVIDERS);
    await flush();

    fireEvent.click(screen.getByLabelText("Permission mode"));
    fireEvent.click(await screen.findByRole("option", { name: "Plan mode" }));
    await flush();
    expect(screen.queryByTestId("composer-auto-accept")).not.toBeInTheDocument();

    await pickModel("glm");
    expect(screen.getByLabelText("Permission mode")).toHaveTextContent("Default");
    fireEvent.click(screen.getByLabelText("Permission mode"));
    const options = await screen.findAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual(["Default", "Accept Edits", "Bypass Permissions"]);
    fireEvent.keyDown(options[0], { key: "Escape" });
    await flush();

    const toggle = screen.getByTestId("composer-auto-accept");
    expect(toggle).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(toggle);
    await flush();
    expect(toggle).toHaveAttribute("aria-pressed", "true");

    fireEvent.change(textarea(), { target: { value: "unattended" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();
    expect(submissions).toEqual([{ provider: "glm", prompt: "unattended", permissionMode: "", autoAccept: true }]);
  });

  it("picking a model under the current provider keeps the permission mode", async () => {
    const client = new FakeWsClient();
    const { submissions } = renderComposer({ client });
    client.nth("provider.list", 0).resolve({
      providers: [
        { ...SERVED_PROVIDERS.providers[0], models: [{ id: "opus", label: "Opus" }] },
        SERVED_PROVIDERS.providers[1],
      ],
    });
    await flush();

    fireEvent.click(screen.getByLabelText("Permission mode"));
    fireEvent.click(await screen.findByRole("option", { name: "Plan mode" }));
    await flush();

    await pickModel("claude-native", "opus");
    expect(screen.getByLabelText("Permission mode")).toHaveTextContent("Plan mode");

    fireEvent.change(textarea(), { target: { value: "still planning" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();
    expect(submissions).toEqual([{ provider: "claude-native", prompt: "still planning", permissionMode: "plan", autoAccept: false }]);
  });

  describe("model picker (ADR-0025)", () => {
    const MODEL_PROVIDERS = {
      providers: [
        {
          id: "claude-native",
          label: "Claude Code",
          models: [
            { id: "sonnet", label: "Sonnet", description: "Balanced" },
            { id: "opus", label: "Opus" },
          ],
        },
        { id: "glm", label: "GLM" },
      ],
    };

    function renderWithModels() {
      const models: (string | undefined)[] = [];
      const client = new FakeWsClient();
      renderComposer({
        client,
        onSubmit: async (_p, _prompt, _perm, _t, _w, model) => {
          models.push(model);
          return { kind: "started", runId: "run-test" };
        },
      });
      client.nth("provider.list", 0).resolve(MODEL_PROVIDERS);
      return { client, models };
    }

    async function send(text: string) {
      fireEvent.change(textarea(), { target: { value: text } });
      fireEvent.click(screen.getByRole("button", { name: "Send" }));
      await flush();
    }

    it("composer sends model on run.start", async () => {
      const { models } = renderWithModels();
      await flush();

      // The popover opens straight on the selected provider's view.
      openPicker();
      await screen.findByTestId("model-row-claude-native:");
      const rows = screen.getAllByRole("option").filter((o) => o.dataset.testid?.startsWith("model-row-"));
      expect(rows.map((o) => o.dataset.testid)).toEqual(["model-row-claude-native:", "model-row-claude-native:sonnet", "model-row-claude-native:opus"]);
      expect(rows[0]).toHaveTextContent("Default model");
      expect(rows[1]).toHaveTextContent(/^SonnetBalanced$/);
      expect(rows[2]).toHaveTextContent(/^Opus/);
      fireEvent.click(rows[2]);
      await flush();

      await send("hello");
      expect(models).toEqual(["opus"]);
    });

    it("composer omits model when default is selected", async () => {
      const { models } = renderWithModels();
      await flush();

      expect(screen.getByTestId("composer-model-picker")).toHaveAttribute("aria-label", "Model: Claude Code");
      await send("hello");
      expect(models).toEqual([undefined]);

      // Picking a model and then going back to Default omits it again.
      await pickModel("claude-native", "sonnet");
      await pickModel("claude-native");
      await send("again");
      expect(models).toEqual([undefined, undefined]);
    });

    it("a provider with no catalog offers only the default model row", async () => {
      renderWithModels();
      await flush();
      expect(screen.getByTestId("composer-model-picker")).toBeInTheDocument();

      await openPickerRoot();
      fireEvent.click(await screen.findByTestId("model-provider-glm"));
      const rows = screen.getAllByRole("option").filter((o) => o.dataset.testid?.startsWith("model-row-"));
      expect(rows.map((o) => o.dataset.testid)).toEqual(["model-row-glm:"]);
    });

    it("switching provider resets an unavailable model", async () => {
      const { models } = renderWithModels();
      await flush();

      await pickModel("claude-native", "opus");
      expect(screen.getByTestId("composer-model-picker")).toHaveAttribute("aria-label", "Model: Claude Code · Opus");

      // Picking another provider's default row clears the model.
      await pickModel("glm");
      await send("on glm");
      expect(models).toEqual([undefined]);

      // Back on Claude the model starts from Default, not the stale pick.
      await pickModel("claude-native");
      expect(screen.getByTestId("composer-model-picker")).toHaveAttribute("aria-label", "Model: Claude Code");
    });

    it("health is fetched once per client on first open", async () => {
      const { client } = renderWithModels();
      await flush();
      const tests = () => client.calls.filter((c) => c.method === "provider.test");
      // Never on render: only the first open tests the providers.
      expect(tests()).toHaveLength(0);

      await openPickerRoot();
      await screen.findByTestId("model-provider-glm");
      expect(tests()).toHaveLength(2);

      fireEvent.keyDown(screen.getByTestId("model-search-input"), { key: "Escape" });
      await flush();
      await openPickerRoot();
      await screen.findByTestId("model-provider-glm");
      expect(tests()).toHaveLength(2);

      tests()[0].resolve({ ok: true, detail: "" });
      tests()[1].resolve({ ok: false, detail: '"glm" not found on PATH' });
      await flush();

      const row = screen.getByTestId("model-provider-glm");
      expect(row).toHaveAttribute("data-unavailable", "true");
      expect(row.getAttribute("aria-label")).toContain('"glm" not found on PATH');
      expect(screen.getByTestId("model-provider-claude-native")).not.toHaveAttribute("data-unavailable");
      expect(tests()).toHaveLength(2);
    });

    it("an unhealthy provider cannot be selected from the composer", async () => {
      const { client, models } = renderWithModels();
      await flush();

      await openPickerRoot();
      await screen.findByTestId("model-provider-glm");
      const glmTest = client.calls.find((c) => c.method === "provider.test" && (c.params as { provider: string }).provider === "glm");
      expect(glmTest).toBeTruthy();
      glmTest!.resolve({ ok: false, detail: '"glm" not found on PATH' });
      await flush();

      fireEvent.click(screen.getByTestId("model-provider-glm"));
      await flush();
      // Still at the root: the disabled row did not drill in, and nothing switched.
      expect(screen.queryByTestId("model-row-glm:")).not.toBeInTheDocument();
      expect(screen.getByTestId("model-provider-claude-native")).toBeInTheDocument();
      fireEvent.keyDown(screen.getByTestId("model-search-input"), { key: "Escape" });
      await flush();
      expect(screen.getByTestId("composer-model-picker")).toHaveAttribute("aria-label", "Model: Claude Code");

      await send("still on claude");
      expect(models).toEqual([undefined]);
    });
  });

  it("shows a thinking-level selector only for claude-native, and omits the field entirely for every other provider", async () => {
    const client = new FakeWsClient();
    renderComposer({ client });
    client.nth("provider.list", 0).resolve({
      providers: [
        { id: "claude-native", label: "Claude Code" },
        { id: "glm", label: "GLM" },
      ],
    });
    await flush();

    // Default provider is claude-native -- the control is present.
    expect(screen.getByLabelText("Thinking level")).toBeInTheDocument();

    await pickModel("glm");

    // GLM has no pre-run thinking-level control at all (its own lives in
    // the live chat view, once a session exists) -- not merely disabled.
    expect(screen.queryByLabelText("Thinking level")).not.toBeInTheDocument();
  });

  it("thinking level defaults to Standard visually but omits the field until the user actually picks one, same as the permission mode's own default", async () => {
    const { submissions } = renderComposer();

    // Untouched: the control shows "Standard" but the field is left off
    // run.start's payload entirely -- an unmodified Claude submission
    // sends exactly what it did before this selector existed.
    expect(screen.getByLabelText("Thinking level")).toHaveTextContent("Standard");

    fireEvent.change(textarea(), { target: { value: "think about it" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();

    expect(submissions).toEqual([
      { provider: "claude-native", prompt: "think about it", permissionMode: "", autoAccept: false },
    ]);
    expect(submissions[0].thinkingLevel).toBeUndefined();
  });

  it("submits the picked thinking level once the selector is actually touched", async () => {
    const { submissions } = renderComposer();

    fireEvent.click(screen.getByLabelText("Thinking level"));
    const options = await screen.findAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual(["Off", "Standard", "Extended"]);
    fireEvent.click(options[2]);
    await flush();

    fireEvent.change(textarea(), { target: { value: "reason hard" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();

    expect(submissions).toEqual([
      { provider: "claude-native", prompt: "reason hard", permissionMode: "", autoAccept: false, thinkingLevel: "extended" },
    ]);
  });

  it("keeps the permission-mode help tooltip and disables the picker and the mode select while the composer is inactive", () => {
    const { rerender } = renderComposer();

    // acceptEdits is Claude's default, so the trigger's tooltip is that
    // mode's own description (the provider's words).
    const policy = screen.getByLabelText("Permission mode");
    expect(policy).toHaveAttribute("title", expect.stringContaining("edit"));
    expect(policy).not.toBeDisabled();
    expect(screen.getByTestId("composer-model-picker")).not.toBeDisabled();

    rerender({ connected: false });
    expect(screen.getByTestId("composer-model-picker")).toBeDisabled();
    expect(screen.getByLabelText("Permission mode")).toBeDisabled();
  });

  // Item 21: touch targets need a stated minimum below the compact
  // breakpoint -- jsdom has no layout, so this asserts the class list
  // carries both the 44px compact rule and the `md:`-scoped revert to the
  // original dense size, rather than a computed pixel height.
  it("Send, the model picker and the policy select carry the compact 44px touch-target class, reverting to the dense size at md:", () => {
    renderComposer();

    const send = screen.getByTestId("chat-send-button");
    expect(send.className).toContain("size-11");
    expect(send.className).toContain("md:size-8");

    // The trigger element is what the finger lands on, so the rule has to
    // survive on it and not be merged away by SelectTrigger's own h-8.
    // The chips are labelled (AC4), so the picker is the auto-width 44px-high pill.
    const picker = screen.getByTestId("composer-model-picker");
    expect(picker.className).toContain("h-11");
    expect(picker.className).toContain("md:h-7");
    const policy = screen.getByLabelText("Permission mode");
    expect(policy.className).toContain("h-11");
    expect(policy.className).toContain("md:h-7");
  });

  // visual-identity-console Item 4: the Run/Stop control is the "execute"
  // call site -- Send is "execute" while it would start a run, but reverts
  // to the generic "default" once a run is live (the same button now reads
  // "Queue", which isn't a run-control action). Stop is always "execute".
  it("Send is the execute variant when idle, default when it reads Queue; Stop is always execute", () => {
    const { rerender } = renderComposer({ runningRunId: null });
    expect(screen.getByTestId("chat-send-button")).toHaveAttribute("data-variant", "execute");

    rerender({ runningRunId: "run-7" });
    expect(screen.getByTestId("chat-send-button")).toHaveAttribute("data-variant", "default");
    expect(screen.getByTestId("chat-stop-button")).toHaveAttribute("data-variant", "execute");
  });
});

describe("Composer server queue (ADR-0021 §9)", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("busy send calls run.start with whenBusy queue and renders the queued item from the server", async () => {
    const client = new FakeWsClient();
    const events = fakeEvents();
    renderPane(client, events);

    // A live run plus an initially empty queue.
    client.nth("run.list", 0).resolve([runningSummary()]);
    client.nth("chat.queueList", 0).resolve({ items: [] });
    await flush();

    fireEvent.change(textarea(), { target: { value: "then do this" } });
    fireEvent.click(screen.getByRole("button", { name: "Queue" }));

    const start = client.calls.find((c) => c.method === "run.start")!;
    expect(start.params).toMatchObject({ whenBusy: "queue", prompt: "then do this" });
    act(() => {
      start.resolve({ queued: true, queueItemId: 5 });
    });
    await flush();

    // The onQueued refresh's queueList answers with the server's row.
    client.nth("chat.queueList", 1).resolve({ items: [queueItem({ ID: 5, Prompt: "then do this" })] });
    await flush();

    expect(screen.getByTestId("composer-queue")).toBeInTheDocument();
    expect(screen.getByTestId("composer-queue")).toHaveTextContent("then do this");
    // No run entry was appended for a queued prompt: the timeline still
    // holds exactly the original live run.
    expect(within(screen.getByTestId("run-log-column")).getAllByRole("listitem").length).toBe(1);
  });

  it("idle send also passes whenBusy queue and starts the run", async () => {
    const whenBusy: (string | undefined)[] = [];
    renderComposer({
      onSubmit: async (_provider, _prompt, _permission, _thinkingLevel, busy) => {
        whenBusy.push(busy);
        return { kind: "started", runId: "run-1" };
      },
    });

    fireEvent.change(textarea(), { target: { value: "go" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();

    expect(whenBusy).toEqual(["queue"]);
  });

  it("busy send restores the draft when run.start fails", async () => {
    renderComposer({
      runningRunId: "run-1",
      onSubmit: async () => {
        throw new Error("daemon said no");
      },
    });

    fireEvent.change(textarea(), { target: { value: "queued text" } });
    fireEvent.click(screen.getByRole("button", { name: "Queue" }));
    await flush();

    expect(screen.getByText("daemon said no")).toBeInTheDocument();
    expect(textarea()).toHaveValue("queued text");
  });

  it("Cmd+Enter while running sends with whenBusy interrupt", async () => {
    const whenBusy: (string | undefined)[] = [];
    renderComposer({
      runningRunId: "run-1",
      onSubmit: async (_provider, _prompt, _permission, _thinkingLevel, busy) => {
        whenBusy.push(busy);
        return { kind: "started", runId: "run-2" };
      },
    });

    fireEvent.change(textarea(), { target: { value: "right now" } });
    fireEvent.keyDown(textarea(), { key: "Enter", metaKey: true });
    await flush();

    expect(whenBusy).toEqual(["interrupt"]);
  });

  it("steer_button_only_when_supported", async () => {
    const whenBusy: (string | undefined)[] = [];
    const { rerender } = renderComposer({
      runningRunId: "run-1",
      supportsSteer: true,
      onSubmit: async (_provider, _prompt, _permission, _thinkingLevel, busy) => {
        whenBusy.push(busy);
        return { kind: "steered", runId: "run-1", steerId: "s1" };
      },
    });

    fireEvent.change(textarea(), { target: { value: "nudge" } });
    const steer = screen.getByTestId("chat-steer-button");
    expect(steer).toBeInTheDocument();
    expect(steer).not.toBeDisabled();
    fireEvent.click(steer);
    await flush();
    expect(whenBusy).toEqual(["steer"]);

    // Enter still queues. The steer cleared the draft, so type again.
    fireEvent.change(textarea(), { target: { value: "later" } });
    fireEvent.keyDown(textarea(), { key: "Enter" });
    await flush();
    expect(whenBusy).toEqual(["steer", "queue"]);

    rerender({ runningRunId: "run-1", supportsSteer: false });
    fireEvent.change(textarea(), { target: { value: "nudge" } });
    expect(screen.queryByTestId("chat-steer-button")).not.toBeInTheDocument();

    rerender({ runningRunId: null, supportsSteer: true });
    fireEvent.change(textarea(), { target: { value: "nudge" } });
    expect(screen.queryByTestId("chat-steer-button")).not.toBeInTheDocument();
  });

  it("Send now button is absent when idle, and while running needs text", () => {
    const { rerender } = renderComposer({ runningRunId: null });
    fireEvent.change(textarea(), { target: { value: "hurry" } });
    expect(screen.queryByTestId("chat-send-now-button")).not.toBeInTheDocument();

    rerender({ runningRunId: "run-1" });
    expect(screen.getByTestId("chat-send-now-button")).toBeInTheDocument();

    fireEvent.change(textarea(), { target: { value: "" } });
    expect(screen.queryByTestId("chat-send-now-button")).not.toBeInTheDocument();
  });

  it("cancel button calls chat.queueCancel with the item id", async () => {
    const client = new FakeWsClient();
    const events = fakeEvents();
    renderPane(client, events);

    client.nth("run.list", 0).resolve([]);
    client.nth("chat.queueList", 0).resolve({ items: [queueItem({ ID: 5, Prompt: "waiting" })] });
    await flush();

    fireEvent.click(screen.getByRole("button", { name: "Cancel queued prompt: waiting" }));

    expect(client.calls.some((c) => c.method === "chat.queueCancel")).toBe(true);
    expect(client.calls.find((c) => c.method === "chat.queueCancel")!.params).toEqual({ itemId: 5 });
  });

  it("cancel button is keyboard operable and labelled with the prompt", async () => {
    const cancelled: number[] = [];
    renderComposer({
      queuedItems: [queueItem({ ID: 7, Prompt: "keyboard reachable prompt" })],
      onCancelQueued: (itemId) => {
        cancelled.push(itemId);
      },
    });

    // A real <button> with an accessible name is what makes Enter/Space
    // click it from the keyboard -- asserted structurally, plus the click.
    const button = screen.getByRole("button", { name: "Cancel queued prompt: keyboard reachable prompt" });
    expect(button.tagName).toBe("BUTTON");
    expect(button).not.toBeDisabled();
    expect(button).not.toHaveAttribute("tabindex", "-1");

    fireEvent.click(button);
    expect(cancelled).toEqual([7]);
  });

  it("queued items from the server do not fire client-side on run end", async () => {
    const client = new FakeWsClient();
    const events = fakeEvents();
    renderPane(client, events);

    client.nth("run.list", 0).resolve([runningSummary()]);
    client.nth("chat.queueList", 0).resolve({ items: [queueItem({ ID: 5, Prompt: "waiting" })] });
    await flush();

    // The live run ends (its attach reaches the terminal result).
    act(() => {
      client.nth("run.attach", 0).resolve({ runId: "run-live", stopReason: "end_turn" });
    });
    await flush();

    // A queued row exists and the run is over -- nothing client-side may
    // fire it; that would be a second run.start (there was never a first).
    expect(screen.getByTestId("composer-queue")).toHaveTextContent("waiting");
    expect(client.calls.filter((c) => c.method === "run.start")).toHaveLength(0);

    // The row leaves only when the server's snapshot says so.
    act(() => {
      events.emit("chat.queueUpdated", { chatId: 10, items: [] });
    });
    expect(screen.queryByTestId("composer-queue")).not.toBeInTheDocument();
  });

  it("a second submit while one is in flight sends once", async () => {
    const sends: string[] = [];
    renderComposer({
      onSubmit: async (_provider, prompt) => {
        sends.push(prompt);
        return new Promise(() => {});
      },
    });

    fireEvent.change(textarea(), { target: { value: "one at a time" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();

    // The submit is still unresolved (textarea disabled); a second Enter
    // and a second click must both be no-ops.
    fireEvent.keyDown(textarea(), { key: "Enter" });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();

    expect(sends).toEqual(["one at a time"]);
  });

  it("shows only the open chat's queue after a chat switch", async () => {
    const client = new FakeWsClient();
    const events = fakeEvents();
    const { rerender } = renderPane(client, events, 10);

    client.nth("run.list", 0).resolve([]);
    client.nth("chat.queueList", 0).resolve({ items: [queueItem({ ID: 5, ChatID: 10, Prompt: "chat ten's item" })] });
    await flush();
    expect(screen.getByTestId("composer-queue")).toHaveTextContent("chat ten's item");

    rerender(20);
    await flush();
    client.nth("chat.queueList", 1).resolve({ items: [] });
    await flush();
    expect(screen.queryByTestId("composer-queue")).not.toBeInTheDocument();

    // A late snapshot for the old chat must not resurrect its row.
    act(() => {
      events.emit("chat.queueUpdated", { chatId: 10, items: [queueItem({ ID: 5, ChatID: 10 })] });
    });
    expect(screen.queryByTestId("composer-queue")).not.toBeInTheDocument();
  });

  it("renders an auto-cancelled item's reason", () => {
    renderComposer({
      queuedItems: [queueItem({ ID: 5, Status: "cancelled", CancelKind: "auto", CancelReason: "delivery failed: queue is full" })],
    });

    expect(screen.getByText("Not sent")).toBeInTheDocument();
    expect(screen.getByText("delivery failed: queue is full")).toBeInTheDocument();
  });
});

describe("Composer diff-stat pill (Item 5)", () => {
  it("renders the pill when the task has changes, and clicking it opens the diff tab", () => {
    const onOpenDiff = vi.fn();
    renderComposer({
      git: gitWithDiff(2, 12, 3),
      onOpenDiff,
    });

    const pill = screen.getByTestId("composer-diff-stat");
    expect(pill).toHaveTextContent("+12");
    expect(pill).toHaveTextContent("\u22123"); // minus sign, not a hyphen

    fireEvent.click(pill);
    expect(onOpenDiff).toHaveBeenCalledTimes(1);
  });

  it("omits the pill when the task has no changes, no stat, or no diff tab to open", () => {
    const { rerender } = renderComposer({ git: gitWithDiff(0, 0, 0), onOpenDiff: vi.fn() });
    expect(screen.queryByTestId("composer-diff-stat")).not.toBeInTheDocument();

    // Changes exist but there is no Diff tab to jump to (no onOpenDiff).
    rerender({ git: gitWithDiff(1, 5, 0), onOpenDiff: undefined });
    expect(screen.queryByTestId("composer-diff-stat")).not.toBeInTheDocument();

    rerender({ git: undefined, onOpenDiff: vi.fn() });
    expect(screen.queryByTestId("composer-diff-stat")).not.toBeInTheDocument();
  });

  it("wraps the textarea and toolbar in one input card with no placeholder + button", () => {
    renderComposer({ git: gitWithDiff(1, 4, 1), onOpenDiff: vi.fn() });

    const card = screen.getByTestId("composer-card");
    expect(card).toContainElement(screen.getByLabelText("Prompt"));
    expect(card).toContainElement(screen.getByTestId("composer-model-picker"));
    expect(card).toContainElement(screen.getByTestId("chat-send-button"));
    // No dead affordances: Stop only exists while a run is live.
    expect(screen.queryByTestId("chat-stop-button")).not.toBeInTheDocument();
  });

  it("shows no Attach button until daemon.info reports attachment support (ADR-0038)", async () => {
    const client = new FakeWsClient();
    renderComposer({ client });
    // Without the field (an older daemon) there is no attach affordance at all.
    client.nth("daemon.info", 0).resolve({ version: "0.1.0" });
    await flush();
    expect(screen.queryByTestId("composer-attach-button")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Attach")).not.toBeInTheDocument();
    expect(screen.queryByTestId("attachment-tray")).not.toBeInTheDocument();
  });

  it("shows the Attach button when daemon.info carries attachment limits", async () => {
    const client = new FakeWsClient();
    renderComposer({ client });
    client.nth("daemon.info", 0).resolve({
      attachments: { maxCount: 10, maxImageBytes: 5 << 20, maxFileBytes: 10 << 20, maxTotalBytes: 10 << 20, maxMessageBytes: 16 << 20, images: ["image/png"] },
    });
    await flush();
    expect(screen.getByTestId("composer-attach-button")).toBeInTheDocument();
  });

  /** Applies profile `id` through the picker's pinned Profiles section (Back from the current provider's view reaches every profile). */
  async function applyProfileRow(id: number): Promise<void> {
    await openPickerRoot();
    fireEvent.click(await screen.findByTestId(`model-profile-row-${id}`));
    await flush();
  }

  // ADR-0014's Profiles picker: client-side seed of provider/permissionMode/
  // thinkingLevel from a saved profile, per the ADR's "How a profile is
  // applied" section.
  describe("Profiles picker (ADR-0014)", () => {
    it("offers no profile rows when profile.list resolves empty (AC15 regression)", async () => {
      const client = new FakeWsClient();
      renderComposer({ client });

      client.nth("profile.list", 0).resolve([]);
      await flush();

      await openPickerRoot();
      await screen.findByTestId("model-provider-glm");
      // No profile rows (and no No-agent row): only the empty-state Create profile row remains.
      expect(screen.queryByTestId(/^model-profile-row-/)).not.toBeInTheDocument();
      expect(screen.queryByTestId("model-no-agent")).not.toBeInTheDocument();
      expect(screen.getByTestId("model-profiles-empty")).toBeInTheDocument();
    });

    it("offers no profile rows while profile.list is still pending, and every other control works as before", async () => {
      const client = new FakeWsClient();
      const { submissions } = renderComposer({ client });

      // profile.list is left unresolved -- mirrors a daemon predating this
      // feature just as well as one that's merely slow to answer.
      await openPickerRoot();
      await screen.findByTestId("model-provider-glm");
      expect(screen.queryByTestId(/^model-profile-row-/)).not.toBeInTheDocument();
      expect(screen.getByTestId("model-profiles-empty")).toBeInTheDocument();
      fireEvent.keyDown(screen.getByTestId("model-search-input"), { key: "Escape" });
      await flush();

      fireEvent.change(textarea(), { target: { value: "still works" } });
      fireEvent.click(screen.getByRole("button", { name: "Send" }));
      await flush();

      expect(submissions).toEqual([{ provider: "claude-native", prompt: "still works", permissionMode: "", autoAccept: false }]);
    });

    it("selecting a profile seeds provider/permissionMode/autoAccept/thinkingLevel in one click", async () => {
      const client = new FakeWsClient();
      const sent: { provider: string; model?: string }[] = [];
      renderComposer({
        client,
        onSubmit: async (provider, _prompt, _perm, _t, _w, model) => {
          sent.push({ provider, model });
          return { kind: "started", runId: "run-test" };
        },
      });

      client.nth("provider.list", 0).resolve({
        providers: [SERVED_PROVIDERS.providers[0], { ...SERVED_PROVIDERS.providers[1], models: [{ id: "glm-5.3", label: "GLM 5.3" }] }],
      });
      client.nth("profile.list", 0).resolve([
        {
          ID: 1,
          Name: "UI work",
          Provider: "glm",
          PermissionMode: "accept_edits",
          AutoAccept: true,
          ThinkingLevel: "",
          Model: "glm-5.3",
          Notes: "",
          CreatedAt: "2026-09-25T00:00:00Z",
          UpdatedAt: "2026-09-25T00:00:00Z",
        },
      ]);
      await flush();

      await applyProfileRow(1);

      expect(screen.getByTestId("composer-model-picker")).toHaveAttribute("aria-label", "Model: GLM · GLM 5.3");
      expect(screen.getByLabelText("Permission mode")).toHaveTextContent("Accept Edits");
      expect(screen.getByTestId("composer-auto-accept")).toHaveAttribute("aria-pressed", "true");
      // The picker's profile row is now the checked one (run-config IA: the
      // toolbar tracks which agent is active, not just a one-time seed).
      await openPickerRoot();
      expect(await screen.findByTestId("model-profile-row-1")).toHaveAttribute("aria-selected", "true");
      fireEvent.keyDown(screen.getByTestId("model-search-input"), { key: "Escape" });
      await flush();

      fireEvent.change(textarea(), { target: { value: "go" } });
      fireEvent.click(screen.getByRole("button", { name: "Send" }));
      await flush();
      expect(sent).toEqual([{ provider: "glm", model: "glm-5.3" }]);
    });

    describe("profileId on run.start (ADR-0041 S2w)", () => {
      const seat = {
        ID: 3,
        Name: "Supervisor",
        Provider: "claude-native",
        PermissionMode: "",
        AutoAccept: false,
        ThinkingLevel: "",
        Model: "",
        Notes: "",
        CreatedAt: "2026-09-25T00:00:00Z",
        UpdatedAt: "2026-09-25T00:00:00Z",
      };

      async function setup(): Promise<{ sent: (number | undefined)[]; whenBusy: (string | undefined)[] }> {
        const client = new FakeWsClient();
        const sent: (number | undefined)[] = [];
        const whenBusy: (string | undefined)[] = [];
        renderComposer({
          client,
          onSubmit: async (_p, _t, _perm, _th, w, _m, _a, _pv, profileId) => {
            sent.push(profileId);
            whenBusy.push(w);
            return { kind: "started", runId: "run-test" };
          },
        });
        client.nth("profile.list", 0).resolve([seat]);
        await flush();
        return { sent, whenBusy };
      }

      it("a send with an applied profile includes profileId in the run.start params", async () => {
        const { sent } = await setup();
        await applyProfileRow(3);
        fireEvent.change(textarea(), { target: { value: "go" } });
        fireEvent.click(screen.getByRole("button", { name: "Send" }));
        await flush();
        expect(sent).toEqual([3]);
      });

      it("a send without one has no profileId key", async () => {
        const { sent } = await setup();
        fireEvent.change(textarea(), { target: { value: "go" } });
        fireEvent.click(screen.getByRole("button", { name: "Send" }));
        await flush();
        expect(sent).toEqual([undefined]);
      });

      it("a queued send includes it", async () => {
        const { sent, whenBusy } = await setup();
        await applyProfileRow(3);
        fireEvent.change(textarea(), { target: { value: "later" } });
        fireEvent.click(screen.getByRole("button", { name: "Send" }));
        await flush();
        // The plain submit hands whenBusy "queue" to the same onSubmit call that carries profileId.
        expect(whenBusy).toEqual(["queue"]);
        expect(sent).toEqual([3]);
      });
    });

    it("hand-editing a field after applying a profile marks the profile row custom, and ↺ restores the agent's values", async () => {
      const client = new FakeWsClient();
      const { submissions } = renderComposer({ client });

      client.nth("profile.list", 0).resolve([
        {
          ID: 1,
          Name: "UI work",
          Provider: "claude-native",
          PermissionMode: "plan",
          AutoAccept: false,
          ThinkingLevel: "",
          Notes: "",
          CreatedAt: "2026-09-25T00:00:00Z",
          UpdatedAt: "2026-09-25T00:00:00Z",
        },
      ]);
      await flush();

      await applyProfileRow(1);
      expect(screen.getByLabelText("Permission mode")).toHaveTextContent("Plan mode");
      expect(screen.queryByTestId("composer-agent-reset")).not.toBeInTheDocument();
      await openPickerRoot();
      expect(await screen.findByTestId("model-profile-row-1")).toHaveAttribute("aria-selected", "true");
      expect(screen.getByTestId("model-profile-row-1")).not.toHaveTextContent("custom");
      fireEvent.keyDown(screen.getByTestId("model-search-input"), { key: "Escape" });
      await flush();

      fireEvent.click(screen.getByLabelText("Permission mode"));
      fireEvent.click(await screen.findByRole("option", { name: "Accept file edits" }));
      await flush();
      expect(screen.getByLabelText("Permission mode")).toHaveTextContent("Accept file edits");
      // Hand-editing flips the applied profile's row to a "custom" badge
      // -- the change is a per-run override, not written back to the
      // stored profile (nothing here calls profile.update).
      await openPickerRoot();
      expect(await screen.findByTestId("model-profile-row-1")).toHaveTextContent("custom");
      fireEvent.keyDown(screen.getByTestId("model-search-input"), { key: "Escape" });
      await flush();
      expect(client.calls.some((c) => c.method === "profile.update")).toBe(false);

      // Sending still submits the hand-edited value -- the toolbar never
      // silently reverts an override the user made.
      fireEvent.change(textarea(), { target: { value: "go" } });
      fireEvent.click(screen.getByRole("button", { name: "Send" }));
      await flush();
      expect(submissions).toEqual([{ provider: "claude-native", prompt: "go", permissionMode: "acceptEdits", autoAccept: false }]);

      // The ↺ reset restores the picked agent's own stored values.
      fireEvent.click(screen.getByTestId("composer-agent-reset"));
      await flush();
      expect(screen.getByLabelText("Permission mode")).toHaveTextContent("Plan mode");
      expect(screen.queryByTestId("composer-agent-reset")).not.toBeInTheDocument();
      await openPickerRoot();
      expect(await screen.findByTestId("model-profile-row-1")).not.toHaveTextContent("custom");
    });

    it('the picker offers "No profile" and the Edit-profiles pencil, the latter opening Settings -> Profiles', async () => {
      const client = new FakeWsClient();
      renderComposer({ client });

      client.nth("profile.list", 0).resolve([
        {
          ID: 1,
          Name: "UI work",
          Provider: "claude-native",
          PermissionMode: "",
          AutoAccept: false,
          ThinkingLevel: "",
          Notes: "",
          CreatedAt: "2026-09-25T00:00:00Z",
          UpdatedAt: "2026-09-25T00:00:00Z",
        },
      ]);
      await flush();

      await applyProfileRow(1);
      await openPickerRoot();
      expect(await screen.findByTestId("model-profile-row-1")).toHaveAttribute("aria-selected", "true");
      fireEvent.keyDown(screen.getByTestId("model-search-input"), { key: "Escape" });
      await flush();

      await openPickerRoot();
      fireEvent.click(await screen.findByTestId("model-no-agent"));
      await flush();
      await openPickerRoot();
      expect(await screen.findByTestId("model-profile-row-1")).toHaveAttribute("aria-selected", "false");
      // "No agent" only shows while an agent is applied.
      expect(screen.queryByTestId("model-no-agent")).not.toBeInTheDocument();
      fireEvent.keyDown(screen.getByTestId("model-search-input"), { key: "Escape" });
      await flush();

      const onOpenSettings = vi.fn();
      window.addEventListener("smind:open-settings", onOpenSettings);
      await openPickerRoot();
      fireEvent.click(await screen.findByTestId("model-profiles-edit"));
      window.removeEventListener("smind:open-settings", onOpenSettings);

      expect(onOpenSettings).toHaveBeenCalledTimes(1);
      expect((onOpenSettings.mock.calls[0][0] as CustomEvent).detail).toEqual({ sectionId: "agents" });
    });
  });

  // run-config IA: the toolbar's state is persisted per task
  // (docs/design.md §9), and a task that's never had one persisted starts
  // from the ★ default agent (Settings -> Agents).
  describe("run-config persistence and the ★ default agent (run-config IA)", () => {
    const PROFILE = {
      ID: 1,
      Name: "UI work",
      Provider: "glm",
      PermissionMode: "",
      AutoAccept: true,
      ThinkingLevel: "",
      Notes: "",
      CreatedAt: "2026-09-25T00:00:00Z",
      UpdatedAt: "2026-09-25T00:00:00Z",
    };

    it("keeps a per-task run-config across a task switch, persisted to storage", async () => {
      const client = new FakeWsClient();
      const { rerender } = renderComposer({ client, taskId: 1 });
      client.nth("provider.list", 0).resolve({
        providers: [
          { id: "claude-native", label: "Claude Code" },
          { id: "glm", label: "GLM" },
        ],
      });
      await flush();

      await pickModel("glm");
      expect(window.localStorage.getItem("smind:run-config:1:10")).toContain('"provider":"glm"');

      // Task 2 has never had a run-config persisted -- starts from the
      // plain EMPTY_STATE default, not task 1's GLM pick.
      rerender({ taskId: 2 });
      await flush();
      expect(screen.getByTestId("composer-model-picker")).toHaveTextContent("Claude Code");

      // Switching back to task 1 reads its own persisted config back.
      rerender({ taskId: 1 });
      await flush();
      expect(screen.getByTestId("composer-model-picker")).toHaveTextContent("GLM");
    });

    it("a live change of the default agent does not alter a toolbar that has already seeded", async () => {
      useDefaultAgentStore.getState().set("1");
      const client = new FakeWsClient();
      renderComposer({ client, taskId: 5 });
      client.nth("provider.list", 0).resolve({
        providers: [
          { id: "claude-native", label: "Claude Code" },
          { id: "glm", label: "GLM" },
        ],
      });
      client.nth("profile.list", 0).resolve([PROFILE]);
      await flush();
      expect(screen.getByTestId("composer-model-picker")).toHaveTextContent("GLM");

      // Settings (or another tab) clears the ★ default: the already-seeded toolbar keeps its run config.
      await act(async () => useDefaultAgentStore.getState().set(null));
      await flush();
      expect(screen.getByTestId("composer-model-picker")).toHaveTextContent("GLM");
    });

    it("a task with no persisted run-config starts from the ★ default agent", async () => {
      useDefaultAgentStore.getState().set("1");
      const client = new FakeWsClient();
      renderComposer({ client, taskId: 5 });

      client.nth("provider.list", 0).resolve({
        providers: [
          { id: "claude-native", label: "Claude Code" },
          { id: "glm", label: "GLM" },
        ],
      });
      client.nth("profile.list", 0).resolve([PROFILE]);
      await flush();

      expect(screen.getByTestId("composer-model-picker")).toHaveTextContent("GLM");
      expect(screen.getByTestId("composer-auto-accept")).toHaveAttribute("aria-pressed", "true");
      await openPickerRoot();
      expect(await screen.findByTestId("model-profile-row-1")).toHaveAttribute("aria-selected", "true");
    });

    it("a task that already has a persisted run-config is not overridden by the ★ default agent", async () => {
      useDefaultAgentStore.getState().set("1");
      window.localStorage.setItem(
        "smind:run-config:5:10",
        JSON.stringify({ baseAgentId: null, custom: false, provider: "claude-native", permissionMode: "", autoAccept: false, thinkingLevel: "" }),
      );
      const client = new FakeWsClient();
      renderComposer({ client, taskId: 5 });

      client.nth("provider.list", 0).resolve({
        providers: [
          { id: "claude-native", label: "Claude Code" },
          { id: "glm", label: "GLM" },
        ],
      });
      client.nth("profile.list", 0).resolve([PROFILE]);
      await flush();

      expect(screen.getByTestId("composer-model-picker")).toHaveTextContent("Claude Code");
      await openPickerRoot();
      expect(await screen.findByTestId("model-profile-row-1")).toHaveAttribute("aria-selected", "false");
      expect(screen.queryByTestId("model-no-agent")).not.toBeInTheDocument();
    });

    it("a pre-ADR-0019 persisted run-config loads with the provider's default mode, never a mapped legacy policy (W2)", async () => {
      window.localStorage.setItem(
        "smind:run-config:5:10",
        JSON.stringify({ baseAgentId: null, custom: false, provider: "claude-native", approvalPolicy: "full-access", thinkingLevel: "extended" }),
      );
      const { submissions } = renderComposer({ taskId: 5 });

      expect(screen.getByLabelText("Permission mode")).toHaveTextContent("Accept file edits");
      expect(screen.getByLabelText("Thinking level")).toHaveTextContent("Extended");

      fireEvent.change(textarea(), { target: { value: "hi" } });
      fireEvent.click(screen.getByRole("button", { name: "Send" }));
      await flush();
      expect(submissions).toEqual([{ provider: "claude-native", prompt: "hi", permissionMode: "", autoAccept: false, thinkingLevel: "extended" }]);
      expect(window.localStorage.getItem("smind:run-config:5:10")).not.toContain("approvalPolicy");
    });
  });

  describe("bound provider (ADR-0016 P3: a chat's provider is immutable after its first run)", () => {
    it("lists every provider on a bound chat, with no switch button and no bound note (#1355 item 10)", async () => {
      const client = new FakeWsClient();
      renderComposer({ client, boundProvider: "glm" });
      client.nth("provider.list", 0).resolve({
        providers: [
          { id: "claude-native", label: "Claude Code" },
          { id: "glm", label: "GLM" },
        ],
      });
      await flush();

      const trigger = screen.getByTestId("composer-model-picker");
      expect(trigger).toHaveTextContent("GLM");
      expect(screen.queryByTestId("composer-switch-provider")).not.toBeInTheDocument();

      openPicker();
      expect(await screen.findByTestId("model-provider-claude-native")).toBeInTheDocument();
      expect(screen.queryByText(/Bound to GLM/)).not.toBeInTheDocument();
    });

    it("a cross-provider pick stages the switch, shows it on the trigger and toasts with Undo (#1355 item 10)", async () => {
      clearToasts();
      const client = new FakeWsClient();
      renderComposer({ client, boundProvider: "glm" });
      client.nth("provider.list", 0).resolve({
        providers: [
          { id: "claude-native", label: "Claude Code" },
          { id: "glm", label: "GLM" },
        ],
      });
      await flush();
      render(<Toaster />);

      openPicker();
      fireEvent.click(await screen.findByTestId("model-provider-claude-native"));
      fireEvent.click(await screen.findByTestId("model-row-claude-native:"));
      await flush();

      // The pick closes the picker and the trigger already shows the staged provider.
      expect(screen.queryByTestId("model-row-claude-native:")).not.toBeInTheDocument();
      expect(screen.getByTestId("composer-staged-switch")).toHaveTextContent("Claude Code");
      expect(screen.getByTestId("composer-model-picker")).toHaveTextContent("Claude Code");
      expect(await screen.findByText(/Switched to Claude Code · default model for the next turn/)).toBeInTheDocument();
      expect(screen.getByTestId("toast-host-center")).toHaveTextContent("Undo");

      fireEvent.click(screen.getByRole("button", { name: "Undo" }));
      await flush();
      expect(screen.queryByTestId("composer-staged-switch")).not.toBeInTheDocument();
      expect(screen.getByTestId("composer-model-picker")).toHaveTextContent("GLM");
    });
  });
});

describe("Composer redesign (composer-redesign plan)", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("composer card has no divider and the textarea is two rows", () => {
    renderComposer();
    expect(textarea()).toHaveAttribute("rows", "2");
    const card = screen.getByTestId("composer-card");
    expect(card.className).toContain("rounded-2xl");
    expect(screen.getByTestId("composer-toolbar-row").className).not.toMatch(/border-t|border-b/);
  });

  it("send is icon-only, labelled Send, disabled while empty", () => {
    renderComposer();
    const send = screen.getByRole("button", { name: "Send" });
    expect(send).toBeDisabled();
    expect(send).toHaveTextContent("");
    expect(send.querySelector("svg")).not.toBeNull();

    fireEvent.change(textarea(), { target: { value: "go" } });
    expect(send).toBeEnabled();
  });

  it("running shows Stop always, Queue and Send now only with text", () => {
    renderComposer({ runningRunId: "run-1" });
    expect(screen.getByRole("button", { name: "Stop" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Queue" })).toBeDisabled();
    expect(screen.queryByRole("button", { name: "Send now" })).not.toBeInTheDocument();

    fireEvent.change(textarea(), { target: { value: "next" } });
    expect(screen.getByRole("button", { name: "Queue" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Send now" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Stop" })).toBeEnabled();
  });

  it("Working chip shows while a run is live and hides when idle", () => {
    const { rerender } = renderComposer({ runningRunId: null });
    expect(screen.queryByTestId("composer-working-chip")).not.toBeInTheDocument();
    expect(screen.queryByTestId("composer-status-chips")).not.toBeInTheDocument();

    rerender({ runningRunId: "run-1" });
    expect(screen.getByTestId("composer-working-chip")).toHaveTextContent("Working…");

    rerender({ runningRunId: "run-1", waitingOnUser: true });
    expect(screen.getByTestId("composer-working-chip")).toHaveTextContent("Waiting for you…");
  });

  it("diff-stat chip compact-formats thousands and opens the diff", () => {
    const onOpenDiff = vi.fn();
    renderComposer({ git: gitWithDiff(40, 33500, 940), onOpenDiff });
    const chip = screen.getByTestId("composer-diff-stat");
    expect(chip).toHaveTextContent("+33.5k");
    expect(chip).toHaveTextContent("\u2212940");
    expect(chip).toHaveAttribute("aria-label", "Open diff: 33500 additions, 940 deletions");
    fireEvent.click(chip);
    expect(onOpenDiff).toHaveBeenCalledTimes(1);
  });

  it("composer.focus action focuses the textarea", () => {
    render(
      <KeyboardProvider>
        <Composer
          client={new FakeWsClient()}
          taskId={1}
          chatId={10}
          isDefaultChat
          boundProvider={null}
          connected
          runningRunId={null}
          queuedItems={[]}
          onCancelQueued={async () => {}}
          onSubmit={async () => ({ kind: "started", runId: "r" })}
          onStop={async () => {}}
        />
      </KeyboardProvider>,
    );
    expect(textarea()).not.toHaveFocus();
    // Ctrl+L: jsdom is not a mac, so Mod resolves to Ctrl.
    fireEvent.keyDown(document, { key: "l", code: "KeyL", ctrlKey: true });
    expect(textarea()).toHaveFocus();
  });

  it("placeholder does not advertise unsupported features", () => {
    const { rerender } = renderComposer();
    for (const running of [null, "run-1"]) {
      rerender({ runningRunId: running });
      const placeholder = textarea().getAttribute("placeholder") ?? "";
      expect(placeholder).not.toMatch(/@|\/command|\/skill|file/i);
    }
  });
});

describe("Composer prefill (Edit & resend)", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("a prefill with a new nonce sets the draft once and re-applies on the same text with a new nonce", async () => {
    const view = renderComposer({ prefill: { text: "first", nonce: 1 } });
    // A prefill present at mount is not applied.
    expect(textarea().value).toBe("");

    view.rerender({ prefill: { text: "first", nonce: 2 } });
    await flush();
    expect(textarea().value).toBe("first");
    expect(textarea()).toHaveFocus();
    await act(async () => {
      await new Promise((r) => setTimeout(r, 20));
    });
    expect(textarea().selectionStart).toBe("first".length);

    // Same nonce again (a re-render) does nothing, even after the user edits.
    fireEvent.change(textarea(), { target: { value: "edited" } });
    view.rerender({ prefill: { text: "first", nonce: 2 } });
    await flush();
    expect(textarea().value).toBe("edited");

    // Same text, new nonce: re-applied (appended after a blank line).
    view.rerender({ prefill: { text: "first", nonce: 3 } });
    await flush();
    expect(textarea().value).toBe("edited\n\nfirst");
  });
});

// Issue 1061: a claude-native instance with a custom ANTHROPIC_BASE_URL (an LLM gateway). provider.list serves
// its catalog with auto listed but disabled with the daemon's reason (AC16) and only the gateway-safe efforts
// (AC10); the built-in provider keeps auto and the full effort table.
describe("Composer on a Claude gateway instance (issue 1061)", () => {
  const GATEWAY_AUTO_REASON =
    "auto mode needs Anthropic's own safety check, which an LLM gateway usually cannot answer; use default or acceptEdits, or turn on this instance's allowGatewayAuto opt-in if your gateway forwards the check";
  const CLAUDE_MODES = SERVED_PROVIDERS.providers[0].modes;
  const ALL_EFFORTS = [{ id: "low" }, { id: "medium" }, { id: "high" }, { id: "xhigh" }, { id: "max" }];
  const GATEWAY_PROVIDERS = {
    providers: [
      { ...SERVED_PROVIDERS.providers[0], runner: "claude-native", models: [{ id: "opus", label: "Opus", default: true, efforts: ALL_EFFORTS }] },
      {
        id: "claude-gw",
        label: "Claude gateway",
        runner: "claude-native",
        extends: "claude-native",
        custom: true,
        defaultMode: "acceptEdits",
        liveModeSwitch: true,
        modes: CLAUDE_MODES.map((m) => (m.id === "auto" ? { ...m, disabled: true, disabledReason: GATEWAY_AUTO_REASON } : m)),
        models: [{ id: "opus", label: "Opus", default: true, efforts: ALL_EFFORTS.slice(0, 3) }],
      },
    ],
  };

  beforeEach(() => {
    window.localStorage.clear();
  });

  async function renderOnGateway() {
    const client = new FakeWsClient();
    const view = renderComposer({ client });
    client.nth("provider.list", 0).resolve(GATEWAY_PROVIDERS);
    await flush();
    await pickModel("claude-gw", "opus");
    return view;
  }

  async function send(prompt: string): Promise<void> {
    fireEvent.change(textarea(), { target: { value: prompt } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await flush();
  }

  it("mode picker shows auto disabled with the reason, refuses the pick, and still offers bypass", async () => {
    const { submissions } = await renderOnGateway();
    fireEvent.click(screen.getByLabelText("Permission mode"));
    const options = await screen.findAllByRole("option");
    expect(options.map((o) => o.getAttribute("aria-label"))).toEqual(["Accept file edits", "Always ask", "Plan mode", "Auto mode", "Bypass"]);
    const auto = options[3];
    expect(auto).toHaveAttribute("aria-disabled", "true");
    expect(auto).toHaveTextContent(GATEWAY_AUTO_REASON);
    expect(auto).toHaveAttribute("title", GATEWAY_AUTO_REASON);
    expect(options[4]).not.toHaveAttribute("aria-disabled", "true");
    fireEvent.click(auto);
    await flush();
    expect(screen.getByLabelText("Permission mode")).toHaveTextContent("Accept file edits");

    // Bypass is unchanged on the gateway (AC13): the list is still open after the refused pick.
    fireEvent.click(screen.getByRole("option", { name: "Bypass" }));
    await flush();
    await send("go");
    expect(submissions).toEqual([{ provider: "claude-gw", prompt: "go", permissionMode: "bypassPermissions", autoAccept: false }]);
  });

  it("the built-in provider's auto stays enabled next to the gateway instance", async () => {
    const client = new FakeWsClient();
    renderComposer({ client });
    client.nth("provider.list", 0).resolve(GATEWAY_PROVIDERS);
    await flush();
    fireEvent.click(screen.getByLabelText("Permission mode"));
    expect(await screen.findByRole("option", { name: "Auto mode" })).not.toHaveAttribute("aria-disabled", "true");
  });

  it("Shift+Tab never cycles into the disabled auto", async () => {
    const { submissions } = await renderOnGateway();
    const trigger = () => screen.getByLabelText("Permission mode");
    const labels: string[] = [];
    for (let i = 0; i < 5; i++) {
      fireEvent.keyDown(textarea(), { key: "Tab", shiftKey: true });
      labels.push(trigger().textContent ?? "");
    }
    expect(labels).toEqual(["Always ask", "Plan mode", "Bypass", "Accept file edits", "Always ask"]);
    await send("cycled");
    expect(submissions).toEqual([{ provider: "claude-gw", prompt: "cycled", permissionMode: "default", autoAccept: false }]);
  });

  it("offers only low, medium and high effort on the gateway and submits the picked effort id", async () => {
    const { submissions } = await renderOnGateway();
    fireEvent.click(screen.getByLabelText("Thinking level"));
    const options = await screen.findAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual(["Off", "Standard", "Extended", "Low", "Medium", "High"]);
    fireEvent.click(options[5]);
    await flush();
    await send("think");
    expect(submissions).toEqual([{ provider: "claude-gw", prompt: "think", permissionMode: "", autoAccept: false, thinkingLevel: "high" }]);
  });

  it("an effort the gateway does not list is dropped when switching to it from the built-in provider", async () => {
    const client = new FakeWsClient();
    const { submissions } = renderComposer({ client });
    client.nth("provider.list", 0).resolve(GATEWAY_PROVIDERS);
    await flush();
    await pickModel("claude-native", "opus");
    fireEvent.click(screen.getByLabelText("Thinking level"));
    fireEvent.click(await screen.findByRole("option", { name: "Max" }));
    await flush();
    expect(screen.getByLabelText("Thinking level")).toHaveTextContent("Max");
    await send("max on the built-in");
    await pickModel("claude-gw", "opus");
    expect(screen.getByLabelText("Thinking level")).toHaveTextContent("Standard");
    await send("on the gateway");
    expect(submissions).toEqual([
      { provider: "claude-native", prompt: "max on the built-in", permissionMode: "", autoAccept: false, thinkingLevel: "max" },
      { provider: "claude-gw", prompt: "on the gateway", permissionMode: "", autoAccept: false },
    ]);
  });
});
