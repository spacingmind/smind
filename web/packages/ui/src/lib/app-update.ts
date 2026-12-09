import { useCallback, useEffect, useReducer, useRef, useState } from "react";

import { toast } from "@/components/ui/toast";
import { desktop, isDesktop, type AppUpdateCheck, type AppUpdateProgress } from "@/lib/platform";
import { isTaskWindow } from "@/lib/task-window";

/** The `available` variant of `AppUpdateCheck`, the only one the UI ever shows. */
export interface AppUpdateInfo {
  version: string;
  currentVersion: string;
  notes: string | null;
  date: string | null;
}

/**
 * ADR-0023 U4: idle -> prompt (user confirms before anything is downloaded)
 * -> downloading (progress events) -> installing; an install failure returns
 * to prompt with the error inline, so Update can be retried.
 */
export type AppUpdateState =
  /** `available` is an update the user has not acted on (dismissed with Later): the header badge's source, and what `reopen` prompts with. */
  | { stage: "idle"; available?: AppUpdateInfo }
  | { stage: "prompt"; info: AppUpdateInfo; error: string | null }
  | { stage: "downloading"; info: AppUpdateInfo; progress: AppUpdateProgress }
  | { stage: "installing"; info: AppUpdateInfo };

/** Check status for inline surfaces such as Settings -> About. */
export type AppUpdateCheckStatus =
  | { status: "idle" }
  | { status: "checking" }
  | { status: "upToDate"; currentVersion: string }
  | { status: "available"; info: AppUpdateInfo }
  | { status: "unsupported" }
  | { status: "error"; message: string };

export type AppUpdateAction =
  | { type: "checkResult"; check: AppUpdateCheck; manual: boolean; dismissed: ReadonlySet<string>; openPrompt?: boolean }
  | { type: "dismiss" }
  | { type: "reopen" }
  | { type: "confirm" }
  | { type: "progress"; progress: AppUpdateProgress }
  | { type: "installError"; message: string };

export const initialAppUpdateState: AppUpdateState = { stage: "idle" };

export function appUpdateReducer(state: AppUpdateState, action: AppUpdateAction): AppUpdateState {
  switch (action.type) {
    case "checkResult": {
      // Never yank an in-flight download out from under the user.
      if (state.stage === "downloading" || state.stage === "installing") return state;
      if (action.check.kind !== "available") return { stage: "idle" };
      const info: AppUpdateInfo = {
        version: action.check.version,
        currentVersion: action.check.currentVersion,
        notes: action.check.notes,
        date: action.check.date,
      };
      // Inline checks (Settings -> About) surface "Update available" with an Update button rather than popping the dialog immediately.
      if (action.openPrompt === false) return { stage: "idle", available: info };
      // A version dismissed this session isn't re-prompted by the launch
      // check (the header badge still offers it); a manual check always asks again.
      if (!action.manual && action.dismissed.has(action.check.version)) return { stage: "idle", available: info };
      return { stage: "prompt", info, error: null };
    }
    case "dismiss":
      // Later keeps the update for the badge. Dismissing mid-download only hides
      // the dialog (the install carries on), so there is nothing to offer again.
      if (state.stage === "prompt") return { stage: "idle", available: state.info };
      return state.stage === "idle" ? state : { stage: "idle" };
    case "reopen":
      return state.stage === "idle" && state.available ? { stage: "prompt", info: state.available, error: null } : state;
    case "confirm": {
      if (state.stage !== "prompt") return state;
      return {
        stage: "downloading",
        info: state.info,
        progress: { stage: "downloading", downloaded: 0, total: null },
      };
    }
    case "progress": {
      if (state.stage !== "downloading" && state.stage !== "installing") return state;
      if (action.progress.stage === "installing") return { stage: "installing", info: state.info };
      return { stage: "downloading", info: state.info, progress: action.progress };
    }
    case "installError": {
      if (state.stage === "idle" || state.stage === "prompt") return state;
      return { stage: "prompt", info: state.info, error: action.message };
    }
  }
}

