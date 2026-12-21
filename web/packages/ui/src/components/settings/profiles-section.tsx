import { useEffect, useMemo, useState, type FormEvent } from "react";

import { LoadingRows } from "@/components/ui/loading-rows";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { useConfirmAction } from "@/hooks/use-confirm-action";
import { useLastDefined } from "@/hooks/use-last-defined";

import { SettingsSectionTitle } from "@/components/settings/settings-title";
import { RolePackBanner } from "@/components/settings/role-pack-banner";
import { registerSettingsSection, type SettingsSectionContext } from "@/components/settings/settings-registry";
import { SettingsEmptyCard, SettingsList, SettingsListRow } from "@/components/settings/settings-layout";
import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/form-error";

import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { StatusDot as SharedStatusDot } from "@/components/ui/status-dot";
import { useDefaultAgentId } from "@/hooks/use-default-agent";
import { useProviderCatalog } from "@/hooks/use-provider-catalog";
import { useProviderHealth } from "@/hooks/use-provider-health";
import { useCreateProfile, useDeleteProfile, useProfiles, useUpdateProfile } from "@/hooks/use-profiles";
import { AutoAcceptToggle } from "@/components/pickers/auto-accept-toggle";
import { Checkbox } from "@/components/ui/checkbox";
import { ModeSelect } from "@/components/pickers/mode-select";
import { ProviderModelPicker } from "@/components/pickers/provider-model-picker";
import { ThinkingSelect } from "@/components/pickers/thinking-select";
import { buildBrowserProviders } from "@/lib/model-browser";
import { isDangerousMode, providerModes, supportsAutoAccept } from "@/lib/permission-modes";
import { providerRunner } from "@/lib/provider-catalog";
import { subscribeSettingsIntent, takeSettingsIntent, type ProfileSeed } from "@/lib/settings-intent";
import { reasoningLevels, supportsThinking } from "@/lib/thinking-levels";
import { describeProfile } from "@/lib/describe-profile";
import type { AgentProfile, ModeInfo, ProviderInfo } from "@/lib/types";
import { Icons } from "@/lib/icons";
import { OwnerBadge } from "@/components/plugins/owner-badge";
import { ProfileGlyph } from "@/components/provider-icon";
import { requestClearCooldown } from "@/lib/gate-events";
import { ProfileContractFields } from "@/components/settings/profile-contract-fields";
import { contractFromProfile, contractParams, EMPTY_CONTRACT, instructionsBytes, INSTRUCTIONS_MAX_BYTES, type ProfileContractState } from "@/components/settings/profile-contract";

// "Provider default" (the empty id -- the provider's own default mode) is
// this form's own entry; the rest are the selected provider's own
// permission modes from provider.list (ADR-0019).
const PROVIDER_DEFAULT_MODE = { id: "", label: "Provider default" };

/** The form's "unset" row, which defers to the composer. */
const COMPOSER_DEFAULT_LEVEL = { id: "", label: "Composer default", help: "Use whatever the composer is set to for this profile's runs." };

/** The add/edit form's field state -- one instance shared by whichever card is open (the "new agent" card or a row's own inline edit), since only one is ever open at a time. */
interface ProfileFormState extends ProfileContractState {
  name: string;
  provider: string;
  permissionMode: string;
  autoAccept: boolean;
  agentQuestions: boolean;
  codeMode: boolean;
  thinkingLevel: string;
  /** ADR-0025: a model id from the provider's catalog; "" is the provider default. */
  model: string;
  notes: string;
}

type ProfileWithQuestions = AgentProfile & { AgentQuestions?: boolean };

function supportsAgentQuestions(provider: string, providers: ProviderInfo[]): boolean {
  const runner = providerRunner(provider, providers);
  return runner === "codex-native" || runner === "acp";
}

const EMPTY_FORM: ProfileFormState = { name: "", provider: "claude-native", permissionMode: "", autoAccept: false, agentQuestions: false, codeMode: false, thinkingLevel: "", model: "", notes: "", ...EMPTY_CONTRACT };

function formFromProfile(p: AgentProfile): ProfileFormState {
  return {
    name: p.Name,
    provider: p.Provider,
    permissionMode: p.PermissionMode,
    autoAccept: p.AutoAccept,
    agentQuestions: (p as ProfileWithQuestions).AgentQuestions === true,
    codeMode: p.codeMode === true,
    thinkingLevel: p.ThinkingLevel,
    model: p.Model ?? "",
    notes: p.Notes,
    ...contractFromProfile(p),
  };
}

