// Package inbox is the Human console's read model (ADR-0045 §5): one list of
// what needs a person, DERIVED on every read from existing state (pending
// permission requests and agent questions, validator verdicts, stall
// alerts), plus a small table of what the Human did to each item. Nothing
// here answers, approves, merges or edits the things it lists.
package inbox

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/runs/failure"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/validation"
)

// Item kinds.
const (
	KindPermission  = "permission"
	KindQuestion    = "question"
	KindVerdict     = "verdict"
	KindReview      = "review"
	KindStall       = "stall"
	KindHostPair    = "host_pair"
	KindHostDown    = "host_down"
	KindHostRefused = "host_refused"
	KindRunFailed   = "run_failed"
	// KindHandoffBlocked is a root task whose handoff reports it is blocked (or
	// asks for a reopen or a dependency) and that no task follows (#1246).
	KindHandoffBlocked = "handoff_blocked"
	KindRunInterrupted = "run_interrupted"
	// KindStewardDecision is the digest of a Steward Mode answer (#1334): the
	// Steward allowed or denied an in-worktree ask (or failed and handed it to
	// the Human). The Human can see it here and override it.
	KindStewardDecision = "steward_decision"
	// KindPR is a change on a watched pull request (#1385): CI failed, a
	// review or comment arrived, a conflict appeared, the PR merged or closed.
	// Derived from the watch's events past its acknowledged cursor.
	KindPR               = "pr"
	KindConnectivityDown = "connectivity_down"
	// KindHostPressure is an advisory that the host is under pressure (load,
	// free space, disk), raised once per live chat (#1460). Advisory only.
	KindHostPressure = "host_pressure"
	// KindMergeReady is a PR whose validation passed at a head whose CI is green;
	// the Human can enqueue it to the merge queue (one-click action).
	KindMergeReady = "merge_ready"
	// KindLineStop is an active workspace line stop (#1432). The pull is
	// Human or agent; the release is Human-only.
	KindLineStop = "line_stop"

	// KindGoalDecision is a question about a goal only the Human answers
	// (#1579): plan approval, budget, stalled goal or draft approval. Its
	// options are fixed per sub-kind (internal/goal).
	KindGoalDecision = "goal_decision"

	// KindGoalDigest is one workspace's daily goal digest (#1582): per goal,
	// what moved, what it spent, what waits on the Human and which drafts
	// wait for approval, with links to each goal and its open decisions.
	KindGoalDigest = "goal_digest"

	// KindPluginNotice is text a plugin with the ui.notify capability put in
	// the Inbox (#1426). It carries no action: resolving it only hides it.
	KindPluginNotice = "plugin_notice"
)

// Item states.
const (
	StateNew      = "new"
	StateSeen     = "seen"
	StateSnoozed  = "snoozed"
	StateResolved = "resolved"
)

// MaxSnooze is the longest a non-permission item may be snoozed.
const MaxSnooze = 24 * time.Hour

// MaxSummary caps an item's summary.
const MaxSummary = 160

// HostDownAfter is how long a host link must be down before it earns an
// inbox row (ADR-0048 S9): a flap or a brief reconnect must not ping the
// Human.
const HostDownAfter = 5 * time.Minute

// ErrNotAllowed marks an action the rules refuse (a permission cannot be
// snoozed or resolved; a snooze is capped).
var ErrNotAllowed = errors.New("not allowed")

// Item is one inbox row.
type Item struct {
	ValidatorProfile string     `json:"validatorProfile,omitempty"`
	Key              string     `json:"key"`
	Kind             string     `json:"kind"`
	TaskID           int64      `json:"taskId,omitempty"`
	Title            string     `json:"title"`
	Summary          string     `json:"summary"`
	CreatedAt        time.Time  `json:"createdAt"`
	State            string     `json:"state"`
	SnoozedUntil     *time.Time `json:"snoozedUntil,omitempty"`
	Attention        string     `json:"attention"` // high | normal
	Resolution       string     `json:"resolution,omitempty"`
	Links            Links      `json:"links"`
	// Action is the next step of a run_failed item (failure.Action), omitted
	// for every other kind.
	Action *failure.Action `json:"action,omitempty"`
	// Axes is a two-axis review's per-pass verdicts (ADR-0054), omitted for
	// every other item, including a single-axis review. It carries only the
	// axis name, the pass's seat verdict (an ACCEPTED|CHANGES|BLOCKED enum, checked
	// when the seat submits it), its status and a daemon enum reason: never seat text.
	Axes []ItemAxis `json:"axes,omitempty"`
	// SubKind is a goal_decision's kind (plan_approval, budget, stalled,
	// draft_approval); omitted for every other item.
	SubKind string `json:"subKind,omitempty"`
	// Question is a goal_decision's whole question (Summary is clipped);
	// omitted for every other item.
	Question string `json:"question,omitempty"`
	// Options are a goal_decision's answers, fixed per sub-kind; the Human
	// picks one with inbox.act {key, option}. Omitted for every other item.
	Options []goal.Option `json:"options,omitempty"`
	// BudgetUSD is a budget decision's proposed budget.
	BudgetUSD *float64 `json:"budgetUsd,omitempty"`
	// Digest is a goal_digest's lines, one per goal; omitted for every
	// other item.
	Digest []DigestLine `json:"digest,omitempty"`
}

// DigestLine is one goal's line of a goal_digest item. GoalID opens the goal
// page; DecisionKeys are the inbox keys of its open decisions, drafts
// included.
type DigestLine struct {
	GoalID       int64    `json:"goalId"`
	Title        string   `json:"title"`
	Moved        []string `json:"moved,omitempty"`
	SpentUSD     float64  `json:"spentUsd"`
	Waiting      int      `json:"waiting"`
	Drafts       int      `json:"drafts"`
	DecisionKeys []string `json:"decisionKeys,omitempty"`
}

