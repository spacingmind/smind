import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { FINISHED_FEEDBACK_MS, useFinishedFeedback } from "./use-finished-feedback";
import { useCelebrateFinishedWork } from "./use-celebrate-finished-work";
import { useMotionPreferenceStore } from "@/stores/motion-preference-store";
import { reloadAllPreferenceStores } from "@/stores/create-preference-store";
import type { RunStatusValue } from "@/lib/types";

function setReducedMotion(reduce: boolean) {
  window.matchMedia = ((query: string) => ({
    matches: reduce && query.includes("prefers-reduced-motion"),
    media: query,
    addEventListener() {},
    removeEventListener() {},
    addListener() {},
    removeListener() {},
    dispatchEvent: () => false,
    onchange: null,
  })) as unknown as typeof window.matchMedia;
}

function setup(enabled: boolean, reduce = false) {
  setReducedMotion(reduce);
  const pref = renderHook(() => useCelebrateFinishedWork());
  act(() => pref.result.current.setEnabled(enabled));
  const props = { taskId: 1 as number | null, runState: "running" as RunStatusValue | undefined, merged: false };
  const hook = renderHook((p: typeof props) => useFinishedFeedback(p), { initialProps: props });
  return { hook, props, pref };
}

describe("useFinishedFeedback", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    window.localStorage.clear();
    reloadAllPreferenceStores();
  });
  afterEach(() => {
    vi.useRealTimers();
    window.localStorage.clear();
    reloadAllPreferenceStores();
  });

  it("finished_feedback_fires_once_on_done_when_on", () => {
    const { hook, props } = setup(true);
    expect(hook.result.current).toBe(false);
    hook.rerender({ ...props, runState: "done" });
    expect(hook.result.current).toBe(true);
    act(() => void vi.advanceTimersByTime(FINISHED_FEEDBACK_MS + 10));
    expect(hook.result.current).toBe(false);
    // The same state again, or an unrelated re-render, does not fire again.
    hook.rerender({ ...props, runState: "done" });
    expect(hook.result.current).toBe(false);
    // A merged PR fires too.
    hook.rerender({ ...props, runState: "done", merged: true });
    expect(hook.result.current).toBe(true);
    // Opening an already finished task, or switching tasks, shows nothing.
    act(() => void vi.advanceTimersByTime(FINISHED_FEEDBACK_MS + 10));
    hook.rerender({ taskId: 2, runState: "done", merged: true });
    expect(hook.result.current).toBe(false);
  });

  it("finished_feedback_is_silent_when_off_or_reduced_motion", () => {
    const off = setup(false);
    off.hook.rerender({ ...off.props, runState: "done" });
    off.hook.rerender({ ...off.props, runState: "done", merged: true });
    expect(off.hook.result.current).toBe(false);

    const reduced = setup(true, true);
    reduced.hook.rerender({ ...reduced.props, runState: "done" });
    reduced.hook.rerender({ ...reduced.props, runState: "done", merged: true });
    expect(reduced.hook.result.current).toBe(false);
  });

  it("appearance_celebrate_respects_preference", () => {
    setReducedMotion(false);
    const pref = renderHook(() => useCelebrateFinishedWork());
    act(() => pref.result.current.setEnabled(true));
    const props = { taskId: 1 as number | null, runState: "running" as RunStatusValue | undefined, merged: false };
    const hook = renderHook((p: typeof props) => useFinishedFeedback(p), { initialProps: props });

    act(() => useMotionPreferenceStore.getState().set("reduce"));
    hook.rerender({ ...props, runState: "done" });
    expect(hook.result.current).toBe(false);

    act(() => useMotionPreferenceStore.getState().set("no-preference"));
    hook.rerender({ ...props, runState: "running" });
    hook.rerender({ ...props, runState: "done" });
    expect(hook.result.current).toBe(true);
  });
});
