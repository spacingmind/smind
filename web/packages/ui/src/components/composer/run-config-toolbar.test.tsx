import { act, useRef, type ReactNode } from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { RunConfigToolbar, useRunConfig, type LiveRunControls, type RunConfigState } from "@/components/composer/run-config-toolbar";
import { DaemonQueryProvider } from "@/lib/query/daemon-query-provider";
import { createQueryClient } from "@/lib/query/query-client";
import { queryKeys } from "@/lib/query-keys";
import type { AgentProfile, ProviderInfo, RunSummary } from "@/lib/types";
import { useDefaultAgentStore } from "@/stores/default-agent-store";
import { useProvidersViewStore } from "@/stores/providers-view-store";

/** The same served catalog shape composer.test.tsx stubs provider.list with: Claude's mode list is static, GLM's ACP auto-accept is on. */
const SERVED_PROVIDERS: ProviderInfo[] = [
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
    models: [{ id: "claude-opus-5-5", label: "Opus 5.5" }],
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
    models: [{ id: "glm-5.3", label: "GLM 5.3" }],
  },
];

const PROFILE: AgentProfile = {
  ID: 7,
  Name: "Agent 7",
  Provider: "claude-native",
  PermissionMode: "",
  AutoAccept: false,
  ThinkingLevel: "",
  Notes: "",
  CreatedAt: "2026-01-01T00:00:00Z",
  UpdatedAt: "2026-01-01T00:00:00Z",
};

function toolbarProps(over: Partial<React.ComponentProps<typeof RunConfigToolbar>> = {}) {
  return { taskId: 1, chatId: 10, profiles: [PROFILE], providers: SERVED_PROVIDERS, ...over };
}

function Parts() {
  return (
    <>
      <RunConfigToolbar.ModelPicker />
      <RunConfigToolbar.Mode />
      <RunConfigToolbar.Thinking />
    </>
  );
}

function renderToolbar(over: Partial<React.ComponentProps<typeof RunConfigToolbar>> = {}, queryClient = createQueryClient()) {
  const props = toolbarProps(over);
  // No daemon client: the shared run-list query stays disabled unless a test seeds it into queryClient.
  const wrapper = ({ children }: { children: ReactNode }) => (
    <DaemonQueryProvider queryClient={queryClient} client={null} events={null}>
      {children}
    </DaemonQueryProvider>
  );
  return { props, rerender: render(<RunConfigToolbar {...props}><Parts /></RunConfigToolbar>, { wrapper }).rerender };
}

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

/** Picks `modelId` ("" = the provider's default row) of `providerId` through the combined picker: open, drill into the provider if the root shows, click the row. */
async function pickModel(providerId: string, modelId = ""): Promise<void> {
  fireEvent.click(screen.getByTestId("composer-model-picker"));
  // The popover opens on the current provider's view: go back to the root when the target is another provider's.
  const back = screen.queryByTestId("model-picker-back");
  if (back && !screen.queryByTestId(`model-row-${providerId}:${modelId}`)) fireEvent.click(back);
  const drill = screen.queryByTestId(`model-provider-${providerId}`);
  if (drill) fireEvent.click(drill);
  fireEvent.click(await screen.findByTestId(`model-row-${providerId}:${modelId}`));
  await flush();
}

/** Picks `optionText` from the Radix Select labelled `label` (same interaction shape composer.test.tsx uses). */
async function pick(label: string, optionText: string): Promise<void> {
  fireEvent.click(screen.getByLabelText(label));
  const options = await screen.findAllByRole("option");
  const target = options.find((o) => (o.getAttribute("aria-label") ?? o.textContent) === optionText);
  expect(target).toBeTruthy();
  fireEvent.click(target!);
  await flush();
}

// The picker trigger is an Astryx Button that wraps its children in its own spans, so
// the label span is no longer a direct child: find our own truncating label span.
const pickerLabel = (trigger: HTMLElement) => trigger.querySelector("span.truncate");

