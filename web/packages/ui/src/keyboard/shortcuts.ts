import type { ActionId, ActionPayload, FocusScope } from "@/keyboard/actions";
import {
  canonicalChord,
  DIGIT_WILDCARD,
  formatChord,
  isModifierKeyCode,
  isShellControlKey,
  matchCombo,
  parseChord,
  type KeyCombo,
  type KeyEventLike,
} from "@/keyboard/shortcut-string";

/**
 * The binding table: which combo fires which action, under what focus
 * conditions, and how it reads in the shortcuts dialog.
 *
 * Shape follows `audit-workbench.md` §7 and
 * `refs/paseo/packages/app/src/keyboard/keyboard-shortcuts.ts`, with one
 * deliberate simplification: Paseo writes every cross-platform shortcut
 * *twice* (a `Cmd+K` row gated `{mac: true}` and a `Ctrl+K` row gated
 * `{mac: false}`), because its rebinding UI wants each platform's row
 * independently overridable. smind uses the single `Mod` token instead --
 * one row, resolved to Cmd or Ctrl at match time -- which halves the table
 * and means a user who rebinds on their laptop gets the same binding on
 * their desktop. The tradeoff is that a platform-specific override isn't
 * expressible; nothing in smind needs one today, and `Cmd`/`Ctrl` remain
 * spellable for a binding that genuinely is one-platform-only.
 */

export type SectionId = "general" | "navigation" | "tabs" | "agent";

/** Sections render in this order in the help dialog -- most-reached-for first. */
export const SECTION_ORDER: readonly SectionId[] = ["general", "navigation", "tabs", "agent"];

export const SECTION_TITLES: Record<SectionId, string> = {
  general: "General",
  navigation: "Navigation",
  tabs: "Tabs & panes",
  agent: "Agent",
};

/** Focus conditions a binding opts out of. Absent means the default: blocked in `editable` and `terminal`. */
export interface BindingWhen {
  /**
   * `true` = fires regardless of focus scope (except `modal`, which no
   * binding escapes -- an open dialog owns the keyboard). This is the
   * plan's "except where explicitly marked global".
   */
  global?: true;
  /**
   * `true` = blocked in `editable` scope like the default, but only for
   * this binding's *default* combo -- once the user rebinds it, the block
   * lifts and the new combo fires while typing too. Ported from Paseo's
   * `editable: false` + `withoutDefaultComboGuard`
   * (`keyboard-shortcuts.ts`): the pane-focus defaults collide with the
   * browser/OS's own Shift+Arrow text-selection keys (word-select on
   * Win/Linux, line-select on mac), so *those specific keys* must stay
   * out of a text field -- but a combo the user chose on purpose shouldn't
   * inherit a restriction that was only ever about the shipped default.
   * Unlike `global`, this does not affect `terminal` scope -- Paseo's own
   * guard is `editable`-only, and nothing here needs a terminal exemption.
   */
  editableWhenRebound?: true;
  /**
   * Platform gate (desktop-native-feel D3.1): `true` = desktop-only,
   * `false` = web-only, absent = both. `platformBindings` filters the
   * table on this field before the rows reach the matcher, the help
   * dialog or the conflict check -- Paseo's `when: { desktop }` pattern.
   */
  desktop?: boolean;
  /**
   * Platform gate: `false` = non-Mac only, absent = both (Paseo's
   * `when.mac`). Used by the terminal escape-hatch rows, which exist
   * because off-Mac `Mod` is Ctrl and Ctrl+letter belongs to the shell
   * while a terminal has focus.
   */
  mac?: false;
  /**
   * `true` = fires like `global` (including while typing in a text field)
   * except in the `terminal` scope, where the combo belongs to the shell.
   */
  notInTerminal?: true;
}