// ItemAxis is one pass of a two-axis review on a review item.
type ItemAxis struct {
	Axis    string `json:"axis"`
	Verdict string `json:"verdict,omitempty"`
	Status  string `json:"status"`
	// Reason is the daemon-written blocked reason of a pass that did not run to
	// a verdict (timeout, no_spec, not_run, ...): an enum, never seat text.
	Reason string `json:"reason,omitempty"`
}

// Links point at what the item is about.
type Links struct {
	TaskID              int64  `json:"taskId,omitempty"`
	RunID               string `json:"runId,omitempty"`
	PermissionRequestID string `json:"permissionRequestId,omitempty"`
	QuestionRequestID   string `json:"questionRequestId,omitempty"`
	ValidationID        int64  `json:"validationId,omitempty"`
	ReviewID            int64  `json:"reviewId,omitempty"`
	HostID              string `json:"hostId,omitempty"`
	WatchID             int64  `json:"watchId,omitempty"`
	PRNumber            int    `json:"prNumber,omitempty"`
	GoalID              int64  `json:"goalId,omitempty"`
	GoalDecisionID      int64  `json:"goalDecisionId,omitempty"`
	// PluginID is the plugin that wrote a plugin_notice item.
	PluginID string `json:"pluginId,omitempty"`
}

// Counts is what the badge reads.
type Counts struct {
	Total  int            `json:"total"`  // visible items: not resolved, not snoozed
	Unseen int            `json:"unseen"` // items in state new, plus every pending permission
	ByKind map[string]int `json:"byKind"`
}

// Filter narrows List.
type Filter struct {
	Kinds  []string
	States []string // default: new, seen (snoozed and resolved are listed only when asked for)
	Limit  int
}

// HostPair is a peer host whose pairing request awaits this human's
// approval (ADR-0048 S9). Every string is peer-supplied.
type HostPair struct {
	HostID string
	Alias  string
	Label  string
	Since  time.Time
}

// HostLinkIssue is a host link that is down or refused. Kind is "down" or
// "refused"; Code is the typed refusal (e.g. "peer_identity_changed",
// "fleet_version_unsupported") and Guidance the peer's update hint. Every
// string is peer-supplied.
type HostLinkIssue struct {
	HostID   string
	Alias    string
	Kind     string
	Code     string
	Guidance string
	Since    time.Time
}

// FailedRun is a task's latest run when it ended in error with a typed
// failure and no run has followed it (run failure classes plan, AC16). Kind is
// the failureKind, Action the daemon-built next step.
type FailedRun struct {
	RunID      string
	TaskID     int64
	Kind       string
	Action     *failure.Action
	FinishedAt time.Time
}

// BlockedHandoff is a root task's unreviewed signal handoff.
type BlockedHandoff struct {
	RunID       string
	TaskID      int64
	Outcome     string
	Summary     string
	SubmittedAt time.Time
}

// InterruptedRun is a task's latest run when a daemon restart cut it off and
// it was not auto-resumed — either because it already had side effects (held
// for a person) or because it was already an automatic resume (second
// interruption, #1207).
type InterruptedRun struct {
	RunID              string
	TaskID             int64
	SideEffects        string
	SecondInterruption bool
	FinishedAt         time.Time
}

// StewardDecision is one Steward Mode answer as the inbox sees it (#1334).
type StewardDecision struct {
	RequestID string
	TaskID    int64
	Decision  string // allow | deny | error
	Target    string
	Reason    string
	At        time.Time
}

// GoalDecision is an open goal decision as the inbox sees it (#1579).
type GoalDecision struct {
	ID        int64
	GoalID    int64
	GoalTitle string
	Kind      goal.DecisionKind
	Question  string
	BudgetUSD *float64
	At        time.Time
}

// GoalDigest is a stored daily goal digest as the inbox sees it (#1582).
type GoalDigest struct {
	ID             int64
	WorkspaceID    int64
	WorkspaceTitle string
	Day            string
	Body           goal.Digest
	At             time.Time
}

// GoalDigestKey is the key of a goal_digest item.
func GoalDigestKey(id int64) string { return fmt.Sprintf("goal_digest:%d", id) }

// GoalDecisionKey is the key of a goal_decision item.
func GoalDecisionKey(id int64) string { return fmt.Sprintf("goal_decision:%d", id) }

// ConnectivityDown is a provider host the daemon cannot reach.
type ConnectivityDown struct {
	Host     string
	Provider string
	Since    time.Time
}

// HostAdvisory is a host-pressure advisory for one live chat.
type HostAdvisory struct {
	TaskID  int64
	ChatID  int64
	Level   string // warn | red
	Summary string
	At      time.Time
}

// Review is a Steward review as the inbox sees it (ADR-0047 §5): its verdict,
// staleness and failing gates. It carries no seat text; the summary is rebuilt
// from the verdict, the head and the gate ids alone.
type Review struct {
	ID           int64
	TaskID       int64
	Verdict      string
	Status       string
	Stale        string
	ValidationID int64
	HeadSHA      string
	PRNumber     int
	FailingGates []string
	CreatedAt    time.Time
	// Axes is a two-axis review's passes (ADR-0054); nil for a single-axis review.
	Axes []ItemAxis
}

// PRChange is the newest unacknowledged change of one watched PR as the inbox
// sees it (#1385). The summary is built from ids and enums, never from review
// or log text.
type PRChange struct {
	WatchID   int64
	TaskID    int64
	PRNumber  int
	EventID   int64
	Summary   string
	Attention string // high | normal
	At        time.Time
}