describe("RunConfigToolbar pills", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("pills render an icon, the label and a chevron", () => {
    renderToolbar();

    for (const trigger of [screen.getByTestId("composer-model-picker"), screen.getByLabelText("Permission mode"), screen.getByLabelText("Thinking level")]) {
      const svgs = trigger.querySelectorAll("svg");
      // leading icon before the label text, trailing chevron after it
      expect(svgs.length).toBeGreaterThanOrEqual(2);
      expect(trigger.textContent).toBeTruthy();
    }
  });

  it("pills keep their aria-labels and test ids", () => {
    renderToolbar();

    expect(screen.getByTestId("composer-model-picker")).toHaveAttribute("aria-label", expect.stringMatching(/^Model: /));
    for (const label of ["Permission mode", "Thinking level"]) {
      expect(screen.getByLabelText(label)).toBeTruthy();
    }
  });

  it("permission pill is warning-tinted for an autoApproves mode and plain otherwise", async () => {
    renderToolbar();

    // acceptEdits is Claude's default -- not auto-approving, so plain.
    const plain = screen.getByLabelText("Permission mode");
    expect(plain).not.toHaveAttribute("data-danger");
    expect(plain.className).not.toContain("text-warning-text");

    await pick("Permission mode", "Bypass");

    const bypass = screen.getByLabelText("Permission mode");
    expect(bypass).toHaveAttribute("data-danger", "true");
    expect(bypass.className).toContain("text-warning-text");
  });

  it("permission pill is warning-tinted while Auto-accept is on", async () => {
    renderToolbar();

    await pickModel("glm");
    fireEvent.click(screen.getByTestId("composer-auto-accept"));
    await flush();

    const mode = screen.getByLabelText("Permission mode");
    expect(mode).toHaveAttribute("data-danger", "true");
    expect(mode.className).toContain("text-warning-text");
  });

  it("pill labels and chevrons carry the below-sm hide classes and 44px touch size", () => {
    renderToolbar();

    for (const trigger of [screen.getByTestId("composer-model-picker"), screen.getByLabelText("Permission mode"), screen.getByLabelText("Thinking level")]) {
      expect(trigger.className).toContain("size-11");
      expect(trigger.className).toContain("md:h-7");
      expect(trigger.className).toContain("max-sm:[&>svg:last-child]:hidden");
      // Radix's SelectValue ignores className, so Select pills hide the label from the trigger; the picker trigger hides its own span.
      if (trigger.dataset.testid === "composer-model-picker") expect(pickerLabel(trigger)?.className).toContain("max-sm:hidden");
      else expect(trigger.className).toContain("max-sm:[&>span]:hidden!");
    }
  });

  it("home_chip_labels_visible_below_sm keeps the task composer's pills icon-only by default", () => {
    renderToolbar();
    expect(pickerLabel(screen.getByTestId("composer-model-picker"))?.className).toContain("max-sm:hidden");
    expect(screen.getByLabelText("Permission mode").className).toContain("max-sm:[&>span]:hidden!");
    expect(screen.getByLabelText("Thinking level").className).toContain("max-sm:[&>span]:hidden!");
  });
});

