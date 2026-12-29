// Package config loads smind daemon configuration.
package config

import (
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/spacingmind/smind/internal/memscope"
	"github.com/spacingmind/smind/internal/providers"
)

// Config is the root daemon configuration.
type Config struct {
	Server        ServerConfig        `yaml:"server"`
	Auth          AuthConfig          `yaml:"auth"`
	Orchestration OrchestrationConfig `yaml:"orchestration"`
	Worktrees     WorktreesConfig     `yaml:"worktrees"`
	Agents        AgentsConfig        `yaml:"agents"`
	Providers     ProvidersConfig     `yaml:"providers"`
	AccountUsage  AccountUsageConfig  `yaml:"accountUsage"`
	Relay         RelayConfig         `yaml:"relay"`
	Push          PushConfig          `yaml:"push"`
	Learning      LearningConfig      `yaml:"learning"`
	Plugins       PluginsConfig       `yaml:"plugins"`
	Automations   AutomationsConfig   `yaml:"automations"`
	Validation    ValidationConfig    `yaml:"validation"`
	Steward       StewardConfig       `yaml:"steward"`
	Permissions   PermissionsConfig   `yaml:"permissions"`
	Browser       BrowserConfig       `yaml:"browser"`
	Fleet         FleetConfig         `yaml:"fleet"`
	Log           LogConfig           `yaml:"log"`
	Logging       LoggingConfig       `yaml:"logging"`
	Runs          RunsConfig          `yaml:"runs"`
	Events        EventsConfig        `yaml:"events"`
	Chat          ChatConfig          `yaml:"chat"`
	Debug         DebugConfig         `yaml:"debug"`
	Tracing       TracingConfig       `yaml:"tracing"`
	Instance      InstanceConfig      `yaml:"instance"`
	Knowledge     KnowledgeConfig     `yaml:"knowledge"`
	Tools         ToolsConfig         `yaml:"tools"`
}

// KnowledgeConfig configures per-workspace knowledge indexing and optional
// embeddings (#1298, Discussion #1149). Embeddings are off by default so
// retrieval is local-first keyword search via SQLite FTS5.
type KnowledgeConfig struct {
	Embedding    KnowledgeEmbeddingConfig `yaml:"embedding"`
	MaxFileBytes int                      `yaml:"maxFileBytes"`
	ChunkLines   int                      `yaml:"chunkLines"`
}

// KnowledgeEmbeddingConfig configures the optional embedding provider.
type KnowledgeEmbeddingConfig struct {
	// Provider selects the optional embedding backend: "off" (default), "none",
	// "openai", "ollama", or "openai-compatible".
	Provider string `yaml:"provider"`
	// Model overrides the provider's default embedding model.
	Model string `yaml:"model"`
	// BaseURL overrides the HTTP base URL (e.g. http://127.0.0.1:11434/v1).
	BaseURL string `yaml:"baseUrl"`
	// APIKeyEnv names an environment variable holding the bearer token (never
	// put raw secrets in config.yaml).
	APIKeyEnv string `yaml:"apiKeyEnv"`
	// TimeoutSeconds caps each embedding HTTP request (default 10).
	TimeoutSeconds int `yaml:"timeoutSeconds"`
}

// DefaultKnowledge returns the built-in knowledge search defaults (#1298).
func DefaultKnowledge() KnowledgeConfig {
	return KnowledgeConfig{
		Embedding: KnowledgeEmbeddingConfig{
			Provider:       "off",
			TimeoutSeconds: 10,
		},
		MaxFileBytes: 512 * 1024,
		ChunkLines:   40,
	}
}

// InstanceConfig names this copy of a machine image (#1140). The daemon
// records the first id it sees in $SMIND_HOME/instance-id; when a later start
// sees a different one it creates a new relay and host identity and forgets
// paired devices and connected hosts on this copy. Empty (the default) changes
// nothing. SMIND_INSTANCE_ID overrides the file.
type InstanceConfig struct {
	ID string `yaml:"id"`
}

// EnvInstanceID overrides instance.id (#1140): an image's first-boot script
// or the service unit sets it per copy.
const EnvInstanceID = "SMIND_INSTANCE_ID"

// PermissionsConfig tunes how the daemon treats a permission ask nobody
// answers (#1479).
type PermissionsConfig struct {
	// OnAskTimeout is what happens when an ask reaches the permission timeout:
	// "hold" (default) leaves the run blocked on that request, visible as
	// waiting on the Human, until someone approves or denies it; "deny" answers
	// it with a reject at the timeout. Live-reloadable.
	OnAskTimeout string `yaml:"onAskTimeout"`
	// HeldAskPolicy only supports escalation; automatic resolution is future work.
	HeldAskPolicy string `yaml:"heldAskPolicy"`
	// HeldAskMinutes is the wait from the initial ask before escalating an
	// unattended held permission or question. Default 10; must be positive.
	HeldAskMinutes int `yaml:"heldAskMinutes"`
}

// Permission timeout policies (PermissionsConfig.OnAskTimeout).
const (
	OnAskTimeoutHold = "hold"
	OnAskTimeoutDeny = "deny"
)

// ChatConfig tunes chat compaction (#1151): a stored summary of older turns
// that replaces them in the prompt a fresh provider session starts from. The
// full history always stays in storage.
type ChatConfig struct {
	// AutoCompact compacts a chat by itself before a run starts once its
	// uncompacted turns exceed CompactBudget. Default false: compaction is
	// manual (chat.compact) unless this is set. Live-reloadable.
	AutoCompact bool `yaml:"autoCompact"`
	// CompactKeepTurns is how many of the newest turns a compaction keeps
	// verbatim. Default 6; Load rejects < 1.
	CompactKeepTurns int `yaml:"compactKeepTurns"`
	// CompactBudget bounds the compacted view (summary plus the kept
	// turns), in estimated tokens (4 bytes each). Default 6000; Load rejects < 500.
	CompactBudget int `yaml:"compactBudget"`
	// SwitchBudget bounds the seeded continuation carried to a new provider on
	// an in-chat provider switch (#1295), in estimated tokens (4 bytes each).
	// Default 6000; Load rejects < 500. Live-reloadable.
	SwitchBudget int `yaml:"switchBudget"`
	// FallbackInPlace switches providers in place on the same chat instead of
	// forking a sibling chat when a profile's onRateLimit fallback triggers
	// (#1295). Default false. Live-reloadable.
	FallbackInPlace bool `yaml:"fallbackInPlace"`
}

// Chat compaction and cross-provider timeline defaults.
const (
	DefaultChatCompactKeepTurns = 6
	DefaultChatCompactBudget    = 6000
	DefaultChatSwitchBudget     = 6000
)

// BrowserConfig is the daemon-wide side of the agent browser (ADR-0061).
type BrowserConfig struct {
	// Disabled is the kill switch: while true no workspace can use the agent
	// browser, whatever its own switch says, and no RPC can change it (only this
	// file or SMIND_BROWSER_DISABLED). Default false. It is read on every
	// decision, so setting it takes effect without a restart.
	Disabled bool `yaml:"disabled"`
}

// BrowserDisabled reports whether the browser kill switch is on. It reads the
// configuration each time and FAILS CLOSED: a config file that cannot be read
// or parsed counts as "disabled".
func BrowserDisabled() bool {
	cfg, err := Load()
	return err != nil || cfg.Browser.Disabled
}

// EventsConfig bounds the event journal (#1230, internal/events).
type EventsConfig struct {
	// RetentionDays keeps journal events this long. Default 7; Load rejects < 1.
	RetentionDays int `yaml:"retentionDays"`
	// MaxRows keeps at most this many journal events, oldest pruned first.
	// Default 50000; Load rejects < 100.
	MaxRows int `yaml:"maxRows"`
	// BusFromJournal feeds the live wsapi bus from the journal (E1, #1272):
	// journaled topics reach clients through the dispatcher, stamped with the
	// journal seq, instead of straight from the notifier hooks. Default false;
	// live-reloadable (config.reload).
	BusFromJournal bool `yaml:"busFromJournal"`
}

// Event journal defaults.
const (
	DefaultEventsRetentionDays = 7
	DefaultEventsMaxRows       = 50000
)

