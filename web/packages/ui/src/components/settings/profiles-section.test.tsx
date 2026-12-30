import { act } from "react";
import { fireEvent, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { listSettingsSections } from "@/components/settings/settings-registry";
import "@/components/settings/profiles-section";
import { setSettingsIntent, takeSettingsIntent } from "@/lib/settings-intent";
import { useRunProviderTest } from "@/hooks/use-accounts";
import { renderHookWithDaemon, renderWithDaemon } from "@/test/render-with-daemon";
import { FakeUsageDaemon } from "@/test/usage-test-client";

const PROFILE = {
  ID: 1,
  Name: "UI work",
  Provider: "claude-native",
  PermissionMode: "plan",
  AutoAccept: false,
  ThinkingLevel: "standard",
  Notes: "For UI polish.",
  CreatedAt: "2026-09-25T00:00:00Z",
  UpdatedAt: "2026-09-25T00:00:00Z",
};

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

function renderSection(daemon: FakeUsageDaemon) {
  const section = listSettingsSections().find((s) => s.id === "agents");
  if (!section) throw new Error("profiles section did not register");
  return renderWithDaemon(<>{section.render({ client: daemon.client, events: daemon.events })}</>, daemon);
}

/** A daemon with the profiles (and optionally providers) preloaded and answered, for tests that don't script them by hand. */
async function renderWithProfiles(profiles: unknown[], providers: { providers: unknown[] } | null = null) {
  const daemon = new FakeUsageDaemon([]);
  daemon.profiles = profiles as never;
  if (providers) daemon.providers = providers as never;
  const view = renderSection(daemon);
  await flush();
  return { daemon, view };
}

describe("profiles-section", () => {
  afterEach(() => {
    takeSettingsIntent();
  });

  it("a pending new-profile intent opens the add card prefilled", async () => {
    setSettingsIntent({
      kind: "newProfile",
      seed: { name: "Sonnet 5", provider: "claude-native", model: "sonnet-5", permissionMode: "plan", thinkingLevel: "extended" },
    });
    await renderWithProfiles([PROFILE]);

    expect(screen.getByTestId("profile-new-form")).toBeInTheDocument();
    expect(screen.getByTestId("profile-form-name")).toHaveValue("Sonnet 5");
    // The shared provider+model picker (field variant) names the provider and the seeded model.
    expect(screen.getByTestId("profile-form-provider")).toHaveAttribute("title", expect.stringMatching(/claude.*sonnet-5/i));
    expect(takeSettingsIntent()).toBeNull();
  });

  it("a pending edit intent opens that profile's inline editor", async () => {
    setSettingsIntent({ kind: "editProfile", id: 1 });
    await renderWithProfiles([PROFILE]);

    expect(screen.getByTestId("profile-edit-form-1-name")).toHaveValue("UI work");
    expect(screen.queryByTestId("profile-new-form")).not.toBeInTheDocument();
  });

  it("an intent arriving while the section is open is applied", async () => {
    await renderWithProfiles([PROFILE]);
    expect(screen.queryByTestId("profile-edit-form-1-name")).not.toBeInTheDocument();

    act(() => setSettingsIntent({ kind: "editProfile", id: 1 }));
    await flush();
    expect(screen.getByTestId("profile-edit-form-1-name")).toBeInTheDocument();
  });

  it("renders an empty state with zero profiles", async () => {
    await renderWithProfiles([]);

    expect(screen.getByTestId("profiles-empty-state")).toBeInTheDocument();
  });

  it("lists profiles from profile.list", async () => {
    await renderWithProfiles([PROFILE]);

    expect(screen.getByTestId("profile-row-1")).toBeInTheDocument();
    expect(screen.getByText("UI work")).toBeInTheDocument();
  });

  it("ui_cleanup_b2_profiles_use_settings_list", async () => {
    const { view } = await renderWithProfiles([PROFILE, { ...PROFILE, ID: 2, Name: "Second profile" }]);

    // One list card (the shared shell), not one card per row.
    const lists = view.container.querySelectorAll("[data-slot='settings-list']");
    expect(lists).toHaveLength(1);
    const rows = lists[0]!.querySelectorAll("[data-slot='settings-list-row']");
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveAttribute("data-testid", "profile-row-1");
    expect(rows[1]).toHaveAttribute("data-testid", "profile-row-2");
    // The rows take the shell's own padding, not the old hand-rolled one.
    for (const row of rows) {
      expect(row.className).not.toContain("px-2");
      expect(row.className).not.toContain("py-1.5");
      expect(row.className).toContain("px-4");
      expect(row.className).toContain("py-3");
    }
  });

  it("the header's + New profile button opens the add card at the top of the list, and creating a profile through it appears below", async () => {
    const { daemon } = await renderWithProfiles([PROFILE]);

    expect(screen.queryByTestId("profile-form-name")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();

    // The add card renders as the list's own first item, above the
    // existing profile rows -- not a separate section below them.
    const list = screen.getByRole("list");
    const rows = within(list).getAllByRole("listitem");
    expect(rows[0]).toHaveAttribute("data-testid", "profile-new-form");
    expect(within(rows[0]).getByTestId("profile-form-name")).toBeInTheDocument();

    fireEvent.change(screen.getByTestId("profile-form-name"), { target: { value: "New profile" } });
    fireEvent.click(screen.getByTestId("profile-form-submit"));
    await flush();

    expect(daemon.calls.find((c) => c.method === "profile.create")?.params).toMatchObject({ name: "New profile", provider: "claude-native" });

    daemon.emit("profile.created", { profile: { ...PROFILE, ID: 2, Name: "New profile" } });
    await flush();

    expect(within(screen.getByTestId("profile-row-2")).getByText("New profile")).toBeInTheDocument();
    // The card closes on save.
    expect(screen.queryByTestId("profile-new-form")).not.toBeInTheDocument();
  });

  it("the form's permission-mode field lists the provider's own modes, saves permissionMode, and the card names the mode (W4)", async () => {
    const { daemon } = await renderWithProfiles([PROFILE]);

    // The stored profile's card line uses the provider's own mode label.
    expect(screen.getByTestId("profile-row-1")).toHaveTextContent("Plan mode");

    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();
    fireEvent.change(screen.getByTestId("profile-form-name"), { target: { value: "Bypass bot" } });
    fireEvent.click(screen.getByTestId("profile-form-permission-mode"));
    const options = await screen.findAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual(["Provider default", "Accept file edits", "Always ask", "Plan mode", "Bypass"]);
    fireEvent.click(options[4]);
    await flush();
    // Claude takes no auto-accept.
    expect(screen.queryByTestId("profile-form-auto-accept")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("profile-form-submit"));
    await flush();

    expect(daemon.calls.find((c) => c.method === "profile.create")?.params).toMatchObject({
      name: "Bypass bot",
      provider: "claude-native",
      permissionMode: "bypassPermissions",
      autoAccept: false,
    });
  });

  it("Cancel closes the add card without creating anything, and opening Edit on a row closes an open add card", async () => {
    const { daemon } = await renderWithProfiles([PROFILE]);

    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();
    fireEvent.click(screen.getByTestId("profile-form-cancel"));
    expect(screen.queryByTestId("profile-new-form")).not.toBeInTheDocument();
    expect(daemon.calls.some((c) => c.method === "profile.create")).toBe(false);

    // Only one card is ever open -- opening a row's Edit while the add
    // card is open closes the add card.
    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();
    expect(screen.getByTestId("profile-new-form")).toBeInTheDocument();

    fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
    fireEvent.click(await screen.findByTestId("profile-edit-1"));
    await flush();
    expect(screen.queryByTestId("profile-new-form")).not.toBeInTheDocument();
    expect(within(screen.getByTestId("profile-row-1")).getByTestId("profile-edit-form-1-name")).toBeInTheDocument();
  });

  it("keeps its own title when rendered outside the settings screen", async () => {
    await renderWithProfiles([]);

    expect(screen.getByRole("heading", { level: 3, name: "Profiles" })).toBeInTheDocument();
  });

  it("empty state shows a sentence and the one + New profile button (no second CTA in the body)", async () => {
    await renderWithProfiles([]);

    expect(screen.getByTestId("profiles-empty-state")).toBeInTheDocument();
    expect(screen.queryByTestId("profiles-empty-new-button")).not.toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: /New profile/ })).toHaveLength(1);
    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();

    expect(screen.getByTestId("profile-new-form")).toBeInTheDocument();
    expect(screen.queryByTestId("profiles-empty-state")).not.toBeInTheDocument();
  });

  // run-config IA: Edit/Delete moved behind a "⋯" menu (profile-menu-{id}),
  // and Edit now expands inline in the row (profile-edit-form-{id}-*)
  // rather than repurposing the bottom "New agent" form.
  it("editing a profile opens inline in the row and persists changes", async () => {
    const { daemon } = await renderWithProfiles([PROFILE]);

    fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
    fireEvent.click(await screen.findByTestId("profile-edit-1"));
    await flush();

    // Inline, inside the row -- not the header's "+ New agent" card, which
    // isn't open at all right now.
    expect(within(screen.getByTestId("profile-row-1")).getByTestId("profile-edit-form-1-name")).toHaveValue("UI work");
    expect(screen.queryByTestId("profile-new-form")).not.toBeInTheDocument();

    fireEvent.change(screen.getByTestId("profile-edit-form-1-name"), { target: { value: "Renamed" } });
    fireEvent.click(screen.getByTestId("profile-edit-form-1-submit"));
    await flush();

    expect(daemon.calls.find((c) => c.method === "profile.update")?.params).toMatchObject({ id: 1, name: "Renamed" });

    daemon.emit("profile.updated", { profile: { ...PROFILE, Name: "Renamed" } });
    await flush();

    expect(screen.getByText("Renamed")).toBeInTheDocument();
    expect(screen.queryByText("UI work")).not.toBeInTheDocument();
    // Save collapses the inline form back to the summary row.
    expect(screen.queryByTestId("profile-edit-form-1-name")).not.toBeInTheDocument();
  });

  it("deleting a profile from the ⋯ menu calls profile.delete with its id", async () => {
    const { daemon } = await renderWithProfiles([PROFILE]);

    fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
    fireEvent.click(await screen.findByTestId("profile-delete-1"));
    await flush();

    // The menu item only opens the confirmation -- nothing is sent until it is confirmed.
    expect(daemon.calls.some((c) => c.method === "profile.delete")).toBe(false);
    expect(screen.getByTestId("profile-delete-dialog")).toHaveTextContent("UI work");
    fireEvent.click(screen.getByTestId("profile-delete-confirm-1"));
    await flush();

    expect(daemon.calls.find((c) => c.method === "profile.delete")?.params).toEqual({ id: 1 });

    daemon.emit("profile.deleted", { id: 1 });
    await flush();

    expect(screen.queryByTestId("profile-row-1")).not.toBeInTheDocument();
    expect(screen.queryByTestId("profile-delete-dialog")).not.toBeInTheDocument();
  });

  it("cancelling the delete confirmation keeps the profile and sends nothing", async () => {
    const { daemon } = await renderWithProfiles([PROFILE]);
    fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
    fireEvent.click(await screen.findByTestId("profile-delete-1"));
    await flush();
    fireEvent.click(screen.getByTestId("profile-delete-dialog-cancel"));
    await flush();

    expect(screen.queryByTestId("profile-delete-dialog")).not.toBeInTheDocument();
    expect(screen.getByTestId("profile-row-1")).toBeInTheDocument();
    expect(daemon.calls.some((c) => c.method === "profile.delete")).toBe(false);
  });

  it("a failed delete stays open with the daemon's message visible (it used to vanish into console.error)", async () => {
    const { daemon } = await renderWithProfiles([PROFILE]);
    fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
    fireEvent.click(await screen.findByTestId("profile-delete-1"));
    await flush();
    daemon.failNonUsageWith = new Error("profile 1 is in use by a running task");
    fireEvent.click(screen.getByTestId("profile-delete-confirm-1"));
    await flush();

    expect(screen.getByTestId("profile-delete-dialog-error")).toHaveTextContent("profile 1 is in use by a running task");
    expect(screen.getByTestId("profile-row-1")).toBeInTheDocument();
    // And it can be retried once the daemon allows it.
    daemon.failNonUsageWith = null;
    fireEvent.click(screen.getByTestId("profile-delete-confirm-1"));
    await flush();
    expect(daemon.calls.filter((c) => c.method === "profile.delete")).toHaveLength(2);
    // The retry succeeded: the dialog closes and the row goes once the daemon's event arrives.
    daemon.emit("profile.deleted", { id: 1 });
    await flush();
    expect(screen.queryByTestId("profile-delete-dialog")).not.toBeInTheDocument();
    expect(screen.queryByTestId("profile-row-1")).not.toBeInTheDocument();
  });

  it("reflects a profile.created event from outside its own mutation, without a manual refresh", async () => {
    const { daemon } = await renderWithProfiles([]);

    expect(screen.getByTestId("profiles-empty-state")).toBeInTheDocument();

    act(() => {
      daemon.emit("profile.created", { profile: PROFILE });
    });
    await flush();

    expect(screen.getByTestId("profile-row-1")).toBeInTheDocument();
    expect(screen.queryByTestId("profiles-empty-state")).not.toBeInTheDocument();
  });

  it("reflects a profile.deleted event by removing the row", async () => {
    const { daemon } = await renderWithProfiles([PROFILE]);
    expect(screen.getByTestId("profile-row-1")).toBeInTheDocument();

    act(() => {
      daemon.emit("profile.deleted", { id: 1 });
    });
    await flush();

    expect(screen.queryByTestId("profile-row-1")).not.toBeInTheDocument();
  });
});

