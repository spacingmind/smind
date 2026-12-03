import { useEffect, useRef, useState } from "react";

import { useAppearanceAccessibility } from "@/hooks/use-appearance-accessibility";
import { useCelebrateFinishedWork } from "@/hooks/use-celebrate-finished-work";
import type { RunStatusValue } from "@/lib/types";

/** How long the check stays in the header: the 500 ms draw, then a short rest. */
export const FINISHED_FEEDBACK_MS = 1200;

interface Observed {
  taskId: number;
  runState: RunStatusValue | undefined;
  merged: boolean;
}

/**
 * The opt-in "done" feedback (the Celebrate finished work switch, ADR-0064 queue): true for about 1.2 seconds right after the
 * VIEWED task's latest run goes from running to done, or its pull request goes to merged. It only ever reacts to a transition it
 * sees: opening a task that is already done, switching tasks and the first render show nothing. It stays false when the preference
 * is off (the default) or when the system asks for reduced motion; the status text and badge always change regardless.
 */
export function useFinishedFeedback({
  taskId,
  runState,
  merged,
}: {
  taskId: number | null;
  runState: RunStatusValue | undefined;
  merged: boolean;
}): boolean {
  const { enabled } = useCelebrateFinishedWork();
  const { reducedMotion } = useAppearanceAccessibility();
  const enabledRef = useRef(enabled);
  enabledRef.current = enabled;
  const reducedMotionRef = useRef(reducedMotion);
  reducedMotionRef.current = reducedMotion;
  const previous = useRef<Observed | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [showing, setShowing] = useState(false);

  useEffect(() => {
    if (taskId === null) {
      previous.current = null;
      return;
    }
    const before = previous.current;
    previous.current = { taskId, runState, merged };
    if (before === null || before.taskId !== taskId) {
      // First observation of this task: remember it, show nothing.
      if (timer.current) clearTimeout(timer.current);
      timer.current = null;
      setShowing(false);
      return;
    }
    const finished = (before.runState === "running" && runState === "done") || (!before.merged && merged);
    if (!finished || !enabledRef.current || reducedMotionRef.current) return;
    setShowing(true);
    if (timer.current) clearTimeout(timer.current);
    timer.current = setTimeout(() => {
      timer.current = null;
      setShowing(false);
    }, FINISHED_FEEDBACK_MS);
  }, [taskId, runState, merged]);

  useEffect(
    () => () => {
      if (timer.current) clearTimeout(timer.current);
    },
    [],
  );

  return showing;
}
