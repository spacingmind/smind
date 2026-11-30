import { useEffect, useState, type RefObject } from "react";

import { GitHubRepoPicker } from "@/components/add-project/github-repo-picker";
import { Button } from "@/components/ui/button";
import { FolderPickerDialog } from "@/components/folder-picker-dialog";
import { FormError } from "@/components/ui/form-error";
import { Input } from "@/components/ui/input";
import { folderNameProblem, newParentProblem } from "@/components/add-project/new-folder-step";
import { Icons } from "@/lib/icons";
import { cn } from "@/lib/utils";
import type { WsClient } from "@/lib/ws-client";

/** What the dialog reads out of this step: the repository URL, the parent to clone into, the folder's name, the optional title. */
export interface CloneValue {
  url: string;
  parent: string;
  name: string;
  title: string;
}

/** The step's starting value: nothing typed and nothing remembered -- the destination is asked for every clone (C3). */
export const CLONE_EMPTY: CloneValue = { url: "", parent: "", name: "", title: "" };

/** owner/repo, the one shorthand the daemon itself expands (to https://github.com/owner/repo.git). */
const SHORTHAND_RE = /^[A-Za-z0-9_][A-Za-z0-9_.-]*\/[A-Za-z0-9_][A-Za-z0-9_.-]*$/;

/** Why a typed URL cannot be cloned, as the sentence shown under the field. Only emptiness is judged here: the daemon owns the scheme, transport and credential refusals (C3 AC2). */
export function cloneUrlProblem(url: string): string | null {
  if (url.trim() === "") return "Repository URL is required.";
  return null;
}

/** The https URL an owner/repo shorthand stands for, exactly what the daemon clones; null for anything else. */
export function shorthandExpansion(raw: string): string | null {
  const url = raw.trim();
  if (!SHORTHAND_RE.test(url)) return null;
  const trimmed = url.endsWith(".git") ? url.slice(0, -4) : url;
  return `https://github.com/${trimmed}.git`;
}

/** The repository's name as the URL implies it (its last path segment, any ".git" dropped); null while the URL names none. */
export function repoNameFromUrl(raw: string): string | null {
  const url = raw.trim();
  if (url === "") return null;
  let tail = url;
  const scheme = /^[A-Za-z][A-Za-z0-9+.-]*:\/\//.exec(tail);
  if (scheme) {
    // https://host/owner/repo.git or ssh://git@host/owner/repo.git: the path follows the host.
    const hostEnd = tail.indexOf("/", scheme[0].length);
    if (hostEnd === -1) return null;
    tail = tail.slice(hostEnd + 1);
  } else if (/^[^@\s/:]+@[^@\s/:]+:/.test(tail)) {
    // The scp form user@host:owner/repo.git: the path follows the colon.
    tail = tail.slice(tail.indexOf(":") + 1);
  }
  const parts = tail.split("/").filter((part) => part !== "" && part !== ".");
  const last = parts[parts.length - 1];
  if (last === undefined || last === "..") return null;
  return last.endsWith(".git") ? last.slice(0, -4) : last;
}

/** The git host the URL names ("github.com"), for the sign-in sentence an authentication failure shows; null when it cannot be read. */
export function cloneHostFromUrl(raw: string): string | null {
  const url = raw.trim();
  const withScheme = /^[A-Za-z][A-Za-z0-9+.-]*:\/\/(?:[^@/\s]+@)?([^@/\s:]+)/.exec(url);
  if (withScheme) return withScheme[1];
  const scp = /^[^@\s/:]+@([^@\s/:]+):/.exec(url);
  if (scp) return scp[1];
  if (SHORTHAND_RE.test(url)) return "github.com";
  return null;
}

/**
 * The "Add project" dialog's details for the "Clone from Git" method (C3):
 * the repository URL (an owner/repo shorthand is accepted, with the https
 * URL it stands for as its hint), the parent folder to clone into (typed,
 * or picked with the in-app chooser -- asked for every clone, never
 * remembered), the new folder's name (derived from the URL until it is
 * edited by hand), and the optional Name disclosure, exactly as the other
 * steps do it. Controlled by the dialog: the value lives there so submit
 * and the error row see the same state. Nothing is judged client-side
 * beyond the shape of the strings; the daemon is the authority on the URL
 * and the destination.
 */