// MergeReady is a PR head that passed validation and whose CI is green, ready
// to be enqueued to the merge queue. ExpectedHeadOID pins the enqueue.
type MergeReady struct {
	TaskID          int64
	PRNumber        int
	ExpectedHeadOID string
	ValidationID    int64
	At              time.Time
}

// PRKey is the key of a watch's pr item: a newer change is a new key.
func PRKey(watchID, eventID int64) string { return fmt.Sprintf("pr:%d:%d", watchID, eventID) }

// ParsePRKey splits a pr key.
func ParsePRKey(key string) (watchID, eventID int64, ok bool) {
	n, err := fmt.Sscanf(key, "pr:%d:%d", &watchID, &eventID)
	return watchID, eventID, err == nil && n == 2 && strings.HasPrefix(key, "pr:")
}

// Service derives the inbox. Every source is injected.
// LineStop is an active workspace line stop (issue #1432).
type LineStop struct {
	WorkspaceID int64
	PulledBy    string
	Reason      string
	PulledAt    time.Time
}

type Service struct {
	DB *store.Store
	// Permissions lists the live pending permission requests.
	Permissions func() []runs.PendingPermission
	// Questions lists the live pending agent questions (ADR-0055).
	Questions func() []runs.PendingQuestion
	// ResolvedQuestions lists resolved/timed-out agent questions (ADR-0055 D10).
	ResolvedQuestions func() []runs.ResolvedQuestion
	// Validations returns the newest validation view of every live task that has one.
	Validations func() ([]validation.View, error)
	// Reviews returns every task's current Steward review. Nil when steward
	// is off: nothing is derived.
	Reviews func() ([]Review, error)
	// Stalls returns the currently stalled seats (task id -> stalled since).
	Stalls func() map[int64]time.Time
	// HostPairs lists peer hosts awaiting this human's approval. Nil when
	// fleet is off: nothing is derived.
	HostPairs func() []HostPair
	// HostLinkIssues lists host links that are down or refused. Nil when
	// fleet is off: nothing is derived.
	HostLinkIssues func() []HostLinkIssue
	// FailedRuns lists tasks whose latest run failed with a typed class. Nil:
	// nothing is derived.
	FailedRuns func() []FailedRun
	// BlockedHandoffs lists the signal handoffs of root tasks nobody follows. Nil:
	// nothing is derived.
	BlockedHandoffs func() []BlockedHandoff
	// InterruptedRuns lists tasks whose latest run was interrupted by a daemon
	// restart and held for human review (side effects or second interruption).
	InterruptedRuns func() []InterruptedRun
	// StewardDecisions lists recent Steward Mode answers the Human has not
	// overridden. Nil: nothing is derived.
	StewardDecisions func() []StewardDecision
	// PRChanges lists the newest unacknowledged change of each watched PR
	// (#1385). Nil: nothing is derived.
	PRChanges func() []PRChange
	// AckPR advances a watch's acknowledged cursor to eventID: what resolving
	// a pr item does. Nil: resolving only stores the item's state.
	AckPR func(watchID, eventID int64) error
	// MergeReady lists PR heads ready to enqueue (validation passed, CI green).
	// Nil: nothing is derived.
	MergeReady func() []MergeReady
	// ConnectivityDown lists provider hosts currently unreachable. Nil: nothing derived.
	ConnectivityDown func() []ConnectivityDown
	// LineStops returns active workspace line stops. Nil: nothing derived.
	LineStops func() []LineStop
	// GoalDecisions lists the open decisions of unfinished goals (#1579).
	// Nil: nothing derived.
	GoalDecisions func() []GoalDecision
	// GoalDigests lists the recent daily goal digests (#1582). Nil: nothing
	// derived.
	GoalDigests func() []GoalDigest
	// HostAdvisories lists the host-pressure advisories raised for live chats
	// (#1460). Nil: nothing derived.
	HostAdvisories func() []HostAdvisory
	// PluginNotices lists the stored plugin notices (#1426). Nil: nothing
	// derived.
	PluginNotices func() []store.PluginNotice
	// TaskTitle names a task ("" when unknown).
	TaskTitle func(taskID int64) string
	Now       func() time.Time
	// BeforeDerive, when set, runs at the start of each derive so the caller
	// can reset per-derive caches (for example a config snapshot).
	BeforeDerive func()

	mu        sync.Mutex
	firstSeen map[string]time.Time // permission and question keys: when this process first saw them
	cache     *snapshot
	noCache   bool // test-only: fixtures mutate sources without a poke
	titles    map[int64]string
}

type snapshot struct {
	items []Item
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) title(id int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.titleLocked(id)
}

// titleLocked is title for callers that already hold s.mu.
func (s *Service) titleLocked(id int64) string {
	if id == 0 {
		return ""
	}
	if t, ok := s.titles[id]; ok {
		return t
	}
	t := ""
	if s.TaskTitle != nil {
		t = s.TaskTitle(id)
	}
	if s.titles == nil {
		s.titles = map[int64]string{}
	}
	s.titles[id] = t
	return t
}

// Invalidate drops the cached snapshot so the next read derives fresh.
func (s *Service) Invalidate() {
	s.mu.Lock()
	s.cache = nil
	s.titles = nil
	s.mu.Unlock()
}

// PermissionKey is the key of a pending permission request.
func PermissionKey(requestID string) string { return "perm:" + requestID }

// IsPermissionKey reports whether key names a permission item.
func IsPermissionKey(key string) bool { return strings.HasPrefix(key, "perm:") }

// QuestionKey is the key of a pending agent question (ADR-0055).
func QuestionKey(requestID string) string { return "ques:" + requestID }

// IsQuestionKey reports whether key names a question item.
func IsQuestionKey(key string) bool { return strings.HasPrefix(key, "ques:") }

