import { useCallback, useEffect, useRef, useState } from "react";

import { compareVersions, type VersionComparison } from "@/lib/daemon-version";
import { CONNECTION_CHANGED_EVENT } from "@/lib/local-paths";
import { desktop, isDesktop, type Connection, type ConnectionVersionInfo } from "@/lib/platform";
import type { WsClient } from "@/lib/ws-client";

/** How long a connected daemon gets to answer `daemon.info` before it counts as predating the method. */
const DAEMON_INFO_TIMEOUT_MS = 4000;

/** What `daemon.info` returns that version surfaces read. */
export interface DaemonReport {
  version: string;
  commit?: string;
  managedBy?: string;
}

export interface ConnectedDaemonVersion {
  current: Connection | null;
  info: ConnectionVersionInfo | null;
  managed: boolean;
  appVersion: string | null;
  daemonVersion: string | null;
  managedBy: string | null;
  comparison: VersionComparison;
  versionUnknown: boolean;
  actionable: boolean;
  refresh: () => void;
}

/**
 * Shared version + skew reader behind DesktopDaemonBanner and Settings -> About.
 *
 * On desktop: probes `connectionVersion` for the current connection (and
 * `daemonStatus` on local connections to learn whether the app manages it),
 * falling back to `daemon.info` over the live WS connection when `/healthz`
 * is out of reach (relay/tunnel). On web: reads `daemon.info` directly.
 */
export function useConnectedDaemonVersion(client: WsClient | null = null): ConnectedDaemonVersion {
  const [current, setCurrent] = useState<Connection | null>(null);
  const [info, setInfo] = useState<ConnectionVersionInfo | null>(null);
  const [managed, setManaged] = useState(false);
  /** What `daemon.info` said when `/healthz` could not tell us (relay or web); "unsupported" = daemon predates the method. */
  const [reported, setReported] = useState<DaemonReport | "unsupported" | null>(null);
  const refreshSeq = useRef(0);

  const refresh = useCallback(() => {
    if (!isDesktop) return;
    const seq = ++refreshSeq.current;
    desktop
      .getCurrentConnection()
      .then(async (c) => {
        const versionInfo = await desktop.connectionVersion(c.id);
        // Learn whether the app manages the daemon *before* publishing any of
        // it: published piecemeal, a managed local daemon would flash the
        // copy-this-command notice until its status arrived.
        const isManaged = c.kind === "local" ? (await desktop.daemonStatus()).managedState === "managed" : false;
        if (seq !== refreshSeq.current) return;
        setCurrent(c);
        setInfo(versionInfo);
        setManaged(isManaged);
      })
      .catch(() => {
        // Best-effort: version lookup is informational, never load-bearing.
      });
  }, []);

  useEffect(() => {
    refresh();
  }, [refresh]);

  useEffect(() => {
    if (!isDesktop) return;
    const onChanged = () => {
      setReported(null);
      refresh();
    };
    window.addEventListener(CONNECTION_CHANGED_EVENT, onChanged);
    return () => window.removeEventListener(CONNECTION_CHANGED_EVENT, onChanged);
  }, [refresh]);

  // On desktop, ask `daemon.info` only when `/healthz` produced no version (relay/tunnel);
  // on web, `daemon.info` is the only source for the connected daemon's version.
  const needsReport = isDesktop ? info !== null && info.daemonVersion === null : true;
  useEffect(() => {
    if (!needsReport || !client) return;
    let cancelled = false;
    const timer = setTimeout(() => {
      if (!cancelled) setReported((prev) => prev ?? "unsupported");
    }, DAEMON_INFO_TIMEOUT_MS);
    client
      .call<DaemonReport>("daemon.info")
      .then((r) => {
        if (!cancelled) setReported(r);
      })
      .catch((err: unknown) => {
        if (!cancelled && err instanceof Error && /method not found/i.test(err.message)) {
          setReported("unsupported");
        }
      });
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [needsReport, client, current?.id]);

  const appVersion = isDesktop ? (info?.appVersion ?? null) : null;
  const daemonVersion = info?.daemonVersion ?? (reported && reported !== "unsupported" ? (reported.version ?? null) : null);
  const managedBy = info?.managedBy ?? (reported && reported !== "unsupported" ? (reported.managedBy ?? null) : null);
  const comparison: VersionComparison =
    !isDesktop || info === null
      ? "unknown"
      : info.daemonVersion !== null
        ? info.comparison
        : daemonVersion !== null
          ? compareVersions(info.appVersion, daemonVersion)
          : "unknown";
  const versionUnknown = isDesktop && current?.kind === "relay" && info !== null && daemonVersion === null && reported === "unsupported";
  const actionable = isDesktop && current?.kind === "local" && managed;

  return {
    current,
    info,
    managed,
    appVersion,
    daemonVersion,
    managedBy,
    comparison,
    versionUnknown,
    actionable,
    refresh,
  };
}

/** Human-readable note when app and daemon versions differ (or relay daemon is too old to report). */
export function versionSkewNote(v: Pick<ConnectedDaemonVersion, "appVersion" | "daemonVersion" | "comparison" | "versionUnknown">): string | null {
  if (!v.appVersion) return null;
  if (v.versionUnknown) {
    return `Daemon version unknown — it may be older than this app (v${v.appVersion}).`;
  }
  if (v.comparison === "older" && v.daemonVersion) {
    return `Daemon v${v.daemonVersion} is older than this app (v${v.appVersion}).`;
  }
  if (v.comparison === "newer" && v.daemonVersion) {
    return `Daemon v${v.daemonVersion} is newer than this app (v${v.appVersion}).`;
  }
  return null;
}
