import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { Icons } from "@/lib/icons";
import { registerSettingsSection, type SettingsSectionContext } from "@/components/settings/settings-registry";
import { SettingsEmptyCard, SettingsGroup, SettingsRow } from "@/components/settings/settings-layout";
import { SettingsWorkspacePicker } from "@/components/settings/settings-workspace-picker";
import { Button } from "@/components/ui/button";
import { FormError } from "@/components/ui/form-error";
import { Input } from "@/components/ui/input";
import { LoadingRows } from "@/components/ui/loading-rows";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useProfiles } from "@/hooks/use-profiles";
import { useWorkspaceTree } from "@/hooks/use-workspace-tree";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import type { WorkspacePolicy } from "@/lib/types";

const DATA_CLASSES: { value: WorkspacePolicy["dataClass"]; label: string }[] = [
  { value: "open-source", label: "Open source" },
  { value: "private", label: "Private" },
  { value: "secret", label: "Secret" },
];

function parseIntList(s: string): number[] {
  return s.split(",").map((x) => x.trim()).filter(Boolean).map(Number).filter((n) => Number.isFinite(n) && n > 0);
}
function parseStringList(s: string): string[] {
  return s.split(",").map((x) => x.trim()).filter(Boolean);
}
function joinIntList(xs: number[] | undefined): string { return (xs ?? []).join(", "); }
function joinStringList(xs: string[] | undefined): string { return (xs ?? []).join(", "); }

function normalize(p: WorkspacePolicy): WorkspacePolicy {
  return {
    dataClass: p.dataClass ?? "private",
    allowProfiles: p.allowProfiles ?? [],
    denyProfiles: p.denyProfiles ?? [],
    allowProviders: p.allowProviders ?? [],
    denyProviders: p.denyProviders ?? [],
    allowModels: p.allowModels ?? [],
    denyModels: p.denyModels ?? [],
    defaultProfileId: p.defaultProfileId ?? null,
    defaultModel: p.defaultModel ?? "",
  };
}

