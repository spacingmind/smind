package acp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

// protocolVersion is the ACP wire protocol version this client speaks,
// negotiated during initialize. See
// refs/agent-client-protocol/schema/v1/schema.json's ProtocolVersion: v1
// agents expect the integer 1 here, not a schema/package version.
const protocolVersion = 1

// closeTimeout bounds how long Close waits for the agent to exit after its
// stdin is closed before force-killing the subprocess.
const closeTimeout = 5 * time.Second

// ContentBlock is a single item of displayable content, per ACP's
// ContentBlock. Only the "text" variant is populated by this package: it's
// the only content type Prompt sends and the only one this package's
// SessionUpdate.Text helper understands. Other variants (image, audio,
// resource, resource_link) round-trip through SessionUpdate.Raw instead of
// getting dedicated fields, since nothing in this package's scope produces
// or consumes them.
type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	// Data and MimeType carry an "image" block (base64 payload).
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// SessionUpdate is a client-side view of an ACP SessionUpdate notification
// payload. It decodes the fields common to the streaming-text and tool-call
// variants (the ones this package's scope cares about); Raw preserves the
// full JSON of the update for callers that need a variant's other fields
// (plan, available commands, mode/config changes, etc).
type SessionUpdate struct {
	Type       string          `json:"sessionUpdate"`
	Content    json.RawMessage `json:"content,omitempty"`
	MessageID  string          `json:"messageId,omitempty"`
	ToolCallID string          `json:"toolCallId,omitempty"`
	Title      string          `json:"title,omitempty"`
	Kind       string          `json:"kind,omitempty"`
	Status     string          `json:"status,omitempty"`
	// RawInput is a tool_call/tool_call_update's rawInput field: the
	// tool's arguments, in whatever shape the agent reported them. Absent
	// (nil) for every other update Type, and for a SessionUpdateToolCallUpdate
	// that doesn't repeat it -- ACP's tool_call_update only carries changed
	// fields (see ACP's ToolCallUpdate schema), so its absence means
	// "unchanged", not "cleared".
	RawInput json.RawMessage `json:"rawInput,omitempty"`
	Raw      json.RawMessage `json:"-"`
}

// SessionUpdate.Type values, per ACP's SessionUpdate discriminator.
const (
	SessionUpdateUserMessageChunk  = "user_message_chunk"
	SessionUpdateAgentMessageChunk = "agent_message_chunk"
	SessionUpdateAgentThoughtChunk = "agent_thought_chunk"
	SessionUpdateToolCall          = "tool_call"
	SessionUpdateToolCallUpdate    = "tool_call_update"
	SessionUpdatePlan              = "plan"
	// SessionUpdateCurrentModeUpdate is the agent reporting its own
	// session mode changed (ACP's CurrentModeUpdate, field currentModeId)
	// -- e.g. leaving plan mode by itself. The Client tracks it (see
	// SessionModes) before forwarding it like any other update.
	SessionUpdateCurrentModeUpdate = "current_mode_update"
	// SessionUpdateAvailableCommandsUpdate is the agent advertising its
	// available slash commands for a session.
	SessionUpdateAvailableCommandsUpdate = "available_commands_update"
)

// Text returns the text payload of a streaming chunk update (user message,
// agent message, or agent thought), and false for any other update type or
// for a chunk whose content isn't a text block.
func (u SessionUpdate) Text() (string, bool) {
	switch u.Type {
	case SessionUpdateUserMessageChunk, SessionUpdateAgentMessageChunk, SessionUpdateAgentThoughtChunk:
	default:
		return "", false
	}
	var block ContentBlock
	if err := json.Unmarshal(u.Content, &block); err != nil || block.Type != "text" {
		return "", false
	}
	return block.Text, true
}

// IsToolCall reports whether u is a tool_call or tool_call_update update --
// the two ACP variants a caller translates into a taskrunner.EventTypeToolCall.
func (u SessionUpdate) IsToolCall() bool {
	return u.Type == SessionUpdateToolCall || u.Type == SessionUpdateToolCallUpdate
}

type sessionNotificationParams struct {
	SessionID string          `json:"sessionId"`
	Update    json.RawMessage `json:"update"`
}

type clientCapabilities struct {
	FS fileSystemCapabilities `json:"fs"`
	// Elicitation is declared only when an ElicitationPolicy is installed
	// (WithElicitation); the form mode only, never url (ADR-0055).
	Elicitation *elicitationCapabilities `json:"elicitation,omitempty"`
}

type fileSystemCapabilities struct {
	ReadTextFile  bool `json:"readTextFile"`
	WriteTextFile bool `json:"writeTextFile"`
}

type initializeParams struct {
	ProtocolVersion    int                `json:"protocolVersion"`
	ClientCapabilities clientCapabilities `json:"clientCapabilities"`
}

type initializeResult struct {
	ProtocolVersion   int             `json:"protocolVersion"`
	AgentCapabilities json.RawMessage `json:"agentCapabilities"`
}

type newSessionParams struct {
	Cwd        string `json:"cwd"`
	McpServers []any  `json:"mcpServers"`
}

type newSessionResult struct {
	SessionID     string            `json:"sessionId"`
	ConfigOptions []ConfigOption    `json:"configOptions"`
	Modes         *SessionModeState `json:"modes"`
}

// SessionModeState mirrors ACP's SessionModeState: the session modes an
// agent advertises in a session/new (or session/load/resume) response --
// the agent's own permission/behavior modes (e.g. GLM's
// default/accept_edits/bypass_permissions), switched with session/set_mode
// (see SetSessionMode). ADR-0019 surfaces these verbatim as the provider's
// permission mode catalog.
type SessionModeState struct {
	CurrentModeID  string        `json:"currentModeId"`
	AvailableModes []SessionMode `json:"availableModes"`
}