/** What `useAppUpdate` returns: the dialog and the header badge share one instance (the launch check must run once). */
export type AppUpdateController = ReturnType<typeof useAppUpdate>;

/** The update the badge offers: one waiting for a decision (prompt, or dismissed with Later). Null while downloading/installing or when there is none. */
export function pendingUpdate(state: AppUpdateState): AppUpdateInfo | null {
  if (state.stage === "prompt") return state.info;
  if (state.stage === "idle") return state.available ?? null;
  return null;
}

/**
 * Owns the update flow's effects: one background launch check (errors
 * swallowed, unsupported/upToDate silent), the Check for Updates… menu
 * event (toasts on up-to-date/error, always re-prompts on available),
 * install progress events, and the confirm/dismiss actions the dialog calls.
 */
export function useAppUpdate() {
  // A task window has no updater permission (ADR-0013 amendment): it never checks, listens or installs.
  const updatesActive = isDesktop && !isTaskWindow;
  const [state, dispatch] = useReducer(appUpdateReducer, initialAppUpdateState);
  const [checkStatus, setCheckStatus] = useState<AppUpdateCheckStatus>({ status: "idle" });
  const dismissedRef = useRef<Set<string>>(new Set());
  // A ref, not effect deps: the launch check runs exactly once per session,
  // including across a StrictMode remount.
  const launchedRef = useRef(false);
  const stateRef = useRef(state);
  stateRef.current = state;

  const runCheck = useCallback((manual: boolean, opts?: { openPrompt?: boolean }) => {
    const openPrompt = opts?.openPrompt ?? true;
    if (manual) setCheckStatus({ status: "checking" });
    desktop
      .appUpdateCheck()
      .then((check) => {
        if (check.kind === "upToDate") {
          setCheckStatus({ status: "upToDate", currentVersion: check.currentVersion });
          if (manual && openPrompt) {
            toast({ variant: "success", title: `sMind is up to date (v${check.currentVersion})` });
          }
        } else if (check.kind === "available") {
          setCheckStatus({
            status: "available",
            info: {
              version: check.version,
              currentVersion: check.currentVersion,
              notes: check.notes,
              date: check.date,
            },
          });
        } else if (check.kind === "unsupported") {
          setCheckStatus({ status: "unsupported" });
        }
        dispatch({ type: "checkResult", check, manual, dismissed: dismissedRef.current, openPrompt });
      })
      .catch((err: unknown) => {
        const message = err instanceof Error ? err.message : String(err);
        // Being offline at launch is normal; only a manual check surfaces it.
        if (manual) {
          setCheckStatus({ status: "error", message });
          if (openPrompt) {
            toast({ variant: "error", title: "Update check failed", description: message });
          }
        } else {
          console.debug("launch update check failed", err);
        }
      });
  }, []);

  const checkForUpdates = useCallback(() => {
    if (!updatesActive) return;
    runCheck(true, { openPrompt: false });
  }, [runCheck, updatesActive]);

  useEffect(() => {
    if (!updatesActive || launchedRef.current) return;
    launchedRef.current = true;
    runCheck(false);
  }, [runCheck]);

  useEffect(() => {
    if (!updatesActive) return;
    return desktop.onAppUpdateCheckRequested(() => runCheck(true));
  }, [runCheck]);

  useEffect(() => {
    if (!updatesActive) return;
    return desktop.onAppUpdateProgress((progress) => dispatch({ type: "progress", progress }));
  }, []);

  const confirm = useCallback(() => {
    if (!updatesActive) return;
    dispatch({ type: "confirm" });
    desktop
      .appUpdateInstall()
      .catch((err: unknown) => {
        const message = err instanceof Error ? err.message : String(err);
        dispatch({ type: "installError", message });
        toast({ variant: "error", title: "Update failed", description: message });
      });
  }, []);

  const dismiss = useCallback(() => {
    if (stateRef.current.stage !== "idle") dismissedRef.current.add(stateRef.current.info.version);
    dispatch({ type: "dismiss" });
  }, []);

  const reopen = useCallback(() => dispatch({ type: "reopen" }), []);

  return { state, checkStatus, checkForUpdates, confirm, dismiss, reopen };
}
