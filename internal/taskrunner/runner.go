package taskrunner

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	claudecode "github.com/spacingmind/claude-agent-sdk-go"
	"github.com/spacingmind/smind/internal/acp"
	"github.com/spacingmind/smind/internal/claudecli"
	"github.com/spacingmind/smind/internal/codex"
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/memscope"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/scratch"
	"github.com/spacingmind/smind/internal/sshtarget"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/version"
	"github.com/spacingmind/smind/internal/workspace"
)

// acpBackend is the subset of *acp.Client's methods RunPrompt needs to
// drive a GLM (or other ACP) turn. It exists only so tests can substitute a
// client wired to a fake agent binary via Runner.newACPClient; production
// code always gets it from acp.New, whose real *acp.Client satisfies it.
type acpBackend interface {
	Initialize(ctx context.Context) error
	NewSession(ctx context.Context, cwd string, mcpServers []any) (string, []acp.ConfigOption, error)
	LoadSession(ctx context.Context, sessionID, cwd string, mcpServers []any) ([]acp.ConfigOption, error)
	ResumeSession(ctx context.Context, sessionID, cwd string, mcpServers []any) ([]acp.ConfigOption, error)
	LoadSessionReplay(ctx context.Context, sessionID, cwd string, updates chan<- acp.SessionUpdate) ([]acp.ConfigOption, error)
	SupportsLoadSession() bool
	SupportsResumeSession() bool
	SupportsMcpStdio() bool
	SupportsMcpHttp() bool
	SupportsMcpSSE() bool
	SupportsImagePrompt() bool
	SetSessionConfigOption(ctx context.Context, sessionID, configID, value string) ([]acp.ConfigOption, error)
	SessionModes(sessionID string) (acp.SessionModeState, bool)
	SetSessionMode(ctx context.Context, sessionID, modeID string) error
	WaitForInitialCommands(ctx context.Context, sessionID string, timeout time.Duration) error
	Prompt(ctx context.Context, sessionID, text string, updates chan<- acp.SessionUpdate, opts ...acp.PromptOption) (string, error)
	PromptUsage(sessionID string) (acp.PromptUsage, bool)
	// InstanceID identifies the agent process behind this client.
	InstanceID() string
	// PID is the agent process's id, the root of the run's process tree (0:
	// unknown, and then the run gets no browser).
	PID() int
	Close() error
}

// claudeBackend is the subset of *claudecode.Client's methods RunPrompt
// needs to drive a Claude Code native turn. Exists for the same
// test-substitution reason as acpBackend.
type claudeBackend interface {
	Prompt(ctx context.Context, text string, updates chan<- claudecode.Message) (claudecode.ResultMessage, error)
	PromptBlocks(ctx context.Context, blocks []claudecode.PromptBlock, updates chan<- claudecode.Message) (claudecode.ResultMessage, error)
	SetPermissionModeEffective(ctx context.Context, mode string) (string, error)
	SetModel(ctx context.Context, model *string) error
	Close() error
}

// codexBackend is the subset of *codex.Client's methods RunPrompt needs to
// drive a Codex-native turn. Same shape as acpBackend (Codex's client also
// needs an explicit Initialize/NewSession handshake, unlike claudeBackend),
// same test-substitution reason.
type codexBackend interface {
	Initialize(ctx context.Context) error
	NewSession(ctx context.Context, cwd string) (string, error)
	ResumeSession(ctx context.Context, threadID, cwd string) (string, error)
	Prompt(ctx context.Context, threadID, text string, updates chan<- codex.Update, opts ...codex.PromptOption) (string, error)
	ThreadTokenUsage(threadID string) (codex.TokenUsage, bool)
	ListModels(ctx context.Context) ([]codex.ModelInfo, error)
	Close() error
}

// Option configures a Runner constructed via New.
type Option func(*Runner)

// WithACPPermissionPolicy sets the acp.PermissionPolicy passed to every GLM
// (or other ACP) client this Runner constructs. Left unset, acp.New's own
// default (AutoApprovePolicy) applies.
func WithACPPermissionPolicy(p acp.PermissionPolicy) Option {
	return func(r *Runner) { r.acpPermissionPolicy = p }
}

// WithClaudeCodePermissionPolicy sets the claudecode.PermissionPolicy
// passed to every Claude Code native client this Runner constructs. Left
// unset, claudecode.New's own default (AutoDenyPolicy) applies.
func WithClaudeCodePermissionPolicy(p claudecode.PermissionPolicy) Option {
	return func(r *Runner) { r.claudePermissionPolicy = p }
}

// WithACPCommand overrides the command spawned for provider's turns, in
// place of its default (acp.GLMCommand() for ProviderGLM,
// acp.KimiCommand() for ProviderKimi). This is the only seam RunPrompt's
// ACP path exposes for pointing a given ACP-speaking provider at something
// other than its real agent: acpBackend/claudeBackend and the
// newACPClient/newClaudeClient fields that satisfy them from within this
// package's own tests are unexported, so a caller in another package (e.g.
// internal/server's tests, which need to drive RunPrompt without a real
// `npx`/GLM or Kimi Code install) has no way to substitute a fake backend
// directly. Overriding just the command -- letting it point at a compiled
// fake-agent binary that still speaks real ACP over stdio -- covers that
// need without exporting the backend interfaces themselves. Each provider's
// override is independent: overriding ProviderGLM's command has no effect
// on ProviderKimi's, and vice versa.
func WithACPCommand(provider Provider, command []string) Option {
	return func(r *Runner) { r.acpCommands[provider] = command }
}

// WithCodexPermissionPolicy sets the codex.PermissionPolicy passed to every
// Codex-native client this Runner constructs. Left unset, codex.New's own
// default (AutoApprovePolicy) applies.
func WithCodexPermissionPolicy(p codex.PermissionPolicy) Option {
	return func(r *Runner) { r.codexPermissionPolicy = p }
}

// WithClaudeCLIPath makes claude-native runs (RunPrompt and RunPromptIsolated)
// start the CLI at path, with env appended to the CLI's environment, instead
// of the platform default. The seam for tests that re-execute their own
// binary as the fake CLI (internal/taskrunner/fakeclaude).
func WithClaudeCLIPath(path string, env ...string) Option {
	return func(r *Runner) {
		r.claudeLaunch = func() (string, []string, error) { return path, env, nil }
	}
}

// WithDefaultModel sets the model a run of provider uses when it names none
// (config providers.<id>.defaultModel). Empty or unset keeps the provider's
// own default. See Runner.DefaultModel.
func WithDefaultModel(provider Provider, model string) Option {
	return func(r *Runner) { r.SetDefaultModel(provider, model) }
}

// SetDefaultModel changes the default model of provider on a live Runner
// (the provider.setDefaultModel RPC). Empty clears it, as WithDefaultModel
// does. Safe for concurrent use with DefaultModel.
func (r *Runner) SetDefaultModel(provider Provider, model string) {
	r.defaultModelsMu.Lock()
	defer r.defaultModelsMu.Unlock()
	if model == "" {
		delete(r.defaultModels, provider)
		return
	}
	r.defaultModels[provider] = model
}

// WithProviderEnv sets the launch env of provider (config providers.<id>.env,
// already validated by config.ValidateProviderEnv): NAME -> value, applied to
// every launch of that provider. See Runner.SetProviderEnv.
func WithProviderEnv(provider Provider, env map[string]string) Option {
	return func(r *Runner) {
		for k, v := range env {
			r.SetProviderEnv(provider, k, v)
		}
	}
}

// SetProviderEnv sets (or, for an empty value, clears) one launch-env entry of
// provider on a live Runner (the provider.setEnv RPC). The next launch of the
// provider reads it and it wins over the daemon's own environment; a run
// already started keeps the environment it started with. Safe for concurrent
// use with ProviderEnv. The caller validates key and value.
func (r *Runner) SetProviderEnv(provider Provider, key, value string) {
	r.providerEnvMu.Lock()
	defer r.providerEnvMu.Unlock()
	if value == "" {
		delete(r.providerEnv[provider], key)
		return
	}
	if r.providerEnv == nil {
		r.providerEnv = make(map[Provider]map[string]string)
	}
	if r.providerEnv[provider] == nil {
		r.providerEnv[provider] = make(map[string]string)
	}
	r.providerEnv[provider][key] = value
}

// ProviderEnv returns a copy of provider's launch env, nil when none: the
// configured providers.<id>.env of a built-in provider, or the allowlisted
// env of a provider instance (its providers.custom entry; an entry set live
// through SetProviderEnv wins).
func (r *Runner) ProviderEnv(provider Provider) map[string]string {
	var out map[string]string
	if spec, ok := r.providerRegistry().Get(string(provider)); ok && spec.IsInstance() && len(spec.Env) > 0 {
		out = spec.Env // Get returned a copy
	}
	r.providerEnvMu.RLock()
	defer r.providerEnvMu.RUnlock()
	for k, v := range r.providerEnv[provider] {
		if out == nil {
			out = make(map[string]string)
		}
		out[k] = v
	}
	return out
}

// providerEnvEntries is ProviderEnv as sorted NAME=VALUE entries, for
// appending after the inherited environment (last entry wins).
func (r *Runner) providerEnvEntries(provider Provider) []string {
	env := r.ProviderEnv(provider)
	entries := make([]string, 0, len(env))
	for k, v := range env {
		entries = append(entries, k+"="+v)
	}
	sort.Strings(entries)
	return entries
}

// WithCodexCommand overrides the command spawned for ProviderCodexNative
// turns, in place of the default codex.DefaultCommand(). Same reasoning and
// use (pointing at a compiled fake-agent binary in tests) as
// WithACPCommand.
func WithCodexCommand(command []string) Option {
	return func(r *Runner) { r.codexCommand = command }
}

// WithSessionStore overrides the SessionStore every provider's RunPrompt
// call reads a resume handle from and writes one back to, in place of
// New's own MemorySessionStore. Until ADR-0016 P1 lands (chats.agent_session),
// this is the only seam for a caller wanting session continuity to survive
// a daemon restart -- see SessionStore's doc comment.
func WithSessionStore(store SessionStore) Option {
	return func(r *Runner) { r.sessionStore = store }
}

