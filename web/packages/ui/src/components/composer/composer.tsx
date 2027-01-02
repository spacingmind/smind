import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ClipboardEvent, type FormEvent, type KeyboardEvent, type ReactNode, type Ref } from "react";

import { Icons } from "@/lib/icons";
import { AttachmentTray } from "@/components/composer/attachment-tray";
import { DictationButton, DictationStatus, insertDictation, useDictation } from "@/components/composer/dictation";
import { ContextChipTray } from "@/components/composer/context-chip-tray";
import { AttachMenu, type ForgeKind } from "@/components/composer/attach-menu";
import { ForgePicker } from "@/components/composer/forge-picker";
import { Popover, PopoverAnchor, PopoverContent } from "@/components/ui/popover";
import { useDaemonForge } from "@/hooks/use-attachment-limits";
import { useLastDefined } from "@/hooks/use-last-defined";
import { FileMentionPopover } from "@/components/composer/file-mention-popover";
import { SlashCommandPopover } from "@/components/composer/slash-command-popover";
import { useFileMention } from "@/components/composer/use-file-mention";
import { useSlashCommand } from "@/components/composer/use-slash-command";
import { usePendingSendStore } from "@/stores/pending-send-store";
import { useComposerInsertStore } from "@/stores/composer-insert-store";
import { formatMentionToken, mentionedRefs, sameMentionRef } from "@/lib/file-mention";
import { supportsKind } from "@/lib/attachments/kinds";
import { appendChipBlocks } from "@/lib/send-set";
import { profileIdFor } from "@/lib/run-profile";
import { useAttachmentDraft } from "@/components/composer/use-attachment-draft";
import { attachmentErrorMessage } from "@/lib/attachments/errors";
import { encodeAttachment } from "@/lib/attachments/encode";
import { isDraftFile, useComposerAttachmentsStore, useContextChips, type DraftAttachment } from "@/stores/composer-attachments-store";
import { cn } from "@/lib/utils";

import { AmbientQuotaNotice } from "@/components/composer/ambient-quota-notice";
import { ComposerStatusChips } from "@/components/composer/composer-status-chips";
import { QueuedPrompts } from "@/components/composer/queued-prompts";
import { resolveNextPermissionMode } from "@/components/composer/permission-mode-cycle";
import { useComposerDraft } from "@/components/composer/use-composer-draft";
import { useProviderCatalog } from "@/hooks/use-provider-catalog";
import { useProviderHealth } from "@/hooks/use-provider-health";
import { useProfileList, useProfilesForWorkspace } from "@/hooks/use-profiles";
import type { SubmitResult } from "@/hooks/use-run-timeline";
import { PromptTextarea } from "@/components/composer/prompt-textarea";
import { RunConfigToolbar, type LiveRunControls, type RunConfigContextValue, type RunConfigState } from "@/components/composer/run-config-toolbar";
import { toast } from "@/components/ui/toast";
import { providerModes } from "@/lib/permission-modes";
import { RunConfigOptions } from "@/components/run-config-options";
import { Button } from "@/components/ui/button";
import { useActionHandler } from "@/keyboard/keyboard-provider";
import { COMPOSER_ACTION_BUTTON_CLASS, COMPOSER_CARD_CLASS, COMPOSER_TOOLBAR_GAP_CLASS } from "@/lib/composer-shell";
import { reasoningLevels } from "@/lib/thinking-levels";
import type { AttachmentMeta, AttachmentRequest, ChatQueueItem, ConfigOptionParams, PermissionSettings, TaskGit, ThinkingLevel } from "@/lib/types";
import { RpcError, type WsClientLike } from "@/lib/ws-client";

/** The metadata the optimistic run entry shows for a draft item, thumbnail URL included so no fetch is needed. */
function draftPreview(item: DraftAttachment, index: number): AttachmentMeta {
  if (!isDraftFile(item)) {
    return { id: String(index + 1), kind: item.kind, forge: item.forge, number: item.number, repo: item.repo, title: item.title, url: item.url };
  }
  return { id: String(index + 1), kind: item.kind, name: item.name, mimeType: item.mimeType, size: item.size, previewUrl: item.previewUrl };
}

/**
 * Why the composer can't send right now, phrased for the placeholder. A
 * disabled composer must say *why* rather than silently greying out
 * (ui-redesign-parity Item 10, from audit-agent-harness.md §2's block
 * contract) -- and a run being in flight is deliberately not a block at
 * all here: that case queues instead (see Composer's doc comment).
 */
export function composerPlaceholder({
  connected,
  hasTask,
  running,
}: {
  connected: boolean;
  hasTask: boolean;
  running: boolean;
}): string {
  if (!connected) return "Not connected — reconnecting to the daemon…";
  if (!hasTask) return "Select a task to send a prompt";
  if (running) return "Queue a follow-up — it sends when this run finishes";
  return "Message the agent…";
}

/**
 * The task composer (ui-redesign-parity Item 10, reshaped to the input
 * card anatomy by web-ui-dogfood-polish Item 5, then to ZCode's card with
 * Paseo's chips by (removed 2026-12-09, see git history)):
 * one rounded card whose top is the autogrowing prompt textarea (two rows
 * at rest) and whose bottom edge is the toolbar -- icon+label run-config
 * pills on the left, the icon-only Send/Stop cluster on the right -- with
 * the run-state line (Working…, elapsed, diff stat) directly under the
 * card. The only
 * affordances shown are ones that work: the Attach button and tray exist
 * only when the daemon reports attachment support (`daemon.info`), and
 * the microphone only while the "dictation" tool set is on.
 *
 * **Queue, not steer.** The daemon exposes no "send more input to a run
 * already in flight" RPC, so submitting while a run is live hands the
 * prompt to the daemon's per-chat queue via run.start whenBusy:"queue"
 * (ADR-0021 §9) -- the queued rows rendered above the card come straight
 * from that server state (useChatQueue, owned by task-detail.tsx), never
 * local. Cmd/Ctrl+Enter or "Send now" while running sends with
 * whenBusy:"interrupt" instead (Paseo's alternate-send shortcut).
 * Steer, when the provider supports it, sends whenBusy:"steer" and does
 * not replace Enter or the interrupt shortcut. The button is absent otherwise.
 */
