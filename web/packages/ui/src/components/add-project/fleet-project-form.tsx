import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useDaemonConnection } from "@/lib/query/daemon-query-provider";
import { queryKeys } from "@/lib/query-keys";

/** remote.write {op: "project"}'s answer: the new workspace on the host. */
interface ProjectResult {
  workspaceId?: number;
  path?: string;
}

/**
 * Adds a project on a connected host (issue 1142): a new folder directly inside one of the folders the host's own
 * grant names (`projectRoots`), registered there as a workspace that this computer may then create tasks in. The
 * host decides everything: the root must be one it listed, and it refuses any other.
 */
export function FleetProjectForm({ hostId, hostName, roots }: { hostId: string; hostName: string; roots: string[] }) {
  const { client } = useDaemonConnection();
  const queryClient = useQueryClient();
  const [root, setRoot] = useState(roots[0] ?? "");
  const [name, setName] = useState("");
  const [git, setGit] = useState(true);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<string | null>(null);

  const submit = async () => {
    if (!client || pending) return;
    const folder = name.trim();
    if (!folder) {
      setError("Name the new folder.");
      return;
    }
    setPending(true);
    setError(null);
    try {
      const res = await client.call<ProjectResult>("remote.write", { host: hostId, op: "project", root, name: folder, git });
      setDone(res?.path || folder);
      setName("");
      void queryClient.invalidateQueries({ queryKey: queryKeys.remoteWorkspaces(hostId) });
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setPending(false);
    }
  };

  return (
    // A div, not a form: the step sits inside the dialog's own form, and Enter here must add on the host, not
    // submit the dialog.
    <div data-testid={`add-project-fleet-form-${hostId}`} className="flex flex-col gap-2 border-t border-border px-3 py-2.5">
      <div className="flex flex-col gap-1 text-ui-sm text-foreground-muted">
        <span>Inside</span>
        <Select value={root} onValueChange={setRoot}>
          <SelectTrigger data-testid={`add-project-fleet-root-${hostId}`} aria-label="Folder to add the project in" className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {roots.map((r) => (
              <SelectItem key={r} value={r}>
                {r}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <label className="flex flex-col gap-1 text-ui-sm text-foreground-muted">
        New folder name
        <Input
          data-testid={`add-project-fleet-name-${hostId}`}
          value={name}
          onChange={(e) => setName(e.target.value)}
          onKeyDown={(e) => {
            if (e.key !== "Enter") return;
            e.preventDefault();
            void submit();
          }}
          placeholder="my-project"
        />
      </label>
      <label className="flex items-center gap-2 text-ui-sm text-foreground">
        <Checkbox data-testid={`add-project-fleet-git-${hostId}`} checked={git} onCheckedChange={(on) => setGit(on === true)} />
        <span>Start a git repository</span>
      </label>
      {error && (
        <p role="alert" data-testid={`add-project-fleet-error-${hostId}`} className="text-ui-sm text-destructive">
          {error}
        </p>
      )}
      {done && (
        <p data-testid={`add-project-fleet-done-${hostId}`} className="text-ui-sm text-foreground">
          Added {done} on {hostName}. New tasks can run there from the New task dialog.
        </p>
      )}
      <Button type="button" size="sm" onClick={() => void submit()} disabled={pending || !root} data-testid={`add-project-fleet-submit-${hostId}`} className="self-end">
        {pending ? "Adding…" : `Add on ${hostName}`}
      </Button>
    </div>
  );
}