describe("RunConfigToolbar live run (D1)", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  const claudeModes = SERVED_PROVIDERS[0].modes!;
  function live(over: Partial<LiveRunControls> = {}): LiveRunControls {
    return { provider: "claude-native", runId: "run-1", modes: claudeModes, mode: "plan", autoAccept: false, showAutoAccept: false, onChange: vi.fn().mockResolvedValue(undefined), ...over };
  }

  it("live run: the mode pill shows the running run's mode and changing it calls the live onChange", async () => {
    const liveRun = live();
    renderToolbar({ liveRun });
    expect(screen.getByLabelText("Permission mode")).toHaveTextContent("Plan mode");

    await pick("Permission mode", "Always ask");
    expect(liveRun.onChange).toHaveBeenCalledWith({ modeId: "default" });
  });

  it("live run: Auto-accept toggle calls onChange with autoAccept", async () => {
    const liveRun = live({ modes: SERVED_PROVIDERS[1].modes!, mode: "default", showAutoAccept: true });
    renderToolbar({ liveRun });
    const toggle = screen.getByTestId("composer-auto-accept");
    expect(toggle).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(toggle);
    await flush();
    expect(liveRun.onChange).toHaveBeenCalledWith({ autoAccept: true });
  });

  it("live run: a failed switch is shown inline", async () => {
    const liveRun = live({ onChange: vi.fn().mockRejectedValue(new Error("run already finished")) });
    renderToolbar({ liveRun });
    await pick("Permission mode", "Always ask");
    expect(screen.getByTestId("permission-mode-error")).toHaveTextContent("run already finished");
  });

  it("live run: a successful switch also becomes the next run's config (a follow-up goes out with what the pill shows)", async () => {
    const onChange = vi.fn();
    renderToolbar({ liveRun: live(), onChange });
    await pick("Permission mode", "Always ask");
    expect(onChange.mock.calls.at(-1)![0].state.permissionMode).toBe("default");
  });

  it("live run: the failed-switch message is cleared once the run is no longer live", async () => {
    const liveRun = live({ onChange: vi.fn().mockRejectedValue(new Error("run already finished")) });
    const { props, rerender } = renderToolbar({ liveRun });
    await pick("Permission mode", "Always ask");
    expect(screen.getByTestId("permission-mode-error")).toBeInTheDocument();
    rerender(
      <RunConfigToolbar {...props} liveRun={null}>
        <Parts />
      </RunConfigToolbar>,
    );
    expect(screen.queryByTestId("permission-mode-error")).toBeNull();
  });

  it("no live run: the mode pill edits the next run's config and makes no RPC", async () => {
    const onChange = vi.fn();
    renderToolbar({ liveRun: null, onChange });
    await pick("Permission mode", "Plan mode");
    expect(screen.getByLabelText("Permission mode")).toHaveTextContent("Plan mode");
    expect(onChange.mock.calls.at(-1)![0].state.permissionMode).toBe("plan");
  });

  it("manage provider opens Providers with that provider selected", async () => {
    useProvidersViewStore.getState().reset();
    const events: CustomEvent[] = [];
    const listener = (e: Event) => events.push(e as CustomEvent);
    window.addEventListener("smind:open-settings", listener);
    renderToolbar();
    // Open the picker's provider view (starts on Claude Code's view).
    fireEvent.click(screen.getByTestId("composer-model-picker"));
    fireEvent.click(await screen.findByTestId("model-picker-provider-settings"));
    expect(useProvidersViewStore.getState().selectedProviderId).toBe("claude-native");
    expect(events.at(-1)!.detail).toEqual({ sectionId: "providers" });
    window.removeEventListener("smind:open-settings", listener);
  });
});

describe("RunConfigToolbar observed model", () => {
  function run(over: Partial<RunSummary>): RunSummary {
    return { ID: "r", TaskID: 1, ChatID: 10, Provider: "claude-native", StartedAt: "2026-10-23T10:00:00Z", usage: { source: "acp", model: "claude-opus-5-5" }, ...over } as RunSummary;
  }

  it("RunConfigToolbar chip uses the chat's last run model", () => {
    const queryClient = createQueryClient();
    queryClient.setQueryData(queryKeys.runList(), [
      run({ ID: "other-chat", ChatID: 99, usage: { source: "acp", model: "glm-5.3" }, StartedAt: "2026-10-23T12:00:00Z" }),
      run({ ID: "this-chat" }),
    ]);
    renderToolbar({}, queryClient);
    const chip = screen.getByTestId("composer-model-picker");
    expect(chip).toHaveAttribute("aria-label", expect.stringContaining("Opus 5.5"));
    expect(chip).toHaveAttribute("title", "Claude Code · Opus 5.5 (default)");
  });

  it("the chip keeps the provider name when no run is known", () => {
    renderToolbar();
    expect(screen.getByTestId("composer-model-picker")).toHaveAttribute("title", "Claude Code");
  });
});

