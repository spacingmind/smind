package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// Event topics (ADR 0005): domain.verb, dotted lowercase. The set is
// open-ended -- new topics extend it without protocol change. The eight
// workspace/space/task lifecycle topics below are ADR 0009's addition,
// covering entity create/update/archive/delete so a second client (another
// browser tab, or the CLI, which mutates through this same daemon) shows up
// without a manual reload -- see internal/workspace.Manager's Notifier for
// the publish sites.
const (
	TopicTaskStatus = "task.status"
	TopicRunStatus  = "run.status"
	// TopicRunFailover is published when a run continuing a rate-limited one
	// starts (ADR-0041 F3); payload runFailoverPayload.
	TopicRunFailover       = "run.failover"
	TopicPermissionPending = "permission.pending"
	// TopicPermissionResolved is published when a pending permission
	// request leaves the pending state (see permissionResolvedPayload).
	TopicPermissionResolved = "permission.resolved"
	TopicWorkspaceCreated   = "workspace.created"
	TopicWorkspaceDeleted   = "workspace.deleted"
	TopicSpaceCreated       = "space.created"
	TopicSpaceDeleted       = "space.deleted"
	TopicTaskCreated        = "task.created"
	TopicTaskUpdated        = "task.updated"
	TopicTaskArchived       = "task.archived"
	TopicTaskDeleted        = "task.deleted"
	TopicChatCreated        = "chat.created"
	TopicChatUpdated        = "chat.updated"
	TopicChatArchived       = "chat.archived"
	TopicChatQueueUpdated   = "chat.queueUpdated"
	TopicProfileCreated     = "profile.created"
	TopicProfileUpdated     = "profile.updated"
	TopicProfileDeleted     = "profile.deleted"
	TopicAccountUpdated     = "account.updated"
	TopicAccountRemoved     = "account.removed"
	// TopicAccountUsage is published after every completed usage fetch
	// (payload {usage: AccountUsage}); see AttachUsage.
	TopicAccountUsage     = "account.usage"
	TopicMcpServerCreated = "mcpServer.created"
	TopicMcpServerUpdated = "mcpServer.updated"
	TopicMcpServerDeleted = "mcpServer.deleted"
	// TopicTaskGit carries {taskId, git} when a task's git state changed
	// (ADR-0039 §3). Subscribing is also the interest signal that turns on the
	// daemon's periodic git work.
	TopicTaskGit = "task.git"

	// TopicTaskStalled carries {taskId, title, minutes, since} once per stall
	// episode of an orchestrating task's tree (internal/stall). since is the
	// RFC 3339 UTC instant the subtree last had activity.
	TopicTaskStalled = "task.stalled"
	// TopicWatchPR carries one poll's mapped changes of a watched PR (#1385):
	// {watchId, taskId, prNumber, events:[{id, event, headSha}]}. Ids and enums
	// only; a client refetches the inbox and the watch from it.
	TopicWatchPR = "watch.pr"
	// TopicMemoryChanged carries one write to the scoped agent memory
	// (#1293): {id, workspaceId, taskId?, op, version, status, kind, scope}.
	// Ids and enums only; a client refetches the entry.
	TopicMemoryChanged = "memory.changed"
	// TopicForgeStatus carries {status} when the daemon host's forge sign-in
	// state changed (ADR-0039 section 8): after forge.setToken/forge.logout
	// and when a status read sees a change. The status has no canSetToken
	// (that is per connection).
	TopicForgeStatus = "forge.status"
	// TopicProviderUpdated carries {id, defaultModel, env, envDirExists,
	// envEffective, secrets} after provider.setDefaultModel,
	// provider.setEnv, provider.setSecret, provider.clearSecret or
	// provider.updateInstance changed a provider's setting, so other clients refresh provider.list.
	TopicProviderUpdated = "provider.updated"
	// TopicFleetHostsChanged has an empty payload: the paired-host list, a
	// host's link state or its connection changed (ADR-0048), so clients
	// refetch fleet.host.list. Never published while fleet is off.
	TopicFleetHostsChanged = "fleet.hosts.changed"
)

// Question topics (ADR-0055) live in their own block so adding them does not
// re-align the one above: question.pending / question.resolved announce an
// agent's question to the human and its end (payloads questionPendingPayload /
// questionResolvedPayload).
const (
	TopicQuestionPending  = "question.pending"
	TopicQuestionResolved = "question.resolved"
)