function formFromSeed(seed: ProfileSeed): ProfileFormState {
  return {
    ...EMPTY_FORM,
    name: seed.name,
    provider: seed.provider,
    model: seed.model,
    permissionMode: seed.permissionMode ?? "",
    autoAccept: seed.autoAccept ?? false,
    thinkingLevel: seed.thinkingLevel ?? "",
  };
}

/** Which card is open: "new" for the add card (rendered at the top of the list), a profile id for that row's inline edit, or null for none. Only one is ever open -- opening one closes whichever was open before. */
type OpenCard = number | "new" | null;

/**
 * Settings -> Profiles (ADR-0014 / (removed 2026-12-09, see git history)):
 * create, edit, and delete named provider/permissionMode/thinkingLevel
 * bundles, stored in the daemon so every client (web, desktop, mobile,
 * CLI) shares the same list. No `model` field -- dropped from v1 entirely,
 * see the ADR's "Deferred: model" section.
 *
 * Live-updates via profile.created/updated/deleted (ctx.events, ADR 0009's
 * shape) in addition to the initial profile.list fetch, so a profile added
 * from a second tab or the CLI appears here without a manual reload.
 *
 * Both "add" and "edit" open the *same* inline `<ProfileForm>` card --
 * add opens it at the top of the list (a header "+ New agent" button, the
 * app-sidebar.tsx "+ New workspace" empty-state pattern), edit opens it
 * inline within that row. `openCard` is the one piece of state that says
 * which (if either) is open; there's exactly one shared form state
 * because only one card is ever open at a time.
 */