// ADR-0042 AC37: an instance appears wherever a provider does, and runs through its base provider's capabilities.
describe("RunConfigToolbar with a provider instance", () => {
  const WORK: ProviderInfo = {
    id: "claude-work",
    label: "Claude work",
    runner: "claude-native",
    extends: "claude-native",
    custom: true,
    defaultMode: "acceptEdits",
    liveModeSwitch: true,
    modes: [{ id: "acceptEdits", label: "Accept file edits" }],
    models: [{ id: "claude-opus-5-5", label: "Opus 5.5" }],
  };
  const CUSTOM_ACP: ProviderInfo = { id: "my-acp", label: "My ACP agent", runner: "acp", custom: true, defaultMode: "default", modes: [{ id: "default", label: "Default" }], models: [] };

  beforeEach(() => {
    window.localStorage.clear();
  });

  it("lists the instance and a custom ACP provider in the composer picker next to the built-ins", async () => {
    renderToolbar({ providers: [...SERVED_PROVIDERS, WORK, CUSTOM_ACP] });
    fireEvent.click(screen.getByTestId("composer-model-picker"));
    { const profilesTab = screen.queryByTestId("model-profiles-tab"); if (profilesTab) fireEvent.click(profilesTab); }
    const rows = await screen.findAllByTestId(/^model-provider-/);
    expect(rows.map((r) => r.getAttribute("data-testid"))).toEqual(["model-provider-claude-native", "model-provider-glm", "model-provider-claude-work", "model-provider-my-acp"]);
    expect(screen.getByTestId("model-provider-claude-work")).toHaveAttribute("aria-label", "Claude work");
    // The unknown ACP provider has no brand mark: the rail shows its initial, never a throw or a blank.
    expect(screen.getByTestId("model-rail-initial-my-acp")).toHaveTextContent(/\S/);
  });

  it("picking the instance keeps the Thinking control (its runner is claude-native) and the base's modes", async () => {
    renderToolbar({ providers: [...SERVED_PROVIDERS, WORK, CUSTOM_ACP] });
    await pickModel("claude-work");
    expect(screen.getByLabelText("Thinking level")).toBeTruthy();
    expect(screen.getByTestId("composer-model-picker")).toHaveAttribute("aria-label", expect.stringContaining("Claude work"));
  });

  it("picking a custom ACP provider drops the Thinking control (not a claude-native runner)", async () => {
    renderToolbar({ providers: [...SERVED_PROVIDERS, WORK, CUSTOM_ACP] });
    await pickModel("my-acp");
    expect(screen.queryByLabelText("Thinking level")).toBeNull();
  });
});

describe("RunConfigToolbar hand-off state", () => {
  const GLM_PROFILE: AgentProfile = { ...PROFILE, ID: 9, Name: "Agent 9", Provider: "glm", PermissionMode: "accept_edits" };
  const HANDED: RunConfigState = { baseAgentId: null, custom: false, provider: "claude-native", permissionMode: "plan", autoAccept: false, thinkingLevel: "", model: "" };

  function Probe({ apply }: { apply?: RunConfigState }) {
    const { state, actions } = useRunConfig();
    return (
      <>
        <output data-testid="probe">{`${state.provider}/${state.permissionMode}`}</output>
        {apply ? <button onClick={() => actions.applyState(apply)}>apply</button> : null}
      </>
    );
  }

  function wrap(children: ReactNode) {
    return (
      <DaemonQueryProvider queryClient={createQueryClient()} client={null} events={null}>
        {children}
      </DaemonQueryProvider>
    );
  }

  beforeEach(() => {
    window.localStorage.clear();
    useDefaultAgentStore.getState().set("9");
  });

  it("applyState replaces the state and blocks the default-agent seed", async () => {
    const { rerender } = render(
      wrap(
        <RunConfigToolbar {...toolbarProps({ profiles: [] })}>
          <Probe apply={HANDED} />
        </RunConfigToolbar>,
      ),
    );
    fireEvent.click(screen.getByText("apply"));
    await flush();
    expect(screen.getByTestId("probe").textContent).toBe("claude-native/plan");
    // The default agent's profile loads afterwards: it must not overwrite the applied state.
    rerender(
      wrap(
        <RunConfigToolbar {...toolbarProps({ profiles: [GLM_PROFILE] })}>
          <Probe apply={HANDED} />
        </RunConfigToolbar>,
      ),
    );
    await flush();
    expect(screen.getByTestId("probe").textContent).toBe("claude-native/plan");
    useDefaultAgentStore.getState().set(null);
  });

  it("initialState seeds a toolbar with no persisted state", async () => {
    render(
      wrap(
        <RunConfigToolbar {...toolbarProps({ profiles: [GLM_PROFILE], initialState: HANDED })}>
          <Probe />
        </RunConfigToolbar>,
      ),
    );
    await flush();
    expect(screen.getByTestId("probe").textContent).toBe("claude-native/plan");
    useDefaultAgentStore.getState().set(null);
  });
});

