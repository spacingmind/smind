Moved to #1052 (2026-12-01).

# Agent questions reach the human (ADR-0055)

Open: AC9 Codex half waits on probe; PR4 grants (AC11) unbuilt; ADR-0055 still Proposed

Status: **PR1 and PR2 (ACP half) merged; PR3 (mobile card + push) in review** (decisions D1-D10 accepted as recommended on 2026-11-09; ADR-0055 stays Proposed until the first implementation PRs land).
See [ADR-0055](../../decisions/0055-agent-questions-reach-the-human.md). Size: L (wsapi, inbox, events, UI on three surfaces, a table): each PR below with a
validation contract (ADR-0045).

## Acceptance Criteria

- AC1 **Claude answer shape is pinned by a probe**: a Haiku run against the real CLI in an isolated home answers an `AskUserQuestion` through `can_use_tool`
  with `updatedInput`+`answers`; the recorded request/response pair is a committed fixture; a record of what the CLI does for the tool under each permission mode.
- AC2 A Claude `AskUserQuestion` becomes a `question_request` with the question text, options and descriptions; the generic "run AskUserQuestion" card is gone.
- AC3 A human answer (single, multi, "Other" text) reaches the model in the tool result; a decline reaches it as a deny with the note.
- AC4 Only a human answers: no MCP tool, no orchestrator path, no seat (`purpose != ""`) parks or answers a question; `task_wait` reports `waiting_question`.
- AC5 Unattended: after 5 minutes the agent receives a decline with the note, never an answer; `questions: decline` declines at once; `disabled` removes the capability.
- AC6 Secrets: `isSecret`, `format: password` and vocabulary matches are refused with a note; no input rendered, nothing stored.
- AC7 Untrusted text: plain text only, caps enforced in the daemon, no default selection, no links.
- AC8 Inbox `question` item, web card, mobile sheet and `smind task answer` work and agree; push carries a title only.
- AC9 Codex: with `questions: ask` the client advertises `experimentalApi`, answers `item/tool/requestUserInput` in the documented shape; the decline encoding is verified
  against the real app-server (or the fallback is documented).
- AC10 (done in PR2) ACP: with `questions: ask` the client advertises `elicitation.form` only, maps the form subset, declines the rest; `accept|decline|cancel` mapped.
- AC11 "Always allow in this project": a `permission_grants` row from a human `scope: project` answer, evaluated after floor and policy, never offered for the
  never-offered list, audited on every use, revocable in the UI and CLI, expiring.
- AC12 Additive wire: old clients ignore the new events and states; a run never hangs silently.

## Test Scenarios

PR1 (`internal/taskrunner`, `internal/runs`, `internal/wsapi`, `internal/inbox`, `cmd/smind`, fake CLI):
`TestParseClaudeAskUserQuestion_*`, `TestClaudeAnswersInput_GoldenAgainstRecordedShape` (golden against the AC1 fixture),
`TestClaudeAdapter_AskUserQuestionDeclineDeniesWithNote`, `TestQuestion_TimeoutDeclinesWithNote`, `TestQuestion_NeverAutoAnswers`, `TestQuestion_SeatDeclinesImmediately`,
`TestQuestion_ProfileDeclineAndDisabled`, `TestQuestion_RepeatGuard`, `TestQuestion_CapsAndTruncationFlag`, `TestQuestion_SecretVocabularyRefused`,
`TestQuestion_AnswerValidation` (unknown option, over cap, double answer), `TestQuestion_RunStopAbandons`, `TestWsapi_AnswerQuestionIsHumanOnly` (walks the handler map and the
MCP tool list), `TestMCP_TaskWaitReportsWaitingQuestion`, `TestInbox_QuestionItem`, `TestCLI_TaskAnswer*`, `TestEvents_UnknownQuestionTypesIgnoredByOldDecoder`.
PR2 (`internal/codex`, `internal/acp`, fake agents): `TestCodex_InitializeAdvertisesExperimentalOnlyWhenAsk`, `TestCodex_RequestUserInputAnswerShape`,
`TestCodex_IsSecretRefused`, `TestCodex_NonBlockingAnswersEmpty`, `TestCodex_McpElicitationFormMapped_UrlDeclined`, `TestACP_InitializeAdvertisesFormNotUrl`,
`TestACP_ElicitationFormMapping` (table over property types), `TestACP_ElicitationUnsupportedDeclined`, `TestACP_ElicitationAcceptDeclineCancel`.
PR3 (UI): `question-card.test.tsx` (single, multi, text, truncated, refused, timeout-resolved, no markdown/links), mobile sheet unit tests, light+dark frames for every
state and the transition frames (open, select, submit, resolve); `TestPush_QuestionTitleOnly`.
PR4: `TestGrants_OnlyHumanScopeProject`, `TestGrants_EvaluatedAfterFloorAndPolicy`, `TestGrants_NeverOfferedForFloorDestructiveNetworkUnparsedQuestion`,
`TestGrants_ExpireAndRevoke`, `TestGrants_UseIsAudited`, `TestGrants_PolicyDenyBeatsGrant`.

