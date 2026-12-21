CREATE TABLE IF NOT EXISTS accounts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    provider TEXT NOT NULL,
    label TEXT NOT NULL,
    credential_type TEXT NOT NULL,
    credential_data TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    -- JSON array of path.Match globs this account serves (ADR-0020 §5);
    -- NULL = no list.
    models TEXT,
    -- Hashed vendor account identity (ADR-0033 D6); NULL = none (API-key and
    -- pasted credentials, and OAuth rows not yet re-logged-in). The partial
    -- unique index lives in migrate.go because it needs the column to exist
    -- on older databases first.
    identity TEXT
);

CREATE TABLE IF NOT EXISTS quota_snapshots (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id INTEGER NOT NULL REFERENCES accounts(id),
    usage_data TEXT NOT NULL,
    polled_at TIMESTAMP NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    kind TEXT NOT NULL DEFAULT 'fetched'
);

CREATE TABLE IF NOT EXISTS workspaces (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    path TEXT NOT NULL,
    title TEXT NOT NULL,
    routing_policy TEXT NOT NULL,
    vcs TEXT NOT NULL DEFAULT 'git',
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    setup_script TEXT,
    teardown_script TEXT,
    learning_mode TEXT NOT NULL DEFAULT 'off', -- 'off' | 'propose' (ADR-0026)
    default_base TEXT, -- ADR-0039: '' / NULL = auto-detect
    data_class TEXT NOT NULL DEFAULT 'private',
    allow_profiles TEXT NOT NULL DEFAULT '',
    deny_profiles TEXT NOT NULL DEFAULT '',
    allow_providers TEXT NOT NULL DEFAULT '',
    deny_providers TEXT NOT NULL DEFAULT '',
    allow_models TEXT NOT NULL DEFAULT '',
    deny_models TEXT NOT NULL DEFAULT '',
    default_profile_id INTEGER,
    default_model TEXT NOT NULL DEFAULT '',
    agent_context TEXT, -- #1170: JSON WorkspaceAgentContext; NULL = defaults
    created_by_client TEXT NOT NULL DEFAULT '' -- #1142: "local:<clientId>" | "device:<id>" | ''
);

CREATE TABLE IF NOT EXISTS workspace_accounts (
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id),
    account_id INTEGER NOT NULL REFERENCES accounts(id),
    PRIMARY KEY (workspace_id, account_id)
);

CREATE TABLE IF NOT EXISTS spaces (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id),
    title TEXT NOT NULL,
    env_data TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE TABLE IF NOT EXISTS tasks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id),
    space_id INTEGER REFERENCES spaces(id),
    parent_task_id INTEGER REFERENCES tasks(id),
    title TEXT NOT NULL,
    status TEXT NOT NULL,
    worktree_path TEXT,
    in_place INTEGER NOT NULL DEFAULT 0,
    worktree_mode TEXT NOT NULL DEFAULT 'git',
    branch TEXT,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    archived_at TIMESTAMP,
    setup_status TEXT,
    setup_error TEXT,
    setup_log TEXT,
    port INTEGER,
    kind TEXT NOT NULL DEFAULT 'task', -- 'task' | 'system' (ADR-0026)
    base_ref TEXT, -- ADR-0039: branch the task is based on / its PR targets
    base_sha TEXT, -- ADR-0039: commit the task branch forked from (diff base)
    branch_owned INTEGER NOT NULL DEFAULT 0, -- ADR-0039: 1 when CreateTask created the branch
    pr_forge TEXT, -- ADR-0039 section 4: the task's PR identity (forge name,
    pr_repo TEXT, --   owner/name, number, validated URL, head branch)
    pr_number INTEGER,
    pr_url TEXT,
    pr_head_ref TEXT,
    untrusted_source INTEGER NOT NULL DEFAULT 0, -- ADR-0039 section 7: 1 = fork PR / unknown forge; setup blocked until the user runs it
    branch_deleted_at TIMESTAMP, -- ADR-0039 section 9: set when archive deleted the task's local branch
    budget_usd REAL, -- ADR-0041 A5: opt-in USD cap on the tree's reported cost, root tasks only; NULL = no budget
    stall_alerted_since TIMESTAMP, -- stalled-tree alert: the stalledSince of the last episode alerted; NULL = never
    size INTEGER -- ADR-0027 R8 (#1068): optional complexity points (0-10, the protocol's five axes); NULL = unscored; never gates a run
);

CREATE TABLE IF NOT EXISTS chats (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id INTEGER NOT NULL REFERENCES tasks(id),
    title TEXT NOT NULL DEFAULT '',
    provider TEXT,
    agent_session TEXT,
    created_at TIMESTAMP NOT NULL,
    archived_at TIMESTAMP,
    learn_watermark INTEGER NOT NULL DEFAULT 0,
    learn_pending INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS runs (
    id TEXT PRIMARY KEY,
    task_id INTEGER NOT NULL REFERENCES tasks(id),
    chat_id INTEGER REFERENCES chats(id),
    provider TEXT NOT NULL,
    prompt TEXT NOT NULL,
    status TEXT NOT NULL,
    started_at TIMESTAMP NOT NULL,
    finished_at TIMESTAMP,
    stop_reason TEXT NOT NULL DEFAULT '',
    err_msg TEXT NOT NULL DEFAULT '',
    approval_policy TEXT NOT NULL DEFAULT 'manual',
    permission_mode TEXT NOT NULL DEFAULT '',
    auto_accept INTEGER NOT NULL DEFAULT 0,
    model TEXT, -- requested model (ADR-0025); NULL = provider default
    -- O1 provenance: worktree HEAD at start (base_sha) and at the terminal
    -- state (head_sha), plus dirty at the latest successful capture. NULL =
    -- unknown (git failed or pre-dates O1).
    base_sha TEXT,
    head_sha TEXT,
    dirty INTEGER,
    purpose TEXT NOT NULL DEFAULT 'user', -- 'user' | 'reflect' | 'curate' | 'probe' (ADR-0026, ADR-0037)
    origin TEXT NOT NULL DEFAULT '', -- who authored the prompt: human|orchestrator|agent; '' = unknown
    interrupt INTEGER NOT NULL DEFAULT 0, -- 1 = delivered as a mid-run interrupt
    attachments TEXT NOT NULL DEFAULT '', -- attach.EncodeSet of the prompt's attachments (ADR-0038); '' = none
    -- ADR-0041 B1: typed terminal reason of an error run.
    failure_kind TEXT NOT NULL DEFAULT '', -- plan_window_exhausted | transient_429 | auth_expired | model_not_in_plan | rate_limited (residual) | cli_exited | ''
    failure_window TEXT NOT NULL DEFAULT '', -- e.g. '5h'; '' = unknown
    failure_reset_at TIMESTAMP, -- UTC reset instant; NULL = unknown
    -- ADR-0041 B3: the parent chat to notify when this child run finishes,
    -- and when that notification was claimed. NULL = none / not yet.
    reply_chat_id INTEGER,
    parent_notified_at TIMESTAMP,
    -- ADR-0041 F2: the agent profile the run was launched with (NULL = none;
    -- history, never cleared on profile delete) and the run this one continues
    -- after a rate limit ('' = none).
    profile_id INTEGER,
    failover_of TEXT NOT NULL DEFAULT '',
    -- #1218: the chat_queue item this run delivered (0 = none). Redelivery and
    -- startup reconcile read it so one item never starts two runs.
    queue_item_id INTEGER NOT NULL DEFAULT 0,
    -- What an interrupted run may have changed: 'none' | 'some' | '' (unknown / not interrupted by a restart).
    side_effects TEXT NOT NULL DEFAULT '',
    -- Run events retention: when the run's detailed events were pruned (NULL =
    -- present), and the run's trailing assistant text kept in their place.
    history_pruned_at TIMESTAMP,
    final_text TEXT NOT NULL DEFAULT '',
    -- ADR-0053: where the provider keeps this run's session (JSON, '' = none),
    -- when the run's rows were collapsed to skeleton form (NULL = full), and
    -- skeleton_rev: -1 = finished before skeleton storage (never converted), 0 =
    -- eligible, > 0 = converted (bumped by the finalizer).
    native_ref TEXT NOT NULL DEFAULT '',
    skeleton_at TIMESTAMP,
    skeleton_rev INTEGER NOT NULL DEFAULT 0,
    -- ADR-0053 PR C: when a skeleton run's excerpt tier was pruned by
    -- retention (NULL = present). The run's rows, final text and usage stay,
    -- so every reader keeps serving the skeleton.
    excerpts_pruned_at TIMESTAMP,
    -- ADR-0057 §4: git tree ids of the worktree at the start and end of the
    -- turn. '' = not captured. tree_status is '' | 'ok' | 'too_large'.
    tree_before TEXT NOT NULL DEFAULT '',
    tree_after TEXT NOT NULL DEFAULT '',
    tree_status TEXT NOT NULL DEFAULT '',
    -- #1280: the structured routing decision (JSON RunRoute) the sender
    -- recorded for this child launch; '' = none.
    route TEXT NOT NULL DEFAULT ''
);