// Runner drives task turns against a real agent backend (ACP or Claude Code
// native), translating each backend's native streaming updates into the
// unified Event type.
//
// Permission policy is a Runner-level default rather than a RunPrompt
// parameter: acp.PermissionPolicy and claudecode.PermissionPolicy are
// already the real seam for this decision (an option-list vs. an
// allow/deny/updated-input decision, shaped that way for good
// protocol-specific reasons in their own packages), and nothing here needs
// a third, unified policy abstraction on top of them -- there's no caller
// yet whose requirements would justify designing one. RunPrompt's own
// signature is fixed by callers above this layer (task id, provider,
// prompt, events); a policy is deployment-wide configuration, not a
// per-call decision, so it belongs at construction time, consistent with
// how acp.New and claudecode.New already take it as an option rather than
// a per-call argument.
type Runner struct {
	grokCommand []string // test override; production reads the registry command

	wm *workspace.Manager

	acpPermissionPolicy    acp.PermissionPolicy
	claudePermissionPolicy claudecode.PermissionPolicy
	codexPermissionPolicy  codex.PermissionPolicy

	// acpCommands maps each ACP-speaking provider to the command spawned for
	// its turns. Seeded in New with every known ACP provider's real default
	// (acp.GLMCommand(), acp.KimiCommand()); overridable per-provider via
	// WithACPCommand. A provider with no entry (shouldn't happen for any
	// Provider constant this package defines) fails fast in runACP rather
	// than spawning an empty command.
	acpCommands map[Provider][]string

	// defaultModels maps a provider to the configured default model
	// (WithDefaultModel); a provider with no entry runs its own default.
	defaultModels map[Provider]string
	// defaultModelsMu guards defaultModels (SetDefaultModel runs live).
	defaultModelsMu sync.RWMutex

	// providerEnv is the configured launch env per provider
	// (WithProviderEnv); providerEnvMu guards it (SetProviderEnv runs live).
	providerEnv   map[Provider]map[string]string
	providerEnvMu sync.RWMutex

	// providerSecrets is the store SecretEnv refs are resolved from at
	// launch (WithProviderSecrets; nil: a spec with a secret fails it).
	providerSecrets ProviderSecretSource
	// scrubSubprocessEnv is whether launches set
	// CLAUDE_CODE_SUBPROCESS_ENV_SCRUB for claude-code instances that hold
	// a secret (off: scrubSubprocessEnvDefault, ADR-0046 section 7).
	scrubSubprocessEnv bool

	// scratch, when set (WithScratch), gives every agent run a private
	// scratch dir whose path lands first in the launch env as TMPDIR (see
	// scratch_env.go).
	scratch *scratch.Manager
	// sharedCaches, when non-empty (WithSharedCaches), adds shared build
	// cache dirs to every agent launch env, prepended so a pinned
	// provider/task value wins.
	sharedCaches scratch.SharedCaches

	// registry is the provider table (nil: providers.Default).
	registry *providers.Registry

	// codexCommand, when set (WithCodexCommand), replaces the registry's command
	// for every codex-native provider.
	// Not part of acpCommands: Codex isn't an ACP-speaking provider (see
	// internal/codex's package doc comment), so it doesn't belong in that
	// map.
	codexCommand []string

	// acpSessions tracks each chat's most recent ACP session (see
	// acpSessionState in config_options.go), keyed by chat ID, so
	// ConfigOptions/SetSessionConfigOption can reach a chat's live session
	// without RunPrompt handing its per-turn client to anyone. Keyed by
	// chat, not task ((removed 2026-12-09, see git history)
	// §4): two chats of the same task can now run concurrently, and a
	// task-keyed map would let one chat's teardown null out another
	// chat's live client. Guarded by sessionMu.
	acpSessions map[int64]*acpSessionState
	sessionMu   sync.Mutex

	// acpModes caches each ACP provider's discovered permission modes
	// (see acp_modes.go), guarded by modeMu. acpModeProbe enables
	// background discovery probes (WithACPModeProbe).
	acpModes map[Provider]acpModeCacheEntry

	// claudeClients holds each chat's live Claude Code session for the
	// duration of its turn (see live_mode.go), guarded by sessionMu.
	claudeClients map[int64]*claudeSessionState
	// codexSteers holds each chat's live Codex client so Steer can send
	// turn/steer. Guarded by sessionMu. A client that does not implement
	// Steer is tracked and then reported as no live turn.
	codexSteers map[int64]codexBackend
	// claudeModels is each live Claude chat's current requested model
	// ("" = provider default), for the synthetic model config option.
	// Guarded by sessionMu, like claudeClients.
	claudeModels map[int64]string
	modeMu       sync.Mutex
	acpModeProbe bool

	// mcpServers, when set via WithMcpServers, supplies the configured
	// MCP servers passed to ACP and Claude-native turns (ADR-0018). Nil
	// means the feature is fully off. lookPath resolves a stdio server's
	// bare command (defaults to exec.LookPath; injectable for tests).
	mcpServers McpServerSource
	// smindBinary is the built-in orchestration entry's executable
	// (WithSmindBinary); "" resolves os.Executable lazily.
	smindBinary string
	lookPath    func(string) (string, error)

	// memScopes puts each agent run's process tree in its own capped
	// systemd user scope (#1141); nil means no caps.
	memScopes *memscope.Manager

	// sessionStore holds the resumable SessionHandle each provider's
	// RunPrompt call reads before a turn and writes after one, keyed by
	// chat ID -- see SessionHandle/SessionStore's doc comments. Defaults to
	// an empty MemorySessionStore; overridable via WithSessionStore.
	sessionStore SessionStore

	// newACPClient, newClaudeClient, and newCodexClient default to wrapping
	// acp.New, claudecode.New, and codex.New. Overridable only from within
	// this package's tests, to point at a fake agent binary / fake CLI
	// instead of a real one -- none of the three client packages expose a
	// constructor seam of their own, and a broader public abstraction isn't
	// warranted for a need this narrow.
	newACPClient    func(command []string, opts ...acp.Option) (acpBackend, error)
	newClaudeClient func(worktreePath string, opts ...claudecode.Option) (claudeBackend, error)
	newCodexClient  func(command []string, opts ...codex.Option) (codexBackend, error)

	// claudeLaunch reports how to start the Claude CLI: a CLI path to hand
	// claudecode.WithCLIPath and env entries for the CLI. Defaults to
	// claudecli.LaunchSpec, which is a no-op off Windows and, on Windows,
	// resolves the real claude.exe (never a .cmd shim) and routes the
	// start through a smind.exe launcher that puts the CLI in a kill-on-
	// close Job Object. Nil means "the SDK's own defaults" (tests that
	// point newClaudeClient at a fake CLI).
	claudeLaunch func() (cliPath string, env []string, err error)

	// sshLaunch builds the launcher that runs the Claude CLI on an SSH target
	// (#1297); nil means sshtarget.Launcher. Tests swap in a fake CLI.
	sshLaunch func(t sshtarget.Target, remoteDir string, env []string) (cliPath string, launchEnv []string, err error)

	// claudeReportsPID says whether the Claude client can report its CLI's
	// process id (the SDK's Client.PID, v0.4.3+). Only then does a claude run get a
	// browser row: its socket is bound to that process. Defaults to a check of
	// the real client type; tests set it for a fake.
	claudeReportsPID bool
}