// SessionMode is one entry of SessionModeState.AvailableModes.
type SessionMode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type setSessionModeParams struct {
	SessionID string `json:"sessionId"`
	ModeID    string `json:"modeId"`
}

// loadSessionParams is ACP's LoadSessionRequest: session/load requires
// sessionId, cwd, and mcpServers all present (some agents reject the call
// if mcpServers is omitted even when empty -- see
// refs/paseo/packages/server/src/server/agent/providers/acp-agent.ts's
// initializeResumedSession doc comment).
type loadSessionParams struct {
	SessionID  string `json:"sessionId"`
	Cwd        string `json:"cwd"`
	McpServers []any  `json:"mcpServers"`
}

// resumeSessionParams is ACP's ResumeSessionRequest (session/resume): same
// required fields as loadSessionParams.
type resumeSessionParams struct {
	SessionID  string `json:"sessionId"`
	Cwd        string `json:"cwd"`
	McpServers []any  `json:"mcpServers"`
}

// resumeResult is the shared shape of LoadSessionResponse and
// ResumeSessionResponse: unlike NewSessionResponse, neither echoes
// sessionId back (the caller already supplied it), but both carry the same
// configOptions field this package surfaces.
type resumeResult struct {
	ConfigOptions []ConfigOption    `json:"configOptions"`
	Modes         *SessionModeState `json:"modes"`
}

// agentCapabilityFlags decodes just the two AgentCapabilities fields this
// package's resume logic needs out of Client.AgentCapabilities's raw JSON:
// whether session/load is supported at all, and whether
// sessionCapabilities.resume is. See ACP's schema (agentCapabilities in
// InitializeResponse) for the full shape; SessionCapabilities.Resume is
// only used for a non-nil check -- when present it's always an empty
// object ({}), never carrying fields this package needs to read.
type agentCapabilityFlags struct {
	LoadSession         bool `json:"loadSession"`
	SessionCapabilities struct {
		Resume json.RawMessage `json:"resume"`
	} `json:"sessionCapabilities"`
	// Mcp is the v2 capabilities shape's top-level "mcp" key, when present
	// (each transport is an object there: {} = supported, absent/null/
	// false = not -- see SupportsMcpStdio). McpCapabilities is the v1
	// shape; stdio needs no v1 key at all because ACP v1 makes stdio
	// support mandatory for every agent.
	Mcp             json.RawMessage `json:"mcp"`
	McpCapabilities struct {
		HTTP json.RawMessage `json:"http"`
		SSE  json.RawMessage `json:"sse"`
	} `json:"mcpCapabilities"`
	PromptCapabilities struct {
		Image json.RawMessage `json:"image"`
	} `json:"promptCapabilities"`
}

// truthy reports whether a capability's raw JSON value means "supported":
// non-empty, not JSON null, and not boolean false. Covers both the v1
// boolean form ("true") and the v2 object form ("{}").
func truthy(raw json.RawMessage) bool {
	s := string(raw)
	return len(raw) > 0 && s != "null" && s != "false"
}

// capabilityFlags decodes c.AgentCapabilities, ignoring a decode error (an
// agent that sent malformed or absent capabilities is treated the same as
// one that advertised none of them -- the safe default of "cannot resume,
// start fresh").
func (c *Client) capabilityFlags() agentCapabilityFlags {
	var flags agentCapabilityFlags
	_ = json.Unmarshal(c.AgentCapabilities, &flags)
	return flags
}

// SupportsLoadSession reports whether the connected agent advertised the
// loadSession capability during Initialize -- session/load resumes a
// session with its full conversation history replayed back as
// session/update notifications.
func (c *Client) SupportsLoadSession() bool {
	return c.capabilityFlags().LoadSession
}

// SupportsResumeSession reports whether the connected agent advertised the
// sessionCapabilities.resume capability during Initialize -- session/resume
// resumes a session without replaying its history.
func (c *Client) SupportsResumeSession() bool {
	return c.capabilityFlags().SessionCapabilities.Resume != nil
}

// SupportsImagePrompt reports whether the agent advertised
// promptCapabilities.image at Initialize, i.e. it accepts image content
// blocks in session/prompt. Missing or malformed => false.
func (c *Client) SupportsImagePrompt() bool {
	return truthy(c.capabilityFlags().PromptCapabilities.Image)
}

// SupportsMcpStdio reports whether the connected agent can take
// stdio-transport MCP servers in a session's mcpServers (ADR-0018
// "Capability checks"). A v2 agent (top-level "mcp" capabilities key)
// must advertise mcp.stdio as an object; a v1 agent supports stdio
// unconditionally -- ACP v1 makes stdio mandatory -- so it's true even
// with no mcpCapabilities key at all. Malformed capabilities decode to
// the v1 baseline. WithoutMcpServers overrides all of that: no transport
// is ever reported supported.
func (c *Client) SupportsMcpStdio() bool {
	if c.noMCP {
		return false
	}
	f := c.capabilityFlags()
	if len(f.Mcp) > 0 {
		var mcp struct {
			Stdio json.RawMessage `json:"stdio"`
		}
		_ = json.Unmarshal(f.Mcp, &mcp)
		return truthy(mcp.Stdio)
	}
	return true
}

