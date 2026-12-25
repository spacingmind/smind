import type { FleetAuditEntry, FleetGrant, FleetHost } from "@/lib/fleet-types";
import { FakeUsageDaemon } from "@/test/usage-test-client";

const REVERSE_DEFAULT: FleetGrant = {
  ops: ["read"],
  workspacesRead: { all: true },
  workspacesWrite: [],
  providers: [],
  maxLiveAgents: 0,
  maxWallSeconds: 0,
  maxCostUsd: 0,
};

export function fleetHost(over: Partial<FleetHost> = {}): FleetHost {
  return {
    hostId: "h1abc",
    alias: "mac",
    label: "Mac",
    state: "approved",
    pendingApproval: false,
    link: "active",
    outboundEnabled: true,
    inbound: { enabled: false, grant: { ...REVERSE_DEFAULT } },
    createdAt: "2026-10-31T10:00:00Z",
    ...over,
  };
}

/**
 * A FakeUsageDaemon that answers the fleet.host.* surface from `hosts`: list, and each mutation recorded and applied
 * the way the daemon does. With `off` set every fleet.host.* call fails like a daemon that has fleet disabled.
 */
export class FleetDaemon extends FakeUsageDaemon {
  hosts: FleetHost[] = [];
  off = false;
  /** Answers `fleet.host.audit` (filtered to the asked host, newest first as given). */
  audit: FleetAuditEntry[] = [];
  auditError: string | null = null;
  /** Makes `fleet.host.add` refuse with this message, like a pairing the daemon could not start. */
  addError: string | null = null;
  /** Makes `fleet.host.labels` refuse with this message, like the daemon's validation. */
  labelsError: string | null = null;
  /** Answers `workspace.list` (the approve dialog's write-workspace picker); their spaces and tasks are empty. */
  workspaceRows: { ID: number; Title: string }[] = [];
  /** Answers `remote.targets` (issue 1142): each connected host's create and project eligibility. */
  targets: { alias: string; hostId: string; create: boolean; projectRoots?: string[] }[] = [];
  /** Makes `remote.write` refuse with this message. */
  remoteWriteError: string | null = null;

  constructor() {
    super([]);
    const holder = this.client as unknown as { call: (m: string, p?: unknown) => Promise<unknown> };
    const inner = holder.call;
    holder.call = async (method, params) => {
      if (method === "workspace.list") {
        this.calls.push({ method, params });
        return this.workspaceRows;
      }
      if (method === "remote.targets") {
        this.calls.push({ method, params });
        return { hosts: this.targets };
      }
      if (method === "remote.write") {
        this.calls.push({ method, params });
        if (this.remoteWriteError) throw new Error(this.remoteWriteError);
        const p = (params ?? {}) as { root?: string; name?: string };
        return { op: "project", workspaceId: 99, path: `${p.root}/${p.name}`, events: [] };
      }
      if (!method.startsWith("fleet.host.")) return inner.call(this.client, method, params);
      this.calls.push({ method, params });
      if (this.off) throw new Error("method not found: " + method);
      const p = (params ?? {}) as Record<string, unknown>;
      const patch = (fn: (h: FleetHost) => FleetHost) => {
        this.hosts = this.hosts.map((h) => (h.hostId === p.hostId ? fn(h) : h));
        return {};
      };
      switch (method) {
        case "fleet.host.list":
          return { hosts: this.hosts };
        case "fleet.host.audit":
          if (this.auditError) throw new Error(this.auditError);
          return { rows: this.audit.filter((r) => !p.hostId || r.hostId === p.hostId).slice(0, (p.limit as number) || 50) };
        case "fleet.host.invite":
          return { invite: "smind-host://v1#payload", expiresAt: "2026-10-31T10:10:00Z" };
        case "fleet.host.add": {
          if (this.addError) throw new Error(this.addError);
          const host = fleetHost({ hostId: "hnew", alias: (p.alias as string) ?? "new", state: "pending", pendingApproval: false, link: "connecting", sas: "123456" });
          this.hosts = [...this.hosts, host];
          return { host };
        }
        case "fleet.host.approve":
          return patch((h) => {
            const { sas: _sas, ...rest } = h;
            return { ...rest, state: "approved", pendingApproval: false };
          });
        case "fleet.host.reject":
        case "fleet.host.rm":
          this.hosts = this.hosts.filter((h) => h.hostId !== p.hostId);
          return {};
        case "fleet.host.revoke":
          return patch((h) => ({ ...h, state: "revoked", link: "revoked" }));
        case "fleet.host.enable_reverse":
          return patch((h) => ({ ...h, inbound: { ...h.inbound, enabled: true } }));
        case "fleet.host.disable_reverse":
          return patch((h) => ({ ...h, inbound: { ...h.inbound, enabled: false } }));
        case "fleet.host.labels": {
          if (this.labelsError) throw new Error(this.labelsError);
          const host = this.hosts.find((h) => h.hostId === p.hostId);
          const next = { ...(host?.labels ?? {}), ...((p.set as Record<string, string>) ?? {}) };
          for (const k of (p.remove as string[]) ?? []) delete next[k];
          this.hosts = this.hosts.map((h) => (h.hostId === p.hostId ? { ...h, labels: next } : h));
          return { host: host?.alias, hostId: p.hostId, labels: next };
        }
        case "fleet.host.rename":
          return patch((h) => ({ ...h, alias: p.alias as string }));
        case "fleet.host.grant":
          return patch((h) => ({ ...h, inbound: { ...h.inbound, grant: p.grant as FleetGrant } }));
      }
      return {};
    };
  }

  callsOf(method: string): { method: string; params: unknown }[] {
    return this.calls.filter((c) => c.method === method);
  }
}