Mutations (committed code, one at a time; the named test must then fail): the answer sent without `answers` → the golden answer test; the timeout returns the first option →
`TestQuestion_NeverAutoAnswers`; the seat guard removed → `TestQuestion_SeatDeclinesImmediately`; the secret check removed → `TestQuestion_SecretVocabularyRefused`; a grant
evaluated before the floor → `TestGrants_EvaluatedAfterFloorAndPolicy`; an MCP tool added that answers → `TestWsapi_AnswerQuestionIsHumanOnly`.

## PR split and write scopes

1. **PR0 (probe, no product code):** the Claude `AskUserQuestion` Haiku probe + fixture + mode table (AC1). Wait for the Human's D9 answer first.
2. **PR1 (Claude + core):** model, events, RPC, pending machinery, unattended policy, secret refusal, Claude mapping, inbox kind, `waiting_question`, CLI `task answer`.
3. **PR2 (Codex + ACP):** capabilities, handlers, mappings (the profile field `questions` already landed in PR1). **The Codex half is waiting on the Codex probe** (the decline encoding and `isBlocking: false` semantics need the real app-server; Codex probes are deferred, no credits). The ACP half and the Claude path go ahead.
4. **PR3 (UI):** web card, mobile sheet, push, light/dark frames. Parallelisable with PR2 after PR1.
5. **PR4 ("always allow"):** `permission_grants`, card scope choice, settings list, CLI. After PR1.

One PR at a time, each stops for the Human's review.

## Decisions