// New returns a Runner backed by wm.
func New(wm *workspace.Manager, opts ...Option) *Runner {
	r := &Runner{
		claudeReportsPID:   claudeClientReportsPID(),
		wm:                 wm,
		acpSessions:        map[int64]*acpSessionState{},
		acpModes:           map[Provider]acpModeCacheEntry{},
		claudeClients:      map[int64]*claudeSessionState{},
		codexSteers:        map[int64]codexBackend{},
		claudeModels:       map[int64]string{},
		sessionStore:       NewMemorySessionStore(),
		defaultModels:      map[Provider]string{},
		acpCommands:        map[Provider][]string{},
		lookPath:           exec.LookPath,
		claudeLaunch:       claudecli.LaunchSpec,
		scrubSubprocessEnv: scrubSubprocessEnvDefault,
		newACPClient: func(command []string, opts ...acp.Option) (acpBackend, error) {
			return acp.New(command, opts...)
		},
		newClaudeClient: func(worktreePath string, opts ...claudecode.Option) (claudeBackend, error) {
			return claudecode.New(worktreePath, opts...)
		},
		newCodexClient: func(command []string, opts ...codex.Option) (codexBackend, error) {
			return codex.New(command, opts...)
		},
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// claudeLaunchSpec returns the CLI path and env entries to start the Claude
// CLI with, or "" when the SDK's own discovery and process handling apply.
func (r *Runner) claudeLaunchSpec() (cliPath string, env []string, err error) {
	if r.claudeLaunch == nil {
		return "", nil, nil
	}
	return r.claudeLaunch()
}

// lookPathFunc returns the Runner's command resolver, defaulting to
// exec.LookPath on a hand-built zero-value Runner.
func (r *Runner) lookPathFunc() func(string) (string, error) {
	if r.lookPath == nil {
		return exec.LookPath
	}
	return r.lookPath
}

// RunPrompt looks up taskID, spawns the agent backend named by provider
// rooted at the task's worktree, and drives one prompt turn: every text
// chunk the backend streams is translated into an Event and forwarded onto
// events as it arrives, followed by exactly one final EventTypeDone once
// the turn completes. events is always closed before RunPrompt returns,
// whether it returns an error or not, so a caller can unconditionally range
// over it.
//
// chatID identifies the (removed 2026-12-09, see git history) chat
// this turn belongs to -- RunPrompt itself does no chat validation (that's
// internal/runs.Registry.Start's job, one layer up); it only uses chatID as
// the acpSessions key (so ConfigOptions/SetSessionConfigOption can reach
// the right live session even while a sibling chat of the same task has
// its own turn in flight) and as the sessionStore key (so a chat's resume
// handle -- SessionHandle -- is its own, distinct from any sibling chat's).
//
// decider, if non-nil, overrides the Runner-level acp.PermissionPolicy/
// claudecode.PermissionPolicy default for this call only -- see
// PermissionDecider's doc comment for why a human-in-the-loop decider is
// inherently per-call rather than Runner-wide configuration. nil preserves
// today's behavior exactly: each provider falls through to its own
// Runner-level default.
//
// perm is the run's provider-native permission settings (ADR-0019): Mode is
// one of the provider's own ModeInfo ids ("" for the provider's
// DefaultMode), applied natively -- Claude Code's --permission-mode,
// Codex's thread approvalPolicy/sandbox preset, an ACP agent's
// session/set_mode. AutoAccept (ACP only) approves every permission
// prompt; with a decider it's the decider's job (internal/runs records the
// auto-accept), without one acp.AutoApprovePolicy is installed. Whatever
// the provider's mode still escalates goes to decider.
//
// model is the requested model (ADR-0025): "" leaves the provider's
// default in place and changes nothing about the spawn; otherwise it is
// validated (syntax always, membership once the provider's catalog is
// discovered) before anything is spawned, then applied natively -- Claude's
// --model, an ACP session/set_config_option on the agent's model option,
// Codex's thread/start `model`.
//
// thinkingLevel is provider-scoped (see ThinkingLevel and ResolveLevel): it
// is re-resolved here as an inherited level, so one the provider or model
// does not support is dropped with a session note. ThinkingLevelUnspecified
// (the zero value) leaves the provider's own default in place.
//
// The backend client spawned for this call is not reused: RunPrompt owns
// its subprocess end to end and closes it before returning. ctx cancellation
// propagates into the backend's turn call, aborting it, after which the
// client is still closed as normal -- so a cancelled RunPrompt does not
// leak the subprocess.
func (r *Runner) RunPrompt(ctx context.Context, taskID, chatID int64, provider Provider, prompt string, decider PermissionDecider, perm PermissionSettings, thinkingLevel ThinkingLevel, model string, events chan<- Event) error {
	defer close(events)

	task, err := r.wm.GetTask(taskID)
	if err != nil {
		return fmt.Errorf("taskrunner: get task %d: %w", taskID, err)
	}
	if task.WorktreePath == nil {
		return fmt.Errorf("taskrunner: task %d has no worktree (never materialized by CreateTask, or already archived)", taskID)
	}
	worktreePath := *task.WorktreePath
	gitless := task.IsGitless()
	if !gitless {
		ws, err := r.wm.GetWorkspace(task.WorkspaceID)
		gitless = err != nil || ws.Vcs == store.VcsNone
	}
	ctx = context.WithValue(ctx, noVCSKey{}, gitless)

	// #1297: a task bound to an SSH target runs its agent on the remote host.
	// The first scope is the Claude provider only; approvals stay on this daemon
	// because the CLI's permission requests ride the ssh pipe back to it.
	sshT, onSSH, err := r.wm.TaskSSHTarget(task.ID)
	if err != nil {
		return fmt.Errorf("taskrunner: %w", err)
	}
	if onSSH {
		if r.runnerOf(provider) != providers.RunnerClaude {
			return fmt.Errorf("taskrunner: SSH targets support only the claude-native provider, not %q", provider)
		}
		ctx = sshtarget.WithTarget(ctx, sshT)
	}

	// Computed before any provider branch so every harness launch reads
	// the same per-task entries from ctx (scratch TMPDIR, shared caches).
	entries, err := r.scratchLaunchEnv(taskID)
	if err != nil {
		return fmt.Errorf("taskrunner: %w", err)
	}
	// Every harness launch of an agent run carries the marker, so a smind
	// command typed in the agent's shell knows it is not the human's.
	entries = append(entries, AgentRunEnv+"=1")
	ctx = withScratchEnv(ctx, entries)

	if model != "" {
		if catalog, ok := r.ProviderCatalogFor(provider); ok {
			if err := ValidateModel(catalog, model); err != nil {
				return fmt.Errorf("taskrunner: %w", err)
			}
		}
	}

	// A level inherited from a profile pin, a queue row or a failover is
	// re-checked against the provider and model this run really uses: one
	// that does not fit is dropped with a note instead of failing the run.
	if catalog, ok := r.ProviderCatalogFor(provider); ok {
		level, note, err := ResolveLevel(catalog, r.runnerOf(provider), model, thinkingLevel, false)
		if err != nil {
			return fmt.Errorf("taskrunner: %w", err)
		}
		if note != "" {
			r.sendSessionNote(ctx, events, note)
		}
		thinkingLevel = level
	}

	// #1141: with runs.memoryMax/swapMax set on a host that can enforce
	// them, this turn's agent process tree gets its own capped scope.
	scope := r.memScopes.Begin(fmt.Sprintf("task-%d", taskID))
	ctx = withMemScope(ctx, scope)
	return endMemScope(scope, func() error {
		switch r.runnerOf(provider) {
		case providers.RunnerACP:
			return r.runACP(ctx, chatID, task.WorkspaceID, provider, worktreePath, prompt, decider, perm, thinkingLevel, model, events)
		case providers.RunnerClaude:
			return r.runClaudeNative(ctx, provider, chatID, task.WorkspaceID, worktreePath, workspace.TaskEnv(task), prompt, decider, perm, thinkingLevel, model, events)
		case providers.RunnerGrok:
			return r.runGrokNative(ctx, provider, chatID, task.WorkspaceID, worktreePath, workspace.TaskEnv(task), prompt, perm, thinkingLevel, model, events)
		case providers.RunnerCodex:
			return r.runCodexNative(ctx, provider, chatID, task.WorkspaceID, worktreePath, prompt, decider, perm, thinkingLevel, model, events)
		default:
			return fmt.Errorf("taskrunner: unknown provider %q", provider)
		}
	}())
}

// runACP drives one turn for any ACP-speaking provider (ProviderGLM,
// ProviderKimi, ...): they differ only in which command r.acpCommands maps
// them to -- everything else about the ACP session/prompt/streaming flow is
// identical, since it's the same wire protocol regardless of which agent is
// on the other end of it.
func (r *Runner) runACP(ctx context.Context, chatID int64, workspaceID int64, provider Provider, worktreePath, prompt string, decider PermissionDecider, perm PermissionSettings, thinkingLevel ThinkingLevel, model string, events chan<- Event) error {
	command, ok := r.acpCommandFor(provider)
	if !ok {
		return fmt.Errorf("taskrunner: no ACP command configured for provider %q", provider)
	}
	// ADR-0027 R5 (#1068): the profile's per-run turn cap reaches GLM as
	// the per-run --max-turns command flag. A daemon-wide flag already in
	// the configured command is replaced in place (the profile value
	// overrides the daemon-wide number for this one run); a profile that
	// sets none leaves the command alone. Other ACP providers keep their
	// own command untouched.
	if c := RunContractFrom(ctx); c.MaxTurns > 0 && provider == ProviderGLM {
		command = withGLMMaxTurns(command, c.MaxTurns)
	}

	spec, haveSpec := r.providerRegistry().Get(string(provider))
	wireMode, syntheticAutoApprove := resolveACPAutoAcceptMode(spec, haveSpec, perm.Mode)

	var opts []acp.Option
	switch {
	case decider != nil:
		opts = append(opts, acp.WithPermissionPolicy(acpDeciderAdapter{decider: decider, cwd: worktreePath, gitless: permissionGitless(ctx)}))
	case perm.AutoAccept || syntheticAutoApprove:
		opts = append(opts, acp.WithPermissionPolicy(acp.AutoApprovePolicy{}))
	case r.acpPermissionPolicy != nil:
		opts = append(opts, acp.WithPermissionPolicy(r.acpPermissionPolicy))
	}
	// ACP elicitation (ADR-0055 D4): advertised only for a run the registry
	// enabled (its profile sets `questions: ask`), through the same human-only
	// question decider as every other question. No decider, no capability.
	if qd, ok := decider.(QuestionDecider); ok && ElicitationEnabled(ctx) {
		opts = append(opts, acp.WithElicitation(acpElicitationAdapter{decider: qd}))
	}
	if haveSpec && spec.NoMCPServers {
		opts = append(opts, acp.WithoutMcpServers())
	}
	if haveSpec && spec.ACPOptions.LoadReplayQuietPeriod > 0 {
		opts = append(opts, acp.WithLoadReplayQuietPeriod(spec.ACPOptions.LoadReplayQuietPeriod))
	}

	if haveSpec && spec.Plugin != "" {
		// A plugin's agent: scrubbed env, confined command, cwd = the task
		// worktree. No scratch, hook or daemon env reaches it.
		pcmd, popts, err := r.pluginLaunch(spec, worktreePath)
		if err != nil {
			return fmt.Errorf("taskrunner: %w", err)
		}
		// The plugin's env is built, not inherited: systemd-run gets the
		// user bus variables, the agent itself does not.
		pcmd, busEnv := memScopeFrom(ctx).WrapCleanEnv(pcmd)
		if len(busEnv) > 0 {
			popts = append(popts, acp.WithEnv(busEnv...))
		}
		command, opts = pcmd, append(opts, popts...)
	} else {
		command = memScopeFrom(ctx).Wrap(command)
		env, err := r.launchEnvEntries(provider)
		if err != nil {
			return fmt.Errorf("taskrunner: %w", err)
		}
		if add, note := hookEnvEntries(ctx, env); len(add) > 0 || note != "" {
			env = append(env, add...)
			if note != "" {
				r.sendSessionNote(ctx, events, note)
			}
		}
		// The scratch entries come first so any provider/task entry wins
		// (WithEnv appends after the inherited environment; last entry wins).
		env = append(append([]string(nil), scratchEnvFrom(ctx)...), env...)
		if len(env) > 0 {
			opts = append(opts, acp.WithEnv(env...))
		}
	}

	client, err := r.newACPClient(command, opts...)
	if err != nil {
		return fmt.Errorf("taskrunner: spawn %s agent: %w", provider, scrubError(err, r.providerSecretValues(provider)))
	}
	defer client.Close()

	if err := client.Initialize(ctx); err != nil {
		return fmt.Errorf("taskrunner: initialize %s agent: %w", provider, scrubError(err, r.providerSecretValues(provider)))
	}

	// A plugin provider never gets smind's own rows, the browser's included: do
	// not even build (and open a socket for) a row that is about to be dropped.
	rows, err := r.mcpRowsForDelivery(ctx, workspaceID, browserRowDelivered(spec, haveSpec), client.PID())
	if err != nil {
		return fmt.Errorf("taskrunner: %s mcp servers: %w", provider, err)
	}
	if haveSpec && spec.Plugin != "" {
		// Even when the manifest asked for MCP servers (and consent said so), a
		// plugin's agent never gets smind's own orchestration server: its env
		// carries the run identity and the verdict/steward token.
		rows = withoutSmindMcp(rows)
	}
	mcpWire, inactive, unresolved, states, err := acpMcpServers(rows, client, r.lookPathFunc())
	if err != nil {
		revokeBrowserAll(ctx)
		return fmt.Errorf("taskrunner: %s mcp servers: %w", provider, err)
	}
	// The agent may not take a stdio row (transport not advertised): then the
	// socket opened for it must not stay open.
	revokeBrowserIfSkipped(ctx, inactive, unresolved)
	if len(states) > 0 {
		select {
		case events <- Event{Type: EventTypeMcpServers, McpServers: states}:
		case <-ctx.Done():
		}
	}
	if len(unresolved) > 0 {
		// One unresolvable server must not block the whole run: skip it
		// and tell the user, as for a capability-dropped server.
		r.sendSessionNote(ctx, events, fmt.Sprintf(
			"MCP servers configured but not active for %s (skipped): %s",
			provider, strings.Join(unresolved, ", ")))
	}
	if len(inactive) > 0 {
		r.sendSessionNote(ctx, events, fmt.Sprintf(
			"MCP servers configured but not active for %s (agent does not support their transport): %s",
			provider, strings.Join(inactive, ", ")))
	}

	secrets := append(mcpSecrets(rows), r.providerSecretValues(provider)...)
	sessionID, configOptions, resumed, err := r.newOrResumeACPSession(ctx, chatID, provider, client, worktreePath, mcpWire, secrets, events)
	if err != nil {
		return fmt.Errorf("taskrunner: %s new session: %w", provider, scrubError(err, secrets))
	}
	// Stored as soon as the session exists, not only after a successful
	// prompt: a cancelled turn (ctx cancellation aborting Prompt) must not
	// lose the handle, or the next prompt would silently start fresh.
	r.keepSessionHandle(chatID, provider, sessionID)
	r.recordSessionModes(provider, client, sessionID, configOptions)
	updated, err := applyACPMode(ctx, client, sessionID, configOptions, wireMode)
	if err != nil {
		return fmt.Errorf("taskrunner: %s set permission mode %q: %w", provider, perm.Mode, scrubError(err, secrets))
	}
	updated, err = applyACPModel(ctx, client, sessionID, updated, r.acpModelFor(provider, model))
	if err != nil {
		return fmt.Errorf("taskrunner: %s set model %q: %w", provider, model, scrubError(err, secrets))
	}
	if haveSpec && spec.ACPOptions.PerModelThinkingOptions {
		var thinkingNote string
		updated, thinkingNote, err = applyACPThinkingLevel(ctx, client, sessionID, updated, thinkingLevel)
		if err != nil {
			return fmt.Errorf("taskrunner: %s set thinking level %q: %w", provider, thinkingLevel, scrubError(err, secrets))
		}
		if thinkingNote != "" {
			r.sendSessionNote(ctx, events, thinkingNote)
		}
	}
	// Published only once the start mode is applied: until then a
	// SetPermissionMode can't reach the session (it fails as "no live
	// session"), so a quick mid-run switch can never land first and then
	// be overwritten by the start-up switch.
	r.trackACPSession(chatID, sessionID, client, updated)
	if syntheticAutoApprove {
		r.setACPSessionSyntheticMode(chatID, sessionID, spec.ACPOptions.AutoAcceptMode.Mode.ID)
	}
	defer r.endACPTurn(chatID)
	if syntheticAutoApprove {
		select {
		case events <- Event{Type: EventTypePermissionModeChanged, Text: spec.ACPOptions.AutoAcceptMode.Mode.ID, Initial: true}:
		case <-ctx.Done():
		}
	} else if mode, ok := currentACPMode(client, sessionID, updated); ok {
		select {
		case events <- Event{Type: EventTypePermissionModeChanged, Text: mode, Initial: true}:
		case <-ctx.Done():
		}
	}

	if haveSpec && spec.ACPOptions.WaitForInitialCommands {
		if err := client.WaitForInitialCommands(ctx, sessionID, spec.ACPOptions.InitialCommandsTimeout); err != nil {
			return fmt.Errorf("taskrunner: %s wait initial commands: %w", provider, scrubError(err, secrets))
		}
	}

	updates := make(chan acp.SessionUpdate)
	forwardDone := make(chan struct{})
	var (
		lastUsageUpdate acp.UsageUpdate
		gotUsageUpdate  bool
	)
	// A provider rate limit the agent keeps retrying by itself (an ACP
	// session_info_update retry meta with retryAfterMs) is not worth waiting
	// for past failure.StopRetryAfter: the turn is cancelled and the run ends
	// as a classified plan limit with that reset (#1208).
	promptCtx, cancelPrompt := context.WithCancelCause(ctx)
	defer cancelPrompt(nil)
	crash.GoFatal("taskrunner.forwardACPUpdates", func() {
		defer close(forwardDone)
		for u := range updates {
			if m, ok := acpRetryStop(u); ok {
				select {
				case events <- Event{Type: EventTypeRateLimit, RateLimit: &RateLimitSignal{Status: "rejected", ResetsAt: time.Now().Add(m.RetryAfter)}}:
				case <-ctx.Done():
				}
				cancelPrompt(&RateLimitRetryError{RetryAfter: m.RetryAfter})
			}
			if uu, ok := acp.ParseUsageUpdate(u); ok {
				lastUsageUpdate, gotUsageUpdate = uu, true
			}
			if u.Type == acp.SessionUpdateCurrentModeUpdate {
				// Read the mode from this update frame directly so back-to-back
				// updates don't race against acp.Client.SessionModes.
				if mode, ok := reportedModeFromUpdate(u, client, sessionID); ok {
					synth := r.acpSessionSyntheticMode(chatID, sessionID)
					reported, keepSynth := mapReportedACPMode(spec, haveSpec, synth, mode)
					if synth != "" && !keepSynth {
						r.setACPSessionSyntheticMode(chatID, sessionID, "")
					}
					select {
					case events <- Event{Type: EventTypePermissionModeChanged, Text: reported}:
					case <-ctx.Done():
					}
				}
			}
			e, ok := acpEvent(u)
			if !ok {
				continue
			}
			select {
			case events <- e:
			case <-ctx.Done():
			}
		}
	})

	// ADR-0026 section 5: the learned-skill index rides on the FIRST prompt
	// of an agent session only: a resumed session already has it in
	// context, while a first, reset or failed-to-resume session is new.
	var promptOpts []acp.PromptOption
	if d, _ := DeliveryFrom(ctx); d.Preface != "" && !resumed {
		promptOpts = append(promptOpts, acp.WithPromptPrefix(d.Preface))
	}
	prompt, images := r.attachmentsFor(ctx, provider, prompt, client.SupportsImagePrompt(), events)
	if len(images) > 0 {
		blocks := make([]acp.ImageBlock, len(images))
		for i, img := range images {
			blocks[i] = acp.ImageBlock{Data: base64.StdEncoding.EncodeToString(img.data), MimeType: img.MimeType}
		}
		promptOpts = append(promptOpts, acp.WithPromptImages(blocks))
	}
	if c := RunContractFrom(ctx); c.Instructions != "" && !resumed {
		// ADR-0041: role text rides on the first prompt of a NEW session
		// only; a resumed session's earlier turn already carried it, so a
		// changed profile reaches new sessions only. Added here, after the
		// run's prompt was recorded: runs.prompt and events stay user text.
		prompt = roleInstructionsPreface(c.Instructions) + prompt
	}
	if haveSpec && spec.ACPOptions.DeferTurnOnRunningTools != nil {
		dt := spec.ACPOptions.DeferTurnOnRunningTools
		promptOpts = append(promptOpts, acp.WithDeferTurnOnRunningTools(acp.DeferTurnConfig{
			SettleDelay:   dt.SettleDelay,
			QuietLimit:    dt.QuietLimit,
			KeepsTurnOpen: acpDeferTurnPredicate(dt),
		}))
	}
	stopReason, err := client.Prompt(promptCtx, sessionID, prompt, updates, promptOpts...)
	<-forwardDone
	if err != nil {
		var rl *RateLimitRetryError
		if errors.As(context.Cause(promptCtx), &rl) && ctx.Err() == nil {
			err = rl
		}
		return fmt.Errorf("taskrunner: %s prompt: %w", provider, scrubError(err, secrets))
	}
	r.keepSessionHandle(chatID, provider, sessionID)

	promptUsage, hasPromptUsage := client.PromptUsage(sessionID)
	handle, _ := r.sessionStore.Get(chatID)
	usage, snap := diffACPUsage(usageSnapshotFromHandle(handle), sessionID, client.InstanceID(),
		newCumulativeUsage(promptUsage, hasPromptUsage, lastUsageUpdate, gotUsageUpdate))
	if snap != nil {
		// Marshaling a struct of numbers and strings can't fail.
		handle.Metadata, _ = json.Marshal(snap)
		r.sessionStore.Set(chatID, handle)
	}
	r.sendUsage(ctx, events, usage)

	select {
	case events <- Event{Type: EventTypeDone, StopReason: stopReason}:
	case <-ctx.Done():
	}
	return nil
}

// acpDeferTurnPredicate translates providers.ACPDeferTurnOptions into the
// acp.DeferTurnConfig predicate deciding whether a running tool call keeps a
// deferred turn open.
func acpDeferTurnPredicate(dt *providers.ACPDeferTurnOptions) func(acp.ToolCallSnapshot) bool {
	if dt == nil || (!dt.IgnoreDaemonTools && !dt.IgnoreRecurringSchedule) {
		return nil
	}
	if dt.IgnoreDaemonTools && dt.IgnoreRecurringSchedule {
		return acp.AntigravityKeepsTurnOpen
	}
	ignoreDaemon := dt.IgnoreDaemonTools
	ignoreSchedule := dt.IgnoreRecurringSchedule
	return func(tc acp.ToolCallSnapshot) bool {
		if len(tc.RawInput) == 0 {
			return true
		}
		var obj map[string]any
		if err := json.Unmarshal(tc.RawInput, &obj); err != nil || obj == nil {
			return true
		}
		if ignoreDaemon {
			if isDaemon, ok := obj["IsDaemon"].(bool); ok && isDaemon {
				return false
			}
		}
		if ignoreSchedule && (strings.EqualFold(tc.Title, "schedule") || strings.EqualFold(tc.Kind, "schedule")) {
			if cron, ok := obj["CronExpression"].(string); ok && strings.TrimSpace(cron) != "" {
				return false
			}
		}
		return true
	}
}

// codexTurnUsage is the turn's own usage: codex reports the thread's
// cumulative tokenUsage.total, so it is differenced against the snapshot
// the thread's previous turn left in the session handle's Metadata (ADR-0020
// §2), and the new snapshot is stored back. Source not_reported with every
// field nil if codex reported nothing.
func (r *Runner) codexTurnUsage(chatID int64, client codexBackend, threadID string) Usage {
	total, ok := client.ThreadTokenUsage(threadID)
	handle, _ := r.sessionStore.Get(chatID)
	usage, snap := diffCodexUsage(usageSnapshotFromHandle(handle), threadID, total, ok)
	if snap != nil {
		// Marshaling a struct of numbers and strings can't fail.
		handle.Metadata, _ = json.Marshal(snap)
		r.sessionStore.Set(chatID, handle)
	}
	return usage
}

// keepSessionHandle stores the handle for provider's sessionID like
// sessionStore.Set, but keeps the handle's Metadata (the usage snapshot)
// when the stored handle is for the same provider and session; a handle for
// any other session starts without one.
func (r *Runner) keepSessionHandle(chatID int64, provider Provider, sessionID string) {
	h := SessionHandle{Provider: provider, SessionID: sessionID}
	if old, ok := r.sessionStore.Get(chatID); ok && old.Provider == provider && old.SessionID == sessionID {
		h.NativeHandle, h.Metadata = old.NativeHandle, old.Metadata
	}
	r.sessionStore.Set(chatID, h)
}

// sendUsage forwards a turn's normalized usage as one EventTypeUsage; every
// runner calls it immediately before sending EventTypeDone.
func (r *Runner) sendUsage(ctx context.Context, events chan<- Event, u Usage) {
	select {
	case events <- Event{Type: EventTypeUsage, Usage: &u}:
	case <-ctx.Done():
	}
}

// newOrResumeACPSession starts the ACP session this turn drives: if chatID
// has a stored SessionHandle for provider, it tries to resume that
// session's conversation -- session/load if client advertises the
// loadSession capability, else session/resume if it advertises
// sessionCapabilities.resume -- before falling back to a fresh session/new.
// A fresh session is also what's used when there's no stored handle at
// all, and whenever a resume attempt itself fails (a stale/unknown session
// id) or isn't offered by the agent at all: in every one of those
// fallback cases, a human-readable EventTypeSessionNote is sent on events
// first, so a stale/unsupported resume degrades to "new session, and the
// UI says so" rather than either failing the prompt or silently losing
// context. See ADR-0016 section 2 / (removed 2026-12-09, see git history)'s
// P2.3/P2.5, modeled on
// refs/paseo/packages/server/src/server/agent/providers/acp-agent.ts:1757-1800.
//
// The stored handle is keyed by chatID, not taskID: a chat's resumable
// session is its own, distinct from any sibling chat of the same task (see
// SessionStore's doc comment).
//
// secrets (see mcpSecrets) are scrubbed from agent error text placed in a
// session note: an agent may echo configured MCP env/header values back.
//
// resumed is true only when the stored session's conversation was resumed.
func (r *Runner) newOrResumeACPSession(ctx context.Context, chatID int64, provider Provider, client acpBackend, worktreePath string, mcpServers []any, secrets []string, events chan<- Event) (sessionID string, configOptions []acp.ConfigOption, resumed bool, err error) {
	newSession := func() (string, []acp.ConfigOption, bool, error) {
		id, opts, err := client.NewSession(ctx, worktreePath, mcpServers)
		return id, opts, false, err
	}
	handle, ok := r.sessionStore.Get(chatID)
	if !ok || handle.Provider != provider || handle.SessionID == "" {
		return newSession()
	}

	var method string
	switch {
	case client.SupportsLoadSession():
		method = "session/load"
		configOptions, err = client.LoadSession(ctx, handle.SessionID, worktreePath, mcpServers)
	case client.SupportsResumeSession():
		method = "session/resume"
		configOptions, err = client.ResumeSession(ctx, handle.SessionID, worktreePath, mcpServers)
	default:
		r.sendSessionNote(ctx, events, fmt.Sprintf(
			"%s does not support resuming a session (no loadSession or sessionCapabilities.resume); starting a new session -- prior context from session %s is not available this turn",
			provider, handle.SessionID))
		return newSession()
	}
	if err == nil {
		return handle.SessionID, configOptions, true, nil
	}

	r.sendSessionNote(ctx, events, fmt.Sprintf(
		"could not resume %s session %s via %s (%v); starting a new session instead",
		provider, handle.SessionID, method, scrubError(err, secrets)))
	return newSession()
}

// sendSessionNote logs note and, unless ctx is already done, forwards it as
// an EventTypeSessionNote on events -- the shared "degrade, don't fail"
// mechanism every runner's resume-fallback path uses (see
// EventTypeSessionNote's doc comment).
func (r *Runner) sendSessionNote(ctx context.Context, events chan<- Event, note string) {
	log.Printf("taskrunner: %s", note)
	select {
	case events <- Event{Type: EventTypeSessionNote, Text: note}:
	case <-ctx.Done():
	}
}

// RateLimitRetryError ends an ACP turn whose agent reported, in-band, that a
// provider rate limit resets in RetryAfter and it would only keep retrying.
type RateLimitRetryError struct{ RetryAfter time.Duration }

func (e *RateLimitRetryError) Error() string {
	return fmt.Sprintf("provider rate limit: the agent reported a retry in %s; usage limit reached, stopping instead of retrying", e.RetryAfter.Round(time.Second))
}

// acpRetryStop reports whether u is a session_info_update whose retry meta
// names a provider rate limit past the stop threshold.
func acpRetryStop(u acp.SessionUpdate) (failure.RetryMeta, bool) {
	if u.Type != "session_info_update" {
		return failure.RetryMeta{}, false
	}
	m, ok := failure.ParseRetryMeta(u.Raw)
	if !ok || m.RetryAfter < failure.StopRetryAfter {
		return failure.RetryMeta{}, false
	}
	return m, true
}

// acpEvent translates one ACP SessionUpdate into its taskrunner.Event.
// Every update is forwarded: a recognized text-chunk or tool-call kind
// becomes its typed event; a recognized text-chunk kind whose content
// isn't a text block (e.g. an image/audio/resource chunk -- see
// acp.SessionUpdate's doc comment) is still dropped, since that's a
// narrower, out-of-scope gap this package's scope doesn't cover; anything
// else -- an update kind acpEvent doesn't recognize at all, such as ACP's
// "plan" updates or a kind a future ACP revision adds -- becomes
// EventTypeRaw rather than being silently dropped. See
// (removed 2026-12-09, see git history)
func acpEvent(u acp.SessionUpdate) (Event, bool) {
	if text, ok := u.Text(); ok {
		switch u.Type {
		case acp.SessionUpdateUserMessageChunk:
			return Event{Type: EventTypeUserMessage, Text: text, Raw: u}, true
		case acp.SessionUpdateAgentThoughtChunk:
			return Event{Type: EventTypeThinking, Text: text, Raw: u}, true
		default: // acp.SessionUpdateAgentMessageChunk
			return Event{Type: EventTypeText, Text: text, Raw: u}, true
		}
	}
	if u.IsToolCall() {
		status := acpToolStatus(u.Status)
		if status == "" && u.Type == acp.SessionUpdateToolCall {
			// An initial tool_call announces a call that by definition
			// hasn't finished, and ACP's ToolCall.status is optional with
			// a "pending" default -- so an absent (or unrecognized, e.g.
			// a status added by a later ACP revision) status here means
			// "running", not "no status at all". Only tool_call_update's
			// absent status genuinely means "unchanged".
			status = ToolStatusRunning
		}
		return Event{
			Type:       EventTypeToolCall,
			Raw:        u,
			ToolCallID: u.ToolCallID,
			ToolName:   u.Kind,
			ToolTitle:  u.Title,
			ToolStatus: status,
			ToolInput:  u.RawInput,
			ToolResult: u.Content,
		}, true
	}
	switch u.Type {
	case acp.SessionUpdateUserMessageChunk, acp.SessionUpdateAgentMessageChunk, acp.SessionUpdateAgentThoughtChunk:
		// A recognized text-chunk kind, but Text() couldn't extract a text
		// block -- a non-text content block, not an unrecognized kind. Out
		// of scope for this ADR (see the doc comment above); still dropped.
		return Event{}, false
	default:
		return Event{Type: EventTypeRaw, Raw: u, RawKind: u.Type, RawPayload: u.Raw}, true
	}
}

// acpToolStatus maps ACP's four-value ToolCallStatus to taskrunner's
// unified three-value ToolStatus -- see ToolStatusRunning's doc comment
// for why "pending" and "in_progress" collapse together. An update that
// doesn't repeat status (a partial tool_call_update) maps "" to "", which
// EventTypeToolCall's own doc comment documents as "no change reported".
func acpToolStatus(status string) string {
	switch status {
	case "completed":
		return ToolStatusSuccess
	case "failed":
		return ToolStatusFailure
	case "pending", "in_progress":
		return ToolStatusRunning
	default:
		return ""
	}
}

// claudeDialogTimeoutEnv is the env var the real `claude` CLI reads for its
// own internal auto-deny deadline on an unanswered permission dialog
// (can_use_tool control request). When the CLI's deadline fires it sends
// control_cancel_request, cancelling the per-request ctx inside
// runPermissionDecider.Decide out from under smind -- see
// (removed 2026-12-09, see git history)
const claudeDialogTimeoutEnv = "CLAUDE_CODE_USER_DIALOG_TIMEOUT_MS"

// claudePermissionPromptTool is the value of the CLI's --permission-prompt-tool
// that makes it send each permission prompt to the host (us) as a can_use_tool
// control request over stdio. Without it, a current `claude` (verified with
// 2.1.303) never asks anyone: in a mode that would prompt (default,
// acceptEdits) the command is denied on the spot with "This command requires
// approval", no request reaches the PermissionPolicy, and nothing is ever
// pending for `smind task approve` or the UI. Older CLIs forwarded the
// requests without it. The TypeScript SDK (and so Paseo) passes the same
// flag whenever it has a canUseTool callback.
const claudePermissionPromptTool = "stdio"

// claudeDialogTimeoutMS is the value wired into the CLI when a human
// decider is attached: 60 minutes, comfortably above internal/runs'
// 5-minute defaultPermissionTimeout (registry.go) so smind's own timeout
// is always the one that fires first and gets its distinguishable
// PermissionResolvedByTimeout event. Defined locally, not imported from
// internal/runs, because runs imports taskrunner (import cycle).
const claudeDialogTimeoutMS = "3600000"

// claudeClientApp returns the CLAUDE_AGENT_SDK_CLIENT_APP label stamped onto
// every normal Claude SDK run client ("smind/<daemon version>").
func claudeClientApp() string {
	return "smind/" + version.Version
}

func (r *Runner) runClaudeNative(ctx context.Context, provider Provider, chatID, workspaceID int64, worktreePath string, taskEnv []string, prompt string, decider PermissionDecider, perm PermissionSettings, thinkingLevel ThinkingLevel, model string, events chan<- Event) error {
	if model == "" {
		// Runs resolve the model before launching (ResolveModel); an empty one
		// here would let the CLI pick its own default.
		return r.noModel(provider)
	}
	opts := []claudecode.Option{
		claudecode.WithClientApp(claudeClientApp()),
	}
	// Everything that must reach the CLI's environment is collected here and
	// handed over in ONE claudecode.WithEnv at the end: the SDK's WithEnv
	// replaces the list on every call, so separate calls silently drop each
	// other's variables (the task's SMIND_PORT used to be lost whenever a
	// decider added the dialog-timeout variable).
	//
	// ADR-0024: the task's SMIND_PORT (when a port range is configured).
	// The scratch entries come first so the task's and provider's own env
	// wins (one WithEnv at the end; last entry wins).
	sshT, onSSH := sshtarget.FromContext(ctx)
	env := append(append([]string(nil), scratchEnvFrom(ctx)...), taskEnv...)
	// claudeTarget is the CLI the run starts, for the memory scope's
	// launcher (#1141); "" leaves it to the SDK's own discovery.
	claudeTarget := ""
	spec, haveSpec := r.providerRegistry().Get(string(provider))
	if !onSSH {
		cliPath, launchEnv, err := r.claudeLaunchSpec()
		if err != nil {
			return fmt.Errorf("taskrunner: claude code cli: %w", err)
		}
		if cliPath != "" {
			opts = append(opts, claudecode.WithCLIPath(cliPath))
			env = append(env, launchEnv...)
			claudeTarget = cliPath
		}
		if spec.IsInstance() && len(spec.Command) > 0 {
			// An instance's command override: a different claude executable
			// (a wrapper, a pinned install). It wins over the daemon's own.
			path, err := r.lookPathFunc()(spec.Command[0])
			if err != nil {
				return fmt.Errorf("taskrunner: claude code cli for %s: %w", provider, err)
			}
			opts = append(opts, claudecode.WithCLIPath(path))
			claudeTarget = path
		}
	}
	tools := append(append([]string(nil), spec.DisallowedTools...), RunContractFrom(ctx).DisallowedTools...)
	if len(tools) > 0 {
		opts = append(opts, claudecode.WithDisallowedTools(tools...))
	}

	// The Claude CLI's process does not exist yet when its rows are built, so its
	// browser socket is opened unbound and bound to the CLI's pid below; an SDK
	// that cannot report the pid builds no browser row (never a weaker check).
	var bindBrowser func(rootPID int) error
	var rows []store.McpServer
	var err error
	switch {
	case onSSH:
		// The daemon's MCP servers (and the browser) are local processes and
		// files; the remote CLI cannot reach them, so an SSH run gets none.
		r.sendSessionNote(ctx, events, "MCP servers are not delivered to runs on an SSH target")
	case r.claudeReportsPID && browserRowDelivered(spec, haveSpec):
		rows, bindBrowser, err = r.mcpRowsPending(ctx, workspaceID)
	default:
		rows, err = r.mcpRowsFor(ctx, workspaceID)
	}
	if err != nil {
		return fmt.Errorf("taskrunner: claude mcp servers: %w", err)
	}
	// The CLI asks its own permission before every MCP tool; for the daemon's browser server the
	// daemon's card is the control, so a run that really got the row (and only that) is pre-approved
	// for it: one card per call instead of two (ADR-0061 amendment 11).
	if allow := claudeBrowserPreallow(rows, bindBrowser != nil); len(allow) > 0 {
		opts = append(opts, claudecode.WithAllowedTools(allow...))
		// The wildcard is only as narrow as the set of servers the CLI loads: a project .mcp.json
		// (agent-writable) or user-scope server must not be able to ride it. Strict mode loads only the
		// daemon's --mcp-config, so nothing else can answer to the reserved name (evidence in
		// browser-claude-preallow.md). Cost: this run does not see servers from the CLI's own files.
		onlyDaemonMcp := claudecode.WithStrictMCPConfig()
		opts = append(opts, onlyDaemonMcp)
	}
	if contract := RunContractFrom(ctx); useStrictMcp(contract) {
		// A managed run sees only the daemon's registered servers (+ smind
		// for orchestration seats): strict mode hides user-level servers
		// (e.g. a personal `smind` in ~/.claude.json), so a Peer cannot
		// inherit orchestration tools. Applies even with no rows.
		opts = append(opts, claudecode.WithStrictMCPConfig())
	}
	if len(rows) > 0 {
		select {
		case events <- Event{Type: EventTypeMcpServers, McpServers: claudeMcpStates(rows, nil)}:
		case <-ctx.Done():
		}
		mcpConfig, err := claudeMcpConfig(rows)
		if err != nil {
			revokeBrowserAll(ctx)
			return fmt.Errorf("taskrunner: claude mcp servers: %w", err)
		}
		if mcpConfig != "" {
			// The JSON can carry secrets (env values, auth headers), so
			// hand the CLI a path to a private file instead of the inline
			// string, which would be visible in the process argv (ps).
			path, cleanup, err := writeClaudeMcpConfigFile(mcpConfig)
			if err != nil {
				revokeBrowserAll(ctx)
				return fmt.Errorf("taskrunner: claude mcp servers: %w", err)
			}
			defer cleanup()
			opts = append(opts, claudecode.WithMCPConfig(path))
		}
	}

	if spec.Thinking == "hidden" {
		// The endpoint cannot turn thinking off, so no thinking Option at
		// all: preserve the SDK's default argv exactly. An effort is the
		// same kind of reasoning control, so it is cleared here too.
		thinkingLevel = ThinkingLevelUnspecified
	}
	catalog, _ := r.ProviderCatalogFor(provider)
	switch thinkingLevel {
	case ThinkingLevelOff:
		// off keeps meaning thinking off and sends no --effort (#1061 AC8),
		// so "xhigh with thinking off" cannot be expressed.
		opts = append(opts, claudecode.WithDisabledThinking())
	case ThinkingLevelStandard:
		opts = append(opts, claudecode.WithAdaptiveThinking())
	case ThinkingLevelExtended:
		opts = append(opts, claudecode.WithThinkingBudget(extendedThinkingBudgetTokens))
	case ThinkingLevelUnspecified:
		// No thinking Option at all -- preserves today's SDK default
		// exactly, for an older client or any request that never set the
		// field.
	default:
		if opt := claudeEffortOption(catalog, model, thinkingLevel); opt != nil {
			// An effort id leaves thinking at the SDK default (AC8).
			opts = append(opts, opt)
		} else if IsClaudeEffort(thinkingLevel) {
			// The model does not list it (a gateway subset, or a model the
			// catalog cannot resolve). Send no effort rather than a flag
			// the CLI would reject (AC10).
		} else {
			return fmt.Errorf("taskrunner: reasoning level %q is not a claude-native level", thinkingLevel)
		}
	}
	if model != "" && model != ClaudeModelDefault {
		opts = append(opts, claudecode.WithModel(model))
	}
	// Deltas of the assistant's text and thinking, so the answer streams live
	// instead of appearing whole at the end of the message (claude_stream.go).
	opts = append(opts, claudecode.WithIncludePartialMessages())
	// The hook heartbeat (hook_progress) lets a stuck hook be told apart from a slow one.
	opts = append(opts, claudecode.WithIncludeHookEvents())
	if c := RunContractFrom(ctx); c.Instructions != "" {
		// ADR-0041: the seat's role text, on every spawn (resumed too).
		opts = append(opts, claudecode.WithAppendSystemPrompt(c.Instructions))
	}
	// ADR-0027 R5 (#1068): the profile's per-run caps. The CLI enforces
	// both itself; 0 (the contract's "no cap") passes no flag at all, so an
	// unmanaged run's argv is unchanged.
	if c := RunContractFrom(ctx); c.MaxTurns > 0 {
		opts = append(opts, claudecode.WithMaxTurns(c.MaxTurns))
	}
	if c := RunContractFrom(ctx); c.MaxBudgetUSD > 0 {
		opts = append(opts, claudecode.WithMaxBudgetUSD(c.MaxBudgetUSD))
	}
	d, _ := DeliveryFrom(ctx)
	if dirs := append(append([]string(nil), d.AddDirs...), attachmentAddDirs(ctx, prompt)...); len(dirs) > 0 {
		// ADR-0026 section 5: the read-only learned-skill projection, plus
		// the prompt's attachment set (ADR-0038); no option at all without
		// either keeps the argv unchanged.
		opts = append(opts, claudecode.WithAddDirs(dirs...))
	}
	mode := perm.Mode
	if mode == "" {
		mode = ClaudeModeAcceptEdits
	}
	// The run's permission mode goes straight to the CLI (ADR-0019), and
	// --allow-dangerously-skip-permissions is always passed -- as Paseo
	// does -- so a mid-run switch into bypassPermissions (SetPermissionMode)
	// is accepted by the CLI rather than refused for a session that
	// wasn't launched with that capability. It grants nothing by itself.
	opts = append(opts,
		claudecode.WithPermissionMode(mode),
		claudecode.WithExtraArgs(map[string]*string{
			claudeAllowBypassFlag:        nil,
			claudeReplayUserMessagesFlag: nil,
		}),
	)
	if settings := claudeSettings(mode, config.Dir(), providerSecretEnvNames(spec)); settings != "" {
		// G13: the CLI asks before git push / gh pr create / ... even in
		// auto, where it would otherwise run them without a prompt; deny
		// rules keep the built-in tools off smind's own secrets.
		opts = append(opts, claudecode.WithSettings(settings))
	}
	switch {
	case decider != nil:
		// Installed for every mode, bypassPermissions included: in bypass
		// the CLI never asks, but a mid-run switch to an asking mode must
		// still reach a human.
		opts = append(opts,
			claudecode.WithPermissionPolicy(claudeDeciderAdapter{decider: decider, cwd: worktreePath, gitless: permissionGitless(ctx)}),
			claudecode.WithPermissionPromptTool(claudePermissionPromptTool))
		// Hold the CLI's own permission-dialog deadline open well past
		// smind's 5-minute manual-approval window, so the CLI's internal
		// auto-deny fallback can't silently cancel a pending request
		// before a human answers (see claudeDialogTimeoutEnv). Only in the
		// decider branch: the Runner-level policy defaults answer
		// programmatically and never wait on a dialog. An explicit value
		// already in the environment is forwarded as-is instead -- a
		// deployment-wide escape hatch.
		if v := os.Getenv(claudeDialogTimeoutEnv); v != "" {
			env = append(env, claudeDialogTimeoutEnv+"="+v)
		} else {
			env = append(env, claudeDialogTimeoutEnv+"="+claudeDialogTimeoutMS)
		}
	case r.claudePermissionPolicy != nil:
		opts = append(opts,
			claudecode.WithPermissionPolicy(r.claudePermissionPolicy),
			claudecode.WithPermissionPromptTool(claudePermissionPromptTool))
	}
	// #1297: on an SSH target the CLI starts through smind's ssh launcher in a
	// stub local directory (cmd.Dir must exist here); the remote worktree is
	// the CLI's real directory. Local provider credentials, config dirs, hooks
	// and memory scopes stay local — the remote CLI uses its own remote login
	// (Discussion #1139).
	startDir := worktreePath
	if onSSH {
		launch := r.sshLaunch
		if launch == nil {
			launch = sshtarget.Launcher
		}
		sshPath, sshEnv, err := launch(sshT, worktreePath, env)
		if err != nil {
			return fmt.Errorf("taskrunner: ssh target: %w", err)
		}
		stub, err := os.MkdirTemp("", "smind-ssh-run-")
		if err != nil {
			return fmt.Errorf("taskrunner: ssh target: %w", err)
		}
		defer os.RemoveAll(stub)
		startDir = stub
		opts = append(opts, claudecode.WithCLIPath(sshPath))
		env = sshEnv
	} else {
		// The private CLAUDE_CONFIG_DIR of a compatible-endpoint instance goes
		// before the launch env so a pinned value there still wins.
		configDirEnv, err := r.claudeConfigDirEntries(spec, provider)
		if err != nil {
			return fmt.Errorf("taskrunner: %w", err)
		}
		env = append(env, configDirEnv...)
		// The configured launch env goes last so it wins over the daemon's own
		// environment and everything above.
		providerEnv, err := r.launchEnvEntries(provider)
		if err != nil {
			return fmt.Errorf("taskrunner: %w", err)
		}
		if add, note := hookEnvEntries(ctx, append(append([]string(nil), env...), providerEnv...)); len(add) > 0 || note != "" {
			env = append(env, add...)
			if note != "" {
				r.sendSessionNote(ctx, events, note)
			}
		}
		env = append(env, providerEnv...)
		// #1141: the turn's memory scope starts the CLI through smind's launcher
		// (the SDK takes a path, not argv); last, so it wins over every path above.
		scopedPath, scopedEnv, err := claudeScopedLaunch(memScopeFrom(ctx), claudeTarget, r.lookPathFunc())
		if err != nil {
			return fmt.Errorf("taskrunner: claude code cli: %w", err)
		}
		if scopedPath != "" {
			opts = append(opts, claudecode.WithCLIPath(scopedPath))
			env = append(env, scopedEnv...)
		}
	}
	if len(env) > 0 {
		opts = append(opts, claudecode.WithEnv(env...))
	}
	// The CLI's stderr tail and streamed usage are what a CLI exit leaves
	// behind (cli_exit.go); both are only read if the turn dies without a result.
	stderrTail := newStderrCapture()
	opts = append(opts, claudecode.WithLogWriter(stderrTail))
	probe := newClaudeStreamProbe()

	client, resumed, err := r.newClaudeClientWithResume(ctx, provider, chatID, startDir, opts, events)
	if err != nil {
		revokeBrowserAll(ctx) // the socket opened for the row of an agent that never started
		scrubbed := scrubError(err, r.providerSecretValues(provider))
		if isClaudeSandboxSettingsError(err) {
			r.sendSessionNote(ctx, events, fmt.Sprintf(
				"claude-native could not start: sandbox settings failed closed (%v); settings passed with WithSandbox must be a JSON object",
				scrubbed))
		}
		return fmt.Errorf("taskrunner: spawn claude code agent: %w", scrubbed)
	}
	if bindBrowser != nil {
		// Attach the run's browser socket to the CLI's process tree. No pid, or a
		// refused bind: close the socket so the row (already in the CLI's MCP
		// config) fails plainly instead of being reachable by anyone.
		pid := 0
		if p, ok := client.(interface{ PID() int }); ok {
			pid = p.PID()
		}
		if berr := bindBrowser(pid); berr != nil {
			revokeBrowserAll(ctx)
			r.sendSessionNote(ctx, events, "the browser could not be bound to this agent, so its browser tools will not work in this run")
		}
	}
	// After a CLI exit the process is gone, but Close (cmd.Wait) can still block
	// on a grandchild holding stderr open: do not hold the run's end for it.
	cliExited := false
	defer func() {
		if cliExited {
			// not under crash.Go: a Close that cannot reach user code
			go client.Close()
			return
		}
		client.Close()
	}()
	r.trackClaudeSession(chatID, ctx, client, events)
	r.setClaudeModel(chatID, model)
	defer r.untrackClaudeClient(chatID)

	// The cumulative usage the session had before this turn (see claudeTurnUsage).
	var baseline *ClaudeUsageTotals
	if h, ok := r.sessionStore.Get(chatID); ok && resumed && h.Provider == provider {
		baseline = h.UsageTotals
	}

	modeChecked := false   // written only by the forwarder goroutine below
	effortChecked := false // same: one read of system/init.effort per run
	sysNotes := newClaudeNotes(r.providerSecretValues(provider)...)
	hooks := newHookWatch(time.Now)
	hookCtx, stopHooks := context.WithCancel(ctx)
	hooksDone := make(chan struct{})
	// Stop and wait before returning: the caller closes events afterwards, and a
	// late stall note must never be sent on a closed channel.
	defer func() { stopHooks(); <-hooksDone }()
	crash.Go("taskrunner.hookWatch", func() {
		defer close(hooksDone)
		hooks.run(hookCtx, func(note string) { r.sendSessionNote(hookCtx, events, note) })
	})
	updates := make(chan claudecode.Message)
	forwardDone := make(chan struct{})
	crash.GoFatal("taskrunner.forwardClaudeMessages", func() {
		defer close(forwardDone)
		forwardClaudeMessages(ctx, updates, events, func(msg claudecode.Message) {
			probe.observe(msg)
			hooks.observe(msg)
			for _, note := range sysNotes.notes(msg) {
				r.sendSessionNote(ctx, events, note)
			}
			// The CLI reports its session id on an "init" system message
			// -- the earliest point a handle exists at all on this
			// backend. Storing it here (never overwriting with an empty
			// id) means a cancelled turn doesn't lose the handle and the
			// next prompt resumes this session instead of starting fresh.
			if sys, ok := msg.(claudecode.SystemMessage); ok && sys.Subtype == "init" {
				var w struct {
					SessionID string `json:"session_id"`
				}
				if json.Unmarshal(sys.Raw, &w) == nil && w.SessionID != "" {
					// Keep the usage baseline the handle already carries: replacing it here would make
					// a cancelled turn forget the totals the next turn subtracts.
					handle, _ := r.sessionStore.Get(chatID)
					handle.Provider, handle.SessionID = provider, w.SessionID
					handle.Fork = nil // the fork (if any) happened: this is the child's own session now
					r.sessionStore.Set(chatID, handle)
				}
				// E1.2: the CLI starts in Manual without a word when it
				// cannot honour the requested mode; its init frame says
				// what it really chose. One note per run, nothing stored.
				if !modeChecked {
					modeChecked = true
					if note := claudeModeMismatchNote(mode, sys.Raw); note != "" {
						r.sendSessionNote(ctx, events, note)
					}
				}
				// AC11 / D6: the applied effort is system/init.effort on the
				// raw frame. A downgrade (or a missing field) is a session
				// note; the header shows the applied level, or the requested
				// one marked "requested" when the CLI reports none.
				if !effortChecked {
					effortChecked = true
					if display, requestedOnly, note := claudeEffortReadback(thinkingLevel, sys.Raw); display != "" {
						if note != "" {
							r.sendSessionNote(ctx, events, note)
						}
						select {
						case events <- Event{Type: EventTypeEffort, Text: display, EffortUnconfirmed: requestedOnly}:
						case <-ctx.Done():
						}
					}
				}
				// The CLI tolerates a failing MCP server and runs on
				// without it; surface that, naming servers only.
				if failed := claudeFailedMcpServers(sys.Raw); len(failed) > 0 {
					r.sendSessionNote(ctx, events, fmt.Sprintf(
						"MCP servers failed to start for claude-native: %s", strings.Join(failed, ", ")))
					// Latest event wins: repeat the mcp_servers event with
					// the CLI-reported failures marked failed, the rest
					// still active.
					if len(rows) > 0 {
						select {
						case events <- Event{Type: EventTypeMcpServers, McpServers: claudeMcpStates(rows, failed)}:
						case <-ctx.Done():
						}
					}
				}
			}
		})
	})

	result, err := r.claudePrompt(ctx, client, prompt, updates, events)
	<-forwardDone
	if err != nil {
		if ctx.Err() == nil && isCLIExit(err) {
			cliExited = true
			return r.claudeCLIExited(ctx, client, err, probe, stderrTail, env, events)
		}
		return fmt.Errorf("taskrunner: claude code prompt: %w", scrubError(err, r.providerSecretValues(provider)))
	}
	totals := claudeTotalsOf(result)
	r.sessionStore.Set(chatID, SessionHandle{Provider: provider, SessionID: result.SessionID, UsageTotals: totals})
	if tl, ok := r.sessionStore.(TotalsLogger); ok {
		tl.LogClaudeTotals(chatID, totals)
	}
	r.sendUsage(ctx, events, claudeTurnUsage(result, baseline))

	select {
	case events <- Event{Type: EventTypeDone, StopReason: result.StopReason, Raw: result}:
	case <-ctx.Done():
	}
	return nil
}

// claudeCLIExited ends a turn whose CLI died without a result: it records the
// usage the stream reported before the exit (partial_stream, no cost) and
// returns the typed error carrying the exit code, redacted stderr tail and last
// event. The SDK's own error says only that the stream ended.
func (r *Runner) claudeCLIExited(ctx context.Context, client claudeBackend, cause error, probe *claudeStreamProbe, stderr *stderrCapture, env []string, events chan<- Event) error {
	exitCode := -1
	if c, ok := client.(interface{ Err() error }); ok {
		var pe *claudecode.ProcessError
		if errors.As(c.Err(), &pe) {
			exitCode = pe.ExitCode
		}
	}
	secrets := make([]string, 0, len(env))
	for _, e := range env {
		if _, v, ok := strings.Cut(e, "="); ok {
			secrets = append(secrets, v)
		}
	}
	if u := probe.partialUsage(); u != nil {
		select {
		case events <- Event{Type: EventTypeUsage, Usage: u}:
		case <-ctx.Done():
		}
	}
	// The stream ended at stdout EOF, which can precede the last stderr bytes.
	// Since SDK v0.4.2 a reaped exit status means the SDK's stderr copy has
	// joined (cmd.Wait waits for it), so our tail is complete; otherwise fall
	// back to waiting for the copy to reach EOF ourselves.
	complete := false
	if c, ok := client.(interface {
		ExitStatus() (claudecode.ExitStatus, bool)
	}); ok {
		if st, reaped := c.ExitStatus(); reaped {
			complete = true
			if exitCode < 0 {
				exitCode = st.Code
			}
		}
	}
	if !complete {
		complete = stderr.drain(cliStderrDrainWait)
	}
	exitErr := probe.exitError(cause, exitCode, stderr.tail.redacted(secrets))
	exitErr.StderrIncomplete = !complete
	return fmt.Errorf("taskrunner: claude code prompt: %w", exitErr)
}

// newClaudeClientWithResume spawns chatID's claude-native turn, resuming
// its stored session (via claudecode.WithResume) when one exists -- keyed
// by chatID, not taskID, same reasoning as newOrResumeACPSession. A
// resume attempt that fails at construction -- verified live 2026-09-27
// against a real `claude` CLI: an unknown/stale --resume session id fails
// the CLI's own initialize handshake, surfacing as claudecode.New itself
// erroring, before any prompt is ever sent -- degrades to a fresh session
// instead of failing the turn, surfacing an EventTypeSessionNote first.
// See ADR-0016 section 2 / (removed 2026-12-09, see git history)'s
// P2.2/P2.5.
func (r *Runner) newClaudeClientWithResume(ctx context.Context, provider Provider, chatID int64, worktreePath string, opts []claudecode.Option, events chan<- Event) (client claudeBackend, resumed bool, err error) {
	handle, ok := r.sessionStore.Get(chatID)
	if !ok || handle.Provider != provider || handle.SessionID == "" {
		client, err = r.newClaudeClient(worktreePath, opts...)
		return client, false, err
	}

	resumeOpts := append(append([]claudecode.Option{}, opts...), claudecode.WithResume(handle.SessionID))
	if handle.Fork != nil && ValidForkEntry(handle.Fork.EntryUUID) {
		// A pending fork (ADR-0057): copy the parent's session up to the anchor
		// entry into a new session instead of continuing the parent's.
		resumeOpts = append(resumeOpts, claudecode.WithForkSession(), claudecode.WithResumeSessionAt(handle.Fork.EntryUUID))
	}
	client, err = r.newClaudeClient(worktreePath, resumeOpts...)
	if err == nil {
		return client, true, nil
	}
	if isClaudeSandboxSettingsError(err) {
		// Deterministic fail-closed settings/sandbox error: retrying without
		// --resume would fail identically and emit a misleading resume note.
		return nil, false, err
	}

	r.sendSessionNote(ctx, events, fmt.Sprintf(
		"could not resume claude-native session %s (%v); starting a new session instead",
		handle.SessionID, scrubError(err, r.providerSecretValues(provider))))
	client, err = r.newClaudeClient(worktreePath, opts...)
	return client, false, err
}

// isClaudeSandboxSettingsError reports whether err is SDK v0.4.4+'s fail-closed
// rejection of combining WithSandbox with a non-object WithSettings value.
func isClaudeSandboxSettingsError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "cannot be merged with WithSandbox")
}