// TopicConfigUpdated carries {"key": "..."}: config.set changed one allowlisted
// key (ADR-0062), so clients refetch config.get. Published on success only.
const TopicConfigUpdated = "config.updated"

// providerUpdatedPayload is the payload of TopicProviderUpdated.
type providerUpdatedPayload struct {
	ID           string `json:"id"`
	DefaultModel string `json:"defaultModel"`
	// providerEnvView adds env, envDirExists and envEffective (paths only).
	providerEnvView
}

// newProviderUpdatedPayload is the payload for provider, read from the live
// Runner: its default model and launch env.
func newProviderUpdatedPayload(runner *taskrunner.Runner, provider string) providerUpdatedPayload {
	return providerUpdatedPayload{
		ID:              provider,
		DefaultModel:    runner.DefaultModel(taskrunner.Provider(provider)),
		providerEnvView: providerEnvViewFor(runner, provider),
	}
}

// knownTopics is the set events.subscribe/events.unsubscribe accept;
// subscribing to an unknown topic name is an error per the ADR.
var knownTopics = map[string]bool{
	TopicHeldAskEscalated:       true,
	TopicWorkspaceCloneProgress: true,
	TopicWorkspaceCloneDone:     true,
	TopicWorkspaceCloneFailed:   true,
	TopicTaskStatus:             true,
	TopicRunStatus:              true,
	TopicRunFailover:            true,
	TopicPermissionPending:      true,
	TopicPermissionResolved:     true,
	TopicQuestionPending:        true,
	TopicQuestionResolved:       true,
	TopicWorkspaceCreated:       true,
	TopicWorkspaceDeleted:       true,
	TopicSpaceCreated:           true,
	TopicSpaceDeleted:           true,
	TopicTaskCreated:            true,
	TopicTaskUpdated:            true,
	TopicTaskArchived:           true,
	TopicTaskDeleted:            true,
	TopicChatCreated:            true,
	TopicChatUpdated:            true,
	TopicChatArchived:           true,
	TopicChatQueueUpdated:       true,
	TopicProfileCreated:         true,
	TopicProfileUpdated:         true,
	TopicProfileDeleted:         true,
	TopicAccountUpdated:         true,
	TopicAccountRemoved:         true,
	TopicAccountUsage:           true,
	TopicMcpServerCreated:       true,
	TopicMcpServerUpdated:       true,
	TopicMcpServerDeleted:       true,
	TopicTaskGit:                true,
	TopicTaskStalled:            true,
	TopicWatchPR:                true,
	TopicValidationUpdated:      true,
	TopicInboxChanged:           true,
	TopicConnectivityDown:       true,
	TopicForgeStatus:            true,
	TopicConfigUpdated:          true,
	TopicProviderUpdated:        true,
	TopicFleetHostsChanged:      true,
	TopicPluginUpdated:          true,
	TopicPluginEvent:            true,
	TopicAutomationFired:        true,
	TopicAutomationPaused:       true,
	TopicAutomationUpdated:      true,
	TopicMemoryChanged:          true,

	// Nothing publishes these. Installed clients still ask for them in one call
	// with every other topic, and refusing one would refuse them all.
	"steward.updated":             true,
	"learnedSkill.proposed":       true,
	"learnedSkill.changed":        true,
	"learnedSkill.probe.started":  true,
	"learnedSkill.probe.arm":      true,
	"learnedSkill.probe.finished": true,
	"learnedSkill.probe.failed":   true,
	"learning.job":                true,
}

// subscriberQueueCap is the per-connection event queue bound (ADR 0005):
// a full queue drops the oldest event and latches a drop count; the pump
// turns that into a synthetic "event.dropped" notification.
const subscriberQueueCap = 256

// taskStatusPayload is the payload of task.status events: {taskId, status}.
type taskStatusPayload struct {
	TaskID int64  `json:"taskId"`
	Status string `json:"status"`
}

// runFailoverPayload is the payload of run.failover events:
// {fromRunId, toRunId, taskId, toChatId}.
type runFailoverPayload struct {
	FromRunID string `json:"fromRunId"`
	ToRunID   string `json:"toRunId"`
	TaskID    int64  `json:"taskId"`
	ToChatID  int64  `json:"toChatId"`
}