// derive builds every current item (state not yet applied).
func (s *Service) derive() ([]Item, error) {
	if s.BeforeDerive != nil {
		s.BeforeDerive()
	}
	now := s.now()
	var items []Item

	liveQuestions := map[string]bool{}
	if s.Permissions != nil || s.Questions != nil {
		s.mu.Lock()
		if s.firstSeen == nil {
			s.firstSeen = map[string]time.Time{}
		}
		live := map[string]bool{}
		if s.Permissions != nil {
			for _, p := range s.Permissions() {
				key := PermissionKey(p.RequestID)
				live[key] = true
				if _, ok := s.firstSeen[key]; !ok {
					s.firstSeen[key] = now
				}
				items = append(items, Item{
					Key: key, Kind: KindPermission, TaskID: p.TaskID, Title: s.titleLocked(p.TaskID),
					Summary: PermissionSummary(p.Detail), CreatedAt: s.firstSeen[key], Attention: "high",
					Links: Links{TaskID: p.TaskID, RunID: p.RunID, PermissionRequestID: p.RequestID},
				})
			}
		}
		if s.Questions != nil {
			for _, q := range s.Questions() {
				liveQuestions[q.RequestID] = true
				key := QuestionKey(q.RequestID)
				live[key] = true
				if _, ok := s.firstSeen[key]; !ok {
					s.firstSeen[key] = now
				}
				items = append(items, Item{
					Key: key, Kind: KindQuestion, TaskID: q.TaskID, Title: s.titleLocked(q.TaskID),
					Summary: QuestionSummary(q.Request), CreatedAt: s.firstSeen[key], Attention: "high",
					Links: Links{TaskID: q.TaskID, RunID: q.RunID, QuestionRequestID: q.RequestID},
				})
			}
		}
		for k := range s.firstSeen {
			if !live[k] {
				delete(s.firstSeen, k)
			}
		}
		s.mu.Unlock()
	}

	if s.ResolvedQuestions != nil {
		seenResolved := map[string]bool{}
		for _, rq := range s.ResolvedQuestions() {
			if liveQuestions[rq.RequestID] || seenResolved[rq.RequestID] {
				continue
			}
			seenResolved[rq.RequestID] = true
			summary := "An agent has a question"
			if rq.Request != nil {
				summary = QuestionSummary(*rq.Request)
			}
			at := rq.ResolvedAt
			if at.IsZero() {
				at = now
			}
			items = append(items, Item{
				Key:        QuestionKey(rq.RequestID),
				Kind:       KindQuestion,
				TaskID:     rq.TaskID,
				Title:      s.title(rq.TaskID),
				Summary:    summary,
				CreatedAt:  at,
				State:      StateResolved,
				Attention:  "normal",
				Resolution: string(rq.Resolution),
				Links:      Links{TaskID: rq.TaskID, RunID: rq.RunID, QuestionRequestID: rq.RequestID},
			})
		}
	}

	// A current review replaces the task's verdict row: the review judged the
	// same work the validator did, and one row is one decision.
	reviewTasks := map[int64]bool{}
	if s.Reviews != nil {
		reviews, err := s.Reviews()
		if err != nil {
			return nil, err
		}
		for _, r := range reviews {
			if it, ok := reviewItem(r, s.title(r.TaskID)); ok {
				items = append(items, it)
				reviewTasks[r.TaskID] = true
			}
		}
	}

	// The merge_ready row supersedes the plain pass verdict row for the same
	// validation: one row is one decision, and this one carries the action.
	mergeReadyIDs := map[int64]bool{}
	var mergeReadyItems []Item
	if s.MergeReady != nil {
		for _, mr := range s.MergeReady() {
			if mr.ValidationID != 0 {
				mergeReadyIDs[mr.ValidationID] = true
			}
			head := mr.ExpectedHeadOID
			if len(head) > 12 {
				head = head[:12]
			}
			mergeReadyItems = append(mergeReadyItems, Item{
				Key:       fmt.Sprintf("merge_ready:%d:%s", mr.TaskID, mr.ExpectedHeadOID),
				Kind:      KindMergeReady,
				TaskID:    mr.TaskID,
				Title:     s.title(mr.TaskID),
				Summary:   fmt.Sprintf("PR #%d passed validation at %s and CI is green; enqueue merge", mr.PRNumber, head),
				CreatedAt: mr.At,
				Attention: "high",
				Links:     Links{TaskID: mr.TaskID, PRNumber: mr.PRNumber, ValidationID: mr.ValidationID},
				Action: &failure.Action{
					Kind:            "enqueue_merge",
					Target:          "merge_queue",
					Label:           "Enqueue merge",
					ExpectedHeadOID: mr.ExpectedHeadOID,
				},
			})
		}
	}

	if s.Validations != nil {
		views, err := s.Validations()
		if err != nil {
			return nil, err
		}
		for _, v := range views {
			if reviewTasks[v.TaskID] || mergeReadyIDs[v.ID] {
				continue
			}
			if it, ok := verdictItem(v, s.title(v.TaskID)); ok {
				items = append(items, it)
			}
		}
	}
	items = append(items, mergeReadyItems...)

	if s.Stalls != nil {
		for taskID, since := range s.Stalls() {
			items = append(items, Item{
				Key: fmt.Sprintf("stall:%d:%d", taskID, since.Unix()), Kind: KindStall, TaskID: taskID, Title: s.title(taskID),
				Summary: "This task tree has gone quiet", CreatedAt: since, Attention: "normal", Links: Links{TaskID: taskID},
			})
		}
	}

	if s.FailedRuns != nil {
		for _, fr := range s.FailedRuns() {
			if it, ok := runFailedItem(fr, s.title(fr.TaskID)); ok {
				items = append(items, it)
			}
		}
	}

	if s.BlockedHandoffs != nil {
		for _, h := range s.BlockedHandoffs() {
			summary := "The task reported " + h.Outcome
			if h.Summary != "" {
				summary += ": " + h.Summary
			}
			items = append(items, Item{
				Key: "handoff:" + h.RunID, Kind: KindHandoffBlocked, TaskID: h.TaskID, Title: s.title(h.TaskID), Summary: clip(summary, MaxSummary),
				CreatedAt: h.SubmittedAt, Attention: "high", Links: Links{TaskID: h.TaskID, RunID: h.RunID},
			})
		}
	}

	if s.InterruptedRuns != nil {
		for _, ir := range s.InterruptedRuns() {
			if it, ok := runInterruptedItem(ir, s.title(ir.TaskID)); ok {
				items = append(items, it)
			}
		}
	}

	if s.StewardDecisions != nil {
		for _, sd := range s.StewardDecisions() {
			verb := "Steward " + sd.Decision + ": "
			attention := "normal"
			if sd.Decision == "error" {
				verb, attention = "Steward failed, you were asked: ", "high"
			}
			// Reason first, then the target: the reason is the part a person needs
			// to read, and clipping must not cut it off when the target path is long
			// (issue #1471). The target is the path/command; truncate that, not the
			// reason.
			items = append(items, Item{
				Key: "stwd:" + sd.RequestID, Kind: KindStewardDecision, TaskID: sd.TaskID, Title: s.title(sd.TaskID),
				Summary: clip(verb+sd.Reason+" ("+sd.Target+")", MaxSummary), CreatedAt: sd.At, Attention: attention,
				Links: Links{TaskID: sd.TaskID, PermissionRequestID: sd.RequestID},
			})
		}
	}

	if s.PRChanges != nil {
		for _, c := range s.PRChanges() {
			items = append(items, Item{
				Key: PRKey(c.WatchID, c.EventID), Kind: KindPR, TaskID: c.TaskID, Title: s.title(c.TaskID),
				Summary: clip(c.Summary, MaxSummary), CreatedAt: c.At, Attention: c.Attention,
				Links: Links{TaskID: c.TaskID, WatchID: c.WatchID, PRNumber: c.PRNumber},
			})
		}
	}

	if s.HostPairs != nil {
		for _, p := range s.HostPairs() {
			items = append(items, Item{
				Key: KindHostPair + ":" + p.HostID, Kind: KindHostPair, Title: clip(p.Alias, MaxSummary),
				Summary:   clip("Pairing request: confirm the code on both hosts and choose what it may do", MaxSummary),
				CreatedAt: p.Since, Attention: "high", Links: Links{HostID: p.HostID},
			})
		}
	}

	if s.HostLinkIssues != nil {
		for _, is := range s.HostLinkIssues() {
			switch is.Kind {
			case "down":
				// Constant summary text: the fingerprint hashes summaries,
				// so wording that tracked the clock would churn it every read.
				if now.Sub(is.Since) <= HostDownAfter {
					continue
				}
				items = append(items, Item{
					Key: fmt.Sprintf("host_down:%s:%d", is.HostID, is.Since.Unix()), Kind: KindHostDown, Title: clip(is.Alias, MaxSummary),
					Summary: "The link to this host is down", CreatedAt: is.Since, Attention: "normal", Links: Links{HostID: is.HostID},
				})
			case "refused":
				summary := is.Guidance
				if summary == "" {
					summary = "The link was refused: " + is.Code
				}
				items = append(items, Item{
					Key: KindHostRefused + ":" + is.HostID + ":" + is.Code, Kind: KindHostRefused, Title: clip(is.Alias, MaxSummary),
					Summary: clip(summary, MaxSummary), CreatedAt: is.Since, Attention: "high", Links: Links{HostID: is.HostID},
				})
			}
		}
	}
	if s.ConnectivityDown != nil {
		for _, c := range s.ConnectivityDown() {
			// Constant summary text (fingerprint stability) and the same grace
			// as host-down to avoid flapping noise. The exact grace is an OPEN
			// DECISION (issue #1387 names "after N minutes").
			if now.Sub(c.Since) <= HostDownAfter {
				continue
			}
			title := c.Host
			if title == "" {
				title = c.Provider
			}
			if c.Provider != "" && c.Host != "" && c.Provider != c.Host {
				title = c.Provider + " (" + c.Host + ")"
			}
			items = append(items, Item{
				Key:       KindConnectivityDown + ":" + c.Host,
				Kind:      KindConnectivityDown,
				Title:     clip(title, MaxSummary),
				Summary:   "Provider unreachable since " + c.Since.UTC().Format("2006-01-02 15:04 UTC"),
				CreatedAt: c.Since,
				Attention: "high",
			})
		}
	}
	if s.LineStops != nil {
		for _, ls := range s.LineStops() {
			items = append(items, Item{
				Key:       fmt.Sprintf("line_stop:%d", ls.WorkspaceID),
				Kind:      KindLineStop,
				Title:     fmt.Sprintf("Line stopped (workspace %d)", ls.WorkspaceID),
				Summary:   clip(fmt.Sprintf("Pulled by %s: %s", ls.PulledBy, ls.Reason), MaxSummary),
				CreatedAt: ls.PulledAt,
				Attention: "high",
			})
		}
	}
	if s.GoalDecisions != nil {
		for _, d := range s.GoalDecisions() {
			items = append(items, goalDecisionItem(d))
		}
	}
	if s.GoalDigests != nil {
		for _, d := range s.GoalDigests() {
			items = append(items, goalDigestItem(d))
		}
	}
	if s.PluginNotices != nil {
		for _, n := range s.PluginNotices() {
			items = append(items, pluginNoticeItem(n))
		}
	}
	if s.HostAdvisories != nil {
		for _, h := range s.HostAdvisories() {
			attention := "normal"
			if h.Level == "red" {
				attention = "high"
			}
			items = append(items, Item{
				Key:       fmt.Sprintf("%s:%d:%d", KindHostPressure, h.ChatID, h.At.Unix()),
				Kind:      KindHostPressure,
				TaskID:    h.TaskID,
				Title:     "Host under pressure",
				Summary:   clip(h.Summary, MaxSummary),
				CreatedAt: h.At,
				Attention: attention,
				Links:     Links{TaskID: h.TaskID},
			})
		}
	}
	return items, nil
}

