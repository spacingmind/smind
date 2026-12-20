import { createPreferenceStore } from "@/stores/create-preference-store";
import { readSidebarHideOtherClients, writeSidebarHideOtherClients } from "@/lib/sidebar-preferences";

/** The sidebar's "Only workspaces added here" filter (issue 1142), one shared copy so every reader sees the toggle live. */
export const useSidebarOtherClientsStore = createPreferenceStore(readSidebarHideOtherClients, writeSidebarHideOtherClients);
