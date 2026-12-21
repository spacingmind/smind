import { useCallback, useEffect, useId, useMemo, useRef, useState, type JSX, type KeyboardEvent } from "react";

import { Icons } from "@/lib/icons";
import { providerLabel } from "@/lib/provider-catalog";
import { formatProviderReason } from "@/lib/provider-reason";

import {
  CreateProfileRow,
  EmptyState,
  ModelRowItem,
  NoAgentRow,
  PickerHeader,
  ProfileRow,
  ProfilesHeading,
  ProviderNotice,
  ProviderRow,
  SectionHeading,
  ShownFirstHeading,
  UnavailableEmpty,
  UnavailableNotice,
  type ModelRowAction,
  type PickerProfileRow,
  type RowShellProps,
} from "@/components/pickers/provider-model-picker-rows";
import { pillTriggerClass } from "@/components/composer/pill-class";
import { PROFILES_TAB_ID, ProviderRail, type ProviderRailHandle } from "@/components/pickers/provider-rail";
import { cn } from "@/lib/utils";
import { COMPOSER_TOOLBAR_CONTROL_FOCUS_CLASS } from "@/lib/composer-shell";
import { ProfileGlyph, ProviderIcon } from "@/components/provider-icon";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Sheet, SheetContent, SheetDescription, SheetTitle } from "@/components/ui/sheet";
import { useIsMobile } from "@/hooks/use-mobile";
import {
  filterAndRankModelRows,
  getProviderModelRows,
  groupProfilesByProviderModel,
  resolveDesktopFixedHeight,
  resolveInitialModelBrowserView,
  resolveModelBrowserAllView,
  resolveTriggerLabel,
  resolveTriggerTitle,
  unlistedModelRow,
  type BrowserProvider,
  type ModelBrowserView,
  type ModelRow,
} from "@/lib/model-browser";
import { gateReasonText, isHardGate, liveGate } from "@/lib/provider-gate";
import type { ProfileSeed } from "@/lib/settings-intent";
import type { ProviderGate } from "@/lib/types";
import { StatusDot } from "@/components/ui/status-dot";
import { shortlistFor, splitByShortlist, withModelShownFirst, withShortlistReset } from "@/lib/model-shortlist";
import { useModelShortlistStore } from "@/stores/model-shortlist-store";

// Combined provider + model picker ((removed 2026-12-09, see git history)),
// a port of Paseo's combined-model-selector / model-browser: opens on the
// current provider's view, root = Profiles band + Providers drill-down, search
// at both levels. Popover on desktop, bottom Sheet below md. On the desktop
// popover with more than one provider a rail of provider icons replaces the root
// list and the Back button (chat-surface-ui decision 6): the rail picks the
// provider whose models fill the right column, and typing searches every provider.

export type { PickerProfileRow };

export interface ProviderModelPickerProps {
  providers: BrowserProvider[];
  selectedProvider: string;
  selectedModel: string;
  /** The model the latest run reported: names the chip when selectedModel is "" and no default is configured or catalogued. */
  observedModel?: string;
  /** Chat bound => only that provider is offered (ADR-0016 P3). */
  boundProvider: string | null;
  /** The line shown while bound (default: "Bound to <provider> — start a new chat to switch providers"); `null` hides it, for an owner that is not a chat (Settings -> Providers). */
  boundNotice?: string | null;
  disabled: boolean;
  /**
   * "pill" is the composer toolbar's compact trigger; "field" is a full-width form control (Settings -> Agents'
   * profile form) that opens downwards. Same popover, same rows, same health-disabled providers.
   */
  variant?: "pill" | "field";
  /** Pill only: keep the model label visible below sm instead of the icon-only trigger. */
  showLabel?: boolean;
  /** The trigger's data-testid (the composer keeps "composer-model-picker"). */
  testId?: string;
  composer?: {
    trigger: React.RefObject<HTMLButtonElement | null>;
    effort: { id: string; label: string; help: string }[];
    value: string;
    select: (id: string) => void;
    reset?: () => void;
  };
  /**
   * Profiles ("agents") band, the create/edit-profile affordances and "No agent": present only when the owner
   * can apply profiles (`onApplyProfile` set) -- a profile *form* picks a provider/model and nothing else.
   */
  profileRows?: PickerProfileRow[];
  /** Applied profile id, sticky even after hand edits. */
  baseAgentId?: string | null;
  /** Fields hand-edited away from the applied profile. */
  custom?: boolean;
  /** Live run config; seeds "create profile" from the selected model row. */
  currentConfig?: { permissionMode: string; autoAccept: boolean; thinkingLevel: string };
  onSelect: (provider: string, modelId: string) => void;
  onApplyProfile?: (profileId: string) => void;
  onClearAgent?: () => void;
  /** Opens Settings -> Agents. */
  onManageAgents?: () => void;
  onCreateProfile?: (seed: ProfileSeed) => void;
  onEditProfile?: (profileId: string) => void;
  onOpenProviderSettings?: (providerId: string) => void;
  /**
   * Clears a provider's cooldown (provider.clearCooldown, human only). Without it a `clear_cooldown` gate shows its
   * reason but no control (a session without the right, a test).
   */
  onClearCooldown?: (providerId: string) => void;
  /**
   * Whether a hard gate blocks selection (default true: the composer). Settings forms that configure a provider or
   * profile (Agents, Providers' default model) pass false: setting up a signed-out provider is legitimate there, so a
   * gate only warns.
   */
  gatesBlock?: boolean;
  /** Fired each time the picker opens (the owner lazily fetches provider health). */
  onOpen?: () => void;
  /**
   * The daemon this client's "shown first" model shortlist is kept for (issue 1130, lib/model-shortlist.ts). Set, a
   * provider's model list puts the marked models under "Shown first" and the rest under "All models", each row gets a
   * Show-first control, and a selected or profile-pinned model the catalog does not list gets a row of its own.
   * Absent or null (a Settings form, a test, the connection not known yet) keeps the catalog's list unchanged.
   */
  shortlistScope?: string | null;
}