describe("profiles-section model field (ADR-0025)", () => {
  const PROVIDERS = {
    providers: [
      {
        id: "claude-native",
        label: "Claude Code",
        models: [
          { id: "sonnet", label: "Sonnet" },
          { id: "opus", label: "Opus" },
        ],
      },
      { id: "glm", label: "GLM" },
    ],
  };

  it("profile editor saves model", async () => {
    const { daemon } = await renderWithProfiles([PROFILE], PROVIDERS);

    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();
    fireEvent.change(screen.getByTestId("profile-form-name"), { target: { value: "Cheap" } });
    // The shared provider+model picker (field variant): opens on the current provider's models.
    fireEvent.click(screen.getByTestId("profile-form-provider"));
    const rows = (await screen.findAllByRole("option")).map((o) => o.textContent);
    expect(rows).toEqual(expect.arrayContaining(["Default model", "Sonnet", "Opus"].map((t) => expect.stringContaining(t))));
    fireEvent.click(screen.getByTestId("model-row-claude-native:sonnet"));
    await flush();
    expect(screen.getByTestId("profile-form-provider")).toHaveTextContent("Sonnet");
    fireEvent.click(screen.getByTestId("profile-form-submit"));
    await flush();

    expect(daemon.calls.find((c) => c.method === "profile.create")?.params).toMatchObject({ name: "Cheap", provider: "claude-native", model: "sonnet" });
  });

  it("choosing another provider in the picker resets the model, mode and auto-accept", async () => {
    const providers = {
      providers: [
        { id: "claude-native", label: "Claude Code", credentialKind: "oauth", accountProvider: "anthropic", models: [{ id: "opus", label: "Opus" }] },
        {
          id: "glm",
          label: "GLM",
          kind: "cli",
          supportsAutoAccept: true,
          defaultMode: "default",
          modes: [
            { id: "default", label: "Ask" },
            { id: "bypass", label: "Auto", autoApproves: true },
          ],
          models: [{ id: "glm-5.3", label: "GLM 5.3" }],
        },
      ],
    };
    const { daemon } = await renderWithProfiles([PROFILE], providers);

    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();
    fireEvent.change(screen.getByTestId("profile-form-name"), { target: { value: "Other" } });
    // Pick GLM, its model, a non-default mode and auto-accept...
    fireEvent.click(screen.getByTestId("profile-form-provider"));
    { const profilesTab = screen.queryByTestId("model-profiles-tab"); if (profilesTab) fireEvent.click(profilesTab); }
    fireEvent.click(screen.getByTestId("model-provider-glm"));
    fireEvent.click(screen.getByTestId("model-row-glm:glm-5.3"));
    await flush();
    fireEvent.click(screen.getByTestId("profile-form-permission-mode"));
    fireEvent.click(await screen.findByRole("option", { name: "Auto" }));
    await flush();
    fireEvent.click(screen.getByTestId("profile-form-auto-accept"));
    expect(screen.getByTestId("profile-form-auto-accept")).toBeChecked();

    // ...then switch back to Claude: the provider-scoped fields do not carry over.
    // (A just-closed Radix Select returns focus late, which would dismiss a popover opened in the same tick.)
    await act(async () => {
      await new Promise((r) => setTimeout(r, 50));
    });
    fireEvent.click(screen.getByTestId("profile-form-provider"));
    { const profilesTab = screen.queryByTestId("model-profiles-tab"); if (profilesTab) fireEvent.click(profilesTab); }
    fireEvent.click(screen.getByTestId("model-provider-claude-native"));
    fireEvent.click(screen.getByTestId("model-row-claude-native:"));
    await flush();
    expect(screen.queryByTestId("profile-form-auto-accept")).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId("profile-form-submit"));
    await flush();

    expect(daemon.calls.find((c) => c.method === "profile.create")?.params).toMatchObject({
      name: "Other",
      provider: "claude-native",
      model: "",
      permissionMode: "",
      autoAccept: false,
    });
  });

  it("an edit form keeps a saved model id the catalog does not list, shows it, and saves it unchanged", async () => {
    const { daemon } = await renderWithProfiles([{ ...PROFILE, Model: "retired-model" }], PROVIDERS);
    fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
    fireEvent.click(await screen.findByTestId("profile-edit-1"));
    await flush();
    expect(screen.getByTestId("profile-edit-form-1-provider")).toHaveTextContent("retired-model");
    fireEvent.click(screen.getByTestId("profile-edit-form-1-submit"));
    await flush();
    expect(daemon.calls.find((c) => c.method === "profile.update")?.params).toMatchObject({ id: 1, model: "retired-model" });
  });

  it("profile list shows the model", async () => {
    await renderWithProfiles([{ ...PROFILE, Model: "opus" }], PROVIDERS);

    expect(screen.getByTestId("profile-row-1")).toHaveTextContent("Opus");
  });
});

