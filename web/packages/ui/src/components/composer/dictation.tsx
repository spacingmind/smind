import { useCallback, useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/form-error";
import { InlineSpinner } from "@/components/ui/inline-spinner";
import { useToolsList } from "@/hooks/use-tools";
import { fileToBase64 } from "@/lib/attachments/encode";
import { COMPOSER_ACTION_BUTTON_CLASS } from "@/lib/composer-shell";
import { daemonSentence } from "@/lib/daemon-sentence";
import { Icons } from "@/lib/icons";
import type { WsClientLike } from "@/lib/ws-client";

/** `speech.status` / `speech.configure`. */
export interface SpeechStatus {
  endpoint: string;
  model: string;
  language: string;
  keySet: boolean;
  fingerprint?: string;
  maxAudioBytes: number;
}

export type DictationPhase = "idle" | "starting" | "recording" | "transcribing";

const NO_MICROPHONE = "The microphone is not available here. In a browser it needs https or localhost.";
export const DICTATION_NOT_SET_UP = "To dictate, set a transcription endpoint in Settings > Tools.";

/** Puts spoken text over the selection, with a space where it would otherwise touch a word. */
export function insertDictation(value: string, text: string, start: number, end: number) {
  const before = value.slice(0, Math.min(start, value.length));
  const after = value.slice(Math.min(end, value.length));
  const lead = before !== "" && !/\s$/.test(before) ? " " : "";
  const trail = after !== "" && !/^[\s.,;:!?)]/.test(after) ? " " : "";
  const head = `${before}${lead}${text}`;
  return { value: `${head}${trail}${after}`, caret: head.length };
}

/**
 * Record, transcribe through the daemon, hand the text back. It never sends a prompt. `scope` names the draft the text
 * is for: when it changes, or the composer goes away, the recording is dropped.
 */
export function useDictation(client: WsClientLike | null, scope: string, onText: (text: string) => void) {
  // Not useToolSetOn: that reads "on" when the daemon cannot say, which would offer a microphone that cannot work.
  const enabled = useToolsList().data?.sets?.find((s) => s.id === "dictation")?.enabled === true;
  const [phase, setPhase] = useState<DictationPhase>("idle");
  const [error, setError] = useState<string | null>(null);
  // Bumped on cancel: every step of an older session then does nothing.
  const session = useRef(0);
  const recorder = useRef<MediaRecorder | null>(null);
  const deliver = useRef(onText);
  deliver.current = onText;

  const release = useCallback(() => {
    const r = recorder.current;
    recorder.current = null;
    if (!r) return;
    if (r.state !== "inactive") r.stop();
    for (const track of r.stream.getTracks()) track.stop();
  }, []);

  const cancel = useCallback(() => {
    session.current += 1;
    release();
    setPhase("idle");
  }, [release]);

  useEffect(() => {
    setError(null);
    return cancel;
  }, [scope, enabled, cancel]);

  useEffect(() => {
    if (phase === "idle") return;
    // Capture on window, so Escape cancels the dictation and does not also stop the running turn.
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      e.stopPropagation();
      cancel();
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [phase, cancel]);

  const start = useCallback(async () => {
    if (!client) return;
    const mine = ++session.current;
    const stale = () => session.current !== mine;
    const fail = (message: string) => {
      release();
      setError(message);
      setPhase("idle");
    };
    setError(null);
    setPhase("starting");
    let status: SpeechStatus;
    try {
      status = await client.call<SpeechStatus>("speech.status", {});
    } catch (err) {
      if (!stale()) fail(daemonSentence(err instanceof Error ? err.message : String(err)));
      return;
    }
    if (stale()) return;
    if (!status.endpoint) return fail(DICTATION_NOT_SET_UP);
    if (!navigator.mediaDevices?.getUserMedia || typeof MediaRecorder === "undefined") {
      return fail(NO_MICROPHONE);
    }
    let stream: MediaStream;
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: true });
    } catch {
      if (!stale()) fail(NO_MICROPHONE);
      return;
    }
    if (stale()) {
      for (const track of stream.getTracks()) track.stop();
      return;
    }
    const r = new MediaRecorder(stream, { audioBitsPerSecond: 32_000 });
    const chunks: Blob[] = [];
    let size = 0;
    r.ondataavailable = (e) => {
      chunks.push(e.data);
      size += e.data.size;
      // Stop while the recording still fits in one message to the daemon.
      if (size > status.maxAudioBytes * 0.9 && r.state === "recording") r.stop();
    };
    r.onstop = async () => {
      for (const track of stream.getTracks()) track.stop();
      if (stale()) return;
      recorder.current = null;
      setPhase("transcribing");
      try {
        const clip = new Blob(chunks, { type: r.mimeType });
        if (clip.size === 0) return fail("Nothing was recorded.");
        if (clip.size > status.maxAudioBytes) return fail("The recording is too long.");
        const audio = await fileToBase64(clip);
        if (stale()) return;
        const { text } = await client.call<{ text: string }>("speech.transcribe", { audio, mimeType: clip.type });
        if (stale()) return;
        setPhase("idle");
        if (text) deliver.current(text);
        else setError("No speech was heard.");
      } catch (err) {
        if (!stale()) fail(daemonSentence(err instanceof Error ? err.message : String(err)));
      }
    };
    recorder.current = r;
    r.start(1000);
    setPhase("recording");
  }, [client, release]);

  const toggle = useCallback(() => {
    if (phase === "idle") void start();
    else if (phase === "recording" && recorder.current?.state === "recording") recorder.current.stop();
  }, [phase, start]);

  return { enabled, phase, error, toggle };
}

export type Dictation = ReturnType<typeof useDictation>;

export function DictationButton({ dictation, disabled }: { dictation: Dictation; disabled: boolean }) {
  const { enabled, phase, toggle } = dictation;
  if (!enabled) return null;
  const recording = phase === "recording";
  const label = recording ? "Stop recording" : "Dictate";
  return (
    <Button
      type="button"
      variant={recording ? "execute" : "ghost"}
      className={COMPOSER_ACTION_BUTTON_CLASS}
      disabled={disabled || phase === "starting" || phase === "transcribing"}
      aria-label={label}
      aria-pressed={recording}
      title={recording ? "Stop recording (Esc cancels)" : label}
      data-testid="chat-dictate-button"
      onClick={toggle}
    >
      {recording ? <Icons.stop aria-hidden className="fill-current" /> : <Icons.dictate aria-hidden />}
    </Button>
  );
}

export function DictationStatus({ dictation }: { dictation: Dictation }) {
  const { enabled, phase, error } = dictation;
  if (!enabled) return null;
  return (
    <>
      {phase === "recording" && (
        <p role="status" data-testid="dictation-status" className="px-4 pt-2 text-ui-sm text-foreground-muted">
          Recording… press the button again to stop, or Esc to cancel.
        </p>
      )}
      {phase === "transcribing" && <InlineSpinner label="Transcribing… Esc cancels." className="px-4 pt-2 text-ui-sm" />}
      {phase === "idle" && <FormError message={error} testId="dictation-error" size="sm" className="px-4 pt-2" />}
    </>
  );
}