// runStatusPayload is the payload of run.status events:
// {runId, taskId, chatId, status, stopReason, disposition, err}. ChatID is
// ADR-0016 P1.4's additive field; disposition is runs.RunStatus.Disposition
// (ADR-0027 D13), additive and absent unless a run needs a continue.
type runStatusPayload struct {
	RunID       string `json:"runId"`
	TaskID      int64  `json:"taskId"`
	ChatID      int64  `json:"chatId"`
	Status      string `json:"status"`
	StopReason  string `json:"stopReason,omitempty"`
	Disposition string `json:"disposition,omitempty"`
	SideEffects string `json:"sideEffects,omitempty"`
	Err         string `json:"err,omitempty"`
	TraceID     string `json:"traceId,omitempty"`
	// FailureKind/Window/ResetAt: typed terminal reason (ADR-0041 B1),
	// omitted when empty; ResetAt is RFC 3339 UTC.
	FailureKind string `json:"failureKind,omitempty"`
	Window      string `json:"window,omitempty"`
	ResetAt     string `json:"resetAt,omitempty"`
	// Action is the failure's next step (failure.Action), omitted when none.
	Action *failure.Action `json:"action,omitempty"`
	// ResetInferred: ResetAt was read in an assumed zone (clients show "≈").
	ResetInferred bool `json:"resetInferred,omitempty"`
	// BaseSHA/HeadSHA/Dirty are the run's git provenance (O1), omitted
	// while unknown.
	BaseSHA string `json:"baseSha,omitempty"`
	HeadSHA string `json:"headSha,omitempty"`
	Dirty   *bool  `json:"dirty,omitempty"`
	// ProfileID/FailoverOf: ADR-0041 F2, omitted when none.
	ProfileID  int64  `json:"profileId,omitempty"`
	FailoverOf string `json:"failoverOf,omitempty"`
	// Carry is how the run's provider session began (#1147: native, summary,
	// none), omitted until recorded.
	Carry string `json:"carry,omitempty"`
	// AppliedEffort is the effort the run header shows (#1061 AC11).
	// EffortUnconfirmed marks it as the requested level (D6) when the CLI
	// reported none. Both omitted when the run asked for no effort.
	AppliedEffort     string `json:"appliedEffort,omitempty"`
	EffortUnconfirmed bool   `json:"effortUnconfirmed,omitempty"`
}

// permissionPendingPayload is the payload of permission.pending events:
// {runId, taskId, chatId, requestId, summary, options}. ChatID is ADR-0016
// P1.4's additive field.
type permissionPendingPayload struct {
	RunID     string                   `json:"runId"`
	TaskID    int64                    `json:"taskId"`
	ChatID    int64                    `json:"chatId"`
	RequestID string                   `json:"requestId"`
	Summary   string                   `json:"summary"`
	Options   []permissionOptionParams `json:"options"`
}

// permissionResolvedPayload is the payload of permission.resolved events:
// {runId, taskId, chatId, requestId, optionId?, reason}. Reason is one of
// human, timeout, providerCancelled, runEnded; OptionID is absent when no
// option was chosen.
type permissionResolvedPayload struct {
	RunID     string `json:"runId"`
	TaskID    int64  `json:"taskId"`
	ChatID    int64  `json:"chatId"`
	RequestID string `json:"requestId"`
	OptionID  string `json:"optionId,omitempty"`
	Reason    string `json:"reason"`
}

// questionPendingPayload is the payload of question.pending events (ADR-0055):
// {runId, taskId, chatId, requestId, request}. The request text is untrusted
// agent output; clients render it as plain text.
type questionPendingPayload struct {
	RunID     string                     `json:"runId"`
	TaskID    int64                      `json:"taskId"`
	ChatID    int64                      `json:"chatId"`
	RequestID string                     `json:"requestId"`
	Request   taskrunner.QuestionRequest `json:"request"`
}

// questionResolvedPayload is the payload of question.resolved events:
// {runId, taskId, chatId, requestId, reason}; reason is a
// taskrunner.QuestionResolution.
type questionResolvedPayload struct {
	RunID     string `json:"runId"`
	TaskID    int64  `json:"taskId"`
	ChatID    int64  `json:"chatId"`
	RequestID string `json:"requestId"`
	Reason    string `json:"reason"`
}

