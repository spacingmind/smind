// runFooter.test.ts covers describeRunFooter's wording (the port of web
// PR #373 / ADR-0027 D13): disposition-driven sentences for done runs cut
// at a cap, the legacy stop-reason fallback for older daemons, and the
// no-footer cases.

import { describe, expect, it } from 'vitest';
import { continuePrompt, describeContinues, describeRunFooter } from '../runFooter';

describe('describeRunFooter', () => {
  it('needs-continue on a done run reads "Hit the tool-turn limit · not finished" with a Continue action', () => {
    expect(
      describeRunFooter({ Status: 'done', StopReason: 'max_turn_requests', Disposition: 'needs-continue' }),
    ).toEqual({
      sentence: 'Hit the tool-turn limit · not finished',
      tone: 'warning',
      action: 'continue',
    });
  });

  it('max_tokens with the disposition reads "Stopped at the output limit · not finished"', () => {
    expect(describeRunFooter({ Status: 'done', StopReason: 'max_tokens', Disposition: 'needs-continue' })).toEqual({
      sentence: 'Stopped at the output limit · not finished',
      tone: 'warning',
      action: 'continue',
    });
  });

  it('budget_exceeded reads "Stopped at the budget limit · not finished"', () => {
    expect(describeRunFooter({ Status: 'done', StopReason: 'budget_exceeded', Disposition: 'needs-continue' })).toEqual(
      {
        sentence: 'Stopped at the budget limit · not finished',
        tone: 'warning',
        action: 'continue',
      },
    );
  });

  it('an unknown cap with the disposition reads "Stopped at a limit · not finished"', () => {
    expect(describeRunFooter({ Status: 'done', StopReason: 'something_new', Disposition: 'needs-continue' })).toEqual({
      sentence: 'Stopped at a limit · not finished',
      tone: 'warning',
      action: 'continue',
    });
  });

  it('an older daemon (no disposition) falls back to the stop reason for max_turn_requests and max_tokens', () => {
    expect(describeRunFooter({ Status: 'done', StopReason: 'max_turn_requests' })).toEqual({
      sentence: 'Hit the tool-turn limit',
      tone: 'warning',
      action: 'continue',
    });
    expect(describeRunFooter({ Status: 'done', StopReason: 'max_tokens' })).toEqual({
      sentence: 'Stopped at the output limit',
      tone: 'warning',
      action: 'continue',
    });
  });

  it('the disposition is ignored unless the run is done', () => {
    for (const status of ['running', 'error', 'stopped', 'interrupted'] as const) {
      expect(describeRunFooter({ Status: status, StopReason: 'max_tokens', Disposition: 'needs-continue' })).toBeNull();
    }
  });

  it('a normal done run has no footer', () => {
    expect(describeRunFooter({ Status: 'done', StopReason: 'end_turn' })).toBeNull();
    expect(describeRunFooter({ Status: 'done' })).toBeNull();
  });

  describe('rate limited (ADR-0041)', () => {
    // Local-time fixtures: the sentence is local HH:MM. 2026-10-13 is a Tuesday.
    const now = new Date(2026, 9, 13, 10, 0, 0);
    const limited = { Status: 'error' as const, FailureKind: 'rate_limited', FailureWindow: '5h' };

    it('footer has ≈ for inferred reset', () => {
      const at = new Date(2026, 9, 13, 17, 35).toISOString();
      expect(describeRunFooter({ ...limited, FailureResetAt: at, FailureResetInferred: true }, now)?.sentence).toBe('Rate limited (5h window) · resets ≈17:35');
      expect(describeRunFooter({ ...limited, FailureResetAt: new Date(2026, 9, 15, 9, 5).toISOString(), FailureResetInferred: true }, now)?.sentence).toBe(
        'Rate limited (5h window) · resets Thu ≈09:05',
      );
    });

    it('stated reset unchanged', () => {
      const at = new Date(2026, 9, 13, 17, 35).toISOString();
      expect(describeRunFooter({ ...limited, FailureResetAt: at, FailureResetInferred: false }, now)?.sentence).toBe('Rate limited (5h window) · resets 17:35');
      expect(describeRunFooter({ ...limited, FailureResetAt: at }, now)?.sentence).toBe('Rate limited (5h window) · resets 17:35');
    });

    it('rate limited with a future reset', () => {
      expect(describeRunFooter({ ...limited, FailureResetAt: new Date(2026, 9, 13, 17, 35).toISOString() }, now)).toEqual({
        sentence: 'Rate limited (5h window) · resets 17:35',
        tone: 'warning',
        action: null,
      });
    });

    it('rate limited after its reset offers Continue only with the daemon\'s disposition (J1)', () => {
      const past = new Date(2026, 9, 13, 9, 0).toISOString();
      expect(describeRunFooter({ ...limited, FailureResetAt: past, Disposition: 'needs-continue' }, now)).toEqual({
        sentence: 'Rate limited (5h window) · limit has reset',
        tone: 'warning',
        action: 'continue',
      });
      expect(describeRunFooter({ ...limited, FailureResetAt: past }, now)?.action).toBeNull();
    });

    it('rate limited reset today vs another day', () => {
      expect(describeRunFooter({ ...limited, FailureResetAt: new Date(2026, 9, 13, 23, 59).toISOString() }, now)?.sentence).toBe(
        'Rate limited (5h window) · resets 23:59',
      );
      expect(describeRunFooter({ ...limited, FailureResetAt: new Date(2026, 9, 15, 9, 5).toISOString() }, now)?.sentence).toBe(
        'Rate limited (5h window) · resets Thu 09:05',
      );
      expect(
        describeRunFooter({ ...limited, FailureWindow: undefined, FailureResetAt: new Date(2026, 9, 13, 17, 35).toISOString() }, now)?.sentence,
      ).toBe('Rate limited · resets 17:35');
    });

    it('rate limited with unknown reset', () => {
      expect(describeRunFooter({ ...limited, FailureResetAt: null }, now)?.sentence).toBe('Rate limited (5h window) · reset time unknown');
      expect(describeRunFooter(limited, now)?.sentence).toBe('Rate limited (5h window) · reset time unknown');
      expect(describeRunFooter({ ...limited, FailureResetAt: 'nope' }, now)?.sentence).toBe('Rate limited (5h window) · reset time unknown');
    });

    it('rate limited after the reset passed', () => {
      expect(describeRunFooter({ ...limited, FailureResetAt: new Date(2026, 9, 13, 9, 0).toISOString() }, now)?.sentence).toBe(
        'Rate limited (5h window) · limit has reset',
      );
    });

    it('cli_exited: Continue only with the disposition; every other failure has no footer (J1)', () => {
      expect(describeRunFooter({ Status: 'error', FailureKind: 'cli_exited', Disposition: 'needs-continue' }, now)).toEqual({
        sentence: 'Failed · The agent stopped before finishing; its session is saved, so you can continue where it left off.',
        tone: 'warning',
        action: 'continue',
      });
      expect(describeRunFooter({ Status: 'error', FailureKind: 'cli_exited' }, now)).toBeNull(); // no stored session
      for (const kind of [undefined, 'auth', 'invalid_model', 'refused']) {
        expect(describeRunFooter({ Status: 'error', FailureKind: kind }, now)).toBeNull();
      }
    });

    describe('human-action classes (R3a): the footer explains, never offers Continue', () => {
      const kinds = ['context_window_exceeded', 'session_budget_exceeded', 'too_many_denials', 'account_blocked', 'gateway_auto_unavailable', 'memory_limit'] as const;

      it('the sentence is the daemon summary when the run carries one', () => {
        for (const kind of kinds) {
          const run = { Status: 'error' as const, FailureKind: kind, FailureAction: { kind: 'new_chat', label: 'Start a fresh chat', summary: `Daemon words ${kind}.` } };
          expect(describeRunFooter(run, now)).toEqual({ sentence: `Daemon words ${kind}.`, tone: 'warning', action: null });
        }
      });

      it('the fallback sentence shows when no action summary came (an older daemon)', () => {
        expect(describeRunFooter({ Status: 'error', FailureKind: 'context_window_exceeded' }, now)).toEqual({
          sentence: "The conversation no longer fits the model's context window.",
          tone: 'warning',
          action: null,
        });
        expect(describeRunFooter({ Status: 'error', FailureKind: 'session_budget_exceeded' }, now)).toEqual({
          sentence: "The provider's session budget for this run is used up.",
          tone: 'warning',
          action: null,
        });
        expect(describeRunFooter({ Status: 'error', FailureKind: 'too_many_denials', FailureAction: { kind: 'review_policy', label: 'Review the permission policy' } }, now)).toEqual({
          sentence: 'The agent kept asking for actions that were denied, so the provider stopped the run.',
          tone: 'warning',
          action: null,
        });
        expect(describeRunFooter({ Status: 'error', FailureKind: 'account_blocked', FailureAction: { kind: 'switch_profile', label: 'Switch to the fallback profile' } }, now)).toEqual({
          sentence: "The provider rejected this account's use under its plan terms.",
          tone: 'warning',
          action: null,
        });
      });

      it('no Continue even when the disposition says needs-continue (a person must act, not the agent)', () => {
        for (const kind of kinds) {
          expect(describeRunFooter({ Status: 'error', FailureKind: kind, Disposition: 'needs-continue' }, now)?.action).toBeNull();
        }
      });

      it('account_blocked_is_in_the_mobile_failure_tables', () => {
        // C5a D3: a human-fix kind, never continued; the daemon's summary wins, else the fallback sentence.
        expect(describeRunFooter({ Status: 'error', FailureKind: 'account_blocked', Disposition: 'needs-continue' }, now)).toEqual({
          sentence: "The provider rejected this account's use under its plan terms.",
          tone: 'warning',
          action: null,
        });
      });
    });

    it('continuePrompt: plain Continue for a cap, one line naming the failure for an error', () => {
      expect(continuePrompt({ Status: 'done' })).toBe('Continue');
      expect(continuePrompt({ Status: 'error', FailureKind: 'cli_exited' })).toBe(
        'Continue from where you left off (the previous run ended unexpectedly: the agent stopped before finishing; its session is saved, so you can continue where it left off).',
      );
      expect(continuePrompt({ Status: 'error', FailureKind: 'rate_limited' })).toContain('provider rate limit');
      expect(continuePrompt({ Status: 'error', FailureKind: 'context_window_exceeded' })).toBe(
        "Continue from where you left off (the previous run ended unexpectedly: the conversation no longer fits the model's context window).",
      );
      expect(continuePrompt({ Status: 'error' })).toBe('Continue from where you left off (the previous run ended unexpectedly: an unexpected error).');
      // The daemon's own sentence wins when the run carries one.
      expect(
        continuePrompt({ Status: 'error', FailureKind: 'cli_exited', FailureAction: { kind: 'continue', label: 'Continue the run', summary: 'Daemon sentence.' } }),
      ).toBe('Continue from where you left off (the previous run ended unexpectedly: daemon sentence).');
    });

    it('plain error footer unchanged: still none', () => {
      expect(describeRunFooter({ Status: 'error' }, now)).toBeNull();
      expect(describeRunFooter({ Status: 'error', FailureKind: 'other' }, now)).toBeNull();
      expect(describeRunFooter({ Status: 'done', FailureKind: 'rate_limited' }, now)).toBeNull();
    });
  });
});