function ProfilesSection(_props: SettingsSectionContext) {
  // One profile.list / provider.list cache entry per connection (ADR-0032):
  // live updates arrive through the event bridge, so this section no longer
  // subscribes to profile.* itself, and a profile saved here reaches the
  // composer picker and the palette immediately.
  const profilesQuery = useProfiles();
  const profiles = profilesQuery.data ?? null;
  const { providersOrFallback: providers, settled: providersSettled } = useProviderCatalog();
  const [openCard, setOpenCard] = useState<OpenCard>(null);
  const [form, setForm] = useState<ProfileFormState>(EMPTY_FORM);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // The run-config IA plan's ★ default agent: which profile a brand-new
  // task's composer toolbar starts from (run-config-toolbar.tsx reads the
  // same stored id). Replaces General's old "Defaults for new tasks"
  // control -- see the plan's Decisions section.
  const { defaultAgentId, setDefaultAgentId } = useDefaultAgentId();
  const createProfile = useCreateProfile();
  const updateProfile = useUpdateProfile();
  const deleteProfile = useDeleteProfile();

  // Composer picker handoff (lib/settings-intent.ts): applied once the list has
  // loaded (an edit intent needs the profile), and again whenever one arrives
  // while this section is already open.
  const [intentTick, setIntentTick] = useState(0);
  useEffect(() => subscribeSettingsIntent(() => setIntentTick((t) => t + 1)), []);
  useEffect(() => {
    if (profiles === null) return;
    const intent = takeSettingsIntent();
    if (!intent) return;
    if (intent.kind === "newProfile") {
      setOpenCard("new");
      setForm(formFromSeed(intent.seed));
      setError(null);
      return;
    }
    const target = profiles.find((p) => p.ID === intent.id);
    if (!target) return;
    setOpenCard(target.ID);
    setForm(formFromProfile(target));
    setError(null);
  }, [profiles, intentTick]);

  function openNew() {
    setOpenCard("new");
    setForm(EMPTY_FORM);
    setError(null);
  }

  function startEdit(p: AgentProfile) {
    setOpenCard(p.ID);
    setForm(formFromProfile(p));
    setError(null);
  }

  function closeCard() {
    setOpenCard(null);
    setError(null);
  }

  async function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (openCard === null || !form.name.trim() || instructionsBytes(form.instructions) > INSTRUCTIONS_MAX_BYTES) return;
    setPending(true);
    setError(null);
    const params: Parameters<typeof createProfile.mutateAsync>[0] & { agentQuestions?: boolean } = {
      name: form.name.trim(),
      provider: form.provider,
      permissionMode: form.permissionMode,
      autoAccept: supportsAutoAccept(providers, form.provider) && form.autoAccept,
      agentQuestions: supportsAgentQuestions(form.provider, providers) && form.agentQuestions,
      codeMode: form.codeMode,
      thinkingLevel: form.thinkingLevel,
      model: form.model,
      notes: form.notes,
      ...contractParams(form),
    };
    // The mutation upserts the RPC's own returned profile into the shared
    // cache, so every surface (composer picker, palette, task header) sees
    // it immediately; the profile.* event arriving too is idempotent.
    try {
      if (openCard === "new") await createProfile.mutateAsync(params);
      else {
        const updateParams: Parameters<typeof updateProfile.mutateAsync>[0] & { agentQuestions?: boolean } = { id: openCard, ...params };
        await updateProfile.mutateAsync(updateParams);
      }
      closeCard();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setPending(false);
    }
  }

  const [deletingProfile, setDeletingProfile] = useState<AgentProfile | null>(null);
  const deleteAction = useConfirmAction(deletingProfile !== null);
  const shownDeleting = useLastDefined(deletingProfile);

  async function handleDelete(profile: AgentProfile) {
    const done = await deleteAction.run(() => deleteProfile.mutateAsync(profile.ID));
    if (!done) return;
    if (openCard === profile.ID) closeCard();
    // A deleted default agent can't stay ★ -- a stale id would silently
    // stop seeding new tasks (run-config-toolbar.tsx's lookup just fails
    // to find it), which reads as "the default stopped working" rather
    // than the honest "there is no default agent anymore".
    if (defaultAgentId === String(profile.ID)) setDefaultAgentId(null);
    setDeletingProfile(null);
  }

  const newAgentButton = (
    <Button type="button" size="sm" data-testid="profile-new-button" onClick={openNew}>
      <Icons.add aria-hidden className="size-3.5" /> New profile
    </Button>
  );

  return (
    <div className="flex flex-col gap-6" data-testid="settings-section-profiles">
      <section className="flex flex-col gap-2">
        <SettingsSectionTitle title="Profiles" actions={newAgentButton} />

        <RolePackBanner />

        {profiles === null ? (
          <LoadingRows />
        ) : (
          <>
            {profiles.length === 0 && openCard !== "new" && (
              <SettingsEmptyCard
                testId="profiles-empty-state"
                title="No profiles yet"
                description="Create one with New profile to reuse a provider/mode/thinking bundle from the composer's Profiles picker"
              />
            )}
            {(profiles.length > 0 || openCard === "new") && (
              <SettingsList>
                {openCard === "new" && (
                  <SettingsListRow data-testid="profile-new-form">
                    <ProfileForm
                      idPrefix="profile-form"
                      form={form}
                      setForm={setForm}
                      providers={providers}
                      onSubmit={handleSubmit}
                      onCancel={closeCard}
                      pending={pending}
                      error={error}
                      submitLabel={pending ? "Saving…" : "Add profile"}
                      providersLoading={!providersSettled}
                      otherProfiles={profiles}
                    />
                  </SettingsListRow>
                )}
                {profiles.map((p) => {
                  const isDefault = defaultAgentId === String(p.ID);
                  const editing = openCard === p.ID;
                  // A plugin-owned agent is read-only for every caller: manage it in Settings -> Plugins.
                  const owned = p.readOnly === true || !!p.owner;
                  return (
                    <SettingsListRow key={p.ID} data-testid={`profile-row-${p.ID}`} className="flex flex-col gap-2 hover:bg-hover">
                      <div className="flex items-center justify-between gap-2">
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-xs"
                          className="shrink-0 text-foreground-subtlest data-[default=true]:text-warning"
                          data-default={isDefault}
                          data-testid={`profile-default-${p.ID}`}
                          aria-pressed={isDefault}
                          aria-label={isDefault ? `${p.Name} is the default profile` : `Set ${p.Name} as the default profile`}
                          title={isDefault ? "Default profile for new tasks — click to clear" : "Set as default profile for new tasks"}
                          onClick={() => setDefaultAgentId(isDefault ? null : String(p.ID))}
                        >
                          <Icons.defaultAgent aria-hidden fill={isDefault ? "currentColor" : "none"} />
                        </Button>
                        <ProfileGlyph name={p.Name} id={String(p.ID)} testId={`profile-glyph-${p.ID}`} className="shrink-0 text-foreground-muted" />
                        <div className="flex min-w-0 flex-1 flex-col">
                          <span className="flex items-center gap-2">
                            <span className="truncate text-ui-base font-medium text-foreground">{p.Name}</span>
                            <OwnerBadge owner={p.owner} testId={`profile-owner-${p.ID}`} />
                          </span>
                          <span className="truncate text-ui-sm text-muted-foreground">{describeProfile(p, providers)}</span>
                          {p.Notes && <span className="truncate text-ui-sm text-foreground-subtlest">{p.Notes}</span>}
                        </div>
                        {!owned && (
                          <ProfileActionsMenu
                            profile={p}
                            editing={editing}
                            onToggleEdit={() => (editing ? closeCard() : startEdit(p))}
                            onDelete={() => {
                              setDeletingProfile(p);
                              deleteAction.reset();
                            }}
                          />
                        )}
                      </div>
                      {editing && !owned && (
                        <ProfileForm
                          idPrefix={`profile-edit-form-${p.ID}`}
                          form={form}
                          setForm={setForm}
                          providers={providers}
                          onSubmit={handleSubmit}
                          onCancel={closeCard}
                          pending={pending}
                          error={error}
                          submitLabel={pending ? "Saving…" : "Save"}
                          providersLoading={!providersSettled}
                          otherProfiles={profiles.filter((o) => o.ID !== p.ID)}
                          profileId={String(p.ID)}
                        />
                      )}
                    </SettingsListRow>
                  );
                })}
              </SettingsList>
            )}
          </>
        )}
      </section>
      <ConfirmDialog
        open={deletingProfile !== null}
        onOpenChange={(open) => {
          if (open) return;
          setDeletingProfile(null);
          deleteAction.reset();
        }}
        title="Delete profile?"
        description={
          <>
            <span className="font-medium text-foreground">{shownDeleting?.Name}</span> is removed for good. Tasks that already
            ran with it keep their history.
          </>
        }
        confirmLabel="Delete"
        pendingLabel="Deleting…"
        pending={deleteAction.pending}
        error={deleteAction.error}
        testId="profile-delete-dialog"
        confirmTestId={shownDeleting ? `profile-delete-confirm-${shownDeleting.ID}` : undefined}
        onConfirm={() => deletingProfile && void handleDelete(deletingProfile)}
      />
    </div>
  );
}