export interface ShortcutBinding {
  /** Stable across combo changes -- overrides are keyed by it, so renaming one silently drops a user's rebind. */
  id: string;
  action: ActionId;
  /** Default combo, in `shortcut-string.ts`'s spelling. */
  combo: string;
  section: SectionId;
  /** Sentence-case, imperative, no trailing period -- `docs/design.md` §5. */
  label: string;
  when?: BindingWhen;
  /** Extra context shown under the label in the help dialog. */
  note?: string;
}

/**
 * Initial bindings, matching Paseo's defaults wherever the action exists
 * there (verified against its own table: `Cmd+B` sidebar, `Cmd+K` command
 * center, `Cmd+L` message input, `Cmd+W` close tab, `Cmd+Alt+Digit` jump
 * to tab, `Cmd+[`/`Cmd+]` previous/next, `Cmd+Alt+T` cycle theme,
 * `Shift+?` shortcuts dialog).
 *
 * `Escape` for interrupt is smind's own choice, per the plan -- Paseo
 * binds interrupt to a chord smind's chord-less matcher can't express.
 */
export const SHORTCUT_BINDINGS: readonly ShortcutBinding[] = [
  {
    id: "palette-open",
    action: "palette.open",
    combo: "Mod+K",
    section: "general",
    label: "Open command palette",
    when: { global: true },
  },
  {
    id: "palette-open-terminal",
    action: "palette.open",
    combo: "Mod+Shift+P",
    section: "general",
    label: "Open command palette (in a terminal)",
    when: { global: true, mac: false },
    note: "Use this while a terminal has focus: Ctrl+K goes to the shell there",
  },
  {
    id: "shortcuts-help",
    action: "shortcuts.help",
    combo: "Shift+?",
    section: "general",
    label: "Show keyboard shortcuts",
  },
  {
    id: "theme-cycle",
    action: "theme.cycle",
    combo: "Mod+Alt+T",
    section: "general",
    label: "Cycle theme",
    note: "Light \u2192 dark \u2192 system",
  },
  {
    id: "sidebar-toggle",
    action: "sidebar.toggle",
    combo: "Mod+B",
    section: "navigation",
    label: "Toggle sidebar",
    when: { global: true },
  },
  {
    id: "sidebar-toggle-terminal",
    action: "sidebar.toggle",
    combo: "Mod+Shift+B",
    section: "navigation",
    label: "Toggle sidebar (in a terminal)",
    when: { global: true, mac: false },
    note: "Use this while a terminal has focus: Ctrl+B goes to the shell there",
  },
  {
    id: "right-panel-toggle",
    action: "rightPanel.toggle",
    combo: "Mod+Shift+E",
    section: "navigation",
    label: "Toggle files and changes panel",
    when: { global: true },
  },
  {
    id: "task-prev",
    action: "task.prev",
    combo: "Mod+[",
    section: "navigation",
    label: "Previous task",
    when: { global: true },
  },
  {
    id: "task-prev-terminal",
    action: "task.prev",
    combo: "Mod+Shift+[",
    section: "navigation",
    label: "Previous task (in a terminal)",
    when: { global: true, mac: false },
    note: "Use this while a terminal has focus: Ctrl+[ goes to the shell there",
  },
  {
    id: "task-next",
    action: "task.next",
    combo: "Mod+]",
    section: "navigation",
    label: "Next task",
    when: { global: true },
  },
  {
    id: "task-next-terminal",
    action: "task.next",
    combo: "Mod+Shift+]",
    section: "navigation",
    label: "Next task (in a terminal)",
    when: { global: true, mac: false },
    note: "Use this while a terminal has focus: Ctrl+] goes to the shell there",
  },
  {
    id: "nav-back",
    action: "nav.back",
    combo: "Alt+ArrowLeft",
    section: "navigation",
    label: "Go back",
    when: { desktop: true },
  },
  {
    id: "nav-forward",
    action: "nav.forward",
    combo: "Alt+ArrowRight",
    section: "navigation",
    label: "Go forward",
    when: { desktop: true },
  },
  {
    id: "tab-close",
    action: "tab.close",
    combo: "Mod+W",
    section: "tabs",
    label: "Close current tab",
    when: { global: true },
  },
  {
    id: "tab-close-terminal",
    action: "tab.close",
    combo: "Alt+Shift+W",
    section: "tabs",
    label: "Close current tab (in a terminal)",
    when: { global: true, mac: false },
    note: "Use this while a terminal has focus: Ctrl+W goes to the shell there",
  },
  {
    // Web-only: the browser owns Ctrl/Cmd+digit (it switches the
    // browser's own tabs), so the web build keeps the Alt-modified
    // variant; the desktop build gets Mod+digit below (D3.2).
    id: "tab-jump",
    action: "tab.jump",
    combo: "Mod+Alt+Digit",
    section: "tabs",
    label: "Jump to tab by number",
    when: { global: true, desktop: false },
  },
  {
    id: "tab-jump-desktop",
    action: "tab.jump",
    combo: "Mod+Digit",
    section: "tabs",
    label: "Jump to tab by number",
    when: { global: true, desktop: true },
  },
  {
    // Web-only: a browser tab's own new-tab shortcut can't be
    // intercepted (see `docs/plans/active/web-keyboard-tabs.md`'s
    // Decisions) -- matches Paseo's own web-runtime substitutions for
    // otherwise browser-reserved combos (e.g. its close-tab's Alt+Shift+W).
    // The desktop build owns the keyboard and gets Mod+T below (D3.2).
    id: "tab-new",
    action: "tab.new",
    combo: "Alt+Shift+T",
    section: "tabs",
    label: "New tab",
    when: { global: true, desktop: false },
  },
  {
    id: "tab-new-terminal",
    action: "tab.new",
    combo: "Mod+Shift+T",
    section: "tabs",
    label: "New tab (in a terminal)",
    when: { global: true, desktop: true, mac: false },
    note: "Use this while a terminal has focus: Ctrl+T goes to the shell there",
  },
  {
    id: "tab-new-desktop",
    action: "tab.new",
    combo: "Mod+T",
    section: "tabs",
    label: "New tab",
    when: { global: true, desktop: true },
  },
  {
    id: "tab-next",
    action: "tab.next",
    combo: "Alt+Shift+]",
    section: "tabs",
    label: "Next tab",
    when: { global: true },
  },
  {
    id: "tab-prev",
    action: "tab.prev",
    combo: "Alt+Shift+[",
    section: "tabs",
    label: "Previous tab",
    when: { global: true },
  },
  {
    id: "pane-split-right",
    action: "pane.split.right",
    combo: "Mod+\\",
    section: "tabs",
    label: "Split pane right",
    when: { global: true },
  },
  {
    id: "pane-split-right-terminal",
    action: "pane.split.right",
    combo: "Alt+Shift+\\",
    section: "tabs",
    label: "Split pane right (in a terminal)",
    when: { global: true, mac: false },
    note: "Use this while a terminal has focus: Ctrl+\\ goes to the shell there",
  },
  {
    id: "pane-split-down",
    action: "pane.split.down",
    combo: "Mod+Shift+\\",
    section: "tabs",
    label: "Split pane down",
    when: { global: true },
  },
  {
    id: "pane-close",
    action: "pane.close",
    combo: "Mod+Shift+W",
    section: "tabs",
    label: "Close focused pane",
    when: { global: true },
  },
  {
    id: "pane-focus-left",
    action: "pane.focus.left",
    combo: "Mod+Shift+ArrowLeft",
    section: "tabs",
    label: "Focus pane left",
    when: { editableWhenRebound: true },
    note: "Not while typing (the default collides with text selection) -- rebinding lifts that",
  },
  {
    id: "pane-focus-right",
    action: "pane.focus.right",
    combo: "Mod+Shift+ArrowRight",
    section: "tabs",
    label: "Focus pane right",
    when: { editableWhenRebound: true },
    note: "Not while typing (the default collides with text selection) -- rebinding lifts that",
  },
  {
    id: "pane-focus-up",
    action: "pane.focus.up",
    combo: "Mod+Shift+ArrowUp",
    section: "tabs",
    label: "Focus pane up",
    when: { editableWhenRebound: true },
    note: "Not while typing (the default collides with text selection) -- rebinding lifts that",
  },
  {
    id: "pane-focus-down",
    action: "pane.focus.down",
    combo: "Mod+Shift+ArrowDown",
    section: "tabs",
    label: "Focus pane down",
    when: { editableWhenRebound: true },
    note: "Not while typing (the default collides with text selection) -- rebinding lifts that",
  },
  {
    id: "pane-move-tab-next",
    action: "pane.move-tab.next",
    combo: "Mod+Shift+M",
    section: "tabs",
    label: "Move tab to the next pane",
    when: { global: true },
  },
  {
    id: "settings-open",
    action: "settings.open",
    combo: "Mod+,",
    section: "general",
    label: "Open settings",
    when: { global: true },
  },
  {
    // Not Mod+Digit: Ctrl/Cmd+1-9 already switches the *browser's own*
    // tabs in Chrome/Edge/Firefox and the page never reliably sees the
    // keydown, matching Paseo's own web-runtime substitution (its
    // `workspace.navigate.index` is `Mod+Digit` only under `desktop: true`;
    // the web build gets `Alt+Digit` instead -- `keyboard-shortcuts.ts`
    // around lines 538-566). Exact-modifier matching (`matchCombo`) is
    // what keeps this from colliding with `tab-jump`'s `Mod+Alt+Digit`
    // below -- Alt alone and Mod+Alt are different combos. A future
    // desktop (Tauri) runtime that can actually own Ctrl/Cmd+digit could
    // offer `Mod+Digit` there; nothing here forecloses that.
    id: "sidebar-task-jump",
    action: "sidebar.task-jump",
    combo: "Alt+Digit",
    section: "navigation",
    label: "Jump to task by number",
    when: { global: true },
  },
  {
    id: "composer-focus",
    action: "composer.focus",
    combo: "Mod+L",
    section: "agent",
    label: "Focus the composer",
    when: { global: true },
  },
  {
    id: "composer-focus-terminal",
    action: "composer.focus",
    combo: "Mod+Shift+L",
    section: "agent",
    label: "Focus the composer (in a terminal)",
    when: { global: true, mac: false },
    note: "Use this while a terminal has focus: Ctrl+L goes to the shell there",
  },
  {
    id: "quick-open-open",
    action: "quick-open.open",
    combo: "Mod+P",
    section: "navigation",
    label: "Quick open a file",
    when: { global: true },
  },
  {
    id: "quick-open-open-terminal",
    action: "quick-open.open",
    combo: "Mod+Shift+O",
    section: "navigation",
    label: "Quick open a file (in a terminal)",
    when: { global: true, mac: false },
    note: "Use this while a terminal has focus: Ctrl+P goes to the shell there",
  },
  {
    id: "pane-find",
    action: "pane.find",
    combo: "Mod+F",
    section: "navigation",
    label: "Find in pane",
    when: { global: true },
    note: "Chat, file editor, or terminal, whichever has focus",
  },
  {
    id: "pane-find-terminal",
    action: "pane.find",
    combo: "Mod+Shift+F",
    section: "navigation",
    label: "Find in pane (in a terminal)",
    when: { global: true, mac: false },
    note: "Use this while a terminal has focus: Ctrl+F goes to the shell there",
  },
  {
    // Windows/Linux only: the window is undecorated, so the native menu's
    // Ctrl+Q accelerator never dispatches (no menu bar is attached). The
    // renderer owns it instead and calls `desktop.quit()`. Ctrl+Q is XON
    // (resume output) in a terminal, so it is not claimed while the
    // terminal pane has focus -- the user quits from the command palette
    // or the tray there. macOS keeps Cmd+Q on the native app menu.
    id: "app-quit",
    action: "app.quit",
    combo: "Ctrl+Q",
    section: "general",
    label: "Quit sMind",
    when: { desktop: true, mac: false, notInTerminal: true },
  },
  {
    id: "run-interrupt",
    action: "run.interrupt",
    combo: "Escape",
    section: "agent",
    label: "Interrupt the running agent",
    when: { global: true },
    note: "Works while typing in the composer",
  },
];