describe("RunConfigToolbar reasoning level for codex-native", () => {
  const CODEX: ProviderInfo = {
    id: "codex-native",
    label: "Codex",
    runner: "codex-native",
    defaultMode: "default",
    modes: [{ id: "default", label: "Default" }],
    models: [
      { id: "m-wide", label: "Wide", default: true, defaultEffort: "medium", efforts: [{ id: "low" }, { id: "medium" }, { id: "xhigh" }] },
      { id: "m-narrow", label: "Narrow", defaultEffort: "low", efforts: [{ id: "low" }] },
      { id: "m-none", label: "None" },
    ],
  };
  const providers = [...SERVED_PROVIDERS, CODEX];

  beforeEach(() => {
    window.localStorage.clear();
  });

  it("cycles only the current model's supported effort and skips a model without choices", async () => {
    const states: RunConfigState[] = [];
    renderToolbar({ providers, onChange: ({ state }) => states.push(state) });
    const cycle = () => act(() => window.dispatchEvent(new CustomEvent("smind:composer-picker", { detail: "effort" })));
    await pickModel("codex-native", "m-narrow");
    cycle();
    expect(states.at(-1)?.thinkingLevel).toBe("low");
    cycle();
    expect(states.at(-1)?.thinkingLevel).toBe("");
    await pickModel("codex-native", "m-none");
    cycle();
    expect(states.at(-1)?.thinkingLevel).toBe("");
  });

  it("lists the selected model's efforts with a Default row naming its default", async () => {
    renderToolbar({ providers });
    await pickModel("codex-native", "m-wide");
    expect(screen.queryByLabelText("Thinking level")).toBeNull();
    const trigger = screen.getByLabelText("Reasoning level");
    expect(trigger).toHaveTextContent("Default (Medium)");
    fireEvent.click(trigger);
    const options = await screen.findAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual(["Default (Medium)", "Low", "Medium", "Extra high"]);
  });

  it("switching to a model with fewer levels clears an unsupported pick", async () => {
    renderToolbar({ providers });
    await pickModel("codex-native", "m-wide");
    await pick("Reasoning level", "Extra high");
    expect(screen.getByLabelText("Reasoning level")).toHaveTextContent("Extra high");
    await pickModel("codex-native", "m-narrow");
    expect(screen.getByLabelText("Reasoning level")).toHaveTextContent("Default (Low)");
  });

  it("keeps a pick the new model also lists", async () => {
    renderToolbar({ providers });
    await pickModel("codex-native", "m-wide");
    await pick("Reasoning level", "Low");
    await pickModel("codex-native", "m-narrow");
    expect(screen.getByLabelText("Reasoning level")).toHaveTextContent("Low");
  });

  it("is disabled when the model lists no efforts", async () => {
    renderToolbar({ providers });
    await pickModel("codex-native", "m-none");
    const trigger = screen.getByLabelText("Reasoning level");
    expect(trigger).toBeDisabled();
    expect(trigger).toHaveTextContent("Default reasoning");
  });

  it("groups Claude thinking words ahead of the model's effort ids", async () => {
    const claude: ProviderInfo = {
      ...SERVED_PROVIDERS[0],
      runner: "claude-native",
      models: [
        { id: "opus", label: "Opus", default: true, efforts: [{ id: "low" }, { id: "medium" }, { id: "high" }, { id: "xhigh" }, { id: "max" }] },
        { id: "gw", label: "Gateway", efforts: [{ id: "low" }, { id: "medium" }, { id: "high" }] },
      ],
    };
    renderToolbar({ providers: [claude, SERVED_PROVIDERS[1]] });
    fireEvent.click(screen.getByLabelText("Thinking level"));
    const options = await screen.findAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual(["Off", "Standard", "Extended", "Low", "Medium", "High", "Extra high", "Max"]);
    expect(screen.getByText("Thinking")).toBeTruthy();
    expect(screen.getByText("Effort")).toBeTruthy();
    fireEvent.click(options.find((o) => o.textContent === "Extra high")!);
    await flush();
    expect(screen.getByLabelText("Thinking level")).toHaveTextContent("Extra high");
    await pickModel("claude-native", "gw");
    expect(screen.getByLabelText("Thinking level")).toHaveTextContent("Standard");
    await pick("Thinking level", "Medium");
    expect(screen.getByLabelText("Thinking level")).toHaveTextContent("Medium");
  });

  it("drops Claude's level when switching to codex, and leaves the Claude row alone", async () => {
    renderToolbar({ providers });
    await pick("Thinking level", "Extended");
    expect(screen.getByLabelText("Thinking level")).toHaveTextContent("Extended");
    await flush();
    await pickModel("codex-native", "m-wide");
    expect(screen.getByLabelText("Reasoning level")).toHaveTextContent("Default (Medium)");
    await pickModel("claude-native", "claude-opus-5-5");
    expect(screen.getByLabelText("Thinking level")).toHaveTextContent("Standard");
  });
});