/**
 * The Name/Provider/Mode/Thinking/Notes fields, reused by both the
 * "New agent" card and each row's inline edit (run-config IA's "Edit
 * opens inline in the row" AC, and the follow-up polish pass's "reuse
 * one form component for both create and edit") -- `idPrefix` keeps
 * their data-testids distinct, though only one instance is ever mounted
 * at a time (ProfilesSection's `openCard`).
 *
 * Provider/Mode/Thinking sit in one 3-column equal grid row (the
 * polish pass's layout fix -- they used to be a 2-column row with
 * Thinking as an inconsistent full-width row below). Thinking is
 * Claude-only, so a non-Claude provider renders an empty grid cell
 * rather than a dead disabled control, keeping the three columns the
 * same width whichever provider is picked.
 */
function ProfileForm({
  idPrefix,
  form,
  setForm,
  providers,
  onSubmit,
  onCancel,
  pending,
  error,
  submitLabel,
  providersLoading,
  otherProfiles,
  profileId,
}: {
  idPrefix: string;
  form: ProfileFormState;
  setForm: (updater: (f: ProfileFormState) => ProfileFormState) => void;
  providers: ProviderInfo[];
  onSubmit: (e: FormEvent<HTMLFormElement>) => void;
  onCancel: () => void;
  pending: boolean;
  error: string | null;
  submitLabel: string;
  /** provider.list has not settled: the picker says "Loading…" like the composer's, instead of fallback ids. */
  providersLoading: boolean;
  /** The saved profiles a fallback or child may point at (never the one being edited). */
  otherProfiles: AgentProfile[];
  /** The profile being edited; absent for a new one. Keys the preview glyph's shape, as in the picker and palette. */
  profileId?: string;
}) {
  const browserProviders = useMemo(() => buildBrowserProviders(providers, {}, { loading: providersLoading }), [providers, providersLoading]);
  const levels = reasoningLevels(form.provider, form.model, providers);
  return (
    <form className="flex flex-col gap-2" onSubmit={onSubmit}>
      <Input
        aria-label="Profile name"
        data-testid={`${idPrefix}-name`}
        placeholder="Name (e.g. Quick Fixes)"
        value={form.name}
        onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))}
      />
      {/* Issue 1130: what picking this profile in the composer will show -- the same glyph and the same provider · model ·
          mode · thinking summary as the picker's profile row (describeProfile), live as the fields change. */}
      <div data-testid={`${idPrefix}-preview`} className="flex min-w-0 items-center gap-2 text-ui-sm text-foreground-muted">
        <ProfileGlyph name={form.name} id={profileId} testId={`${idPrefix}-preview-glyph`} className="shrink-0" />
        <span className="min-w-0 truncate">
          <span className="text-foreground">{form.name.trim() || "New profile"}</span>
          {" · "}
          {describeProfile(
            {
              Provider: form.provider,
              Model: form.model,
              PermissionMode: form.permissionMode,
              AutoAccept: form.autoAccept,
              ThinkingLevel: form.thinkingLevel,
            },
            providers,
          )}
        </span>
      </div>
      <div className="grid grid-cols-2 gap-2 md:grid-cols-4">
        <div className="col-span-2 flex min-w-0 items-center gap-1.5">
          {/* The composer's own provider+model picker (field variant). Provider health here is advisory (the dot): a profile may be
              set up for a provider whose login is still to come, so an unhealthy provider is not made unselectable. */}
          <ProviderModelPicker
            variant="field"
            testId={`${idPrefix}-provider`}
            providers={browserProviders}
            selectedProvider={form.provider}
            selectedModel={form.model}
            boundProvider={null}
            disabled={false}
            gatesBlock={false}
            onClearCooldown={requestClearCooldown}
            // Modes and models are provider-scoped: a new provider starts from its own defaults.
            onSelect={(provider, model) =>
              setForm((f) => {
                const levels = reasoningLevels(provider, model, providers);
                // A pinned level the new provider/model does not list would be refused by the daemon.
                const thinkingLevel = levels?.some((l) => l.id === f.thinkingLevel) ? f.thinkingLevel : "";
                return provider === f.provider
                  ? { ...f, model, thinkingLevel }
                  : { ...f, provider, permissionMode: "", autoAccept: false, agentQuestions: false, model, thinkingLevel };
              })
            }
          />
          <ProviderHealthDot provider={form.provider} testId={`${idPrefix}-provider-health`} />
        </div>
        <ModeSelect
          variant="field"
          testId={`${idPrefix}-permission-mode`}
          modes={providerModes(providers, form.provider)}
          extraItems={[PROVIDER_DEFAULT_MODE as ModeInfo]}
          value={form.permissionMode}
          dangerous={isDangerousMode(providers, form.provider, form.permissionMode, form.autoAccept)}
          onChange={(value) => setForm((f) => ({ ...f, permissionMode: value }))}
        />
        {levels !== null ? (
          <ThinkingSelect
            variant="field"
            testId={`${idPrefix}-thinking-level`}
            label={supportsThinking(form.provider, providers) ? "Thinking level" : "Reasoning level"}
            levels={levels.length > 0 ? [COMPOSER_DEFAULT_LEVEL, ...levels] : []}
            value={levels.some((l) => l.id === form.thinkingLevel) ? form.thinkingLevel : ""}
            disabled={levels.length === 0}
            placeholder={levels.length === 0 ? "Default reasoning" : undefined}
            onChange={(value) => setForm((f) => ({ ...f, thinkingLevel: value }))}
          />
        ) : null}
      </div>
      {supportsAutoAccept(providers, form.provider) && (
        <AutoAcceptToggle
          variant="field"
          testId={`${idPrefix}-auto-accept`}
          checked={form.autoAccept}
          onChange={(checked) => setForm((f) => ({ ...f, autoAccept: checked }))}
        />
      )}
      {supportsAgentQuestions(form.provider, providers) && (
        <label
          className="flex items-center gap-2 text-ui-sm text-foreground-muted"
          title="Allow this agent to ask clarifying questions during a run (Codex experimental API / ACP elicitation)."
        >
          <Checkbox
            data-testid={`${idPrefix}-agent-questions`}
            checked={form.agentQuestions}
            onCheckedChange={(on) => setForm((f) => ({ ...f, agentQuestions: on === true }))}
          />
          Allow agent questions
        </label>
      )}
      <label
        className="flex items-center gap-2 text-ui-sm text-foreground-muted"
        title="Attach smind-code (sandboxed JS programmatic tool calling via code_run) across Claude, Codex, OpenCode, and ACP while keeping Anthropic's experimental CLI REPL disabled."
      >
        <Checkbox
          data-testid={`${idPrefix}-code-mode`}
          checked={form.codeMode}
          onCheckedChange={(on) => setForm((f) => ({ ...f, codeMode: on === true }))}
        />
        Code Mode (PTC)
      </label>
      <textarea
        aria-label="Notes"
        data-testid={`${idPrefix}-notes`}
        className="h-16 w-full resize-none rounded-lg border border-input-border bg-input px-2.5 py-1 text-ui-base outline-none hover:border-input-border-hover focus-visible:border-input-border-focused focus-visible:bg-input-focused"
        placeholder="Notes (optional) — when to use this profile."
        value={form.notes}
        onChange={(e) => setForm((f) => ({ ...f, notes: e.target.value }))}
      />
      <ProfileContractFields idPrefix={idPrefix} form={form} setForm={setForm} otherProfiles={otherProfiles} />
      {error && (
        <FormError message={error} testId={`${idPrefix}-error`} />
      )}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" size="sm" data-testid={`${idPrefix}-cancel`} onClick={onCancel}>
          Cancel
        </Button>
        <Button type="submit" size="sm" disabled={pending || !form.name.trim() || instructionsBytes(form.instructions) > INSTRUCTIONS_MAX_BYTES} data-testid={`${idPrefix}-submit`}>
          {submitLabel}
        </Button>
      </div>
    </form>
  );
}