-- ADR-0027 R6 (#1068): one structured handoff per run, submitted by the run
-- itself near its end and reviewed (accepted/rejected + reason) by the Lead.
-- candidate/verification are JSON columns; the review fields are '' / NULL
-- until a review is recorded. A review is a report on the work, never a
-- permission: nothing in the daemon reads it back as authorization.
CREATE TABLE IF NOT EXISTS run_handoffs (
    run_id TEXT PRIMARY KEY REFERENCES runs(id),
    task_id INTEGER NOT NULL REFERENCES tasks(id),
    outcome TEXT NOT NULL, -- delivered | reopen_request | dependency_request | blocked
    summary TEXT NOT NULL,
    candidate TEXT NOT NULL, -- JSON {commit, base, changedPaths}
    verification TEXT NOT NULL, -- JSON {verified, untested, failed, unknown}
    residual_risk TEXT NOT NULL DEFAULT '',
    ownership TEXT NOT NULL DEFAULT '',
    evidence TEXT NOT NULL DEFAULT '',
    consequence TEXT NOT NULL DEFAULT '',
    decision_needed TEXT NOT NULL DEFAULT '',
    open_questions TEXT NOT NULL DEFAULT '', -- #1281: JSON list a blocked peer asks its lead
    submitted_at TIMESTAMP NOT NULL,
    review_outcome TEXT NOT NULL DEFAULT '', -- '' | accepted | rejected
    review_reason TEXT NOT NULL DEFAULT '',
    reviewed_at TIMESTAMP
);

-- #1431: the builder gate result per (task, candidate SHA): the workspace verify
-- command run at that commit when a delivered handoff is submitted. One row per
-- SHA is the cache; the validator prompt cites it.
CREATE TABLE IF NOT EXISTS handoff_gates (
    task_id INTEGER NOT NULL REFERENCES tasks(id),
    sha TEXT NOT NULL,
    command TEXT NOT NULL,
    state TEXT NOT NULL, -- PASS | FAIL | INCONCLUSIVE
    exit_code INTEGER NOT NULL DEFAULT 0,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    output_tail TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (task_id, sha)
);

-- ADR-0057: a chat forked from a finished turn of another chat of the same
-- task. A side table, so no existing query over chats changes. mode is
-- 'native' (the provider forked its own session) or 'seeded' (a fresh session
-- whose first prompt carries seed); seed_used_at is set when the seed was
-- delivered, so it is prepended once.
CREATE TABLE IF NOT EXISTS chat_forks (
    chat_id INTEGER PRIMARY KEY REFERENCES chats(id),
    parent_chat_id INTEGER NOT NULL REFERENCES chats(id),
    forked_at_run_id TEXT NOT NULL,
    fork_kind TEXT NOT NULL DEFAULT 'fork',
    mode TEXT NOT NULL DEFAULT 'native',
    seed TEXT NOT NULL DEFAULT '',
    seed_used_at TIMESTAMP,
    created_at TIMESTAMP NOT NULL
);

-- ADR-0057: the claude-native session's cumulative usage totals as of the end
-- of each turn, so a fork can start its first turn's usage from the totals at
-- the anchor instead of the whole inherited conversation.
CREATE TABLE IF NOT EXISTS chat_claude_totals (
    chat_id INTEGER NOT NULL REFERENCES chats(id),
    at TIMESTAMP NOT NULL,
    totals_json TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_chat_claude_totals ON chat_claude_totals(chat_id, at);

-- ADR-0057 §4: one undo per turn. A second undo is refused because the row exists.
CREATE TABLE IF NOT EXISTS turn_undos (
    run_id TEXT PRIMARY KEY REFERENCES runs(id),
    undone_at TIMESTAMP NOT NULL,
    actor TEXT NOT NULL DEFAULT '',
    files_json TEXT NOT NULL DEFAULT '',
    outcome TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS run_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    run_id TEXT NOT NULL REFERENCES runs(id),
    seq INTEGER NOT NULL,
    event_data TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    UNIQUE (run_id, seq)
);

-- ADR-0053: the excerpt tier. A skeleton run's tool payloads over 512 B live
-- here: whole up to 8 KiB (tail ''), else head and tail of 4 KiB each, with
-- the whole payload's size and sha256. field is 'in' (tool input) or 'out'.
-- enc is 'raw' when head/tail cut the payload's JSON text, 'text' when the
-- payload was a JSON string and they cut its decoded text (bytes is then the
-- decoded length), so a rehydrated cut reads as text, not as escaped JSON.
CREATE TABLE IF NOT EXISTS run_excerpts (
    run_id TEXT NOT NULL REFERENCES runs(id),
    seq INTEGER NOT NULL,
    field TEXT NOT NULL,
    head TEXT NOT NULL,
    tail TEXT NOT NULL DEFAULT '',
    enc TEXT NOT NULL DEFAULT 'raw',
    bytes INTEGER NOT NULL,
    sha256 TEXT NOT NULL,
    PRIMARY KEY (run_id, seq, field)
);

CREATE TABLE IF NOT EXISTS terminal_sessions (
    id TEXT PRIMARY KEY,
    task_id INTEGER NOT NULL REFERENCES tasks(id),
    status TEXT NOT NULL,
    started_at TIMESTAMP NOT NULL,
    closed_at TIMESTAMP,
    scrollback TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE TABLE IF NOT EXISTS agent_profiles (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    provider TEXT NOT NULL,
    approval_policy TEXT NOT NULL DEFAULT '',
    permission_mode TEXT NOT NULL DEFAULT '',
    auto_accept INTEGER NOT NULL DEFAULT 0,
    thinking_level TEXT NOT NULL DEFAULT '',
    model TEXT, -- requested model (ADR-0025); NULL = provider default
    notes TEXT NOT NULL DEFAULT '',
    -- ADR-0041 F2: what to do when a run launched with this profile hits a
    -- provider rate limit: 'none' | 'wait' | 'fallback'.
    on_rate_limit TEXT NOT NULL DEFAULT 'none',
    fallback_profile_id INTEGER, -- NULL = none
    -- ADR-0041 S1: the seat contract. NULL orchestration_tools = unmanaged
    -- (legacy); skills / child_profile_ids are JSON array text ('' = none).
    orchestration_tools INTEGER,
    instructions TEXT NOT NULL DEFAULT '',
    skills TEXT NOT NULL DEFAULT '',
    child_policy TEXT NOT NULL DEFAULT '',
    child_profile_ids TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    -- ADR-0055 (last, so a fresh install and a migrated one share column order):
    -- what a run does with an agent's question to the human:
    -- 'ask' | 'decline' | 'disabled'.
    questions TEXT NOT NULL DEFAULT 'ask',
    -- ADR-0027 R5 (#1068): per-profile limits, all NULL = unset. A profile
    -- with all three unset behaves exactly as today; the budget has no
    -- default (unset means no cap).
    max_turns INTEGER,
    budget_usd REAL,
    max_concurrent_runs INTEGER,
    -- #1107: task worktree mode for tasks created for this seat/profile.
    default_worktree TEXT NOT NULL DEFAULT '',
    -- #1422: Supervisor target live lead count; NULL = capacity nudge off.
    target_lead_count INTEGER,
    -- #1281: 'required' = agent-sent briefs to this seat are checked against the template.
    brief TEXT NOT NULL DEFAULT '',
    -- #1296: fast tools for a managed seat; NULL = default (on), 0 = off.
    fast_tools INTEGER,
    -- #1695: opt-in smind-code (PTC) MCP runtime; NULL/0 = off (default), 1 = on.
    code_mode INTEGER
);

CREATE TABLE IF NOT EXISTS mcp_servers (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,     -- human label and the wire-identity key on
                                   -- every backend (ACP's McpServerStdio.name,
                                   -- Claude's mcpServers map key) -- ADR-0018,
                                   -- "Name is the join key, not id"
    transport TEXT NOT NULL,       -- 'stdio' | 'http' | 'sse'
    command TEXT NOT NULL DEFAULT '',  -- stdio only: absolute path or bare
                                       -- command to resolve via exec.LookPath
    args TEXT NOT NULL DEFAULT '[]',   -- stdio only: JSON array of strings
    env TEXT NOT NULL DEFAULT '{}',    -- stdio only: JSON object, string->string;
                                       -- secret-bearing (ADR-0018 "Secrets")
    url TEXT NOT NULL DEFAULT '',      -- http/sse only
    headers TEXT NOT NULL DEFAULT '{}',-- http/sse only: JSON object,
                                       -- string->string; secret-bearing
    enabled INTEGER NOT NULL DEFAULT 1,-- disable without deleting
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE TABLE IF NOT EXISTS workspace_mcp_servers (
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id),
    mcp_server_id INTEGER NOT NULL REFERENCES mcp_servers(id),
    PRIMARY KEY (workspace_id, mcp_server_id)
);

CREATE INDEX IF NOT EXISTS idx_quota_snapshots_account_id ON quota_snapshots(account_id);
CREATE INDEX IF NOT EXISTS idx_workspace_accounts_account_id ON workspace_accounts(account_id);
CREATE INDEX IF NOT EXISTS idx_workspace_mcp_servers_mcp_server_id ON workspace_mcp_servers(mcp_server_id);
CREATE INDEX IF NOT EXISTS idx_spaces_workspace_id ON spaces(workspace_id);
CREATE INDEX IF NOT EXISTS idx_tasks_workspace_id ON tasks(workspace_id);
CREATE INDEX IF NOT EXISTS idx_tasks_space_id ON tasks(space_id);
-- idx_tasks_parent_task_id is created by the tasks.parent_task_id migration,
-- not here, for the same reason idx_runs_chat_id isn't: schema.sql runs
-- before migrations, so an index on the column would fail against a
-- pre-existing database whose tasks table doesn't have it yet.
CREATE INDEX IF NOT EXISTS idx_chats_task_id ON chats(task_id);
CREATE INDEX IF NOT EXISTS idx_runs_task_id ON runs(task_id);
CREATE INDEX IF NOT EXISTS idx_runs_started_at ON runs(started_at);
-- idx_runs_chat_id is created by the chats.default_chat_backfill migration,
-- not here: this file is applied in full (via one db.Exec) before any
-- migration runs, so an index on runs.chat_id would fail against a
-- pre-existing database whose runs table doesn't have that column yet --
-- CREATE TABLE IF NOT EXISTS runs above is a no-op for it, since the table
-- already exists.
CREATE INDEX IF NOT EXISTS idx_run_events_run_id ON run_events(run_id);
CREATE INDEX IF NOT EXISTS idx_terminal_sessions_task_id ON terminal_sessions(task_id);

CREATE TABLE IF NOT EXISTS chat_queue (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id INTEGER NOT NULL REFERENCES chats(id),
    prompt TEXT NOT NULL,
    run_config TEXT NOT NULL DEFAULT '{}', -- JSON: provider, permissionMode, autoAccept, thinkingLevel, model
    source TEXT NOT NULL,                  -- 'human' | 'orchestrator' | 'agent'
    from_task_id INTEGER,                  -- sender, when source='agent'
    from_chat_id INTEGER,
    priority INTEGER NOT NULL DEFAULT 0,   -- 1 for interrupt items (delivered first)
    status TEXT NOT NULL,                  -- 'queued' | 'delivered' | 'cancelled'
    run_id TEXT,                           -- set on delivery
    cancel_reason TEXT NOT NULL DEFAULT '',
    cancel_kind TEXT NOT NULL DEFAULT '',  -- 'user' | 'auto' once cancelled
    attachments TEXT NOT NULL DEFAULT '',  -- attach.EncodeSet of the prompt's attachments (ADR-0038)
    not_before TIMESTAMP,                  -- ADR-0041: held until then; NULL = deliverable now
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_chat_queue_chat_status ON chat_queue(chat_id, status, priority DESC, id);

-- run_usage: one row per run of what the agent itself reported (ADR-0020).
-- Additive; NULL means "not reported", never estimated. workspace_id is
-- denormalized from tasks at upsert time. No prompt text, no secrets.
CREATE TABLE IF NOT EXISTS run_usage (
    run_id TEXT PRIMARY KEY REFERENCES runs(id),
    workspace_id INTEGER,
    task_id INTEGER NOT NULL,
    chat_id INTEGER,
    provider TEXT NOT NULL,
    model TEXT,
    input_tokens INTEGER,
    cached_input_tokens INTEGER,
    cache_write_tokens INTEGER,
    output_tokens INTEGER,
    reasoning_tokens INTEGER,
    cost_usd REAL,
    context_used INTEGER,
    context_size INTEGER,
    session_snapshot TEXT, -- JSON, ACP only
    source TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_run_usage_task_id ON run_usage(task_id);

-- quota_poll_state: the call-budget ledger for the usage poller, one row per
-- account (ADR-0028 §3 "Call budget"). Additive: CREATE TABLE IF NOT EXISTS
-- applies it to existing databases on the next Open, so no migrate.go entry.
CREATE TABLE IF NOT EXISTS quota_poll_state (
    account_id INTEGER PRIMARY KEY REFERENCES accounts(id),
    last_attempt_at TIMESTAMP,
    next_allowed_at TIMESTAMP,
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    forced_at TEXT NOT NULL DEFAULT '[]',
    rejected_fp TEXT NOT NULL DEFAULT '',
    last_error TEXT NOT NULL DEFAULT ''
);

-- provider_usage_passive: the latest passive plan-usage report per provider
-- instance (ADR-0028 §7.3). Written by the passive Claude rate_limit_event
-- observer; read on startup to hydrate the in-memory cache. JSON payload is a
-- quota.Report. Additive: CREATE TABLE IF NOT EXISTS applies it to existing
-- databases on the next Open, so no migrate.go entry.
CREATE TABLE IF NOT EXISTS provider_usage_passive (
    instance_id TEXT PRIMARY KEY,
    report_json TEXT NOT NULL,
    updated_at  TIMESTAMP NOT NULL
);

-- quota_cooldown: passive rejection cooldowns (ADR-0028 §7), one row per
-- account and scope. scope_model '' is a credential-wide cooldown; a model id
-- scopes it to that model. Additive: CREATE TABLE IF NOT EXISTS applies it to
-- existing databases on the next Open; rejected_window (the window whose
-- rejection set it, display only) was added later, so it also has a migrate.go
-- entry for databases that already had the table.
CREATE TABLE IF NOT EXISTS quota_cooldown (
    account_id INTEGER NOT NULL REFERENCES accounts(id),
    scope_model TEXT NOT NULL DEFAULT '',
    until TIMESTAMP NOT NULL,
    reason TEXT NOT NULL,
    level INTEGER NOT NULL DEFAULT 0,
    rejected_window TEXT NOT NULL DEFAULT '',
    observed_at TIMESTAMP NOT NULL,
    PRIMARY KEY (account_id, scope_model)
);

-- Self-learning skills (ADR-0026): learned skills, their version history,
-- an append-only ledger, pending patch/bundle proposals, and reflection/
-- curation jobs. Additive tables: CREATE TABLE IF NOT EXISTS applies them
-- to existing databases on the next Open. New columns on existing tables
-- (workspaces.learning_mode, chats.learn_watermark/learn_pending,
-- runs.purpose, tasks.kind) are added both here and by the learning_columns
-- migration in migrate.go.

CREATE TABLE IF NOT EXISTS learned_skills (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id),
    name TEXT NOT NULL,
    category TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL,
    body TEXT NOT NULL,
    status TEXT NOT NULL,                 -- active|disabled|archived (ADR-0026; proposals live in learned_skill_proposals)
    pinned INTEGER NOT NULL DEFAULT 0,
    source TEXT NOT NULL,                 -- reflector|curator|human (who proposed it)
    created_by_run TEXT NOT NULL DEFAULT '',
    evidence TEXT NOT NULL DEFAULT '[]',  -- redacted JSON array
    possible_duplicate_of TEXT NOT NULL DEFAULT '',
    similarity REAL NOT NULL DEFAULT 0,
    version INTEGER NOT NULL DEFAULT 1,
    offered_runs INTEGER NOT NULL DEFAULT 0,
    loaded_runs INTEGER NOT NULL DEFAULT 0,
    loads INTEGER NOT NULL DEFAULT 0,
    loads_via_skill INTEGER NOT NULL DEFAULT 0,
    loads_via_read INTEGER NOT NULL DEFAULT 0,
    patched INTEGER NOT NULL DEFAULT 0,
    reused_after_patch INTEGER NOT NULL DEFAULT 0,
    measured INTEGER NOT NULL DEFAULT 0,
    last_offered_at TIMESTAMP,
    last_loaded_at TIMESTAMP,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_learned_skills_ws_name_live ON learned_skills(workspace_id, name) WHERE status IN ('active','disabled');
CREATE INDEX IF NOT EXISTS idx_learned_skills_ws_status ON learned_skills(workspace_id, status);

CREATE TABLE IF NOT EXISTS learned_skill_versions (
    skill_id INTEGER NOT NULL REFERENCES learned_skills(id),
    version INTEGER NOT NULL,
    description TEXT NOT NULL,
    body TEXT NOT NULL,
    actor TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (skill_id, version)
);

CREATE TABLE IF NOT EXISTS learned_skill_ledger (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id),
    skill_id INTEGER,                     -- no FK: survives skill delete
    skill_name TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,                 -- create|patch|merge|archive|restore|reject|delete|disable|enable|pin|unpin|undo
    reason TEXT NOT NULL DEFAULT '',
    evidence TEXT NOT NULL DEFAULT '[]',
    absorbed_into TEXT NOT NULL DEFAULT '',
    run_id TEXT NOT NULL DEFAULT '',
    actor TEXT NOT NULL,                  -- reflector|curator|human|system
    created_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_learned_skill_ledger_skill ON learned_skill_ledger(workspace_id, skill_id, id);

-- ALL proposals (create, patch, bundle) pending human approval.
-- learned_skills holds only approved skills. Rejected proposals stay
-- (negative examples for the reflector).
CREATE TABLE IF NOT EXISTS learned_skill_proposals (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id),
    kind TEXT NOT NULL,                   -- create|patch|bundle
    source TEXT NOT NULL,                 -- reflector|curator
    name TEXT NOT NULL DEFAULT '',        -- create: proposed name; patch: target name; bundle: umbrella name
    target_skill_id INTEGER,              -- patch/bundle target; NULL for create
    job_id INTEGER,
    intents TEXT NOT NULL,                -- JSON array of validated intents
    evidence TEXT NOT NULL DEFAULT '[]',
    possible_duplicate_of TEXT NOT NULL DEFAULT '',
    similarity REAL NOT NULL DEFAULT 0,
    status TEXT NOT NULL,                 -- pending|approved|rejected
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    decided_at TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_learned_skill_proposals_ws ON learned_skill_proposals(workspace_id, status);
CREATE UNIQUE INDEX IF NOT EXISTS idx_learned_skill_proposals_ws_pending_create ON learned_skill_proposals(workspace_id, name) WHERE status = 'pending' AND kind = 'create';

CREATE TABLE IF NOT EXISTS learning_jobs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id),
    chat_id INTEGER,
    kind TEXT NOT NULL,                   -- reflect|curate
    trigger_kind TEXT NOT NULL,           -- cadence|explicit|tail|schedule
    window_from_event_id INTEGER NOT NULL DEFAULT 0,
    window_to_event_id INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL,                 -- queued|running|landed|empty|failed|skipped
    skip_reason TEXT NOT NULL DEFAULT '',
    verdicts TEXT NOT NULL DEFAULT '[]',
    run_id TEXT NOT NULL DEFAULT '',
    cost_usd REAL,
    tokens INTEGER,
    error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    finished_at TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_learning_jobs_ws ON learning_jobs(workspace_id, id);

-- Learning probes (ADR-0037): one A/A2/B experiment before a skill
-- proposal is approved. Contrast JSON, arm metrics and check results are
-- stored uninterpreted; the verdict is decided by internal/learning/probe.
CREATE TABLE IF NOT EXISTS learning_probes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id),
    proposal_id INTEGER NOT NULL,         -- no FK: forget-workspace deletes both
    quick INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL,                 -- queued|running|done|failed|cancelled|unsafe
    verdict TEXT NOT NULL DEFAULT '',     -- helped|no_effect|never_loaded|hurt|inconclusive|probe_failed|unsafe ('' until decided)
    verdict_reason TEXT NOT NULL DEFAULT '',
    est_usd REAL NOT NULL DEFAULT 0,
    canary_cost_usd REAL NOT NULL DEFAULT 0,
    source_run_id TEXT NOT NULL DEFAULT '',
    base_sha TEXT NOT NULL DEFAULT '',
    contrast TEXT NOT NULL DEFAULT '',    -- JSON, uninterpreted by the store
    error TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMP NOT NULL,
    finished_at TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_learning_probes_ws ON learning_probes(workspace_id, id);
CREATE INDEX IF NOT EXISTS idx_learning_probes_proposal ON learning_probes(proposal_id, id);

CREATE TABLE IF NOT EXISTS learning_probe_arms (
    probe_id INTEGER NOT NULL REFERENCES learning_probes(id),
    role TEXT NOT NULL,                   -- A|A2|B
    seq INTEGER NOT NULL,                 -- execution order, 0-based
    status TEXT NOT NULL,                 -- pending|running|done|capped|timeout|turns|output|killed|error
    run_id TEXT NOT NULL DEFAULT '',
    projection_hash TEXT NOT NULL DEFAULT '',
    metrics TEXT NOT NULL DEFAULT '{}',   -- JSON, uninterpreted
    diff TEXT NOT NULL DEFAULT '',        -- redacted, clipped by the caller (<= 64 KB)
    final_message TEXT NOT NULL DEFAULT '', -- redacted (<= 8 KB)
    check_result TEXT NOT NULL DEFAULT '', -- JSON or ''
    cost_usd REAL NOT NULL DEFAULT 0,
    started_at TIMESTAMP,
    finished_at TIMESTAMP,
    PRIMARY KEY (probe_id, role)
);

-- Delivery counters (ADR-0026 section 6): one row per (skill, run) offer and
-- per (skill, run, via) load, so the learned_skills counters are idempotent
-- under re-delivered run-finished notifications.
CREATE TABLE IF NOT EXISTS learned_skill_offers (
    skill_id INTEGER NOT NULL REFERENCES learned_skills(id),
    run_id TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (skill_id, run_id)
);

CREATE TABLE IF NOT EXISTS learned_skill_loads (
    skill_id INTEGER NOT NULL REFERENCES learned_skills(id),
    run_id TEXT NOT NULL,
    via TEXT NOT NULL,                    -- skill|read
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (skill_id, run_id, via)
);

-- Library snapshots (ADR-0026 section 6): a JSON export of a workspace's
-- learned skills and versions taken before each curator run; 5 kept.
CREATE TABLE IF NOT EXISTS learning_snapshots (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id),
    created_at TIMESTAMP NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    payload TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_learning_snapshots_ws ON learning_snapshots(workspace_id, id);

-- task_pr_state: the forge poller's per-task cache and call ledger (ADR-0039
-- section 2). snapshot is the forge.PR JSON ('' = none yet). Additive, like
-- quota_poll_state; DeleteTask removes the row.
CREATE TABLE IF NOT EXISTS task_pr_state (
    task_id INTEGER PRIMARY KEY REFERENCES tasks(id),
    snapshot TEXT NOT NULL DEFAULT '',
    fetched_at TIMESTAMP,
    next_allowed_at TIMESTAMP,
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    last_error_code TEXT NOT NULL DEFAULT '',
    forced_at TEXT NOT NULL DEFAULT '[]'
);

-- forge_budget: rolling-hour forge call counter per host (ADR-0039 section 4).
CREATE TABLE IF NOT EXISTS forge_budget (
    host TEXT PRIMARY KEY,
    window_start TIMESTAMP NOT NULL,
    calls INTEGER NOT NULL
);

-- provider_cooldowns: "provider is rate limited until reset_at" after a run
-- was classified rate_limited with a known reset (ADR-0041 F1). Additive.
CREATE TABLE IF NOT EXISTS provider_cooldowns (
    provider TEXT PRIMARY KEY,
    reset_at TIMESTAMP NOT NULL,
    run_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL
);

-- plugins: installed plugins (ADR-0042). State lives here, never in the plugin
-- directory, so a plugin cannot enable itself. Additive.
CREATE TABLE IF NOT EXISTS plugins (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    version TEXT NOT NULL,
    source_kind TEXT NOT NULL,          -- 'dir' | 'link' | 'git' | 'archive'
    source TEXT NOT NULL,               -- as given (pinned), or the linked path
    hash TEXT NOT NULL,                 -- content hash of the installed files
    enabled INTEGER NOT NULL DEFAULT 0, -- disabled until the Human confirms
    capabilities TEXT NOT NULL DEFAULT '{}', -- JSON consent summary of the installed version
    consent_hash TEXT NOT NULL DEFAULT '',   -- fingerprint the Human confirmed ('' = never)
    pending TEXT NOT NULL DEFAULT '',   -- JSON of an update waiting for re-consent
    last_error TEXT NOT NULL DEFAULT '',
    installed_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

-- plugin_settings: the values of a plugin's declared settings (ADR-0042, PB.2).
-- Secrets are stored the way provider credentials (accounts.credential_data)
-- and MCP env/headers are: a plain column of this database, never returned by
-- any read RPC. value is JSON (string, number or boolean).
CREATE TABLE IF NOT EXISTS plugin_settings (
    plugin_id TEXT NOT NULL,
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (plugin_id, key)
);

-- automations: signal -> task rules (ADR-0044). Human-authored only; the engine
-- in internal/automation owns their meaning, the store holds the columns.
-- signal/filter/template/rails are JSON. Additive.
CREATE TABLE IF NOT EXISTS automations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    enabled INTEGER NOT NULL DEFAULT 0,
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    signal_kind TEXT NOT NULL,
    signal TEXT NOT NULL DEFAULT '{}',
    filter TEXT NOT NULL DEFAULT '{}',
    template TEXT NOT NULL DEFAULT '{}',
    rails TEXT NOT NULL DEFAULT '{}',
    status TEXT NOT NULL DEFAULT 'active', -- 'active' | 'paused' (the engine's brake)
    paused_reason TEXT NOT NULL DEFAULT '',
    paused_at TIMESTAMP,
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    budget_blocked INTEGER NOT NULL DEFAULT 0, -- last run's reported cost reached the budget; a human resume/update clears it
    last_fired_at TIMESTAMP,
    next_run_at TIMESTAMP, -- cron sources: the next scheduled instant (UTC)
    poll_cursor TEXT NOT NULL DEFAULT '', -- polled sources: newest signal id already seen
    poll_next_allowed_at TIMESTAMP,
    poll_failures INTEGER NOT NULL DEFAULT 0,
    target_task_id INTEGER REFERENCES tasks(id) ON DELETE SET NULL,
    target_chat_id INTEGER REFERENCES chats(id) ON DELETE SET NULL,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

-- automation_audit: one row per signal evaluation (ADR-0044 section 6.7).
-- Append-only except the backfill of task_id/run_id/outcome/finished_at.
CREATE TABLE IF NOT EXISTS automation_audit (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    automation_id INTEGER NOT NULL REFERENCES automations(id) ON DELETE CASCADE,
    signal_kind TEXT NOT NULL,
    fingerprint TEXT NOT NULL,
    decision TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    manual INTEGER NOT NULL DEFAULT 0,
    catchup INTEGER NOT NULL DEFAULT 0,
    payload TEXT NOT NULL DEFAULT '', -- redacted signal payload JSON, capped 4 KiB
    task_id INTEGER,
    run_id TEXT NOT NULL DEFAULT '',
    outcome TEXT NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    finished_at TIMESTAMP
);
CREATE INDEX IF NOT EXISTS automation_audit_by_time ON automation_audit(automation_id, created_at);
CREATE INDEX IF NOT EXISTS automation_audit_by_fp ON automation_audit(automation_id, fingerprint, created_at);
-- validation_contracts: the per-milestone validation contract a Lead submits
-- before implementation (ADR-0045 §1). One immutable row per version; a
-- task's current contract is its highest version. Additive.
CREATE TABLE IF NOT EXISTS validation_contracts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id INTEGER NOT NULL REFERENCES tasks(id),
    version INTEGER NOT NULL,
    sha256 TEXT NOT NULL,
    body_json TEXT NOT NULL,            -- the validated front matter, canonical JSON
    body_md TEXT NOT NULL DEFAULT '',   -- the human-only markdown body (never given to a validator)
    created_at TIMESTAMP NOT NULL,
    UNIQUE (task_id, version)
);

-- validations: one validator run against {contract, commit} and its verdict
-- (ADR-0045 §3). A validator task is identified by a row here, not by a
-- column on tasks. verdict_json stays '' until the one verdict is written;
-- token_hash is the sha256 of the one-time verdict token. Additive.
CREATE TABLE IF NOT EXISTS validations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id INTEGER NOT NULL REFERENCES tasks(id),
    contract_id INTEGER NOT NULL REFERENCES validation_contracts(id),
    validator_profile TEXT NOT NULL DEFAULT '',
    commit_sha TEXT NOT NULL,
    ci_state TEXT NOT NULL DEFAULT '',       -- '' | success | failure | pending | none (commit CI at request time)
    run_id TEXT NOT NULL DEFAULT '',
    validator_task_id INTEGER,
    scratch_dir TEXT NOT NULL DEFAULT '',
    token_hash TEXT NOT NULL,
    verdict_json TEXT NOT NULL DEFAULT '',
    verdict_status TEXT NOT NULL DEFAULT '',  -- '' | pass | fail | blocked
    scope_violation INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL,
    finished_at TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_validations_task ON validations(task_id, id);

-- inbox_state: what the Human did to a derived inbox item (ADR-0045 §5): seen,
-- snoozed until a time, or resolved. Items themselves are never stored; a row
-- is garbage-collected once its key no longer derives. Additive.
CREATE TABLE IF NOT EXISTS inbox_state (
    key TEXT PRIMARY KEY,
    state TEXT NOT NULL,                -- 'seen' | 'snoozed' | 'resolved'
    snoozed_until TIMESTAMP,
    actor TEXT NOT NULL DEFAULT '',     -- 'local' | 'device:<id>'
    updated_at TIMESTAMP NOT NULL
);

-- provider_secrets: ADR-0046 section 4: provider secrets (vendor API keys),
-- write-only through provider.setSecret; never returned, logged or put in
-- config.yaml. Additive.
CREATE TABLE IF NOT EXISTS provider_secrets (
    instance_id TEXT NOT NULL,
    name TEXT NOT NULL,
    value TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (instance_id, name)
);

-- permission_policy_audit: one row per policy-engine evaluation (ADR-0047
-- 2.3): every evaluation appends a row (ask included) and the later human
-- or timeout outcome appends a second row linked by request_id. Append-only:
-- no update path; the only delete is the 90-day retention sweep. Additive.
CREATE TABLE IF NOT EXISTS permission_policy_audit (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at TIMESTAMP NOT NULL,
    run_id TEXT NOT NULL DEFAULT '',
    task_id INTEGER NOT NULL DEFAULT 0,
    request_id TEXT NOT NULL DEFAULT '',
    seat TEXT NOT NULL DEFAULT '',
    workspace_id INTEGER NOT NULL DEFAULT 0,
    tool TEXT NOT NULL DEFAULT '',
    target TEXT NOT NULL DEFAULT '',   -- redacted, heredocs elided, <= 512 chars
    paths TEXT NOT NULL DEFAULT '[]',  -- resolved, first 8, JSON
    decision TEXT NOT NULL,            -- allow | deny | ask | ask_human_allow | ask_human_deny | ask_timeout_deny | heredoc_revealed
    rule_id TEXT NOT NULL DEFAULT '',
    policy_sha TEXT NOT NULL DEFAULT '',
    reasons TEXT NOT NULL DEFAULT '',
    latency_ms INTEGER NOT NULL DEFAULT 0,
    actor TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_permission_policy_audit_task ON permission_policy_audit(task_id, id);
CREATE INDEX IF NOT EXISTS idx_permission_policy_audit_created_at ON permission_policy_audit(created_at);

-- fleet: ADR-0048 F1a, connected hosts. A host is one remote smind,
-- identified by its public key; a link is one direction of the pairing
-- (outbound = we dial it, inbound = it dials us) with its grant and
-- transport config as JSON. Additive.
CREATE TABLE IF NOT EXISTS fleet_hosts (
    host_id TEXT PRIMARY KEY,
    alias TEXT NOT NULL UNIQUE,
    pub BLOB NOT NULL,
    label TEXT NOT NULL DEFAULT '',
    labels TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL
);

CREATE TABLE IF NOT EXISTS fleet_links (
    host_id TEXT NOT NULL REFERENCES fleet_hosts(host_id) ON DELETE CASCADE,
    direction TEXT NOT NULL CHECK (direction IN ('outbound','inbound')),
    enabled INTEGER NOT NULL DEFAULT 0,
    grant_json TEXT NOT NULL DEFAULT '',
    transport_json TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (host_id, direction)
);

-- fleet_audit: one row per fleet exchange (ADR-0048 F1a). Append-only: no
-- update path; the only delete is the 30-day retention sweep. Additive.
CREATE TABLE IF NOT EXISTS fleet_audit (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    ts TIMESTAMP NOT NULL,
    direction TEXT NOT NULL,              -- 'out' | 'in'
    host_id TEXT NOT NULL,
    trace TEXT NOT NULL DEFAULT '',
    req_id TEXT NOT NULL DEFAULT '',
    method TEXT NOT NULL,
    task_id TEXT NOT NULL DEFAULT '',
    run_id TEXT NOT NULL DEFAULT '',
    outcome TEXT NOT NULL,
    code TEXT NOT NULL DEFAULT '',
    latency_ms INTEGER NOT NULL DEFAULT 0,
    bytes INTEGER NOT NULL DEFAULT 0,
    summary TEXT NOT NULL DEFAULT ''      -- redacted, <= 512 runes
);
CREATE INDEX IF NOT EXISTS idx_fleet_audit_ts ON fleet_audit(ts);
CREATE INDEX IF NOT EXISTS idx_fleet_audit_host ON fleet_audit(host_id, id);

-- fleet_watches: a local subscription to a remote task's runs (ADR-0048
-- F1a). No foreign key to fleet_hosts on purpose: a watch must survive
-- host removal so it can still deliver "host unavailable". Additive.
CREATE TABLE IF NOT EXISTS fleet_watches (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    host_id TEXT NOT NULL,
    remote_task_id TEXT NOT NULL,
    remote_run_id TEXT NOT NULL DEFAULT '',
    local_task_id INTEGER NOT NULL DEFAULT 0,
    chat_id INTEGER NOT NULL DEFAULT 0,
    cursor TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'open',   -- 'open' | 'closed'
    failures INTEGER NOT NULL DEFAULT 0,
    notify INTEGER NOT NULL DEFAULT 1,
    closed_reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_fleet_watches_run ON fleet_watches(host_id, remote_task_id, remote_run_id);

-- fleet_idem: idempotent inbound request handling keyed by (host_id,
-- idem_key); the stored response is replayed instead of re-executing.
-- Additive.
CREATE TABLE IF NOT EXISTS fleet_idem (
    host_id TEXT NOT NULL,
    idem_key TEXT NOT NULL,
    method TEXT NOT NULL,
    task_id TEXT NOT NULL DEFAULT '',
    run_id TEXT NOT NULL DEFAULT '',
    response TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (host_id, idem_key)
);

-- fleet_remote_tasks: the local mirror of a remote host's task. cost_usd
-- is NULL (unknown), never an estimate. Additive.
CREATE TABLE IF NOT EXISTS fleet_remote_tasks (
    host_id TEXT NOT NULL,
    remote_task_id TEXT NOT NULL,
    local_task_id INTEGER NOT NULL DEFAULT 0,
    title TEXT NOT NULL DEFAULT '',
    branch TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT '',
    cost_usd REAL,
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (host_id, remote_task_id)
);

-- steward_reviews: one Steward review of {task, head commit} (ADR-0047 §8); additive.
CREATE TABLE IF NOT EXISTS steward_reviews (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id INTEGER NOT NULL REFERENCES tasks(id),
    trigger_kind TEXT NOT NULL,              -- human | auto
    head_sha TEXT NOT NULL,
    contract_sha256 TEXT NOT NULL DEFAULT '',
    validation_id INTEGER NOT NULL DEFAULT 0,
    ci_state TEXT NOT NULL DEFAULT '',
    digest_json TEXT NOT NULL DEFAULT '',
    digest_sha256 TEXT NOT NULL DEFAULT '',
    policy_sha TEXT NOT NULL DEFAULT '',
    seat_verdict TEXT NOT NULL DEFAULT '',   -- '' | ACCEPTED | CHANGES | BLOCKED (what the seat submitted)
    verdict TEXT NOT NULL DEFAULT '',        -- '' | ACCEPTED | CHANGES | BLOCKED (clamped, stored)
    findings_json TEXT NOT NULL DEFAULT '',
    gates_json TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL DEFAULT '',
    run_id TEXT NOT NULL DEFAULT '',
    steward_task_id INTEGER NOT NULL DEFAULT 0,
    scratch_dir TEXT NOT NULL DEFAULT '',
    token_hash TEXT NOT NULL DEFAULT '',
    token_used INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL,                    -- pending | running | done | blocked
    blocked_reason TEXT NOT NULL DEFAULT '', -- timeout | budget | crashed | scope_violation | cancelled | base_unresolved
    scope_violation INTEGER NOT NULL DEFAULT 0,
    cost_usd REAL NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL,
    finished_at TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_steward_reviews_task ON steward_reviews(task_id, id);

-- steward_review_passes: one seat run of one review on one axis (ADR-0054); additive.
CREATE TABLE IF NOT EXISTS steward_review_passes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    review_id INTEGER NOT NULL REFERENCES steward_reviews(id),
    axis TEXT NOT NULL,                       -- standards | spec
    status TEXT NOT NULL,                     -- pending | running | done | blocked | skipped
    profile TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    run_id TEXT NOT NULL DEFAULT '',
    steward_task_id INTEGER NOT NULL DEFAULT 0,
    scratch_dir TEXT NOT NULL DEFAULT '',
    token_hash TEXT NOT NULL DEFAULT '',
    token_used INTEGER NOT NULL DEFAULT 0,
    seat_verdict TEXT NOT NULL DEFAULT '',    -- '' | ACCEPTED | CHANGES | BLOCKED (what this pass submitted)
    summary TEXT NOT NULL DEFAULT '',
    findings_json TEXT NOT NULL DEFAULT '',
    criteria_json TEXT NOT NULL DEFAULT '',   -- spec axis only
    blocked_reason TEXT NOT NULL DEFAULT '',  -- timeout | budget | crashed | cancelled | scope_violation | base_unresolved | no_spec
    cost_usd REAL NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL,
    finished_at TIMESTAMP,
    UNIQUE (review_id, axis)
);

-- permission_grants: saved "allow always in this project" decisions (ADR-0055
-- section 8, (#1444, removed 2026-12-09)). One row per project and exact
-- RAW command (command_sha = SHA-256 of the command the policy engine judged;
-- the command_display is the redacted, heredoc-elided text a human saw).
-- Written only by a human answer; never edited, only revoked or expired.
-- mcp_fingerprint voids the grant when the project's MCP servers change.
CREATE TABLE IF NOT EXISTS permission_grants (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    command_sha TEXT NOT NULL,
    command_len INTEGER NOT NULL,
    command_display TEXT NOT NULL,
    folder TEXT NOT NULL DEFAULT '',
    mcp_fingerprint TEXT NOT NULL DEFAULT '',
    class TEXT NOT NULL DEFAULT 'readonly',   -- 'readonly' | 'runner' (decided by the daemon, never the caller)
    runner_opt_in INTEGER NOT NULL DEFAULT 0, -- the human's explicit opt-in to run project code; required for 'runner'
    created_at TIMESTAMP NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    created_by TEXT NOT NULL DEFAULT '',
    source_run_id TEXT NOT NULL DEFAULT '',
    source_request_id TEXT NOT NULL DEFAULT '',
    revoked_at TIMESTAMP,
    revoked_by TEXT NOT NULL DEFAULT '',
    use_count INTEGER NOT NULL DEFAULT 0,
    last_used_at TIMESTAMP,
    UNIQUE (workspace_id, command_sha)
);

-- permission_grant_audit: every creation, use, revocation and refusal to apply
-- of a grant (kind: created | used | revoked | skipped_expired | skipped_void).
CREATE TABLE IF NOT EXISTS permission_grant_audit (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    grant_id INTEGER NOT NULL REFERENCES permission_grants(id) ON DELETE CASCADE,
    at TIMESTAMP NOT NULL,
    kind TEXT NOT NULL,
    actor TEXT NOT NULL DEFAULT '',
    run_id TEXT NOT NULL DEFAULT '',
    request_id TEXT NOT NULL DEFAULT '',
    note TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_permission_grant_audit_grant ON permission_grant_audit(grant_id, id);

-- browser_settings: the per-workspace agent-browser switch and allowlist
-- (ADR-0061). One row per workspace; no row means OFF with an empty
-- allowlist. allow_hosts is a JSON array of canonical hosts. Additive:
-- CREATE TABLE IF NOT EXISTS applies it to existing databases on the next
-- Open.
CREATE TABLE IF NOT EXISTS browser_settings (
    workspace_id INTEGER PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    enabled      INTEGER NOT NULL DEFAULT 0,
    allow_hosts  TEXT NOT NULL DEFAULT '[]',
    profile_mode TEXT NOT NULL DEFAULT 'ephemeral',
    updated_at   TIMESTAMP NOT NULL,
    updated_by   TEXT NOT NULL DEFAULT ''
);

-- workspace_modes: the per-workspace autonomy mode (#1334): "supervised" (a
-- request no rule allows waits for the Human) or "steward" (the Steward seat
-- answers asks that stay inside the task worktree). One row per workspace; no
-- row means supervised. preset records the last preset applied (informational).
-- merge_rule is the Supervisor's merge rule the Managed preset sets: "human"
-- (merges wait for the Human) or "rule" (CI green + validator pass).
CREATE TABLE IF NOT EXISTS workspace_modes (
    workspace_id INTEGER PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    mode         TEXT NOT NULL DEFAULT 'supervised',
    preset       TEXT NOT NULL DEFAULT '',
    merge_rule   TEXT NOT NULL DEFAULT 'human',
    updated_at   TIMESTAMP NOT NULL,
    updated_by   TEXT NOT NULL DEFAULT ''
);

-- workspace_ssh_targets: a workspace's SSH target (#1297, Discussion #1139): its
-- tasks get their worktree and run their agent CLI on that Linux host over ssh,
-- with no smind daemon there. One row per workspace; no row means local. Only a
-- host, user, port and paths are stored: credentials come from the user's SSH
-- agent and ssh config, never from this table.
CREATE TABLE IF NOT EXISTS workspace_ssh_targets (
    workspace_id INTEGER PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    host         TEXT NOT NULL,
    user         TEXT NOT NULL DEFAULT '',
    port         INTEGER NOT NULL DEFAULT 0,
    repo_path    TEXT NOT NULL,
    claude       TEXT NOT NULL DEFAULT '',
    updated_at   TIMESTAMP NOT NULL
);

-- task_ssh_targets: the SSH target bound to one task at creation time (#1297),
-- either inherited from workspace_ssh_targets or named explicitly on the task.
-- Keeping the binding per task ensures existing local tasks stay local when a
-- workspace later sets a target, and existing SSH tasks still diff/run/archive
-- cleanly if the workspace target changes or is cleared.
CREATE TABLE IF NOT EXISTS task_ssh_targets (
    task_id    INTEGER PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
    host       TEXT NOT NULL,
    user       TEXT NOT NULL DEFAULT '',
    port       INTEGER NOT NULL DEFAULT 0,
    repo_path  TEXT NOT NULL,
    claude     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL
);

-- chat_send_grants: a human-issued, revocable right for a supervisor task/profile
-- to submit follow-ups to one named existing chat in the same workspace
-- (Discussion #1202, Issue #1203). It authorizes only run.start (queue/start)
-- on that chat; it grants no stop/archive/permission/reparent authority.
CREATE TABLE IF NOT EXISTS chat_send_grants (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    supervisor_task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    supervisor_profile_id INTEGER NOT NULL REFERENCES agent_profiles(id) ON DELETE CASCADE,
    target_task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    target_chat_id INTEGER NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
    created_at TIMESTAMP NOT NULL,
    revoked_at TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_chat_send_grants_target ON chat_send_grants(target_chat_id, revoked_at);
CREATE INDEX IF NOT EXISTS idx_chat_send_grants_supervisor ON chat_send_grants(supervisor_task_id, revoked_at);

-- Event journal (#1230, E0, Discussion #1229): one row per committed state
-- transition, appended in the SAME transaction as the change (the outbox rule).
-- seq is the global order; id a ULID. payload is JSON, at most 2 KB, ids and the
-- changed scalar only (consumers re-read the rows). wake is the registry's
-- policy for the kind: 'wake' | 'digest' | 'silent'. Retention keeps
-- events.retentionDays and events.maxRows; event_consumers holds one durable
-- cursor per consumer, advanced in the same transaction as that consumer's effect.
CREATE TABLE IF NOT EXISTS events (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    id TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL,
    v INTEGER NOT NULL DEFAULT 1,
    workspace_id INTEGER NOT NULL DEFAULT 0,
    task_id INTEGER NOT NULL DEFAULT 0,
    run_id TEXT NOT NULL DEFAULT '',
    chat_id INTEGER NOT NULL DEFAULT 0,
    correlation TEXT NOT NULL DEFAULT '',
    causation TEXT NOT NULL DEFAULT '',
    wake TEXT NOT NULL,
    payload TEXT NOT NULL DEFAULT '{}',
    created_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_events_created_at ON events(created_at);
CREATE TABLE IF NOT EXISTS event_consumers (
    name TEXT PRIMARY KEY,
    cursor INTEGER NOT NULL DEFAULT 0,
    updated_at TIMESTAMP NOT NULL
);

-- Follows (#1246, E3, Discussion #1229): who must hear about a target task's
-- finished runs. A standing parent follow (dispatch NULL/'' and 0) is created
-- with every child task and lives as long as the child; a per-send follow is
-- created in the same transaction as the run row of a non-parent agent send (a
-- #1203 grant send included) and settles once that dispatch is noticed.
-- state: active | pending | settled | superseded | cancelled. since: only runs
-- started at or after it are followed (the backfill cutoff). follow_notices
-- holds one row per (follower task, run): notice_id is its primary key, so a
-- replay or restart cannot enqueue a second notice.
CREATE TABLE IF NOT EXISTS follows (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    follower_task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    follower_chat_id INTEGER NOT NULL DEFAULT 0,
    target_task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    dispatch_run_id TEXT NOT NULL DEFAULT '',
    dispatch_item_id INTEGER NOT NULL DEFAULT 0,
    origin TEXT NOT NULL,
    kinds TEXT NOT NULL DEFAULT 'run',
    state TEXT NOT NULL DEFAULT 'active',
    follow_until TIMESTAMP,
    pending_since TIMESTAMP,
    since TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_follows_target ON follows(target_task_id, state);
CREATE INDEX IF NOT EXISTS idx_follows_follower ON follows(follower_task_id, state);
CREATE TABLE IF NOT EXISTS follow_notices (
    notice_id TEXT PRIMARY KEY,
    follow_id INTEGER NOT NULL DEFAULT 0,
    run_id TEXT NOT NULL,
    state TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL
);

-- Push outbox (#1274, E5, Discussion #1229): durable notification queue and
-- restart-safe deduplication table. Every notification is inserted with a
-- unique dedupe_key (in the same transaction as the push journal consumer's
-- cursor advance for journaled events, or on Enqueue/Notify for live-only
-- events). Pending rows survive daemon restarts and are delivered once.
CREATE TABLE IF NOT EXISTS push_outbox (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    dedupe_key  TEXT NOT NULL UNIQUE,
    payload     TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'pending',
    attempts    INTEGER NOT NULL DEFAULT 0,
    last_error  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMP NOT NULL,
    sent_at     TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_push_outbox_pending ON push_outbox(status, id) WHERE status = 'pending';
-- PR watches (#1385): a persisted declared interest in one task's PR and its
-- mapped change events (ids and enums only, never review or log text).
CREATE TABLE IF NOT EXISTS pr_watches (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id              INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    workspace_id         INTEGER NOT NULL,
    repo                 TEXT NOT NULL,
    pr_number            INTEGER NOT NULL,
    created_by           TEXT NOT NULL DEFAULT 'human',
    status               TEXT NOT NULL DEFAULT 'active',
    observed             TEXT NOT NULL DEFAULT '',
    acked_event_id       INTEGER NOT NULL DEFAULT 0,
    poll_minutes         INTEGER NOT NULL DEFAULT 5,
    next_allowed_at      TIMESTAMP,
    last_polled_at       TIMESTAMP,
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    last_error_code      TEXT NOT NULL DEFAULT '',
    created_at           TIMESTAMP NOT NULL,
    updated_at           TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_pr_watches_task ON pr_watches(task_id, status);
CREATE TABLE IF NOT EXISTS pr_watch_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    watch_id    INTEGER NOT NULL REFERENCES pr_watches(id) ON DELETE CASCADE,
    fingerprint TEXT NOT NULL,
    event       TEXT NOT NULL,
    head_sha    TEXT NOT NULL DEFAULT '',
    payload     TEXT NOT NULL DEFAULT '{}',
    created_at  TIMESTAMP NOT NULL,
    UNIQUE (watch_id, fingerprint)
);
-- Chat compaction (#1151): a stored summary of a chat's older turns plus its
-- recent turns verbatim, delivered once to the fresh provider session the next
-- run starts. A VIEW over the chat's history: runs and run_events are never
-- touched, so every compaction can be undone or redone. Additive; lands after
-- the event-core schema PRs E3 (#1309) and E5 (#1302).
-- seed is the exact text the next run prepends (summary + kept turns);
-- seed_used_at is set when that run claimed it. prev_agent_session is the
-- provider session handle the compaction replaced (cleared so the next run
-- starts fresh), put back by a restore. omitted_json counts what the summary
-- left out (tool calls and results, permission decisions) so nothing is
-- dropped without a marker. Active = neither restored nor superseded.
CREATE TABLE IF NOT EXISTS chat_compactions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id INTEGER NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
    created_at TIMESTAMP NOT NULL,
    actor TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL,
    seed TEXT NOT NULL,
    kept_from_run_id TEXT NOT NULL DEFAULT '',
    turns_summarised INTEGER NOT NULL,
    turns_kept INTEGER NOT NULL,
    size_bytes INTEGER NOT NULL,
    token_estimate INTEGER NOT NULL,
    omitted_json TEXT NOT NULL DEFAULT '{}',
    prev_agent_session TEXT,
    seed_used_at TIMESTAMP,
    restored_at TIMESTAMP,
    superseded_at TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_chat_compactions_chat ON chat_compactions(chat_id, id);

-- workspace_permission_scopes: the answers of permission onboarding (#1335), one
-- row per workspace and scope ("read", "write", "run", "git-local", "git-remote",
-- "network", "packages", "host") with value "allow", "ask" or "deny". The rules a
-- workspace's scopes generate are derived from these rows on every ask. No rows
-- means onboarding never ran: no generated rules, behavior unchanged.
CREATE TABLE IF NOT EXISTS workspace_permission_scopes (
    workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    scope        TEXT NOT NULL,
    value        TEXT NOT NULL,
    updated_at   TIMESTAMP NOT NULL,
    updated_by   TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (workspace_id, scope)
);

-- #1429: first-run handoff eligibility and its durable one-time claim.
CREATE TABLE IF NOT EXISTS chat_handoff_seeds (
    chat_id INTEGER PRIMARY KEY REFERENCES chats(id) ON DELETE CASCADE,
    no_seed INTEGER NOT NULL DEFAULT 0,
    seed TEXT,
    used_at DATETIME
);

-- task_audit: append-only per-task audit records (e.g., #1430 profile_auto_pick
-- recording the chosen profile and reason when task_new uses profile: auto).
CREATE TABLE IF NOT EXISTS task_audit (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    profile_id INTEGER,
    profile_name TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_task_audit_task ON task_audit(task_id, id);

-- #1459: bounded host telemetry history (hostwatch). taken_at is unix seconds;
-- free_json is the free-space list of the sample ([{path,freeBytes,totalBytes}]).
CREATE TABLE IF NOT EXISTS host_samples (
    taken_at    INTEGER PRIMARY KEY,
    load1       REAL NOT NULL DEFAULT 0,
    load15      REAL NOT NULL DEFAULT 0,
    logical_cpu INTEGER NOT NULL DEFAULT 0,
    disk_tps    REAL NOT NULL DEFAULT 0,
    free_json   TEXT NOT NULL DEFAULT '[]'
);

-- #1421: PR watch infra-failure re-run ledger, enforcing 1 re-run per head SHA
-- and 5 per PR across restarts.
CREATE TABLE IF NOT EXISTS pr_watch_reruns (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    watch_id   INTEGER NOT NULL REFERENCES pr_watches(id) ON DELETE CASCADE,
    repo       TEXT NOT NULL,
    pr_number  INTEGER NOT NULL,
    head_sha   TEXT NOT NULL,
    run_id     INTEGER NOT NULL,
    reason     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_pr_watch_reruns_pr ON pr_watch_reruns(repo, pr_number, head_sha);

-- #1143: each client's own view (open workspace and task, each task's tabs,
-- panes and split sizes), so a reconnecting client restores its own layout from
-- the daemon. client_id is "<principal>/<window>", where the principal is
-- "device:<relay device id>" or "local:<client id>". The state is an opaque
-- bounded JSON object owned by the client; wsapi bounds its size and the
-- number of rows, prunes deleted tasks and workspaces on read, and deletes a
-- device's rows when the device is revoked.
CREATE TABLE IF NOT EXISTS client_view_state (
    client_id  TEXT PRIMARY KEY,
    state      TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

-- #1300: appearance setting groups the person chose to sync across devices
-- (theme, accent, fonts, density, accessibility). One row per group; value is
-- a small JSON object the client owns, bounded and group-checked by wsapi.
CREATE TABLE IF NOT EXISTS appearance_settings (
    group_name TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

-- #1295: per-provider session handles for a chat on a daemon-owned timeline.
-- chats.agent_session stays in sync with the active provider's handle; this
-- table preserves handles across provider switches so switching back can
-- resume a provider's prior session.
CREATE TABLE IF NOT EXISTS chat_provider_sessions (
    chat_id      INTEGER NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
    provider     TEXT NOT NULL,
    session_json TEXT NOT NULL,
    updated_at   TIMESTAMP NOT NULL,
    PRIMARY KEY (chat_id, provider)
);

-- #1295: provider-switch boundaries recorded on a chat's daemon-owned
-- timeline. Rewinding to a boundary retires turns from after_run_id onward
-- (runs.retired_at is stamped, never deleted) and stamps rewound_at here.
CREATE TABLE IF NOT EXISTS chat_timeline_boundaries (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id             INTEGER NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
    from_provider       TEXT NOT NULL,
    to_provider         TEXT NOT NULL,
    from_model          TEXT NOT NULL DEFAULT '',
    to_model            TEXT NOT NULL DEFAULT '',
    before_run_id       TEXT NOT NULL DEFAULT '',
    after_run_id        TEXT NOT NULL DEFAULT '',
    reason              TEXT NOT NULL DEFAULT 'switch',
    carry_mode          TEXT NOT NULL DEFAULT '',
    created_at          TIMESTAMP NOT NULL,
    rewound_at          TIMESTAMP,
    rewind_seed_pending INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_chat_timeline_boundaries_chat ON chat_timeline_boundaries(chat_id, id);

-- #1573: the Human's company profile (product, customers, voice, never-do
-- list, links), one row per daemon (id is always 1). A new chat's first
-- prompt carries it ahead of the workspace context. No row means an empty
-- profile. Only the Human writes it (company.profile.set is human-only).
CREATE TABLE IF NOT EXISTS company_profile (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    profile    TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

-- #1572: goals, the unit of work an autopilot pursues for the Human. Only the
-- Human creates, edits and moves them between states (the goal.* writes are
-- human-only); agents read them. A child's parent_id points at another goal;
-- stopping a parent stops every unfinished descendant in the same
-- transaction. connections is a JSON array of granted connection names.
CREATE TABLE IF NOT EXISTS goals (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    parent_id   INTEGER REFERENCES goals(id),
    title       TEXT NOT NULL,
    pack        TEXT NOT NULL DEFAULT '',
    criteria    TEXT NOT NULL DEFAULT '',
    deadline    TIMESTAMP,
    budget_usd  REAL,
    autonomy    TEXT NOT NULL DEFAULT 'L0',
    state       TEXT NOT NULL DEFAULT 'draft',
    connections TEXT NOT NULL DEFAULT '[]',
    weight      INTEGER, -- share weight (#1590), 1..10; NULL counts as 1
    created_at  TIMESTAMP NOT NULL,
    updated_at  TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_goals_parent ON goals(parent_id);

-- Goal decisions (#1579): a question about a goal only the Human answers,
-- shown in the Inbox as a goal_decision item. The options are fixed per kind
-- (internal/goal); the row keeps the question, the proposed budget of a
-- budget decision, and who answered what.
CREATE TABLE IF NOT EXISTS goal_decisions (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    goal_id      INTEGER NOT NULL REFERENCES goals(id),
    kind         TEXT NOT NULL,
    question     TEXT NOT NULL,
    budget_usd   REAL,
    raised_by    TEXT NOT NULL DEFAULT '',
    state        TEXT NOT NULL DEFAULT 'open',
    answer       TEXT NOT NULL DEFAULT '',
    answered_by  TEXT NOT NULL DEFAULT '',
    answered_at  TIMESTAMP,
    created_at   TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_goal_decisions_open ON goal_decisions(state, goal_id);

-- Every change of a goal's autonomy level (#1587): who moved it, from and to.
CREATE TABLE IF NOT EXISTS goal_autonomy_changes (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    goal_id    INTEGER NOT NULL REFERENCES goals(id),
    from_level TEXT NOT NULL,
    to_level   TEXT NOT NULL,
    actor      TEXT NOT NULL DEFAULT '',
    changed_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_goal_autonomy_changes_goal ON goal_autonomy_changes(goal_id, id);

-- Goal spend (#1574). goal_task_links ties a task (and every task under it)
-- to a goal; only the Human links. goal_runs records, when a run starts, the
-- goal its task belongs to, so a later relink never moves past spend. The
-- ledger reads cost and tokens from run_usage. task_id and run_id carry no
-- foreign key: deleting a task deletes its runs, and the ledger joins runs.
CREATE TABLE IF NOT EXISTS goal_task_links (
    task_id   INTEGER PRIMARY KEY,
    goal_id   INTEGER NOT NULL REFERENCES goals(id),
    actor     TEXT NOT NULL DEFAULT '',
    linked_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_goal_task_links_goal ON goal_task_links(goal_id);
CREATE TABLE IF NOT EXISTS goal_runs (
    run_id      TEXT PRIMARY KEY,
    goal_id     INTEGER NOT NULL REFERENCES goals(id),
    task_id     INTEGER NOT NULL,
    recorded_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_goal_runs_goal ON goal_runs(goal_id);
-- The Human's price table for estimating runs that report no cost, in USD
-- per million tokens; model is a lower-case prefix of the run's model id.
CREATE TABLE IF NOT EXISTS goal_prices (
    model                 TEXT PRIMARY KEY,
    input_per_mtok        REAL NOT NULL DEFAULT 0,
    cached_input_per_mtok REAL NOT NULL DEFAULT 0,
    cache_write_per_mtok  REAL NOT NULL DEFAULT 0,
    output_per_mtok       REAL NOT NULL DEFAULT 0,
    updated_at            TIMESTAMP NOT NULL
);
-- One row per budget threshold a goal crossed at a given budget, so the
-- Inbox gets one budget decision per crossing; raising the budget re-arms it.
CREATE TABLE IF NOT EXISTS goal_budget_alerts (
    goal_id    INTEGER NOT NULL REFERENCES goals(id),
    level      INTEGER NOT NULL,
    budget_usd REAL NOT NULL,
    raised_at  TIMESTAMP NOT NULL,
    PRIMARY KEY (goal_id, level, budget_usd)
);
-- Goal criteria results (#1576): one row per run of a goal's criteria script,
-- on the daemon's schedule or on the Human's demand.
CREATE TABLE IF NOT EXISTS goal_criteria_results (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    goal_id     INTEGER NOT NULL REFERENCES goals(id),
    run_trigger TEXT NOT NULL,
    script      TEXT NOT NULL,
    state       TEXT NOT NULL,
    value       REAL,
    exit_code   INTEGER NOT NULL,
    duration_ms INTEGER NOT NULL,
    output_tail TEXT NOT NULL DEFAULT '',
    ran_at      TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_goal_criteria_results_goal ON goal_criteria_results(goal_id, id);
-- Goal plans (#1577): a planner's breakdown of a goal (goal.Plan as JSON).
-- A plan that waits for the Human points at its plan_approval decision; the
-- answer moves the plan to approved or rejected in the same transaction.
CREATE TABLE IF NOT EXISTS goal_plans (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    goal_id      INTEGER NOT NULL REFERENCES goals(id),
    plan_json    TEXT NOT NULL,
    state        TEXT NOT NULL,
    submitted_by TEXT NOT NULL DEFAULT '',
    run_id       TEXT NOT NULL DEFAULT '',
    task_id      INTEGER,
    decision_id  INTEGER REFERENCES goal_decisions(id),
    decided_by   TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMP NOT NULL,
    decided_at   TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_goal_plans_goal ON goal_plans(goal_id, id);
CREATE INDEX IF NOT EXISTS idx_goal_plans_decision ON goal_plans(decision_id);
-- Applied plan items (#1578): what the daemon made from each item of an
-- approved plan. kind is issue (a GitHub issue, opened or an open one linked
-- because it had the same title) or task (an smind task linked to the goal).
-- One row per item, so applying a plan again skips the items already done.
CREATE TABLE IF NOT EXISTS goal_plan_items (
    plan_id      INTEGER NOT NULL REFERENCES goal_plans(id),
    item_index   INTEGER NOT NULL,
    goal_id      INTEGER NOT NULL REFERENCES goals(id),
    kind         TEXT NOT NULL,
    issue_number INTEGER,
    issue_url    TEXT NOT NULL DEFAULT '',
    task_id      INTEGER,
    linked       INTEGER NOT NULL DEFAULT 0,
    created_at   TIMESTAMP NOT NULL,
    PRIMARY KEY (plan_id, item_index)
);
CREATE INDEX IF NOT EXISTS idx_goal_plan_items_goal ON goal_plan_items(goal_id);
-- Daily goal digests (#1582): one row per workspace and local day. body is
-- the goal.Digest as JSON. workspace_id 0 holds the goals that have no task
-- linked in any workspace.
CREATE TABLE IF NOT EXISTS goal_digests (
    id           INTEGER PRIMARY KEY,
    workspace_id INTEGER NOT NULL,
    day          TEXT NOT NULL,
    body         TEXT NOT NULL,
    created_at   TIMESTAMP NOT NULL,
    UNIQUE (workspace_id, day)
);
-- Immediate goal alerts (#1582): one row per goal, alert kind and local day,
-- so a goal alerts at most once a day for each kind.
CREATE TABLE IF NOT EXISTS goal_alerts (
    goal_id INTEGER NOT NULL REFERENCES goals(id),
    kind    TEXT NOT NULL,
    day     TEXT NOT NULL,
    PRIMARY KEY (goal_id, kind, day)
);
-- Goal runner passes (#1580): one row per recorded pass of the daemon's goal
-- runner. mark is the goal.Mark at that pass as JSON, so the next pass can
-- tell progress; reason says why a pass stopped or paused the goal.
CREATE TABLE IF NOT EXISTS goal_passes (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    goal_id      INTEGER NOT NULL REFERENCES goals(id),
    pass_trigger TEXT NOT NULL,
    outcome      TEXT NOT NULL,
    reason       TEXT NOT NULL DEFAULT '',
    next         TEXT NOT NULL DEFAULT '',
    mark         TEXT NOT NULL DEFAULT '{}',
    passed_at    TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_goal_passes_goal ON goal_passes(goal_id, id);

-- Support watch (#1585): the goal runner starts a goal's Support seat when
-- GitHub issues or Discussions newer than seen_at arrive. seen_at moves on
-- only when a seat run was started (or on the first look, which starts none).
CREATE TABLE IF NOT EXISTS goal_support_watch (
    goal_id INTEGER PRIMARY KEY REFERENCES goals(id),
    seen_at TIMESTAMP NOT NULL
);
-- Reverts of a goal's merged work (#1587). The goal runner looks, at most
-- every few hours, for merged GitHub revert pull requests of the merged pull
-- requests of the goal's linked tasks; checked_at is its newest complete look
-- (none yet = reverts not measured). A found revert is kept for good.
CREATE TABLE IF NOT EXISTS goal_revert_watch (
    goal_id    INTEGER PRIMARY KEY REFERENCES goals(id),
    checked_at TIMESTAMP NOT NULL
);
CREATE TABLE IF NOT EXISTS goal_pr_reverts (
    goal_id     INTEGER NOT NULL REFERENCES goals(id),
    repo        TEXT NOT NULL,
    pr_number   INTEGER NOT NULL,
    reverted_by INTEGER NOT NULL,
    found_at    TIMESTAMP NOT NULL,
    PRIMARY KEY (goal_id, repo, pr_number)
);

-- Action classes (#1583): the Human's class table for MCP tools. tool is an
-- exact tool name (mcp__github__create_issue) or a whole server
-- (mcp__github__*); a tool with no row takes the built-in default.
CREATE TABLE IF NOT EXISTS action_classes (
    tool       TEXT PRIMARY KEY,
    class      TEXT NOT NULL,
    actor      TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMP NOT NULL
);

-- Outbound action log (#1583): every MCP call above read that an agent of a
-- goal asked to make, and what became of the ask.
CREATE TABLE IF NOT EXISTS goal_outbound_actions (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    goal_id    INTEGER NOT NULL REFERENCES goals(id),
    run_id     TEXT NOT NULL DEFAULT '',
    seat       TEXT NOT NULL DEFAULT '',
    tool       TEXT NOT NULL,
    class      TEXT NOT NULL,
    target     TEXT NOT NULL DEFAULT '',
    summary    TEXT NOT NULL DEFAULT '',
    outcome    TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_goal_outbound_goal ON goal_outbound_actions(goal_id, id);

-- Outbound drafts (#1585): a reply or a docs page a seat drafted for a goal.
-- Each waits on a draft_approval decision; the Human's answer approves or
-- rejects it. Nothing here is ever sent by the daemon.
CREATE TABLE IF NOT EXISTS goal_drafts (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    goal_id     INTEGER NOT NULL REFERENCES goals(id),
    decision_id INTEGER REFERENCES goal_decisions(id),
    run_id      TEXT NOT NULL DEFAULT '',
    channel     TEXT NOT NULL,
    target      TEXT NOT NULL,
    subject     TEXT NOT NULL,
    body        TEXT NOT NULL,
    state       TEXT NOT NULL,
    decided_by  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMP NOT NULL,
    decided_at  TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_goal_drafts_goal ON goal_drafts(goal_id, id);
CREATE INDEX IF NOT EXISTS idx_goal_drafts_decision ON goal_drafts(decision_id);

-- Standing rules (#1588): the Human lets one kind of outbound call of a goal
-- run without an answer, after a cancel window and up to a daily cap. Each
-- held call is a goal_rule_holds row that waits on a cancel_window decision.
CREATE TABLE IF NOT EXISTS goal_standing_rules (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    goal_id         INTEGER NOT NULL REFERENCES goals(id),
    connection      TEXT NOT NULL,
    class           TEXT NOT NULL,
    daily_cap       INTEGER NOT NULL,
    cancel_window_s INTEGER NOT NULL,
    created_by      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMP NOT NULL,
    UNIQUE (goal_id, connection, class)
);
CREATE TABLE IF NOT EXISTS goal_rule_holds (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    goal_id     INTEGER NOT NULL REFERENCES goals(id),
    rule_id     INTEGER NOT NULL,
    decision_id INTEGER REFERENCES goal_decisions(id),
    run_id      TEXT NOT NULL DEFAULT '',
    tool        TEXT NOT NULL,
    state       TEXT NOT NULL,
    run_after   TIMESTAMP NOT NULL,
    decided_by  TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMP NOT NULL,
    decided_at  TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_goal_rule_holds_rule ON goal_rule_holds(rule_id, created_at);
CREATE INDEX IF NOT EXISTS idx_goal_rule_holds_decision ON goal_rule_holds(decision_id);

-- Auto-enqueue (#1420). workspace_auto_enqueue holds the Human's per-workspace
-- choice; no row means on (the Human's default). merge_enqueue_audit keeps one
-- row per enqueue, failed enqueue or skip of a pull request head, with the
-- reason; the unique key keeps a skip that repeats on every pass to one row.
CREATE TABLE IF NOT EXISTS workspace_auto_enqueue (
    workspace_id INTEGER PRIMARY KEY,
    enabled      INTEGER NOT NULL,
    updated_by   TEXT NOT NULL DEFAULT '',
    updated_at   TIMESTAMP NOT NULL
);
CREATE TABLE IF NOT EXISTS merge_enqueue_audit (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id    INTEGER NOT NULL,
    pr_number  INTEGER NOT NULL,
    head_sha   TEXT NOT NULL,
    outcome    TEXT NOT NULL,
    reason     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    UNIQUE (task_id, pr_number, head_sha, outcome, reason)
);
CREATE INDEX IF NOT EXISTS idx_merge_enqueue_audit_task ON merge_enqueue_audit(task_id, created_at);
-- Plugin notices (#1426): text a plugin with ui.notify puts in the Inbox. A
-- repeated (plugin_id, key) is one notice.
CREATE TABLE IF NOT EXISTS plugin_notices (
    id         INTEGER PRIMARY KEY,
    plugin_id  TEXT NOT NULL,
    key        TEXT NOT NULL,
    title      TEXT NOT NULL,
    body       TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    UNIQUE (plugin_id, key)
);
-- Review labels (#1284): the Human's accept/reject of a handoff and
-- agree/disagree with a steward verdict, kept as the eval harness's labelled
-- dataset. One row per (kind, subject): a later label replaces the earlier.
CREATE TABLE IF NOT EXISTS review_labels (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    kind       TEXT NOT NULL,              -- handoff | steward
    subject    TEXT NOT NULL,              -- handoff: run id; steward: review id
    task_id    INTEGER NOT NULL DEFAULT 0,
    judged     TEXT NOT NULL DEFAULT '',   -- the labelled call: handoff outcome or steward verdict
    label      TEXT NOT NULL,              -- handoff: accepted | rejected; steward: agree | disagree
    reason     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL,
    UNIQUE (kind, subject)
);

-- Content guardrails (#1155). guardrail_settings holds the Human's choice per
-- workspace or per agent profile (a profile's row replaces its workspace's
-- for runs on that profile); no row means off. guardrail_hits keeps one row
-- per finding that redacted or blocked content, with a hash of the matched
-- text and never the text itself. guardrail_exceptions are the Human's
-- audited allowances of one matched string (by hash) in one workspace; a
-- revoked exception stays as a row with revoked_at set.
CREATE TABLE IF NOT EXISTS guardrail_settings (
    scope        TEXT NOT NULL,
    scope_id     INTEGER NOT NULL,
    prompts      TEXT NOT NULL DEFAULT 'off',
    tool_results TEXT NOT NULL DEFAULT 'off',
    detectors    TEXT NOT NULL DEFAULT '',
    updated_by   TEXT NOT NULL DEFAULT '',
    updated_at   TIMESTAMP NOT NULL,
    PRIMARY KEY (scope, scope_id)
);
CREATE TABLE IF NOT EXISTS guardrail_hits (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER NOT NULL,
    task_id      INTEGER NOT NULL DEFAULT 0,
    run_id       TEXT NOT NULL DEFAULT '',
    direction    TEXT NOT NULL,
    source       TEXT NOT NULL DEFAULT '',
    detector     TEXT NOT NULL,
    kind         TEXT NOT NULL,
    location     TEXT NOT NULL,
    match_hash   TEXT NOT NULL,
    action       TEXT NOT NULL,
    created_at   TIMESTAMP NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_guardrail_hits_workspace ON guardrail_hits(workspace_id, id);
CREATE TABLE IF NOT EXISTS guardrail_exceptions (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id INTEGER NOT NULL,
    match_hash   TEXT NOT NULL,
    detector     TEXT NOT NULL,
    kind         TEXT NOT NULL,
    hit_id       INTEGER NOT NULL,
    reason       TEXT NOT NULL DEFAULT '',
    created_by   TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMP NOT NULL,
    revoked_by   TEXT NOT NULL DEFAULT '',
    revoked_at   TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_guardrail_exceptions_workspace ON guardrail_exceptions(workspace_id, match_hash);