// RunsConfig tunes how much run history the daemon keeps in memory.
type RunsConfig struct {
	// HistoryBudgetMB caps the memory held by finished runs' event history.
	// Older history stays in the database and is read on demand, complete;
	// running runs are never limited. Default 64; Load rejects values < 1.
	HistoryBudgetMB int `yaml:"historyBudgetMB"`
	// HistoryRetentionDays is how long finished runs keep their detailed
	// history (tool calls, output). Older runs keep their summary, cost and
	// final text; a task that is not archived keeps everything. Default 30;
	// 0 keeps everything forever; Load rejects negative values.
	HistoryRetentionDays int `yaml:"historyRetentionDays"`
	// RebuildCacheMB caps the memory held by rebuilt histories (a finished run's
	// full history read back from the provider's own session). They are never
	// stored; a cached one is served without reading the session again while the
	// session file is unchanged. Default 16; 0 turns the cache off; Load rejects
	// negative values.
	RebuildCacheMB int `yaml:"rebuildCacheMB"`
	// MemoryMax caps the memory of each run's agent process tree (and each
	// terminal's shell) on a Linux host (#1141): every run gets its own
	// systemd user scope with MemoryMax set, so a run over its cap is killed
	// alone (failure class memory_limit) instead of the host's OOM killer
	// taking the daemon and other runs. systemd's syntax: bytes with an
	// optional K/M/G/T suffix ("4G"), a percentage of RAM ("50%") or
	// "infinity". "" (the default) sets no cap. A host that cannot enforce it
	// (macOS, Windows, no cgroup v2, no systemd user manager) logs one line
	// and runs uncapped. Read at daemon start.
	MemoryMax string `yaml:"memoryMax"`
	// SwapMax is the same scope's MemorySwapMax ("0" keeps a run out of
	// swap). "" (the default) sets no swap cap.
	SwapMax string `yaml:"swapMax"`
}

// DefaultRunHistoryRetentionDays is RunsConfig.HistoryRetentionDays' default.
const DefaultRunHistoryRetentionDays = 30

// DefaultRunRebuildCacheMB is RunsConfig.RebuildCacheMB's default.
const DefaultRunRebuildCacheMB = 16

// DebugConfig holds the opt-in diagnostics. Both are human edits of
// config.yaml (or env): no RPC, agent or relay session can change them.
type DebugConfig struct {
	// Pprof serves Go's /debug/pprof/ on the daemon's HTTP listener, to a
	// loopback caller that sends the daemon token. Default false.
	Pprof bool `yaml:"pprof"`
}

// TracingConfig configures structured run tracing (#1152). Off by default:
// when disabled the tracer is a no-op and no spans are allocated. Traces are
// written as one JSONL file per run under Dir; an OTLP/HTTP-JSON endpoint is
// opt-in. No network calls happen unless OTLPEndpoint is set.
type TracingConfig struct {
	// Enabled turns tracing on. Default false.
	Enabled bool `yaml:"enabled"`
	// Dir is where per-run JSONL trace files are written, as <dir>/<runID>.jsonl.
	// Empty means <SMIND_HOME>/traces. ~ is expanded. Changing it affects new
	// runs only.
	Dir string `yaml:"dir"`
	// OTLPEndpoint is an opt-in OTLP/HTTP JSON endpoint (for example
	// "http://localhost:4318/v1/traces"). Empty means no export.
	OTLPEndpoint string `yaml:"otlpEndpoint"`
	// CapturePrompts includes prompt/response text in span attributes when true.
	// Default false; prompts and secrets are never recorded otherwise.
	CapturePrompts bool `yaml:"capturePrompts"`
	// RetentionDays prunes trace files older than this. Default 7; 0 keeps forever.
	RetentionDays int `yaml:"retentionDays"`
	// MaxFiles caps how many trace files are kept (oldest pruned first).
	// Default 500; 0 means no count cap.
	MaxFiles int `yaml:"maxFiles"`
}

// Tracing defaults.
const (
	DefaultTracingRetentionDays = 7
	DefaultTracingMaxFiles      = 500
)

// DefaultRunHistoryBudgetMB is RunsConfig.HistoryBudgetMB's default.
const DefaultRunHistoryBudgetMB = 64

// Env overrides for the daemon diagnostics and run history budget.
const (
	// EnvBrowserDisabled turns the agent browser kill switch on with any value
	// except an explicit 0/false/off/no (browser.disabled in config.yaml does the
	// same, and the environment can never turn the file's switch off).
	EnvBrowserDisabled = "SMIND_BROWSER_DISABLED"
	// EnvPprof set to 1/true/on/yes/y/t/enabled turns debug.pprof on.
	EnvPprof = "SMIND_PPROF"
	// EnvRunHistoryBudgetMB overrides runs.historyBudgetMB (a positive integer).
	EnvRunHistoryBudgetMB = "SMIND_RUN_HISTORY_BUDGET_MB"
	// EnvRunHistoryRetentionDays overrides runs.historyRetentionDays (an integer >= 0).
	EnvRunHistoryRetentionDays = "SMIND_RUN_HISTORY_RETENTION_DAYS"
	// EnvRunRebuildCacheMB overrides runs.rebuildCacheMB (an integer >= 0).
	EnvRunRebuildCacheMB = "SMIND_RUN_REBUILD_CACHE_MB"
)

// PluginsConfig is the global plugin switch (ADR-0042). It is off by default.
// Enabled is writable through config.set (ADR-0062: human-only, loopback-only,
// audited; `smind config set` is the same edit) and is read live on every
// call. Agents, plugin sessions, relay sessions and non-loopback logins are
// refused.
type PluginsConfig struct {
	Enabled bool `yaml:"enabled"`
	// AllowRemoteManage lets a direct non-loopback connection (a password
	// login over the network, plain or TLS) install, enable, change or remove
	// plugins. Default false: management then needs a loopback connection.
	// Relay sessions and agent callers are refused either way.
	AllowRemoteManage bool `yaml:"allowRemoteManage"`
}

// AutomationsConfig is the global automation switch set (ADR-0044).
// Automations are off by default. Enabled and Paused are writable through
// config.set (ADR-0062: human-only, loopback-only, audited; `smind config set`
// is the same edit) and are read live on every engine tick. The other keys stay
// a human edit of config.yaml, and agents, plugin sessions, relay sessions and
// non-loopback logins are refused.
type AutomationsConfig struct {
	// Enabled turns the engine on: with false nothing polls and nothing fires.
	Enabled bool `yaml:"enabled"`
	// Paused is the soft switch: the engine keeps its state but records every
	// signal as paused and never fires.
	Paused bool `yaml:"paused"`
	// AllowRemoteManage lets a direct non-loopback connection create, edit,
	// enable, resume or fire automations. Relay sessions and agents are
	// refused either way (a relay session may only disable).
	AllowRemoteManage bool `yaml:"allowRemoteManage"`
	// AllowUnattendedModes lets a template use autoAccept / full-access.
	AllowUnattendedModes bool `yaml:"allowUnattendedModes"`
	// MaxBudgetUSD is the ceiling for a template's per-run budget.
	MaxBudgetUSD float64 `yaml:"maxBudgetUsd"`
	// WorktreeGC turns on the worktree garbage collector (#1425): on the
	// engine's tick it archives finished, merged, idle tasks and removes their
	// worktrees. Off by default; a human edit of config.yaml, never writable
	// through config.set. It also needs Enabled (the kill switch) and not
	// Paused.
	WorktreeGC bool `yaml:"worktreeGc"`
	// WorktreeGCDryRun makes the collector only report: every decision is
	// audited as would_archive, nothing is archived or deleted.
	WorktreeGCDryRun bool `yaml:"worktreeGcDryRun"`
}

// DefaultMaxAutomationBudgetUSD is AutomationsConfig.MaxBudgetUSD's default.
const DefaultMaxAutomationBudgetUSD = 10.0

// ValidationConfig bounds the validator seat's spend (ADR-0045 Q12).
type ValidationConfig struct {
	// Profiles is the ordered validator seat preference list. Default [validator].
	Profiles []string `yaml:"profiles"`
	// FreeValidatorWorkspaces explicitly allows validators that train on request data.
	FreeValidatorWorkspaces []int64 `yaml:"freeValidatorWorkspaces"`
	// MaxBudgetUsd is the ceiling for a contract's limits.budgetUsd.
	// Default 5.
	MaxBudgetUsd float64 `yaml:"maxBudgetUsd"`
	// DefaultBudgetUsd applies when a contract leaves limits.budgetUsd
	// unset. Default 1.5; must not exceed MaxBudgetUsd.
	DefaultBudgetUsd float64 `yaml:"defaultBudgetUsd"`
}