/**
 * The inline card's provider health dot (run-config IA AC: "Provider
 * (with a health indicator for its backing account, reusing whatever the
 * accounts dialog already computes for account health)") -- same
 * provider.test RPC and the same ok/failed/untested -> StatusDot mapping
 * as accounts-dialog.tsx's own StatusDot, run independently here rather
 * than sharing that dialog's transient testResults state (this section
 * already fetches its own copies of profile.list/provider.list for the
 * same reason -- see ProfilesSection's doc comment). Shown for both the
 * "new agent" card and an existing row's edit -- the check is about the
 * *provider's* backing account, not whether this particular profile row
 * has been saved yet.
 */
function ProviderHealthDot({ provider, testId }: { provider: string; testId: string }) {
  const { health, ensure, rpcFailed } = useProviderHealth();
  // Fills this provider's answer if nothing has (cached answers are kept; see runProviderTest).
  useEffect(() => {
    ensure();
  }, [ensure]);

  const result = health[provider];
  const state = rpcFailed.has(provider) ? "failed" : result === undefined ? "unknown" : result.ok ? "ok" : "failed";
  const status = state === "ok" ? "success" : state === "failed" ? "danger" : "neutral";
  const label = state === "ok" ? "Connection ok" : state === "failed" ? "Connection failed" : "Not tested yet";
  return (
    <SharedStatusDot
      status={status}
      className="size-2 shrink-0"
      title={label}
      aria-label={label}
      data-testid={testId}
      data-status={state}
    />
  );
}