export function Composer({
  client,
  taskId,
  workspaceId = null,
  chatId,
  isDefaultChat,
  boundProvider,
  connected,
  runningRunId,
  runStartedAt = null,
  waitingOnUser = false,
  git,
  onOpenDiff,
  queuedItems,
  onCancelQueued,
  onQueued,
  onSubmit,
  onStop,
  textareaRef,
  prefill,
  toolbarRef,
  onRunConfigChange,
  configOptions,
  otherRunningChat,
  onJumpToChat,
  liveRun,
  dropActive = false,
  supportsSteer = false,
  statusExtra,
}: {
  client: WsClientLike | null;
  /** null when no task is selected -- the composer renders, disabled, and says so. */
  taskId: number | null;
  /** Workspace for policy availability/defaults (issue 1137). */
  workspaceId?: number | null;
  /** The open chat tab's id -- keys RunConfigToolbar's per-chat state (ADR-0016 P3). null alongside taskId when no chat is selected. */
  chatId: number | null;
  /** Whether chatId is taskId's default (oldest) chat -- migrates the pre-ADR-0016 per-task-only run-config key onto it. */
  isDefaultChat: boolean;
  /** The chat's bound provider (chats.Provider), once set -- makes RunConfigToolbar's Provider select read-only. */
  boundProvider: string | null;
  connected: boolean;
  /** The task's currently-running run, or null. Drives Stop, "Send now", and the queue placeholder. */
  runningRunId: string | null;
  /** The live run's startedAt (ISO): what the status line's elapsed timer counts from. */
  runStartedAt?: string | null;
  /** The live run holds an unanswered permission request: the status chip reads "Waiting for you". */
  waitingOnUser?: boolean;
  /** The task's git/PR state (useTaskGit) for the chips above the card -- each chip omitted when it does not apply. */
  git?: TaskGit;
  /** Brings the task's Diff tab forward when the pill is clicked; without it (no tab strip above) the pill is omitted entirely. */
  onOpenDiff?: () => void;
  /** The chat's daemon-side queue rows (useChatQueue in task-detail.tsx) -- the only queue this composer shows. */
  queuedItems: ChatQueueItem[];
  /** Cancels a queued row server-side (chat.queueCancel); removal is the snapshot's job. */
  onCancelQueued: (itemId: number) => void;
  /** Called after a prompt was queued, so the queue view refetches even if the live snapshot missed it. */
  onQueued?: () => void;
  onSubmit: (
    provider: string,
    prompt: string,
    permission: PermissionSettings,
    thinkingLevel?: ThinkingLevel,
    whenBusy?: "queue" | "interrupt" | "steer",
    model?: string,
    attachments?: AttachmentRequest[],
    previews?: AttachmentMeta[],
    /** ADR-0041 S2w: the applied agent profile's id, present only while the run config still equals that profile (see lib/run-profile.ts). */
    profileId?: number,
    /** RFC 3339: hold the prompt in the chat's queue until then. */
    notBefore?: string,
    /** Switch the chat to provider for the next turn (issue 1146). */
    switchProvider?: boolean,
  ) => Promise<SubmitResult>;
  onStop: (runId: string) => Promise<void>;
  /** Exposes the prompt textarea's DOM node -- what lets a plan review's "Chat about it" (Item 11) move focus into the composer without resolving the pending request. */
  textareaRef?: Ref<HTMLTextAreaElement>;
  /** "Edit & resend": each new `nonce` loads `text` into the draft (appended after a blank line when the draft is non-empty), then focuses the textarea with the caret at the end. */
  prefill?: { text: string; nonce: number };
  /** Exposes the run-config toolbar row's DOM node -- what the task header's run-config pill (task-detail.tsx) focuses when clicked. */
  toolbarRef?: Ref<HTMLDivElement>;
  /** Fires whenever RunConfigToolbar's shared state changes -- lets task-detail.tsx mirror it for the header pill without owning the state itself (run-config IA: "display-only, derived from the same state the toolbar reads"). */
  onRunConfigChange?: (state: RunConfigState) => void;
  /** Another chat of this task with a live run in the shared worktree (ADR-0016 P3) -- a chip in the status row. */
  otherRunningChat?: { id: number; title: string } | null;
  /** Jumps to otherRunningChat's tab. */
  onJumpToChat?: (chatId: number) => void;
  /** The running run's mode controls (D1): while set, the toolbar's Mode/Auto-accept pills drive that run via run.setPermissionMode instead of the next run's config. Omit when there is no live-switch-capable run. */
  liveRun?: LiveRunControls | null;
  /** Files are being dragged over the task pane: the card takes its focused border (the pane draws the "Drop to attach" label). */
  dropActive?: boolean;
  /** The selected provider accepts whenBusy steer. The Steer button is absent when this is false. */
  supportsSteer?: boolean;
  /** Extra chips for the status row under the card (the work tracks: child tasks, other feeds). */
  statusExtra?: ReactNode;
  /** GLM/Kimi's live ACP config options for the currently-running run, if any -- rendered inside this row per run-config IA's "same row, not a separate control" requirement. */
  configOptions?: {
    options: ConfigOptionParams[];
    error: string | null;
    onSetOption: (configId: string, value: string) => Promise<void>;
  };
}) {
  const draft = useComposerDraft(taskId);
  // ADR-0014's Profiles picker: a named provider/permissionMode/
  // thinkingLevel bundle a user applies in one click. Empty when the
  // daemon has none (a fresh install, or client.call failing) -- the
  // control below renders nothing in that case, so the composer's
  // pre-profiles defaults are exactly what an empty-profiles daemon still
  // gets (AC15's regression requirement).
  // One provider.list / profile.list cache entry per connection (ADR-0032):
  // the picker's provider list and Profiles picker read the shared cache,
  // kept live by events and mutations -- no per-composer fetch effects.
  const { providersOrFallback: providers, settled: providersSettled } = useProviderCatalog();
  // The Profiles picker: empty when the daemon has none, so the composer's
  // pre-profiles defaults are exactly what an empty-profiles daemon gets.
  const globalProfiles = useProfileList();
  const scopedProfiles = useProfilesForWorkspace(workspaceId);
  const profiles = scopedProfiles.data ?? globalProfiles;
  // Lazy provider.test results for the combined picker: fetched when it first opens, not on render.
  const providerHealth = useProviderHealth();
  // The run config itself lives in RunConfigToolbar's shared context
  // (run-config IA); this mirror is what the composer's own submit and
  // Shift+Tab cycle read, updated by the toolbar's onChange.
  const formRef = useRef<HTMLFormElement>(null);
  const [runConfig, setRunConfig] = useState<RunConfigContextValue | null>(null);
  const { provider, permissionMode, autoAccept, thinkingLevel, model } = runConfig?.state ?? {
    provider: "claude-native",
    permissionMode: "",
    autoAccept: false,
    thinkingLevel: "" as ThinkingLevel,
    model: "",
  };
  const profileId = runConfig ? profileIdFor(runConfig.state, runConfig.meta.profiles) : undefined;
  const [submitting, setSubmitting] = useState(false);
  const [stopping, setStopping] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [formErrorWaiting, setFormErrorWaiting] = useState(false);
  const [stagedSwitch, setStagedSwitch] = useState<{ provider: string; model: string; permissionMode: string; autoAccept: boolean; thinkingLevel: ThinkingLevel } | null>(null);
  const stagedView = useMemo(() => (stagedSwitch ? { provider: stagedSwitch.provider, model: stagedSwitch.model } : null), [stagedSwitch]);
  const [switchError, setSwitchError] = useState<string | null>(null);
  const attach = useAttachmentDraft(taskId, chatId);
  const [caret, setCaret] = useState(0);
  // The caret to restore once the controlled value lands (after accepting a mention).
  const pendingCaret = useRef<number | null>(null);
  const focusAfterMenu = useRef<"textarea" | "picker" | null>(null);
  // The picker opens only once the Attach menu has finished closing (see onCloseAutoFocus): opening it while the menu
  // is still closing makes the popover read the menu's own dismissal as an outside interaction and close at once.
  const pendingPicker = useRef<ForgeKind | null>(null);
  // Set once the mention state exists (it is built below the submit callbacks that need it).
  const dismissMentionRef = useRef<(restored: string) => void>(() => {});
  const [forgePicker, setForgePicker] = useState<ForgeKind | null>(null);
  // Closing clears `forgePicker` while the popover is still fading out: keep rendering the picker it was showing, or the
  // card collapses to an empty 2 px strip that slides down mid-fade.
  const pickerKind = useLastDefined(forgePicker);
  const daemonForge = useDaemonForge();
  const fileInput = useRef<HTMLInputElement | null>(null);
  const textareaNode = useRef<HTMLTextAreaElement | null>(null);
  const setTextareaNode = useCallback(
    (node: HTMLTextAreaElement | null) => {
      textareaNode.current = node;
      if (typeof textareaRef === "function") textareaRef(node);
      else if (textareaRef) textareaRef.current = node;
    },
    [textareaRef],
  );

  // Applies each new prefill nonce once. The ref starts at the mount-time
  // nonce so a remount does not re-apply an old prefill.
  const draftRef = useRef(draft);
  draftRef.current = draft;
  const appliedPrefill = useRef(prefill?.nonce);
  useEffect(() => {
    if (!prefill || prefill.nonce === appliedPrefill.current) return;
    appliedPrefill.current = prefill.nonce;
    const current = draftRef.current.value;
    const next = current.trim() === "" ? prefill.text : `${current}\n\n${prefill.text}`;
    draftRef.current.setValue(next);
    const node = textareaNode.current;
    if (!node) return;
    node.focus();
    // The controlled value lands on the next render; defer the caret move.
    requestAnimationFrame(() => node.setSelectionRange(next.length, next.length));
  }, [prefill]);

  // `composer.focus` is in the shortcut registry but nothing claimed it
  // until now.
  useActionHandler("composer.focus", () => textareaNode.current?.focus());

  const canSend = connected && taskId !== null;
  const running = runningRunId !== null;

  const { limits: attachLimits, key: attachKey, items: attachItems, hasError: attachHasError } = attach;
  // The send set's context chips (DT3-D AC17): they live with the draft per key, never touch the
  // draft text itself, and are turned into blocks/attachments only inside `send`.
  const chips = useContextChips(attachKey);

  // "Add to chat" from the Diff, Files and PR panes: append each queued token after a space and remember the ref, so the
  // next send carries it as a `file_ref`; then each queued text (the PR panel's quoted thread/check) after a blank line,
  // like a prefill. Both are applied to one local string and set once: two effects each reading the draft before the other's
  // setValue re-rendered would overwrite each other. The caret ends after the last addition, so the `@` popover stays shut.
  // Never sent here.
  const queuedInserts = useComposerAttachmentsStore((s) => (attachKey ? s.pendingInserts[attachKey] : undefined));
  const queuedTexts = useComposerAttachmentsStore((s) => (attachKey ? s.pendingTexts[attachKey] : undefined));
  useEffect(() => {
    if (!attachKey || (!queuedInserts?.length && !queuedTexts?.length)) return;
    const store = useComposerAttachmentsStore.getState();
    let text = draftRef.current.value;
    const refs = store.takeInserts(attachKey);
    const added = store.takeTexts(attachKey);
    // Anything added after a quoted block (the draft ends on a closing fence) or alongside quoted text starts on a fresh
    // paragraph, so a token can never land on a fence line and leave the earlier quote unclosed.
    if (refs.length > 0 && text.trim() !== "" && (added.length > 0 || /(^|\n)`{3,}[ \t]*$/.test(text.trimEnd()))) {
      text = text.endsWith("\n\n") ? text : text.endsWith("\n") ? `${text}\n` : `${text}\n\n`;
    }
    for (const ref of refs) {
      store.rememberMention(attachKey, ref);
      text += `${text === "" || /\s$/.test(text) ? "" : " "}${formatMentionToken(ref)} `;
    }
    for (const block of added) {
      text = text.trim() === "" ? block : `${text.trimEnd()}\n\n${block}`;
    }
    pendingCaret.current = text.length;
    draftRef.current.setValue(text);
    setCaret(text.length);
    textareaNode.current?.focus();
  }, [attachKey, queuedInserts, queuedTexts]);

  // A cross-provider pick in the model picker on a provider-bound chat (issue 1355, item 10) stages the switch for the next
  // turn (the send carries the new provider, same RPC and gates as before) and says so, with an Undo.
  const pickSwitch = useCallback(
    (p: string, m: string) => {
      if (p === boundProvider) {
        setStagedSwitch(null);
        setSwitchError(null);
        return;
      }
      const modes = providerModes(providers, p);
      setStagedSwitch({ provider: p, model: m, permissionMode: modes[0]?.id ?? "", autoAccept: false, thinkingLevel: "" });
      setSwitchError(null);
      const info = providers.find((x) => x.id === p);
      const pLabel = info?.label ?? p;
      const mLabel = m ? (info?.models?.find((x) => x.id === m)?.label ?? m) : "default model";
      toast({
        title: `Switched to ${pLabel} · ${mLabel} for the next turn`,
        placement: "bottom-center",
        durationMs: 6000,
        action: { label: "Undo", onClick: () => { setStagedSwitch(null); setSwitchError(null); } },
      });
    },
    [boundProvider, providers],
  );

  const send = useCallback(
    async (text: string, whenBusy: "queue" | "interrupt" | "steer") => {
      setSubmitting(true);
      setFormError(null);
      setFormErrorWaiting(false);
      try {
        // Bytes are encoded here, at submit, never when the file was added (ADR-0038 §6).
        // No await without items: a plain prompt must reach onSubmit in the same tick.
        const encoded = attachItems.length > 0 ? await Promise.all(attachItems.map(encodeAttachment)) : [];
        // Only mentions whose `@path` is still in the prompt are sent: the daemon dedupes against the text.
        // File-ref chips join them (deduped: a chip for a ref whose `@` token is already in the prompt adds nothing).
        const chipRefs = chips.flatMap((c) => (c.kind === "file_ref" ? [c.ref] : []));
        const refs = [...mentionedRefs(text, (attachKey && useComposerAttachmentsStore.getState().mentions[attachKey]) || [])];
        for (const r of chipRefs) if (!refs.some((o) => sameMentionRef(o, r))) refs.push(r);
        // The terminal chips' fenced blocks are built only now (DT3-D AC15): the draft itself never holds them.
        const outgoing = appendChipBlocks(text, chips);
        const attachments: AttachmentRequest[] | undefined =
          encoded.length + refs.length > 0 ? [...encoded, ...refs.map((r): AttachmentRequest => ({ kind: "file_ref", ...r }))] : undefined;
        const previews: AttachmentMeta[] | undefined =
          attachments && [
            ...attachItems.map(draftPreview),
            ...refs.map((r, i): AttachmentMeta => ({ id: String(attachItems.length + i + 1), kind: "file_ref", ...r })),
          ];
        const sendProvider = stagedSwitch?.provider ?? provider;
        const sendModel = stagedSwitch ? stagedSwitch.model : model;
        const sendPermission = stagedSwitch
          ? { permissionMode: stagedSwitch.permissionMode, autoAccept: stagedSwitch.autoAccept }
          : { permissionMode, autoAccept };
        const sendThinking = stagedSwitch ? stagedSwitch.thinkingLevel : thinkingLevel;
        const result = await onSubmit(
          sendProvider,
          outgoing,
          sendPermission,
          reasoningLevels(sendProvider, sendModel, providers)?.some((l) => l.id === sendThinking) && sendThinking ? sendThinking : undefined,
          whenBusy,
          sendModel || undefined,
          attachments,
          previews,
          stagedSwitch ? undefined : profileId,
          undefined,
          stagedSwitch ? true : undefined,
        );
        // The optimistic run entry now owns the thumbnails' object URLs, so the tray lets go without revoking.
        if (attachKey && attachItems.length > 0) useComposerAttachmentsStore.getState().release(attachKey, attachItems.map((i) => i.localId));
        if (attachKey) useComposerAttachmentsStore.getState().clearMentions(attachKey);
        if (attachKey && chips.length > 0) useComposerAttachmentsStore.getState().clearChips(attachKey);
        if (stagedSwitch) {
          runConfig?.actions.applyState({
            baseAgentId: null,
            custom: false,
            provider: stagedSwitch.provider,
            model: stagedSwitch.model,
            permissionMode: stagedSwitch.permissionMode,
            autoAccept: stagedSwitch.autoAccept,
            thinkingLevel: stagedSwitch.thinkingLevel,
          });
          setStagedSwitch(null);
          setSwitchError(null);
        }
        if (result.kind === "queued") onQueued?.();
        return true;
      } catch (err) {
        if (stagedSwitch) {
          const message = err instanceof Error ? err.message : String(err);
          setSwitchError(message);
          // A gate error stages nothing: the switch is dropped, the error is toasted.
          setStagedSwitch(null);
          toast({ variant: "error", title: "Couldn't switch provider", description: message });
        } else {
          setFormError(attachmentErrorMessage(err, attachLimits));
          setFormErrorWaiting(err instanceof RpcError && err.code === "folder_busy");
        }
        return false;
      } finally {
        setSubmitting(false);
      }
    },
    [onSubmit, provider, permissionMode, autoAccept, thinkingLevel, model, providers, profileId, onQueued, attachItems, attachKey, attachLimits, chips, stagedSwitch, runConfig],
  );

  // A plain submit always hands the prompt to the daemon's queue whenBusy
  // (ADR-0021 §9) -- an idle chat starts at once under every mode, and a
  // busy one queues instead of failing on a stale "running" flag.
  const submit = useCallback(() => {
    const trimmed = draft.value.trim();
    if (!trimmed || !canSend || submitting || attachHasError) return;
    draft.clear();
    void send(trimmed, "queue").then((ok) => {
      // Restore the text if the prompt never landed, so it isn't lost.
      if (!ok) {
        draft.setValue(trimmed);
        dismissMentionRef.current(trimmed);
      }
    });
  }, [draft, canSend, submitting, attachHasError, send]);

  // The home landing hands a first prompt to this new task's composer (pending-send-store): the
  // landing's run config is applied to the toolbar first, then the ordinary submit() sends the
  // restored draft once the toolbar state has caught up -- no separate send path.
  const handoff = useRef<RunConfigState | null>(null);
  useEffect(() => {
    if (handoff.current !== null || taskId === null || chatId === null || !isDefaultChat || !canSend || !runConfig || draft.value.trim() === "") return;
    if (!usePendingSendStore.getState().peek(taskId)) return;
    const cfg = usePendingSendStore.getState().take(taskId);
    if (cfg) {
      handoff.current = cfg;
      runConfig.actions.applyState(cfg);
    }
  }, [taskId, chatId, isDefaultChat, canSend, runConfig, draft.value]);
  useEffect(() => {
    const want = handoff.current;
    if (!want || !runConfig) return;
    const s = runConfig.state;
    if (
      s.provider !== want.provider ||
      s.permissionMode !== want.permissionMode ||
      s.autoAccept !== want.autoAccept ||
      s.thinkingLevel !== want.thinkingLevel ||
      s.model !== want.model ||
      s.baseAgentId !== want.baseAgentId ||
      s.custom !== want.custom
    )
      return;
    handoff.current = null;
    submit();
  }, [runConfig, submit]);

  // Paseo's alternate-send shortcut: while a run is live, Cmd/Ctrl+Enter
  // interrupts it rather than queueing behind it.
  const sendNow = useCallback(() => {
    const trimmed = draft.value.trim();
    if (!trimmed || !canSend || submitting || attachHasError) return;
    draft.clear();
    void send(trimmed, "interrupt").then((ok) => {
      if (!ok) {
        draft.setValue(trimmed);
        dismissMentionRef.current(trimmed);
      }
    });
  }, [draft, canSend, submitting, attachHasError, send]);

  // Steer injects into the running turn. Enter stays queue; the alternate shortcut stays interrupt.
  const steerTurn = useCallback(() => {
    const trimmed = draft.value.trim();
    if (!trimmed || !canSend || submitting || attachHasError || !running || !supportsSteer) return;
    draft.clear();
    void send(trimmed, "steer").then((ok) => {
      if (!ok) {
        draft.setValue(trimmed);
        dismissMentionRef.current(trimmed);
      }
    });
  }, [draft, canSend, submitting, attachHasError, running, supportsSteer, send]);

  async function handleStop() {
    if (!runningRunId) return;
    setStopping(true);
    try {
      await onStop(runningRunId);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : String(err));
      setFormErrorWaiting(false);
    } finally {
      // Unlike the old run-card button this control outlives the run, so
      // it has to re-enable itself rather than counting on unmounting.
      setStopping(false);
    }
  }

  const inactive = !canSend || submitting;
  const mentionState = useFileMention({
    text: draft.value,
    caret,
    enabled: attachLimits !== null && supportsKind(attachLimits, "file_ref") && !inactive,
    taskId,
    onAccept: (path, next) => {
      if (attachKey) useComposerAttachmentsStore.getState().addMention(attachKey, path);
      pendingCaret.current = next.cursor;
      draft.setValue(next.text);
      setCaret(next.cursor);
    },
  });
  dismissMentionRef.current = mentionState.dismissForText;

  // `/` at the start of the text lists the commands (plugins'; built-ins first). Picking one only puts its text in the
  // draft, caret after it: nothing here sends. The `@` list and this one cannot both be open (a `/token` has no
  // whitespace before the caret, an `@token` is preceded by it or starts the text).
  const slashState = useSlashCommand({
    text: draft.value,
    caret,
    enabled: !inactive,
    onAccept: (_command, next) => {
      pendingCaret.current = next.cursor;
      draft.setValue(next.text);
      setCaret(next.cursor);
    },
  });
  const interceptKey = (e: KeyboardEvent<HTMLTextAreaElement>) => slashState.interceptKey(e) || mentionState.interceptKey(e);

  // The palette's "Insert command" entries: this composer takes the text when it is the one that last had focus.
  const insertKey = `${taskId ?? "none"}:${chatId ?? "none"}`;
  useEffect(() => useComposerInsertStore.getState().register(insertKey), [insertKey]);
  const insertRequest = useComposerInsertStore((state) => state.request);
  const appliedInsert = useRef(insertRequest?.nonce);
  useEffect(() => {
    if (!insertRequest || insertRequest.nonce === appliedInsert.current) return;
    appliedInsert.current = insertRequest.nonce;
    if (insertRequest.key !== insertKey || inactive) return;
    const current = draftRef.current.value;
    const next = current.trim() === "" ? insertRequest.text : `${current}\n\n${insertRequest.text}`;
    pendingCaret.current = next.length;
    draftRef.current.setValue(next);
    setCaret(next.length);
    textareaNode.current?.focus();
  }, [insertRequest, insertKey, inactive]);

  // The controlled value has landed: put the caret after the inserted mention.
  useLayoutEffect(() => {
    if (pendingCaret.current === null) return;
    textareaNode.current?.setSelectionRange(pendingCaret.current, pendingCaret.current);
    pendingCaret.current = null;
  }, [draft.value]);

  // GitHub entries only for kinds the daemon lists (no dead affordances); shown disabled with the reason when `gh` is missing.
  const forgeKinds = (["pr", "issue"] as const).filter((k) => supportsKind(attachLimits, k));
  const forgeMenu =
    forgeKinds.length > 0
      ? {
          kinds: [...forgeKinds],
          disabledReason: daemonForge?.cli === false ? "gh is not installed on the daemon host" : null,
          onOpen: (kind: ForgeKind) => {
            focusAfterMenu.current = "picker";
            pendingPicker.current = kind;
          },
        }
      : undefined;

  const dictation = useDictation(client, `${taskId}:${chatId}`, (text) => {
    const node = textareaNode.current;
    // The live draft: the person may have typed while the recording was transcribed.
    const value = draftRef.current.value;
    const next = insertDictation(value, text, node?.selectionStart ?? value.length, node?.selectionEnd ?? value.length);
    pendingCaret.current = next.caret;
    draftRef.current.setValue(next.value);
    setCaret(next.caret);
    node?.focus();
  });

  /** "Mention a file": puts an `@` at the caret (after a space when it would touch a word) and focuses the textarea so the popover opens. */
  function insertMentionTrigger() {
    const node = textareaNode.current;
    const value = draft.value;
    const at = Math.min(node?.selectionStart ?? value.length, value.length);
    const prefix = at > 0 && !/\s/.test(value[at - 1]!) ? " " : "";
    const next = `${value.slice(0, at)}${prefix}@${value.slice(at)}`;
    const cursor = at + prefix.length + 1;
    focusAfterMenu.current = "textarea";
    pendingCaret.current = cursor;
    draft.setValue(next);
    setCaret(cursor);
  }

  function handleKeyDown(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && !e.shiftKey) {
      // isSubmitKey ignores modifier-held Enters, so this is the one
      // handler for them -- interrupt while running, plain submit idle.
      e.preventDefault();
      if (running) sendNow();
      else submit();
      return;
    }
    if (e.key === "Escape" && running && connected) {
      e.preventDefault();
      void handleStop();
      return;
    }
    // AC7 of (removed 2026-12-09, see git history), ported from Paseo's
    // Shift+Tab mode cycle (composer/agent-controls/mode.ts): cycles the
    // same permission mode the toolbar's own Select controls, so the
    // Select re-rendering with the new value *is* the visible feedback --
    // no separate indicator to keep in sync.
    if (e.key === "Tab" && e.shiftKey && !inactive) {
      const next = liveRun
        ? resolveNextPermissionMode(liveRun.modes, liveRun.mode)
        : resolveNextPermissionMode(runConfig?.meta.modes ?? [], runConfig?.meta.effectiveMode ?? "");
      if (next) {
        e.preventDefault();
        if (liveRun) liveRun.onChange({ modeId: next }).catch(() => {});
        else runConfig?.actions.setPermissionMode(next);
      }
    }
  }

  /** A pasted file (a screenshot, a copied file) becomes a pill; a plain-text paste is left to the textarea. */
  function handlePaste(e: ClipboardEvent<HTMLTextAreaElement>) {
    if (!attachLimits) return;
    const fromItems = Array.from(e.clipboardData.items ?? [])
      .filter((i) => i.kind === "file")
      .map((i) => i.getAsFile())
      .filter((f): f is File => f !== null);
    const files = e.clipboardData.files.length > 0 ? Array.from(e.clipboardData.files) : fromItems;
    if (files.length === 0) return;
    e.preventDefault();
    attach.add(files);
  }

  function handleFormSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    submit();
  }

  const hasText = draft.value.trim() !== "";
  const noImageProvider = providers.find((p) => p.id === provider);
  const showImageHint = attachLimits !== null && noImageProvider?.images === "no" && attachItems.some((i) => i.kind === "image");

  return (
    <form ref={formRef} onSubmit={handleFormSubmit} data-testid="composer" className="mx-auto flex w-full max-w-3xl @[1100px]/chat:max-w-4xl shrink-0 flex-col gap-2 px-4 pb-3 pt-2">
      <QueuedPrompts items={queuedItems} onCancel={onCancelQueued} />
      <AmbientQuotaNotice provider={provider} />

      {/*
       * The input card (Item 5): one rounded surface whose top is the
       * textarea and whose bottom edge is the toolbar, with no divider
       * between them (ZCode). The card carries the border/focus ring; the
       * textarea and toolbar controls inside are chrome-less, which is why
       * the selects are aria-labelled rather than sitting under visible
       * <label> text.
       *
       * `rounded-2xl`/`bg-input`/`border-input-border` (reference-visual-parity
       * P3): the main chat input shell is one of DESIGN.md's three
       * approved `rounded-2xl` exceptions, and a visible resting border
       * (not just on focus) is ZCode's own "calm and integrated, not
       * glowing by default" input philosophy.
       */}
      <div
        data-testid="composer-card"
        className={cn(
          COMPOSER_CARD_CLASS,
          dropActive && "border-input-border-focused",
        )}
      >
        {mentionState.open && (
          <FileMentionPopover
            rows={mentionState.rows}
            activeIndex={mentionState.activeIndex}
            loading={mentionState.loading}
            onPick={mentionState.pick}
            onHover={mentionState.setActive}
          />
        )}
        {slashState.open && <SlashCommandPopover rows={slashState.rows} activeIndex={slashState.activeIndex} onPick={slashState.pick} onHover={slashState.setActive} status={slashState.rpcStatus} />}
        <ContextChipTray chips={chips} onRemove={(id) => attachKey && useComposerAttachmentsStore.getState().removeChip(attachKey, id)} />
        {attachLimits && <AttachmentTray items={attachItems} onRemove={attach.remove} />}
        {showImageHint && (
          <p data-testid="attachment-image-hint" className="px-4 pt-2 text-ui-xs text-foreground-muted">
            {noImageProvider?.label ?? noImageProvider?.id} can&apos;t view images; the file path is sent instead
          </p>
        )}
        <DictationStatus dictation={dictation} />
        <PromptTextarea
          ref={setTextareaNode}
          label="Prompt"
          rows={2}
          value={draft.value}
          onChange={draft.setValue}
          onSubmit={submit}
          onKeyDown={handleKeyDown}
          interceptKey={interceptKey}
          onCaret={setCaret}
          textareaProps={slashState.open ? slashState.textareaProps : mentionState.textareaProps}
          onFocus={() => {
            useComposerInsertStore.getState().setTarget(insertKey);
          }}
          onPaste={handlePaste}
          placeholder={composerPlaceholder({ connected, hasTask: taskId !== null, running })}
          disabled={inactive}
          className="rounded-none border-0 bg-transparent px-4 pb-1 pt-3.5 focus-visible:border-transparent focus-visible:ring-0"
        />

        {formError && (
          <p
            role={formErrorWaiting ? "status" : "alert"}
            data-testid={formErrorWaiting ? "queue-waiting-for" : undefined}
            className={`px-4 pb-1 text-ui-sm ${formErrorWaiting ? "text-foreground-muted" : "text-destructive"}`}
          >
            {formError}
          </p>
        )}
        {stagedSwitch && (
          <div data-testid="composer-staged-switch" className="mx-3 mb-1 flex flex-wrap items-center gap-x-2 gap-y-1 rounded-lg border border-input-border bg-surface-muted/40 px-2.5 py-1.5 text-ui-sm sm:px-3 sm:py-2">
            <span className="font-medium text-foreground">Next turn:</span>
            <span className="min-w-0 flex-1 text-foreground-muted">
              {providers.find((p) => p.id === stagedSwitch.provider)?.label ?? stagedSwitch.provider}
              {stagedSwitch.model ? ` / ${stagedSwitch.model}` : ""}
              {stagedSwitch.permissionMode ? ` · ${stagedSwitch.permissionMode}` : ""}
              {stagedSwitch.thinkingLevel ? ` · ${stagedSwitch.thinkingLevel}` : ""}
            </span>
            <Button type="button" variant="ghost" size="sm" className="h-7 shrink-0 px-2 text-ui-xs" data-testid="composer-switch-cancel" onClick={() => { setStagedSwitch(null); setSwitchError(null); }}>Cancel</Button>
            {switchError && <span role="alert" data-testid="composer-switch-error" className="w-full text-ui-xs text-destructive">{switchError}</span>}
          </div>
        )}

        {/*
         * The run-config toolbar (run-config IA): one compound component
         * whose parts share a single context, replacing the four
         * independent Selects that each carried their own state here.
         */}
        <RunConfigToolbar
          taskId={taskId}
          chatId={chatId}
          isDefaultChat={isDefaultChat}
          boundProvider={boundProvider}
          stagedSwitch={stagedView}
          onSwitchProvider={boundProvider ? pickSwitch : undefined}
          profiles={profiles}
          providers={providers}
          providersLoading={!!client && !providersSettled}
          disabled={inactive}
          liveRun={liveRun}
          providerHealth={providerHealth.health}
          onPickerOpen={providerHealth.ensure}
          workspaceId={workspaceId}
          focusScopeRef={formRef}
          onChange={(value) => {
            setRunConfig(value);
            onRunConfigChange?.(value.state);
          }}
        >
          <div
            ref={toolbarRef}
            tabIndex={-1}
            data-testid="composer-toolbar-row"
            className={cn("flex flex-wrap items-center px-2 pb-2 pt-1 focus-visible:ring-3 focus-visible:ring-ring/50 rounded-xl", COMPOSER_TOOLBAR_GAP_CLASS)}
          >
            {attachLimits && (
              <>
                <input
                  ref={fileInput}
                  type="file"
                  multiple
                  hidden
                  tabIndex={-1}
                  aria-hidden
                  data-testid="composer-attach-input"
                  onChange={(e) => {
                    attach.add(Array.from(e.target.files ?? []));
                    // Picking the same file twice must fire change again.
                    e.target.value = "";
                  }}
                />
                <Popover open={forgePicker !== null} onOpenChange={(open) => !open && setForgePicker(null)}>
                  <PopoverAnchor asChild>
                    <span className="inline-flex">
                      <AttachMenu
                        disabled={inactive}
                        onPickFiles={() => fileInput.current?.click()}
                        onMention={supportsKind(attachLimits, "file_ref") ? insertMentionTrigger : undefined}
                        forge={forgeMenu}
                        onCloseAutoFocus={(e) => {
                          // Focus goes where the chosen entry wants it (the textarea, or the picker's field), not back to the button.
                          if (focusAfterMenu.current === "textarea") textareaNode.current?.focus();
                          if (focusAfterMenu.current) e.preventDefault();
                          focusAfterMenu.current = null;
                          if (pendingPicker.current) {
                            const kind = pendingPicker.current;
                            pendingPicker.current = null;
                            // The menu closes without an exit animation (attach-menu.tsx), so by now it is gone: the
                            // picker appears on the same frame, with no fade-in either, so nothing shows between them.
                            setForgePicker(kind);
                          }
                        }}
                      />
                    </span>
                  </PopoverAnchor>
                  {/* `absolute bottom-0 left-0`: the popper wrapper measures a zero-height box sitting on the anchor, and this card
                      grows upward out of it. The card's height changes after it opens (Searching… → rows, every new query), and
                      the popper repositions one frame after a resize, so a measured card sat ~105 px low for that frame. The
                      same bottom-anchoring paseo's Combobox uses for `top-start` (refs/paseo components/ui/combobox.tsx). `origin-bottom-left`:
                      Radix's origin variable is measured from the zero-height wrapper, which would scale the exit about the top edge. */}
                  <PopoverContent side="top" align="start" className="absolute bottom-0 left-0 origin-bottom-left w-96 max-w-[calc(100vw-2rem)] rounded-lg bg-menu p-0 data-[state=open]:animate-none!">
                    {pickerKind && taskId !== null && (
                      <ForgePicker
                        kind={pickerKind}
                        scope={{ taskId }}
                        limits={attachLimits}
                        onPick={(item, repo) => {
                          attach.addForgeRef({ kind: pickerKind, forge: "github", number: item.number, repo, title: item.title, url: item.url });
                          setForgePicker(null);
                          textareaNode.current?.focus();
                        }}
                      />
                    )}
                  </PopoverContent>
                </Popover>
              </>
            )}
            {/* Below sm the chips take their own full-width row above attach and send (order-first); from sm up it is one row. */}
            <div className={cn("flex flex-wrap items-center max-sm:order-first max-sm:w-full", COMPOSER_TOOLBAR_GAP_CLASS)}>
              <RunConfigToolbar.ModelPicker showLabel />
              <RunConfigToolbar.Thinking showLabel />
              <RunConfigToolbar.Mode showLabel />
            </div>
            {configOptions && (
              <RunConfigOptions
                options={configOptions.options}
                error={configOptions.error}
                onSetOption={configOptions.onSetOption}
                omitMode={liveRun != null && liveRun.modes.length > 1}
              />
            )}
            <div className="ml-auto flex items-center gap-1">
              <DictationButton dictation={dictation} disabled={inactive} />
              {running && hasText && supportsSteer && (
                <Button
                  type="button"
                  variant="outline"
                  className="h-11 rounded-full px-3 text-ui-sm md:h-8"
                  disabled={inactive}
                  aria-label="Steer"
                  data-testid="chat-steer-button"
                  title="Steer the running turn"
                  onClick={steerTurn}
                >
                  Steer
                </Button>
              )}
              {running && hasText && (
                <Button
                  type="button"
                  variant="outline"
                  className={COMPOSER_ACTION_BUTTON_CLASS}
                  disabled={inactive}
                  aria-label="Send now"
                  data-testid="chat-send-now-button"
                  title="Interrupt the running turn and send now (⌘/Ctrl+Enter)"
                  onClick={sendNow}
                >
                  <Icons.sendNow aria-hidden />
                </Button>
              )}
              {running && (
                <Button
                  type="button"
                  variant="execute"
                  className={COMPOSER_ACTION_BUTTON_CLASS}
                  disabled={stopping || !connected}
                  aria-label={stopping ? "Stopping…" : "Stop"}
                  title="Stop the running turn (Esc)"
                  data-testid="chat-stop-button"
                  onClick={handleStop}
                >
                  <Icons.stop aria-hidden className="fill-current" />
                </Button>
              )}
              <Button
                type="submit"
                variant={running ? "default" : "execute"}
                className={COMPOSER_ACTION_BUTTON_CLASS}
                disabled={inactive || !hasText || attachHasError}
                aria-label={running ? "Queue" : "Send"}
                title={running ? "Queue this prompt — it sends when the run finishes (Enter)" : "Send (Enter)"}
                data-testid="chat-send-button"
              >
                <Icons.send aria-hidden />
              </Button>
            </div>
          </div>
        </RunConfigToolbar>
      </div>

      {/*
       * The run-state line (chat-surface-ui decision 1): the one place a
       * live run's state shows, anchored directly under the card so it
       * stays on screen while the transcript scrolls. The diff stat, PR
       * and conflicts chips share the row -- real data only, nothing when
       * none applies.
       */}
      <ComposerStatusChips
        running={running}
        reconnecting={running && !connected}
        startedAt={runStartedAt}
        waiting={waitingOnUser}
        git={git}
        onOpenDiff={onOpenDiff}
        otherRunningChat={otherRunningChat}
        onJumpToChat={onJumpToChat}
        extra={statusExtra}
      />
    </form>
  );
}