// claudeEvents translates one claudecode.Message into zero or more
// taskrunner.Events. Both AssistantMessage and UserMessage are walked the
// same way -- the CLI decodes both with the same block decoder, and a
// tool_result block can arrive on either one (see claudecode's
// ToolResultBlock doc comment). A UserMessage's text becomes
// EventTypeUserMessage so a replayed steer can be anchored; the runs
// forwarder drops the line when it is only the prompt echoed back.
// SystemMessage, ResultMessage (handled separately by runClaudeNative
// itself), and every other message type yield nothing.
func claudeEvents(msg claudecode.Message) []Event {
	var (
		blocks    []claudecode.ContentBlock
		assistant bool
	)
	switch m := msg.(type) {
	case claudecode.AssistantMessage:
		blocks, assistant = m.Content, true
	case claudecode.UserMessage:
		blocks = m.Content
	case claudecode.RateLimitEvent:
		return claudeRateLimitEvents(m, msg)
	default:
		return nil
	}

	var out []Event
	for _, block := range blocks {
		switch b := block.(type) {
		case claudecode.TextBlock:
			if !assistant {
				out = append(out, Event{Type: EventTypeUserMessage, Text: b.Text, Raw: msg})
				continue
			}
			out = append(out, Event{Type: EventTypeText, Text: b.Text, Raw: msg})
		case claudecode.ThinkingBlock:
			out = append(out, Event{Type: EventTypeThinking, Text: b.Thinking, Raw: msg})
		case claudecode.ToolUseBlock:
			out = append(out, claudeToolUseEvent(msg, b.ID, b.Name, b.Input))
		case claudecode.ServerToolUseBlock:
			// A server-side tool (WebSearch/WebFetch) is still a tool call
			// as far as a timeline card is concerned -- same id/name/input
			// shape, just executed by the CLI rather than locally.
			out = append(out, claudeToolUseEvent(msg, b.ID, b.Name, b.Input))
		case claudecode.ToolResultBlock:
			status := ToolStatusSuccess
			if b.IsError {
				status = ToolStatusFailure
			}
			out = append(out, Event{
				Type:       EventTypeToolCall,
				Raw:        msg,
				ToolCallID: b.ToolUseID,
				ToolStatus: status,
				ToolResult: b.Content,
			})
		case claudecode.ServerToolResultBlock:
			// No IsError equivalent on the wire for these -- an errored
			// server tool reports the failure inside Content instead.
			out = append(out, Event{
				Type:       EventTypeToolCall,
				Raw:        msg,
				ToolCallID: b.ToolUseID,
				ToolStatus: ToolStatusSuccess,
				ToolResult: b.Content,
			})
		}
	}
	return out
}