describe("RunConfigToolbar palette smind:use-agent scoping (#1567)", () => {
  const GLM_PROFILE: AgentProfile = {
    ID: 42,
    Name: "GLM Fast",
    Provider: "glm",
    Model: "glm-5.3",
    PermissionMode: "accept_edits",
    AutoAccept: false,
    ThinkingLevel: "",
    Notes: "",
    CreatedAt: "2026-01-01T00:00:00Z",
    UpdatedAt: "2026-01-01T00:00:00Z",
  };

  function ComposerFixture({
    id,
    taskId,
    chatId,
    paneId,
    paneFocused,
    onState,
  }: {
    id: string;
    taskId: number;
    chatId: number;
    paneId?: string;
    paneFocused?: boolean;
    onState: (state: RunConfigState) => void;
  }) {
    const formRef = useRef<HTMLFormElement>(null);
    const body = (
      <form ref={formRef} data-testid={`form-${id}`}>
        <textarea aria-label={`Prompt ${id}`} />
        <RunConfigToolbar
          {...toolbarProps({
            taskId,
            chatId,
            profiles: [PROFILE, GLM_PROFILE],
            focusScopeRef: formRef,
            onChange: (value) => onState(value.state),
          })}
        >
          <Parts />
        </RunConfigToolbar>
      </form>
    );
    if (!paneId) return body;
    return (
      <div data-testid={paneFocused ? "pane-focused" : undefined}>
        <div data-pane-id={paneId}>
          <button type="button" data-testid={`pane-tab-${id}`}>
            Tab {id}
          </button>
          {body}
        </div>
      </div>
    );
  }

  function renderWithQuery(ui: ReactNode) {
    const queryClient = createQueryClient();
    const wrapper = ({ children }: { children: ReactNode }) => (
      <DaemonQueryProvider queryClient={queryClient} client={null} events={null}>
        {children}
      </DaemonQueryProvider>
    );
    return render(ui, { wrapper });
  }

  beforeEach(() => {
    window.localStorage.clear();
  });

  it("composer_picker_active_composer_keyboard_scope", async () => {
    const states: Record<string, RunConfigState> = {};
    renderWithQuery(<>
      {["a", "b"].map((id, index) => (
        <ComposerFixture key={id} id={id} taskId={1} chatId={100 + index} onState={(state) => { states[id] = state; }} />
      ))}
      <input aria-label="Search" />
    </>);
    const prompt = screen.getByLabelText("Prompt a");
    act(() => prompt.focus());
    const shortcut = { key: "E", ctrlKey: true, altKey: true };
    fireEvent.keyDown(prompt, shortcut);
    expect(states.a.thinkingLevel).toBe("extended");
    expect(states.b.thinkingLevel).toBe("");
    fireEvent.keyDown(screen.getByLabelText("Search"), shortcut);
    const modal = document.createElement("dialog");
    modal.setAttribute("aria-modal", "true");
    document.body.append(modal);
    try {
      fireEvent.keyDown(prompt, shortcut);
    } finally {
      modal.remove();
    }
    expect(states.a.thinkingLevel).toBe("extended");
    act(() => window.dispatchEvent(new CustomEvent("smind:composer-picker", { detail: "effort" })));
    expect(states.a.thinkingLevel).toBe("off");
    fireEvent.keyDown(prompt, { ...shortcut, key: "M" });
    expect(screen.getByTestId("model-search-input")).toHaveFocus();
    fireEvent.keyDown(screen.getByTestId("model-search-input"), shortcut);
    expect(states.a.thinkingLevel).toBe("off");
    expect(states.b.thinkingLevel).toBe("");
  });

  it("applies a palette profile pick to a lone mounted toolbar without prior focus", async () => {
    let latest: RunConfigState | null = null;
    renderToolbar({
      profiles: [PROFILE, GLM_PROFILE],
      onChange: (v) => {
        latest = v.state;
      },
    });
    await flush();

    act(() => {
      window.dispatchEvent(new CustomEvent("smind:use-agent", { detail: GLM_PROFILE }));
    });
    await flush();

    expect(latest).toMatchObject({ provider: "glm", model: "glm-5.3", baseAgentId: "42" });
  });

  it("applies a palette profile pick only to the most recently focused composer", async () => {
    let stateA: RunConfigState | null = null;
    let stateB: RunConfigState | null = null;
    renderWithQuery(
      <div>
        <ComposerFixture id="a" taskId={1} chatId={101} onState={(s) => { stateA = s; }} />
        <ComposerFixture id="b" taskId={1} chatId={102} onState={(s) => { stateB = s; }} />
        <input aria-label="Command palette" />
      </div>,
    );
    await flush();

    // Focus composer A, then move focus into the command palette input before dispatching.
    fireEvent.focusIn(screen.getByLabelText("Prompt a"));
    fireEvent.focusIn(screen.getByLabelText("Command palette"));
    act(() => {
      window.dispatchEvent(new CustomEvent("smind:use-agent", { detail: GLM_PROFILE }));
    });
    await flush();

    expect(stateA).toMatchObject({ provider: "glm", model: "glm-5.3", baseAgentId: "42" });
    expect(stateB).toMatchObject({ provider: "claude-native", baseAgentId: null });

    // Now focus composer B, move focus to palette, and dispatch the other profile.
    fireEvent.focusIn(screen.getByLabelText("Prompt b"));
    fireEvent.focusIn(screen.getByLabelText("Command palette"));
    act(() => {
      window.dispatchEvent(new CustomEvent("smind:use-agent", { detail: GLM_PROFILE }));
    });
    await flush();

    expect(stateB).toMatchObject({ provider: "glm", model: "glm-5.3", baseAgentId: "42" });
    // Dispatching PROFILE now updates only composer B; composer A stays on GLM_PROFILE.
    act(() => {
      window.dispatchEvent(new CustomEvent("smind:use-agent", { detail: PROFILE }));
    });
    await flush();

    expect(stateA).toMatchObject({ provider: "glm", baseAgentId: "42" });
    expect(stateB).toMatchObject({ provider: "claude-native", baseAgentId: "7" });
  });

  it("routes palette profile picks to the clicked split pane and falls back on unmount", async () => {
    let stateA: RunConfigState | null = null;
    let stateB: RunConfigState | null = null;
    const { rerender } = renderWithQuery(
      <div>
        <ComposerFixture id="a" taskId={1} chatId={201} paneId="pane-a" paneFocused onState={(s) => { stateA = s; }} />
        <ComposerFixture id="b" taskId={1} chatId={202} paneId="pane-b" onState={(s) => { stateB = s; }} />
      </div>,
    );
    await flush();

    // Pane A started focused: palette pick lands on A only.
    act(() => {
      window.dispatchEvent(new CustomEvent("smind:use-agent", { detail: GLM_PROFILE }));
    });
    await flush();
    expect(stateA).toMatchObject({ provider: "glm", baseAgentId: "42" });
    expect(stateB).toMatchObject({ provider: "claude-native", baseAgentId: null });

    // Clicking Pane B's tab header switches the active target to B.
    fireEvent.pointerDown(screen.getByTestId("pane-tab-b"));
    act(() => {
      window.dispatchEvent(new CustomEvent("smind:use-agent", { detail: GLM_PROFILE }));
    });
    await flush();
    expect(stateB).toMatchObject({ provider: "glm", baseAgentId: "42" });

    // Unmounting Pane B falls back to Pane A (the previously focused composer).
    rerender(
      <div>
        <ComposerFixture id="a" taskId={1} chatId={201} paneId="pane-a" paneFocused onState={(s) => { stateA = s; }} />
      </div>,
    );
    await flush();
    act(() => {
      window.dispatchEvent(new CustomEvent("smind:use-agent", { detail: PROFILE }));
    });
    await flush();
    expect(stateA).toMatchObject({ provider: "claude-native", baseAgentId: "7" });
  });
});