/**
 * User rebindings, keyed by binding id. A value of {@link UNASSIGNED} means
 * "this binding matches nothing" -- distinct from an absent key, which
 * means "use the default combo".
 */
export type ShortcutOverrides = Readonly<Record<string, string>>;

/** The stored value for a binding the user has deliberately unassigned. */
export const UNASSIGNED = "";

/** A binding with its effective combo resolved and parsed. `combo`/`parsed` are null when unassigned. */
export interface ResolvedBinding extends ShortcutBinding {
  /** The combo actually in effect: the override if there is one, else the default. Space-separated for a chord (`"Mod+K S"`). */
  effectiveCombo: string | null;
  /** The effective combo's steps -- length 1 for a plain binding, more for a chord. */
  parsed: KeyCombo[] | null;
  /** True when the effective combo differs from what the binding shipped with. */
  overridden: boolean;
}

/**
 * Applies overrides to the binding table.
 *
 * A malformed or unknown-key override is *ignored* rather than thrown on:
 * it comes from `localStorage`, which a stale build or a hand-edit can
 * leave garbage in, and a hard failure there would take the whole app down
 * over a keyboard preference. The binding falls back to its default combo,
 * which is the behavior a user who broke their own storage would expect.
 */
export function resolveBindings(
  bindings: readonly ShortcutBinding[] = SHORTCUT_BINDINGS,
  overrides: ShortcutOverrides = {},
): ResolvedBinding[] {
  return bindings.map((binding) => {
    const override = Object.prototype.hasOwnProperty.call(overrides, binding.id)
      ? overrides[binding.id]
      : undefined;

    if (override === UNASSIGNED) {
      return { ...binding, effectiveCombo: null, parsed: null, overridden: true };
    }

    const combo = override ?? binding.combo;
    try {
      return {
        ...binding,
        effectiveCombo: combo,
        parsed: parseChord(combo),
        overridden: combo !== binding.combo,
      };
    } catch {
      return {
        ...binding,
        effectiveCombo: binding.combo,
        parsed: parseChord(binding.combo),
        overridden: false,
      };
    }
  });
}