// Validate rejects a non-positive or inconsistent budget.
func (v ValidationConfig) Validate() error {
	for _, name := range v.Profiles {
		if name != "validator" && !(strings.HasPrefix(name, "validator-") && len(name) > len("validator-")) {
			return fmt.Errorf("validation.profiles: %q is not a validator seat name", name)
		}
	}
	for _, id := range v.FreeValidatorWorkspaces {
		if id <= 0 {
			return fmt.Errorf("validation.freeValidatorWorkspaces: workspace ids must be positive")
		}
	}
	if v.MaxBudgetUsd <= 0 {
		return fmt.Errorf("validation.maxBudgetUsd must be > 0, got %v", v.MaxBudgetUsd)
	}
	if v.DefaultBudgetUsd <= 0 || v.DefaultBudgetUsd > v.MaxBudgetUsd {
		return fmt.Errorf("validation.defaultBudgetUsd must be > 0 and <= maxBudgetUsd (%v), got %v", v.MaxBudgetUsd, v.DefaultBudgetUsd)
	}
	return nil
}

// LogConfig tunes the daemon's own rotating log file, $SMIND_HOME/daemon.log
// (ADR-0031 decision 7). The daemon also keeps logging to stderr.
type LogConfig struct {
	// MaxSizeMB is the size at which daemon.log is rotated. Default 10;
	// Load rejects values < 1.
	MaxSizeMB int `yaml:"maxSizeMB"`
	// MaxFiles is how many log files are kept in total, the active one
	// included (daemon.log, daemon.log.1, ...). Default 5; Load rejects
	// values < 1.
	MaxFiles int `yaml:"maxFiles"`
}

// LoggingConfig tunes diagnostic request logging.
type LoggingConfig struct {
	// Requests writes one JSON line per wsapi dispatch to
	// $SMIND_HOME/logs/wsapi-requests.jsonl. Default true.
	Requests bool `yaml:"requests"`
}

// Defaults for LogConfig.
const (
	DefaultLogMaxSizeMB = 10
	DefaultLogMaxFiles  = 5
)

// Env overrides for the push settings (ADR-0040).
const (
	// EnvPush set to 0/false/off/no/n/f/disabled turns push notifications off.
	EnvPush = "SMIND_PUSH"
	// EnvExpoAccessToken overrides push.expoAccessToken (prefer it over the file).
	EnvExpoAccessToken = "SMIND_EXPO_ACCESS_TOKEN"
)

// PushConfig tunes mobile push notifications (ADR-0040).
type PushConfig struct {
	// Enabled defaults to true: registration is already an explicit opt-in on
	// the phone, so a daemon that nobody registered sends nothing.
	Enabled bool `yaml:"enabled"`
	// ExpoAccessToken is optional and only needed if the Expo project enables
	// "enhanced push security". It is a secret: it is never logged; prefer the
	// SMIND_EXPO_ACCESS_TOKEN env var over writing it to the file.
	ExpoAccessToken string `yaml:"expoAccessToken"`
}

// RelayConfig tunes this daemon's relay client side (ADR-0031 D9).
type RelayConfig struct {
	// LegacyDevices admits relay peers that do not send a device_hello
	// (desktop/mobile builds older than multi-device) as one unlisted legacy
	// device on the fixed legacy route. Default FALSE (decided 2026-10-15,
	// ADR-0031 D9): only devices that prove a device identity connect.
	//
	// WARNING — setting this to true switches device security off for that
	// route: anyone holding the relay host secret and this daemon's public key
	// (a leaked pairing link, a stolen paired device, the relay operator) can
	// connect and is served WITHOUT approval, and `smind relay devices revoke`,
	// the pending state and the pairing window do not apply to it. Enable it
	// only as a stop-gap until your desktop/mobile apps are updated; the daemon
	// logs a warning at start and for every legacy connection.
	//
	// With a daemon password set (server.passwordHash / SMIND_PASSWORD) legacy
	// service is refused regardless: a client without device identity cannot
	// carry the password (ADR-0031 P13c).
	LegacyDevices bool `yaml:"legacyDevices"`
	// MaxDevices caps how many paired devices may be connected at once.
	// Default 16; Load rejects values < 1.
	MaxDevices int `yaml:"maxDevices"`
}

// DefaultRelayMaxDevices is relay.maxDevices when unset.
const DefaultRelayMaxDevices = 16

// AccountUsageConfig is the user-facing surface of ADR-0028's usage
// windows. Only these five knobs are configurable; the call-budget
// constants (30 s floor, 6/hour, 2 in flight, 5 min Retry-After default,
// 6 h cap, 1->30 min backoff) are fixed.
type AccountUsageConfig struct {
	// Enabled is the kill switch for ALL outbound usage calls. Default true.
	Enabled bool `yaml:"enabled"`
	// TTLSeconds is how long a usage snapshot stays fresh; default 300,
	// minimum 300 (may only raise).
	TTLSeconds int `yaml:"ttlSeconds"`
	// Routing toggles exhaustion-aware routing on the windows. Default true.
	Routing bool `yaml:"routing"`
	// ExhaustThresholdPct is the usage percent at/above which an account
	// counts as exhausted; default 100, valid 1..100.
	ExhaustThresholdPct int `yaml:"exhaustThresholdPct"`
	// Passive switches the passive observer/cooldown (ADR-0028 §7) on.
	// Default true; enabled:false also disables it.
	Passive bool `yaml:"passive"`
}

// MinAccountUsageTTLSeconds is the lowest accepted accountUsage.ttlSeconds.
const MinAccountUsageTTLSeconds = 300

// WorktreesConfig holds daemon-wide knobs for task worktree setup/teardown
// scripts and per-task ports (ADR-0024).
type WorktreesConfig struct {
	// Root is the directory task worktrees are created under, as
	// <root>/<workspace-id>/<slug>. Empty means <SMIND_HOME>/worktrees. An
	// absolute path (~ is expanded). Changing it affects new tasks only.
	Root  string      `yaml:"root"`
	Ports PortsConfig `yaml:"ports"`
	// SetupTimeoutSeconds bounds a setup script (default 600).
	SetupTimeoutSeconds int `yaml:"setupTimeoutSeconds"`
	// TeardownTimeoutSeconds bounds a teardown script (default 120).
	TeardownTimeoutSeconds int `yaml:"teardownTimeoutSeconds"`
}

// ResolveRoot returns the worktree root: the default <SMIND_HOME>/worktrees
// when Root is empty, else Root with ~ expanded. It must be absolute and must
// not be "/", the home directory or the data directory itself (the root is the
// folder cleanup is allowed to delete under).
func (w WorktreesConfig) ResolveRoot() (string, error) {
	r := strings.TrimSpace(w.Root)
	if r == "" {
		return filepath.Join(Dir(), "worktrees"), nil
	}
	home, _ := os.UserHomeDir()
	if r == "~" || strings.HasPrefix(r, "~/") {
		if home == "" {
			return "", fmt.Errorf("worktrees.root %q: cannot expand ~: no home directory", w.Root)
		}
		r = filepath.Join(home, strings.TrimPrefix(r, "~"))
	}
	if !filepath.IsAbs(r) {
		return "", fmt.Errorf("worktrees.root %q: must be an absolute path", w.Root)
	}
	r = filepath.Clean(r)
	for _, bad := range []string{string(filepath.Separator), home, Dir()} {
		if bad != "" && sameCleanPath(r, bad) {
			return "", fmt.Errorf("worktrees.root %q: refusing %q itself (pick a dedicated folder)", w.Root, bad)
		}
	}
	// Not inside the smind home (other than the default <home>/worktrees) and
	// not an ancestor of the home or smind home: those would make cleanup
	// either impossible or far too broad.
	def := filepath.Join(Dir(), "worktrees")
	if r != def && (within(Dir(), r) || (home != "" && within(r, home)) || within(r, Dir())) {
		return "", fmt.Errorf("worktrees.root %q: must not be inside, or contain, your home or the smind home (use a dedicated folder elsewhere)", w.Root)
	}
	return r, nil
}

