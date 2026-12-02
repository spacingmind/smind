/** "Undo files" sits on a finished turn that is not live. A running turn has no button. */
export function undoFilesVisible(runStatus: string | null | undefined, live: boolean): boolean {
  return runStatus === 'done' && !live;
}

/** Words for a turn.undo refusal. A shared worktree is the one refusal that still offers confirm. */
export function undoRefusalText(reason?: string): string {
  switch (reason) {
    case 'changed_since':
      return 'A file changed after this turn. Nothing was restored.';
    case 'secret_path':
      return 'This turn changed a credential file. Nothing was restored.';
    case 'no_record':
      return "Changes can't be undone yet.";
    case 'too_large':
      return 'This turn changed too much to undo.';
    case 'run_active':
      return 'A run is still going in this task.';
    case 'head_moved':
      return 'The branch moved after this turn. Nothing was restored.';
    case 'turn_committed':
      return 'This turn committed. Nothing was restored.';
    case 'already_undone':
      return 'These files were already undone.';
    case 'shared_worktree':
      return 'Another chat used this worktree during this turn.';
    default:
      return 'Nothing was restored.';
  }
}

/** The confirm the person sees before a real undo. */
export const UNDO_FILES_CONFIRM =
  'This restores the files this turn changed. It does not change the chat, it does not commit, and it does not undo anything outside the worktree.';