// ClaudeMessageEvents is claudeEvents for packages that must produce the same
// events from a recorded session (internal/history/native) and for the tests that
// prove they do.
func ClaudeMessageEvents(msg claudecode.Message) []Event { return claudeEvents(msg) }

// claudeRateLimitEvents turns a rate_limit_event into one EventTypeRateLimit.
// Every event is kept (including non-rejected ones) so its window and reset
// can be recorded per provider instance; only rejected events classify the
// run as a failure (see internal/runs.applyRateLimit).
func claudeRateLimitEvents(m claudecode.RateLimitEvent, raw claudecode.Message) []Event {
	sig := &RateLimitSignal{
		Status:      m.RateLimitInfo.Status,
		Type:        m.RateLimitInfo.RateLimitType,
		Utilization: m.RateLimitInfo.Utilization,
	}
	if m.RateLimitInfo.ResetsAt > 0 {
		sig.ResetsAt = time.Unix(m.RateLimitInfo.ResetsAt, 0).UTC()
	}
	// Keep the single top-level window. Multi-window parsing needs a real
	// SDK field (unifiedWindows is not exposed by the current SDK type);
	// tracked separately by Lead.
	sig.Windows = []RateLimitWindow{{Type: sig.Type, Utilization: sig.Utilization, ResetsAt: sig.ResetsAt}}
	return []Event{{Type: EventTypeRateLimit, RateLimit: sig, Raw: raw}}
}

