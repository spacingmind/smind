import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { HomeLanding } from "@/components/home/home-landing";
import { GREETINGS, greetingBucket } from "@/lib/greeting";
import { renderWithClientProp as render } from "@/test/render-with-daemon";
import type { ProviderInfo, Task, Workspace } from "@/lib/types";
import type { WsClientLike } from "@/lib/ws-client";
import { useHomeProjectStore } from "@/stores/home-project-store";
import { useHomeRunConfigStore } from "@/stores/home-run-config-store";
import { useGetStartedDismissedStore } from "@/stores/get-started-store";
import { OFFICE_SUGGESTED_PROMPTS } from "@/lib/suggested-prompts";
import { useInterfaceModeStore } from "@/stores/interface-mode-store";
import { usePendingSendStore } from "@/stores/pending-send-store";
import { attachmentDraftKey, HOME_ATTACHMENT_KEY, useComposerAttachmentsStore } from "@/stores/composer-attachments-store";
import type { AttachmentLimits, Chat } from "@/lib/types";

function ws(ID: number, Title: string): Workspace {
  return { vcs: "git", ID, Title, Path: `/repos/${Title.toLowerCase()}`, RoutingPolicy: "", CreatedAt: "", UpdatedAt: "" };
}

const THREE = [ws(1, "Alpha"), ws(2, "Beta"), ws(3, "Gamma")];
const SEVEN = [ws(1, "Alpha"), ws(2, "Beta"), ws(3, "Gamma"), ws(4, "Delta"), ws(5, "Epsilon"), ws(6, "Zeta"), ws(7, "Eta")];

const PROVIDERS: ProviderInfo[] = [
  {
    id: "claude-native",
    label: "Claude Code",
    defaultMode: "acceptEdits",
    liveModeSwitch: true,
    modes: [
      { id: "acceptEdits", label: "Accept file edits" },
      { id: "default", label: "Always ask" },
      { id: "plan", label: "Plan mode" },
    ],
    models: [{ id: "claude-opus-5-5", label: "Opus 5.5" }],
  },
];

function fakeClient() {
  const task = { ID: 42, WorkspaceID: 2, Title: "Fix the bug" } as Task;
  const call = vi.fn<(method: string, _params?: unknown) => Promise<unknown>>(async (method: string) => {
    if (method === "provider.list") return { providers: PROVIDERS };
    if (method === "provider.test") return { ok: true, detail: "ok" };
    if (method === "profile.list" || method === "run.list") return [];
    return task;
  });
  return { client: { call, callStream: vi.fn() } as unknown as WsClientLike, call, task };
}

function renderHome(props: Partial<React.ComponentProps<typeof HomeLanding>> = {}) {
  const { client, call, task } = fakeClient();
  const onCreated = vi.fn();
  const utils = render(<HomeLanding client={client} connected workspaces={THREE} onCreated={onCreated} {...props} />);
  return { ...utils, call, task, onCreated };
}

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 5; i++) await Promise.resolve();
  });
}

function createCalls(call: { mock: { calls: unknown[][] } }) {
  return call.mock.calls.filter(([m]) => m === "task.create");
}

function type(text: string) {
  fireEvent.change(screen.getByLabelText("Prompt"), { target: { value: text } });
}

function pick(id: number) {
  fireEvent.click(screen.getByTestId("home-project-chip"));
  fireEvent.click(screen.getByTestId(`home-project-option-${id}`));
}

