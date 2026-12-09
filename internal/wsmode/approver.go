package wsmode

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/learning/redact"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
)

// DefaultMaxPerHour is the per-workspace cap on Steward answers in one hour; a
// request over the cap goes to the Human.
const DefaultMaxPerHour = 120

// Audit decisions the approver writes (see store.policyAuditDecisions).
const (
	DecisionAllow    = "steward_allow"
	DecisionDeny     = "steward_deny"
	DecisionError    = "steward_error"
	DecisionOverride = "steward_override"
	// DecisionSkip records why an ask in Steward Mode was not handed to the
	// Steward and so reached the Human: the scope refused it, a rule asked,
	// the hourly cap was reached, or the Human overrode the same request
	// before. Exactly one row is written per skipped ask.
	DecisionSkip = "steward_skip"
)

// JudgeInput is what the Steward judges: the request (already known to stay
// inside the task worktree), the provider's summary and the task brief.
type JudgeInput struct {
	Request permpolicy.Request
	Summary string
	Brief   string
}

// Verdict is the Steward's one-line answer.
type Verdict struct {
	Allow  bool
	Reason string
}

// Judge is the Steward seat's judgement of one in-worktree ask. An error means
// the Steward could not answer; the ask then goes to the Human.
type Judge interface {
	Judge(ctx context.Context, in JudgeInput) (Verdict, error)
}

// JudgeFunc adapts a function to Judge.
type JudgeFunc func(ctx context.Context, in JudgeInput) (Verdict, error)

// Judge implements Judge.
func (f JudgeFunc) Judge(ctx context.Context, in JudgeInput) (Verdict, error) { return f(ctx, in) }

// Store is the part of the store the approver uses; *store.Store satisfies it.
type Store interface {
	GetWorkspaceMode(workspaceID int64) (store.WorkspaceMode, error)
	AppendPolicyAudit(store.PolicyAuditRow) (int64, error)
	ListPolicyAudit(store.PolicyAuditFilter) ([]store.PolicyAuditRow, error)
}

// Options wires an Approver. Judge is required; the rest default.
type Options struct {
	Store Store
	Judge Judge
	// Brief returns the task's brief for the Judge ("" when unknown).
	Brief func(taskID int64) string
	// MaxPerHour reads the cap per workspace per hour (<=0 = DefaultMaxPerHour);
	// read on every decision so a config edit applies live.
	MaxPerHour func() int
	Now        func() time.Time
}

// Approver answers asks in Steward Mode. It is safe for concurrent use.
type Approver struct {
	o Options

	mu    sync.Mutex
	times map[int64][]time.Time // answered-at times per workspace, within the last hour
}

// NewApprover builds an Approver.
func NewApprover(o Options) *Approver {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Approver{o: o, times: map[int64][]time.Time{}}
}

// Mode reads the workspace's mode now: a switch takes effect on the next ask.
func (a *Approver) Mode(workspaceID int64) string {
	m, err := a.o.Store.GetWorkspaceMode(workspaceID)
	if err != nil {
		return Supervised // fail closed: the Human answers
	}
	return m.Mode
}

// Approve decides one ask the policy left as `ask`. handled=false means the
// Human answers: the mode is Supervised, the request leaves the task worktree
// or is Human-only, a rule asked for the Human, the cap is reached, the Human
// overrode the same command before, or the Steward errored. In Steward Mode
// every such skip is audited (steward_skip) and its reason is returned, so the
// card can show why the ask came to the Human; reason is "" in Supervised mode
// and when the Steward errored (steward_error already names that). When
// handled, allow and reason carry the Steward's answer and the audit already
// holds it.
func (a *Approver) Approve(ctx context.Context, req permpolicy.Request, summary string, askedByRule bool) (allow bool, reason string, handled bool) {
	if a == nil || a.o.Store == nil || a.o.Judge == nil || req.WorkspaceID == 0 {
		return false, "", false
	}
	if a.Mode(req.WorkspaceID) != Steward {
		return false, "", false
	}
	rd := redactorFor(req)
	target := capTarget(rd.String(permpolicy.Normalize(req)))
	// skip audits why the ask was not handed to the Steward. One row, and the
	// same reason is returned for the card; a failed append is logged (the
	// ask still goes to the Human, which is the safe answer).
	skip := func(why string) (bool, string, bool) {
		why = oneLine(rd.String(why))
		a.audit(req, DecisionSkip, target, why, 0)
		return false, why, false
	}
	if askedByRule {
		return skip("a policy rule asks the Human")
	}
	if ok, why := permpolicy.StewardScope(req); !ok {
		return skip("outside the Steward's scope: " + why)
	}
	if a.vetoed(req.WorkspaceID, req.Tool, target) {
		return skip("the Human overrode this exact request before")
	}
	if !a.admit(req.WorkspaceID) {
		return skip(fmt.Sprintf("the Steward's hourly cap is reached (%d answers)", a.maxPerHour()))
	}
	var brief string
	if a.o.Brief != nil {
		brief = a.o.Brief(req.TaskID)
	}
	started := a.o.Now()
	v, err := a.o.Judge.Judge(ctx, JudgeInput{Request: req, Summary: summary, Brief: brief})
	latencyMs := max(a.o.Now().Sub(started).Milliseconds(), 0)
	reason = oneLine(rd.String(v.Reason))
	if err != nil || (reason == "") {
		note := "the Steward did not answer"
		if err != nil {
			note = "the Steward failed: " + err.Error()
		}
		log.Printf("wsmode: workspace %d task %d: %s; asking the Human", req.WorkspaceID, req.TaskID, note)
		a.audit(req, DecisionError, target, oneLine(rd.String(note)), latencyMs)
		return false, "", false
	}
	decision := DecisionDeny
	if v.Allow {
		decision = DecisionAllow
	}
	if !a.audit(req, decision, target, reason, latencyMs) {
		// An answer nobody can see is never given: the Human decides.
		return false, "", false
	}
	return v.Allow, reason, true
}

