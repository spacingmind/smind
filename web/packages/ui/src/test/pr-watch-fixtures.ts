import type { AutomationListing, AutomationView } from "@/lib/automation-types";
import type { InboxItem } from "@/lib/inbox-types";
import type { PrWatch } from "@/lib/pr-watch";
import { RpcError } from "@/lib/ws-client";
import { FakeUsageDaemon } from "@/test/usage-test-client";

export function prWatch(over: Partial<PrWatch> = {}): PrWatch {
  return {
    id: 1,
    taskId: 5,
    repo: "acme/widgets",
    prNumber: 42,
    status: "active",
    createdBy: "auto",
    pollMinutes: 5,
    lastPolledAt: new Date(Date.now() - 2 * 60_000).toISOString(),
    nextPollAt: new Date(Date.now() + 3 * 60_000 + 20_000).toISOString(),
    ...over,
  };
}

export function prInboxItem(over: Partial<InboxItem> = {}): InboxItem {
  return {
    key: "pr:1:ev-1",
    kind: "pr",
    taskId: 5,
    title: "Add the widget",
    summary: "Checks failed on #42: 2 of 9 failing (lint, unit)",
    createdAt: new Date(Date.now() - 4 * 60_000).toISOString(),
    state: "new",
    attention: "high",
    links: { taskId: 5, watchId: 1, prNumber: 42 },
    ...over,
  };
}

/**
 * A scripted daemon for the PR-watch surface: pr.watch / pr.unwatch / pr.watches (the daemon's rules: one watch per
 * task, a cap, a PR-less task refused), the automation list and its create / update / enable / disable, chat.list,
 * and the inbox. Every call records into `calls`.
 */
export class PrWatchDaemon extends FakeUsageDaemon {
  /** The watch rows by task id (the newest per task). */
  watches = new Map<number, PrWatch>();
  max = 20;
  /** When set, pr.watch rejects with it. */
  watchError: RpcError | null = null;
  /** Answers `automation.list`. */
  automations: AutomationView[] = [];
  automationsEnabled = true;
  /** When set, automation.create / update reject with it. */
  automationError: RpcError | null = null;
  items: InboxItem[] = [];
  chats = [{ ID: 11, TaskID: 5, Title: "Main" }];

  constructor() {
    super([]);
    const holder = this.client as unknown as { call: (m: string, p?: unknown) => Promise<unknown> };
    const inner = holder.call;
    holder.call = async (method, params) => {
      const p = (params ?? {}) as Record<string, unknown>;
      switch (method) {
        case "pr.watches": {
          this.calls.push({ method, params });
          const w = this.watches.get(p.taskId as number);
          return { watches: w ? [w] : [], max: this.max };
        }
        case "pr.watch": {
          this.calls.push({ method, params });
          if (this.watchError) throw this.watchError;
          const taskId = p.taskId as number;
          const held = this.watches.get(taskId);
          if (held?.status === "active") return { watch: held, created: false };
          const w = prWatch({ id: this.watches.size + 1, taskId });
          this.watches.set(taskId, w);
          return { watch: w, created: true };
        }
        case "pr.unwatch": {
          this.calls.push({ method, params });
          const taskId = p.taskId as number;
          const held = this.watches.get(taskId);
          if (held?.status === "active") this.watches.set(taskId, { ...held, status: "ended" });
          return { ended: held?.status === "active" };
        }
        case "chat.list":
          this.calls.push({ method, params });
          return this.chats;
        case "automation.list":
          this.calls.push({ method, params });
          return { enabled: this.automationsEnabled, paused: false, automations: this.automations } satisfies AutomationListing;
        case "automation.create":
        case "automation.update": {
          this.calls.push({ method, params });
          if (this.automationError) throw this.automationError;
          const id = method === "automation.update" ? (p.id as number) : this.automations.length + 1;
          const view = {
            ...(p as object),
            id,
            enabled: false,
            status: "active",
            pausedReason: "",
            pausedAt: null,
            consecutiveFailures: 0,
            budgetBlocked: false,
            lastFiredAt: null,
            nextRunAt: null,
            memoryEnabled: false,
            createdAt: "2026-12-08T00:00:00Z",
            updatedAt: "2026-12-08T00:00:00Z",
          } as unknown as AutomationView;
          const held = this.automations.find((a) => a.id === id);
          this.automations = held ? this.automations.map((a) => (a.id === id ? { ...view, enabled: held.enabled } : a)) : [...this.automations, view];
          return this.automations.find((a) => a.id === id);
        }
        case "automation.enable":
        case "automation.disable": {
          this.calls.push({ method, params });
          this.automations = this.automations.map((a) => (a.id === p.id ? { ...a, enabled: method === "automation.enable" } : a));
          return this.automations.find((a) => a.id === p.id);
        }
        case "inbox.list":
          this.calls.push({ method, params });
          return { items: this.items.filter((i) => i.state === "new" || i.state === "seen") };
        case "inbox.count":
          this.calls.push({ method, params });
          return { total: this.items.length, unseen: this.items.filter((i) => i.state === "new").length, byKind: {} };
        case "inbox.seen":
        case "inbox.resolve": {
          this.calls.push({ method, params });
          const keys = (p.keys as string[]) ?? [];
          const state = method === "inbox.seen" ? "seen" : "resolved";
          this.items = this.items.map((i) => (keys.includes(i.key) ? { ...i, state } : i));
          return { ok: true };
        }
      }
      return inner.call(this.client, method, params);
    };
  }

  callsOf(method: string): { method: string; params: unknown }[] {
    return this.calls.filter((c) => c.method === method);
  }
}
