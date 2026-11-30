import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { FolderPickerDialog } from "@/components/folder-picker-dialog";
import { FormError } from "@/components/ui/form-error";
import { Input } from "@/components/ui/input";
import { pathProblem } from "@/lib/project-path";
import { Icons } from "@/lib/icons";
import { cn } from "@/lib/utils";
import type { WsClient } from "@/lib/ws-client";

/** What the dialog reads out of this step: the parent to create in, the folder's name, git, the optional title. */
export interface NewFolderValue {
  parent: string;
  name: string;
  git: boolean;
  title: string;
}

/** The step's starting value: nothing typed, git on (ADR-0063 choice 7). */
export const NEW_FOLDER_EMPTY: NewFolderValue = { parent: "", name: "", git: true, title: "" };

/** Why a typed parent cannot be created in, as the sentence shown under the field (`~` still counts: it expands before submit). */
export function newParentProblem(parent: string): string | null {
  const problem = pathProblem(parent.trim());
  if (problem === "empty") return "Choose where to create it.";
  if (problem === "relative") return "Use an absolute path, or start with ~.";
  return null;
}

/** Why a typed folder name cannot be one path segment, as the sentence shown under the field. */
export function folderNameProblem(name: string): string | null {
  if (name === "") return "Folder name is required.";
  if (name === "." || name === "..") return "The name cannot be \".\" or \"..\".";
  if (name.includes("/") || name.includes("\\")) return "The name cannot contain \"/\" or \"\\\".";
  if (name.includes("\x00")) return "The name cannot contain a NUL character.";
  if (name.trim() !== name) return "The name cannot start or end with a space.";
  return null;
}

/**
 * The "Add project" dialog's details for the "New project" method (C2): the
 * parent folder to create in (typed, or picked with the in-app chooser), the
 * new folder's name, and the git checkbox -- on by default, never locked
 * (ADR-0063 choice 7: unchecking creates a plain folder whose tasks run in
 * place). The optional Name sits behind its own disclosure, exactly as
 * OpenFolderStep does it. Controlled by the dialog: the value lives there so
 * submit and the error row see the same state. Nothing is judged client-side
 * beyond the shape of the two strings; the daemon is the authority on what
 * exists on the host.
 */
export function NewFolderStep({
  client,
  value,
  onChange,
  recentPaths = [],
  showErrors = false,
}: {
  client: WsClient | null;
  value: NewFolderValue;
  onChange: (next: NewFolderValue) => void;
  /** Parent directories of already-registered workspaces, for the folder picker's quick-jump row. */
  recentPaths?: string[];
  /** Shows the field errors even for untouched fields: the dialog's submit attempt (validation on submit, not while typing). */
  showErrors?: boolean;
}) {
  const [pickerOpen, setPickerOpen] = useState(false);
  const [titleOpen, setTitleOpen] = useState(false);
  const [parentTouched, setParentTouched] = useState(false);
  const [nameTouched, setNameTouched] = useState(false);
  // Only validate non-empty values on blur so moving focus from an untouched
  // empty field (e.g. clicking Browse… or the git checkbox first) neither
  // scolds the user nor shifts the layout mid-click; missing-field errors show
  // on submit (`showErrors`).
  const parentError = showErrors || (parentTouched && value.parent !== "") ? newParentProblem(value.parent) : null;
  const nameError = showErrors || (nameTouched && value.name !== "") ? folderNameProblem(value.name) : null;

  return (
    <div className="grid gap-2">
      <label htmlFor="add-project-new-parent" className="text-ui-base font-medium">
        Create in
      </label>
      <div className="flex gap-2">
        <Input
          id="add-project-new-parent"
          data-testid="add-project-new-parent-input"
          placeholder="/path/to/parent"
          value={value.parent}
          onChange={(e) => onChange({ ...value, parent: e.target.value })}
          onBlur={() => setParentTouched(true)}
          autoFocus
          className="flex-1"
        />
        <Button
          type="button"
          variant="outline"
          data-testid="add-project-new-parent-browse"
          onClick={() => setPickerOpen(true)}
        >
          Browse…
        </Button>
      </div>
      <FormError message={parentError} size="sm" testId="add-project-new-parent-error" silent />

      <label htmlFor="add-project-new-name" className="text-ui-base font-medium">
        Folder name
      </label>
      <Input
        id="add-project-new-name"
        data-testid="add-project-new-name-input"
        placeholder="my-project"
        value={value.name}
        onChange={(e) => onChange({ ...value, name: e.target.value })}
        onBlur={() => setNameTouched(true)}
      />
      <FormError message={nameError} size="sm" testId="add-project-new-name-error" silent />

      <div className="flex items-start gap-2 text-ui-sm text-foreground">
        <Checkbox
          id="add-project-new-git"
          data-testid="add-project-new-git-toggle"
          aria-describedby="add-project-new-git-hint"
          checked={value.git}
          onCheckedChange={(on) => onChange({ ...value, git: on === true })}
          className="mt-0.5"
        />
        <div className="flex flex-col">
          <label htmlFor="add-project-new-git" className="cursor-pointer">
            Track changes with git
          </label>
          <span id="add-project-new-git-hint" data-testid="add-project-new-git-hint" className="text-foreground-muted">
            Unchecked, sMind creates a plain folder and runs tasks in it directly.
          </span>
        </div>
      </div>

      <div>
        <button
          type="button"
          data-testid="add-project-new-title-toggle"
          aria-expanded={titleOpen}
          onClick={() => setTitleOpen(!titleOpen)}
          className="flex items-center gap-1 text-ui-sm text-foreground-muted outline-none focus-visible:ring-3 focus-visible:ring-ring/50 rounded-md"
        >
          <Icons.chevronDown
            aria-hidden
            className={cn("size-3.5 shrink-0 transition-transform", titleOpen ? "" : "-rotate-90")}
          />
          Name (optional)
        </button>
        {titleOpen && (
          <Input
            id="add-project-new-title"
            data-testid="add-project-new-title-input"
            placeholder="Defaults to the folder name"
            value={value.title}
            onChange={(e) => onChange({ ...value, title: e.target.value })}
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
