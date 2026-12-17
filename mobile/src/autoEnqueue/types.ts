// The wire shapes of workspace.autoEnqueue.get/set (#1420): set is false while the daemon default applies.

export interface AutoEnqueueSetting {
  workspaceId: number;
  enabled: boolean;
  set: boolean;
  updatedBy?: string;
  updatedAt?: string;
}

export interface WorkspaceAutoEnqueue {
  setting: AutoEnqueueSetting;
  default: boolean;
  integrationBranch?: string;
}
