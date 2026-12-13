import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo } from "react";

import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { HostTarget } from "@/hooks/use-host-targets";
import { useProviderCatalog } from "@/hooks/use-provider-catalog";
import { Icons } from "@/lib/icons";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import type { ProviderInfo } from "@/lib/types";
import { cn } from "@/lib/utils";

/** Why a top-level task cannot run on a connected host: the remote task is filed under the local task it came from. */
export const TOP_LEVEL_REASON = "Start it as a sub-task so it shows under its task here";

/**
 * The new-task form's "Runs on" picker (issue 1142): this host, then every connected host. A host whose grant refuses
 * create, whose link is down, or that cannot take this task is shown disabled with the reason, never hidden, so the
 * person sees why it is not offered. The value is "" for this host or a host id.
 */
export function HostTargetPicker({
  targets,
  value,
  onChange,
  refuseAll,
}: {
  targets: HostTarget[];
  value: string;
  onChange: (hostId: string) => void;
  /** When set, every connected host is disabled with this reason (a top-level task). */
  refuseAll?: string;
}) {
  const rows: { id: string; name: string; reason?: string }[] = [
    { id: "", name: "This host" },
    ...targets.map((t) => ({ id: t.hostId, name: t.alias, reason: refuseAll ?? (t.create ? undefined : t.reason || "Can't create tasks here") })),
  ];
  return (
    <div className="grid gap-2">
      <span id="new-task-host-label" className="text-ui-base font-medium">
        Runs on
      </span>
      <div
        role="radiogroup"
        aria-labelledby="new-task-host-label"
        data-testid="new-task-host-picker"
        className="overflow-hidden rounded-xl border border-border bg-card"
      >
        {rows.map((row, i) => {
          const disabled = row.reason !== undefined;
          const checked = value === row.id;
          return (
            <button
              key={row.id || "local"}
              type="button"
              role="radio"
              aria-checked={checked}
              aria-disabled={disabled || undefined}
              disabled={disabled}
              data-testid={row.id ? `new-task-host-${row.id}` : "new-task-host-local"}
              onClick={() => !disabled && onChange(row.id)}
              className={cn(
                "flex w-full items-center gap-2 px-3 py-2 text-left text-ui-base outline-none focus-visible:bg-accent",
                i > 0 && "border-t border-border",
                checked && "bg-accent",
                disabled ? "cursor-not-allowed text-foreground-muted" : "text-foreground hover:bg-accent",
              )}
            >
              <Icons.host aria-hidden className="size-4 shrink-0" />
              <span className={cn("min-w-0 truncate", checked && "font-medium")}>{row.name}</span>
              {disabled ? (
                <span data-testid="new-task-host-reason" className="ml-auto max-w-[60%] text-right text-ui-sm">
                  {row.reason}
                </span>
              ) : (
                checked && <Icons.check aria-hidden className="ml-auto size-3.5 shrink-0" />
              )}
            </button>
          );
        })}
      </div>
    </div>
  );
}

/** What a task on a connected host needs up front: the host runs it straight away, so its project, agent and prompt. */
export interface RemoteTaskDraft {
  workspaceId: string;
  provider: string;
  model: string;
  prompt: string;
}

export const EMPTY_REMOTE_DRAFT: RemoteTaskDraft = { workspaceId: "", provider: "", model: "", prompt: "" };

/** The first error of a draft, or null when it can be sent. */
export function remoteDraftMissing(d: RemoteTaskDraft): string | null {
  if (!d.workspaceId) return "Choose the project on that host.";
  if (!d.provider || !d.model.trim()) return "Choose the agent and model.";
  if (!d.prompt.trim()) return "Write what the task should do: it starts on that host straight away.";
  return null;
}

interface RemoteWorkspace {
  id: number;
  title: string;
  repoUrl?: string;
}

function modelsOf(p: ProviderInfo | undefined): string[] {
  return (p?.models ?? []).map((m) => m.id);
}

function defaultModelOf(p: ProviderInfo | undefined): string {
  if (!p) return "";
  if (p.defaultModel) return p.defaultModel;
  return p.models?.find((m) => m.default)?.id ?? p.models?.[0]?.id ?? "";
}