/**
 * The row's "..." menu. Its first item reads "Edit" or "Close" as the row was when the menu opened: choosing it flips
 * `editing` while the menu is still fading out, and the label must not change under the pointer mid-animation.
 */
function ProfileActionsMenu({
  profile,
  editing,
  onToggleEdit,
  onDelete,
}: {
  profile: AgentProfile;
  editing: boolean;
  onToggleEdit: () => void;
  onDelete: () => void;
}) {
  const [editingWhenOpened, setEditingWhenOpened] = useState(editing);
  return (
    <DropdownMenu onOpenChange={(open) => open && setEditingWhenOpened(editing)}>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="icon-xs"
          aria-label={`${profile.Name} actions`}
          data-testid={`profile-menu-${profile.ID}`}
          className="shrink-0"
        >
          <Icons.more aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem data-testid={`profile-edit-${profile.ID}`} onSelect={onToggleEdit}>
          {editingWhenOpened ? "Close" : "Edit"}
        </DropdownMenuItem>
        <DropdownMenuItem data-testid={`profile-delete-${profile.ID}`} onSelect={onDelete}>
          Delete
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

registerSettingsSection({
  id: "agents",
  label: "Profiles",
  groupLabel: "Agents",
  description: "Named bundles of provider, mode and thinking level for new tasks.",
  order: 175,
  icon: <Icons.agent aria-hidden className="size-3.5" />,
  render: (ctx) => <ProfilesSection {...ctx} />,
});