describe('failover context (ADR-0041)', () => {
  const limited = { Status: 'error', FailureKind: 'rate_limited', FailureWindow: '5h', FailureResetAt: null } as const;
  const now = new Date(2026, 9, 23, 10, 0);

  it('queued note has ≈ when the reset was inferred', () => {
    const v = describeRunFooter({ ...limited, FailureResetInferred: true }, now, { heldUntil: new Date(2026, 9, 23, 17, 35) });
    expect(v?.note).toBe('Queued · starts after ≈17:35');
  });

  it('wait state shows queued note', () => {
    const v = describeRunFooter(limited, now, { heldUntil: new Date(2026, 9, 23, 17, 35) });
    expect(v?.note).toBe('Queued · starts after 17:35');
    expect(v?.waiting).toBe(true);
    expect(v?.action).toBeNull();
    expect(describeRunFooter(limited, now, { heldUntil: new Date(2026, 9, 24, 9, 5) })?.note).toMatch(/^Queued · starts after \w{3} 09:05$/);
  });

  it('no note without held retry', () => {
    const v = describeRunFooter(limited, now, { heldUntil: null });
    expect(v?.note).toBeUndefined();
    expect(v?.waiting).toBeUndefined();
  });

  it('continued on text', () => {
    expect(describeRunFooter(limited, now, { continuedOn: { provider: 'GLM', chatId: 3 } })?.note).toBe('continued on GLM in chat #3');
  });

  it('continues hint', () => {
    expect(describeContinues({ FailoverOf: '0123456789abcdef' })).toBe('continues run 01234567');
    expect(describeContinues({})).toBeNull();
  });

  it('existing cases unchanged, except an unknown reset offers no Continue (J1: the daemon withholds it)', () => {
    expect(describeRunFooter(limited, now)).toEqual({
      sentence: 'Rate limited (5h window) · reset time unknown',
      tone: 'warning',
      action: null,
    });
    expect(describeRunFooter({ Status: 'done' }, now, { heldUntil: new Date(2026, 9, 23, 17, 35) })).toBeNull();
  });
});