/** The fields of a task on a connected host: its project there, the agent and model, and the first prompt. */
export function RemoteTaskFields({
  host,
  draft,
  onChange,
}: {
  host: HostTarget;
  draft: RemoteTaskDraft;
  onChange: (draft: RemoteTaskDraft) => void;
}) {
  const { client } = useDaemonConnection();
  const workspaces = useQuery({
    queryKey: queryKeys.remoteWorkspaces(host.hostId),
    enabled: client !== null,
    staleTime: 0,
    retry: false,
    queryFn: async (): Promise<RemoteWorkspace[]> => {
      if (!client) throw new Error("no daemon connection");
      const res = await client.call<{ data?: { workspaces?: RemoteWorkspace[] } }>("remote.read", { host: host.hostId, op: "workspaces" });
      return res?.data?.workspaces ?? [];
    },
  });
  const { providersOrFallback } = useProviderCatalog();
  const providers = useMemo(() => providersOrFallback.filter((p) => !p.inactive), [providersOrFallback]);
  const provider = providers.find((p) => p.id === draft.provider);
  const models = modelsOf(provider);

  // Open on the first agent and its default model, so the common case is one prompt away. The catalog may answer after
  // the fallback list was shown, so an empty model is filled once the chosen agent's models are known.
  useEffect(() => {
    const p = draft.provider ? providers.find((x) => x.id === draft.provider) : providers[0];
    if (!p) return;
    const model = draft.model || defaultModelOf(p);
    if (p.id !== draft.provider || model !== draft.model) onChange({ ...draft, provider: p.id, model });
  }, [draft, providers, onChange]);

  const list = workspaces.data ?? [];
  return (
    <>
      <div className="grid gap-2">
        <label htmlFor="new-task-remote-workspace" className="text-ui-base font-medium">
          Project on {host.alias}
        </label>
        <Select value={draft.workspaceId} onValueChange={(workspaceId) => onChange({ ...draft, workspaceId })}>
          <SelectTrigger id="new-task-remote-workspace" data-testid="new-task-remote-workspace" className="w-full">
            <SelectValue placeholder={workspaces.isPending ? "Loading…" : list.length === 0 ? "No projects this computer may use there" : "Choose a project"} />
          </SelectTrigger>
          <SelectContent>
            {list.map((w) => (
              <SelectItem key={w.id} value={String(w.id)}>
                {w.title || w.repoUrl || `Project ${w.id}`}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {workspaces.error && (
          <p className="text-ui-sm text-destructive">{workspaces.error instanceof Error ? workspaces.error.message : String(workspaces.error)}</p>
        )}
      </div>
      <div className="grid grid-cols-2 gap-2">
        <div className="grid gap-2">
          <label htmlFor="new-task-remote-provider" className="text-ui-base font-medium">
            Agent
          </label>
          <Select value={draft.provider} onValueChange={(id) => onChange({ ...draft, provider: id, model: defaultModelOf(providers.find((p) => p.id === id)) })}>
            <SelectTrigger id="new-task-remote-provider" data-testid="new-task-remote-provider" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {providers.map((p) => (
                <SelectItem key={p.id} value={p.id}>
                  {p.label || p.id}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="grid gap-2">
          <label htmlFor="new-task-remote-model" className="text-ui-base font-medium">
            Model
          </label>
          {models.length > 0 ? (
            <Select value={draft.model} onValueChange={(model) => onChange({ ...draft, model })}>
              <SelectTrigger id="new-task-remote-model" data-testid="new-task-remote-model" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {(provider?.models ?? []).map((m) => (
                  <SelectItem key={m.id} value={m.id}>
                    {m.label || m.id}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          ) : (
            <Input
              id="new-task-remote-model"
              data-testid="new-task-remote-model-input"
              value={draft.model}
              onChange={(e) => onChange({ ...draft, model: e.target.value })}
            />
          )}
        </div>
      </div>
      <div className="grid gap-2">
        <label htmlFor="new-task-remote-prompt" className="text-ui-base font-medium">
          Prompt
        </label>
        <textarea
          id="new-task-remote-prompt"
          data-testid="new-task-remote-prompt"
          rows={4}
          value={draft.prompt}
          onChange={(e) => onChange({ ...draft, prompt: e.target.value })}
          className="w-full resize-y rounded-lg border border-input-border bg-input px-2.5 py-1 text-ui-base outline-none hover:border-input-border-hover focus-visible:border-input-border-focused focus-visible:bg-input-focused"
        />
        <p className="text-ui-sm text-foreground-muted">
          {host.alias} runs it straight away under its own permission rules; it shows under this task, read-only.
        </p>
      </div>
    </>
  );
}