// within reports whether child is parent itself or below it (lexically, then by
// resolved symlinks).
func within(parent, child string) bool {
	for _, c := range [][2]string{{parent, child}} {
		if rel, err := filepath.Rel(c[0], c[1]); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	rp, e1 := filepath.EvalSymlinks(parent)
	rc, e2 := filepath.EvalSymlinks(child)
	if e1 != nil || e2 != nil {
		return false
	}
	rel, err := filepath.Rel(rp, rc)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func sameCleanPath(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// PortsConfig configures per-task port allocation.
type PortsConfig struct {
	// Range is "lo-hi" within 1024-65535; empty disables port allocation.
	Range string `yaml:"range"`
}

// PortRange parses Ports.Range. ok is false when no range is configured.
func (p PortsConfig) PortRange() (lo, hi int, ok bool, err error) {
	if p.Range == "" {
		return 0, 0, false, nil
	}
	if _, err := fmt.Sscanf(p.Range, "%d-%d", &lo, &hi); err != nil {
		return 0, 0, false, fmt.Errorf("worktrees.ports.range %q: want \"lo-hi\"", p.Range)
	}
	if lo < 1024 || hi > 65535 || lo > hi {
		return 0, 0, false, fmt.Errorf("worktrees.ports.range %q: need 1024 <= lo <= hi <= 65535", p.Range)
	}
	return lo, hi, true, nil
}

// ProviderConfig is the per-provider block under `providers:`, keyed by
// provider id (see DefaultModelProviders).
type ProviderConfig struct {
	// DefaultModel is the model a run of this provider uses when nothing
	// else names one: not the run's own model, and not a profile's. Unset
	// keeps each provider's own default, except for claude-native: a
	// claude-native run that resolves no model is refused (ADR-0025,
	// 2026-10-26), since the CLI's own default may be Opus. A human naming
	// the model "default" on a run is the one way to keep the CLI's own.
	DefaultModel string `yaml:"defaultModel"`
	// Env is the launch env applied to every launch of this provider,
	// limited to ProviderEnvKeys (config directories only: CLAUDE_CONFIG_DIR,
	// CODEX_HOME). It wins over the daemon's own environment; unset changes
	// nothing.
	Env map[string]string `yaml:"env"`
}

// DefaultModelProviders are the built-in provider ids, the ones that accept
// providers.<id>.defaultModel and providers.<id>.env (the provider registry's
// built-in table; custom providers carry their own settings).
var DefaultModelProviders = providers.BuiltinIDs()

// DefaultModel returns providers.<id>.defaultModel, "" when unset.
func (c Config) DefaultModel(provider string) string {
	return c.Providers.ByID[provider].DefaultModel
}

// validateProviders rejects unknown provider ids and malformed model strings,
// so a typo is an error at load rather than a setting that never applies.
func validateProviders(path string, cfg ProvidersConfig) error {
	if err := ValidateCustomProviders(cfg.Custom); err != nil {
		return fmt.Errorf("config %s: %w", path, err)
	}
	for id, pc := range cfg.ByID {
		known := false
		for _, k := range DefaultModelProviders {
			known = known || k == id
		}
		if !known {
			return fmt.Errorf("config %s: providers.%s: unknown provider (known: %s)", path, id, strings.Join(DefaultModelProviders, ", "))
		}
		if err := ValidateModelName(pc.DefaultModel); err != nil {
			return fmt.Errorf("config %s: providers.%s.defaultModel: %w", path, id, err)
		}
		for key, value := range pc.Env {
			clean, err := ValidateProviderEnv(id, key, value)
			if err != nil {
				return fmt.Errorf("config %s: providers.%s.env.%s: %w", path, id, key, err)
			}
			pc.Env[key] = clean // the expanded, cleaned path is what launches use
		}
	}
	return nil
}

// ValidateModelName checks a model string's shape: empty (unset) is fine;
// otherwise 1-100 characters from [A-Za-z0-9._:/@\[\]-], not beginning with
// '-'. The same rule as taskrunner.ValidateModelSyntax (ADR-0025): the string
// reaches `--model <name>` as argv, never a shell.
func ValidateModelName(model string) error {
	if model == "" {
		return nil
	}
	if len(model) > 100 {
		return fmt.Errorf("invalid model: longer than 100 characters")
	}
	if model[0] == '-' {
		return fmt.Errorf("invalid model %q: must not begin with '-'", model)
	}
	for _, c := range model {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.ContainsRune("._:/@[]-", c):
		default:
			return fmt.Errorf("invalid model %q: only letters, digits and . _ : / @ [ ] - are allowed", model)
		}
	}
	return nil
}

// AgentsConfig holds per-agent tuning.
type AgentsConfig struct {
	GLM GLMAgentConfig `yaml:"glm"`
	// SharedCaches, when true (the default), lets agent runs reuse the
	// user's normal Go/npm/bun caches via GOMODCACHE, GOCACHE,
	// npm_config_cache and BUN_INSTALL_CACHE_DIR, unless the agent's env
	// already sets them. Nil (unset) means true.
	SharedCaches *bool `yaml:"sharedCaches"`
}

// SharedCachesEnabled reports whether agent runs get the user's normal
// caches; nil (unset) defaults to true.
func (a AgentsConfig) SharedCachesEnabled() bool { return a.SharedCaches == nil || *a.SharedCaches }

// GLMAgentConfig tunes the GLM ACP agent.
type GLMAgentConfig struct {
	// MaxTurns, when set, is passed to the agent as --max-turns <n> so one
	// long prompt cannot exhaust its output budget. Unset (nil) keeps the
	// agent's own default; Load rejects values outside [1, 10000].
	MaxTurns *int `yaml:"maxTurns"`
}

// MaxGLMTurns is the upper bound accepted for agents.glm.maxTurns.
const MaxGLMTurns = 10000

// ServerConfig controls the HTTP server (ADR-0031 D8).
// TailscaleConfig controls the live, dedicated tailnet listener.
type TailscaleConfig struct {
	Enabled bool `yaml:"enabled"`
}

// SetTailscaleEnabled uses the same serialized, validated YAML write as Set.
// The dedicated RPC is the API write door; config.set keeps this key read-only.
func SetTailscaleEnabled(enabled bool) error {
	return mutate(func(root *yaml.Node) error {
		setNode(root, []string{"server", "tailscale", "enabled"}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(enabled)})
		return nil
	})
}

type ServerConfig struct {
	Tailscale TailscaleConfig `yaml:"tailscale"`
	// Port defaults to 4648. It is the port of the default listen address;
	// Listen, when set, wins (the two may not disagree).
	Port int `yaml:"port"`
	// Listen is "host:port" to bind. Empty means 127.0.0.1:<Port>. A
	// non-loopback host (0.0.0.0, a LAN or Tailscale IP, a name) is only
	// accepted together with a password: the daemon refuses to start
	// otherwise. Env override: SMIND_LISTEN.
	Listen string `yaml:"listen"`
	// Hostnames are extra Host header names accepted besides localhost,
	// *.localhost and literal IPs. A leading "." matches the domain and its
	// subdomains (".example.com"); otherwise the match is exact. Env
	// override: SMIND_HOSTNAMES (comma separated).
	Hostnames []string `yaml:"hostnames"`
	// PasswordHash is a bcrypt hash written by `smind set-password`; never a
	// clear password. Non-empty means remote clients must log in.
	PasswordHash string `yaml:"passwordHash"`
	// PasswordPlain comes only from SMIND_PASSWORD (for containers) and is
	// hashed in memory at daemon start. Never read from or written to
	// config.yaml.
	PasswordPlain string `yaml:"-"`
}

// DefaultPort is the daemon's default HTTP port.
const DefaultPort = 4648

// Env names that override the server section (ADR-0031 D8, for containers).
const (
	EnvListen    = "SMIND_LISTEN"
	EnvHostnames = "SMIND_HOSTNAMES"
	EnvPassword  = "SMIND_PASSWORD"
)

// ListenHostPort is the effective bind address split into host and port:
// Listen when set, else 127.0.0.1 and Port (default 4648). An error means
// the configuration is invalid (bad address, or port and listen disagree).
func (s ServerConfig) ListenHostPort() (host string, port int, err error) {
	port = s.Port
	if port == 0 {
		port = DefaultPort
	}
	if s.Listen == "" {
		if port < 1 || port > 65535 {
			return "", 0, fmt.Errorf("server.port %d is not a valid port", port)
		}
		return "127.0.0.1", port, nil
	}
	h, p, err := net.SplitHostPort(s.Listen)
	if err != nil {
		return "", 0, fmt.Errorf("server.listen %q: want host:port (for example 127.0.0.1:4648 or 0.0.0.0:4648): %w", s.Listen, err)
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return "", 0, fmt.Errorf("server.listen %q: %q is not a valid port", s.Listen, p)
	}
	if ip := net.ParseIP(strings.Trim(h, "[]")); h != "" && ip == nil {
		if err := ValidateHostname(h); err != nil || strings.HasPrefix(h, ".") {
			return "", 0, fmt.Errorf("server.listen %q: %q is neither an IP address nor a hostname", s.Listen, h)
		}
	}
	if s.Port != 0 && s.Port != n && s.Port != DefaultPort {
		return "", 0, fmt.Errorf("server.port (%d) and server.listen (%s) name different ports; set one of them", s.Port, s.Listen)
	}
	return h, n, nil
}

// ClientPort is the port local CLI clients (stop, update, every RPC command)
// dial on 127.0.0.1: the daemon always listens on loopback too (see
// LoopbackCompanion), whatever the configured address. Unusable
// configuration falls back to the default port so CLI commands still run.
func (s ServerConfig) ClientPort() int {
	if _, port, err := s.ListenHostPort(); err == nil {
		return port
	}
	return DefaultPort
}

// ListenIsLoopback reports whether the configured bind address is loopback
// only (an IP in 127.0.0.0/8 or ::1, or the name "localhost"). An empty host
// (":4648"), 0.0.0.0, :: and every other name or IP are non-loopback.
func (s ServerConfig) ListenIsLoopback() bool {
	host, _, err := s.ListenHostPort()
	if err != nil {
		return false
	}
	return IsLoopbackHost(host)
}

// IsLoopbackHost reports whether host is "localhost" or a loopback IP.
func IsLoopbackHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// LoopbackCompanion returns the extra loopback address the daemon must also
// bind so local clients (CLI, agent CLIs using the proxy, the desktop app)
// keep working: they always dial 127.0.0.1:<port>. "" when the configured
// address already covers it (127.0.0.1, "localhost", the 0.0.0.0 / :: / empty
// host wildcards); otherwise 127.0.0.1:<port> (a specific LAN or Tailscale
// IP or name, or another loopback address such as [::1] or 127.0.0.2).
func (s ServerConfig) LoopbackCompanion() string {
	host, port, err := s.ListenHostPort()
	if err != nil {
		return ""
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); host == "" || strings.EqualFold(host, "localhost") ||
		(ip != nil && (ip.IsUnspecified() || ip.Equal(net.IPv4(127, 0, 0, 1)))) {
		return ""
	}
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
}

// Bind is one listener to open.
type Bind struct{ Network, Addr string }

// Binds lists every listener the daemon opens: the configured address plus the
// loopback companion. IPv4 literals bind IPv4 only ("tcp4"): Go's "tcp" on
// 0.0.0.0 is dual-stack and would also expose the host's global IPv6
// addresses, which is not what "0.0.0.0" says. Say "[::]:port" (or ":port")
// to listen on both families. "localhost" binds 127.0.0.1.
func (s ServerConfig) Binds() ([]Bind, error) {
	host, port, err := s.ListenHostPort()
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	binds := []Bind{{Network: listenNetwork(host), Addr: net.JoinHostPort(host, strconv.Itoa(port))}}
	if c := s.LoopbackCompanion(); c != "" {
		binds = append(binds, Bind{Network: "tcp4", Addr: c})
	}
	return binds, nil
}

func listenNetwork(host string) string {
	ip := net.ParseIP(strings.Trim(host, "[]"))
	switch {
	case ip == nil, ip.IsUnspecified() && ip.To4() == nil: // names, "", "::" : both families
		return "tcp"
	case ip.To4() != nil:
		return "tcp4"
	default:
		return "tcp6"
	}
}

// HasPassword reports whether remote login is configured, by hash or by
// SMIND_PASSWORD.
func (s ServerConfig) HasPassword() bool {
	return s.PasswordHash != "" || s.PasswordPlain != ""
}

// validateServer checks the server section; used by Load and by the config
// editor before it writes.
func validateServer(s ServerConfig) error {
	if _, _, err := s.ListenHostPort(); err != nil {
		return err
	}
	for _, h := range s.Hostnames {
		if err := ValidateHostname(h); err != nil {
			return fmt.Errorf("server.hostnames: %w", err)
		}
	}
	return nil
}

// ValidateHostname accepts a Host allowlist entry: letters, digits, dots and
// hyphens, with one optional leading "." (domain and subdomains). No ports,
// schemes, slashes, wildcards or spaces: an entry that can never match is a
// typo worth failing loudly.
func ValidateHostname(h string) error {
	if h == "" {
		return fmt.Errorf("empty hostname")
	}
	name := strings.TrimPrefix(h, ".")
	if name == "" || len(name) > 253 {
		return fmt.Errorf("%q is not a hostname", h)
	}
	if strings.HasPrefix(h, ".") && !strings.Contains(strings.TrimSuffix(name, "."), ".") {
		// ".com" would switch the DNS-rebinding defence off for a whole TLD.
		return fmt.Errorf("%q matches every name under %q; list a specific domain such as .example.com", h, name)
	}
	for _, label := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return fmt.Errorf("%q is not a hostname", h)
		}
		for _, c := range label {
			if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' {
				return fmt.Errorf("%q is not a hostname (letters, digits, dots and hyphens only; no port, scheme or wildcard)", h)
			}
		}
	}
	return nil
}

