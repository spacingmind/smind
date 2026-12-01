import { describe, expect, it } from 'vitest';
import { UNDO_FILES_CONFIRM, undoFilesVisible, undoRefusalText } from '../undoFiles';

describe('undo files', () => {
  it('mobile_undo_files_only_on_done_turn', () => {
    expect(undoFilesVisible('done', false)).toBe(true);
    for (const status of ['running', 'error', 'stopped', 'interrupted', '']) {
      expect(undoFilesVisible(status, false)).toBe(false);
    }
    expect(undoFilesVisible('done', true)).toBe(false);
    expect(undoFilesVisible(null, false)).toBe(false);
    expect(UNDO_FILES_CONFIRM).toContain('does not change the chat');
    expect(UNDO_FILES_CONFIRM).toContain('does not commit');
    expect(UNDO_FILES_CONFIRM).toContain('outside the worktree');
    expect(undoRefusalText('no_record')).toContain("can't be undone yet");
  });
});