// Lifecycle event payloads (ADR 0009). The create/update/archive payloads
// carry the full store entity, marshalled exactly as workspace.get/
// space.get/task.get already return it (those structs carry no json tags,
// so their Go field names are the wire keys verbatim) -- a client can
// splice the payload straight into a list it already fetched, no second
// mapping layer. The delete payloads carry identity plus parent scope
// instead, since there is no row left to snapshot.

// workspaceCreatedPayload is the payload of workspace.created events:
// {workspace: store.Workspace}.
type workspaceCreatedPayload struct {
	Workspace store.Workspace `json:"workspace"`
}

// workspaceDeletedPayload is the payload of workspace.deleted events:
// {id}.
type workspaceDeletedPayload struct {
	ID int64 `json:"id"`
}

// spaceCreatedPayload is the payload of space.created events:
// {space: store.Space}.
type spaceCreatedPayload struct {
	Space store.Space `json:"space"`
}

// spaceDeletedPayload is the payload of space.deleted events:
// {id, workspaceId}.
type spaceDeletedPayload struct {
	ID          int64 `json:"id"`
	WorkspaceID int64 `json:"workspaceId"`
}

// taskCreatedPayload is the payload of task.created events:
// {task: store.Task}.
type taskCreatedPayload struct {
	Task store.Task `json:"task"`
}

// taskUpdatedPayload is the payload of task.updated events (any task
// transition that is neither a create nor an archive -- today, RunTask's
// created->running): {task: store.Task}.
type taskUpdatedPayload struct {
	Task store.Task `json:"task"`
}

// taskArchivedPayload is the payload of task.archived events:
// {task: store.Task}.
type taskArchivedPayload struct {
	Task store.Task `json:"task"`
}

// taskDeletedPayload is the payload of task.deleted events:
// {id, workspaceId, spaceId}. SpaceID is null (present, not omitted) for
// an ungrouped task: that is what ADR 0009 documents as the wire shape,
// and it matches store.Task.SpaceID, which has no `json:` tag and so also
// marshals as an explicit null. Omitting the key instead would hand a
// client `undefined` where the task.created/task.archived payload for the
// same task gives `null`, so the obvious `ev.spaceId === task.SpaceID`
// prune check would silently miss every ungrouped task.
type taskDeletedPayload struct {
	ID          int64  `json:"id"`
	WorkspaceID int64  `json:"workspaceId"`
	SpaceID     *int64 `json:"spaceId"`
}

// Chat lifecycle event payloads (ADR 0016, following ADR 0009's shape):
// created/updated/archived all carry the full store entity -- a chat is
// archived, never deleted, so unlike task.deleted there is no delete
// variant to define.

// chatCreatedPayload is the payload of chat.created events:
// {chat: store.Chat}.
type chatCreatedPayload struct {
	Chat chatView `json:"chat"` // store.Chat's fields, plus `fork` for a forked chat
}

// chatUpdatedPayload is the payload of chat.updated events (a rename):
// {chat: store.Chat}.
type chatUpdatedPayload struct {
	Chat chatView `json:"chat"`
}

// chatArchivedPayload is the payload of chat.archived events:
// {chat: store.Chat}.
type chatArchivedPayload struct {
	Chat store.Chat `json:"chat"`
}

// chatQueueUpdatedPayload is the payload of chat.queueUpdated events
// (ADR-0021 §8, ADR-0009 snapshot shape): the chat plus its full queue
// snapshot, newest last -- emitted on enqueue, deliver, cancel, and
// auto-cancel.
type chatQueueUpdatedPayload struct {
	ChatID int64                 `json:"chatId"`
	Items  []chatQueueItemParams `json:"items"`
}

// Agent-profile lifecycle event payloads (ADR 0014), shaped the same way as
// the workspace/space/task lifecycle payloads above: created/updated carry
// the full store entity, deleted carries just the id -- a profile has no
// parent entity, so unlike space.deleted/task.deleted there is no extra
// scope field to include.

// profileCreatedPayload is the payload of profile.created events:
// {profile: store.AgentProfile}.
type profileCreatedPayload struct {
	Profile store.AgentProfile `json:"profile"`
}