// SupportsMcpHttp reports whether the connected agent can take
// http-transport MCP servers: v2's mcp.http object, or v1's
// mcpCapabilities.http boolean. Missing or malformed => false.
func (c *Client) SupportsMcpHttp() bool {
	if c.noMCP {
		return false
	}
	f := c.capabilityFlags()
	if len(f.Mcp) > 0 {
		var mcp struct {
			HTTP json.RawMessage `json:"http"`
		}
		_ = json.Unmarshal(f.Mcp, &mcp)
		return truthy(mcp.HTTP)
	}
	return truthy(f.McpCapabilities.HTTP)
}

// SupportsMcpSSE reports whether the connected agent can take
// sse-transport MCP servers: v2's mcp.sse object, or v1's
// mcpCapabilities.sse boolean. Missing or malformed => false.
func (c *Client) SupportsMcpSSE() bool {
	if c.noMCP {
		return false
	}
	f := c.capabilityFlags()
	if len(f.Mcp) > 0 {
		var mcp struct {
			SSE json.RawMessage `json:"sse"`
		}
		_ = json.Unmarshal(f.Mcp, &mcp)
		return truthy(mcp.SSE)
	}
	return truthy(f.McpCapabilities.SSE)
}

// ConfigOption mirrors ACP v2's SessionConfigOption: one entry of the
// configOptions list a session/new response may carry. CurrentValue holds
// the flattened kind's currentValue (a value id for select options, a bool
// for boolean options) keyed by Type. Options additionally captures a
// "select"-kind option's own SessionConfigSelect.options -- its enumerated
// list of choices (id + human-readable label), flattened onto this same
// JSON object per ACP's schema (agent-client-protocol-schema's v2
// SessionConfigOption/SessionConfigKind/SessionConfigSelect) -- so a
// client can build a real dropdown of an agent's own named choices (e.g.
// GLM's thinking-level tiers) instead of a bare text field. Always empty
// for a "boolean"-kind option, which has no choice list at all.
type ConfigOption struct {
	ConfigID     string               `json:"configId"`
	Name         string               `json:"name"`
	Description  string               `json:"description,omitempty"`
	Category     string               `json:"category,omitempty"`
	Type         string               `json:"type"`
	CurrentValue json.RawMessage      `json:"currentValue,omitempty"`
	Options      []ConfigSelectOption `json:"options,omitempty"`
}

// UnmarshalJSON accepts the option's identifier under either spelling: the
// ACP schema calls it "id" (OpenCode, and the agents that follow the stable
// schema), earlier drafts "configId" (Claude's and Codex's adapters, our fake
// agent). Without this an agent using "id" advertises options smind could
// list but never set (session/set_config_option went out with an empty
// configId). The wire shape smind sends is unchanged.
func (o *ConfigOption) UnmarshalJSON(b []byte) error {
	type plain ConfigOption
	aux := struct {
		plain
		ID string `json:"id"`
	}{}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	*o = ConfigOption(aux.plain)
	if o.ConfigID == "" {
		o.ConfigID = aux.ID
	}
	return nil
}

// ConfigSelectOption is one selectable choice of a "select"-kind
// ConfigOption -- ACP's SessionConfigSelectOption (value/name/optional
// description).
type ConfigSelectOption struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// setConfigOptionParams is the wire shape of ACP v2's
// SetSessionConfigOptionRequest: sessionId, configId, and a flattened
// SessionConfigOptionValue (type discriminator + value). This package
// only sends type "id" values -- the option kind every config option
// smind surfaces so far (e.g. GLM's thinking level) uses.
type setConfigOptionParams struct {
	SessionID string `json:"sessionId"`
	ConfigID  string `json:"configId"`
	Type      string `json:"type"`
	Value     string `json:"value"`
}

type setConfigOptionResult struct {
	ConfigOptions []ConfigOption `json:"configOptions"`
}

type promptParams struct {
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
}

type promptResult struct {
	StopReason string       `json:"stopReason"`
	Usage      *PromptUsage `json:"usage"`
}

// PromptUsage is PromptResponse.usage (ACP's unstable end-of-turn token
// usage). The counters are cumulative for the session, not per turn. Every
// field is a pointer so a field the agent left out stays nil.
type PromptUsage struct {
	InputTokens       *int64 `json:"inputTokens"`
	OutputTokens      *int64 `json:"outputTokens"`
	ThoughtTokens     *int64 `json:"thoughtTokens"`
	CachedReadTokens  *int64 `json:"cachedReadTokens"`
	CachedWriteTokens *int64 `json:"cachedWriteTokens"`
	TotalTokens       *int64 `json:"totalTokens"`
}

// SessionUpdateUsageUpdate is the agent reporting context used/size and
// optionally cumulative session cost (ACP's UsageUpdate).
const SessionUpdateUsageUpdate = "usage_update"

// UsageUpdate is a usage_update session notification's payload. Used and
// Size are the context window's current fill and total; Cost, if present,
// is cumulative for the session.
type UsageUpdate struct {
	Used *int64 `json:"used"`
	Size *int64 `json:"size"`
	Cost *struct {
		Amount   *float64 `json:"amount"`
		Currency string   `json:"currency"`
	} `json:"cost"`
}

// ParseUsageUpdate decodes u as a usage_update, reporting false for any
// other update type or an undecodable payload.
func ParseUsageUpdate(u SessionUpdate) (UsageUpdate, bool) {
	var uu UsageUpdate
	if u.Type != SessionUpdateUsageUpdate || json.Unmarshal(u.Raw, &uu) != nil {
		return UsageUpdate{}, false
	}
	return uu, true
}