// maxPerHour is the workspace's hourly cap on Steward answers.
func (a *Approver) maxPerHour() int {
	if a.o.MaxPerHour != nil {
		if n := a.o.MaxPerHour(); n > 0 {
			return n
		}
	}
	return DefaultMaxPerHour
}

// admit counts one answer against the workspace's hourly cap.
func (a *Approver) admit(workspaceID int64) bool {
	max := a.maxPerHour()
	now := a.o.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	kept := a.times[workspaceID][:0]
	for _, t := range a.times[workspaceID] {
		if now.Sub(t) < time.Hour {
			kept = append(kept, t)
		}
	}
	if len(kept) >= max {
		a.times[workspaceID] = kept
		return false
	}
	a.times[workspaceID] = append(kept, now)
	return true
}

// vetoed reports whether the Human overrode a Steward answer for this exact
// request (tool and normalized target) in the workspace: it then always asks.
func (a *Approver) vetoed(workspaceID int64, tool, target string) bool {
	rows, err := a.o.Store.ListPolicyAudit(store.PolicyAuditFilter{WorkspaceID: workspaceID, Decision: DecisionOverride, Limit: 500})
	if err != nil {
		return true // cannot read the Human's overrides: ask the Human
	}
	for _, r := range rows {
		if r.Tool == tool && r.Target == target {
			return true
		}
	}
	return false
}

func (a *Approver) audit(req permpolicy.Request, decision, target, reason string, latencyMs int64) bool {
	_, err := a.o.Store.AppendPolicyAudit(store.PolicyAuditRow{
		CreatedAt: a.o.Now().UTC(), RunID: req.RunID, TaskID: req.TaskID, RequestID: req.RequestID,
		Seat: req.Seat, WorkspaceID: req.WorkspaceID, Tool: req.Tool, Target: capTarget(target), Decision: decision,
		RuleID: "steward-mode", Reasons: reason, LatencyMs: latencyMs,
	})
	if err != nil {
		log.Printf("wsmode: audit append failed: %v", err)
		return false
	}
	return true
}

// Override records that the Human disagrees with the Steward's answer to
// requestID. It writes a steward_override row (same tool and target) and from
// then on that exact request is asked of the Human in this workspace. It
// returns the overridden Steward row.
func Override(st Store, workspaceID int64, requestID, actor string, now time.Time) (store.PolicyAuditRow, error) {
	rows, err := st.ListPolicyAudit(store.PolicyAuditFilter{WorkspaceID: workspaceID, Limit: 500})
	if err != nil {
		return store.PolicyAuditRow{}, err
	}
	for _, r := range rows {
		if r.RequestID != requestID || (r.Decision != DecisionAllow && r.Decision != DecisionDeny) {
			continue
		}
		if _, err := st.AppendPolicyAudit(store.PolicyAuditRow{
			CreatedAt: now.UTC(), RunID: r.RunID, TaskID: r.TaskID, RequestID: r.RequestID, Seat: r.Seat,
			WorkspaceID: workspaceID, Tool: r.Tool, Target: r.Target, Decision: DecisionOverride,
			RuleID: "steward-mode", Reasons: oneLine(fmt.Sprintf("overridden by %s (the Steward had decided %s)", actor, strings.TrimPrefix(r.Decision, "steward_"))),
		}); err != nil {
			return store.PolicyAuditRow{}, err
		}
		return r, nil
	}
	return store.PolicyAuditRow{}, fmt.Errorf("no Steward decision for request %q in workspace %d", requestID, workspaceID)
}

func redactorFor(req permpolicy.Request) *redact.Redactor {
	home := req.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	var homes []string
	if home != "" {
		homes = []string{home}
	}
	return redact.New(nil, homes)
}

func capTarget(s string) string {
	const max = 512
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