describe("profiles-section ★ default agent (run-config IA)", () => {
  it("marks a profile default, and clicking its star again clears it", async () => {
    await renderWithProfiles([PROFILE]);

    const star = screen.getByTestId("profile-default-1");
    expect(star).toHaveAttribute("aria-pressed", "false");

    fireEvent.click(star);
    expect(screen.getByTestId("profile-default-1")).toHaveAttribute("aria-pressed", "true");
    expect(window.localStorage.getItem("smind:settings:defaultAgentId")).toBe("1");

    fireEvent.click(screen.getByTestId("profile-default-1"));
    expect(screen.getByTestId("profile-default-1")).toHaveAttribute("aria-pressed", "false");
    expect(window.localStorage.getItem("smind:settings:defaultAgentId")).toBeNull();
  });

  it("clears the default when its agent is deleted", async () => {
    const { daemon } = await renderWithProfiles([PROFILE]);

    fireEvent.click(screen.getByTestId("profile-default-1"));
    expect(window.localStorage.getItem("smind:settings:defaultAgentId")).toBe("1");

    fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
    fireEvent.click(await screen.findByTestId("profile-delete-1"));
    await flush();
    fireEvent.click(screen.getByTestId("profile-delete-confirm-1"));
    await flush();
    daemon.emit("profile.deleted", { id: 1 });
    await flush();

    expect(window.localStorage.getItem("smind:settings:defaultAgentId")).toBeNull();
  });
});

