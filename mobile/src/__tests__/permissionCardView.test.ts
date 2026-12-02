// permissionCardView.test.ts: the pure copy rules of the cards -- a resolution never names an option id, the error is
// a plain sentence plus the technical detail, and the deny reason field stays hidden until its toggle opens it.

import { describe, expect, it } from 'vitest';
import {
  MAX_GIT_STAGED_SHOWN,
  errorCopy,
  gitRuleView,
  resolvedCopy,
  showReasonField,
  showReasonToggle,
  visiblePermissionOptions,
} from '../permissionCardView';
import type { PermissionDetail, PermissionOption } from '../permissionRequests';

describe('permissionCardView', () => {
  it('resolved-copy-by-kind', () => {
    expect(resolvedCopy({ by: 'tap', optionKind: 'reject' })).toBe('You denied this');
    expect(resolvedCopy({ by: 'tap', optionKind: 'reject_forever' })).toBe('You denied this');
    expect(resolvedCopy({ by: 'tap', optionKind: 'allow' })).toBe('You allowed this');
    expect(resolvedCopy({ by: 'tap', optionKind: 'allow_once' })).toBe('You allowed this');
    expect(resolvedCopy({ by: 'tap', optionKind: 'ask_user' })).toBe('You answered this');
    expect(resolvedCopy({ by: 'tap', optionKind: '' })).toBe('You answered this');
    expect(resolvedCopy({ by: 'tap', optionKind: undefined })).toBe('You answered this');
    expect(resolvedCopy({ by: 'tap' })).toBe('You answered this');
    // the daemon's resolved event overwrites a tap: a human reason still reads as the person's own answer
    expect(resolvedCopy({ by: 'event', reason: 'human', optionKind: 'reject_once' })).toBe('You denied this');
    expect(resolvedCopy({ by: 'event', reason: 'human', optionKind: 'allow_once' })).toBe('You allowed this');
    expect(resolvedCopy({ by: 'event', reason: 'timeout', optionKind: 'reject_once' })).toBe('Timed out');
    expect(resolvedCopy({ by: 'event', reason: 'policy_deny' })).toBe('Denied by policy');
    expect(resolvedCopy({ by: 'event', reason: 'policy_allow' })).toBe('Allowed by policy');
    expect(resolvedCopy({ by: 'event', reason: 'auto_accept' })).toBe('Auto-accepted');
    expect(resolvedCopy({ by: 'event', reason: 'provider_cancellation' })).toBe('Cancelled by the agent');
    // unknown reason, or an older daemon with none and no tap: plain "Resolved", never the raw wire text
    expect(resolvedCopy({ by: 'event', reason: 'something_new' })).toBe('Resolved');
    expect(resolvedCopy({ by: 'event' })).toBe('Resolved');
    expect(resolvedCopy({ by: 'event', optionKind: 'reject' })).toBe('Resolved');
    expect(resolvedCopy({})).toBe('Resolved');
    expect(resolvedCopy({ optionKind: 'reject' })).toBe('Resolved');
  });

  it('resolved-copy-never-shows-an-option-id', () => {
    const kinds = ['reject', 'reject_once', 'allow', 'allow_forever', 'ask_user', '', undefined];
    const ids = ['', 'deny-1', 'allow_once', 'reject-2', 'chosen:opt-9', undefined];
    for (const by of ['tap', 'event', undefined] as const) {
      for (const kind of kinds) {
        for (const reason of [undefined, 'human', 'timeout', 'deny-1', 'chose:deny-1']) {
          const text = resolvedCopy({ by, optionKind: kind, reason });
          expect(text).not.toContain('?');
          expect(text).not.toContain('chose');
          for (const id of ids) {
            if (!id) continue; // '' is "contained" in every string; the copy is built from no id at all
            expect(text, `${text} vs ${id}`).not.toContain(id);
          }
        }
      }
    }
  });

  it('error-copy-is-plain-with-detail', () => {
    const copy = errorCopy('run.respondPermission: connection closed');
    expect(copy.headline).toBe('Could not send your answer. Try again.');
    expect(copy.detail).toBe('run.respondPermission: connection closed');
    expect(errorCopy('').headline).toBe('Could not send your answer. Try again.');
  });

  it('reason-hidden-until-deny-with-reason', () => {
    expect(showReasonField({ hasReject: true, expanded: false })).toBe(false);
    expect(showReasonField({ hasReject: false, expanded: true })).toBe(false);
    expect(showReasonField({ hasReject: false, expanded: false })).toBe(false);
    expect(showReasonField({ hasReject: true, expanded: true })).toBe(true);
  });

  it('reason-toggle-only-with-reject', () => {
    expect(showReasonToggle(true)).toBe(true);
    expect(showReasonToggle(false)).toBe(false);
  });

  it('git-rule-view-push', () => {
    const detail: PermissionDetail = {
      kind: 'execute',
      command: 'git push origin main',
      gitRule: {
        id: 'git-push',
        class: 'always-ask',
        label: 'git push always needs your approval',
        command: 'git push origin main',
        remote: 'origin',
        branch: 'main',
        perCall: true,
      },
    };
    expect(gitRuleView(detail)).toEqual({
      ruleLine: 'git push always needs your approval',
      command: 'git push origin main',
      targetLine: 'Remote origin · Branch main',
      stagedFiles: [],
      stagedMore: 0,
      note: null,
    });
  });

  it('git-rule-view-force-push', () => {
    const detail: PermissionDetail = {
      kind: 'execute',
      command: 'git push --force origin release/v2',
      gitRule: {
        id: 'git-push-force',
        class: 'always-ask',
        label: 'Force push rewrites remote history and always needs your approval',
        command: 'git push --force origin release/v2',
        remote: 'origin',
        branch: 'release/v2',
        perCall: true,
      },
    };
    expect(gitRuleView(detail)).toEqual({
      ruleLine: 'Force push rewrites remote history and always needs your approval',
      command: 'git push --force origin release/v2',
      targetLine: 'Remote origin · Branch release/v2',
      stagedFiles: [],
      stagedMore: 0,
      note: null,
    });
  });

  it('git-rule-view-commit-with-staged-files-and-cap', () => {
    const files = Array.from({ length: MAX_GIT_STAGED_SHOWN + 3 }, (_, i) => `src/file-${i + 1}.ts`);
    const detail: PermissionDetail = {
      kind: 'execute',
      command: 'git commit -m "feat: add card"',
      gitRule: {
        id: 'git-commit',
        class: 'commit',
        label: 'git commit',
        command: 'git commit -m "feat: add card"',
        branch: 'smind/task-1051',
        perCall: true,
        stagedFiles: files,
        stagedTruncated: true,
      },
    };
    const view = gitRuleView(detail);
    expect(view).toEqual({
      ruleLine: 'git commit · asks before committing',
      command: 'git commit -m "feat: add card"',
      targetLine: 'Branch smind/task-1051',
      stagedFiles: files.slice(0, MAX_GIT_STAGED_SHOWN),
      stagedMore: 4, // 3 clipped locally + 1 for stagedTruncated
      note: null,
    });
  });

  it('git-rule-view-unparsed-note', () => {
    const detail: PermissionDetail = {
      kind: 'execute',
      command: 'eval "git push"',
      gitRule: {
        id: 'git-unparsed',
        class: 'unparsed-git',
        label: 'Unparsed git command always needs your approval',
        command: 'eval "git push"',
        perCall: true,
        note: 'could not fully parse this command; treated as a git operation',
      },
    };
    expect(gitRuleView(detail)).toEqual({
      ruleLine: 'Unparsed git command always needs your approval',
      command: 'eval "git push"',
      targetLine: null,
      stagedFiles: [],
      stagedMore: 0,
      note: 'could not fully parse this command; treated as a git operation',
    });
  });

  it('git-rule-view-absent-for-read-only-or-plain', () => {
    expect(gitRuleView(undefined)).toBeNull();
    expect(gitRuleView({ kind: 'execute', command: 'git status' })).toBeNull();
    expect(gitRuleView({ kind: 'execute', command: 'ls -la' })).toBeNull();
  });

  it('visible-options-hide-always-choices-for-git-rule', () => {
    const opts: PermissionOption[] = [
      { id: 'a1', label: 'Allow', kind: 'allow_once' },
      { id: 'a2', label: 'Always allow', kind: 'allow_always' },
      { id: 'r1', label: 'Deny', kind: 'reject_once' },
      { id: 'r2', label: 'Always deny', kind: 'reject_always' },
    ];
    expect(visiblePermissionOptions(opts, { kind: 'execute', command: 'git status' })).toEqual(opts);
    const gitDetail: PermissionDetail = {
      kind: 'execute',
      command: 'git push',
      gitRule: {
        id: 'git-push',
        class: 'always-ask',
        label: 'git push always needs your approval',
        command: 'git push',
        perCall: true,
      },
    };
    expect(visiblePermissionOptions(opts, gitDetail)).toEqual([
      { id: 'a1', label: 'Allow', kind: 'allow_once' },
      { id: 'r1', label: 'Deny', kind: 'reject_once' },
    ]);
  });
});
