import { useEffect, useState } from "react";

import { registerSettingsSection, type SettingsSectionContext } from "@/components/settings/settings-registry";
import { SettingsEmptyCard, SettingsGroup, SettingsList, SettingsListRow, SettingsRow } from "@/components/settings/settings-layout";
import { SettingsWorkspacePicker } from "@/components/settings/settings-workspace-picker";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/confirm-dialog";
import { FormError } from "@/components/ui/form-error";
import { Input } from "@/components/ui/input";
import { LoadingRows } from "@/components/ui/loading-rows";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { StatusBadge } from "@/components/ui/status-badge";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  MEMORY_BODY_MAX_BYTES,
  MEMORY_KINDS,
  useActivateMemory,
  useDeleteMemory,
  useMemoryEntries,
  useSetMemory,
  type MemoryEntry,
  type MemoryKind,
  type MemoryStatus,
} from "@/hooks/use-agent-memory";
import { useWorkspaceTree } from "@/hooks/use-workspace-tree";
import { Icons } from "@/lib/icons";
import { formatRelativeTime } from "@/lib/relative-time";

const TEXTAREA_CLASS =
  "min-h-20 w-full resize-y rounded-lg border border-input-border bg-input px-2.5 py-1.5 text-ui-base outline-none placeholder:text-foreground-subtlest hover:border-input-border-hover focus-visible:border-input-border-focused focus-visible:bg-input-focused";

/** How long the search box waits after the last key before asking the daemon. */
const SEARCH_DEBOUNCE_MS = 250;

const KIND_LABEL: Record<MemoryKind, string> = {
  fact: "Fact",
  preference: "Preference",
  decision: "Decision",
  open_question: "Open question",
};

function byteLength(s: string): number {
  return new TextEncoder().encode(s).length;
}

/** "You" for the Human's own entries, "An agent (task 12)" for an agent's; any other author string is shown as is. */
export function memoryAuthorLabel(author: string): string {
  if (author === "human") return "You";
  const m = /^agent:task:(\d+)$/.exec(author);
  return m ? `An agent (task ${m[1]})` : author;
}