D1-D10 accepted as recommended (2026-11-09, under the Human's delegation). Conditions: Haiku probes pre-approved; Codex probes deferred.

PR1 as built, and what it leaves for later (stated, not hidden):
- The Claude answer shape is pinned by a recorded probe (fixtures in `internal/taskrunner/testdata/askuserquestion/`). The CLI did not advertise the `unanswered` capability, so a decline is a deny with a message; it also still sends the request under bypass permissions.
- The per-profile `questions` setting is a profile column (default `ask`); seeded validator, steward and peer profiles default to `decline`.
- Not in PR1: the mobile sheet and push (PR3), the grants table (PR4), Codex and ACP handlers (PR2), a `waiting_question` state in the task tree, fleet mirrors and automations (they still read a parked question as a running run; MCP `task_wait` and `task_status` do report `waiting_question`), the "an agent asked for a secret" inbox line and the "ask again" affordance after a timeout (both need a history-derived resolved item), the `decline` default for automations and orchestrated Leads (only the seeded peer, validator and steward profiles default to `decline` in PR1; a Lead stays `ask`), and D10's resolved or timed-out inbox row (a run event carries no timestamp, so listing a timed-out question needs a small event-time addition; it stays a follow-up).

## Progress

- 2026-11-08: ADR drafted (Proposed), spec written; ADR merged.
- 2026-11-09: R1 PR2 (ACP half) built: `internal/acp/elicitation.go` (capability advertised only with a policy, form mode only, url refused), `internal/taskrunner/acp_elicitation.go` (form to question mapping, answer to content, constraints validated daemon-side), `runs.elicitationEnabled`. **D4 reading:** the profile column defaults to `ask`, so "opt-in per profile" is implemented as: a run advertises the capability only when it has a profile whose setting is `ask`; a run with no profile, a system run or a seat never advertises. A profile left at its default `ask` therefore advertises; set `decline` or `disabled` to stop it. Limits: every form field is required (a human cannot leave one blank), ACP's decline carries no note (the reason is in run history), a pattern RE2 cannot read is not enforced here. More limits: a timeout is answered with ACP's `decline` (ADR section 4 said `cancel`; the Supervisor asked for decline-with-note, and a run stop is `cancel`); `format` other than `password` is not validated daemon-side; `minItems`/`maxItems`/`uniqueItems` of a multi-select are not decoded; a form with more than 4 properties is refused as unsupported (the question cap). The Codex half (`item/tool/requestUserInput`, `mcpServer/elicitation/request`) still waits on the Codex probe.
- 2026-11-09: Claude `AskUserQuestion` probe (Haiku, five scenarios, about USD 0.014); PR1 built: model, events, decider, RPCs, profile field, inbox item, MCP state, CLI, web card.
- Earlier note: Code facts checked against `internal/taskrunner/permission.go`, `internal/runs/registry.go`, `internal/codex/client.go`,
  `internal/acp`, `internal/inbox`.

## PR3: the mobile question card and the question push (this PR)

Checked against `origin/develop` before writing. **Already shipped, dropped from PR3:** the web card, the inbox `question` kind in the daemon and in the mobile
inbox types/row view (`mobile/src/inbox/view.ts`), `run.answerQuestion`/`run.pendingQuestions` and the human-only tables, the `question_request`/`question_resolved`
events in `run.attach` and `run.logs`, `waiting_question` in the MCP tools, the web long-question collapse ("Show all"). **Not shipped, built here:** the mobile board
and card, the mobile timeline marker, the `question` push kind (daemon and mobile), mobile wording for the `waiting_question` state.

### Decisions

- **M1 inline card, not a sheet.** The question is a card in the task transcript, exactly where the permission card sits (same `Card`, waiting tint, same
  optimistic board pattern), because a run waits in that screen and a second modal stack would add a navigation path for the same answer. The inbox row and the
  push already open the task. (A bottom sheet stays open to the Human.)
- **M2 state comes from the event stream.** `QuestionBoard` (twin of `PermissionBoard`) is fed from `run.logs` history and every `run.attach` event; a
  `question_resolved` event is authoritative over a local tap; a failed `run.answerQuestion` rolls the optimistic state back only if no event resolved it.
- **M3 push is title-only (D7).** New kind `question`; the body is the fixed `An agent has a question`, never question text, a header or an option; the title is
  the task title like every other kind. Deduped by request id. A resolved question sends nothing. A seat or system task never pushes (the existing `System` rule).
- **M4 no new daemon state.** `waiting_question` is worded on mobile (label `Waiting for your answer`, same tone and attention rollup as `waiting_permission`);
  the task tree does not emit it yet (stated limit from PR1), so today the word only appears if a later daemon sends it.
- **M5 untrusted text.** Question, header, option label and description render in plain `<Text>` (selectable, no `Linking`, no markdown component), nothing is
  preselected, Submit is disabled with the reason shown, and a long ask collapses behind "Show all".

### Acceptance criteria (PR3)

- AC3.1 A pending question on the task screen is a card with a header chip, the question text, options with descriptions, an "Other" field when allowed, a textarea for a text question, a note field and Submit/Decline; nothing is preselected.
- AC3.2 Submit is disabled until every question has an answer and the card says why; the answer goes out as `run.answerQuestion` with `answers` (option ids and/or text, empty fields omitted); Decline sends `action: decline` and the trimmed note.
- AC3.3 The card closes into a one-line marker from `question_resolved`, worded per resolution (answered, declined, timed out, refused secret, refused unsupported, repeat, profile decline, no human, provider cancellation, run ended, restart); an unknown resolution still renders as its raw word.
- AC3.4 Adversarial agent text (markdown, a URL, an HTML tag, bidi/control characters already stripped by the daemon) renders as inert text: no link is tappable, no markdown is interpreted.
- AC3.5 A question over 480 characters or 8 lines collapses behind "Show all" / "Show less"; the answer fields stay reachable.
- AC3.6 The daemon sends a `question` push on `question.pending` with a fixed body and no question text, a registered device that did not subscribe to `question` gets none, a duplicate request id is sent once, and the seal/open round trip carries the new kind; mobile opens a `question` push on the task.
- AC3.7 `waiting_question` reads "Waiting for your answer" and counts as waiting in the attention rollup.
- AC3.8 Mobile and web suites pass; the web `stewardSafety`-style source scan and the mobile one stay green (no approve/merge/always-allow wording in the question sources).

### Test scenarios (PR3)

Go: `TestPush_QuestionTitleOnly`, `TestPush_QuestionKindIsSubscribable`, `TestPush_QuestionDedupedByRequestID`, `TestPushInput_QuestionPendingMapsToQuestionKind`, `TestPushInput_QuestionResolvedNeverNotifies`.
Mobile (vitest): `questionRequests.test.ts` (board from history, a refusal that has no request becomes a closed marker, a resolution that raced its request stays resolved, live resolve beats tap, failed answer rolls back only without an event, the card stays mounted while an answer is in flight, `clear()` on reload, double tap, unknown resolution), `questionAnswer.test.ts` (draft validity, no preselect, payload, empty fields omitted, decline note trimmed and rune-clamped, single/other exclusion), `questionView.test.ts` (collapse thresholds pinned to the web numbers, every resolution word, summaries), `questionSafety.test.ts` (source scan: no link opening, no markdown, no approve/merge/always-allow wording), `push/__tests__/open.test.ts` and `register.test.ts` (kind `question` opens, is subscribed, old-daemon fallback), `taskTree.test.ts` and `coalesceMessages.test.ts` additions. There is no rendered-component unit test (the repo has no RN renderer in vitest): the rendering is shown by the frames below.
Frames (390 light+dark, component-level, see Validation): single, multi, other, free text, adversarial, long collapsed and expanded, submit disabled with reason, submitting, resolved marker per outcome (answered, declined, timeout, refused secret, restart).

### PR3 limits (stated up front)

- No device and no daemon-driven question exist in the mobile smoke harness, so the frames are component-level (the real card on fixtures through the web target), not a daemon round trip.
- An already registered device that stored an explicit kinds list does not receive `question` pushes until it re-registers (it does on the next app start with the new build, since `ALL_KINDS` grows).
- `waiting_question` does not come from the task tree yet.
- The push title is the task title like every other kind; for a task an orchestrator created that title is agent-authored (already true of the permission, done and error pushes). Question pushes are not rate limited beyond the daemon's repeat guard.
- A pending card of a run that ended without a `question_resolved` event (a daemon from before the restart marker) stays answerable and fails with an inline error; the daemon is the authority.
- ADR-0055 and ADR-0040 still list the push kinds without `question` (doc follow-up); `seal.go` needed no change (the kind is a string).

### PR3 validation

Review (two fresh-context axes, Standards and Spec/attack) found and this PR fixed: refusals have no `question_request`, so their resolution was dropped (now a closed marker); a failed answer remounted the card and lost the drafts (the card now stays mounted while the answer is in flight); a reconnect left the board holding entries so a pending question vanished (the board is cleared on reload); a resolution racing its request left a stale card (the request fills the placeholder); text-input `maxLength` counted UTF-16 units against a rune cap; ellipsis cuts split surrogate pairs.
AC3.1-AC3.5: `questionAnswer.test.ts`, `questionView.test.ts`, frames 01-09. AC3.3: `questionRequests.test.ts` (refusal marker). AC3.6: `TestPush_*`, `TestPushInput_*`, `open.test.ts`, `register.test.ts`. AC3.7: `taskTree.test.ts`. AC3.8: both suites, `questionSafety.test.ts`.
Mutations run (committed code, one at a time): body from `Summary` fails `TestPush_QuestionTitleOnly`; resolved mapped to a push fails `TestPushInput_QuestionResolvedNeverNotifies`; `question` out of `AllKinds` fails `TestPush_QuestionKindIsSubscribable`; rollback after an event fails `questionRequests.test.ts`; Submit unblocked fails `questionAnswer.test.ts`; collapse threshold raised fails `questionView.test.ts`.

## Open items (from review, not in PR1)

- **Protect `smind task approve|deny|answer` from agent shells in the policy engine** (a deterministic deny rule on the command for seats and agents). Today `smind task answer` refuses when `SMIND_RUN_ID` is set, but that is a speed bump: an agent can unset the variable, and the daemon treats an unidentified local connection as a human. `task approve` and `task deny` have the same pre-existing hole.
- Repeat guard hashes the question text only (a reworded loop passes until the cap of 3 per 10 minutes); refusals for seat, profile, secret and repeat never touch the guard.
- Text keys of `answers` collide for two questions with identical text (the CLI keys the same way).
- Secret vocabulary is English only and a heuristic; a secure entry path is a later ADR (D3).
- The `ask|decline|disabled` literals are repeated in profiles, store and plugins; one shared constant set is a cleanup.
- Question card nits: an `aria-label` per Other input, a hint saying why Submit is disabled, key the card by request id instead of a reset effect.

## Validation

PR1 (review round 2 applied). Acceptance criteria, with where each is shown:

- AC1 Claude answer shape pinned: recorded fixtures `internal/taskrunner/testdata/askuserquestion/` and `TestClaudeAnswersInput_GoldenAgainstRecordedShape`, `TestClaudeAnswersInput_UsesTheOriginalLabel`. The probe results are kept under the dogfood directory, not in the repo.
- AC2 `TestParseClaudeAskUserQuestion_*`, `TestClaudeAdapter_AskUserQuestionAnswerAllowsWithAnswers`.
- AC3 answer and decline mapping: the same adapter tests plus `TestQuestion_HumanAnswerResolvesAndIsRecorded`.
- AC4 human only: `TestWsapi_AnswerQuestionIsHumanOnly`, `TestWsapi_QuestionMethodsRefusedForRunScoped`, `TestMCP_NoToolAnswersQuestions`, `TestTaskAnswer_RefusedInsideAnAgentRun`; the open item above states the remaining limit.
- AC5 unattended: `TestQuestion_TimeoutDeclinesWithNote`, `TestQuestion_NeverAutoAnswers`, `TestQuestion_ProfileDeclineAndDisabled`, `TestQuestion_UnreadableProfileFailsClosed`, `TestQuestion_DisabledProfileDisallowsAskTool`, `TestQuestionNoteTimeout_UsesTheRealDuration`.
- AC6 secrets: `TestAsksForSecret_Evasions`, `TestQuestion_SecretRefusedNothingRenderedOrStored`, `TestQuestion_StoredAnswerTextIsScrubbed`.
- AC7 untrusted text: `TestParseClaudeAskUserQuestion_StripsEveryDangerousRange`, caps tests, web `question-card.test.tsx` and e2e `Q-04`.
- AC8 inbox, web, CLI, MCP: `internal/inbox` question tests, `TestBuildTaskWaitOutput_WaitingQuestion`, `TestTaskAnswer_*`, e2e `Q-01`..`Q-05`.
- AC12 additive and never silent: `TestEvent_QuestionRoundTripsThroughPersistence`, `TestQuestion_RestartClosesOrphanRequests`, `TestWsapiMethodMapGoldenFleetOff`.
- Not yet shown: AC9, AC10 (PR2), AC11 (PR4), push and mobile card (PR3).

### PR2 follow-up: D4 explicit opt-in

D4 says ACP/Codex questions are opt-in so no running setup changes on upgrade, but the `questions` column defaults to `ask` for every existing profile, so reading `ask` as the opt-in would switch every ACP profile on. A separate `agent_questions` flag (default off) is the opt-in: an ACP run advertises elicitation only when `agent_questions` is true AND `questions` is `ask`. Set through `profile.create`/`profile.update` (`agentQuestions`, kept when omitted on update) and `smind profile ... --agent-questions[=true|false]`. A profile-less run never advertises. Claude keeps the `ask` default. No web/mobile profile editor control yet (follow-up).