/** One selectable row of the current view, in display order. */
type PickerRow =
  | { kind: "noAgent"; key: string }
  | { kind: "profile"; key: string; profile: PickerProfileRow }
  | { kind: "createProfile"; key: string }
  | { kind: "provider"; key: string; provider: BrowserProvider }
  | { kind: "model"; key: string; row: ModelRow; qualified: boolean };

type PickerEntry =
  | { kind: "heading"; key: string; label: string }
  | { kind: "profilesHeading"; key: string }
  | { kind: "shownFirstHeading"; key: string; providerId: string; providerLabel: string }
  | PickerRow;

/** "Not in the catalog" rows: the selected model, then each model a profile of this provider pins, once each. */
function unlistedRows(
  provider: BrowserProvider,
  listed: readonly ModelRow[],
  selectedProvider: string,
  selectedModel: string,
  profiles: readonly PickerProfileRow[],
): ModelRow[] {
  const known = new Set(listed.map((r) => r.modelId));
  const out: ModelRow[] = [];
  const add = (modelId: string, description: string) => {
    if (modelId === "" || known.has(modelId)) return;
    known.add(modelId);
    out.push(unlistedModelRow(provider, modelId, description));
  };
  if (selectedProvider === provider.id) add(selectedModel, "Selected · not in the model list");
  for (const profile of profiles) {
    if (profile.provider === provider.id) add(profile.model, `Pinned by ${profile.name} · not in the model list`);
  }
  return out;
}

type BodyState =
  | {
      kind: "entries";
      /** Tinted Profiles band, above the list. */
      band: PickerEntry[];
      entries: PickerEntry[];
      notice?: { kind: "loading" } | { kind: "error"; message: string };
    }
  | { kind: "empty"; query: string }
  | { kind: "unavailable"; providerId: string; label: string };

function isDisabledRow(row: PickerRow, gatesBlock: boolean = true): boolean {
  if (row.kind === "provider") {
    if (!row.provider.unavailableReason) return false;
    if (row.provider.gate?.reason === "plugin_unavailable") return false;
    return gatesBlock;
  }
  if (row.kind === "model") {
    if (!row.row.unavailableReason) return false;
    if (row.row.gate?.reason === "plugin_unavailable") return false;
    return gatesBlock;
  }
  if (row.kind === "profile") {
    if (!row.profile.unavailableReason) return false;
    return gatesBlock;
  }
  return false;
}

/** The row's live gate: a provider row's own, a model row's own or inherited, a profile row's from its provider/model. */
function gateOfRow(
  row: PickerRow,
  providers: BrowserProvider[],
  live: (g: ProviderGate | undefined) => ProviderGate | undefined,
): ProviderGate | undefined {
  switch (row.kind) {
    case "provider":
      return live(row.provider.gate);
    case "model":
      return live(row.row.gate);
    case "profile": {
      const provider = providers.find((p) => p.id === row.profile.provider);
      const modelGate =
        provider?.modelSelection.kind === "models"
          ? provider.modelSelection.rows.find((r) => r.modelId === row.profile.model)?.gate
          : undefined;
      return live(modelGate ?? provider?.gate);
    }
    default:
      return undefined;
  }
}

/** The provider id a gate-bearing row talks about. */
function providerOfRow(row: PickerRow): string | undefined {
  if (row.kind === "provider") return row.provider.id;
  if (row.kind === "model") return row.row.provider;
  if (row.kind === "profile") return row.profile.provider;
  return undefined;
}

function bandEntries(profiles: PickerProfileRow[], baseAgentId: string | null): PickerEntry[] {
  const entries: PickerEntry[] = [{ kind: "profilesHeading", key: "h-profiles" }];
  if (baseAgentId !== null) {
    entries.push({ kind: "noAgent", key: "no-agent" });
  }
  for (const profile of profiles) {
    entries.push({ kind: "profile", key: `profile-${profile.id}`, profile });
  }
  if (profiles.length === 0) {
    entries.push({ kind: "createProfile", key: "create-profile" });
  }
  return entries;
}

function modelEntries(rows: ModelRow[], qualified: boolean): PickerEntry[] {
  return rows.map((row) => ({ kind: "model", key: `model-${row.key}`, row, qualified }));
}

/** The rail needs a provider selected: the first one that can start a run, else the first. */
function railFallbackView(providers: BrowserProvider[]): ModelBrowserView {
  const pick = providers.find((p) => !p.unavailableReason) ?? providers[0]!;
  return { kind: "provider", providerId: pick.id, providerLabel: pick.label };
}

/** A stable empty list (a fresh `[]` default per render would re-run every memo keyed on it). */
const NO_PROFILE_ROWS: PickerProfileRow[] = [];

