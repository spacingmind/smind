import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { SettingsScreen } from "@/components/settings/settings-screen";
import { TOOLS_SECTION_ID, TOOLS_SECTION_INTRO, ToolsSection } from "@/components/settings/tools-section";
import type { ToolSet } from "@/hooks/use-tools";
import type { ConfigKeyView } from "@/lib/config-keys";
import { RpcError } from "@/lib/ws-client";
import { renderWithDaemon } from "@/test/render-with-daemon";
import { FakeUsageDaemon } from "@/test/usage-test-client";

const SAMPLE_SETS: ToolSet[] = [
  {
    id: "goals",
    title: "Goals",
    summary: "Track multi-step goals, criteria and plans.",
    key: "tools.goals",
    enabled: false,
    restart: false,
    tools: ["goal_read", "goal_update"],
  },
  {
    id: "memory",
    title: "Memory",
    summary: "Scoped workspace memory read into new chats.",
    key: "tools.memory",
    enabled: true,
    restart: true,
    tools: ["memory_read", "memory_write"],
  },
];

function keyView(set: ToolSet, over: Partial<ConfigKeyView> = {}): ConfigKeyView {
  return {
    key: set.key,
    value: set.enabled ? "true" : "false",
    default: "false",
    source: "default",
    restart: set.restart,
    writable: true,
    ...over,
  };
}

function daemonWith(options: {
  sets?: ToolSet[];
  keys?: ConfigKeyView[];
  toolsError?: Error | (() => Error);
  onSet?: (params: { key: string; value: string }) => void;
}) {
  const daemon = new FakeUsageDaemon([]);
  let sets = options.sets ?? [];
  let keys = options.keys ?? sets.map((s) => keyView(s));
  let toolsError = options.toolsError;
  const log: [string, unknown][] = [];
  const base = daemon.client.call.bind(daemon.client);

  (daemon.client as { call: unknown }).call = async (method: string, params?: unknown) => {
    if (method === "tools.list") {
      log.push([method, params]);
      if (toolsError) throw typeof toolsError === "function" ? toolsError() : toolsError;
      return { sets };
    }
    if (method === "config.get") {
      log.push([method, params]);
      return { keys };
    }
    if (method === "config.set") {
      log.push([method, params]);
      const p = params as { key: string; value: string };
      options.onSet?.(p);
      keys = keys.map((k) => (k.key === p.key ? { ...k, value: p.value } : k));
      sets = sets.map((s) => (s.key === p.key ? { ...s, enabled: p.value === "true" } : s));
      return { key: p.key, value: p.value, restart: false };
    }
    return base(method, params);
  };

  return {
    daemon,
    log,
    setsCalls: () => log.filter((c) => c[0] === "config.set"),
    clearToolsError: (next: ToolSet[]) => {
      toolsError = undefined;
      sets = next;
      keys = next.map((s) => keyView(s));
    },
  };
}