describe("profiles-section inline edit's provider health dot (run-config IA)", () => {
  it("renders the profile's provider health from the shared provider.test cache", async () => {
    // The dot answers "can a run on this provider start?", so the cached
    // test's key is the provider's own id (claude-native runs on the CLI's
    // login), not its accounts-vocabulary id.
    const { daemon, view } = await renderWithProfiles(
      [PROFILE],
      { providers: [{ id: "claude-native", label: "Claude Code", credentialKind: "oauth", accountProvider: "anthropic" }] },
    );

    // Opening the editor makes sure its provider has a health answer: one local check, run once however
    // often the form re-renders, written to the shared cache.
    daemon.testResults = { "claude-native": { ok: false, detail: "claude not found on PATH" } };
    fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
    fireEvent.click(await screen.findByTestId("profile-edit-1"));
    await flush();
    // The provider's own id (run readiness) and its account id (the Providers rows' credential check).
    expect(daemon.countCalls("provider.test")).toBe(2);
    expect(screen.getByTestId("profile-edit-form-1-provider-health")).toHaveAttribute("data-status", "failed");

    // A result landing in the shared cache by another path (a Test button, the sidebar's count, the
    // picker) flips the dot live -- write it the way useRunProviderTest does.
    const { runTest } = renderHookWithDaemon(() => useRunProviderTest(), daemon, {
      initialProps: undefined,
      queryClient: view.queryClient(),
    }).result.current;
    daemon.testResults = { "claude-native": { ok: true, detail: "found /usr/local/bin/claude" } };
    await act(async () => {
      runTest("claude-native");
    });
    await flush();
    // One more call: the Test button's own. The dot re-read the shared cache; it did not fetch again.
    expect(daemon.countCalls("provider.test")).toBe(3);
    expect(screen.getByTestId("profile-edit-form-1-provider-health")).toHaveAttribute("data-status", "ok");
  });
});