// runFailedItem is the inbox row of a failed run, or false when the class has
// none: cli_exited keeps the footer's Continue, a transient_429 whose retry is
// still queued is not yet a problem, and an unknown class is not guessed at.
// A human-fix class (auth_expired, model_not_in_plan, context_window_exceeded,
// session_budget_exceeded, too_many_denials, memory_limit) is high: only a person can fix
// it. The key and CreatedAt come from the run, so reads are stable.
// goalDecisionItem is a goal decision's row. Budget and stalled decisions are
// high attention: the goal is spending or idle while it waits. So is a
// cancel_window decision (#1588): its call runs when the window ends.
func goalDecisionItem(d GoalDecision) Item {
	attention := "normal"
	if d.Kind == goal.DecisionBudget || d.Kind == goal.DecisionStalled || d.Kind == goal.DecisionCancelWindow {
		attention = "high"
	}
	return Item{
		Key: GoalDecisionKey(d.ID), Kind: KindGoalDecision, Title: clip(d.GoalTitle, MaxSummary),
		Summary: clip(d.Question, MaxSummary), CreatedAt: d.At, Attention: attention,
		SubKind: string(d.Kind), Question: d.Question, Options: d.Kind.Options(), BudgetUSD: d.BudgetUSD,
		Links: Links{GoalID: d.GoalID, GoalDecisionID: d.ID},
	}
}