/**
 * The rows of the table that apply on this platform: a binding gated
 * `when.desktop` / `when.mac` is dropped entirely, so it neither matches a key event
 * nor appears in the help dialog / conflict checks on the other platform.
 */
export function platformBindings(
  bindings: readonly ShortcutBinding[],
  isDesktop: boolean,
  isMac: boolean,
): readonly ShortcutBinding[] {
  return bindings.filter(
    (b) =>
      (b.when?.desktop === undefined || b.when.desktop === isDesktop) &&
      (b.when?.mac === undefined || !isMac),
  );
}

/** Whether a binding is allowed to fire with focus where it currently is. `overridden` is `ResolvedBinding`'s field -- omitted (or false), a binding with `editableWhenRebound` is treated as still on its default combo. */
export function bindingAllowedInScope(
  binding: ShortcutBinding & { overridden?: boolean },
  scope: FocusScope,
): boolean {
  // No binding fires inside a modal: a dialog owns its own keyboard, down
  // to Escape (which closes it rather than interrupting a run).
  if (scope === "modal") return false;
  if (binding.when?.notInTerminal === true) return scope !== "terminal";
  if (binding.when?.global === true) return true;
  if (scope === "editable") {
    return binding.when?.editableWhenRebound === true && binding.overridden === true;
  }
  if (scope === "terminal") return false;
  return true;
}