// OrchestrationConfig guards agent-driven task orchestration (a task
// spawning child tasks of its own, e.g. via the MCP task_new tool).
type OrchestrationConfig struct {
	// MaxDepth caps how many ancestors a task may have: a root task is at
	// depth 0, so 2 allows a root task's children and grandchildren but
	// rejects a great-grandchild. 0 (the default) means no limit; Load
	// rejects negative values. Enforced by
	// internal/workspace.Manager.CreateTask.
	MaxDepth int `yaml:"maxDepth"`
	// MaxConcurrentRunsPerTree caps how many runs may be StatusRunning at
	// once across one task tree (a root task and all its descendants).
	// 0 (the default) means no limit; Load rejects negative values.
	MaxConcurrentRunsPerTree int `yaml:"maxConcurrentRunsPerTree"`
	// NotifyParent turns the parent notifier (ADR-0041 B3) on or off: when a
	// child task's subtree goes quiet the daemon queues one message on the
	// parent chat. Default true.
	NotifyParent bool `yaml:"notifyParent"`
	// NotifyDebounceSeconds is how long a parent notification is held so
	// several children finishing together coalesce into one. Default 20; 0
	// delivers at once; Load rejects negatives.
	NotifyDebounceSeconds int `yaml:"notifyDebounceSeconds"`
	// StallAlertMinutes is how long an orchestrating task's tree may sit with
	// unfinished work and no run or queued prompt before the daemon raises a
	// "tree stalled" notification (once per episode). Default 15; 0 turns the
	// detector off; Load rejects negatives.
	StallAlertMinutes int `yaml:"stallAlertMinutes"`
	// NoProgressMinutes is how long a running run may repeat the same
	// read/command with no new tool target, no file write and no child
	// dispatch before task.tree marks it no_progress. Default 20; 0 turns the
	// detector off; Load rejects negatives.
	NoProgressMinutes int `yaml:"noProgressMinutes"`
	// LoopRepeats (#1282) stops a run with stop reason loop_detected once the
	// same (tool, arguments, result) appears this many times among its last
	// LoopWindow finished tool calls. 0 (the default) turns it off.
	LoopRepeats int `yaml:"loopRepeats"`
	// LoopWindow is that window; 0 means max(LoopRepeats, 20).
	LoopWindow int `yaml:"loopWindow"`
	// MaxParentChildExchanges (#1282) caps agent task_send exchanges between
	// one parent task and one child task in a tree. 0 (default) = no cap.
	MaxParentChildExchanges int `yaml:"maxParentChildExchanges"`
	// RouteConfidenceFloor (#1280) is the lowest route confidence a seat's
	// task_send may carry and still start the child: below it the child is not
	// started and a question goes to the parent or the Human. 0 (the default)
	// turns the floor off. Set only here, by the Human; Load rejects values
	// outside 0..1. Read at daemon start.
	RouteConfidenceFloor float64 `yaml:"routeConfidenceFloor"`
	// AutoResumeAfterRestart opts into automatically resuming interrupted
	// needs-continue runs with no side effects once after a daemon restart
	// (#1207). Default false (opt-in); live-reloadable via config.reload.
	AutoResumeAfterRestart bool `yaml:"autoResumeAfterRestart"`
	// GoalDigestTime (#1582) is when the daily goal digest is written, as
	// HH:MM in the daemon's local time, or "off". Default "09:00"; set only
	// here, by the Human. Read at daemon start.
	GoalDigestTime string `yaml:"goalDigestTime"`
	// GoalShareRunSlots (#1590) is how many goal runs from agents,
	// automations, the orchestrator and plugins may run at once across all
	// active goals; each goal gets a part by its weight, at least one.
	// Default 8, 0 turns it off. Read at daemon start.
	GoalShareRunSlots int `yaml:"goalShareRunSlots"`
	// GoalShareDailyUSD (#1590) is the goal spend per day active goals share
	// by weight; a goal at its part waits until the next day. Default 0
	// (off). Read at daemon start.
	GoalShareDailyUSD float64 `yaml:"goalShareDailyUsd"`
	// GoalStallPasses (#1580) is how many hourly goal runner passes in a row
	// without progress pause a goal and ask the Human. Default 3, 0 turns
	// stall detection off. Read at daemon start.
	GoalStallPasses int `yaml:"goalStallPasses"`
	// ProgressDigestSeconds is the least time between two run.progress
	// summaries of one run in the event journal (E6, #1275): a busy loop emits
	// one summary per interval, never one per tool call. Default 30; Load
	// rejects values < 1 (the progress consumer needs the stream).
	ProgressDigestSeconds int `yaml:"progressDigestSeconds"`
	// Follow tunes follows (#1246, Discussion #1229).
	Follow FollowConfig `yaml:"follow"`
	// Health tunes the run-health view (#1351); live-reloadable.
	Health HealthConfig `yaml:"health"`
	// Headroom tunes the cached-only quota-headroom block and task_new profile: auto (#1430).
	Headroom HeadroomConfig `yaml:"headroom"`
	// HostWatch tunes host telemetry sampling and pressure thresholds (#1458).
	HostWatch HostWatchConfig `yaml:"hostWatch"`
	// Memory tunes the scoped agent memory (#1293). Read at daemon start.
	Memory MemoryConfig `yaml:"memory"`
}