function WorkspacePolicySection(_ctx: SettingsSectionContext) {
  const { client } = useDaemonConnection();
  const queryClient = useQueryClient();
  const { workspaces: wsTree } = useWorkspaceTree();
  const workspaces = wsTree ?? [];
  const profiles = useProfiles();
  const [workspaceId, setWorkspaceId] = useState<number>(0);
  const [draft, setDraft] = useState<WorkspacePolicy | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (workspaceId === 0 && workspaces.length > 0) setWorkspaceId(workspaces[0].ID);
  }, [workspaceId, workspaces]);

  const policy = useQuery({
    queryKey: queryKeys.workspacePolicy(workspaceId),
    enabled: client !== null && workspaceId > 0,
    queryFn: async (): Promise<WorkspacePolicy> => {
      if (!client) throw new Error("no daemon connection");
      return normalize(await client.call<WorkspacePolicy>("workspace.policy.get", { workspaceId }));
    },
  });

  useEffect(() => {
    if (policy.data) setDraft(normalize(policy.data));
  }, [policy.data]);

  const save = useMutation({
    mutationFn: async (p: WorkspacePolicy) => {
      if (!client) throw new Error("no daemon connection");
      return normalize(await client.call<WorkspacePolicy>("workspace.policy.set", { workspaceId, policy: p }));
    },
    onSuccess: (p) => {
      setDraft(p);
      setError(null);
      void queryClient.invalidateQueries({ queryKey: queryKeys.workspacePolicy(workspaceId) });
    },
    onError: (e) => setError(e instanceof Error ? e.message : String(e)),
  });

  if (workspaces.length === 0) {
    return <SettingsEmptyCard title="No workspaces" description="Create a workspace to configure its run-start policy." testId="workspace-policy-empty" />;
  }

  const wsChoices = workspaces.map((w) => ({ id: w.ID, title: w.Title || `Workspace ${w.ID}` }));
  const profileChoices = profiles.data ?? [];

  return (
    <div className="flex min-w-0 flex-col gap-6" data-testid="settings-section-workspace-policy">
      <SettingsGroup>
        <SettingsRow
          label="Workspace"
          description="The workspace this policy applies to."
          control={<SettingsWorkspacePicker workspaces={wsChoices} value={workspaceId} onChange={setWorkspaceId} testId="workspace-policy-workspace" />}
        />
      </SettingsGroup>

      {policy.isPending || !draft ? (
        <LoadingRows />
      ) : policy.isError ? (
        <FormError message="Could not load the workspace policy." testId="workspace-policy-error" />
      ) : (
        <>
          <SettingsGroup testId="workspace-policy-form">
            <SettingsRow
              label="Data class"
              description="Profiles and providers that train on your data are refused unless the data class is Open source."
              control={
                <Select value={draft.dataClass} onValueChange={(v) => setDraft({ ...draft, dataClass: v as WorkspacePolicy["dataClass"] })}>
                  <SelectTrigger aria-label="Data class" data-testid="workspace-policy-data-class" className="w-full max-w-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {DATA_CLASSES.map((d) => <SelectItem key={d.value} value={d.value}>{d.label}</SelectItem>)}
                  </SelectContent>
                </Select>
              }
            />
            <SettingsRow label="Allow profiles" description="Comma-separated profile IDs; empty allows all." control={<Input aria-label="Allow profiles" data-testid="workspace-policy-allow-profiles" value={joinIntList(draft.allowProfiles)} onChange={(e) => setDraft({ ...draft, allowProfiles: parseIntList(e.target.value) })} />} />
            <SettingsRow label="Deny profiles" description="Comma-separated profile IDs." control={<Input aria-label="Deny profiles" data-testid="workspace-policy-deny-profiles" value={joinIntList(draft.denyProfiles)} onChange={(e) => setDraft({ ...draft, denyProfiles: parseIntList(e.target.value) })} />} />
            <SettingsRow label="Allow providers" description="Comma-separated provider IDs; empty allows all." control={<Input aria-label="Allow providers" data-testid="workspace-policy-allow-providers" value={joinStringList(draft.allowProviders)} onChange={(e) => setDraft({ ...draft, allowProviders: parseStringList(e.target.value) })} />} />
            <SettingsRow label="Deny providers" description="Comma-separated provider IDs." control={<Input aria-label="Deny providers" data-testid="workspace-policy-deny-providers" value={joinStringList(draft.denyProviders)} onChange={(e) => setDraft({ ...draft, denyProviders: parseStringList(e.target.value) })} />} />
            <SettingsRow label="Allow models" description="Comma-separated model IDs; empty allows all." control={<Input aria-label="Allow models" data-testid="workspace-policy-allow-models" value={joinStringList(draft.allowModels)} onChange={(e) => setDraft({ ...draft, allowModels: parseStringList(e.target.value) })} />} />
            <SettingsRow label="Deny models" description="Comma-separated model IDs." control={<Input aria-label="Deny models" data-testid="workspace-policy-deny-models" value={joinStringList(draft.denyModels)} onChange={(e) => setDraft({ ...draft, denyModels: parseStringList(e.target.value) })} />} />
            <SettingsRow
              label="Default profile"
              description="Pre-selected in the composer for this workspace."
              control={
                <Select value={draft.defaultProfileId ? String(draft.defaultProfileId) : "none"} onValueChange={(v) => setDraft({ ...draft, defaultProfileId: v === "none" ? null : Number(v) })}>
                  <SelectTrigger aria-label="Default profile" data-testid="workspace-policy-default-profile" className="w-full max-w-xs"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem value="none">None</SelectItem>
                    {profileChoices.map((p) => <SelectItem key={p.ID} value={String(p.ID)}>{p.Name || `Profile ${p.ID}`}</SelectItem>)}
                  </SelectContent>
                </Select>
              }
            />
            <SettingsRow label="Default model" description="Pre-selected model for this workspace." control={<Input aria-label="Default model" data-testid="workspace-policy-default-model" value={draft.defaultModel} onChange={(e) => setDraft({ ...draft, defaultModel: e.target.value })} />} />
          </SettingsGroup>
          {error && <FormError message={error} testId="workspace-policy-save-error" />}
          <div className="flex gap-2">
            <Button data-testid="workspace-policy-save" onClick={() => draft && save.mutate(draft)} disabled={save.isPending}>Save policy</Button>
          </div>
        </>
      )}
    </div>
  );
}

registerSettingsSection({
  id: "workspace-policy",
  label: "Workspace policy",
  description: "Control which profiles, providers and models can run in each workspace.",
  groupLabel: "Safety & usage",
  icon: <Icons.permission aria-hidden className="size-3.5" />,
  order: 194,
  render: (ctx) => <WorkspacePolicySection {...ctx} />,
});
