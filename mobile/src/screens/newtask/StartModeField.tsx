// StartModeField is the ADR-0039 G4 slot: where "Branch / PR / issue"
// start-mode inputs will land. HEAD (today's only StartMode) needs no
// input, so the slot renders nothing -- adding a variant is a new
// component here, not a rewrite of NewTaskScreen.

import type { StartMode, Workspace } from '../../api';
import { workspaceHasGit } from '../../vcs';

export function StartModeField({ workspace, start, onChange }: { workspace?: Workspace; start: StartMode; onChange: (start: StartMode) => void }) {
  if (workspace && !workspaceHasGit(workspace)) return null;
  void start;
  void onChange;
  return null;
}