describe("profile form uses the shared run-config pickers (ADR-0032 S4)", () => {
  it("profile form uses the shared provider/model, mode and thinking pickers", async () => {
    await renderWithProfiles([PROFILE]);
    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();

    // Provider + model: the composer's picker (its trigger names "Model: <provider · model>", glyph included),
    // in the field variant (full width, opens downwards).
    const picker = screen.getByTestId("profile-form-provider");
    expect(picker).toHaveAttribute("aria-label", expect.stringMatching(/^Model: /));
    expect(within(picker).getByTestId("provider-glyph")).toBeInTheDocument();
    expect(picker.className).toContain("w-full");
    fireEvent.click(picker);
    expect(screen.getByTestId("model-picker-popover")).toHaveAttribute("data-side", "bottom");
    expect(screen.queryByTestId("model-profiles-band")).not.toBeInTheDocument();
    fireEvent.keyDown(screen.getByTestId("model-search-input"), { key: "Escape" });

    // Mode and thinking: the same controls as the toolbar, same labels and help text.
    const mode = screen.getByTestId("profile-form-permission-mode");
    expect(mode).toHaveAttribute("aria-label", "Permission mode");
    expect(screen.getByTestId("profile-form-thinking-level")).toHaveAttribute("aria-label", "Thinking level");

    // The dangerous-mode styling is the toolbar's too: an auto-approving mode flags the field.
    expect(mode).not.toHaveAttribute("data-danger");
    fireEvent.click(mode);
    fireEvent.click(await screen.findByRole("option", { name: "Bypass" }));
    await flush();
    expect(screen.getByTestId("profile-form-permission-mode")).toHaveAttribute("data-danger", "true");
  });

  describe("ADR-0041 seat contract and failover", () => {
    const SEAT = {
      ...PROFILE,
      OrchestrationTools: true,
      Instructions: "Stay in scope.",
      Skills: ["smind-peer"],
      ChildPolicy: "leaf",
      OnRateLimit: "wait",
    };
    const OTHER = { ...PROFILE, ID: 2, Name: "Codex fast", Provider: "codex" };
    const THIRD = { ...PROFILE, ID: 3, Name: "GLM", Provider: "glm" };

    async function openEditViaIntent(profiles: unknown[], id = 1) {
      setSettingsIntent({ kind: "editProfile", id });
      const view = await renderWithProfiles(profiles);
      await screen.findByTestId(`profile-edit-form-${id}-orchestration-tools`);
      return view;
    }

    function updateParams(daemon: FakeUsageDaemon) {
      return daemon.calls.filter((c) => c.method === "profile.update").at(-1)?.params;
    }

    it("keeps failover and contract fields when saving an unrelated edit", async () => {
      const { daemon } = await openEditViaIntent([SEAT, OTHER]);
      fireEvent.change(screen.getByTestId("profile-edit-form-1-notes"), { target: { value: "new notes" } });
      fireEvent.click(screen.getByTestId("profile-edit-form-1-submit"));
      await flush();

      expect(updateParams(daemon)).toMatchObject({
        notes: "new notes",
        onRateLimit: "wait",
        fallbackProfileId: null,
        orchestrationTools: true,
        instructions: "Stay in scope.",
        skills: ["smind-peer"],
        childPolicy: "leaf",
        childProfileIds: [],
      });
    });

    // #1734: the form shows a slice of the profile. Everything else must survive the save: either it is sent back
    // unchanged (the slice) or it is left out so the daemon keeps it (the rest; internal/wsapi
    // TestProfileUpdate_FormPayloadKeepsEveryFieldItDoesNotSend pins that side).
    it("sends the fields it shows back unchanged and leaves out every field it does not show", async () => {
      const full = {
        ...SEAT,
        Provider: "codex",
        AutoAccept: true,
        Model: "gpt-5",
        PermissionMode: "plan",
        OnRateLimit: "wait",
        FallbackProfileID: 2,
        ChildPolicy: "profiles",
        ChildProfileIDs: [3],
        AgentQuestions: true,
        codeMode: true,
        Questions: "decline",
        Tools: ["smind"],
        Brief: "required",
        MaxTurns: 30,
        BudgetUSD: 4.5,
        MaxConcurrentRuns: 2,
        StuckAfterMinutes: 45,
        TargetLeadCount: 3,
        trainsOnData: true,
        defaultWorktree: "none",
        fastTools: false,
      };
      const { daemon } = await openEditViaIntent([full, { ...OTHER, ID: 2 }, THIRD], 1);
      fireEvent.change(screen.getByTestId("profile-edit-form-1-notes"), { target: { value: "new notes" } });
      fireEvent.click(screen.getByTestId("profile-edit-form-1-submit"));
      await flush();

      const sent = updateParams(daemon) as Record<string, unknown>;
      expect(Object.keys(sent).sort()).toEqual(
        [
          "agentQuestions", "autoAccept", "childPolicy", "childProfileIds", "codeMode", "fallbackProfileId", "id", "instructions", "model", "name",
          "notes", "onRateLimit", "orchestrationTools", "permissionMode", "provider", "skills", "thinkingLevel",
        ].sort(),
      );
      expect(sent).toMatchObject({
        id: 1, name: "UI work", provider: "codex", permissionMode: "plan", model: "gpt-5", notes: "new notes", onRateLimit: "wait",
        fallbackProfileId: 2, orchestrationTools: true, instructions: "Stay in scope.", skills: ["smind-peer"], childPolicy: "profiles", childProfileIds: [3], codeMode: true,
      });
    });

    it("keeps a legacy profile legacy (childPolicy empty, orchestrationTools null)", async () => {
      const { daemon } = await openEditViaIntent([PROFILE]);
      fireEvent.click(screen.getByTestId("profile-edit-form-1-submit"));
      await flush();
      expect(updateParams(daemon)).toMatchObject({ orchestrationTools: null, instructions: "", skills: [], childPolicy: "", onRateLimit: "none" });
    });

    const selectOption = (trigger: HTMLElement, optionName: string) => {
      fireEvent.click(trigger);
      fireEvent.click(screen.getByRole("option", { name: optionName }));
    };

    it.each([
      ["Unmanaged", null],
      ["On", true],
      ["Off", false],
    ] as const)("sends orchestrationTools null/true/false per the select (%s)", async (label, want) => {
      // Start from the opposite so the change is a real one.
      const start = want === true ? { ...PROFILE, OrchestrationTools: false } : { ...PROFILE, OrchestrationTools: true };
      const { daemon } = await openEditViaIntent([start]);
      selectOption(screen.getByTestId("profile-edit-form-1-orchestration-tools"), label);
      fireEvent.click(screen.getByTestId("profile-edit-form-1-submit"));
      await flush();
      expect(updateParams(daemon)).toMatchObject({ orchestrationTools: want });
    });

    it("shows child profiles only for childPolicy profiles, excluding the profile itself", async () => {
      const { daemon } = await openEditViaIntent([PROFILE, OTHER, THIRD]);
      expect(screen.queryByTestId("profile-edit-form-1-child-profiles")).not.toBeInTheDocument();

      selectOption(screen.getByTestId("profile-edit-form-1-child-policy"), "Profiles");
      const list = screen.getByTestId("profile-edit-form-1-child-profiles");
      expect(within(list).getAllByRole("checkbox")).toHaveLength(2);
      expect(screen.queryByTestId("profile-edit-form-1-child-profile-1")).not.toBeInTheDocument();

      fireEvent.click(screen.getByTestId("profile-edit-form-1-child-profile-3"));
      fireEvent.click(screen.getByTestId("profile-edit-form-1-submit"));
      await flush();
      expect(updateParams(daemon)).toMatchObject({ childPolicy: "profiles", childProfileIds: [3] });
    });

    it("shows the fallback profile select only for onRateLimit fallback", async () => {
      const { daemon } = await openEditViaIntent([PROFILE, OTHER]);
      expect(screen.queryByTestId("profile-edit-form-1-fallback-profile")).not.toBeInTheDocument();

      selectOption(screen.getByTestId("profile-edit-form-1-on-rate-limit"), "Fallback");
      const fallback = screen.getByTestId("profile-edit-form-1-fallback-profile");
      fireEvent.click(fallback);
      const opt = screen.getByRole("option", { name: "Codex fast (codex)" });
      expect(opt).toBeInTheDocument();
      fireEvent.click(opt);

      fireEvent.click(screen.getByTestId("profile-edit-form-1-submit"));
      await flush();
      expect(updateParams(daemon)).toMatchObject({ onRateLimit: "fallback", fallbackProfileId: 2 });
    });

    it("drops the fallback profile when the person switches the policy away from fallback", async () => {
      const { daemon } = await openEditViaIntent([PROFILE, OTHER]);
      selectOption(screen.getByTestId("profile-edit-form-1-on-rate-limit"), "Fallback");
      fireEvent.click(screen.getByTestId("profile-edit-form-1-fallback-profile"));
      fireEvent.click(screen.getByRole("option", { name: "Codex fast (codex)" }));
      selectOption(screen.getByTestId("profile-edit-form-1-on-rate-limit"), "None");
      fireEvent.click(screen.getByTestId("profile-edit-form-1-submit"));
      await flush();
      expect(updateParams(daemon)).toMatchObject({ onRateLimit: "none", fallbackProfileId: null });
    });

    it("renders a daemon validation error inline and keeps the form open with the edits", async () => {
      const { daemon } = await openEditViaIntent([PROFILE, { ...OTHER, Provider: "claude-native" }]);
      const call = daemon.client.call.bind(daemon.client);
      vi.spyOn(daemon.client, "call").mockImplementation(async (method: string, params?: unknown) => {
        if (method === "profile.update") throw new Error("fallback profile must be on a different provider");
        return call(method, params as never);
      });

      selectOption(screen.getByTestId("profile-edit-form-1-on-rate-limit"), "Fallback");
      selectOption(screen.getByTestId("profile-edit-form-1-fallback-profile"), "Codex fast (claude-native)");
      fireEvent.click(screen.getByTestId("profile-edit-form-1-submit"));
      await flush();

      expect(screen.getByTestId("profile-edit-form-1-error")).toHaveTextContent("fallback profile must be on a different provider");
      expect(screen.getByTestId("profile-edit-form-1-on-rate-limit")).toHaveTextContent("Fallback");
      expect(screen.getByTestId("profile-edit-form-1-fallback-profile")).toHaveTextContent("Codex fast (claude-native)");
    });

    it("profile_contract_selects_use_shared_wrapper", async () => {
      await openEditViaIntent([PROFILE, OTHER]);

      const tools = screen.getByLabelText("Orchestration tools");
      const childPolicy = screen.getByLabelText("Child policy");
      const onRateLimit = screen.getByLabelText("On rate limit");
      expect(tools).toHaveAttribute("role", "combobox");
      expect(childPolicy).toHaveAttribute("role", "combobox");
      expect(onRateLimit).toHaveAttribute("role", "combobox");

      // Keyboard open + select "Off" resets childPolicy to "None" and disables Leaf/Profiles.
      selectOption(childPolicy, "Leaf");
      expect(childPolicy).toHaveTextContent("Leaf");

      fireEvent.keyDown(tools, { key: "ArrowDown" });
      fireEvent.click(screen.getByRole("option", { name: "Off" }));
      expect(tools).toHaveTextContent("Off");
      expect(childPolicy).toHaveTextContent("None");

      fireEvent.click(childPolicy);
      expect(screen.getByRole("option", { name: "Leaf" })).toHaveAttribute("aria-disabled", "true");
      expect(screen.getByRole("option", { name: "Profiles" })).toHaveAttribute("aria-disabled", "true");
      fireEvent.click(screen.getByRole("option", { name: "None" }));

      // Re-enabling tools re-enables Leaf/Profiles; fallback profile supports label association + clearing.
      selectOption(tools, "On");
      fireEvent.click(childPolicy);
      expect(screen.getByRole("option", { name: "Profiles" })).not.toHaveAttribute("aria-disabled", "true");
      fireEvent.click(screen.getByRole("option", { name: "Profiles" }));
      expect(childPolicy).toHaveTextContent("Profiles");

      selectOption(onRateLimit, "Fallback");
      const fallback = screen.getByLabelText("Fallback profile");
      expect(fallback).toHaveAttribute("role", "combobox");
      selectOption(fallback, "Codex fast (codex)");
      expect(fallback).toHaveTextContent("Codex fast (codex)");
      selectOption(fallback, "Choose a profile…");
      expect(fallback).toHaveTextContent("Choose a profile…");
    });

    it("instructions over 16 KiB blocks save with a message", async () => {
      const { daemon } = await openEditViaIntent([PROFILE]);
      // 5462 three-byte characters = 16386 bytes, though only 5462 UTF-16 units.
      fireEvent.change(screen.getByTestId("profile-edit-form-1-instructions"), { target: { value: "€".repeat(5462) } });

      expect(screen.getByTestId("profile-edit-form-1-instructions-count")).toHaveTextContent("16386 / 16384 bytes");
      expect(screen.getByTestId("profile-edit-form-1-instructions-count")).toHaveTextContent(/too long/);
      expect(screen.getByTestId("profile-edit-form-1-submit")).toBeDisabled();

      fireEvent.change(screen.getByTestId("profile-edit-form-1-instructions"), { target: { value: "ok" } });
      expect(screen.getByTestId("profile-edit-form-1-submit")).not.toBeDisabled();
      expect(daemon.calls.some((c) => c.method === "profile.update")).toBe(false);
    });
  });

  describe("actions menu while it fades out", () => {
    afterEach(() => vi.restoreAllMocks());

    // Radix keeps a closing menu mounted while its exit animation runs; jsdom has none, so fake one.
    function holdClosingMenu() {
      const real = window.getComputedStyle.bind(window);
      const fake = (el: Element, pseudo?: string | null) =>
        el instanceof HTMLElement && el.getAttribute("role") === "menu"
          ? ({
              get animationName() {
                return el.dataset.state === "open" ? "fade-in" : "fade-out";
              },
              display: "block",
            } as CSSStyleDeclaration)
          : real(el, pseudo);
      vi.spyOn(window, "getComputedStyle").mockImplementation(fake);
      vi.spyOn(globalThis, "getComputedStyle").mockImplementation(fake);
    }

    it("Edit does not turn into Close under the pointer once the editor opens", async () => {
      holdClosingMenu();
      await renderWithProfiles([PROFILE]);
      fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
      fireEvent.click(await screen.findByTestId("profile-edit-1"));
      await flush();
      expect(screen.getByTestId("profile-edit-form-1-name")).toBeInTheDocument();
      expect(screen.getByTestId("profile-edit-1")).toHaveTextContent("Edit");
    });

    it("reopening the menu on an open editor offers Close", async () => {
      await renderWithProfiles([PROFILE]);
      fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
      fireEvent.click(await screen.findByTestId("profile-edit-1"));
      await flush();
      fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
      expect(await screen.findByTestId("profile-edit-1")).toHaveTextContent("Close");
    });
  });
});