// profileUpdatedPayload is the payload of profile.updated events:
// {profile: store.AgentProfile}.
type profileUpdatedPayload struct {
	Profile store.AgentProfile `json:"profile"`
}

// profileDeletedPayload is the payload of profile.deleted events: {id}.
type profileDeletedPayload struct {
	ID int64 `json:"id"`
}

// Account lifecycle event payloads (ADR-0015), shaped like the profile
// payloads above: updated carries the full credential-free accountResult
// snapshot (the wsapi struct, not a bare store.Account, precisely so no
// credential_data can ever ride along); removed carries just the id,
// matching profile.deleted -- an account has no parent entity.

// accountUpdatedPayload is the payload of account.updated events:
// {account: accountResult}.
type accountUpdatedPayload struct {
	Account accountResult `json:"account"`
}

// accountRemovedPayload is the payload of account.removed events: {id}.
type accountRemovedPayload struct {
	ID int64 `json:"id"`
}

// MCP-server lifecycle event payloads (ADR-0018), shaped like the profile
// payloads above: created/updated carry the full mcpServerResult snapshot
// (the wsapi struct, never a bare store.McpServer, precisely so a raw
// env/headers value can never ride along -- see mcpServerResultFrom's
// redaction); deleted carries just the id, matching profile.deleted.

// mcpServerCreatedPayload is the payload of mcpServer.created events:
// {server: mcpServerResult}.
type mcpServerCreatedPayload struct {
	Server mcpServerResult `json:"server"`
}

// mcpServerUpdatedPayload is the payload of mcpServer.updated events
// (including a setEnabled toggle, which fires the same NotifyMcpServerUpdated
// as a full update): {server: mcpServerResult}.
type mcpServerUpdatedPayload struct {
	Server mcpServerResult `json:"server"`
}

// mcpServerDeletedPayload is the payload of mcpServer.deleted events: {id}.
type mcpServerDeletedPayload struct {
	ID int64 `json:"id"`
}

// Event is what the bus's publish sites hand it: a topic plus an
// already-wire-shaped payload.
type Event struct {
	Topic   string
	Payload any
	// Seq is the journal seq of the row this event came from; 0 for an event
	// with no journal row. Only meaningful when journalMode is set.
	Seq int64
	// journalMode records that the bus was in journal mode when the event was
	// published: the pump then stamps Seq on the wire (0 = live-only) instead of
	// the per-connection counter.
	journalMode bool
}

// subscriber is one connection's registration on the event bus: the
// topics it currently receives, a bounded FIFO of pending events, and
// the drop accounting for the ADR's backpressure contract.
type subscriber struct {
	mu      sync.Mutex
	topics  map[string]bool
	queue   []Event
	dropped int
	// droppedJournal latches that a dropped event was published in journal
	// mode, so the pump answers with resync instead of event.dropped.
	droppedJournal bool
	closed         bool
	signal         chan struct{} // cap 1; nudged on push/close, never blocks
}

func newSubscriber() *subscriber {
	return &subscriber{
		topics: make(map[string]bool),
		signal: make(chan struct{}, 1),
	}
}

// subscribe adds topics (idempotent per topic, per the ADR) and returns
// the effective topic set, sorted for a stable wire shape.
func (s *subscriber) subscribe(topics []string) []string {
	s.mu.Lock()
	for _, t := range topics {
		s.topics[t] = true
	}
	out := make([]string, 0, len(s.topics))
	for t := range s.topics {
		out = append(out, t)
	}
	s.mu.Unlock()
	sort.Strings(out)
	return out
}

// unsubscribe removes topics (idempotent) and returns the effective set.
func (s *subscriber) unsubscribe(topics []string) []string {
	s.mu.Lock()
	for _, t := range topics {
		delete(s.topics, t)
	}
	out := make([]string, 0, len(s.topics))
	for t := range s.topics {
		out = append(out, t)
	}
	s.mu.Unlock()
	sort.Strings(out)
	return out
}

// offerControl enqueues a synthetic notification (resume, resync) that is not
// a subscribable topic, so it skips the topic filter. It applies the same
// drop-oldest bound as offer.
func (s *subscriber) offerControl(e Event) {
	e.journalMode = true
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if len(s.queue) >= subscriberQueueCap {
		s.queue = s.queue[1:]
		s.dropped++
		s.droppedJournal = true
	}
	s.queue = append(s.queue, e)
	select {
	case s.signal <- struct{}{}:
	default:
	}
}

