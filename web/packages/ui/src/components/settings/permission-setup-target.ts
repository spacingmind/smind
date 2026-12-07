import { toast } from "@/components/ui/toast";

/** The Settings section id of the permission setup wizard (#1335). */
export const PERMISSION_SETUP_SECTION_ID = "permission-setup";

let target = 0;

/** Remembers which workspace the wizard should open on; read once by the section. */
export function takePermissionSetupTarget(): number {
  const id = target;
  target = 0;
  return id;
}

/** After a project is created: offer the permission setup, never force it. */
export function offerPermissionSetup(workspaceId: number): void {
  toast({
    title: "Choose what agents may do here",
    description: "Set read, write, run, git, network and package permissions for this workspace.",
    durationMs: 12000,
    action: {
      label: "Set up permissions",
      onClick: () => {
        target = workspaceId;
        window.dispatchEvent(new CustomEvent("smind:open-settings", { detail: { sectionId: PERMISSION_SETUP_SECTION_ID } }));
      },
    },
  });
}
