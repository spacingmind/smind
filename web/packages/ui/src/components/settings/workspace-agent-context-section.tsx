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
import { Switch } from "@/components/ui/switch";
import { useWorkspaceTree } from "@/hooks/use-workspace-tree";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";
import type { WorkspaceAgentContext, WorkspaceAgentContextView } from "@/lib/types";

const NOTES_CLASS =
  "min-h-28 w-full resize-y rounded-lg border border-input-border bg-input px-2.5 py-1.5 text-ui-base outline-none placeholder:text-foreground-subtlest hover:border-input-border-hover focus-visible:border-input-border-focused focus-visible:bg-input-focused";

/** How long the preview waits after the last edit before asking the daemon again. */
const PREVIEW_DEBOUNCE_MS = 300;

function byteLength(s: string): number {
  return new TextEncoder().encode(s).length;
}

function sameContext(a: WorkspaceAgentContext, b: WorkspaceAgentContext): boolean {
  return a.snapshot === b.snapshot && a.git === b.git && a.tree === b.tree && a.commands === b.commands && a.byteCap === b.byteCap && a.notes === b.notes;
}

/**
 * Settings -> Agent context (#1170): what a new chat's first prompt carries about its workspace, for every
 * provider. A snapshot (git state, a two-level tree, the build/test/lint commands), on by default and switched off per
 * workspace, and the Human's own agent notes. Only the Human edits it; the preview is the daemon's own text.
 */