// Client is an ACP client: it spawns an agent subprocess, performs the
// initialize/session handshake, and drives prompt turns while answering the
// agent's filesystem and permission callbacks.
type Client struct {
	conn      *conn
	policy    PermissionPolicy
	logWriter io.Writer
	env       []string
	cleanEnv  bool
	dir       string

	mu              sync.Mutex
	sessionCwd      map[string]string
	sessionModes    map[string]SessionModeState
	updateSubs      map[string]*updateSub
	promptUsage     map[string]PromptUsage
	initialCommands map[string]chan struct{}
	updateNotify    map[string]chan struct{}
	// permissionTools holds only active tool inputs, scoped to a prompt and
	// keyed by session then toolCallId. Guarded by mu.
	permissionTools map[string]map[string]map[string]json.RawMessage

	// loadReplayQuietPeriod, when > 0, makes LoadSession and LoadSessionReplay
	// wait after session/load returns until that duration elapses with no new
	// session/update notifications for the session.
	loadReplayQuietPeriod time.Duration

	// instanceID identifies this agent process: unique per New.
	instanceID string

	// noMCP marks an agent that cannot take mcpServers at all: the
	// SupportsMcp* methods then report no transport support so callers
	// send none.
	noMCP bool

	// noFS marks a client that exposes no file system to the agent: no fs
	// capability is advertised and every fs/* request is refused, whatever
	// session it names (see WithoutFS).
	noFS bool

	// elicitation, when set (WithElicitation), is advertised at initialize and
	// decides every elicitation/create request (ADR-0055).
	elicitation ElicitationPolicy

	ProtocolVersion   int
	AgentCapabilities json.RawMessage
}

// Option configures a Client constructed via New.
type Option func(*Client)

// WithLogWriter captures the agent's stderr (agent-side logging, never
// parsed as protocol) to w. Defaults to io.Discard.
func WithLogWriter(w io.Writer) Option {
	return func(c *Client) { c.logWriter = w }
}

// WithEnv adds NAME=VALUE entries to the agent's environment, after the
// inherited one (last entry wins).
func WithEnv(env ...string) Option {
	return func(c *Client) { c.env = append(c.env, env...) }
}

// WithCleanEnv makes the agent get ONLY the WithEnv entries, not the
// daemon's environment.
func WithCleanEnv() Option {
	return func(c *Client) { c.cleanEnv = true }
}

// WithDir sets the agent process's working directory (default: the
// daemon's).
func WithDir(dir string) Option {
	return func(c *Client) { c.dir = dir }
}

// WithPermissionPolicy overrides the default PermissionPolicy. See
// AutoApprovePolicy for the default and why it was chosen.
func WithPermissionPolicy(p PermissionPolicy) Option {
	return func(c *Client) { c.policy = p }
}

// WithoutMcpServers declares that the agent cannot take mcpServers in its
// session RPCs. The client then reports no MCP transport support (see
// SupportsMcpStdio and friends), so callers send it none.
func WithoutMcpServers() Option {
	return func(c *Client) { c.noMCP = true }
}

// WithoutFS makes the client advertise NO fs capability at Initialize and refuse
// every fs/read_text_file and fs/write_text_file request unconditionally, so an
// agent that is only being asked for its history (session/load) can neither read
// nor write anything on this machine, whatever session id it names and whenever
// the session's cwd is registered.
func WithoutFS() Option {
	return func(c *Client) { c.noFS = true }
}

// WithLoadReplayQuietPeriod configures how long LoadSession and
// LoadSessionReplay wait after session/load responds for late session/update
// replay notifications to stop arriving.
func WithLoadReplayQuietPeriod(d time.Duration) Option {
	return func(c *Client) { c.loadReplayQuietPeriod = d }
}

// New spawns command[0] with command[1:] as arguments and wires up an ACP
// connection to it, registering this Client's fs/* and
// session/request_permission handlers. Call Initialize before anything
// else.
func New(command []string, opts ...Option) (*Client, error) {
	c := &Client{
		policy:          AutoApprovePolicy{},
		logWriter:       io.Discard,
		sessionCwd:      make(map[string]string),
		sessionModes:    make(map[string]SessionModeState),
		updateSubs:      make(map[string]*updateSub),
		promptUsage:     make(map[string]PromptUsage),
		initialCommands: make(map[string]chan struct{}),
		updateNotify:    make(map[string]chan struct{}),
		instanceID:      newInstanceID(),
	}
	for _, opt := range opts {
		opt(c)
	}

	conn, err := newConnEnvDir(command, c.logWriter, c.env, c.cleanEnv, c.dir)
	if err != nil {
		return nil, err
	}
	c.conn = conn

	conn.handleRequest("fs/read_text_file", c.handleReadTextFile)
	conn.handleRequest("fs/write_text_file", c.handleWriteTextFile)
	conn.handleRequest("session/request_permission", c.handleRequestPermission)
	conn.handleNotification("session/update", c.handleSessionUpdate)
	if c.elicitation != nil {
		conn.handleRequest("elicitation/create", c.handleElicitationCreate)
		conn.handleNotification("elicitation/complete", c.handleElicitationComplete)
	}

	return c, nil
}

// InstanceID identifies the agent process this Client spawned: unique per
// New, so two Clients never share one even for the same command. ACP says
// nothing about whether an agent's session-cumulative usage counters outlive
// its process, so callers that difference them (taskrunner) treat a change
// of InstanceID as a possible counter restart.
func (c *Client) InstanceID() string { return c.instanceID }

// PID is the process id of the agent this Client spawned (0 when it is not
// running). The daemon uses it as the root of the run's process tree.
func (c *Client) PID() int {
	if c.conn == nil || c.conn.cmd == nil || c.conn.cmd.Process == nil {
		return 0
	}
	return c.conn.cmd.Process.Pid
}

