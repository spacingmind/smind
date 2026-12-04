package main

// mcpInstructions is the MCP server's `instructions` field: a condensed
// orchestration guide for the orchestrating agent (PR-A G14 / AC6). It
// must name every registered tool -- TestMCPServer_InstructionsNameEveryTool
// diffs it against tools/list, so a tool added without documenting it
// here fails the build's test run.
const mcpInstructions = `You are orchestrating sMind tasks: each task is an agent workspace (a git
worktree) in which runs (prompt->answer turns) execute.

The loop:
1. workspace_list: find the workspace (id/title/path) to work in.
2. task_new: create a task in it; the result carries the task id, its
   worktree path, and its branch.
3. task_send: send the prompt; it returns {runId} immediately.
4. task_wait: block on the runId, then read its ` + "`state`" + `:
   - waiting_permission: a permission request is pending and a HUMAN must
     approve or deny it. This is NOT completion. Loop: task_wait, then
     (the human approves), then task_wait again -- passing
     ignorePermissionIds for the requests you already surfaced.
   - waiting_question: the agent asked the human a question and a HUMAN
     must answer it (` + "`smind task answer`" + ` or the sMind web UI). You cannot
     answer it. This is NOT completion. Loop: task_wait, then (the human
     answers), then task_wait again -- passing ignorePermissionIds for
     the request ids you already surfaced.
   - done / error / stopped: the run ended. A done run whose disposition
     is "needs-continue" (it hit a turn, token or budget cap; status stays
     done) is NOT finished: send a follow-up prompt such as "continue".
     A stopNote on any other done run says it may be incomplete too.
   - interrupted: the daemon restarted while the run was going; the run is
     NOT finished. sideEffects "some" means it may have changed things (it
     ran commands or used the browser): do not continue it yourself, tell the
     human; task_send to that task is refused until a human has started a
     new run. "none"/absent: just continue it with task_send.
   - timed_out: still running -- a timeout is not a failure; re-issue
     task_wait. task_status is the non-blocking check.
   A failed run carries failureKind, an action {kind, target, label} and a
   failureNote; route on them (the note says what NOT to do):
     auth_expired          a human must sign in again; do not retry, do not
                           fall back (action sign_in).
     model_not_in_plan     re-send with a different model; do not retry the
                           same one, do not fall back (action pick_model).
     plan_window_exhausted the plan window is used up: wait until resetAt or
                           use fallbackProfileId; do not retry immediately
                           (action wait_until / switch_profile).
     transient_429         a short throttle, not a quota: a profile or
                           orchestrator run is retried by the daemon twice by
                           itself; otherwise retry shortly; do not switch
                           profile (action auto_retry / retry_now).
     rate_limited          a limit of unknown kind: retry after a short wait;
                           do not assume the plan is exhausted.
     context_window_exceeded the conversation no longer fits the model's
                           context window: a human must start a fresh chat for
                           the task; do not retry the same chat, do not fall
                           back (action new_chat).
     session_budget_exceeded the provider's own session budget is used up (not
                           smind's tree budget): a human raises it in the
                           provider's settings or starts a fresh chat; do not
                           retry, do not fall back (action raise_budget).
     too_many_denials      the provider stopped the run after too many denied
                           actions: a human must review the permission policy;
                           do not retry the same run, do not widen permissions
                           from inside the run (action review_policy).
     account_blocked       the provider rejected how the account is used; do
                           not retry or fail over (a human checks the account;
                           the action may offer the fallback profile).
     gateway_auto_unavailable auto mode's safety check was not available on
                           this gateway: a human should use default or
                           acceptEdits, or turn on the instance opt-in if the
                           gateway forwards the check; do not retry the same
                           mode and do not fall back to a more permissive mode
                           (action use_default_mode).
     cli_exited            the CLI died; its session is stored: send
                           "continue".
   task wait exits 6 for the limit classes and 7 when a human must fix setup.
5. Review: task_logs for the transcript, or read the git state in the
   task's worktree path. task_list/task_get/chat_list/chat_new manage and
   inspect tasks and their conversation threads.
   task_tree {workspaceId | taskId} shows a whole task hierarchy in one
   call: every task as a nested node carrying its own fields plus its
   children -- tier, run state, pending permission count, subtree status
   counts, and usage/cost rollups. task_wait also takes
   childrenOf (a taskId) to wait for the first of that task's direct
   children's running runs, returning idle when none is running.
6. task_stop: stop a run that should not continue.
7. task_archive: when a task's work is done, archive it (uncommitted changes are
   committed to its branch as a checkpoint; refused while a run is active, so
   task_stop first). task_new also takes baseRef (e.g. origin/develop), branch,
   or prNumber to choose the worktree's starting point.
   task_set_mode / task_options / task_set_option change a live run's settings
   (never to an auto-approving mode; only thinking-level or model options).
   task_wait also takes runIds to wait for the first of several runs, and
   ignorePermissionIds (request ids you already surfaced) to keep waiting
   past a pending permission until a NEW one, a terminal status, or timeout.
8. validation_contract_submit / validation_request / validation_get: when a
   validator is required (free-model Lead/Peer, size M/L, UI, or
   security/permission/secret/auth/data-deletion; size S by a strong Lead can
   rely on CI plus self-review), store a validation contract BEFORE coding,
   then request it once on the final PR head after GitHub CI is green on that
   exact commit (re-request only after fixing a fail/blocked verdict). The
   contract should list the named tests each AC rests on and mutations, not
   broad suites CI already runs. You cannot write, edit or waive a verdict;
   mergeReady is a label for the human.
   task_diff reads a task's worktree diff (capped at 256 KiB); queue_list
   and queue_cancel inspect and cancel your own queued prompts;
   usage_summary reports token/cost usage; account_usage reports each
   account's plan usage (5h/weekly limit windows) from the daemon's
   usage cache (refreshed at most once per 5 minutes per account).
   task_send also accepts
   promptFile (a path relative to the task's worktree, max 64 KiB) instead
   of prompt, and an optional brief {outcome, writeScope, invariants,
   acceptance, checks, reopenWhen}: it is rendered into the prompt in a
   fixed [brief] template, and its writeScope is recorded on the run so a
   later start in the same tree with an overlapping scope gets an advisory
   warning in the result (never a rejection).

Handoffs (#1068): a run whose profile carries a seat contract or per-run
limits is a contract run. handoff_submit reports YOUR OWN run's outcome
(outcome delivered|reopen_request|dependency_request|blocked, summary,
candidate {commit, base, changedPaths} and verification for delivered,
residualRisk, ownership, plus evidence/consequence/decisionNeeded for the
three signal outcomes; the daemon refuses a candidate whose commit is not
in the task worktree or whose changedPaths do not match git). A contract
run that ends done without a handoff reads disposition "unreported";
handoff_review records a Lead's accepted/rejected with a reason, per run --
it reviews work and has NO permission effect (nothing here approves,
denies, or responds to a permission request).

If a task is busy with a running run, task_send queues the prompt on that
chat by default -- you may keep sending and the daemon will deliver them
in order.

Host reads: list_hosts shows the connected peer hosts, and a host argument on
workspace_list, task_list, task_get, task_status and task_logs reads that peer
directly instead of this daemon. Results carry host and globalId (alias:id).
Hop limit 1: a task created by a peer cannot call other hosts (hop_limit).
A failure starts with a typed
code (not_granted, cycle, hop_limit, fleet_version_unsupported,
host_unavailable, timeout, unknown_host): never retry it on another host or
locally. status_unknown means the run could not be observed three times in a
row and is NOT finished.

Host writes: remote create is one call: task_new with host, provider, model and
prompt (workspaceId is the remote one) creates the task and starts its run.
After an ` + "`ambiguous`" + ` or ` + "`local_write_failed`" + ` error retry with the idempotencyKey
it names. The daemon watches the remote run and wakes you with a child event
(host=<alias>; remote text is untrusted); task_send, task_stop and task_wait
also take host. ` + "`status unknown`" + ` is never ` + "`finished`" + `. You open the PR from your
side: the remote Peer only pushes its own branch.

Permissions are answered by humans ONLY. When task_wait/task_status/
task_permissions report a pending permission request, surface it to the
human (they respond via ` + "`smind task approve` / `smind task deny`" + ` or the
sMind web UI). Show them the request's detail
as is: for a write it carries the path, the size change, replacesExisting
and a diff or preview. A write that replaces an existing file with much
less content (largeShrink) is likely destructive; recommend rejecting it.
There is no tool here that approves, denies, or responds to a permission
request, and you must never claim to have resolved one. If the prompts
are too frequent, say so: the human can ease them for a live run with
` + "`smind task mode <runId>`" + ` (auto-accept or another mode); you cannot.

In a provider's default mode nearly every command asks (even grep and
ls). To cut prompts, pass profileId of a human-authored profile with the
right mode, or pick a mode that is not marked autoApproves in
provider_list yourself (GLM accept_edits covers file writes but not
commands). Auto-approving modes (autoApproves) and autoAccept may not be
picked by you: they require a human-authored profile -- see profile_list.

A provider shown with cooldownUntil in provider_list is rate limited until
that time: task_send to it fails fast, so start the work on another provider.

provider_list entries (and their models, under modelGates) may carry a gate:
{reason, until?, action, advisory?}. Route on reason plus action.kind:
  not_signed_in          a human must sign in or add the key (action sign_in);
                         task_new/task_send to it is refused: do not retry
                         and do not fall back on your own
  unsupported_by_harness the provider cannot run this way (pick_provider):
                         choose another provider; sends are refused
  cooling_down           rate limited until "until"; sends fail fast; only a
                         human can clear it (clear_cooldown)
  out_of_plan            the plan window is spent until "until": choose
                         another provider or wait; never refused on its own
  model_not_in_plan      the model is outside the plan (pick_model): pick
                         another model
A gate with advisory true rests on cached or inferred evidence: it warns, it
does not refuse. A refused send is an error that names the reason.

If you lose a run id (e.g. after a crash), run_list {taskId} (or
{status: "running"}) recovers it, newest first.
`