describe("compact agent settings", () => {
  const width = window.innerWidth;
  beforeEach(() => {
    window.localStorage.clear();
    window.innerWidth = 390;
  });
  afterEach(() => { window.innerWidth = width; });

  const click = (id: string) => fireEvent.click(screen.getByTestId(id));
  const open = () => click("composer-model-picker");

  it("composer_picker_compact_profile_model_effort_flow", () => {
    renderToolbar();
    open();
    click("model-profile-row-7");
    click("model-provider-claude-native");
    click("model-row-claude-native:claude-opus-5-5");
    fireEvent.click(screen.getByRole("button", { name: /Effort Standard/ }));
    fireEvent.click(screen.getByRole("button", { name: /Extended/ }));
    expect(screen.getAllByRole("dialog")).toHaveLength(1);
    expect(screen.getByRole("dialog")).toHaveTextContent("Opus 5.5");
    expect(screen.getByRole("button", { name: /Effort Extended/ })).toBeEnabled();
    click("model-provider-glm");
    click("model-row-glm:glm-5.3");
    expect(screen.getByRole("button", { name: /Effort Unavailable/ })).toBeDisabled();
  });

  it("composer_picker_back_escape_preserves_selection", async () => {
    renderToolbar();
    open();
    click("model-provider-claude-native");
    click("model-row-claude-native:claude-opus-5-5");
    click("model-provider-glm");
    click("model-picker-back");
    const search = screen.getByTestId("model-search-input");
    fireEvent.change(search, { target: { value: "glm" } });
    fireEvent.keyDown(search, { key: "Escape" });
    expect(search).toHaveValue("");
    expect(screen.getByRole("dialog")).toHaveTextContent("Opus 5.5");
    fireEvent.keyDown(search, { key: "Escape" });
    await waitFor(() => expect(screen.getByTestId("composer-model-picker")).toHaveFocus());
  });

  it("composer_picker_compact_opens_on_its_title_and_escape_closes", async () => {
    // A browser's showModal() focuses the dialog's first focusable control, which is the search field when Effort
    // is disabled. The title's data-autofocus must win, or the sheet opens "searching" and Escape only goes back.
    const proto = HTMLDialogElement.prototype;
    const showModal = proto.showModal;
    proto.showModal = function (this: HTMLDialogElement) {
      this.setAttribute("open", "");
      this.querySelector<HTMLElement>('[data-testid="model-search-input"]')?.focus();
    };
    try {
      renderToolbar();
      open();
      const title = document.querySelector<HTMLElement>('[data-slot="sheet-title"]');
      await waitFor(() => expect(title).toHaveFocus());
      expect(screen.getByTestId("model-search-input")).not.toHaveFocus();
      expect(screen.getByRole("button", { name: /^Effort / })).toBeInTheDocument();
      fireEvent.keyDown(title as HTMLElement, { key: "Escape" });
      await waitFor(() => expect(screen.queryByTestId("model-picker-sheet")).toBeNull());
    } finally {
      proto.showModal = showModal;
    }
  });

  it("composer_picker_profile_apply_custom_reset_and_cancel", () => {
    const profile = { ...PROFILE, ThinkingLevel: "unsupported" };
    const states: RunConfigState[] = [];
    renderToolbar({ profiles: [profile], onChange: ({ state }) => states.push(state) });
    open();
    click("model-profile-row-7");
    expect(states.at(-1)).toMatchObject({ baseAgentId: "7", thinkingLevel: "", custom: false });
    fireEvent.click(screen.getByRole("button", { name: /Effort Standard/ }));
    fireEvent.click(screen.getByRole("button", { name: /Extended/ }));
    expect(states.at(-1)).toMatchObject({ thinkingLevel: "extended", custom: true });
    fireEvent.click(screen.getByRole("button", { name: "Reset" }));
    fireEvent.keyDown(screen.getByTestId("model-search-input"), { key: "Escape" });
    expect(states.at(-1)).toMatchObject({ thinkingLevel: "", custom: false });
    expect(profile.ThinkingLevel).toBe("unsupported");
  });

  it("does not apply a gated or cross-provider profile through the palette", () => {
    const states: RunConfigState[] = [];
    const other = { ...PROFILE, ID: 9, Provider: "glm" };
    renderToolbar({ profiles: [PROFILE, other], boundProvider: PROFILE.Provider,
      providers: [{ ...SERVED_PROVIDERS[0], gate: { reason: "not_signed_in" } }],
      onChange: ({ state }) => states.push(state) });
    for (const detail of [PROFILE, other]) {
      act(() => window.dispatchEvent(new CustomEvent("smind:use-agent", { detail })));
      expect(states.at(-1)?.baseAgentId).toBeNull();
    }
  });
});