func newInstanceID() string {
	var b [8]byte
	_, _ = rand.Read(b[:]) // never fails (Go 1.24+ crashes instead)
	return hex.EncodeToString(b[:])
}

// Initialize performs the ACP initialize handshake, advertising fs
// read/write support (this package implements both callbacks) and no
// terminal support (out of scope). It stores the agent's negotiated
// protocol version and capabilities on the Client.
func (c *Client) Initialize(ctx context.Context) error {
	caps := clientCapabilities{FS: fileSystemCapabilities{ReadTextFile: !c.noFS, WriteTextFile: !c.noFS}}
	if c.elicitation != nil {
		caps.Elicitation = &elicitationCapabilities{}
	}
	raw, err := c.conn.call(ctx, "initialize", initializeParams{
		ProtocolVersion:    protocolVersion,
		ClientCapabilities: caps,
	})
	if err != nil {
		return fmt.Errorf("acp: initialize: %w", err)
	}

	var res initializeResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return fmt.Errorf("acp: initialize: decode response: %w", err)
	}
	c.ProtocolVersion = res.ProtocolVersion
	c.AgentCapabilities = res.AgentCapabilities
	return nil
}

// NewSession creates a new ACP session rooted at cwd (the task's worktree
// path), which also becomes the filesystem boundary that fs/read_text_file
// and fs/write_text_file requests for this session are validated against.
// It also returns the session's initial config options, if the agent sent
// any.
func (c *Client) NewSession(ctx context.Context, cwd string, mcpServers []any) (string, []ConfigOption, error) {
	raw, err := c.conn.call(ctx, "session/new", newSessionParams{Cwd: cwd, McpServers: nonNilMcpServers(mcpServers)})
	if err != nil {
		return "", nil, fmt.Errorf("acp: session/new: %w", err)
	}

	var res newSessionResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", nil, fmt.Errorf("acp: session/new: decode response: %w", err)
	}

	c.recordSession(res.SessionID, cwd, res.Modes)
	return res.SessionID, res.ConfigOptions, nil
}

// LoadSession resumes an existing session via ACP's session/load, for an
// agent that advertises the loadSession capability (see
// SupportsLoadSession). Unlike NewSession, the agent streams the session's
// entire prior conversation history back as session/update notifications
// before this call returns -- a caller wanting to observe that replay must
// have already registered its update subscriber (as Prompt does) before
// calling LoadSession; this package's own callers don't need the replay
// and let it go unsubscribed, which handleSessionUpdate silently drops
// (see its doc comment).
func (c *Client) LoadSession(ctx context.Context, sessionID, cwd string, mcpServers []any) ([]ConfigOption, error) {
	var notifyCh chan struct{}
	if c.loadReplayQuietPeriod > 0 {
		notifyCh = make(chan struct{}, 1)
		c.mu.Lock()
		c.updateNotify[sessionID] = notifyCh
		c.mu.Unlock()
		defer func() {
			c.mu.Lock()
			if c.updateNotify[sessionID] == notifyCh {
				delete(c.updateNotify, sessionID)
			}
			c.mu.Unlock()
		}()
	}

	raw, err := c.conn.call(ctx, "session/load", loadSessionParams{SessionID: sessionID, Cwd: cwd, McpServers: nonNilMcpServers(mcpServers)})
	if err != nil {
		return nil, fmt.Errorf("acp: session/load: %w", err)
	}

	var res resumeResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("acp: session/load: decode response: %w", err)
	}

	c.recordSession(sessionID, cwd, res.Modes)
	if notifyCh != nil {
		if err := c.waitLoadReplayQuiet(ctx, notifyCh); err != nil {
			return nil, fmt.Errorf("acp: session/load quiet wait: %w", err)
		}
	}
	return res.ConfigOptions, nil
}

func (c *Client) waitLoadReplayQuiet(ctx context.Context, notifyCh <-chan struct{}) error {
	// Drain any signal from updates that arrived before session/load returned.
	select {
	case <-notifyCh:
	default:
	}
	timer := time.NewTimer(c.loadReplayQuietPeriod)
	defer timer.Stop()
	for {
		select {
		case <-notifyCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(c.loadReplayQuietPeriod)
		case <-timer.C:
			return nil
		case <-c.conn.readDone:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// WaitForInitialCommands waits until the first available_commands_update
// notification has been received for sessionID, timeout expires (returning nil
// so a quiet agent never hangs), or ctx is cancelled (returning ctx.Err()).
// If timeout <= 0, it defaults to 1 second.
func (c *Client) WaitForInitialCommands(ctx context.Context, sessionID string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = time.Second
	}
	c.mu.Lock()
	ch := c.initialCommandsChLocked(sessionID)
	c.mu.Unlock()

	select {
	case <-ch:
		return nil
	default:
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
		return nil
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) initialCommandsChLocked(sessionID string) chan struct{} {
	ch, ok := c.initialCommands[sessionID]
	if !ok {
		ch = make(chan struct{})
		c.initialCommands[sessionID] = ch
	}
	return ch
}

// LoadSessionReplay is LoadSession for callers that want the replayed
// history: it registers updates as the session's update subscriber (as
// Prompt does) before calling session/load, so every session/update the
// agent streams while replaying is forwarded onto updates, in order. The
// caller must drain updates concurrently -- the agent replays the whole
// session before answering the session/load request, and nothing is
// prompted (no turn is started; the replay is the session's prior history
// alone). updates is closed when this method returns, error or not. No
// MCP servers are passed.
func (c *Client) LoadSessionReplay(ctx context.Context, sessionID, cwd string, updates chan<- SessionUpdate) ([]ConfigOption, error) {
	sub := &updateSub{ch: updates}
	c.mu.Lock()
	c.updateSubs[sessionID] = sub
	delete(c.permissionTools, sessionID)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.updateSubs, sessionID)
		delete(c.permissionTools, sessionID)
		c.mu.Unlock()
		sub.wg.Wait()
		close(updates)
	}()

	return c.LoadSession(ctx, sessionID, cwd, nil)
}

// ResumeSession resumes an existing session via ACP's session/resume, for
// an agent that advertises the sessionCapabilities.resume capability (see
// SupportsResumeSession) but not loadSession -- the session's own history
// isn't replayed back to the client, unlike LoadSession.
func (c *Client) ResumeSession(ctx context.Context, sessionID, cwd string, mcpServers []any) ([]ConfigOption, error) {
	raw, err := c.conn.call(ctx, "session/resume", resumeSessionParams{SessionID: sessionID, Cwd: cwd, McpServers: nonNilMcpServers(mcpServers)})
	if err != nil {
		return nil, fmt.Errorf("acp: session/resume: %w", err)
	}

	var res resumeResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("acp: session/resume: decode response: %w", err)
	}

	c.recordSession(sessionID, cwd, res.Modes)
	return res.ConfigOptions, nil
}