function KindSelect({ value, onChange, testId }: { value: MemoryKind; onChange: (k: MemoryKind) => void; testId: string }) {
  return (
    <Select value={value} onValueChange={(v) => onChange(v as MemoryKind)}>
      <SelectTrigger aria-label="Kind" data-testid={testId} className="w-40">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {MEMORY_KINDS.map((k) => (
          <SelectItem key={k} value={k}>
            {KIND_LABEL[k]}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/** Kind + body editor shared by Add and Edit; the byte count and limit come from the store's own cap. */
function EntryEditor({
  kind,
  body,
  onKind,
  onBody,
  testId,
}: {
  kind: MemoryKind;
  body: string;
  onKind: (k: MemoryKind) => void;
  onBody: (b: string) => void;
  testId: string;
}) {
  const bytes = byteLength(body);
  return (
    <div className="flex flex-col gap-2">
      <KindSelect value={kind} onChange={onKind} testId={`${testId}-kind`} />
      <textarea aria-label="Entry text" data-testid={`${testId}-body`} className={TEXTAREA_CLASS} value={body} onChange={(e) => onBody(e.target.value)} />
      <p className={`text-ui-sm ${bytes > MEMORY_BODY_MAX_BYTES ? "text-destructive" : "text-foreground-muted"}`} data-testid={`${testId}-bytes`}>
        {`${bytes} of ${MEMORY_BODY_MAX_BYTES} bytes`}
      </p>
    </div>
  );
}

function AddEntry({ workspaceId }: { workspaceId: number }) {
  const set = useSetMemory();
  const [kind, setKind] = useState<MemoryKind>("fact");
  const [body, setBody] = useState("");
  const tooLong = byteLength(body) > MEMORY_BODY_MAX_BYTES;
  return (
    <SettingsGroup title="Add an entry" description="Your entries are active at once and read into every new chat of this workspace." testId="memory-add">
      <SettingsRow label="New entry">
        <EntryEditor kind={kind} body={body} onKind={setKind} onBody={setBody} testId="memory-add" />
        {set.error && <FormError message={set.error.message} testId="memory-add-error" />}
        <div className="mt-2">
          <Button
            type="button"
            size="sm"
            data-testid="memory-add-save"
            disabled={set.isPending || body.trim() === "" || tooLong}
            onClick={() =>
              set.mutate(
                { workspaceId, kind, body },
                {
                  onSuccess: () => {
                    setBody("");
                    setKind("fact");
                  },
                },
              )
            }
          >
            Add entry
          </Button>
        </div>
      </SettingsRow>
    </SettingsGroup>
  );
}

function EntryRow({ entry, onDelete }: { entry: MemoryEntry; onDelete: (e: MemoryEntry) => void }) {
  const set = useSetMemory();
  const activate = useActivateMemory();
  const [editing, setEditing] = useState(false);
  const [kind, setKind] = useState<MemoryKind>(entry.kind);
  const [body, setBody] = useState(entry.body);
  const id = `memory-${entry.id}`;
  const tooLong = byteLength(body) > MEMORY_BODY_MAX_BYTES;

  const startEdit = () => {
    setKind(entry.kind);
    setBody(entry.body);
    set.reset();
    setEditing(true);
  };

  return (
    <SettingsListRow testId={id}>
      <div className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <StatusBadge status="neutral" data-testid={`${id}-kind`}>
            {KIND_LABEL[entry.kind] ?? entry.kind}
          </StatusBadge>
          <StatusBadge status="neutral" data-testid={`${id}-scope`}>
            {entry.scope === "task" && entry.taskId ? `Task ${entry.taskId}` : "Workspace"}
          </StatusBadge>
          {entry.status === "pending" && (
            <StatusBadge status="warning" data-testid={`${id}-pending`}>
              Waits for your approval
            </StatusBadge>
          )}
        </div>
        {editing ? (
          <>
            <EntryEditor kind={kind} body={body} onKind={setKind} onBody={setBody} testId={`${id}-edit`} />
            {set.error && <FormError message={set.error.message} testId={`${id}-edit-error`} />}
            <div className="flex gap-2">
              <Button
                type="button"
                size="sm"
                data-testid={`${id}-edit-save`}
                disabled={set.isPending || body.trim() === "" || tooLong}
                onClick={() => set.mutate({ id: entry.id, version: entry.version, kind, body }, { onSuccess: () => setEditing(false) })}
              >
                Save
              </Button>
              <Button type="button" size="sm" variant="ghost" data-testid={`${id}-edit-cancel`} onClick={() => setEditing(false)}>
                Cancel
              </Button>
            </div>
          </>
        ) : (
          <p data-testid={`${id}-body`} className="whitespace-pre-wrap break-words text-ui-base text-foreground">
            {entry.body}
          </p>
        )}
        <p data-testid={`${id}-meta`} className="text-ui-sm text-foreground-muted">
          {`${memoryAuthorLabel(entry.author)}, version ${entry.version}, updated ${formatRelativeTime(entry.updatedAt)}.`}
        </p>
        {activate.error && <FormError message={activate.error.message} testId={`${id}-approve-error`} />}
        {!editing && (
          <div className="flex flex-wrap gap-2">
            {entry.status === "pending" && (
              <Button
                type="button"
                size="sm"
                data-testid={`${id}-approve`}
                disabled={activate.isPending}
                onClick={() => activate.mutate({ id: entry.id, version: entry.version })}
              >
                Approve
              </Button>
            )}
            <Button type="button" size="sm" variant="outline" data-testid={`${id}-edit`} onClick={startEdit}>
              Edit
            </Button>
            <Button type="button" size="sm" variant="outline" data-testid={`${id}-delete`} onClick={() => onDelete(entry)}>
              Delete
            </Button>
          </div>
        )}
      </div>
    </SettingsListRow>
  );
}

function EntryList({ workspaceId, status, query, onDelete }: { workspaceId: number; status: MemoryStatus; query: string; onDelete: (e: MemoryEntry) => void }) {
  const entries = useMemoryEntries(workspaceId, status, query);
  if (entries.isPending) return <LoadingRows />;
  if (entries.isError) return <FormError message={`Could not load the memory: ${entries.error.message}`} testId="memory-error" />;
  const list = entries.data ?? [];
  if (list.length === 0) {
    return (
      <SettingsEmptyCard
        testId={`memory-empty-${status}`}
        title={query ? "No entries match" : status === "pending" ? "Nothing waits for approval" : "No memory yet"}
        description={
          query
            ? "Every word you typed must be in an entry's text."
            : status === "pending"
              ? "Agent entries of the kinds that need approval (decisions by default) wait here until you approve them."
              : "Agents add facts, preferences, decisions and open questions here as they work, and so can you."
        }
      />
    );
  }
  return (
    <SettingsList testId={`memory-list-${status}`} aria-label={status === "pending" ? "Pending entries" : "Active entries"}>
      {list.map((e) => (
        <EntryRow key={`${e.id}:${e.version}`} entry={e} onDelete={onDelete} />
      ))}
    </SettingsList>
  );
}

/**
 * Settings -> Memory (#1293): the Human's review of the scoped agent memory. Per workspace: the active
 * entries every new chat reads, the agent entries that wait for approval, and the Human's own add, edit
 * (compare-and-set: a stale version is refused, never overwritten), approve and delete. Entry text is
 * shown as plain text; it is data agents wrote, never markup.
 */
function MemorySection(_ctx: SettingsSectionContext) {
  const { workspaces: wsTree } = useWorkspaceTree();
  const workspaces = wsTree ?? [];
  const [workspaceId, setWorkspaceId] = useState(0);
  const [status, setStatus] = useState<MemoryStatus>("active");
  const [search, setSearch] = useState("");
  const [query, setQuery] = useState("");
  const [deleting, setDeleting] = useState<MemoryEntry | null>(null);
  const del = useDeleteMemory();
  const pending = useMemoryEntries(workspaceId, "pending", "");

  useEffect(() => {
    if (workspaceId === 0 && workspaces.length > 0) setWorkspaceId(workspaces[0].ID);
  }, [workspaceId, workspaces]);

  useEffect(() => {
    const t = setTimeout(() => setQuery(search.trim()), SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(t);
  }, [search]);

  if (wsTree === null) return <LoadingRows />;
  if (workspaces.length === 0) {
    return <SettingsEmptyCard title="No workspaces" description="Create a workspace; its agents' memory shows here." testId="memory-no-workspaces" />;
  }

  const wsChoices = workspaces.map((w) => ({ id: w.ID, title: w.Title || `Workspace ${w.ID}` }));
  const pendingCount = pending.data?.length ?? 0;

  return (
    <div className="flex min-w-0 flex-col gap-6" data-testid="settings-section-memory">
      <SettingsGroup>
        <SettingsRow
          label="Workspace"
          description="The workspace whose memory you review."
          control={<SettingsWorkspacePicker workspaces={wsChoices} value={workspaceId} onChange={setWorkspaceId} testId="memory-workspace" />}
        />
      </SettingsGroup>

      {workspaceId > 0 && <AddEntry key={workspaceId} workspaceId={workspaceId} />}

      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <Tabs value={status} onValueChange={(v) => setStatus(v as MemoryStatus)}>
            <TabsList variant="flat" aria-label="Memory entries">
              <TabsTrigger value="active" data-testid="memory-tab-active">
                Active
              </TabsTrigger>
              <TabsTrigger value="pending" data-testid="memory-tab-pending">
                Pending
                {pendingCount > 0 && (
                  <span data-testid="memory-pending-count" className="tabular-nums text-foreground-subtle">
                    {pendingCount}
                  </span>
                )}
              </TabsTrigger>
            </TabsList>
          </Tabs>
          <Input aria-label="Search memory" data-testid="memory-search" className="w-full max-w-xs" placeholder="Search entries" value={search} onChange={(e) => setSearch(e.target.value)} />
        </div>
        {workspaceId > 0 && <EntryList workspaceId={workspaceId} status={status} query={query} onDelete={setDeleting} />}
      </div>

      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => {
          if (open) return;
          setDeleting(null);
          del.reset();
        }}
        title="Delete this memory entry?"
        description="The entry and its history are removed for good. New chats no longer read it. It cannot be undone."
        confirmLabel="Delete"
        pendingLabel="Deleting…"
        pending={del.isPending}
        error={del.error?.message}
        testId="memory-delete-dialog"
        confirmTestId="memory-delete-confirm"
        onConfirm={() => deleting && del.mutate({ id: deleting.id }, { onSuccess: () => setDeleting(null) })}
      />
    </div>
  );
}

registerSettingsSection({
  id: "memory",
  toolSet: "memory",
  label: "Memory",
  groupLabel: "Agents",
  description: "What agents remember across sessions in each workspace. Review, edit, approve or delete it.",
  order: 182,
  icon: <Icons.thinking aria-hidden className="size-3.5" />,
  render: (ctx) => <MemorySection {...ctx} />,
});