// PluginNoticeKey is the key of a plugin_notice item.
func PluginNoticeKey(id int64) string { return fmt.Sprintf("%s:%d", KindPluginNotice, id) }

// pluginNoticeItem is a plugin's notice. The title names the plugin, so the
// Human can tell its words from smind's.
func pluginNoticeItem(n store.PluginNotice) Item {
	return Item{
		Key:       PluginNoticeKey(n.ID),
		Kind:      KindPluginNotice,
		Title:     "[plugin " + n.PluginID + "] " + n.Title,
		Summary:   clip(n.Body, MaxSummary),
		CreatedAt: n.CreatedAt,
		Attention: "normal",
		Links:     Links{PluginID: n.PluginID},
	}
}

// goalDigestItem is a daily digest's row: one line per goal, each linking
// to the goal and its open decisions.
func goalDigestItem(d GoalDigest) Item {
	where := d.WorkspaceTitle
	if where == "" {
		where = "goals without a workspace"
	}
	lines := make([]DigestLine, 0, len(d.Body.Goals))
	for _, g := range d.Body.Goals {
		l := DigestLine{GoalID: g.GoalID, Title: clip(g.Title, MaxSummary), Moved: g.Moved, SpentUSD: g.SpentUSD, Waiting: len(g.Waiting), Drafts: len(g.Drafts)}
		for _, dec := range append(append([]goal.DigestDecision(nil), g.Waiting...), g.Drafts...) {
			l.DecisionKeys = append(l.DecisionKeys, GoalDecisionKey(dec.ID))
		}
		lines = append(lines, l)
	}
	return Item{
		Key: GoalDigestKey(d.ID), Kind: KindGoalDigest, Title: clip("Daily digest "+d.Day+": "+where, MaxSummary),
		Summary: clip(d.Body.Summary(), MaxSummary), CreatedAt: d.At, Attention: "normal", Digest: lines,
	}
}

func runFailedItem(fr FailedRun, title string) (Item, bool) {
	attention := "normal"
	switch fr.Kind {
	case failure.KindAuthExpired, failure.KindModelNotInPlan,
		failure.KindContextWindowExceeded, failure.KindSessionBudgetExceeded, failure.KindTooManyDenials, failure.KindAccountBlocked,
		failure.KindMemoryLimit:
		attention = "high"
	case failure.KindPlanWindowExhausted, failure.KindRateLimited:
	case failure.KindTransient429:
		if fr.Action != nil && fr.Action.Kind == failure.ActionAutoRetry {
			return Item{}, false
		}
	default:
		return Item{}, false
	}
	summary := "The run failed: " + fr.Kind
	if fr.Action != nil && fr.Action.Label != "" {
		summary = fr.Action.Label
	}
	return Item{
		Key: "runfail:" + fr.RunID, Kind: KindRunFailed, TaskID: fr.TaskID, Title: title, Summary: clip(summary, MaxSummary),
		CreatedAt: fr.FinishedAt, Attention: attention, Links: Links{TaskID: fr.TaskID, RunID: fr.RunID}, Action: fr.Action,
	}, true
}

func runInterruptedItem(ir InterruptedRun, title string) (Item, bool) {
	var summary string
	switch {
	case ir.SideEffects == store.SideEffectsSome:
		summary = "Run interrupted by daemon restart (may have changed things); review and continue"
	case ir.SecondInterruption:
		summary = "Run interrupted a second time after auto-resume; review and continue"
	default:
		return Item{}, false
	}
	return Item{
		Key: "runint:" + ir.RunID, Kind: KindRunInterrupted, TaskID: ir.TaskID, Title: title, Summary: clip(summary, MaxSummary),
		CreatedAt: ir.FinishedAt, Attention: "high", Links: Links{TaskID: ir.TaskID, RunID: ir.RunID},
	}, true
}

