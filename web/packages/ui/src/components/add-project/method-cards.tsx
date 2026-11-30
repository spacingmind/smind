import { Icons, type IconComponent } from "@/lib/icons";
import { cn } from "@/lib/utils";

/** The four live ways to add a project: point at one that exists, create a new folder (C2), clone a repository (C3), or pick one from a past session (C5). */
export type AddProjectMethod = "open" | "new" | "clone" | "session";

/**
 * The "Add project" dialog's How step (C1 D2, C2, C3, C5): "Open a folder",
 * "New project", "Clone from Git" and "From a past session" are live, real
 * buttons (`aria-pressed`) -- the dialog swaps the details step for whichever
 * is picked.
 */
export function MethodCards({
  method,
  onSelect,
  disabled = false,
}: {
  /** The selected live method; "open" is the preselection. */
  method: AddProjectMethod;
  /** Switches the live method (the dialog swaps the details step and clears its error). */
  onSelect: (method: AddProjectMethod) => void;
  /** Freezes the selection while a method owns the dialog (a running clone, C3; a row being added, C5): no switching mid-operation. */
  disabled?: boolean;
}) {
  return (
    <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
      <LiveCard
        testId="add-project-method-open"
        icon={Icons.folderOpen}
        title="Open a folder"
        pressed={method === "open"}
        disabled={disabled}
        onSelect={() => onSelect("open")}
      />
      <LiveCard
        testId="add-project-method-new"
        icon={Icons.folderAdd}
        title="New project"
        pressed={method === "new"}
        disabled={disabled}
        onSelect={() => onSelect("new")}
      />
      <LiveCard
        testId="add-project-method-clone"
        icon={Icons.branch}
        title="Clone from Git"
        pressed={method === "clone"}
        disabled={disabled}
        onSelect={() => onSelect("clone")}
      />
      <LiveCard
        testId="add-project-method-session"
        icon={Icons.history}
        title="From a past session"
        pressed={method === "session"}
        disabled={disabled}
        onSelect={() => onSelect("session")}
      />
    </div>
  );
}

function LiveCard({
  testId,
  icon: Icon,
  title,
  pressed,
  disabled,
  onSelect,
}: {
  testId: string;
  icon: IconComponent;
  title: string;
  pressed: boolean;
  disabled?: boolean;
  onSelect: () => void;
}) {
  return (
    <button
      type="button"
      data-testid={testId}
      aria-pressed={pressed}
      disabled={disabled}
      onClick={onSelect}
      className={cn(
        "flex items-center gap-2.5 rounded-xl border p-3 text-left outline-none transition-colors focus-visible:ring-3 focus-visible:ring-ring/50 disabled:pointer-events-none disabled:opacity-50",
        pressed ? "border-primary bg-accent" : "border-foreground/30 bg-card hover:border-foreground/50",
      )}
    >
      <Icon className={cn("size-4 shrink-0", pressed ? "text-foreground" : "text-foreground-muted")} />
      <span className="min-w-0 text-ui-base font-medium text-foreground">{title}</span>
    </button>
  );
}