// recordSession stores a created/resumed session's cwd (the fs boundary)
// and, when the agent advertised any, its session modes.
func (c *Client) recordSession(sessionID, cwd string, modes *SessionModeState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sessionCwd[sessionID] = cwd
	if modes != nil {
		c.sessionModes[sessionID] = *modes
	}
}

// SessionModes returns the session modes the agent advertised for
// sessionID when it was created or resumed, with CurrentModeID updated by
// any later successful SetSessionMode. ok is false when the agent
// advertised none.
func (c *Client) SessionModes(sessionID string) (SessionModeState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m, ok := c.sessionModes[sessionID]
	if ok {
		m.AvailableModes = append([]SessionMode(nil), m.AvailableModes...)
	}
	return m, ok
}

// recordCurrentMode applies a current_mode_update notification's
// currentModeId to sessionID's tracked SessionModeState, so SessionModes
// never reports a mode the agent has already left -- tracked regardless
// of whether any Prompt is subscribed to the session's updates.
func (c *Client) recordCurrentMode(sessionID string, raw json.RawMessage) {
	var u struct {
		CurrentModeID string `json:"currentModeId"`
	}
	if err := json.Unmarshal(raw, &u); err != nil || u.CurrentModeID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if m, ok := c.sessionModes[sessionID]; ok {
		m.CurrentModeID = u.CurrentModeID
		c.sessionModes[sessionID] = m
	}
}

// SetSessionMode switches sessionID to modeID via ACP's session/set_mode.
// An agent-side JSON-RPC error (e.g. an unknown mode id) comes back as a
// non-nil error.
func (c *Client) SetSessionMode(ctx context.Context, sessionID, modeID string) error {
	if _, err := c.conn.call(ctx, "session/set_mode", setSessionModeParams{SessionID: sessionID, ModeID: modeID}); err != nil {
		return fmt.Errorf("acp: session/set_mode: %w", err)
	}
	c.mu.Lock()
	if m, ok := c.sessionModes[sessionID]; ok {
		m.CurrentModeID = modeID
		c.sessionModes[sessionID] = m
	}
	c.mu.Unlock()
	return nil
}

// SetSessionConfigOption sets one config option on a live session via ACP
// v2's session/set_config_option, returning the full list of the session's
// config options with their current values as the agent reports them after
// the change. Both a transport failure and an agent-side JSON-RPC error
// response (e.g. an unknown configId) come back as a non-nil error.
func (c *Client) SetSessionConfigOption(ctx context.Context, sessionID, configID, value string) ([]ConfigOption, error) {
	raw, err := c.conn.call(ctx, "session/set_config_option", setConfigOptionParams{
		SessionID: sessionID,
		ConfigID:  configID,
		Type:      "id",
		Value:     value,
	})
	if err != nil {
		return nil, fmt.Errorf("acp: session/set_config_option: %w", err)
	}

	var res setConfigOptionResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("acp: session/set_config_option: decode response: %w", err)
	}
	return res.ConfigOptions, nil
}

// updateSub tracks one session's subscriber channel plus a WaitGroup of
// handleSessionUpdate sends currently in flight against it. Prompt's cleanup
// waits on that WaitGroup after removing the subscription (guaranteeing no
// handleSessionUpdate call can newly start one) and before closing the
// channel -- see Prompt for why this matters.
type updateSub struct {
	ch       chan<- SessionUpdate
	onUpdate func(SessionUpdate)
	wg       sync.WaitGroup
}

// ToolCallSnapshot is the merged view of an ACP tool call across its tool_call
// and tool_call_update notifications.
type ToolCallSnapshot struct {
	ID       string
	Title    string
	Kind     string
	Status   string
	RawInput json.RawMessage
}

// DeferTurnConfig configures ACP v1 deferred-turn compatibility in Prompt.
type DeferTurnConfig struct {
	SettleDelay   time.Duration               // default 500ms
	QuietLimit    time.Duration               // default 120s
	KeepsTurnOpen func(ToolCallSnapshot) bool // nil => true
}

const (
	defaultDeferTurnSettleDelay = 500 * time.Millisecond
	defaultDeferTurnQuietLimit  = 120 * time.Second
)