// MemoryConfig is orchestration.memory (#1293).
type MemoryConfig struct {
	// ReadBudgetTokens caps the memory a new chat's first prompt carries,
	// in estimated tokens (4 bytes each). Default 1000; 0 turns the read
	// off; Load rejects negatives.
	ReadBudgetTokens int `yaml:"readBudgetTokens"`
	// Approve lists the entry kinds an agent's write must wait on the
	// Human's approval for (fact, preference, decision, open_question).
	// Default [decision]; [] lets every agent write in at once.
	Approve []string `yaml:"approve"`
}

// DefaultMemory returns the built-in memory settings (#1293).
func DefaultMemory() MemoryConfig {
	return MemoryConfig{ReadBudgetTokens: 1000, Approve: []string{"decision"}}
}

// HostWatchConfig is orchestration.hostWatch (#1458, #1451).
type HostWatchConfig struct {
	// Seconds is the host telemetry sampling cadence in seconds.
	// Default 30; Load rejects values < 5.
	Seconds int `yaml:"seconds"`
	// Load1Multiplier flags CPU load pressure when load1 > Load1Multiplier * logicalCPU.
	// Default 2; Load rejects negative values.
	Load1Multiplier float64 `yaml:"load1Multiplier"`
	// SustainedSamples is the number of consecutive samples required before pressure triggers.
	// Default 2; Load rejects values < 1.
	SustainedSamples int `yaml:"sustainedSamples"`
	// FreeSpaceMinGB flags free-space pressure when a workspace volume has less than this many GB free.
	// Default 10; Load rejects negative values.
	FreeSpaceMinGB float64 `yaml:"freeSpaceMinGB"`
	// FreeSpaceMinPct flags free-space pressure when a workspace volume has less than this percent free (0..100).
	// Default 5; Load rejects values < 0 or > 100.
	FreeSpaceMinPct float64 `yaml:"freeSpaceMinPct"`
	// DiskTPSMax flags disk I/O pressure above this sustained transfers-per-second threshold (0 = platform default/off).
	// Default 0; Load rejects negative values.
	DiskTPSMax float64 `yaml:"diskTpsMax"`
}

// DefaultHostWatch returns the built-in host telemetry settings (#1458, #1451).
func DefaultHostWatch() HostWatchConfig {
	return HostWatchConfig{
		Seconds:          30,
		Load1Multiplier:  2,
		SustainedSamples: 2,
		FreeSpaceMinGB:   10,
		FreeSpaceMinPct:  5,
		DiskTPSMax:       0,
	}
}

// HeadroomConfig is orchestration.headroom (#1430).
type HeadroomConfig struct {
	// Scope controls which seats receive the quota-headroom block:
	// "supervisor" (default, Human decision on #1430) or "all" (every coordinator seat).
	Scope string `yaml:"scope"`
	// StaleMinutes is the age past which cached plan-window usage is labelled "stale, ".
	// Default 15 (Human decision on #1430); Load rejects values < 1.
	StaleMinutes int `yaml:"staleMinutes"`
	// PreferenceOrder is an optional ordered list of profile names for task_new profile: auto.
	// When empty, the caller seat's childProfileIds order applies.
	PreferenceOrder []string `yaml:"preferenceOrder"`
}

// DefaultHeadroom returns the built-in quota-headroom settings (#1430).
func DefaultHeadroom() HeadroomConfig {
	return HeadroomConfig{Scope: "supervisor", StaleMinutes: 15}
}

// HealthConfig is orchestration.health: the thresholds behind the verdicts of
// `smind run health`, the run.health RPC and the run_health MCP tool. All
// values are minutes; Load rejects values < 1.
type HealthConfig struct {
	// StaleMinutes is how long a running run may go without an event before
	// it is STALE. Default 15.
	StaleMinutes int `yaml:"staleMinutes"`
	// OverdueSMinutes, OverdueMMinutes and OverdueLMinutes are the wall age
	// past which a run of a size S, M or L task is OVERDUE (defaults 120, 240,
	// 480). An unscored task uses the M threshold and XL uses the L one.
	OverdueSMinutes int `yaml:"overdueSMinutes"`
	OverdueMMinutes int `yaml:"overdueMMinutes"`
	OverdueLMinutes int `yaml:"overdueLMinutes"`
	// OverdueValidatorMinutes is the OVERDUE age of a validator run. Default 45.
	OverdueValidatorMinutes int `yaml:"overdueValidatorMinutes"`
}

// DefaultHealth returns the built-in run-health thresholds.
func DefaultHealth() HealthConfig {
	return HealthConfig{StaleMinutes: 15, OverdueSMinutes: 120, OverdueMMinutes: 240, OverdueLMinutes: 480, OverdueValidatorMinutes: 45}
}

// FollowConfig is orchestration.follow.
type FollowConfig struct {
	// PendingLimitMinutes is how long a follow whose target still has queued
	// work or busy children stays silent before its notice goes anyway.
	// Default 30; Load rejects values < 1.
	PendingLimitMinutes int `yaml:"pendingLimitMinutes"`
	// OnSend turns the per-send follow on or off: a non-parent agent send (a
	// #1203 grant send included) follows its run. The standing parent follow
	// is always on. Default true.
	OnSend bool `yaml:"onSend"`
}

// Default returns the built-in defaults.
func Default() Config {
	return Config{
		Server:        ServerConfig{Port: 4648},
		Orchestration: OrchestrationConfig{MaxDepth: 0, MaxConcurrentRunsPerTree: 0, NotifyParent: true, NotifyDebounceSeconds: 20, StallAlertMinutes: 15, NoProgressMinutes: 20, ProgressDigestSeconds: 30, GoalDigestTime: DefaultGoalDigestTime, GoalShareRunSlots: DefaultGoalShareRunSlots, GoalStallPasses: DefaultGoalStallPasses, Follow: FollowConfig{PendingLimitMinutes: 30, OnSend: true}, Health: DefaultHealth(), Headroom: DefaultHeadroom(), HostWatch: DefaultHostWatch(), Memory: DefaultMemory()},
		Worktrees: WorktreesConfig{
			SetupTimeoutSeconds:    600,
			TeardownTimeoutSeconds: 120,
		},
		AccountUsage: AccountUsageConfig{
			Enabled:             true,
			TTLSeconds:          MinAccountUsageTTLSeconds,
			Routing:             true,
			ExhaustThresholdPct: 100,
			Passive:             true,
		},
		Relay:       RelayConfig{LegacyDevices: false, MaxDevices: DefaultRelayMaxDevices},
		Push:        PushConfig{Enabled: true},
		Learning:    DefaultLearning(),
		Automations: AutomationsConfig{MaxBudgetUSD: DefaultMaxAutomationBudgetUSD},
		Validation:  ValidationConfig{MaxBudgetUsd: 5, DefaultBudgetUsd: 1.5, Profiles: []string{"validator"}},
		Fleet:       DefaultFleet(),
		Log:         LogConfig{MaxSizeMB: DefaultLogMaxSizeMB, MaxFiles: DefaultLogMaxFiles},
		Logging:     LoggingConfig{Requests: true},
		Events:      EventsConfig{RetentionDays: DefaultEventsRetentionDays, MaxRows: DefaultEventsMaxRows},
		Permissions: PermissionsConfig{OnAskTimeout: OnAskTimeoutHold, HeldAskPolicy: "escalate", HeldAskMinutes: 10},
		Chat:        ChatConfig{CompactKeepTurns: DefaultChatCompactKeepTurns, CompactBudget: DefaultChatCompactBudget, SwitchBudget: DefaultChatSwitchBudget},
		Runs:        RunsConfig{HistoryBudgetMB: DefaultRunHistoryBudgetMB, HistoryRetentionDays: DefaultRunHistoryRetentionDays, RebuildCacheMB: DefaultRunRebuildCacheMB},
		Tracing:     TracingConfig{RetentionDays: DefaultTracingRetentionDays, MaxFiles: DefaultTracingMaxFiles},
		Knowledge:   DefaultKnowledge(),
	}
}