describe("HomeLanding", () => {
  beforeEach(() => {
    window.localStorage.clear();
    useHomeProjectStore.getState().reload();
    useHomeRunConfigStore.getState().reload();
    useGetStartedDismissedStore.getState().reload();
    usePendingSendStore.setState({ entry: null });
  });
  afterEach(() => {
    cleanup();
    window.localStorage.clear();
    useHomeProjectStore.getState().reload();
    useHomeRunConfigStore.getState().reload();
    useGetStartedDismissedStore.getState().reload();
    usePendingSendStore.setState({ entry: null });
  });

  it("renders mark, greeting, project chip and composer", () => {
    renderHome();
    expect(screen.getByTestId("home-illustration")).toBeInTheDocument();
    expect(GREETINGS[greetingBucket(new Date().getHours())]).toContain(screen.getByRole("heading", { level: 1 }).textContent);
    expect(screen.getByTestId("home-project-chip")).toHaveTextContent("Alpha");
    expect(screen.getByTestId("home-composer-card")).toContainElement(screen.getByLabelText("Prompt"));
  });

  it("submit creates a task in the chosen project and selects it", async () => {
    const { call, task, onCreated } = renderHome();
    pick(2);
    type("Fix the bug");
    fireEvent.click(screen.getByTestId("home-send-button"));
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith(task));
    expect(call).toHaveBeenCalledWith("task.create", { workspaceId: 2, title: "Fix the bug" });
  });

  it("submit seeds the composer draft with the prompt", async () => {
    const { onCreated } = renderHome();
    const prompt = "Fix the bug\n\nIt crashes on start";
    type(prompt);
    fireEvent.click(screen.getByTestId("home-send-button"));
    await waitFor(() => expect(onCreated).toHaveBeenCalled());
    expect(window.localStorage.getItem("smind:composer-draft:42")).toBe(prompt);
  });

  it("title is the first line truncated to 60 chars", async () => {
    const { call, onCreated } = renderHome();
    type(`${"a".repeat(100)}\nsecond`);
    fireEvent.click(screen.getByTestId("home-send-button"));
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    const title = (createCalls(call)[0][1] as { title: string }).title;
    expect(title).toHaveLength(60);
    expect(title.endsWith("…")).toBe(true);

    type("\n  Second   line  ");
    fireEvent.click(screen.getByTestId("home-send-button"));
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(2));
    expect((createCalls(call)[1][1] as { title: string }).title).toBe("Second line");
  });

  it("send is disabled when empty, offline or without projects", () => {
    const empty = renderHome();
    expect(screen.getByTestId("home-send-button")).toBeDisabled();
    empty.unmount();

    const offline = renderHome({ connected: false });
    expect(screen.getByLabelText("Prompt")).toBeDisabled();
    expect(screen.getByTestId("home-send-button")).toBeDisabled();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    offline.unmount();

    // No project: the composer is not rendered at all (the first-run cards stand in, see first-run-cards.test.tsx).
    renderHome({ workspaces: [] });
    expect(screen.queryByLabelText("Prompt")).not.toBeInTheDocument();
    expect(screen.queryByTestId("home-send-button")).not.toBeInTheDocument();
  });

  it("no ready agent disables the composer with the sign-in placeholder and names the CLI", async () => {
    const { call } = fakeClient();
    call.mockImplementation(async (method: string) => {
      if (method === "provider.list") return { providers: PROVIDERS };
      if (method === "provider.test") return { ok: false, detail: '"claude" not found on PATH' };
      if (method === "profile.list" || method === "run.list") return [];
      return {};
    });
    render(
      <HomeLanding client={{ call, callStream: vi.fn() } as unknown as WsClientLike} connected workspaces={THREE} onCreated={vi.fn()} />,
    );
    expect(await screen.findByText(/\d+ not installed/)).toBeInTheDocument();
    expect(await screen.findByPlaceholderText("Sign in to an agent to start a task")).toBeInTheDocument();
    expect(screen.getByLabelText("Prompt")).toBeDisabled();
    expect(screen.getByTestId("home-send-button")).toBeDisabled();
  });

  it("readiness unknown (provider.test pending) keeps the composer enabled once a project exists", async () => {
    const { call } = fakeClient();
    call.mockImplementation(async (method: string) => {
      if (method === "provider.list") return { providers: PROVIDERS };
      if (method === "provider.test") return new Promise(() => {});
      if (method === "profile.list" || method === "run.list") return [];
      return {};
    });
    render(
      <HomeLanding client={{ call, callStream: vi.fn() } as unknown as WsClientLike} connected workspaces={THREE} onCreated={vi.fn()} />,
    );
    await waitFor(() => expect(call).toHaveBeenCalledWith("provider.test", { provider: "claude-native" }));
    expect(screen.getByLabelText("Prompt")).toBeEnabled();
    expect(screen.getByPlaceholderText("Describe a task for the agent…")).toBeInTheDocument();
  });

  it("the get-started card disappears once an agent is ready and a project exists", async () => {
    renderHome();
    await waitFor(() => expect(screen.queryByTestId("get-started-card")).not.toBeInTheDocument());
  });

  it("disconnected with a cause shows the notice with Retry and the serve hint (AC1)", () => {
    const onRetryConnect = vi.fn();
    renderHome({ connected: false, connectionError: "The daemon isn't running or isn't reachable.", connectionDetail: "Failed to fetch", onRetryConnect });

    const notice = screen.getByRole("alert");
    expect(notice).toHaveTextContent("The daemon isn't running or isn't reachable.");
    expect(screen.getByTitle("Failed to fetch")).toBeInTheDocument();
    expect(notice).toHaveTextContent("Start it with smind serve");
    fireEvent.click(within(notice).getByRole("button", { name: "Retry connection" }));
    expect(onRetryConnect).toHaveBeenCalledTimes(1);
  });

  it("disconnected shows no Get started card (nothing can be checked)", () => {
    renderHome({ connected: false, workspaces: [] });
    expect(screen.queryByTestId("get-started-card")).toBeNull();
  });

  it("connected, or disconnected without a cause, shows no notice", () => {
    const online = renderHome({ connectionError: "stale" });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    online.unmount();

    renderHome({ connected: false });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("project menu filters by search and picks a project", async () => {
    const small = renderHome();
    fireEvent.click(screen.getByTestId("home-project-chip"));
    expect(screen.queryByTestId("home-project-search")).not.toBeInTheDocument();
    small.unmount();

    const { call, onCreated } = renderHome({ workspaces: SEVEN });
    fireEvent.click(screen.getByTestId("home-project-chip"));
    fireEvent.change(screen.getByTestId("home-project-search"), { target: { value: "ta" } });
    const options = within(screen.getByRole("listbox")).getAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual([
      expect.stringContaining("Beta"),
      expect.stringContaining("Delta"),
      expect.stringContaining("Zeta"),
      expect.stringContaining("Eta"),
    ]);
    fireEvent.click(screen.getByTestId("home-project-option-4"));
    type("Ship it");
    fireEvent.click(screen.getByTestId("home-send-button"));
    await waitFor(() => expect(onCreated).toHaveBeenCalled());
    expect(call).toHaveBeenCalledWith("task.create", { workspaceId: 4, title: "Ship it" });
  });

  it("project choice is remembered", () => {
    const first = renderHome();
    pick(3);
    expect(screen.getByTestId("home-project-chip")).toHaveTextContent("Gamma");
    first.unmount();

    renderHome();
    expect(screen.getByTestId("home-project-chip")).toHaveTextContent("Gamma");
  });

  it("Add project calls the handler", () => {
    const onAddProject = vi.fn();
    renderHome({ onAddProject });
    fireEvent.click(screen.getByTestId("home-project-chip"));
    fireEvent.click(screen.getByTestId("home-project-add"));
    expect(onAddProject).toHaveBeenCalledTimes(1);
  });

  it("landing submit creates and sends once", async () => {
    const { call, onCreated } = renderHome();
    await flush();
    type("Fix the bug");
    const send = screen.getByTestId("home-send-button");
    fireEvent.click(send);
    fireEvent.click(send);
    fireEvent.submit(screen.getByTestId("home-composer"));
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
    expect(call.mock.calls.filter(([m]) => m === "task.create")).toHaveLength(1);
    expect(call.mock.calls.some(([m]) => m === "run.start")).toBe(false);
    const entry = usePendingSendStore.getState().entry;
    expect(entry?.taskId).toBe(42);
    expect(entry?.config.provider).toBe("claude-native");
    expect(window.localStorage.getItem("smind:composer-draft:42")).toBe("Fix the bug");
  });

  it("send failure keeps the draft", async () => {
    const { call, onCreated } = renderHome();
    await flush();
    call.mockImplementation(async (method: string) => {
      if (method === "task.create") throw new Error("boom");
      return method === "provider.list" ? { providers: PROVIDERS } : [];
    });
    type("Fix the bug");
    fireEvent.click(screen.getByTestId("home-send-button"));
    expect(await screen.findByRole("alert")).toHaveTextContent("boom");
    expect(screen.getByLabelText("Prompt")).toHaveValue("Fix the bug");
    expect(usePendingSendStore.getState().entry).toBeNull();
    expect(onCreated).not.toHaveBeenCalled();
    expect(window.localStorage.getItem("smind:composer-draft:42")).toBeNull();
  });

  it("landing chips apply to the created chat", async () => {
    const { onCreated } = renderHome();
    await flush();
    fireEvent.click(screen.getByLabelText("Permission mode"));
    const options = await screen.findAllByRole("option");
    fireEvent.click(options.find((o) => (o.getAttribute("aria-label") ?? o.textContent) === "Plan mode")!);
    await flush();
    type("Plan it");
    fireEvent.click(screen.getByTestId("home-send-button"));
    await waitFor(() => expect(onCreated).toHaveBeenCalled());
    const entry = usePendingSendStore.getState().entry;
    expect(entry?.config.permissionMode).toBe("plan");
    expect(JSON.stringify(entry)).not.toContain("chatId");
  });

  it("chips default to the last used", async () => {
    useHomeRunConfigStore.getState().set({
      baseAgentId: null,
      custom: true,
      provider: "claude-native",
      permissionMode: "plan",
      autoAccept: false,
      thinkingLevel: "",
      model: "",
    });
    const { onCreated } = renderHome();
    await flush();
    expect(screen.getByLabelText("Permission mode")).toHaveTextContent("Plan mode");
    type("Again");
    fireEvent.click(screen.getByTestId("home-send-button"));
    await waitFor(() => expect(onCreated).toHaveBeenCalled());
    expect(usePendingSendStore.getState().entry?.config).toMatchObject({ provider: "claude-native", permissionMode: "plan" });
  });
});