// claudeToolUseEvent builds the "call started" event shared by
// ToolUseBlock and ServerToolUseBlock.
func claudeToolUseEvent(msg claudecode.Message, id, name string, input map[string]any) Event {
	// json.Marshal on a map[string]any built by decoding the CLI's own
	// NDJSON never fails, so the error is ignored -- same reasoning as
	// every other json.Marshal call in this package that round-trips
	// already-decoded provider data.
	raw, _ := json.Marshal(input)
	return Event{
		Type:       EventTypeToolCall,
		Raw:        msg,
		ToolCallID: id,
		ToolName:   name,
		ToolStatus: ToolStatusRunning,
		ToolInput:  raw,
	}
}

// runCodexNative drives one turn against a Codex-native agent (internal/codex).
// Shaped like runACP (an explicit Initialize/NewSession handshake, unlike
// runClaudeNative), since codex.Client needs the same two-step setup ACP
// clients do.
func (r *Runner) runCodexNative(ctx context.Context, provider Provider, chatID, workspaceID int64, worktreePath, prompt string, decider PermissionDecider, perm PermissionSettings, level ThinkingLevel, model string, events chan<- Event) error {
	mode := perm.Mode
	if mode == "" {
		mode = CodexModeAuto
	}
	preset, ok := codexModePresets[mode]
	if !ok {
		return fmt.Errorf("taskrunner: unknown codex permission mode %q", mode)
	}
	// The mode's own approvalPolicy/sandbox pair (ADR-0019) -- Codex itself
	// decides what to escalate; whatever it does reaches decider.
	opts := []codex.Option{codex.WithThreadPolicy(preset.approvalPolicy, preset.sandbox)}
	if model != "" {
		opts = append(opts, codex.WithModel(model))
	}
	if c := RunContractFrom(ctx); c.Instructions != "" {
		opts = append(opts, codex.WithDeveloperInstructions(c.Instructions))
	}
	switch {
	case decider != nil:
		opts = append(opts, codex.WithPermissionPolicy(codexDeciderAdapter{decider}))
	case r.codexPermissionPolicy != nil:
		opts = append(opts, codex.WithPermissionPolicy(r.codexPermissionPolicy))
	}
	// Codex agent questions (ADR-0055 D4): experimentalApi is advertised only
	// when the profile explicitly opted in (agent_questions + questions: ask).
	if qd, ok := decider.(QuestionDecider); ok && ElicitationEnabled(ctx) {
		opts = append(opts, codex.WithAgentQuestions(codexQuestionAdapter{decider: qd}))
	}

	epOpts, epEnv, err := r.codexEndpointLaunch(provider)
	if err != nil {
		return err
	}
	opts = append(opts, epOpts...)
	// Validator credentials and smind-code (#1695) use the same daemon-built
	// MCP rows as other harnesses. Thread config stays in memory; never put
	// tokens or env values in argv.
	secrets := r.providerSecretValues(provider)
	validatorMCP := false
	codexDelivered := map[string]bool{}
	if policy := RunContractFrom(ctx).Mcp; policy != nil && (policy.Env["SMIND_VERDICT_TOKEN"] != "" || policy.CodeMode) {
		needValidator := policy.Env["SMIND_VERDICT_TOKEN"] != ""
		rows, err := r.mcpRowsForDelivery(ctx, workspaceID, false, 0)
		if err != nil {
			return fmt.Errorf("taskrunner: codex mcp: %w", err)
		}
		codexServers := map[string]any{}
		for _, row := range rows {
			wantRow := (needValidator && row.Name == smindMcpName) || (policy.CodeMode && row.Name == codeMcpName)
			if !wantRow {
				continue
			}
			var args []string
			var env map[string]string
			if err := json.Unmarshal([]byte(row.Args), &args); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(row.Env), &env); err != nil {
				return err
			}
			codexServers[row.Name] = map[string]any{"command": row.Command, "args": args, "env": env}
			secrets = append(secrets, mcpSecrets([]store.McpServer{row})...)
			codexDelivered[row.Name] = true
			if row.Name == smindMcpName {
				validatorMCP = true
			}
		}
		if len(codexServers) > 0 {
			opts = append(opts, codex.WithThreadConfig(map[string]any{"mcp_servers": codexServers}))
		}
		if needValidator && !validatorMCP {
			return fmt.Errorf("taskrunner: codex validator MCP entry missing")
		}
	}

	launchEnv, err := r.launchEnvEntries(provider)
	if err != nil {
		return fmt.Errorf("taskrunner: %w", err)
	}
	// The scratch entries come first, then the private-home entries, so
	// the provider's own env wins (WithEnv appends after the inherited
	// environment; last entry wins).
	env := append(append([]string(nil), scratchEnvFrom(ctx)...), epEnv...)
	env = append(env, launchEnv...)
	if len(env) > 0 {
		opts = append(opts, codex.WithEnv(env...))
	}

	client, err := r.newCodexClient(memScopeFrom(ctx).Wrap(r.codexCommandFor(provider)), opts...)
	if err != nil {
		return fmt.Errorf("taskrunner: spawn codex agent: %w", err)
	}
	defer client.Close()

	if err := client.Initialize(ctx); err != nil {
		return fmt.Errorf("taskrunner: initialize codex agent: %w", scrubError(err, secrets))
	}
	if len(LaunchEditsFrom(ctx).Env) > 0 {
		r.sendSessionNote(ctx, events, "plugin env not applied: codex-native runs take no per-run environment")
	}
	if m := RunContractFrom(ctx).Mcp; m != nil && !m.BrowserOnly && !validatorMCP {
		r.sendSessionNote(ctx, events, "orchestration tools cannot be added or removed for codex-native runs (process-wide MCP config): the seat's tool policy is not enforced")
	}
	// A codex-native run takes only thread-config-delivered built-in rows
	// (validator, smind-code); other workspace rows are reported dropped.
	if rows, err := r.mcpRowsForDelivery(ctx, workspaceID, false, 0); err != nil {
		return fmt.Errorf("taskrunner: codex mcp servers: %w", err)
	} else if len(rows) > 0 && !validatorMCP {
		states := make([]McpServerState, len(rows))
		var unsupported []string
		for i, row := range rows {
			if codexDelivered[row.Name] {
				states[i] = McpServerState{Name: row.Name, Transport: row.Transport, Status: McpStatusActive}
			} else {
				states[i] = McpServerState{Name: row.Name, Transport: row.Transport, Status: McpStatusDropped, Reason: McpReasonProviderUnsupported}
				unsupported = append(unsupported, row.Name)
			}
		}
		if len(unsupported) > 0 {
			r.sendSessionNote(ctx, events, fmt.Sprintf(
				"MCP servers configured but not supported for codex-native yet: %s", strings.Join(unsupported, ", ")))
		}
		select {
		case events <- Event{Type: EventTypeMcpServers, McpServers: states}:
		case <-ctx.Done():
		}
	}
	threadID, err := r.newOrResumeCodexThread(ctx, provider, chatID, client, worktreePath, secrets, events)
	if err != nil {
		return fmt.Errorf("taskrunner: codex new thread: %w", scrubError(err, secrets))
	}
	// Stored as soon as the thread exists, not only after a successful
	// prompt -- same stop-doesn't-lose-the-handle reasoning as runACP.
	r.keepSessionHandle(chatID, provider, threadID)
	r.trackCodexSteer(chatID, client)
	defer r.untrackCodexSteer(chatID)

	updates := make(chan codex.Update)
	forwardDone := make(chan struct{})
	crash.GoFatal("taskrunner.forwardCodexUpdates", func() {
		defer close(forwardDone)
		for u := range updates {
			select {
			case events <- Event{Type: EventTypeText, Text: u.Text, Raw: u}:
			case <-ctx.Done():
			}
		}
	})

	prompt, images := r.attachmentsFor(ctx, provider, prompt, true, events)
	var codexOpts []codex.PromptOption
	if level != ThinkingLevelUnspecified {
		codexOpts = append(codexOpts, codex.WithEffort(string(level)))
	}
	if len(images) > 0 {
		paths := make([]string, len(images))
		for i, img := range images {
			paths[i] = img.Path
		}
		codexOpts = append(codexOpts, codex.WithLocalImages(paths))
	}
	stopReason, err := client.Prompt(ctx, threadID, prompt, updates, codexOpts...)
	<-forwardDone
	if err != nil {
		return fmt.Errorf("taskrunner: codex prompt: %w", scrubError(err, secrets))
	}
	r.keepSessionHandle(chatID, provider, threadID)
	r.sendUsage(ctx, events, r.codexTurnUsage(chatID, client, threadID))

	select {
	case events <- Event{Type: EventTypeDone, StopReason: stopReason}:
	case <-ctx.Done():
	}
	return nil
}