export interface ShortcutMatch {
  binding: ResolvedBinding;
  action: ActionId;
  payload: ActionPayload;
}

/** How far into a chord attempt the matcher currently is -- opaque to callers besides {@link INITIAL_CHORD_STATE} and the value {@link resolveChordStep} hands back. */
export interface ChordState {
  /** Indices into the bindings array still alive in the current attempt. Empty at step 0: nothing pending. */
  candidateIndices: number[];
  step: number;
}

/** The matcher's state before any key of a chord has been pressed. */
export const INITIAL_CHORD_STATE: ChordState = { candidateIndices: [], step: 0 };

/** How long a chord's first key(s) wait for the next step before the attempt is abandoned -- Paseo's own `CHORD_TIMEOUT_MS`. */
export const CHORD_TIMEOUT_MS = 1500;

export interface ChordResolution {
  match: ShortcutMatch | null;
  nextChordState: ChordState;
  /** True while this event was consumed as the start or continuation of a chord -- the caller should still preventDefault even though no action fired. */
  pending: boolean;
}

function resolveInitialChordStep(
  bindings: readonly ResolvedBinding[],
  event: KeyEventLike,
  context: { isMac: boolean; scope: FocusScope },
): ChordResolution {
  const advancing: number[] = [];
  let singleMatch: ShortcutMatch | null = null;

  bindings.forEach((binding, index) => {
    const chord = binding.parsed;
    const firstCombo = chord?.[0];
    if (!chord || !firstCombo) return;
    if (!bindingAllowedInScope(binding, context.scope)) return;
    if (context.scope === "terminal" && isShellControlKey(firstCombo, context.isMac)) return;
    const stepMatch = matchCombo(firstCombo, event, context.isMac);
    if (stepMatch === null) return;
    if (chord.length > 1) {
      advancing.push(index);
      return;
    }
    if (!singleMatch) {
      singleMatch = {
        binding,
        action: binding.action,
        payload: stepMatch.digit === undefined ? null : { digit: stepMatch.digit },
      };
    }
  });

  if (advancing.length > 0) {
    return { match: null, nextChordState: { candidateIndices: advancing, step: 1 }, pending: true };
  }
  return { match: singleMatch, nextChordState: INITIAL_CHORD_STATE, pending: false };
}