// Load reads the config file, falling back to defaults for missing keys.
// A missing file is not an error.
func Load() (Config, error) {
	return LoadFile(Path())
}

// LoadFile reads the config at path like Load does. `smind service` uses it
// to read the config of the user the service runs as, which is not always the
// user running the command.
func LoadFile(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		// The environment still applies: a container's SMIND_LISTEN and
		// SMIND_PASSWORD must not vanish because the file cannot be read.
		applyEnv(&cfg)
		// Fail closed: an unreadable config.yaml may hold learning.enabled:
		// false, so it must not leave the default (on) in effect.
		cfg.Learning.Enabled = false
		cfg.Browser.Disabled = true
		return cfg, fmt.Errorf("read config: %w", err)
	}
	if err == nil {
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			// Same for a typo in the file.
			applyEnv(&cfg)
			// Fail closed, as for an unreadable file: a typo must not
			// switch learning on.
			cfg.Learning.Enabled = false
			cfg.Browser.Disabled = true
			return cfg, fmt.Errorf("parse config %s: %w", path, err)
		}
	}
	applyEnv(&cfg)
	if err := validateServer(cfg.Server); err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	if err := cfg.Auth.Validate(); err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if _, err := cfg.Worktrees.ResolveRoot(); err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	if _, _, _, err := cfg.Worktrees.Ports.PortRange(); err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	if n := cfg.Orchestration.MaxDepth; n < 0 {
		return cfg, fmt.Errorf("config %s: orchestration.maxDepth must be >= 0 (0 = no limit), got %d", path, n)
	}
	if n := cfg.Orchestration.MaxConcurrentRunsPerTree; n < 0 {
		return cfg, fmt.Errorf("config %s: orchestration.maxConcurrentRunsPerTree must be >= 0 (0 = no limit), got %d", path, n)
	}
	if n := cfg.Orchestration.NotifyDebounceSeconds; n < 0 {
		return cfg, fmt.Errorf("config %s: orchestration.notifyDebounceSeconds must be >= 0, got %d", path, n)
	}
	if n := cfg.Orchestration.Follow.PendingLimitMinutes; n < 1 {
		return cfg, fmt.Errorf("config %s: orchestration.follow.pendingLimitMinutes must be >= 1, got %d", path, n)
	}
	if n := cfg.Orchestration.StallAlertMinutes; n < 0 {
		return cfg, fmt.Errorf("config %s: orchestration.stallAlertMinutes must be >= 0, got %d", path, n)
	}
	if f := cfg.Orchestration.RouteConfidenceFloor; !(f >= 0 && f <= 1) {
		return cfg, fmt.Errorf("config %s: orchestration.routeConfidenceFloor must be between 0 and 1, got %v", path, f)
	}
	if cfg.Orchestration.LoopRepeats < 0 || cfg.Orchestration.LoopWindow < 0 || cfg.Orchestration.MaxParentChildExchanges < 0 {
		return cfg, fmt.Errorf("config %s: orchestration.loopRepeats, loopWindow and maxParentChildExchanges must be >= 0", path)
	}
	if n := cfg.Orchestration.NoProgressMinutes; n < 0 {
		return cfg, fmt.Errorf("config %s: orchestration.noProgressMinutes must be >= 0, got %d", path, n)
	}
	if n := cfg.Orchestration.Memory.ReadBudgetTokens; n < 0 {
		return cfg, fmt.Errorf("config %s: orchestration.memory.readBudgetTokens must be >= 0, got %d", path, n)
	}
	if cfg.Knowledge.MaxFileBytes < 0 || cfg.Knowledge.ChunkLines < 0 || cfg.Knowledge.Embedding.TimeoutSeconds < 0 {
		return cfg, fmt.Errorf("config %s: knowledge.maxFileBytes, chunkLines and embedding.timeoutSeconds must be >= 0", path)
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Knowledge.Embedding.Provider)) {
	case "", "off", "none", "openai", "ollama", "openai-compatible":
	default:
		return cfg, fmt.Errorf("config %s: knowledge.embedding.provider: unknown provider %q (off, none, openai, ollama, openai-compatible)", path, cfg.Knowledge.Embedding.Provider)
	}
	for _, k := range cfg.Orchestration.Memory.Approve {
		switch k {
		case "fact", "preference", "decision", "open_question":
		default:
			return cfg, fmt.Errorf("config %s: orchestration.memory.approve: unknown kind %q (fact, preference, decision, open_question)", path, k)
		}
	}
	if n := cfg.Orchestration.GoalShareRunSlots; n < 0 {
		return cfg, fmt.Errorf("config %s: orchestration.goalShareRunSlots must be >= 0, got %d", path, n)
	}
	if v := cfg.Orchestration.GoalShareDailyUSD; v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return cfg, fmt.Errorf("config %s: orchestration.goalShareDailyUsd must be >= 0, got %v", path, v)
	}
	if n := cfg.Orchestration.GoalStallPasses; n < 0 || n > MaxGoalStallPasses {
		return cfg, fmt.Errorf("config %s: orchestration.goalStallPasses must be 0 to %d, got %d", path, MaxGoalStallPasses, n)
	}
	if _, err := ParseDigestTime(cfg.Orchestration.GoalDigestTime); err != nil {
		return cfg, fmt.Errorf("config %s: orchestration.goalDigestTime: %w", path, err)
	}
	if n := cfg.Orchestration.ProgressDigestSeconds; n < 1 {
		return cfg, fmt.Errorf("config %s: orchestration.progressDigestSeconds must be >= 1, got %d", path, n)
	}
	for key, n := range map[string]int{
		"staleMinutes": cfg.Orchestration.Health.StaleMinutes, "overdueSMinutes": cfg.Orchestration.Health.OverdueSMinutes,
		"overdueMMinutes": cfg.Orchestration.Health.OverdueMMinutes, "overdueLMinutes": cfg.Orchestration.Health.OverdueLMinutes,
		"overdueValidatorMinutes": cfg.Orchestration.Health.OverdueValidatorMinutes,
	} {
		if n < 1 {
			return cfg, fmt.Errorf("config %s: orchestration.health.%s must be >= 1, got %d", path, key, n)
		}
	}
	switch cfg.Orchestration.Headroom.Scope {
	case "", "supervisor", "all":
	default:
		return cfg, fmt.Errorf("config %s: orchestration.headroom.scope must be \"supervisor\" or \"all\", got %q", path, cfg.Orchestration.Headroom.Scope)
	}
	if n := cfg.Orchestration.Headroom.StaleMinutes; n < 1 {
		return cfg, fmt.Errorf("config %s: orchestration.headroom.staleMinutes must be >= 1, got %d", path, n)
	}
	if n := cfg.Orchestration.HostWatch.Seconds; n < 5 {
		return cfg, fmt.Errorf("config %s: orchestration.hostWatch.seconds must be >= 5, got %d", path, n)
	}
	if v := cfg.Orchestration.HostWatch.Load1Multiplier; v < 0 {
		return cfg, fmt.Errorf("config %s: orchestration.hostWatch.load1Multiplier must be >= 0, got %g", path, v)
	}
	if n := cfg.Orchestration.HostWatch.SustainedSamples; n < 1 {
		return cfg, fmt.Errorf("config %s: orchestration.hostWatch.sustainedSamples must be >= 1, got %d", path, n)
	}
	if v := cfg.Orchestration.HostWatch.FreeSpaceMinGB; v < 0 {
		return cfg, fmt.Errorf("config %s: orchestration.hostWatch.freeSpaceMinGB must be >= 0, got %g", path, v)
	}
	if v := cfg.Orchestration.HostWatch.FreeSpaceMinPct; v < 0 || v > 100 {
		return cfg, fmt.Errorf("config %s: orchestration.hostWatch.freeSpaceMinPct must be between 0 and 100, got %g", path, v)
	}
	if v := cfg.Orchestration.HostWatch.DiskTPSMax; v < 0 {
		return cfg, fmt.Errorf("config %s: orchestration.hostWatch.diskTpsMax must be >= 0, got %g", path, v)
	}
	if ttl := cfg.AccountUsage.TTLSeconds; ttl < MinAccountUsageTTLSeconds {
		return cfg, fmt.Errorf("config %s: accountUsage.ttlSeconds must be >= %d, got %d", path, MinAccountUsageTTLSeconds, ttl)
	}
	if p := cfg.AccountUsage.ExhaustThresholdPct; p < 1 || p > 100 {
		return cfg, fmt.Errorf("config %s: accountUsage.exhaustThresholdPct must be between 1 and 100, got %d", path, p)
	}
	if n := cfg.Relay.MaxDevices; n < 1 {
		return cfg, fmt.Errorf("config %s: relay.maxDevices must be >= 1, got %d", path, n)
	}
	if v := cfg.Automations.MaxBudgetUSD; v <= 0 {
		return cfg, fmt.Errorf("config %s: automations.maxBudgetUsd must be > 0, got %g", path, v)
	}
	if n := cfg.Log.MaxSizeMB; n < 1 {
		return cfg, fmt.Errorf("config %s: log.maxSizeMB must be >= 1, got %d", path, n)
	}
	if n := cfg.Log.MaxFiles; n < 1 {
		return cfg, fmt.Errorf("config %s: log.maxFiles must be >= 1, got %d", path, n)
	}
	if n := cfg.Events.RetentionDays; n < 1 {
		return cfg, fmt.Errorf("config %s: events.retentionDays must be >= 1, got %d", path, n)
	}
	if n := cfg.Events.MaxRows; n < 100 {
		return cfg, fmt.Errorf("config %s: events.maxRows must be >= 100, got %d", path, n)
	}
	if cfg.Permissions.HeldAskPolicy == "" {
		cfg.Permissions.HeldAskPolicy = "escalate"
	}
	if cfg.Permissions.HeldAskPolicy != "escalate" {
		return cfg, fmt.Errorf("config %s: permissions.heldAskPolicy only supports \"escalate\"", path)
	}
	if cfg.Permissions.HeldAskMinutes < 1 {
		return cfg, fmt.Errorf("config %s: permissions.heldAskMinutes must be positive", path)
	}
	switch cfg.Permissions.OnAskTimeout {
	case OnAskTimeoutHold, OnAskTimeoutDeny:
	case "":
		cfg.Permissions.OnAskTimeout = OnAskTimeoutHold
	default:
		return cfg, fmt.Errorf("config %s: permissions.onAskTimeout must be \"hold\" or \"deny\", got %q", path, cfg.Permissions.OnAskTimeout)
	}
	if n := cfg.Chat.CompactKeepTurns; n < 1 {
		return cfg, fmt.Errorf("config %s: chat.compactKeepTurns must be >= 1, got %d", path, n)
	}
	if n := cfg.Chat.CompactBudget; n < 500 {
		return cfg, fmt.Errorf("config %s: chat.compactBudget must be >= 500, got %d", path, n)
	}
	if n := cfg.Chat.SwitchBudget; n < 500 {
		return cfg, fmt.Errorf("config %s: chat.switchBudget must be >= 500, got %d", path, n)
	}
	if n := cfg.Runs.HistoryBudgetMB; n < 1 {
		return cfg, fmt.Errorf("config %s: runs.historyBudgetMB must be >= 1, got %d", path, n)
	}
	if n := cfg.Runs.HistoryRetentionDays; n < 0 {
		return cfg, fmt.Errorf("config %s: runs.historyRetentionDays must be >= 0 (0 keeps history forever), got %d", path, n)
	}
	if n := cfg.Runs.RebuildCacheMB; n < 0 {
		return cfg, fmt.Errorf("config %s: runs.rebuildCacheMB must be >= 0 (0 turns the cache off), got %d", path, n)
	}
	for _, c := range []struct {
		key string
		v   *string
	}{{"runs.memoryMax", &cfg.Runs.MemoryMax}, {"runs.swapMax", &cfg.Runs.SwapMax}} {
		*c.v = strings.TrimSpace(*c.v)
		if *c.v == "" {
			continue
		}
		if !memscope.ValidSize(*c.v) {
			return cfg, fmt.Errorf("config %s: %s must be a size like 4G or 512M, a percentage like 50%%, or infinity; got %q", path, c.key, *c.v)
		}
		*c.v = memscope.NormalizeSize(*c.v)
	}
	if n := cfg.Tracing.RetentionDays; n < 0 {
		return cfg, fmt.Errorf("config %s: tracing.retentionDays must be >= 0 (0 keeps traces forever), got %d", path, n)
	}
	if n := cfg.Tracing.MaxFiles; n < 0 {
		return cfg, fmt.Errorf("config %s: tracing.maxFiles must be >= 0 (0 means no count cap), got %d", path, n)
	}
	if ep := strings.TrimSpace(cfg.Tracing.OTLPEndpoint); ep != "" {
		u, err := url.Parse(ep)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return cfg, fmt.Errorf("config %s: tracing.otlpEndpoint must be an http(s) URL, got %q", path, cfg.Tracing.OTLPEndpoint)
		}
	}
	if mt := cfg.Agents.GLM.MaxTurns; mt != nil && (*mt < 1 || *mt > MaxGLMTurns) {
		return cfg, fmt.Errorf("config %s: agents.glm.maxTurns must be between 1 and %d, got %d", path, MaxGLMTurns, *mt)
	}
	if err := validateProviders(path, cfg.Providers); err != nil {
		return cfg, err
	}
	if err := cfg.Learning.Validate(); err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	if err := cfg.Steward.Validate(); err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	if err := cfg.Validation.Validate(); err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	if err := cfg.Fleet.Validate(); err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	return cfg, nil
}