// reviewItem turns a Steward review into an inbox item, or reports that it is
// not one: an open review has no verdict yet, and a stale one (the head moved,
// the contract changed, a newer review superseded it) has dropped out. The
// summary carries only the PR, the head and the failing gate ids: the verdict
// is the chip's, and the seat's own text stays in the review card.
func reviewItem(r Review, title string) (Item, bool) {
	if r.Stale != "" {
		return Item{}, false
	}
	switch r.Verdict {
	case "ACCEPTED", "CHANGES", "BLOCKED":
	default:
		return Item{}, false
	}
	head := r.HeadSHA
	if len(head) > 7 {
		head = head[:7]
	}
	var parts []string
	if r.PRNumber > 0 {
		parts = append(parts, fmt.Sprintf("PR #%d", r.PRNumber))
	}
	if head != "" {
		if len(parts) == 0 {
			parts = append(parts, "At "+head)
		} else {
			parts = append(parts, "at "+head)
		}
	}
	summary := strings.Join(parts, " ")
	if len(r.FailingGates) > 0 {
		gates := "failing " + strings.Join(r.FailingGates, ", ")
		if summary == "" {
			summary = gates
		} else {
			summary += ": " + gates
		}
	}
	if summary == "" {
		summary = "Review finished"
	}
	attention := "normal"
	if r.Verdict == "BLOCKED" {
		attention = "high"
	}
	return Item{Key: fmt.Sprintf("review:%d", r.ID), Kind: KindReview, TaskID: r.TaskID, Title: title, Summary: clip(summary, MaxSummary),
		CreatedAt: r.CreatedAt, Attention: attention, Links: Links{TaskID: r.TaskID, ReviewID: r.ID, ValidationID: r.ValidationID},
		Axes: append([]ItemAxis(nil), r.Axes...)}, true
}

// PermissionSummary builds the redacted line a permission item shows: the tool
// kind and, for a file, its path; never the command text. The full request
// (path, diff, command) stays in the permission card. When the Steward skipped
// the ask (#1349), the reason it recorded is appended: the Human sees why the
// request came to them.
func PermissionSummary(d *taskrunner.PermissionDetail) string {
	s := permissionSummary(d)
	if d != nil && d.Policy != nil && d.Policy.RuleID == runs.StewardSkipRuleID && d.Policy.Why != "" {
		s += " (Steward skipped: " + d.Policy.Why + ")"
	}
	return clip(s, MaxSummary)
}

// permissionSummary is the tool-kind half of PermissionSummary.
func permissionSummary(d *taskrunner.PermissionDetail) string {
	if d == nil {
		return "A tool needs your permission"
	}
	switch d.Kind {
	case "execute":
		return "Run a command"
	case "write", "edit":
		verb := "Write"
		if d.Kind == "edit" {
			verb = "Edit"
		}
		if d.Path == "" {
			return verb + " a file"
		}
		return verb + " " + d.Path
	}
	return "A tool needs your permission"
}

// QuestionSummary builds the one-line summary a question item shows: the
// first question's text with line breaks folded to spaces, capped to
// MaxSummary. The full request (every question, its options) stays in the
// question card.
func QuestionSummary(req taskrunner.QuestionRequest) string {
	if len(req.Questions) == 0 || strings.TrimSpace(req.Questions[0].Text) == "" {
		return "An agent has a question"
	}
	oneLine := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(req.Questions[0].Text)
	return clip(oneLine, MaxSummary)
}

// verdictItem turns a validation view into an inbox item, or reports that it
// is not one: running validations have no verdict, and a stale one has dropped
// out. A pass is listed only when merge-ready ("awaiting a decision"); a fail,
// a blocked verdict or a scope violation is listed as needing one.
func verdictItem(v validation.View, title string) (Item, bool) {
	if v.Verdict == nil || v.Stale {
		return Item{}, false
	}
	var summary, attention string
	switch {
	case v.ScopeViolation:
		summary, attention = "The validator changed the lead's worktree", "high"
	case v.Status == validation.StatusFail:
		summary, attention = "Validation failed", "high"
	case v.Status == validation.StatusBlocked:
		summary, attention = "Validation blocked: "+v.Verdict.BlockedReason, "high"
	case v.Status == validation.StatusPass && v.MergeReady:
		summary, attention = "Validation passed at the current commit: ready for your merge decision", "normal"
	default:
		return Item{}, false
	}
	created := v.CreatedAt
	if v.FinishedAt != nil {
		created = *v.FinishedAt
	}
	return Item{ValidatorProfile: v.ValidatorProfile, Key: fmt.Sprintf("verdict:%d", v.ID), Kind: KindVerdict, TaskID: v.TaskID, Title: title, Summary: clip(summary, MaxSummary),
		CreatedAt: created, Attention: attention, Links: Links{TaskID: v.TaskID, ValidationID: v.ID}}, true
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// withState applies the stored state to the derived items. A snooze whose time
// has passed reads as new again.
func (s *Service) withState(items []Item, states []store.InboxState) []Item {
	by := make(map[string]store.InboxState, len(states))
	for _, st := range states {
		by[st.Key] = st
	}
	now := s.now()
	out := make([]Item, 0, len(items))
	for _, it := range items {
		if it.State == StateResolved {
			out = append(out, it)
			continue
		}
		it.State = StateNew
		if st, ok := by[it.Key]; ok {
			switch st.State {
			case StateSeen:
				it.State = StateSeen
			case StateResolved:
				it.State = StateResolved
			case StateSnoozed:
				if st.SnoozedUntil != nil && st.SnoozedUntil.After(now) {
					it.State, it.SnoozedUntil = StateSnoozed, st.SnoozedUntil
				}
			}
		}
		// A permission or a question is never hidden: either blocks a run.
		if (it.Kind == KindPermission || it.Kind == KindQuestion) && (it.State == StateSnoozed || it.State == StateResolved) {
			it.State, it.SnoozedUntil = StateNew, nil
		}
		out = append(out, it)
	}
	return out
}

// all derives the items with state applied and garbage-collects state rows of
// keys that no longer derive. The result is cached until Invalidate.
func (s *Service) all() ([]Item, error) {
	s.mu.Lock()
	if s.cache != nil && !s.noCache {
		out := append([]Item(nil), s.cache.items...)
		s.mu.Unlock()
		return out, nil
	}
	s.mu.Unlock()

	items, err := s.derive()
	if err != nil {
		return nil, err
	}
	states, err := s.DB.ListInboxStates()
	if err != nil {
		return nil, err
	}
	if len(states) > 0 {
		keys := make([]string, len(items))
		for i, it := range items {
			keys[i] = it.Key
		}
		if err := s.DB.DeleteInboxStatesExcept(keys); err != nil {
			return nil, err
		}
	}
	items = s.withState(items, states)
	sort.SliceStable(items, func(i, j int) bool {
		if (items[i].Attention == "high") != (items[j].Attention == "high") {
			return items[i].Attention == "high"
		}
		if !items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].CreatedAt.After(items[j].CreatedAt)
		}
		return items[i].Key < items[j].Key
	})
	s.mu.Lock()
	if s.cache == nil || s.noCache {
		s.cache = &snapshot{items: items}
	}
	out := append([]Item(nil), s.cache.items...)
	s.mu.Unlock()
	return out, nil
}