// offer enqueues e if s is subscribed to its topic, applying the
// drop-oldest policy when the queue is full. It never blocks: publish
// sites are state-transition code that must not stall on a slow client.
func (s *subscriber) offer(e Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !s.topics[e.Topic] {
		return
	}
	if len(s.queue) >= subscriberQueueCap {
		// Evict the oldest droppable event so terminal clone outcomes are not
		// lost under a noisy event burst on the shared connection queue.
		dropIdx := 0
		for i, queued := range s.queue {
			if queued.Topic != TopicWorkspaceCloneDone && queued.Topic != TopicWorkspaceCloneFailed {
				dropIdx = i
				break
			}
		}
		if s.queue[dropIdx].journalMode {
			s.droppedJournal = true
		}
		s.queue = append(s.queue[:dropIdx], s.queue[dropIdx+1:]...)
		s.dropped++
	}
	s.queue = append(s.queue, e)
	select {
	case s.signal <- struct{}{}:
	default:
	}
}

// next returns the next queued event plus the number of drops latched
// since the last drain (rendered by the pump as an "event.dropped"
// notification), or ok=false once closed and drained.
func (s *subscriber) next() (e Event, dropped int, ok bool) {
	e, dropped, _, ok = s.nextResync()
	return e, dropped, ok
}

// nextResync is next plus whether the latched drops involved journal-mode
// events (the pump then sends resync{seq} instead of event.dropped).
func (s *subscriber) nextResync() (e Event, dropped int, resync, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dropped = s.dropped
	resync = s.droppedJournal
	s.dropped = 0
	s.droppedJournal = false
	if len(s.queue) > 0 {
		e, s.queue = s.queue[0], s.queue[1:]
		return e, dropped, resync, true
	}
	// Closed and drained: ok=false so pumpEvents falls into its wait(ctx)
	// branch instead of spinning -- returning s.closed here (true once
	// closed) made this look like "an event is ready" forever, so the
	// pump never blocked and never noticed ctx firing: a 100%-CPU
	// goroutine leaked per closed connection (2026-09-12 dogfood finding).
	return e, dropped, resync, false
}

// close marks the subscriber done; the pump exits once drained.
func (s *subscriber) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	select {
	case s.signal <- struct{}{}:
	default:
	}
}

// wait blocks until a nudge (push or close) or ctx fires; false means
// ctx fired and the pump should exit.
func (s *subscriber) wait(ctx context.Context) bool {
	select {
	case <-s.signal:
		return true
	case <-ctx.Done():
		return false
	}
}

// eventBus fans out published events to every subscriber registered for
// the event's topic. One bus is shared by all connections (owned by the
// wsapi server) and fed by the state-owning packages via their notifier
// hooks (workspace.Manager, runs.Registry), which the server adapts onto
// Publish in New.
type eventBus struct {
	mu   sync.Mutex
	subs map[*subscriber]bool
	// tap, when set, sees every published event (guarded by mu). It is called
	// synchronously on the publisher's goroutine, so it MUST NOT block: no
	// network I/O, no waiting on locks held across I/O.
	tap func(Event)
	// wake, when set, also sees every published event (guarded by mu): the
	// goal runner's wake hook (#1580). Same rule as tap: it MUST NOT block.
	wake func(Event)
	// journal is events.busFromJournal: while set, the journaled topics come
	// from the dispatcher consumer (stamped with the journal seq) and the
	// notifier hooks skip them (PublishNotifier).
	journal atomic.Bool
}

// setTap installs (or, with nil, removes) the tap.
func (b *eventBus) setTap(fn func(Event)) {
	b.mu.Lock()
	b.tap = fn
	b.mu.Unlock()
}

// setWake installs (or, with nil, removes) the wake hook.
func (b *eventBus) setWake(fn func(Event)) {
	b.mu.Lock()
	b.wake = fn
	b.mu.Unlock()
}

func newEventBus() *eventBus {
	return &eventBus{subs: make(map[*subscriber]bool)}
}

func (b *eventBus) register(s *subscriber) {
	b.mu.Lock()
	b.subs[s] = true
	b.mu.Unlock()
}