// AntigravityKeepsTurnOpen reports whether tc should keep a deferred turn open
// for Antigravity. Daemon tools (rawInput.IsDaemon == true) and recurring
// schedules (schedule tool with a non-empty rawInput.CronExpression) do not
// hold the turn open.
func AntigravityKeepsTurnOpen(tc ToolCallSnapshot) bool {
	if len(tc.RawInput) == 0 {
		return true
	}
	var obj map[string]any
	if err := json.Unmarshal(tc.RawInput, &obj); err != nil || obj == nil {
		return true
	}
	if isDaemon, ok := obj["IsDaemon"].(bool); ok && isDaemon {
		return false
	}
	if strings.EqualFold(tc.Title, "schedule") || strings.EqualFold(tc.Kind, "schedule") {
		if cron, ok := obj["CronExpression"].(string); ok && strings.TrimSpace(cron) != "" {
			return false
		}
	}
	return true
}

type deferTurnTracker struct {
	cfg DeferTurnConfig

	mu                 sync.Mutex
	tools              map[string]*ToolCallSnapshot
	open               map[string]bool
	postEndTurn        bool
	sawFollowUpMessage bool
	settledByUsage     bool
	notify             chan struct{}
}

func newDeferTurnTracker(cfg DeferTurnConfig) *deferTurnTracker {
	if cfg.SettleDelay <= 0 {
		cfg.SettleDelay = defaultDeferTurnSettleDelay
	}
	if cfg.QuietLimit <= 0 {
		cfg.QuietLimit = defaultDeferTurnQuietLimit
	}
	if cfg.KeepsTurnOpen == nil {
		cfg.KeepsTurnOpen = func(ToolCallSnapshot) bool { return true }
	}
	return &deferTurnTracker{
		cfg:    cfg,
		tools:  make(map[string]*ToolCallSnapshot),
		open:   make(map[string]bool),
		notify: make(chan struct{}, 1),
	}
}

func (t *deferTurnTracker) observe(u SessionUpdate) {
	t.mu.Lock()
	defer t.mu.Unlock()

	switch {
	case u.IsToolCall() && u.ToolCallID != "":
		tc, ok := t.tools[u.ToolCallID]
		if !ok {
			tc = &ToolCallSnapshot{ID: u.ToolCallID}
			t.tools[u.ToolCallID] = tc
		}
		if u.Title != "" {
			tc.Title = u.Title
		}
		if u.Kind != "" {
			tc.Kind = u.Kind
		}
		if len(u.RawInput) > 0 {
			tc.RawInput = append(json.RawMessage(nil), u.RawInput...)
		}
		if u.Status != "" {
			tc.Status = u.Status
		}
		if tc.Status == "completed" || tc.Status == "failed" {
			delete(t.open, tc.ID)
		} else if u.Type == SessionUpdateToolCall || tc.Status == "pending" || tc.Status == "in_progress" {
			t.open[tc.ID] = true
		}
		if t.postEndTurn && t.open[tc.ID] && t.cfg.KeepsTurnOpen(*tc) {
			t.settledByUsage = false
		}
	case t.postEndTurn && u.Type == SessionUpdateAgentMessageChunk:
		t.sawFollowUpMessage = true
		t.settledByUsage = false
	case t.postEndTurn && u.Type == SessionUpdateUsageUpdate:
		if t.sawFollowUpMessage {
			t.settledByUsage = true
		}
	}

	select {
	case t.notify <- struct{}{}:
	default:
	}
}

func (t *deferTurnTracker) hasQualifyingOpenToolsLocked() bool {
	for id := range t.open {
		if tc, ok := t.tools[id]; ok && t.cfg.KeepsTurnOpen(*tc) {
			return true
		}
	}
	return false
}

func (t *deferTurnTracker) wait(ctx context.Context, readDone <-chan struct{}) error {
	t.mu.Lock()
	if !t.hasQualifyingOpenToolsLocked() {
		t.mu.Unlock()
		return nil
	}
	t.postEndTurn = true
	t.mu.Unlock()

	const (
		timerNone = iota
		timerQuiet
		timerSettle
	)
	mode := timerNone
	var timer *time.Timer
	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
		}
		mode = timerNone
	}
	defer stopTimer()

	resetTimer := func(newMode int, d time.Duration) {
		if timer == nil {
			timer = time.NewTimer(d)
		} else {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(d)
		}
		mode = newMode
	}

	for {
		t.mu.Lock()
		hasOpen := t.hasQualifyingOpenToolsLocked()
		settled := t.settledByUsage
		t.mu.Unlock()

		switch {
		case hasOpen:
			stopTimer()
		case settled:
			if mode != timerSettle {
				resetTimer(timerSettle, t.cfg.SettleDelay)
			}
		default:
			if mode != timerQuiet {
				resetTimer(timerQuiet, t.cfg.QuietLimit)
			}
		}

		var timerC <-chan time.Time
		if timer != nil {
			timerC = timer.C
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-readDone:
			return nil
		case <-t.notify:
			if mode == timerSettle {
				resetTimer(timerSettle, t.cfg.SettleDelay)
			} else if mode == timerQuiet {
				resetTimer(timerQuiet, t.cfg.QuietLimit)
			}
		case <-timerC:
			t.mu.Lock()
			stillOpen := t.hasQualifyingOpenToolsLocked()
			t.mu.Unlock()
			if !stillOpen {
				return nil
			}
			stopTimer()
		}
	}
}

