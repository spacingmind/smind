import { Icons, type IconComponent } from "@/lib/icons";
import { cn } from "@/lib/utils";

/** The three live ways to add a project: point at one that exists, create a new folder (C2), or clone a repository (C3). */
export type AddProjectMethod = "open" | "new" | "clone";

/**
 * The "Add project" dialog's How step (C1 D2, C2, C3): "Open a folder",
 * "New project" and "Clone from Git" are live, real buttons
 * (`aria-pressed`); the remaining one shows the shape of the flow but is
 * disabled with a visible "Coming soon" badge -- a plain div with no click
 * handler and no button semantics, so nothing that looks live is dead.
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
  /** Freezes the selection while a method owns the dialog (a running clone, C3): no switching mid-operation. */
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
      <ComingSoonCard testId="add-project-method-session" icon={Icons.history} title="From a past session" />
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

function ComingSoonCard({ testId, icon: Icon, title }: { testId: string; icon: IconComponent; title: string }) {
  return (
    <div
      data-testid={testId}
      aria-disabled="true"
      className="flex items-center gap-2.5 rounded-xl border border-border bg-card p-3 text-foreground-muted"
    >
      <Icon className="size-4 shrink-0" />
      <span className="min-w-0 text-ui-base">{title}</span>
      <span
        className="ml-auto shrink-0 rounded-full bg-muted px-1.5 py-0.5 text-ui-xs text-muted-foreground"
      >
        Coming soon
      </span>
    </div>
  );
}