function hasFinePointer(): boolean {
  return window.matchMedia?.("(pointer: fine)").matches ?? false;
}

export function ProviderModelPicker(props: ProviderModelPickerProps): JSX.Element {
  const {
    providers,
    selectedProvider,
    selectedModel,
    observedModel,
    boundProvider,
    boundNotice,
    disabled,
    variant = "pill",
    showLabel = false,
    testId = "composer-model-picker",
    profileRows = NO_PROFILE_ROWS,
    baseAgentId = null,
    custom = false,
    currentConfig,
    onSelect,
    onApplyProfile,
    onClearAgent,
    onManageAgents,
    onCreateProfile,
    onEditProfile,
    onOpenProviderSettings,
    onClearCooldown,
    gatesBlock = true,
    onOpen,
    shortlistScope = null,
  } = props;
  const isMobile = useIsMobile();
  const listId = useId();
  const compact = isMobile ? props.composer : undefined;
  const [effortPage, setEffortPage] = useState(false);
  const effortButton = useRef<HTMLButtonElement>(null);
  const sheet = useRef<HTMLDialogElement>(null);
  const sheetTitle = useRef<HTMLHeadingElement>(null);
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);
  const [view, setView] = useState<ModelBrowserView>({ kind: "all" });
  const [inputFocused, setInputFocused] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const railRef = useRef<ProviderRailHandle>(null);
  const shortlists = useModelShortlistStore((s) => s.value);
  const shortlistOn = shortlistScope !== null && shortlistScope !== "";

  const visibleProviders = useMemo(
    () => (boundProvider ? providers.filter((p) => p.id === boundProvider) : providers),
    [providers, boundProvider],
  );
  const triggerArgs = { providers, selectedProvider, selectedModel, observedModel };
  const stalePlugin = selectedProvider.includes("/") && !providers.some((provider) => provider.id === selectedProvider);
  const label = stalePlugin ? `${selectedProvider} (plugin not installed)` : resolveTriggerLabel(triggerArgs);
  // One clock per render so every row agrees on whether a time gate has ended.
  const now = Date.now();
  const gated = (g: ProviderGate | undefined): ProviderGate | undefined => {
    const live = liveGate(g, now);
    return live && !gatesBlock && live.reason !== "plugin_unavailable" ? { ...live, advisory: true } : live;
  };
  const selectedProviderEntry = providers.find((x) => x.id === selectedProvider);
  const selectedRow =
    selectedProviderEntry?.modelSelection.kind === "models"
      ? selectedProviderEntry.modelSelection.rows.find((r) => r.modelId === selectedModel)
      : undefined;
  const selectedGate = gated(selectedRow?.gate ?? selectedProviderEntry?.gate);
  const baseTitle = stalePlugin ? label : resolveTriggerTitle(triggerArgs);
  const title = selectedGate ? `${baseTitle} — ${gateReasonText(selectedGate, now)}` : baseTitle;
  // The rail (desktop popover, several providers) stands in for the root list: no Back, the view is always a provider's.
  const railMode = !isMobile && visibleProviders.length > 1;
  const canGoBack = view.kind === "provider" && (!!compact || visibleProviders.length > 1) && !railMode;
  const hasProfiles = onApplyProfile !== undefined;
  const normalizedQuery = query.trim().toLowerCase();
  // On the sheet the keyboard covers the list, so focusing an empty search shows every model (Paseo searchAllOnFocus).
  // A fine pointer (a narrow desktop window) has no on-screen keyboard and autofocuses the input, so it keeps the browse layout.
  const searchFocused = isMobile && inputFocused && !hasFinePointer();
  const profilesByModel = useMemo(
    () => groupProfilesByProviderModel(profileRows.map((p) => ({ ...p, modelId: p.model }))),
    [profileRows],
  );

  const changeOpen = useCallback(
    (next: boolean) => {
      setOpen(next);
      setEffortPage(false);
      setInputFocused(false);
      if (!next) {
        return;
      }
      setQuery("");
      setActiveIndex(0);
      const initial = resolveInitialModelBrowserView({ providers: visibleProviders, selectedProvider });
      setView(compact ? { kind: "all" } : railMode && initial.kind === "all" ? railFallbackView(visibleProviders) : initial);
      onOpen?.();
    },
    [visibleProviders, selectedProvider, onOpen, railMode, compact],
  );

  const body = useMemo<BodyState>(() => {
    // With the rail, typing searches every provider (the results are qualified rows), the rail keeps its selection.
    if (view.kind === "provider" && !(railMode && normalizedQuery)) {
      const provider = visibleProviders.find((p) => p.id === view.providerId);
      const selection = provider?.modelSelection;
      if (selection?.kind === "loading" || selection?.kind === "error") {
        return {
          kind: "entries",
          band: [],
          entries: [],
          notice: selection.kind === "loading" ? { kind: "loading" } : { kind: "error", message: selection.message },
        };
      }
      // With the rail an unavailable provider is selectable (its reason shows above the search) but, unless it is the current
      // one (whose model can still be re-picked), offers no model: it cannot be switched to.
      if (railMode && provider?.unavailableReason && provider.id !== selectedProvider) {
        return { kind: "unavailable", providerId: provider.id, label: provider.label };
      }
      const catalog = provider ? getProviderModelRows(provider) : [];
      // With the shortlist on (issue 1130), a selected or profile-pinned model the catalog does not list keeps a row.
      const rows = provider && shortlistOn ? [...catalog, ...unlistedRows(provider, catalog, selectedProvider, selectedModel, profileRows)] : catalog;
      if (normalizedQuery) {
        const matches = filterAndRankModelRows(rows, normalizedQuery);
        return matches.length === 0
          ? { kind: "empty", query: query.trim() }
          : { kind: "entries", band: [], entries: modelEntries(matches, false) };
      }
      const profiles = profileRows.filter((p) => p.provider === view.providerId);
      const { first, rest } = splitByShortlist(rows, shortlistOn ? shortlistFor(shortlists, shortlistScope!, view.providerId) : []);
      return {
        kind: "entries",
        band: hasProfiles ? bandEntries(profiles, baseAgentId) : [],
        // Nothing marked: the catalog's own order under "Models", exactly as before.
        entries:
          first.length > 0
            ? [
                { kind: "shownFirstHeading", key: "h-shown-first", providerId: view.providerId, providerLabel: view.providerLabel },
                ...modelEntries(first, false),
                { kind: "heading", key: "h-all-models", label: "All models" },
                ...modelEntries(rest, false),
              ]
            : [{ kind: "heading", key: "h-models", label: "Models" }, ...modelEntries(rows, false)],
      };
    }

    const all = resolveModelBrowserAllView({
      providers: visibleProviders,
      normalizedQuery,
      isSearchFocused: searchFocused,
    });
    if (all.kind === "noSearchMatches") {
      // A loading provider may still contribute rows, so an empty result is not final yet.
      return visibleProviders.some((p) => p.modelSelection.kind === "loading")
        ? { kind: "entries", band: [], entries: [], notice: { kind: "loading" } }
        : { kind: "empty", query: query.trim() };
    }
    if (all.kind === "searchResults") {
      // Grouped under provider headers, the selected provider first; each group keeps the search ranking.
      const order = [...new Set(all.rows.map((r) => r.provider))].sort((a, b) => Number(b === selectedProvider) - Number(a === selectedProvider));
      const grouped: PickerEntry[] = [];
      for (const id of order) {
        const rows = all.rows.filter((r) => r.provider === id);
        grouped.push({ kind: "heading", key: `h-model-${id}`, label: visibleProviders.find((p) => p.id === id)?.label ?? id });
        grouped.push(...modelEntries(rows, false));
      }
      return { kind: "entries", band: [], entries: grouped };
    }
    // The rail's Profiles tab: every profile (the old root's band), no provider list (the rail is the provider list).
    if (railMode) {
      return { kind: "entries", band: hasProfiles ? bandEntries(profileRows, baseAgentId) : [], entries: [] };
    }
    const entries: PickerEntry[] = [];
    if (visibleProviders.length > 0) {
      entries.push({ kind: "heading", key: "h-providers", label: "Providers" });
    }
    for (const provider of visibleProviders) {
      entries.push({ kind: "provider", key: `provider-${provider.id}`, provider });
    }
    return { kind: "entries", band: hasProfiles ? bandEntries(profileRows, baseAgentId) : [], entries };
  }, [view, visibleProviders, normalizedQuery, query, searchFocused, profileRows, baseAgentId, hasProfiles, railMode, selectedProvider, selectedModel, shortlistOn, shortlistScope, shortlists]);

  // Popover height follows the browse layout of the view, not the search results, so typing doesn't resize it.
  const extraRows = useMemo(() => {
    const profiles = view.kind === "provider" ? profileRows.filter((p) => p.provider === view.providerId) : profileRows;
    // A provider list split by the shortlist has one more heading ("Shown first" and "All models" instead of "Models").
    // Counted only when a marked id is actually listed: marks the catalog no longer has split nothing.
    let shortlistHeading = 0;
    if (view.kind === "provider" && shortlistOn) {
      const marked = shortlistFor(shortlists, shortlistScope!, view.providerId);
      const provider = visibleProviders.find((p) => p.id === view.providerId);
      if (provider && marked.length > 0 && splitByShortlist(getProviderModelRows(provider), marked).first.length > 0) shortlistHeading = 1;
    }
    // Heading + No agent + (profiles | Create row) + the Models/Providers heading.
    if (!hasProfiles) return 1 + (boundProvider ? 1 : 0) + shortlistHeading;
    return 1 + (baseAgentId !== null ? 1 : 0) + Math.max(profiles.length, 1) + 1 + (boundProvider ? 1 : 0) + shortlistHeading;
  }, [view, profileRows, baseAgentId, boundProvider, hasProfiles, shortlistOn, shortlistScope, shortlists, visibleProviders]);
  // Capped at DESKTOP_PROVIDER_VIEW_MAX_HEIGHT (decision 7): it opens upward over the transcript, so a pending card stays partly visible.
  const popoverHeight = resolveDesktopFixedHeight(view, visibleProviders, extraRows);

  // Arrow keys walk the rows that can be activated; headings, health-disabled providers and row action buttons are skipped.
  // A hard-gated row stays in the walk: Enter runs its action, so the way out is reachable from the keyboard.
  const actionable = useMemo<PickerRow[]>(
    () =>
      body.kind === "entries"
        ? [...body.band, ...body.entries].filter(
            (e): e is PickerRow =>
              e.kind !== "heading" && e.kind !== "profilesHeading" && e.kind !== "shownFirstHeading" && !isDisabledRow(e, gatesBlock),
          )
        : [],
    [body],
  );
  const safeIndex = actionable.length === 0 ? -1 : Math.min(activeIndex, actionable.length - 1);
  const activeKey = safeIndex >= 0 ? actionable[safeIndex]!.key : null;
  const rowDomId = (key: string) => `${listId}-${key}`;

  // Start the highlight on the current selection (Paseo scrolls to it) rather
  // than the first row, each time the picker opens or changes view.
  useEffect(() => {
    if (!open) {
      return;
    }
    const at = actionable.findIndex(
      (r) => r.kind === "model" && r.row.provider === selectedProvider && r.row.modelId === selectedModel,
    );
    setActiveIndex(at >= 0 ? at : 0);
    // Deliberately keyed on open/view only: typing resets the index itself.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, view]);

  useEffect(() => {
    if (!open || !activeKey) {
      return;
    }
    document.getElementById(`${listId}-${activeKey}`)?.scrollIntoView?.({ block: "nearest" });
  }, [open, activeKey, listId]);

  const runGateAction = (gate: ProviderGate, providerId: string | undefined) => {
    if (!providerId) {
      return;
    }
    switch (gate.action?.kind) {
      case "enable_plugin":
        changeOpen(false);
        window.dispatchEvent(new CustomEvent("smind:enable-provider-plugin", { detail: gate.action }));
        return;
      case "sign_in":
        changeOpen(false);
        onOpenProviderSettings?.(providerId);
        return;
      case "clear_cooldown":
        onClearCooldown?.(providerId);
        return;
      case "pick_provider":
        if (railMode) {
          railRef.current?.focusSelected();
          return;
        }
        setView({ kind: "all" });
        setQuery("");
        setActiveIndex(0);
        return;
      case "pick_model": {
        const p = visibleProviders.find((x) => x.id === providerId);
        if (p) {
          setView({ kind: "provider", providerId, providerLabel: p.label });
          setQuery("");
          setActiveIndex(0);
        }
        return;
      }
      case "switch_profile": {
        const id = gate.action.target?.replace(/^profile:/, "");
        if (id) {
          changeOpen(false);
          onApplyProfile?.(id);
        }
        return;
      }
      default:
        return;
    }
  };

  // The compact sheet's own focus is its title, never the search field: a focused field counts as searching (it hides
  // the summary, raises a touch keyboard and turns Escape into Back). The <dialog> itself may not take focus.
  const focusSheet = () => {
    (sheetTitle.current ?? sheet.current)?.focus();
    const input = inputRef.current;
    if (input && document.activeElement === input) input.blur();
  };

  const finishPick = () => {
    if (!compact) return changeOpen(false);
    setQuery("");
    setInputFocused(false);
    setView({ kind: "all" });
    setEffortPage(false);
    focusSheet();
  };

  const activate = (row: PickerRow) => {
    if (disabled || isDisabledRow(row, gatesBlock)) return;
    // A hard gate never selects: Enter on its row runs the gate's action instead.
    const gate = gateOfRow(row, visibleProviders, gated);
    if (isHardGate(gate)) {
      runGateAction(gate!, providerOfRow(row));
      return;
    }
    switch (row.kind) {
      case "model":
        finishPick();
        onSelect(row.row.provider, row.row.modelId);
        return;
      case "provider":
        setView({ kind: "provider", providerId: row.provider.id, providerLabel: row.provider.label });
        setQuery("");
        setActiveIndex(0);
        return;
      case "profile":
        finishPick();
        onApplyProfile?.(row.profile.id);
        return;
      case "noAgent":
        finishPick();
        onClearAgent?.();
        return;
      case "createProfile":
        changeOpen(false);
        if (view.kind === "provider" && onCreateProfile) {
          const selected = view.providerId === selectedProvider;
          onCreateProfile({ name: "", provider: view.providerId, model: selected ? selectedModel : "", ...(selected ? currentConfig : {}) });
        } else {
          onManageAgents?.();
        }
        return;
    }
  };

  const goBack = () => {
    if (effortPage) {
      setEffortPage(false);
      requestAnimationFrame(() => effortButton.current?.focus());
      return;
    }
    if (compact && query) {
      focusSheet();
      setInputFocused(false);
      setQuery("");
      setActiveIndex(0);
      return;
    }
    if (compact) {
      setInputFocused(false);
      focusSheet();
    }
    setView({ kind: "all" });
    setQuery("");
    setActiveIndex(0);
    // Keep keyboard flow on desktop; on touch this would raise the keyboard over the list.
    if (!compact && (!isMobile || hasFinePointer())) {
      inputRef.current?.focus();
    }
  };

  const manageAgents = () => {
    changeOpen(false);
    onManageAgents?.();
  };

  const modelAction = (row: ModelRow): { action?: ModelRowAction; run: () => void } => {
    // The synthetic default row (id "") names no model, so nothing to build a profile from.
    if (row.modelId === "") {
      return { run: () => {} };
    }
    if (!hasProfiles) {
      return { run: () => {} };
    }
    const existing = profilesByModel.get(`${row.provider}:${row.modelId}`) ?? [];
    if (existing.length === 0) {
      if (!onCreateProfile) {
        return { run: () => {} };
      }
      const isSelected = row.provider === selectedProvider && row.modelId === selectedModel;
      return {
        action: { kind: "create" },
        run: () => {
          changeOpen(false);
          onCreateProfile({
            name: row.modelLabel,
            provider: row.provider,
            model: row.modelId,
            ...(isSelected ? currentConfig : {}),
          });
        },
      };
    }
    // A plugin-owned agent cannot be edited: its row offers the list (Settings -> Agents, where it is labelled) instead.
    if (existing.length === 1 && onEditProfile && !existing[0]!.owner) {
      const only = existing[0]!;
      return {
        action: { kind: "edit", profile: only },
        run: () => {
          changeOpen(false);
          onEditProfile(only.id);
        },
      };
    }
    return { action: { kind: "list", count: existing.length }, run: manageAgents };
  };

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) {
      return;
    }
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (actionable.length === 0) {
        return;
      }
      const step = e.key === "ArrowDown" ? 1 : -1;
      setActiveIndex((Math.max(safeIndex, 0) + step + actionable.length) % actionable.length);
    } else if (e.key === "Enter") {
      e.preventDefault();
      const row = safeIndex >= 0 ? actionable[safeIndex] : undefined;
      if (row) {
        activate(row);
      }
    } else if ((e.key === "ArrowLeft" || e.key === "Backspace") && query === "" && canGoBack) {
      e.preventDefault();
      goBack();
    } else if ((e.key === "ArrowLeft" || e.key === "Backspace") && query === "" && railMode) {
      // The rail is to the left of the search: step into it.
      e.preventDefault();
      railRef.current?.focusSelected();
    }
  };

  const inProviderView = view.kind === "provider";
  const searchingAll = railMode && normalizedQuery !== "";
  // The rail's accessible name and tooltip carry the short reason (a raw Go error stays in the view's own notice).
  const railProviders = useMemo(
    () => visibleProviders.map((p) => ({ id: p.id, label: p.label, unavailableReason: p.unavailableReason ? formatProviderReason(p.unavailableReason) : undefined })),
    [visibleProviders],
  );
  const selectRailProvider = (providerId: string) => {
    if (providerId === PROFILES_TAB_ID) {
      setView({ kind: "all" });
      setQuery("");
      setActiveIndex(0);
      return;
    }
    const p = visibleProviders.find((x) => x.id === providerId);
    if (!p) return;
    setView({ kind: "provider", providerId, providerLabel: p.label });
    setQuery("");
    setActiveIndex(0);
  };
  const viewProvider = view.kind === "provider" ? visibleProviders.find((p) => p.id === view.providerId) : undefined;
  const boundLabel = boundProvider ? providerLabel(boundProvider, providers.filter((p) => p.id === boundProvider)) : null;

  const shellFor = (entry: PickerRow): RowShellProps => {
    const gate = gateOfRow(entry, visibleProviders, gated);
    const providerId = providerOfRow(entry);
    // clear_cooldown is offered only where the owner can clear (human sessions).
    const canRun = gate !== undefined && !(gate.action?.kind === "clear_cooldown" && !onClearCooldown);
    return {
      id: rowDomId(entry.key),
      active: entry.key === activeKey,
      disabled: isDisabledRow(entry, gatesBlock),
      gate,
      now,
      onGateAction: canRun ? () => runGateAction(gate, providerId) : undefined,
      onActivate: () => activate(entry),
      onHover: () => {
        const idx = actionable.findIndex((r) => r.key === entry.key);
        if (idx >= 0) {
          setActiveIndex(idx);
        }
      },
    };
  };

  // The shortlist is written through the shared store (every open picker agrees) and never selects anything.
  const toggleShownFirst = (row: ModelRow) => {
    if (!shortlistOn) return;
    const { value, set } = useModelShortlistStore.getState();
    const shown = shortlistFor(value, shortlistScope!, row.provider).includes(row.modelId);
    set(withModelShownFirst(value, shortlistScope!, row.provider, row.modelId, !shown));
  };
  const resetShortlist = (providerId: string) => {
    if (!shortlistOn) return;
    const { value, set } = useModelShortlistStore.getState();
    set(withShortlistReset(value, shortlistScope!, providerId));
    // Keep the keyboard flow: the Reset button sat in the list, the search input owns focus.
    if (!isMobile || hasFinePointer()) inputRef.current?.focus();
  };

  const renderEntry = (entry: PickerEntry, index: number) => {
    switch (entry.kind) {
      case "heading":
        return <SectionHeading key={entry.key} label={entry.label} />;
      case "shownFirstHeading":
        return <ShownFirstHeading key={entry.key} providerLabel={entry.providerLabel} onReset={() => resetShortlist(entry.providerId)} />;
      case "profilesHeading":
        return <ProfilesHeading key={entry.key} onEdit={manageAgents} />;
      case "noAgent":
        return <NoAgentRow key={entry.key} {...shellFor(entry)} />;
      case "createProfile":
        return <CreateProfileRow key={entry.key} {...shellFor(entry)} />;
      case "profile":
        return (
          <ProfileRow
            key={entry.key}
            {...shellFor(entry)}
            profile={entry.profile}
            checked={String(entry.profile.id) === baseAgentId}
            custom={custom}
          />
        );
      case "provider":
        return <ProviderRow key={entry.key} {...shellFor(entry)} provider={entry.provider} separator={index > 1} />;
      case "model": {
        const { action, run } = modelAction(entry.row);
        return (
          <ModelRowItem
            key={entry.key}
            {...shellFor(entry)}
            row={entry.row}
            qualified={entry.qualified}
            selected={entry.row.provider === selectedProvider && entry.row.modelId === selectedModel}
            action={action}
            onAction={run}
            shownFirst={shortlistOn && shortlistFor(shortlists, shortlistScope!, entry.row.provider).includes(entry.row.modelId)}
            onToggleShownFirst={shortlistOn && entry.row.modelId !== "" ? () => toggleShownFirst(entry.row) : undefined}
          />
        );
      }
    }
  };

  const profile = profileRows.find((p) => p.id === baseAgentId);
  const effortLabel = compact?.effort.find((l) => l.id === compact.value)?.label ?? "Unavailable";
  const summary = compact && view.kind === "all" && !query && !searchFocused;
  const back = canGoBack || (compact && (query || effortPage || searchFocused)) ? goBack : undefined;
  const content = (
    <>
      <PickerHeader
        title={searchingAll ? "All providers" : view.kind === "provider" ? view.providerLabel : compact ? "Agent settings" : "Select model"}
        providerId={view.kind === "provider" && !searchingAll ? view.providerId : undefined}
        onBack={back}
        onProviderSettings={
          view.kind === "provider" && onOpenProviderSettings
            ? () => {
                changeOpen(false);
                onOpenProviderSettings(view.providerId);
              }
            : undefined
        }
        inSheet={isMobile}
      />
      {summary && (
        <div className="mx-3 mb-2 grid gap-1 border-b pb-2 text-ui-sm">
          <div className="flex min-w-0 items-center gap-2">
            {profile && <ProfileGlyph name={profile.name} id={profile.id} />}
            <span className="truncate">{profile?.name ?? "No profile"}</span>
            {custom && <span className="text-foreground-muted">Custom</span>}
            {custom && compact.reset && <Button type="button" variant="quiet" size="sm" className="ml-auto" onClick={compact.reset}>Reset</Button>}
          </div>
          <div className="flex min-w-0 items-center gap-2">
            <ProviderIcon provider={selectedProvider} />
            <span className="truncate" title={title}>{selectedProviderEntry?.label ?? selectedProvider} · {!selectedModel && label === selectedProviderEntry?.label ? "Default model" : label}</span>
          </div>
          <Button ref={effortButton} aria-label={`Effort ${effortLabel}`} type="button" variant="quiet" className="h-10 justify-between px-0"
            disabled={!compact.effort.length || disabled || isHardGate(selectedGate)}
            onClick={() => setEffortPage(true)}>
            <span>Effort</span>
            <span className="ml-auto truncate">{effortLabel}</span>
            {compact.effort.length > 0 && <Icons.chevronRight aria-hidden />}
          </Button>
        </div>
      )}
      {boundLabel && boundNotice !== null && (
        // ADR-0016 P3: a bound chat cannot switch providers, so say why the list is short.
        <p className="px-3 pb-2 text-ui-sm text-foreground-muted">
          {boundNotice ?? `Bound to ${boundLabel} — start a new chat to switch providers`}
        </p>
      )}
      {viewProvider?.unavailableReason && !searchingAll && <UnavailableNotice reason={viewProvider.unavailableReason} />}
      <div className="border-b px-3 pb-2">
        <input
          ref={inputRef}
          autoFocus={!isMobile}
          type="text"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setActiveIndex(0);
          }}
          onFocus={() => {
            setInputFocused(true);
            // Only the sheet's list changes on focus; resetting on desktop would drop the highlight on the current selection.
            if (isMobile) {
              setActiveIndex(0);
            }
          }}
          onBlur={() => setInputFocused(false)}
          onKeyDown={onKeyDown}
          aria-label="Search models"
          placeholder={inProviderView && !railMode ? "Search models…" : "Search all models…"}
          data-testid="model-search-input"
          role="combobox"
          aria-expanded
          aria-controls={listId}
          aria-activedescendant={activeKey ? rowDomId(activeKey) : undefined}
          autoComplete="off"
          spellCheck={false}
          className="h-8 w-full rounded-lg border border-input-border bg-transparent px-2.5 text-ui-sm text-foreground outline-none transition-colors placeholder:text-foreground-muted focus-visible:border-input-border-focused max-md:text-ui-lg"
        />
      </div>
      <div id={listId} role="listbox" aria-label="Models" className="min-h-0 flex-1 overflow-y-auto">
        {body.kind === "empty" ? (
          <EmptyState query={body.query} />
        ) : body.kind === "unavailable" ? (
          <UnavailableEmpty
            label={body.label}
            onOpenProviders={
              onOpenProviderSettings
                ? () => {
                    changeOpen(false);
                    onOpenProviderSettings(body.providerId);
                  }
                : undefined
            }
          />
        ) : (
          <>
            {body.band.length > 0 && (
              <div data-testid="model-profiles-band" className="border-b border-border bg-surface p-1">
                {body.band.map(renderEntry)}
              </div>
            )}
            {body.notice ? (
              <ProviderNotice kind={body.notice.kind} message={body.notice.kind === "error" ? body.notice.message : undefined} />
            ) : (
              <div className="p-1">{body.entries.map(renderEntry)}</div>
            )}
          </>
        )}
      </div>
    </>
  );

  const trigger =
    variant === "pill" ? (
      <Button
        type="button"
        variant="ghost"
        ref={props.composer?.trigger}
        data-testid={testId}
        aria-label={`Model: ${title}`}
        title={title}
        data-gated={selectedGate?.reason}
        disabled={disabled}
        className={cn(pillTriggerClass(showLabel), COMPOSER_TOOLBAR_CONTROL_FOCUS_CLASS)}
        onClick={isMobile ? () => changeOpen(!open) : undefined}
      >
        <ProviderIcon provider={selectedProvider} className="shrink-0" />
        {selectedGate && <StatusDot status="warning" aria-hidden data-testid="model-trigger-gate-dot" className="size-1.5 shrink-0" />}
        <span className={cn("max-w-[12rem] min-w-0 truncate", !showLabel && "max-sm:hidden")}>{label}</span>
        <Icons.chevronDown aria-hidden className="shrink-0" />
      </Button>
    ) : (
      // Looks like the Settings form's Select trigger (components/ui/select.tsx), so a form row reads as one field.
      // text-ui-base at every width (issue 1088): the Astryx form inputs are ui-base everywhere, so at 390 the select no longer reads larger than the controls beside it.
      <button
        type="button"
        data-testid={testId}
        aria-label={`Model: ${title}`}
        title={title}
        data-gated={selectedGate?.reason}
        disabled={disabled}
        className="flex h-8 w-full items-center justify-between gap-2 rounded-lg border border-input-border bg-input px-2.5 py-1 text-ui-base whitespace-nowrap transition-colors outline-none hover:border-input-border-hover focus-visible:border-input-border-focused focus-visible:bg-input-focused disabled:cursor-not-allowed disabled:opacity-50"
        onClick={isMobile ? () => changeOpen(!open) : undefined}
      >
        <span className="flex min-w-0 items-center gap-1.5">
          <ProviderIcon provider={selectedProvider} className="shrink-0" />
          <span className="min-w-0 truncate">{label}</span>
        </span>
        <Icons.chevronDown aria-hidden className="size-4 shrink-0 opacity-50" />
      </button>
    );

  // On desktop the search input owns focus (it keeps it while arrowing), so
  // Radix's own focus-the-container-on-open is redirected to it. The sheet
  // leaves focus alone: a focused input would pop the keyboard over the list.
  const focusInput = (e: Event) => {
    e.preventDefault();
    // Touch keeps it unfocused; a fine pointer (desktop-class sheet) can type straight away.
    if (compact) focusSheet();
    else if (!isMobile || hasFinePointer()) inputRef.current?.focus();
  };

  if (isMobile) {
    return (
      <>
        {trigger}
        <Sheet open={open} onOpenChange={changeOpen}>
          <SheetContent
            ref={sheet}
            side="bottom"
            onEscapeKeyDown={(event) => {
              if (compact && back) {
                event.preventDefault();
                back();
              }
            }}
            onCloseAutoFocus={(event) => {
              if (compact) {
                event.preventDefault();
                requestAnimationFrame(() => {
                  if (!document.querySelector('dialog[open]')) compact.trigger.current?.focus();
                });
              }
            }}
            className="gap-0 p-0 data-[side=bottom]:h-[80dvh]"
            data-testid="model-picker-sheet"
            onOpenAutoFocus={focusInput}
          >
            {/* Compact: the title takes the dialog's initial focus (data-autofocus, applied after showModal), so the
                browser's first-focusable pick never lands on the search field. */}
            <SheetTitle
              className="sr-only"
              {...(compact ? { ref: sheetTitle, tabIndex: -1, "data-autofocus": "" } : {})}
            >
              {compact ? "Agent settings" : "Select model"}
            </SheetTitle>
            <SheetDescription className="sr-only">Choose a provider and model</SheetDescription>
            {compact && effortPage ? (
              <>
                <PickerHeader title="Effort" onBack={goBack} inSheet />
                <div className="overflow-y-auto p-2">
                  {compact.effort.map((level) => (
                    <button key={level.id} type="button" aria-pressed={compact.value === level.id}
                      autoFocus={compact.value === level.id}
                      className="flex w-full items-center gap-3 rounded-lg p-3 text-left text-ui-base hover:bg-muted focus-visible:ring-2"
                      onClick={() => { compact.select(level.id); goBack(); }}>
                      <span className="min-w-0 flex-1">{level.label}
                        <span className="block text-ui-sm text-foreground-muted">{level.help}</span>
                      </span>
                      {compact.value === level.id && <Icons.check aria-hidden />}
                    </button>
                  ))}
                </div>
              </>
            ) : content}
          </SheetContent>
        </Sheet>
      </>
    );
  }

  return (
    <Popover open={open} onOpenChange={changeOpen}>
      <PopoverTrigger asChild>{trigger}</PopoverTrigger>
      <PopoverContent
        side={variant === "field" ? "bottom" : "top"}
        align="start"
        className={cn("flex flex-col rounded-xl bg-menu p-0 overflow-hidden", railMode ? "w-[25rem] flex-row" : "w-[22rem]")}
        style={{ height: `min(${popoverHeight}px, var(--radix-popover-content-available-height))` }}
        data-testid="model-picker-popover"
        onOpenAutoFocus={focusInput}
      >
        {railMode && (
          <ProviderRail
            ref={railRef}
            providers={railProviders}
            profilesTab={hasProfiles}
            selectedId={view.kind === "provider" ? view.providerId : PROFILES_TAB_ID}
            onSelect={selectRailProvider}
          />
        )}
        {railMode ? <div className="flex min-h-0 min-w-0 flex-1 flex-col">{content}</div> : content}
      </PopoverContent>
    </Popover>
  );
}