// unregister removes s; the caller also closes it so its pump exits.
func (b *eventBus) unregister(s *subscriber) {
	b.mu.Lock()
	delete(b.subs, s)
	b.mu.Unlock()
}

// Publish offers e to every subscriber whose topic set matches. The
// snapshot-then-offer shape mirrors runs.Registry.record: per-subscriber
// locking happens inside offer, never under b.mu, so a full-queue
// subscriber can't hold up publishes to the others.
func (b *eventBus) Publish(e Event) {
	e.journalMode = b.journal.Load()
	b.fanOut(e)
}

// PublishNotifier is Publish for the notifier hooks of the journaled kinds:
// while the journal feeds the bus it drops the event, because the dispatcher
// consumer publishes the same transition from its journal row.
func (b *eventBus) PublishNotifier(e Event) {
	if b.journal.Load() && journaledTopics[e.Topic] {
		return
	}
	b.Publish(e)
}

// publishJournaled publishes an event built from journal row e.Seq.
func (b *eventBus) publishJournaled(e Event) {
	e.journalMode = true
	b.fanOut(e)
}

func (b *eventBus) fanOut(e Event) {
	b.mu.Lock()
	subs := make([]*subscriber, 0, len(b.subs))
	for s := range b.subs {
		subs = append(subs, s)
	}
	tap, wake := b.tap, b.wake
	b.mu.Unlock()
	for _, s := range subs {
		s.offer(e)
	}
	if tap != nil {
		tap(e)
	}
	if wake != nil {
		wake(e)
	}
}

// hasTap reports whether a tap observes published events (tests).
func (b *eventBus) hasTap() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tap != nil
}

// HasSubscribers reports whether any registered connection is subscribed to topic.
func (b *eventBus) HasSubscribers(topic string) bool {
	b.mu.Lock()
	subs := make([]*subscriber, 0, len(b.subs))
	for s := range b.subs {
		subs = append(subs, s)
	}
	b.mu.Unlock()
	for _, s := range subs {
		s.mu.Lock()
		on := !s.closed && s.topics[topic]
		s.mu.Unlock()
		if on {
			return true
		}
	}
	return false
}

// subscribeResult is the result of events.subscribe and
// events.unsubscribe: the connection's effective topic set.
type subscribeResult struct {
	Topics []string `json:"topics"`
	// Journal says the seq of every notification on this connection is a
	// journal seq a client may resume after (events.busFromJournal is on);
	// Seq is the journal head at subscribe time. Both are zero-valued on the
	// per-connection-counter path, where a client cannot resume.
	Journal bool  `json:"journal"`
	Seq     int64 `json:"seq,omitempty"`
}

// handleEventsSubscribe validates topic names (unknown => error, per the
// ADR), adds them to this connection's subscriber (idempotently), and
// returns the effective set.
func handleEventsSubscribe(sub *subscriber, jb *journalBus) handlerFunc {
	return func(ctx context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		topics, err := parseTopics(raw)
		if err != nil {
			return nil, fmt.Errorf("events.subscribe: %w", err)
		}
		var p subscribeParams
		_ = json.Unmarshal(raw, &p) // parseTopics already accepted the shape
		if p.AfterSeq != nil && *p.AfterSeq < 0 {
			return nil, fmt.Errorf("events.subscribe: afterSeq must not be negative")
		}
		effective := sub.subscribe(topics)
		res := subscribeResult{Topics: effective}
		if jb != nil {
			res.Journal, res.Seq, err = jb.resume(ctx, sub, effective, p.AfterSeq)
			if err != nil {
				return nil, fmt.Errorf("events.subscribe: %w", err)
			}
		}
		return res, nil
	}
}

// handleEventsUnsubscribe is events.subscribe's removal twin: same
// params/result shape, idempotent per the ADR.
func handleEventsUnsubscribe(sub *subscriber) handlerFunc {
	return func(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
		topics, err := parseTopics(raw)
		if err != nil {
			return nil, fmt.Errorf("events.unsubscribe: %w", err)
		}
		return subscribeResult{Topics: sub.unsubscribe(topics)}, nil
	}
}