// applyEnv applies every env override over the file. It runs on every exit
// path of LoadFile (missing, unreadable or malformed file included): a
// container's kill switch must not vanish because there is no config.yaml.
func applyEnv(cfg *Config) {
	applyServerEnv(&cfg.Server)
	if v := strings.TrimSpace(os.Getenv(EnvInstanceID)); v != "" {
		cfg.Instance.ID = v
	}
	if v := strings.TrimSpace(os.Getenv(EnvPush)); v != "" {
		switch strings.ToLower(v) {
		case "0", "false", "off", "no", "n", "f", "disabled":
			cfg.Push.Enabled = false
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvExpoAccessToken)); v != "" {
		cfg.Push.ExpoAccessToken = v
	}
	if v := strings.TrimSpace(os.Getenv(EnvBrowserDisabled)); v != "" {
		// A kill switch: any value that is not an explicit "no" turns it ON, so a
		// typo ("disabled", "ture", "2") can never leave the browser running.
		switch strings.ToLower(v) {
		case "0", "false", "off", "no", "n", "f":
		default:
			cfg.Browser.Disabled = true
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvPprof)); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "on", "yes", "y", "t", "enabled":
			cfg.Debug.Pprof = true
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvRunHistoryBudgetMB)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Runs.HistoryBudgetMB = n
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvRunHistoryRetentionDays)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.Runs.HistoryRetentionDays = n
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvRunRebuildCacheMB)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.Runs.RebuildCacheMB = n
		}
	}
	if v := strings.TrimSpace(os.Getenv(EnvLearning)); v != "" {
		switch strings.ToLower(v) {
		case "0", "false", "off", "no", "n", "f", "disabled":
			cfg.Learning.Enabled = false
		}
	}
}

// applyServerEnv applies SMIND_LISTEN, SMIND_HOSTNAMES and SMIND_PASSWORD over
// the file (ADR-0031 D8: containers configure the daemon through env).
func applyServerEnv(s *ServerConfig) {
	if v := strings.TrimSpace(os.Getenv(EnvListen)); v != "" {
		s.Listen = v
	}
	if v := os.Getenv(EnvHostnames); strings.TrimSpace(v) != "" {
		s.Hostnames = nil
		for _, h := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
			s.Hostnames = append(s.Hostnames, strings.ToLower(h))
		}
	}
	if v := os.Getenv(EnvPassword); v != "" {
		s.PasswordPlain = v
	}
}