function resolveAdvancingChordStep(
  bindings: readonly ResolvedBinding[],
  event: KeyEventLike,
  context: { isMac: boolean; scope: FocusScope },
  chordState: ChordState,
): ChordResolution {
  const matching: number[] = [];
  let completed: ShortcutMatch | null = null;

  for (const index of chordState.candidateIndices) {
    const binding = bindings[index];
    const chord = binding?.parsed;
    const combo = chord?.[chordState.step];
    if (!binding || !chord || !combo) continue;
    if (!bindingAllowedInScope(binding, context.scope)) continue;
    if (context.scope === "terminal" && isShellControlKey(combo, context.isMac)) continue;
    const stepMatch = matchCombo(combo, event, context.isMac);
    if (stepMatch === null) continue;
    if (chordState.step + 1 === chord.length) {
      completed = {
        binding,
        action: binding.action,
        payload: stepMatch.digit === undefined ? null : { digit: stepMatch.digit },
      };
      break;
    }
    matching.push(index);
  }

  if (completed) return { match: completed, nextChordState: INITIAL_CHORD_STATE, pending: false };
  if (matching.length > 0) {
    return {
      match: null,
      nextChordState: { candidateIndices: matching, step: chordState.step + 1 },
      pending: true,
    };
  }
  // A wrong second key cancels the attempt outright rather than falling back
  // to step 0 as if it were a fresh first key -- the plan's "a wrong second
  // key cancels" scenario, not "restarts".
  return { match: null, nextChordState: INITIAL_CHORD_STATE, pending: false };
}

/**
 * Advances the chord matcher by one keydown. Stateless besides what the
 * caller threads back in as `chordState` -- the timeout that abandons a
 * stale attempt is the caller's to own (a real `setTimeout` in
 * `keyboard-provider.tsx`, nothing here), since this function has no way to
 * observe the passage of time on its own.
 */