export function CloneStep({
  client,
  value,
  onChange,
  hostName,
  onNavigateSettings,
  closeGitHubPickerRef,
  recentPaths = [],
  showErrors = false,
  disabled = false,
}: {
  client: WsClient | null;
  hostName: string;
  onNavigateSettings?: () => void;
  closeGitHubPickerRef?: RefObject<(() => void) | null>;
  value: CloneValue;
  onChange: (next: CloneValue) => void;
  /** Parent directories of already-registered workspaces, for the folder picker's quick-jump row. */
  recentPaths?: string[];
  /** Shows the field errors even for untouched fields: the dialog's submit attempt (validation on submit, not while typing). */
  showErrors?: boolean;
  /** Freezes inputs while a clone is running so the displayed target matches the in-flight operation. */
  disabled?: boolean;
}) {
  const [githubPickerOpen, setGithubPickerOpen] = useState(false);
  useEffect(() => {
    if (!closeGitHubPickerRef) return;
    closeGitHubPickerRef.current = githubPickerOpen ? () => setGithubPickerOpen(false) : null;
    return () => {
      closeGitHubPickerRef.current = null;
    };
  }, [githubPickerOpen, closeGitHubPickerRef]);
  const [pickerOpen, setPickerOpen] = useState(false);
  const [titleOpen, setTitleOpen] = useState(false);
  const [parentTouched, setParentTouched] = useState(false);
  const [nameTouched, setNameTouched] = useState(false);
  // The folder name follows the URL until the person edits it by hand; after that it is theirs (C3).
  const [nameEdited, setNameEdited] = useState(false);
  const parentError = showErrors || (parentTouched && value.parent !== "") ? newParentProblem(value.parent) : null;
  const nameError = showErrors || (nameTouched && value.name !== "") ? folderNameProblem(value.name) : null;
  const urlError = showErrors ? cloneUrlProblem(value.url) : null;
  const hint = shorthandExpansion(value.url);

  function changeUrl(url: string): void {
    const derived = repoNameFromUrl(url);
    onChange({ ...value, url, name: nameEdited || derived === null ? value.name : derived });
  }

  return (
    <div className="grid gap-2">
      <div className="flex items-center justify-between gap-2">
        <label htmlFor="add-project-clone-url" className="text-ui-base font-medium">
          Repository URL
        </label>
        <Button
          type="button"
          variant="quiet"
          size="sm"
          data-testid="add-project-clone-github-toggle"
          aria-expanded={githubPickerOpen}
          disabled={disabled}
          onClick={() => setGithubPickerOpen(!githubPickerOpen)}
        >
          Pick from GitHub
        </Button>
      </div>
      {githubPickerOpen && (
        <GitHubRepoPicker
          client={client}
          hostName={hostName}
          disabled={disabled}
          onNavigateSettings={onNavigateSettings}
          onClose={() => setGithubPickerOpen(false)}
          onPick={(repo, protocol) => {
            const url = protocol === "ssh" && repo.sshUrl ? repo.sshUrl : repo.cloneUrl;
            onChange({ ...value, url, name: nameEdited ? value.name : repo.fullName.split("/").at(-1)! });
            setGithubPickerOpen(false);
          }}
        />
      )}
      <Input
        id="add-project-clone-url"
        data-testid="add-project-clone-url-input"
        placeholder="https://github.com/owner/repo or owner/repo"
        value={value.url}
        onChange={(e) => changeUrl(e.target.value)}
        disabled={disabled}
        autoFocus
      />
      {hint && (
        <p data-testid="add-project-clone-url-hint" className="text-ui-sm text-foreground-muted">
          Clones {hint}
        </p>
      )}
      <FormError message={urlError} size="sm" testId="add-project-clone-url-error" silent />

      <label htmlFor="add-project-clone-parent" className="text-ui-base font-medium">
        Clone into
      </label>
      <div className="flex gap-2">
        <Input
          id="add-project-clone-parent"
          data-testid="add-project-clone-parent-input"
          placeholder="/path/to/parent"
          value={value.parent}
          onChange={(e) => onChange({ ...value, parent: e.target.value })}
          onBlur={() => setParentTouched(true)}
          disabled={disabled}
          className="flex-1"
        />
        <Button
          type="button"
          variant="outline"
          data-testid="add-project-clone-parent-browse"
          disabled={disabled}
          onClick={() => setPickerOpen(true)}
        >
          Browse…
        </Button>
      </div>
      <FormError message={parentError} size="sm" testId="add-project-clone-parent-error" silent />

      <label htmlFor="add-project-clone-name" className="text-ui-base font-medium">
        Folder name
      </label>
      <Input
        id="add-project-clone-name"
        data-testid="add-project-clone-name-input"
        placeholder="my-project"
        value={value.name}
        onChange={(e) => {
          setNameEdited(true);
          onChange({ ...value, name: e.target.value });
        }}
        onBlur={() => setNameTouched(true)}
        disabled={disabled}
      />
      <FormError message={nameError} size="sm" testId="add-project-clone-name-error" silent />

      <div>
        <button
          type="button"
          data-testid="add-project-clone-title-toggle"
          aria-expanded={titleOpen}
          disabled={disabled}
          onClick={() => setTitleOpen(!titleOpen)}
          className="flex items-center gap-1 text-ui-sm text-foreground-muted outline-none focus-visible:ring-3 focus-visible:ring-ring/50 rounded-md disabled:opacity-50"
        >
          <Icons.chevronDown
            aria-hidden
            className={cn("size-3.5 shrink-0 transition-transform", titleOpen ? "" : "-rotate-90")}
          />
          Name (optional)
        </button>
        {titleOpen && (
          <Input
            id="add-project-clone-title"
            data-testid="add-project-clone-title-input"
            placeholder="Defaults to the folder name"
            value={value.title}
            onChange={(e) => onChange({ ...value, title: e.target.value })}
            disabled={disabled}
            className="mt-2"
          />
        )}
      </div>
      <FolderPickerDialog
        client={client}
        open={pickerOpen}
        onOpenChange={setPickerOpen}
        onSelect={(selected) => onChange({ ...value, parent: selected })}
        recentPaths={recentPaths}
      />
    </div>
  );
}