describe("profile editor with a provider instance", () => {
  it("offers the instance in the provider picker and saves it as the profile's provider", async () => {
    const providers = {
      providers: [
        { id: "claude-native", label: "Claude Code", runner: "claude-native", defaultMode: "acceptEdits", modes: [{ id: "acceptEdits", label: "Accept file edits" }], models: [] },
        {
          id: "claude-work",
          label: "Claude work",
          runner: "claude-native",
          extends: "claude-native",
          custom: true,
          defaultMode: "acceptEdits",
          modes: [{ id: "acceptEdits", label: "Accept file edits" }],
          models: [],
        },
      ],
    };
    const { daemon } = await renderWithProfiles([PROFILE], providers);
    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();
    fireEvent.change(screen.getByTestId("profile-form-name"), { target: { value: "Work login" } });
    fireEvent.click(screen.getByTestId("profile-form-provider"));
    { const profilesTab = screen.queryByTestId("model-profiles-tab"); if (profilesTab) fireEvent.click(profilesTab); }
    fireEvent.click(screen.getByTestId("model-provider-claude-work"));
    fireEvent.click(screen.getByTestId("model-row-claude-work:"));
    await flush();
    // Thinking is offered: the instance runs through claude-native.
    expect(screen.getByTestId("profile-form-thinking-level")).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("profile-form-submit"));
    await flush();
    expect(daemon.calls.find((c) => c.method === "profile.create")?.params).toMatchObject({ name: "Work login", provider: "claude-work" });
  });
});

describe("profile editor Claude effort", () => {
  const providers = {
    providers: [
      {
        id: "claude-native",
        label: "Claude Code",
        runner: "claude-native",
        defaultMode: "acceptEdits",
        modes: [{ id: "acceptEdits", label: "Accept file edits" }],
        models: [
          { id: "opus", label: "Opus", default: true, efforts: [{ id: "low" }, { id: "medium" }, { id: "high" }, { id: "xhigh" }, { id: "max" }] },
          { id: "gw", label: "Gateway", efforts: [{ id: "low" }, { id: "medium" }, { id: "high" }] },
        ],
      },
    ],
  };

  it("offers thinking words and the model's effort ids in the field select, and saves the effort", async () => {
    const { daemon } = await renderWithProfiles([PROFILE], providers);
    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();
    fireEvent.change(screen.getByTestId("profile-form-name"), { target: { value: "Deep" } });
    const level = screen.getByTestId("profile-form-thinking-level");
    expect(level).toHaveAttribute("aria-label", "Thinking level");
    fireEvent.click(level);
    const options = await screen.findAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual(["Composer default", "Off", "Standard", "Extended", "Low", "Medium", "High", "Extra high", "Max"]);
    expect(screen.getByText("Thinking")).toBeInTheDocument();
    expect(screen.getByText("Effort")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("option", { name: "High" }));
    await flush();
    fireEvent.click(screen.getByTestId("profile-form-submit"));
    await flush();
    expect(daemon.calls.find((c) => c.method === "profile.create")?.params).toMatchObject({ provider: "claude-native", thinkingLevel: "high" });
  });

  it("drops an effort the newly selected model does not list", async () => {
    await renderWithProfiles([PROFILE], providers);
    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();
    fireEvent.click(screen.getByTestId("profile-form-thinking-level"));
    fireEvent.click(await screen.findByRole("option", { name: "Extra high" }));
    await flush();
    fireEvent.click(screen.getByTestId("profile-form-provider"));
    { const profilesTab = screen.queryByTestId("model-profiles-tab"); if (profilesTab) fireEvent.click(profilesTab); }
    const drill = screen.queryByTestId("model-provider-claude-native");
    if (drill) fireEvent.click(drill);
    fireEvent.click(await screen.findByTestId("model-row-claude-native:gw"));
    await flush();
    expect(screen.getByTestId("profile-form-thinking-level")).toHaveTextContent("Composer default");
  });
});

