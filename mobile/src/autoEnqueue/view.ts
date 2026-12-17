// view.ts turns one workspace's auto-enqueue answer into the line under its switch (plain data, no UI).

import { WorkspaceAutoEnqueue } from './types';

export const AUTO_ENQUEUE_INTRO = 'When a pull request’s head passes validation, smind can queue it by itself. Turn it off for a workspace to queue by hand.';

export function autoEnqueueNote(a: WorkspaceAutoEnqueue): string {
  const state = `${a.setting.enabled ? 'On' : 'Off'}${a.setting.set ? '' : ' (default)'}`;
  if (!a.setting.enabled) return `${state}. Pull requests wait for you to queue them.`;
  return `${state}. A validated pull request${a.integrationBranch ? ` into ${a.integrationBranch}` : ''} is queued by itself.`;
}
