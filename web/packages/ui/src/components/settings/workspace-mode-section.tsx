import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { Icons } from "@/lib/icons";
import { registerSettingsSection, type SettingsSectionContext } from "@/components/settings/settings-registry";
import { SettingsEmptyCard, SettingsGroup, SettingsRow } from "@/components/settings/settings-layout";
import { SettingsWorkspacePicker } from "@/components/settings/settings-workspace-picker";
import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/form-error";
import { LoadingRows } from "@/components/ui/loading-rows";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { useWorkspaceTree } from "@/hooks/use-workspace-tree";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import type { WorkspaceModeName, WorkspaceModeView } from "@/lib/types";

const MODES: { value: WorkspaceModeName; label: string; testId: string }[] = [
  { value: "supervised", label: "Supervised", testId: "workspace-mode-supervised" },
  { value: "steward", label: "Steward Mode", testId: "workspace-mode-steward" },
];

const MODE_HELP: Record<WorkspaceModeName, string> = {
  supervised: "A request no rule allows waits for you.",
  steward:
    "The Steward answers asks that stay inside the task worktree and records each decision. Floors and Human-only scopes (installs, network, other worktrees, force push, release, merges, money, infra) still go to you.",
};

function WorkspaceModeSection(_ctx: SettingsSectionContext) {
  const { client } = useDaemonConnection();
  const queryClient = useQueryClient();
  const { workspaces: wsTree } = useWorkspaceTree();
  const workspaces = wsTree ?? [];
  const [workspaceId, setWorkspaceId] = useState<number>(0);
  const [error, setError] = useState<string | null>(null);
  const [note, setNote] = useState<string | null>(null);

  useEffect(() => {
    if (workspaceId === 0 && workspaces.length > 0) setWorkspaceId(workspaces[0].ID);
  }, [workspaceId, workspaces]);

  const mode = useQuery({
    queryKey: queryKeys.workspaceMode(workspaceId),
    enabled: client !== null && workspaceId > 0,
    queryFn: async (): Promise<WorkspaceModeView> => {
      if (!client) throw new Error("no daemon connection");
      return client.call<WorkspaceModeView>("workspace.mode.get", { workspaceId });
    },
  });

  const mutate = useMutation({
    mutationFn: async (call: { method: string; params: Record<string, unknown> }) => {
      if (!client) throw new Error("no daemon connection");
      return client.call<WorkspaceModeView>(call.method, { workspaceId, ...call.params });
    },
    onSuccess: (view) => {
      setError(null);
      const missing = view.applied?.missing ?? [];
      setNote(missing.length > 0 ? `Applied, but this workspace still needs: ${missing.join("; ")}.` : null);
      queryClient.setQueryData(queryKeys.workspaceMode(workspaceId), view);
    },
    onError: (e) => setError(e instanceof Error ? e.message : String(e)),
  });

  if (workspaces.length === 0) {
    return <SettingsEmptyCard title="No workspaces" description="Create a workspace to choose its mode." testId="workspace-mode-empty" />;
  }
  const wsChoices = workspaces.map((w) => ({ id: w.ID, title: w.Title || `Workspace ${w.ID}` }));
  const view = mode.data;

  return (
    <div className="flex min-w-0 flex-col gap-6" data-testid="settings-section-workspace-mode">
      <SettingsGroup>
        <SettingsRow
          label="Workspace"
          description="The workspace this mode applies to."
          control={<SettingsWorkspacePicker workspaces={wsChoices} value={workspaceId} onChange={setWorkspaceId} testId="workspace-mode-workspace" />}
        />
      </SettingsGroup>

      {mode.isPending || !view ? (
        <LoadingRows />
      ) : mode.isError ? (
        <FormError message="Could not load the workspace mode." testId="workspace-mode-error" />
      ) : (
        <>
          <SettingsGroup testId="workspace-mode-form">
            <SettingsRow
              label="Mode"
              description={MODE_HELP[view.mode]}
              control={
                <SegmentedControl
                  label="Workspace mode"
                  options={MODES}
                  value={view.mode}
                  disabled={mutate.isPending}
                  onChange={(m) => mutate.mutate({ method: "workspace.mode.set", params: { mode: m } })}
                  testId="workspace-mode-control"
                />
              }
            />
          </SettingsGroup>

          <SettingsGroup testId="workspace-mode-presets">
            {view.presets.map((p) => (
              <SettingsRow
                key={p.name}
                label={p.title}
                description={p.description}
                control={
                  <Button
                    variant={view.preset === p.name ? "secondary" : "outline"}
                    data-testid={`workspace-mode-preset-${p.name}`}
                    disabled={mutate.isPending}
                    onClick={() => mutate.mutate({ method: "workspace.mode.applyPreset", params: { preset: p.name } })}
                  >
                    {view.preset === p.name ? "Applied" : "Apply"}
                  </Button>
                }
              />
            ))}
          </SettingsGroup>

          {view.mode === "steward" && (
            <SettingsGroup title="Recent Steward decisions" testId="workspace-mode-decisions">
              {view.decisions.length === 0 ? (
                <SettingsRow label="None yet" description="Each answer the Steward gives appears here and in the Inbox." />
              ) : (
                view.decisions.slice(0, 10).map((d) => (
                  <SettingsRow
                    key={d.requestId + d.at}
                    label={`${d.decision === "error" ? "Failed, you were asked" : d.decision === "allow" ? "Allowed" : "Denied"}: ${d.target}`}
                    description={d.reason}
                    control={
                      d.decision === "error" || d.overridden ? undefined : (
                        <Button
                          variant="outline"
                          data-testid={`workspace-mode-override-${d.requestId}`}
                          disabled={mutate.isPending}
                          onClick={() => mutate.mutate({ method: "workspace.mode.override", params: { requestId: d.requestId } })}
                        >
                          Override
                        </Button>
                      )
                    }
                  />
                ))
              )}
            </SettingsGroup>
          )}
          {note && <p className="text-ui-sm text-muted-foreground" data-testid="workspace-mode-note">{note}</p>}
          {error && <FormError message={error} testId="workspace-mode-save-error" />}
        </>
      )}
    </div>
  );
}

registerSettingsSection({
  id: "workspace-mode",
  label: "Workspace mode",
  description: "Choose whether you or the Steward answers permission asks, per workspace, or apply a Solo, Team or Managed preset.",
  groupLabel: "Safety & usage",
  icon: <Icons.permission aria-hidden className="size-3.5" />,
  order: 195,
  render: (ctx) => <WorkspaceModeSection {...ctx} />,
});