describe("profile editor reasoning level for codex-native", () => {
  const providers = {
    providers: [
      { id: "claude-native", label: "Claude Code", runner: "claude-native", defaultMode: "acceptEdits", modes: [{ id: "acceptEdits", label: "Accept file edits" }], models: [] },
      {
        id: "codex-native",
        label: "Codex",
        runner: "codex-native",
        defaultMode: "default",
        modes: [{ id: "default", label: "Default" }],
        models: [{ id: "m-wide", label: "Wide", default: true, defaultEffort: "medium", efforts: [{ id: "low" }, { id: "medium" }, { id: "xhigh" }] }],
      },
    ],
  };

  it("pins a codex effort, and a provider switch clears it", async () => {
    const { daemon } = await renderWithProfiles([PROFILE], providers);
    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();
    fireEvent.change(screen.getByTestId("profile-form-name"), { target: { value: "Codex deep" } });
    fireEvent.click(screen.getByTestId("profile-form-provider"));
    { const profilesTab = screen.queryByTestId("model-profiles-tab"); if (profilesTab) fireEvent.click(profilesTab); }
    fireEvent.click(screen.getByTestId("model-provider-codex-native"));
    fireEvent.click(screen.getByTestId("model-row-codex-native:m-wide"));
    await flush();
    const level = screen.getByTestId("profile-form-thinking-level");
    expect(level).toHaveAttribute("aria-label", "Reasoning level");
    fireEvent.click(level);
    fireEvent.click(await screen.findByRole("option", { name: "Extra high" }));
    await flush();
    expect(screen.getByTestId("profile-form-thinking-level")).toHaveTextContent("Extra high");
    fireEvent.click(screen.getByTestId("profile-form-submit"));
    await flush();
    expect(daemon.calls.find((c) => c.method === "profile.create")?.params).toMatchObject({ provider: "codex-native", thinkingLevel: "xhigh" });
  });

  it("clears the pinned effort when the provider changes to one that does not list it", async () => {
    const { daemon } = await renderWithProfiles([PROFILE], providers);
    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();
    fireEvent.change(screen.getByTestId("profile-form-name"), { target: { value: "Switcher" } });
    fireEvent.click(screen.getByTestId("profile-form-provider"));
    { const profilesTab = screen.queryByTestId("model-profiles-tab"); if (profilesTab) fireEvent.click(profilesTab); }
    fireEvent.click(screen.getByTestId("model-provider-codex-native"));
    fireEvent.click(screen.getByTestId("model-row-codex-native:m-wide"));
    await flush();
    fireEvent.click(screen.getByTestId("profile-form-thinking-level"));
    fireEvent.click(await screen.findByRole("option", { name: "Extra high" }));
    await flush();
    fireEvent.click(screen.getByTestId("profile-form-provider"));
    { const profilesTab = screen.queryByTestId("model-profiles-tab"); if (profilesTab) fireEvent.click(profilesTab); }
    fireEvent.click(screen.getByTestId("model-provider-claude-native"));
    fireEvent.click(screen.getByTestId("model-row-claude-native:"));
    await flush();
    expect(screen.getByTestId("profile-form-thinking-level")).toHaveAttribute("aria-label", "Thinking level");
    fireEvent.click(screen.getByTestId("profile-form-submit"));
    await flush();
    expect(daemon.calls.find((c) => c.method === "profile.create")?.params).toMatchObject({ provider: "claude-native", thinkingLevel: "" });
  });

  it("agent questions opt-in is gated to Codex/ACP providers and saves through profile.update", async () => {
    const codexProfile = { ...PROFILE, ID: 2, Name: "Codex work", Provider: "codex-native", PermissionMode: "auto", ThinkingLevel: "", AgentQuestions: false };
    const glmProfile = { ...PROFILE, ID: 3, Name: "GLM work", Provider: "glm", PermissionMode: "default", ThinkingLevel: "", AgentQuestions: true };
    const { daemon } = await renderWithProfiles([PROFILE, codexProfile, glmProfile], providers);

    // Claude native does not show the opt-in toggle.
    fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
    fireEvent.click(await screen.findByTestId("profile-edit-1"));
    await flush();
    expect(screen.queryByTestId("profile-edit-form-1-agent-questions")).not.toBeInTheDocument();

    // ACP provider shows the toggle with its existing stored state.
    fireEvent.pointerDown(screen.getByTestId("profile-menu-3"), { button: 0 });
    fireEvent.click(await screen.findByTestId("profile-edit-3"));
    await flush();
    expect(screen.getByTestId("profile-edit-form-3-agent-questions")).toHaveAttribute("data-state", "checked");

    // Codex native shows the toggle and saves changes via profile.update.
    fireEvent.pointerDown(screen.getByTestId("profile-menu-2"), { button: 0 });
    fireEvent.click(await screen.findByTestId("profile-edit-2"));
    await flush();
    const toggle = screen.getByTestId("profile-edit-form-2-agent-questions");
    expect(toggle).toHaveAttribute("data-state", "unchecked");
    fireEvent.click(toggle);
    fireEvent.click(screen.getByTestId("profile-edit-form-2-submit"));
    await flush();

    expect(daemon.calls.find((c) => c.method === "profile.update")?.params).toMatchObject({
      id: 2,
      agentQuestions: true,
    });
  });
});