describe("ToolsSection", () => {
  it("renders one row per tool set with title, summary, agent tools and switch", async () => {
    const d = daemonWith({ sets: SAMPLE_SETS });
    renderWithDaemon(<ToolsSection client={d.daemon.client as never} />, d.daemon);

    await waitFor(() => expect(screen.getByTestId("tool-set-goals-switch")).toBeInTheDocument());

    expect(screen.getByTestId("tool-set-goals")).toHaveTextContent("Goals");
    expect(screen.getByTestId("tool-set-goals")).toHaveTextContent("Track multi-step goals, criteria and plans.");
    expect(screen.getByTestId("tool-set-tools-goals")).toHaveTextContent("goal_read, goal_update");
    expect(screen.getByTestId("tool-set-goals-switch")).toHaveAttribute("aria-checked", "false");

    expect(screen.getByTestId("tool-set-memory")).toHaveTextContent("Memory");
    expect(screen.getByTestId("tool-set-tools-memory")).toHaveTextContent("memory_read, memory_write");
    expect(screen.getByTestId("tool-set-memory-switch")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("tool-set-memory-restart")).toHaveTextContent("Takes effect after the daemon restarts.");
  });

  it("toggling a switch calls config.set with the set's key", async () => {
    const d = daemonWith({ sets: SAMPLE_SETS });
    renderWithDaemon(<ToolsSection client={d.daemon.client as never} />, d.daemon);

    await waitFor(() => expect(screen.getByTestId("tool-set-goals-switch")).toBeInTheDocument());
    fireEvent.click(screen.getByTestId("tool-set-goals-switch"));

    await waitFor(() => expect(d.setsCalls()).toEqual([["config.set", { key: "tools.goals", value: "true" }]]));
    await waitFor(() => expect(screen.getByTestId("tool-set-goals-switch")).toHaveAttribute("aria-checked", "true"));
  });

  it("asks before it turns on a set that lifts a protection", async () => {
    const confirm = "While this is on, an agent can approve its own tool calls.";
    const fullAuto: ToolSet = {
      id: "full-auto",
      title: "Full auto",
      summary: "Agents may use modes that approve tool calls without asking you.",
      key: "tools.fullAuto",
      enabled: false,
      restart: false,
      tools: [],
      loosens: true,
      confirm,
    };
    // A set that lifts nothing switches at once, also when the daemon sends its sentence.
    const goals: ToolSet = { ...SAMPLE_SETS[0]!, loosens: false, confirm: "While this is on, agents get the goal tools." };
    const d = daemonWith({ sets: [goals, fullAuto] });
    renderWithDaemon(<ToolsSection client={d.daemon.client as never} />, d.daemon);

    fireEvent.click(await screen.findByTestId("tool-set-goals-switch"));
    await waitFor(() => expect(d.setsCalls()).toHaveLength(1));

    fireEvent.click(screen.getByTestId("tool-set-full-auto-switch"));
    const dialog = await screen.findByTestId("tool-set-full-auto-dialog");
    expect(dialog).toHaveTextContent(confirm);
    expect(d.setsCalls()).toHaveLength(1);

    fireEvent.click(within(dialog).getByRole("button", { name: "Turn on" }));
    await waitFor(() => expect(d.setsCalls().at(-1)).toEqual(["config.set", { key: "tools.fullAuto", value: "true" }]));

    // Turning it off restores the protection, so it does not ask.
    await waitFor(() => expect(screen.getByTestId("tool-set-full-auto-switch")).toHaveAttribute("aria-checked", "true"));
    fireEvent.click(screen.getByTestId("tool-set-full-auto-switch"));
    await waitFor(() => expect(d.setsCalls().at(-1)).toEqual(["config.set", { key: "tools.fullAuto", value: "false" }]));
  });

  it("shows an update message when the daemon does not implement tools.list", async () => {
    const d = daemonWith({
      toolsError: new RpcError("unknown method: tools.list", "method_not_found"),
    });
    renderWithDaemon(<ToolsSection client={d.daemon.client as never} />, d.daemon);

    const alert = await screen.findByTestId("tools-daemon-too-old");
    expect(alert).toHaveTextContent("Daemon update required");
    expect(alert).toHaveTextContent("Update the daemon");
    expect(screen.queryByTestId("tools-retry")).toBeNull();
  });

  it("renders read-only rows without switches when the connection may not call config.set", async () => {
    const d = daemonWith({
      sets: SAMPLE_SETS,
      keys: SAMPLE_SETS.map((s) => keyView(s, { writable: false })),
    });
    renderWithDaemon(<ToolsSection client={d.daemon.client as never} />, d.daemon);

    await waitFor(() => expect(screen.getByTestId("tool-set-goals-read-only")).toBeInTheDocument());
    expect(screen.getByTestId("tool-set-goals-state")).toHaveTextContent("Off");
    expect(screen.getByTestId("tool-set-memory-state")).toHaveTextContent("On");
    expect(screen.getByTestId("tool-set-goals-read-only")).toHaveTextContent("Change this on the daemon's machine.");
    expect(screen.queryByRole("switch")).toBeNull();
    expect(d.setsCalls()).toHaveLength(0);
  });

  it("shows empty state when the daemon returns no tool sets", async () => {
    const d = daemonWith({ sets: [] });
    renderWithDaemon(<ToolsSection client={d.daemon.client as never} />, d.daemon);

    expect(await screen.findByTestId("tools-empty")).toHaveTextContent("No tool sets available");
  });

  it("shows error with retry and recovers when retried", async () => {
    const d = daemonWith({ toolsError: new Error("daemon is restarting") });
    renderWithDaemon(<ToolsSection client={d.daemon.client as never} />, d.daemon);

    const alert = await screen.findByTestId("tools-error");
    expect(alert).toHaveTextContent("Daemon is restarting.");

    d.clearToolsError(SAMPLE_SETS);
    fireEvent.click(screen.getByTestId("tools-retry"));

    await waitFor(() => expect(screen.getByTestId("tool-set-goals-switch")).toBeInTheDocument());
  });

  it("shows the page intro when opened inside SettingsScreen", async () => {
    const d = daemonWith({ sets: SAMPLE_SETS });
    renderWithDaemon(
      <SettingsScreen client={d.daemon.client as never} onNavigateBack={() => {}} initialSectionId={TOOLS_SECTION_ID} />,
      d.daemon,
    );

    expect(screen.getByTestId("settings-page-title")).toHaveTextContent("Tools");
    expect(screen.getByTestId("settings-page-description")).toHaveTextContent(TOOLS_SECTION_INTRO);
    await waitFor(() => expect(screen.getByTestId("tool-set-goals-switch")).toBeInTheDocument());
  });
});