export function resolveChordStep(
  bindings: readonly ResolvedBinding[],
  event: KeyEventLike,
  context: { isMac: boolean; scope: FocusScope },
  chordState: ChordState = INITIAL_CHORD_STATE,
): ChordResolution {
  if (event.repeat) return { match: null, nextChordState: chordState, pending: false };
  // Pressing a modifier emits its own keydown before the combo that holds
  // it, so a chord waiting on e.g. `Ctrl+J` sees a bare `Control` first.
  // That keydown matches no combo, and resolving it would drop the chord
  // back to its first step -- leave the chord exactly where it is instead.
  if (isModifierKeyCode(event.code)) {
    return { match: null, nextChordState: chordState, pending: false };
  }
  if (chordState.step === 0) return resolveInitialChordStep(bindings, event, context);
  return resolveAdvancingChordStep(bindings, event, context, chordState);
}

/**
 * The first binding this event fires on its own (chord-less), or null.
 * Convenience wrapper over {@link resolveChordStep} for callers -- most
 * tests, and any one-shot check -- that don't need to track chord state
 * across events: a plain single-combo binding always resolves on its first
 * key, same as before chords existed.
 */
export function matchShortcut(
  bindings: readonly ResolvedBinding[],
  event: KeyEventLike,
  context: { isMac: boolean; scope: FocusScope },
): ShortcutMatch | null {
  return resolveChordStep(bindings, event, context, INITIAL_CHORD_STATE).match;
}

export interface HelpRow {
  id: string;
  label: string;
  note?: string;
  /** How the effective combo reads on this platform, or null when unassigned. */
  keys: string | null;
  /** The effective combo's raw storage spelling ("Mod+K S"), or null when unassigned -- what a search box matches "ctrl"/"cmd"-style aliases against; `keys` is display-only. */
  effectiveCombo: string | null;
  overridden: boolean;
}

export interface HelpSection {
  id: SectionId;
  title: string;
  rows: HelpRow[];
}

/**
 * Every binding, grouped by section in {@link SECTION_ORDER}, for the help
 * dialog and (later) a settings rebinding list.
 *
 * Rows keep binding-table order within their section rather than being
 * re-sorted: the table is already written grouped by intent, so a separate
 * explicit row order (which Paseo maintains, and has to test for
 * completeness) would be a second list to keep in sync for no gain at
 * smind's binding count.
 */
export function helpSections(bindings: readonly ResolvedBinding[], isMac: boolean): HelpSection[] {
  return SECTION_ORDER.map((id) => ({
    id,
    title: SECTION_TITLES[id],
    rows: bindings
      .filter((b) => b.section === id)
      .map((b) => ({
        id: b.id,
        label: b.label,
        ...(b.note === undefined ? {} : { note: b.note }),
        keys: b.effectiveCombo === null ? null : formatChord(b.effectiveCombo, isMac),
        effectiveCombo: b.effectiveCombo,
        overridden: b.overridden,
      })),
  })).filter((section) => section.rows.length > 0);
}

/**
 * Bindings whose effective combo collides with `combo` on this platform --
 * what a rebinding UI shows as "already used by X".
 *
 * Comparison is on the *canonical* combo, not the literal string: a
 * binding captured from a real key press spells itself `Ctrl+K`, while the
 * shipped table spells the same shortcut `Mod+K`, and those must be
 * recognised as the same thing on a non-mac. `exceptId` is the binding
 * being edited, which never conflicts with itself.
 */
export function conflictingBindings(
  bindings: readonly ResolvedBinding[],
  combo: string,
  exceptId: string,
  isMac: boolean,
): ResolvedBinding[] {
  let target: string;
  try {
    target = canonicalChord(combo, isMac);
  } catch {
    return [];
  }
  return bindings.filter((b) => {
    if (b.id === exceptId || b.effectiveCombo === null) return false;
    try {
      return canonicalChord(b.effectiveCombo, isMac) === target;
    } catch {
      return false;
    }
  });
}

export { DIGIT_WILDCARD };