// List returns the inbox, optionally filtered.
func (s *Service) List(f Filter) ([]Item, error) {
	items, err := s.all()
	if err != nil {
		return nil, err
	}
	states := map[string]bool{StateNew: true, StateSeen: true}
	if len(f.States) > 0 {
		states = map[string]bool{}
		for _, st := range f.States {
			states[st] = true
		}
	}
	kinds := map[string]bool{}
	for _, k := range f.Kinds {
		kinds[k] = true
	}
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	out := []Item{}
	for _, it := range items {
		if !states[it.State] || (len(kinds) > 0 && !kinds[it.Kind]) {
			continue
		}
		out = append(out, it)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// Count is the badge: visible items (new or seen), and how many of them are
// unseen. Every pending permission and question counts as unseen: it is never
// quietly absorbed.
func (s *Service) Count() (Counts, error) {
	items, err := s.all()
	if err != nil {
		return Counts{}, err
	}
	c := Counts{ByKind: map[string]int{}}
	for _, it := range items {
		if it.State != StateNew && it.State != StateSeen {
			continue
		}
		c.Total++
		c.ByKind[it.Kind]++
		if it.State == StateNew || it.Kind == KindPermission || it.Kind == KindQuestion {
			c.Unseen++
		}
	}
	return c, nil
}

// Fingerprint is a hash of the visible inbox (keys, states, summaries): it
// changes exactly when what a client would render changes.
func (s *Service) Fingerprint() (string, error) {
	items, err := s.all()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, it := range items {
		fmt.Fprintf(h, "%s|%s|%s|%s|%s\n", it.Key, it.State, it.Summary, it.Attention, it.Resolution)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// MarkSeen marks keys seen. Unknown keys are ignored.
func (s *Service) MarkSeen(keys []string, actor string) error {
	return s.set(keys, StateSeen, nil, actor, false)
}

// Snooze hides non-permission, non-question items until until (at most 24 h ahead).
func (s *Service) Snooze(keys []string, until time.Time, actor string) error {
	now := s.now()
	if !until.After(now) {
		return fmt.Errorf("%w: until must be in the future", ErrNotAllowed)
	}
	if until.After(now.Add(MaxSnooze)) {
		return fmt.Errorf("%w: a snooze is at most %s", ErrNotAllowed, MaxSnooze)
	}
	return s.set(keys, StateSnoozed, &until, actor, true)
}

// Resolve marks non-permission, non-question items resolved.
func (s *Service) Resolve(keys []string, actor string) error {
	return s.set(keys, StateResolved, nil, actor, true)
}

// set validates the keys against what currently derives (an unknown key is an
// error for snooze/resolve: nothing is stored for an item that is not there)
// and writes the state. A permission or a question cannot be snoozed or
// resolved: it is only ever answered.
func (s *Service) set(keys []string, state string, until *time.Time, actor string, refusePermission bool) error {
	if len(keys) == 0 {
		return fmt.Errorf("%w: no keys", ErrNotAllowed)
	}
	if len(keys) > 200 {
		return fmt.Errorf("%w: at most 200 keys", ErrNotAllowed)
	}
	items, err := s.derive()
	if err != nil {
		return err
	}
	live := make(map[string]bool, len(items))
	for _, it := range items {
		live[it.Key] = true
	}
	var ok []string
	for _, k := range keys {
		if refusePermission && (IsPermissionKey(k) || IsQuestionKey(k)) {
			return fmt.Errorf("%w: a permission or question request cannot be %s here, only answered", ErrNotAllowed, state)
		}
		if live[k] {
			ok = append(ok, k)
		} else if state != StateSeen {
			return fmt.Errorf("%w: %q is not in the inbox", ErrNotAllowed, k)
		}
	}
	if len(ok) == 0 {
		return nil
	}
	if state == StateResolved && s.AckPR != nil {
		// Resolving a pr item advances the watch's acknowledged cursor: the
		// next change is a new item.
		for _, k := range ok {
			if w, e, isPR := ParsePRKey(k); isPR {
				if err := s.AckPR(w, e); err != nil {
					return err
				}
			}
		}
	}
	if err := s.DB.SetInboxState(ok, state, until, actor, s.now()); err != nil {
		return err
	}
	s.Invalidate()
	return nil
}