// newOrResumeCodexThread starts the codex thread this turn drives: if
// chatID has a stored SessionHandle, it tries codexBackend.ResumeSession
// (thread/resume, with the thread/loaded/list and archived->unarchive
// handling that method's own doc comment describes) before falling back to
// a fresh thread/start -- surfacing an EventTypeSessionNote first whenever
// the stored thread couldn't be resumed (a stale/unknown/deleted thread
// id), so that degrades gracefully rather than failing the prompt. See
// ADR-0016 section 2 / (removed 2026-12-09, see git history)'s
// P2.4/P2.5.
//
// secrets (see Runner.providerSecretValues) are scrubbed from the agent
// error text placed in the resume-fallback session note.
func (r *Runner) newOrResumeCodexThread(ctx context.Context, provider Provider, chatID int64, client codexBackend, worktreePath string, secrets []string, events chan<- Event) (string, error) {
	handle, ok := r.sessionStore.Get(chatID)
	if !ok || handle.Provider != provider || handle.SessionID == "" {
		return client.NewSession(ctx, worktreePath)
	}

	threadID, err := client.ResumeSession(ctx, handle.SessionID, worktreePath)
	if err == nil {
		return threadID, nil
	}

	r.sendSessionNote(ctx, events, fmt.Sprintf(
		"could not resume codex thread %s (%v); starting a new thread instead",
		handle.SessionID, scrubError(err, secrets)))
	return client.NewSession(ctx, worktreePath)
}

// CommitTask commits whatever is currently staged in taskID's worktree
// under an agent-authored message -- the same commit primitive the UI's
// task.commit uses, plus the ADR 0006 Smind-Agent/Smind-Task trailers so
// review tooling can filter agent commits. provider names the committing
// agent and lands in the Smind-Agent trailer.
//
// Deliberately a taskrunner-level helper, not an agent-visible tool: no
// agent asks for it today, so exposing it over the agent protocol would be
// speculative surface (see (removed 2026-12-09, see git history)'s Decisions).
func (r *Runner) CommitTask(taskID int64, provider Provider, message string) (workspace.CommitResult, error) {
	result, err := r.wm.CommitTask(taskID, message, "agent", string(provider))
	if err != nil {
		return workspace.CommitResult{}, fmt.Errorf("taskrunner: commit task %d: %w", taskID, err)
	}
	return result, nil
}