// Issue 1061 AC12/AC13/AC16 in the profile editor: a gateway instance (custom ANTHROPIC_BASE_URL) lists auto disabled
// with the daemon's reason and only the gateway-safe efforts; bypass and the safe efforts still save.
describe("profile editor on a Claude gateway instance (issue 1061)", () => {
  const GATEWAY_AUTO_REASON =
    "auto mode needs Anthropic's own safety check, which an LLM gateway usually cannot answer; use default or acceptEdits, or turn on this instance's allowGatewayAuto opt-in if your gateway forwards the check";
  const MODES = [
    { id: "acceptEdits", label: "Accept file edits" },
    { id: "default", label: "Always ask" },
    { id: "plan", label: "Plan mode" },
    { id: "auto", label: "Auto mode", autoApproves: true },
    { id: "bypassPermissions", label: "Bypass", autoApproves: true },
  ];
  const ALL_EFFORTS = [{ id: "low" }, { id: "medium" }, { id: "high" }, { id: "xhigh" }, { id: "max" }];
  const providers = {
    providers: [
      { id: "claude-native", label: "Claude Code", runner: "claude-native", defaultMode: "acceptEdits", modes: MODES, models: [{ id: "opus", label: "Opus", default: true, efforts: ALL_EFFORTS }] },
      {
        id: "claude-gw",
        label: "Claude gateway",
        runner: "claude-native",
        extends: "claude-native",
        custom: true,
        defaultMode: "acceptEdits",
        modes: MODES.map((m) => (m.id === "auto" ? { ...m, disabled: true, disabledReason: GATEWAY_AUTO_REASON } : m)),
        models: [{ id: "opus", label: "Opus", default: true, efforts: ALL_EFFORTS.slice(0, 3) }],
      },
    ],
  };

  async function openOnGateway() {
    const view = await renderWithProfiles([PROFILE], providers);
    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();
    fireEvent.change(screen.getByTestId("profile-form-name"), { target: { value: "Gateway seat" } });
    fireEvent.click(screen.getByTestId("profile-form-provider"));
    { const profilesTab = screen.queryByTestId("model-profiles-tab"); if (profilesTab) fireEvent.click(profilesTab); }
    const drill = screen.queryByTestId("model-provider-claude-gw");
    if (drill) fireEvent.click(drill);
    fireEvent.click(await screen.findByTestId("model-row-claude-gw:opus"));
    await flush();
    return view;
  }

  it("the mode field shows auto disabled with the reason and saves bypass unchanged", async () => {
    const { daemon } = await openOnGateway();
    fireEvent.click(screen.getByTestId("profile-form-permission-mode"));
    const options = await screen.findAllByRole("option");
    // A field item with a description (here the disabled reason) carries its label as aria-label; the others are their text.
    expect(options.map((o) => o.getAttribute("aria-label") ?? o.textContent)).toEqual(["Provider default", "Accept file edits", "Always ask", "Plan mode", "Auto mode", "Bypass"]);
    const auto = options[4];
    expect(auto).toHaveAttribute("aria-disabled", "true");
    expect(auto).toHaveTextContent(GATEWAY_AUTO_REASON);
    fireEvent.click(auto);
    await flush();
    expect(screen.getByTestId("profile-form-permission-mode")).toHaveTextContent("Provider default");
    fireEvent.click(screen.getByRole("option", { name: "Bypass" }));
    await flush();
    fireEvent.click(screen.getByTestId("profile-form-submit"));
    await flush();
    expect(daemon.calls.find((c) => c.method === "profile.create")?.params).toMatchObject({ provider: "claude-gw", permissionMode: "bypassPermissions" });
  });

  it("the thinking field offers only low, medium and high effort and saves the pick", async () => {
    const { daemon } = await openOnGateway();
    fireEvent.click(screen.getByTestId("profile-form-thinking-level"));
    const options = await screen.findAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual(["Composer default", "Off", "Standard", "Extended", "Low", "Medium", "High"]);
    fireEvent.click(screen.getByRole("option", { name: "Medium" }));
    await flush();
    fireEvent.click(screen.getByTestId("profile-form-submit"));
    await flush();
    expect(daemon.calls.find((c) => c.method === "profile.create")?.params).toMatchObject({ provider: "claude-gw", model: "opus", thinkingLevel: "medium" });
  });

  it("an effort the gateway does not list is cleared when the profile moves to it", async () => {
    await renderWithProfiles([PROFILE], providers);
    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();
    fireEvent.click(screen.getByTestId("profile-form-thinking-level"));
    fireEvent.click(await screen.findByRole("option", { name: "Max" }));
    await flush();
    expect(screen.getByTestId("profile-form-thinking-level")).toHaveTextContent("Max");
    fireEvent.click(screen.getByTestId("profile-form-provider"));
    { const profilesTab = screen.queryByTestId("model-profiles-tab"); if (profilesTab) fireEvent.click(profilesTab); }
    const back = screen.queryByTestId("model-picker-back");
    if (back && !screen.queryByTestId("model-row-claude-gw:opus")) fireEvent.click(back);
    const drill = screen.queryByTestId("model-provider-claude-gw");
    if (drill) fireEvent.click(drill);
    fireEvent.click(await screen.findByTestId("model-row-claude-gw:opus"));
    await flush();
    expect(screen.getByTestId("profile-form-thinking-level")).toHaveTextContent("Composer default");
  });
});

describe("profile glyph and preview (issue 1130)", () => {
  it("composer_picker_profile_glyph_editor_palette_consistency: the row and the editor preview show the same glyph, and the preview follows the name", async () => {
    await renderWithProfiles([PROFILE]);
    const rowGlyph = screen.getByTestId("profile-glyph-1");
    expect(rowGlyph).toHaveAttribute("data-initials", "UW");

    fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
    fireEvent.click(await screen.findByTestId("profile-edit-1"));
    await flush();

    const previewGlyph = screen.getByTestId("profile-edit-form-1-preview-glyph");
    expect(previewGlyph).toHaveAttribute("data-initials", "UW");
    expect(previewGlyph.getAttribute("data-shape")).toBe(rowGlyph.getAttribute("data-shape"));
    expect(screen.getByTestId("profile-edit-form-1-preview")).toHaveTextContent("UI work");

    fireEvent.change(screen.getByTestId("profile-edit-form-1-name"), { target: { value: "Quick Fixes" } });
    expect(screen.getByTestId("profile-edit-form-1-preview-glyph")).toHaveAttribute("data-initials", "QF");
    expect(screen.getByTestId("profile-edit-form-1-preview")).toHaveTextContent("Quick Fixes");
  });
});

describe("profiles-section Code Mode (PTC) toggle (issue 1695)", () => {
  it("defaults off on new profiles and sends codeMode: true when toggled on", async () => {
    const { daemon } = await renderWithProfiles([PROFILE]);
    fireEvent.click(screen.getByTestId("profile-new-button"));
    await flush();

    const toggle = screen.getByTestId("profile-form-code-mode");
    expect(toggle).toHaveAttribute("data-state", "unchecked");

    fireEvent.change(screen.getByTestId("profile-form-name"), { target: { value: "PTC Runner" } });
    fireEvent.click(toggle);
    expect(toggle).toHaveAttribute("data-state", "checked");

    fireEvent.click(screen.getByTestId("profile-form-submit"));
    await flush();

    expect(daemon.calls.find((c) => c.method === "profile.create")?.params).toMatchObject({
      name: "PTC Runner",
      codeMode: true,
    });
  });

  it("loads stored codeMode on inline edit and saves changes", async () => {
    const { daemon } = await renderWithProfiles([{ ...PROFILE, codeMode: true }]);
    fireEvent.pointerDown(screen.getByTestId("profile-menu-1"), { button: 0 });
    fireEvent.click(await screen.findByTestId("profile-edit-1"));
    await flush();

    const toggle = screen.getByTestId("profile-edit-form-1-code-mode");
    expect(toggle).toHaveAttribute("data-state", "checked");

    fireEvent.click(toggle);
    expect(toggle).toHaveAttribute("data-state", "unchecked");

    fireEvent.click(screen.getByTestId("profile-edit-form-1-submit"));
    await flush();

    expect(daemon.calls.find((c) => c.method === "profile.update")?.params).toMatchObject({
      id: 1,
      codeMode: false,
    });
  });
});