// parseTopics decodes {"topics": [...]}, rejecting empty lists and
// unknown topic names.
func parseTopics(raw json.RawMessage) ([]string, error) {
	var p struct {
		Topics []string `json:"topics"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("invalid params: %w", err)
	}
	if len(p.Topics) == 0 {
		return nil, fmt.Errorf("topics must be a non-empty list")
	}
	for _, t := range p.Topics {
		if !knownTopics[t] {
			return nil, fmt.Errorf("unknown topic %q", t)
		}
	}
	return p.Topics, nil
}

// eventNotification is the pushed-event wire shape per ADR 0005:
// {"event": {"topic": "...", "seq": N, "payload": {...}}} with no id --
// structurally distinguishable from any RPC response, which always
// carries an id.
type eventNotification struct {
	Topic   string `json:"topic"`
	Seq     int64  `json:"seq"`
	Payload any    `json:"payload"`
}

// eventDroppedPayload is the payload of the synthetic "event.dropped"
// notification delivered after a connection's queue overflowed, so the
// client knows to refetch state via task.list/run.list.
type eventDroppedPayload struct {
	Count int `json:"count"`
}

// pumpEvents drains sub for the connection's lifetime, writing each
// event as an ADR-0005 notification with a per-connection monotonic seq
// starting at 1 (sequenced in delivery order across all of the
// connection's topics, so a client detects any gap). Exits when ctx (the
// connection's own context) fires.
func (c *conn) pumpEvents(ctx context.Context, sub *subscriber) {
	seq := int64(0)
	// lastJournal is the journal seq of the last journal-mode event written:
	// where a resync tells the client to resume.
	lastJournal := int64(0)
	for {
		e, dropped, resync, ok := sub.nextResync()
		if dropped > 0 {
			if resync {
				c.writeEventNotification(eventNotification{
					Topic: TopicResync, Seq: lastJournal, Payload: resyncPayload{Seq: lastJournal, Count: dropped},
				})
			} else {
				seq++
				c.writeEventNotification(eventNotification{
					Topic: "event.dropped", Seq: seq, Payload: eventDroppedPayload{Count: dropped},
				})
			}
		}
		if !ok {
			if !sub.wait(ctx) {
				return
			}
			continue
		}
		if e.journalMode {
			// The journal seq (0 for a topic with no journal row: live-only).
			if e.Seq > lastJournal {
				lastJournal = e.Seq
			}
			c.writeEventNotification(eventNotification{Topic: e.Topic, Seq: e.Seq, Payload: e.Payload})
			continue
		}
		seq++
		c.writeEventNotification(eventNotification{Topic: e.Topic, Seq: seq, Payload: e.Payload})
	}
}

// writeEventNotification marshals the ADR-0005 notification shape (which
// the shared envelope struct can't express -- its Event field is a
// string) and writes it under the same write lock as every other outbound
// message, preserving the one-writer-at-a-time invariant.
func (c *conn) writeEventNotification(n eventNotification) {
	data, err := json.Marshal(struct {
		Event eventNotification `json:"event"`
	}{Event: n})
	if err != nil {
		return
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.tr.Send(data)
}

// watchPRPayload is the payload of watch.pr events.
type watchPRPayload struct {
	WatchID  int64          `json:"watchId"`
	TaskID   int64          `json:"taskId"`
	PRNumber int            `json:"prNumber"`
	Events   []watchPREvent `json:"events"`
}

type watchPREvent struct {
	ID      int64  `json:"id"`
	Event   string `json:"event"`
	HeadSha string `json:"headSha,omitempty"`
	// High marks an attention=high change (the only kind that pushes).
	High bool `json:"high,omitempty"`
}

// memoryChangedPayload is the payload of memory.changed events. Op is
// created, updated, approved or deleted.
type memoryChangedPayload struct {
	ID          int64  `json:"id"`
	WorkspaceID int64  `json:"workspaceId"`
	TaskID      int64  `json:"taskId,omitempty"`
	Op          string `json:"op"`
	Version     int    `json:"version"`
	Status      string `json:"status"`
	Kind        string `json:"kind"`
	Scope       string `json:"scope"`
}

// stalledPayload is the payload of task.stalled events.
type stalledPayload struct {
	TaskID  int64  `json:"taskId"`
	Title   string `json:"title"`
	Minutes int    `json:"minutes"`
	Since   string `json:"since"`
}