// Prompt sends text as a single user message to sessionID and blocks until
// the agent finishes the turn. While the request is in flight, every
// session/update the agent sends for this session is forwarded onto
// updates as it arrives, in order; updates is closed when Prompt returns,
// whether it returns an error or not.
//
// If ctx is cancelled, call returns as soon as it observes ctx.Done(), which
// can happen before the read loop goroutine has finished delivering a
// session/update that was already in flight for this session -- e.g. one
// the agent sent just before Prompt gave up waiting. Without waiting for
// that delivery to finish first, closing updates here could race with
// handleSessionUpdate's send on the same channel and panic ("send on closed
// channel"). sub.wg (incremented under the same lock as the subscriber
// lookup, so it can't race with the delete below) makes that impossible:
// once delete has run, no new send can start, and wg.Wait() blocks until
// every send that did start has finished.
func (c *Client) Prompt(ctx context.Context, sessionID, text string, updates chan<- SessionUpdate, opts ...PromptOption) (string, error) {
	var po promptOptions
	for _, o := range opts {
		o(&po)
	}
	var tracker *deferTurnTracker
	sub := &updateSub{ch: updates}
	if po.deferTurn != nil {
		tracker = newDeferTurnTracker(*po.deferTurn)
		sub.onUpdate = tracker.observe
	}
	c.mu.Lock()
	c.updateSubs[sessionID] = sub
	delete(c.permissionTools, sessionID)
	delete(c.promptUsage, sessionID)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.updateSubs, sessionID)
		delete(c.permissionTools, sessionID)
		c.mu.Unlock()
		sub.wg.Wait()
		close(updates)
	}()

	raw, err := c.conn.call(ctx, "session/prompt", promptParams{
		SessionID: sessionID,
		Prompt:    po.blocks(text),
	})
	if err != nil {
		return "", fmt.Errorf("acp: session/prompt: %w", err)
	}

	var res promptResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", fmt.Errorf("acp: session/prompt: decode response: %w", err)
	}
	if res.Usage != nil {
		c.mu.Lock()
		c.promptUsage[sessionID] = *res.Usage
		c.mu.Unlock()
	}
	if tracker != nil && res.StopReason == "end_turn" && ctx.Err() == nil {
		if err := tracker.wait(ctx, c.conn.readDone); err != nil {
			return "", fmt.Errorf("acp: session/prompt deferred wait: %w", err)
		}
	}
	return res.StopReason, nil
}

// PromptOption tunes one Prompt call.
type PromptOption func(*promptOptions)

type promptOptions struct {
	prefix    string
	images    []ImageBlock
	deferTurn *DeferTurnConfig
}

// WithDeferTurnOnRunningTools enables ACP v1 deferred-turn compatibility for
// this Prompt call: if session/prompt returns end_turn while qualifying tool
// calls are still open, Prompt stays subscribed to updates until those tools
// finish and the follow-up reply settles.
func WithDeferTurnOnRunningTools(cfg DeferTurnConfig) PromptOption {
	return func(o *promptOptions) {
		c := cfg
		o.deferTurn = &c
	}
}

// ImageBlock is one base64 image sent as an ACP image content block.
type ImageBlock struct{ Data, MimeType string }

// WithPromptImages appends image content blocks after the user's text block.
// Callers must only use it when SupportsImagePrompt is true.
func WithPromptImages(imgs []ImageBlock) PromptOption {
	return func(o *promptOptions) { o.images = imgs }
}

// WithPromptPrefix sends text as its own leading text content block, ahead
// of the user's text block -- the user's block stays byte-identical, so the
// prefix never leaks into anything derived from the user's text.
func WithPromptPrefix(text string) PromptOption {
	return func(o *promptOptions) { o.prefix = text }
}

func (o promptOptions) blocks(text string) []ContentBlock {
	user := ContentBlock{Type: "text", Text: text}
	var out []ContentBlock
	if o.prefix != "" {
		out = append(out, ContentBlock{Type: "text", Text: o.prefix})
	}
	out = append(out, user)
	for _, img := range o.images {
		out = append(out, ContentBlock{Type: "image", Data: img.Data, MimeType: img.MimeType})
	}
	return out
}

// PromptUsage returns the PromptResponse.usage of sessionID's latest Prompt
// (session-cumulative), and false if that response carried none.
func (c *Client) PromptUsage(sessionID string) (PromptUsage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	u, ok := c.promptUsage[sessionID]
	return u, ok
}

func (c *Client) handleSessionUpdate(raw json.RawMessage) {
	var params sessionNotificationParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return
	}

	var update SessionUpdate
	if err := json.Unmarshal(params.Update, &update); err != nil {
		return
	}
	update.Raw = params.Update
	if update.Type == SessionUpdateCurrentModeUpdate {
		c.recordCurrentMode(params.SessionID, params.Update)
	}

	c.mu.Lock()
	if update.Type == SessionUpdateAvailableCommandsUpdate {
		ch := c.initialCommandsChLocked(params.SessionID)
		select {
		case <-ch:
		default:
			close(ch)
		}
	}
	if notifyCh, ok := c.updateNotify[params.SessionID]; ok {
		select {
		case notifyCh <- struct{}{}:
		default:
		}
	}
	sub, ok := c.updateSubs[params.SessionID]
	if ok {
		c.recordPermissionToolLocked(params.SessionID, update)
		sub.wg.Add(1)
	}
	c.mu.Unlock()
	if !ok {
		return
	}
	defer sub.wg.Done()
	if sub.onUpdate != nil {
		sub.onUpdate(update)
	}
	sub.ch <- update
}

func (c *Client) sessionRoot(sessionID string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	root, ok := c.sessionCwd[sessionID]
	return root, ok
}

// Close closes the connection to the agent, giving it closeTimeout to exit
// cleanly after its stdin is closed before force-killing the subprocess.
func (c *Client) Close() error {
	return c.conn.close(closeTimeout)
}