function WorkspaceAgentContextSection(_ctx: SettingsSectionContext) {
  const { client } = useDaemonConnection();
  const queryClient = useQueryClient();
  const { workspaces: wsTree } = useWorkspaceTree();
  const workspaces = wsTree ?? [];
  const [workspaceId, setWorkspaceId] = useState<number>(0);
  const [draft, setDraft] = useState<WorkspaceAgentContext | null>(null);
  const [previewDraft, setPreviewDraft] = useState<WorkspaceAgentContext | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (workspaceId === 0 && workspaces.length > 0) setWorkspaceId(workspaces[0].ID);
  }, [workspaceId, workspaces]);

  const stored = useQuery({
    queryKey: queryKeys.workspaceAgentContext(workspaceId),
    enabled: client !== null && workspaceId > 0,
    queryFn: async (): Promise<WorkspaceAgentContextView> => {
      if (!client) throw new Error("no daemon connection");
      return client.call<WorkspaceAgentContextView>("workspace.agentContext.get", { workspaceId });
    },
  });

  useEffect(() => {
    if (stored.data) {
      setDraft(stored.data.context);
      setPreviewDraft(stored.data.context);
    }
  }, [stored.data]);

  useEffect(() => {
    if (!draft) return;
    const t = setTimeout(() => setPreviewDraft(draft), PREVIEW_DEBOUNCE_MS);
    return () => clearTimeout(t);
  }, [draft]);

  const draftIsStored = stored.data && previewDraft ? sameContext(stored.data.context, previewDraft) : true;
  const preview = useQuery({
    queryKey: queryKeys.workspaceAgentContextPreview(workspaceId, previewDraft),
    enabled: client !== null && workspaceId > 0 && previewDraft !== null && !draftIsStored,
    queryFn: async (): Promise<WorkspaceAgentContextView> => {
      if (!client) throw new Error("no daemon connection");
      return client.call<WorkspaceAgentContextView>("workspace.agentContext.get", { workspaceId, draft: previewDraft });
    },
  });
  const shown = draftIsStored ? stored.data : (preview.data ?? stored.data);

  const save = useMutation({
    mutationFn: async (c: WorkspaceAgentContext) => {
      if (!client) throw new Error("no daemon connection");
      return client.call<WorkspaceAgentContextView>("workspace.agentContext.set", { workspaceId, context: c });
    },
    onSuccess: (v) => {
      setError(null);
      queryClient.setQueryData(queryKeys.workspaceAgentContext(workspaceId), v);
    },
    onError: (e) => setError(e instanceof Error ? e.message : String(e)),
  });

  if (workspaces.length === 0) {
    return <SettingsEmptyCard title="No workspaces" description="Create a workspace to set what new chats are told about it." testId="agent-context-empty" />;
  }

  const wsChoices = workspaces.map((w) => ({ id: w.ID, title: w.Title || `Workspace ${w.ID}` }));
  const maxNotes = stored.data?.maxNotesBytes ?? 4096;
  const notesBytes = draft ? byteLength(draft.notes) : 0;
  const notesOver = notesBytes > maxNotes;
  const minCap = stored.data?.minByteCap ?? 256;
  const maxCap = stored.data?.maxByteCap ?? 8192;
  const capInvalid = draft ? !(draft.byteCap >= minCap && draft.byteCap <= maxCap) : false;

  return (
    <div className="flex min-w-0 flex-col gap-6" data-testid="settings-section-workspace-agent-context">
      <SettingsGroup>
        <SettingsRow
          label="Workspace"
          description="The workspace whose new chats get this context."
          control={<SettingsWorkspacePicker workspaces={wsChoices} value={workspaceId} onChange={setWorkspaceId} testId="agent-context-workspace" />}
        />
      </SettingsGroup>

      {stored.isError ? (
        <FormError message="Could not load the agent context." testId="agent-context-error" />
      ) : stored.isPending || !draft ? (
        <LoadingRows />
      ) : (
        <>
          <SettingsGroup title="Workspace snapshot" description="Added to the first prompt of every new chat, for every provider, so agents spend fewer turns exploring." testId="agent-context-snapshot">
            <SettingsRow
              label="Add a snapshot"
              description="On by default. Later turns of a chat never get it again."
              control={<Switch aria-label="Add a snapshot" data-testid="agent-context-snapshot-switch" checked={draft.snapshot} onCheckedChange={(on) => setDraft({ ...draft, snapshot: on })} />}
            />
            <SettingsRow
              label="Git state"
              description="Branch, ahead/behind and a count of changed files."
              control={<Switch aria-label="Git state" data-testid="agent-context-git" checked={draft.git} onCheckedChange={(on) => setDraft({ ...draft, git: on })} />}
            />
            <SettingsRow
              label="Folder tree"
              description="Two levels; dependency and build folders are not expanded."
              control={<Switch aria-label="Folder tree" data-testid="agent-context-tree" checked={draft.tree} onCheckedChange={(on) => setDraft({ ...draft, tree: on })} />}
            />
            <SettingsRow
              label="Build, test and lint commands"
              description="From Taskfile, package.json and Makefile."
              control={<Switch aria-label="Build, test and lint commands" data-testid="agent-context-commands" checked={draft.commands} onCheckedChange={(on) => setDraft({ ...draft, commands: on })} />}
            />
            <SettingsRow
              label="Size cap"
              description={`Bytes, from ${minCap} to ${maxCap}. The tree is cut first.`}
              control={
                <Input
                  aria-label="Size cap"
                  data-testid="agent-context-byte-cap"
                  type="number"
                  inputMode="numeric"
                  className="w-28"
                  value={String(draft.byteCap)}
                  onChange={(e) => setDraft({ ...draft, byteCap: Number(e.target.value) })}
                />
              }
            />
          </SettingsGroup>

          <SettingsGroup title="Agent notes" description="Your conventions, commands to use and folders not to touch. Added to every new chat's first prompt, even with the snapshot off. Agents cannot change them." testId="agent-context-notes-group">
            <SettingsRow label="Notes" description={`${notesBytes} of ${maxNotes} bytes`}>
              <textarea
                aria-label="Agent notes"
                data-testid="agent-context-notes"
                className={NOTES_CLASS}
                placeholder="For example: run task test before you finish; never edit files under generated/."
                value={draft.notes}
                onChange={(e) => setDraft({ ...draft, notes: e.target.value })}
              />
            </SettingsRow>
          </SettingsGroup>

          <SettingsGroup title="Preview" description="Exactly what a new chat's first prompt starts with in this workspace." testId="agent-context-preview-group">
            <SettingsRow label="First prompt adds" description={shown?.previewDir}>
              {shown?.preview ? (
                <pre data-testid="agent-context-preview" className="max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-lg bg-muted px-3 py-2 font-mono text-ui-sm text-foreground">
                  {shown.preview}
                </pre>
              ) : (
                <p data-testid="agent-context-preview-empty" className="text-ui-sm text-foreground-muted">
                  Nothing: new chats start with your prompt alone.
                </p>
              )}
            </SettingsRow>
          </SettingsGroup>

          {notesOver && <FormError message={`Agent notes are ${notesBytes} bytes; the limit is ${maxNotes}.`} testId="agent-context-notes-over" />}
          {error && <FormError message={error} testId="agent-context-save-error" />}
          <div className="flex gap-2">
            <Button data-testid="agent-context-save" onClick={() => draft && save.mutate(draft)} disabled={save.isPending || notesOver || capInvalid}>
              Save agent context
            </Button>
          </div>
        </>
      )}
    </div>
  );
}

registerSettingsSection({
  id: "workspace-agent-context",
  label: "Agent context",
  description: "What each workspace tells a new chat in its first prompt: a snapshot and your agent notes.",
  groupLabel: "Agents",
  icon: <Icons.fileText aria-hidden className="size-3.5" />,
  order: 181,
  render: (ctx) => <WorkspaceAgentContextSection {...ctx} />,
});