describe("HomeLanding effort chip", () => {
  beforeEach(() => {
    window.localStorage.clear();
    useHomeProjectStore.getState().reload();
    useHomeRunConfigStore.getState().reload();
    useGetStartedDismissedStore.getState().reload();
    usePendingSendStore.setState({ entry: null });
  });
  afterEach(() => {
    cleanup();
    window.localStorage.clear();
    useHomeProjectStore.getState().reload();
    useHomeRunConfigStore.getState().reload();
    useGetStartedDismissedStore.getState().reload();
    usePendingSendStore.setState({ entry: null });
  });

  it("home_effort_chip_renders_and_level_reaches_pending_send", async () => {
    const { onCreated } = renderHome();
    await flush();
    fireEvent.click(screen.getByLabelText("Thinking level"));
    const options = await screen.findAllByRole("option");
    fireEvent.click(options.find((o) => o.textContent === "Extended")!);
    await flush();
    type("Think hard");
    fireEvent.click(screen.getByTestId("home-send-button"));
    await waitFor(() => expect(onCreated).toHaveBeenCalled());
    expect(usePendingSendStore.getState().entry?.config.thinkingLevel).toBe("extended");
  });

  it("home_effort_chip_hidden_when_provider_has_no_levels", async () => {
    const { call } = fakeClient();
    call.mockImplementation(async (method: string) => {
      if (method === "provider.list") return { providers: [{ id: "glm", label: "GLM", models: [{ id: "glm-5", label: "GLM 5" }] }] };
      if (method === "provider.test") return { ok: true, detail: "ok" };
      return [];
    });
    useHomeRunConfigStore.getState().set({ baseAgentId: null, custom: false, provider: "glm", permissionMode: "", autoAccept: false, thinkingLevel: "", model: "" });
    render(<HomeLanding client={{ call, callStream: vi.fn() } as unknown as WsClientLike} connected workspaces={THREE} onCreated={vi.fn()} />);
    await flush();
    expect(screen.queryByLabelText("Thinking level")).not.toBeInTheDocument();
  });
});

