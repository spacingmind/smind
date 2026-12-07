import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { Icons } from "@/lib/icons";
import { registerSettingsSection, type SettingsSectionContext } from "@/components/settings/settings-registry";
import { PermissionWizard, type PermissionDraft } from "@/components/settings/permission-wizard";
import { PERMISSION_SETUP_SECTION_ID, takePermissionSetupTarget } from "@/components/settings/permission-setup-target";
import { SettingsEmptyCard, SettingsGroup, SettingsRow } from "@/components/settings/settings-layout";
import { SettingsWorkspacePicker } from "@/components/settings/settings-workspace-picker";
import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/form-error";
import { LoadingRows } from "@/components/ui/loading-rows";
import { useWorkspaceTree } from "@/hooks/use-workspace-tree";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import type { PermissionsView } from "@/lib/types";

const VALUE_LABEL = { allow: "Allow", ask: "Ask me", deny: "Deny" } as const;

/** The section body, exported for the frame fixture page only. */
export function PermissionSetupSectionForFrames() {
  return <PermissionSetupSection client={null as never} events={null} />;
}

function PermissionSetupSection(_ctx: SettingsSectionContext) {
  const { client } = useDaemonConnection();
  const queryClient = useQueryClient();
  const { workspaces: wsTree } = useWorkspaceTree();
  const workspaces = wsTree ?? [];
  const [workspaceId, setWorkspaceId] = useState<number>(0);
  const [running, setRunning] = useState(false);
  const [draft, setDraft] = useState<PermissionDraft | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (workspaceId !== 0 || workspaces.length === 0) return;
    const wanted = takePermissionSetupTarget();
    if (wanted > 0 && workspaces.some((w) => w.ID === wanted)) {
      setWorkspaceId(wanted);
      setRunning(true);
    } else {
      setWorkspaceId(workspaces[0].ID);
    }
  }, [workspaceId, workspaces]);

  const permissions = useQuery({
    queryKey: queryKeys.workspacePermissions(workspaceId),
    enabled: client !== null && workspaceId > 0,
    queryFn: async (): Promise<PermissionsView> => {
      if (!client) throw new Error("no daemon connection");
      return client.call<PermissionsView>("workspace.permissions.get", { workspaceId });
    },
  });

  // The rules of the draft come from the daemon, so the summary shows what Apply will write.
  const preview = useQuery({
    queryKey: queryKeys.workspacePermissionsPreview(workspaceId, draft),
    enabled: client !== null && workspaceId > 0 && running && draft !== null,
    queryFn: async (): Promise<PermissionsView> => {
      if (!client) throw new Error("no daemon connection");
      return client.call<PermissionsView>("workspace.permissions.get", { workspaceId, preview: draft });
    },
  });

  const apply = useMutation({
    mutationFn: async (d: PermissionDraft) => {
      if (!client) throw new Error("no daemon connection");
      return client.call<PermissionsView>("workspace.permissions.apply", { workspaceId, ...d });
    },
    onSuccess: (view) => {
      setError(null);
      setRunning(false);
      setDraft(null);
      queryClient.setQueryData(queryKeys.workspacePermissions(workspaceId), view);
      void queryClient.invalidateQueries({ queryKey: queryKeys.workspaceMode(workspaceId) });
    },
    onError: (e) => setError(e instanceof Error ? e.message : String(e)),
  });

  if (workspaces.length === 0) {
    return <SettingsEmptyCard title="No workspaces" description="Create a workspace to set its permissions." testId="permission-setup-empty" />;
  }
  const wsChoices = workspaces.map((w) => ({ id: w.ID, title: w.Title || `Workspace ${w.ID}` }));
  const view = permissions.data;

  return (
    <div className="flex min-w-0 flex-col gap-6" data-testid="settings-section-permission-setup">
      <SettingsGroup>
        <SettingsRow
          label="Workspace"
          description="The workspace these permissions apply to."
          control={
            <SettingsWorkspacePicker
              workspaces={wsChoices}
              value={workspaceId}
              onChange={(id) => {
                setWorkspaceId(id);
                setRunning(false);
                setDraft(null);
              }}
              testId="permission-setup-workspace"
            />
          }
        />
      </SettingsGroup>

      {permissions.isPending || !view ? (
        <LoadingRows />
      ) : permissions.isError ? (
        <FormError message="Could not load the permissions." testId="permission-setup-error" />
      ) : running ? (
        <PermissionWizard
          // A fresh wizard per workspace and per run, so no draft leaks across.
          key={`${workspaceId}-${view.configured}`}
          view={view}
          rules={preview.data?.rules ?? view.rules}
          busy={apply.isPending}
          onDraftChange={setDraft}
          onApply={(d) => apply.mutate(d)}
          onCancel={() => {
            setRunning(false);
            setDraft(null);
          }}
        />
      ) : (
        <>
          <SettingsGroup testId="permission-setup-current">
            {view.scopes.map((s) => (
              <SettingsRow key={s.id} label={s.title} description={s.covers} control={<span className="text-ui-sm text-foreground-muted" data-testid={`permission-current-${s.id}`}>{VALUE_LABEL[s.value]}{s.stored ? "" : " (default)"}</span>} />
            ))}
          </SettingsGroup>
          <div>
            <Button variant="outline" data-testid="permission-run" onClick={() => setRunning(true)}>
              {view.configured ? "Run setup again" : "Set up permissions"}
            </Button>
          </div>
        </>
      )}
      {error && <FormError message={error} testId="permission-setup-save-error" />}
    </div>
  );
}

registerSettingsSection({
  id: PERMISSION_SETUP_SECTION_ID,
  label: "Permission setup",
  description: "Choose what agents may do without asking in a workspace: read, write, run, git, network, packages and host.",
  groupLabel: "Safety & usage",
  icon: <Icons.permission aria-hidden className="size-3.5" />,
  order: 196,
  render: (ctx) => <PermissionSetupSection {...ctx} />,
});