const LIMITS: AttachmentLimits = {
  maxCount: 5,
  maxImageBytes: 1 << 20,
  maxFileBytes: 1 << 20,
  maxTotalBytes: 4 << 20,
  maxMessageBytes: 16 << 20,
  images: ["image/png", "image/jpeg", "image/gif", "image/webp"],
};

function attachClient(limits: AttachmentLimits | null, chats: Chat[] | Error = [{ ID: 7, TaskID: 42, ArchivedAt: null } as unknown as Chat]) {
  const { call, task } = fakeClient();
  call.mockImplementation(async (method: string) => {
    if (method === "provider.list") return { providers: PROVIDERS };
    if (method === "provider.test") return { ok: true, detail: "ok" };
    if (method === "daemon.info") return limits ? { attachments: limits } : {};
    if (method === "chat.list") {
      if (chats instanceof Error) throw chats;
      return chats;
    }
    if (method === "profile.list" || method === "run.list") return [];
    return task;
  });
  const onCreated = vi.fn();
  render(<HomeLanding client={{ call, callStream: vi.fn() } as unknown as WsClientLike} connected workspaces={THREE} onCreated={onCreated} />);
  return { call, task, onCreated };
}

describe("HomeLanding attachments", () => {
  beforeEach(() => {
    window.localStorage.clear();
    useHomeProjectStore.getState().reload();
    useHomeRunConfigStore.getState().reload();
    useGetStartedDismissedStore.getState().reload();
    usePendingSendStore.setState({ entry: null });
    useComposerAttachmentsStore.setState({ byKey: {}, mentions: {} });
  });
  afterEach(() => {
    cleanup();
    window.localStorage.clear();
    useHomeProjectStore.getState().reload();
    useHomeRunConfigStore.getState().reload();
    useGetStartedDismissedStore.getState().reload();
    usePendingSendStore.setState({ entry: null });
    useComposerAttachmentsStore.setState({ byKey: {}, mentions: {} });
  });

  it("home_attach_hidden_without_daemon_support", async () => {
    attachClient(null);
    await flush();
    expect(screen.queryByTestId("composer-attach-button")).not.toBeInTheDocument();
    expect(screen.queryByTestId("home-attach-input")).not.toBeInTheDocument();
    expect(screen.queryByTestId("attachment-tray")).not.toBeInTheDocument();
  });

  it("home_attachments_move_to_the_new_tasks_draft_key", async () => {
    const { onCreated } = attachClient(LIMITS);
    await flush();
    expect(screen.getByTestId("composer-attach-button")).toBeInTheDocument();
    const file = new File([new Uint8Array(4)], "notes.txt", { type: "text/plain" });
    fireEvent.change(await screen.findByTestId("home-attach-input"), { target: { files: [file] } });
    expect(useComposerAttachmentsStore.getState().byKey[HOME_ATTACHMENT_KEY]).toHaveLength(1);
    type("Read the notes");
    fireEvent.click(screen.getByTestId("home-send-button"));
    await waitFor(() => expect(onCreated).toHaveBeenCalled());
    const { byKey } = useComposerAttachmentsStore.getState();
    expect(byKey[attachmentDraftKey(42, 7)]).toHaveLength(1);
    expect(byKey[attachmentDraftKey(42, 7)][0]).toMatchObject({ name: "notes.txt" });
    expect(byKey[HOME_ATTACHMENT_KEY]).toBeUndefined();
  });

  it("a failed chat.list leaves the files in the home tray and does not open the task", async () => {
    const { onCreated } = attachClient(LIMITS, new Error("no chats"));
    await flush();
    fireEvent.change(await screen.findByTestId("home-attach-input"), { target: { files: [new File([new Uint8Array(4)], "a.txt", { type: "text/plain" })] } });
    type("Go");
    fireEvent.click(screen.getByTestId("home-send-button"));
    expect(await screen.findByRole("alert")).toHaveTextContent("no chats");
    expect(onCreated).not.toHaveBeenCalled();
    expect(useComposerAttachmentsStore.getState().byKey[HOME_ATTACHMENT_KEY]).toHaveLength(1);
    expect(usePendingSendStore.getState().entry).toBeNull();
  });
});

describe("HomeLanding chip labels", () => {
  afterEach(() => {
    cleanup();
    window.localStorage.clear();
    useGetStartedDismissedStore.getState().reload();
  });

  it("home_chip_labels_visible_below_sm", async () => {
    renderHome();
    await flush();
    const model = screen.getByTestId("composer-model-picker");
    const thinking = screen.getByLabelText("Thinking level");
    const mode = screen.getByLabelText("Permission mode");
    expect(model.querySelector(":scope > span")).toHaveTextContent("Claude Code");
    expect(model.querySelector(":scope > span")?.className).not.toContain("max-sm:hidden");
    for (const trigger of [thinking, mode]) {
      expect(trigger.className).not.toContain("max-sm:[&>span]:hidden!");
      expect(trigger.className).not.toContain("size-11");
    }
    expect(thinking).toHaveTextContent("Standard");
    expect(mode).toHaveTextContent("Accept file edits");
    // The chips wrap onto their own row first below sm; send stays on the right of the bottom row.
    expect(screen.getByTestId("home-run-chips").className).toContain("max-sm:order-first");
    expect(screen.getByTestId("home-run-chips").className).toContain("max-sm:w-full");
    expect(screen.getByTestId("home-send-button").className).toContain("ml-auto");
  });
});

describe("HomeLanding office suggestions", () => {
  beforeEach(() => {
    window.localStorage.clear();
    useInterfaceModeStore.getState().reload();
    useHomeProjectStore.getState().reload();
    useHomeRunConfigStore.getState().reload();
    useGetStartedDismissedStore.getState().reload();
    usePendingSendStore.setState({ entry: null });
  });
  afterEach(() => {
    cleanup();
    window.localStorage.clear();
    useInterfaceModeStore.getState().reload();
  });

  it("coding mode shows no suggestion chips", () => {
    renderHome();
    expect(screen.queryByTestId("home-suggestions")).toBeNull();
  });

  it("four_chips_fill_never_send", async () => {
    useInterfaceModeStore.getState().set("office");
    const { call } = renderHome();
    await flush();
    const chips = screen.getAllByTestId("home-suggestion");
    expect(chips.map((c) => c.textContent)).toEqual([...OFFICE_SUGGESTED_PROMPTS]);
    expect(chips).toHaveLength(4);
    fireEvent.click(chips[1]);
    await flush();
    expect((screen.getByLabelText("Prompt") as HTMLTextAreaElement).value).toBe(OFFICE_SUGGESTED_PROMPTS[1]);
    expect(createCalls(call)).toHaveLength(0);
    expect(call.mock.calls.map(([m]) => m)).not.toContain("run.start");
  });

  describe("first run: no project registered (plan PR 3)", () => {
    it("zero-projects-shows-two-action-cards-and-no-composer", () => {
      renderHome({ workspaces: [] });
      const cards = screen.getByTestId("first-run-cards");
      expect(within(cards).getByTestId("first-run-card-project")).toHaveTextContent("Add a project");
      expect(within(cards).getByTestId("first-run-card-providers")).toHaveTextContent("Set up providers");
      expect(screen.queryByTestId("home-composer")).not.toBeInTheDocument();
      expect(screen.queryByLabelText("Prompt")).not.toBeInTheDocument();
      expect(screen.queryByTestId("home-project-chip")).not.toBeInTheDocument();
      expect(screen.queryByTestId("get-started-card")).not.toBeInTheDocument(); // the cards replace it, not stack on it
    });

    it("first-project-brings-the-composer-back", () => {
      const { rerender, call } = renderHome({ workspaces: [] });
      expect(screen.getByTestId("first-run-cards")).toBeInTheDocument();
      rerender(<HomeLanding client={{ call, callStream: vi.fn() } as unknown as WsClientLike} connected workspaces={[ws(1, "Alpha")]} onCreated={vi.fn()} />);
      expect(screen.queryByTestId("first-run-cards")).not.toBeInTheDocument();
      expect(screen.getByTestId("home-composer")).toBeInTheDocument();
      expect(screen.getByLabelText("Prompt")).toBeInTheDocument();
    });

    it("a workspace list that has not arrived yet shows the composer, not the cards (no flash for a returning user)", () => {
      renderHome({ workspaces: [], workspacesLoaded: false });
      expect(screen.queryByTestId("first-run-cards")).not.toBeInTheDocument();
      expect(screen.getByTestId("home-composer")).toBeInTheDocument();
    });

    it("a disconnected daemon shows no cards (the connection notice is the story)", () => {
      renderHome({ workspaces: [], connected: false, connectionError: "Can't reach the daemon" });
      expect(screen.queryByTestId("first-run-cards")).not.toBeInTheDocument();
      expect(screen.getByTestId("home-connection-notice")).toBeInTheDocument();
    });

    it("the Add a project card runs the same handler the Get started row runs", () => {
      const onAddProject = vi.fn();
      renderHome({ workspaces: [], onAddProject });
      fireEvent.click(screen.getByTestId("first-run-add-project"));
      expect(onAddProject).toHaveBeenCalledTimes(1);
    });
  });
});
