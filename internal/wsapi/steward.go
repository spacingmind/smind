package wsapi

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/steward"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/validation"
	"github.com/spacingmind/smind/internal/workspace"
)

// The steward.* RPCs (ADR-0047 §5). A review is opened or cancelled only by
// the Human (a local or relay connection, never a run-scoped agent, and so
// never a task an automation started); reads are the Human's too. Only the
// seat's own run may read its digest or submit its verdict, bound to the
// caller's task before the one-time token is even compared. There is no
// merge, approve or accept RPC: a review's verdict is the seat's document
// and nothing else.

// stewardMethods lists every steward RPC; a test walks it.
var stewardMethods = []string{
	"steward.review", "steward.cancel", "steward.get", "steward.list",
	"steward.digest.get", "steward.verdict.submit", "steward.frame",
	"steward.label",
}

// configSteward reads the steward section on every call, so a human edit
// applies without a restart. An unreadable or invalid config means steward
// is OFF, never on. Tests replace it.
var configSteward = func() (config.StewardConfig, error) {
	cfg, err := config.Load()
	return cfg.Steward, err
}

func newStewardService(db *store.Store, bus *eventBus, val *validation.Service) *steward.Service {
	return &steward.Service{
		DB: db,
		Head: func(taskID int64) (string, error) {
			t, err := db.GetTask(taskID)
			if err == nil && taskHasNoVCS(db, t) {
				return "", workspace.ErrNoVCS
			}
			if err != nil || t.WorktreePath == nil {
				return "", fmt.Errorf("task %d has no worktree", taskID)
			}
			return workspace.GitHead(context.Background(), *t.WorktreePath)
		},
		ContractSha: func(taskID int64) string {
			rec, err := val.LatestContract(taskID)
			if err != nil {
				return ""
			}
			return rec.Sha256
		},
		Publish: func(taskID, id int64, status string) {
			if bus != nil {
				bus.Publish(Event{Topic: TopicStewardUpdated, Payload: stewardUpdatedPayload{TaskID: taskID, ReviewID: id, Status: status}})
			}
		},
	}
}

// stewardErr maps service errors onto wire codes.
func stewardErr(method string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, steward.ErrNotFound):
		return &rpcCodeError{code: codeNotFound, msg: method + ": " + err.Error(), err: err}
	case errors.Is(err, steward.ErrBadToken), errors.Is(err, steward.ErrWrongRun):
		return forbidden(method + ": " + err.Error())
	case errors.Is(err, steward.ErrVerdictExists), errors.Is(err, store.ErrStewardTokenUsed), errors.Is(err, steward.ErrInvalidVerdict):
		return &rpcCodeError{code: codeInvalid, msg: method + ": " + err.Error(), err: err}
	}
	return fmt.Errorf("%s: %w", method, err)
}

func stewardHandlers(h *stewardHost) map[string]handlerFunc {
	hs := map[string]handlerFunc{}

	hs["steward.review"] = func(ctx context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		const m = "steward.review"
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		var p struct {
			TaskID    int64    `json:"taskId"`
			CommitSHA string   `json:"commitSha"`
			Axes      []string `json:"axes"`
		}
		if err := pluginParams(m, raw, &p); err != nil {
			return nil, err
		}
		if p.TaskID <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": taskId is required"}
		}
		axes, err := parseReviewAxes(p.Axes)
		if err != nil {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error()}
		}
		return h.startReview(ctx, reviewParams{TaskID: p.TaskID, CommitSHA: p.CommitSHA, Trigger: steward.TriggerHuman, Axes: axes})
	}

	hs["steward.cancel"] = func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		const m = "steward.cancel"
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		var p struct {
			ReviewID int64 `json:"reviewId"`
		}
		if err := pluginParams(m, raw, &p); err != nil {
			return nil, err
		}
		if err := h.cancel(p.ReviewID); err != nil {
			return nil, err
		}
		v, err := h.svc.View(p.ReviewID)
		return v, stewardErr(m, err)
	}

	// steward.label records the Human's agree/disagree with a finished
	// verdict (#1284): a label for the eval harness, with no effect on the
	// review, its task or any merge. A disagree needs a reason; labelling
	// again replaces the earlier label.
	hs["steward.label"] = func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		const m = "steward.label"
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		var p struct {
			ReviewID int64  `json:"reviewId"`
			Label    string `json:"label"`
			Reason   string `json:"reason"`
		}
		if err := pluginParams(m, raw, &p); err != nil {
			return nil, err
		}
		if p.ReviewID <= 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": reviewId is required"}
		}
		if p.Label != store.ReviewLabelAgree && p.Label != store.ReviewLabelDisagree {
			return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: label must be agree or disagree, got %q", m, p.Label)}
		}
		p.Reason = strings.TrimSpace(p.Reason)
		if p.Label == store.ReviewLabelDisagree && p.Reason == "" {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": a disagree label needs a reason"}
		}
		row, err := h.db.GetStewardReview(p.ReviewID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, stewardErr(m, fmt.Errorf("steward review %d: %w", p.ReviewID, steward.ErrNotFound))
		}
		if err != nil {
			return nil, stewardErr(m, err)
		}
		if row.Verdict == "" {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": the review has no verdict to label yet"}
		}
		if _, err := h.db.RecordReviewLabel(store.ReviewLabel{Kind: store.ReviewLabelKindSteward, Subject: strconv.FormatInt(row.ID, 10),
			TaskID: row.TaskID, Judged: row.Verdict, Label: p.Label, Reason: p.Reason}, time.Now()); err != nil {
			return nil, fmt.Errorf("%s: %w", m, err)
		}
		v, err := h.svc.View(p.ReviewID)
		return v, stewardErr(m, err)
	}

	hs["steward.get"] = func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		const m = "steward.get"
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		var p struct {
			ReviewID int64 `json:"reviewId"`
		}
		if err := pluginParams(m, raw, &p); err != nil {
			return nil, err
		}
		v, err := h.svc.View(p.ReviewID)
		return v, stewardErr(m, err)
	}

	hs["steward.list"] = func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		const m = "steward.list"
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		var p struct {
			TaskID int64 `json:"taskId"`
			Limit  int   `json:"limit"`
		}
		if err := pluginParams(m, raw, &p); err != nil {
			return nil, err
		}
		l, err := h.svc.List(p.TaskID, p.Limit)
		if err != nil {
			return nil, stewardErr(m, err)
		}
		if l == nil {
			l = []steward.View{}
		}
		return l, nil
	}

	// steward.frame serves one evidence frame of a review's digest: a
	// human-only read (refuseAgent), and the file served is always the
	// digest's own path for the named frame, never a caller-supplied one.
	hs["steward.frame"] = func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		const m = "steward.frame"
		if err := refuseAgent(m, rc); err != nil {
			return nil, err
		}
		var p struct {
			ReviewID int64  `json:"reviewId"`
			Name     string `json:"name"`
		}
		if err := pluginParams(m, raw, &p); err != nil {
			return nil, err
		}
		if p.ReviewID <= 0 || p.Name == "" {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": reviewId and name are required"}
		}
		row, err := h.db.GetStewardReview(p.ReviewID)
		if err != nil {
			return nil, stewardErr(m, fmt.Errorf("steward review %d: %w", p.ReviewID, steward.ErrNotFound))
		}
		var d steward.Digest
		if strings.TrimSpace(row.DigestJSON) == "" || json.Unmarshal([]byte(row.DigestJSON), &d) != nil {
			return nil, &rpcCodeError{code: codeNotFound, msg: m + ": review has no digest"}
		}
		var item *steward.FrameInfo
		for i := range d.Frames.Items {
			if filepath.Base(d.Frames.Items[i].Path) == p.Name {
				item = &d.Frames.Items[i]
				break
			}
		}
		if item == nil {
			return nil, &rpcCodeError{code: codeNotFound, msg: m + ": no frame named " + p.Name}
		}
		buf, err := framePNG(d, *item)
		if err != nil {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": " + err.Error(), err: err}
		}
		return map[string]any{
			"contentType": "image/png",
			"data":        base64.StdEncoding.EncodeToString(buf),
			"capturedSha": item.CapturedSHA,
		}, nil
	}

	hs["steward.digest.get"] = func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		const m = "steward.digest.get"
		if rc == nil || !rc.runScoped {
			return nil, forbidden(m + " is only available to the steward seat's own run")
		}
		var p struct {
			ReviewID int64 `json:"reviewId"`
		}
		if err := pluginParams(m, raw, &p); err != nil {
			return nil, err
		}
		// The row must be this run's own open review: anything else answers
		// forbidden alike, so no other run learns whether a review exists.
		row, err := h.db.GetStewardReview(p.ReviewID)
		if err != nil || (row.Status != "pending" && row.Status != "running") || !h.ownsReview(row, rc.ident.taskID) {
			return nil, forbidden(m + " is only available to the steward seat's own run")
		}
		// A pass's seat reads only its own axis's view of the digest, the axis
		// coming from which pass its task is the seat of (ADR-0054 §3).
		if axis, ok := h.passOf(p.ReviewID, rc.ident.taskID); ok {
			d, err := h.svc.AxisDigestJSON(p.ReviewID, axis)
			return d, stewardErr(m, err)
		}
		// Only a single-seat review's own seat reads the whole digest: a failed
		// pass lookup must never fall through to it for a pass's seat.
		if row.StewardTaskID == 0 || row.StewardTaskID != rc.ident.taskID {
			return nil, forbidden(m + " is only available to the steward seat's own run")
		}
		d, err := h.svc.DigestJSON(p.ReviewID)
		return d, stewardErr(m, err)
	}

	hs["steward.verdict.submit"] = func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		const m = "steward.verdict.submit"
		if rc == nil || !rc.runScoped {
			return nil, forbidden(m + " is only available to the steward seat's own run")
		}
		var p struct {
			ReviewID   int64           `json:"reviewId"`
			Token      string          `json:"token"`
			Submission json.RawMessage `json:"submission"`
			// Verdict is the old name of Submission: refused with a hint.
			Verdict json.RawMessage `json:"verdict"`
		}
		if err := pluginParams(m, raw, &p); err != nil {
			return nil, err
		}
		if len(p.Verdict) > 0 && len(p.Submission) == 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": the verdict document goes in the `submission` parameter, not `verdict`"}
		}
		if p.ReviewID <= 0 || len(p.Submission) == 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": reviewId and submission are required"}
		}
		// Defence in depth: a Lead's run is refused here, before its token
		// is even compared.
		row, err := h.db.GetStewardReview(p.ReviewID)
		if err != nil || !h.ownsReview(row, rc.ident.taskID) {
			return nil, forbidden(m + " is only available to the steward seat's own run")
		}
		// A two-axis review is decided only through its passes: the axis comes
		// from which pass the caller's task is the seat of, never from the call.
		if axis, ok := h.passOf(p.ReviewID, rc.ident.taskID); ok {
			v, err := h.svc.SubmitPassVerdict(p.ReviewID, axis, p.Token, rc.ident.runID, p.Submission)
			return v, stewardErr(m, err)
		}
		v, err := h.svc.SubmitVerdict(p.ReviewID, p.Token, rc.ident.runID, p.Submission)
		return v, stewardErr(m, err)
	}

	return hs
}

// frameMaxBytes caps one evidence frame the daemon will read and base64.
const frameMaxBytes = 4 << 20

// ownsReview reports whether task taskID is a seat of review row: its single
// seat, or the seat of one of its open passes. Anything else is refused
// alike, so no other run learns whether a review exists.
func (h *stewardHost) ownsReview(row store.StewardReview, taskID int64) bool {
	if taskID != 0 && row.StewardTaskID == taskID {
		return true
	}
	_, ok := h.passOf(row.ID, taskID)
	return ok
}

// parseReviewAxes validates the optional `axes` of steward.review (ADR-0054
// D4): each must be standards or spec, repeats collapse, the order given is
// kept. Empty means a full review.
func parseReviewAxes(raw []string) ([]steward.Axis, error) {
	var out []steward.Axis
	seen := map[steward.Axis]bool{}
	for _, a := range raw {
		axis := steward.Axis(a)
		if axis != steward.AxisStandards && axis != steward.AxisSpec {
			return nil, fmt.Errorf("axes: %q is not standards or spec", a)
		}
		if !seen[axis] {
			seen[axis] = true
			out = append(out, axis)
		}
	}
	return out, nil
}

// framePNG reads one digest frame's bytes. The full path always comes from
// the digest, never the caller: the name only picks the digest item. The
// file must be a png that, with symlinks resolved on both ends, lies inside
// the digest's frames dir, is a regular file, and is at most 4 MiB.
func framePNG(d steward.Digest, item steward.FrameInfo) ([]byte, error) {
	name := filepath.Base(item.Path)
	if filepath.Ext(name) != ".png" {
		return nil, fmt.Errorf("frame %s is not a png", name)
	}
	file, err := filepath.EvalSymlinks(item.Path)
	if err != nil {
		return nil, fmt.Errorf("frame %s: %w", name, err)
	}
	dir, err := filepath.EvalSymlinks(d.Frames.Dir)
	if err != nil {
		return nil, fmt.Errorf("frames dir: %w", err)
	}
	rel, err := filepath.Rel(dir, file)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("frame %s is outside the frames dir", name)
	}
	info, err := os.Lstat(file)
	if err != nil {
		return nil, fmt.Errorf("frame %s: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("frame %s is not a regular file", name)
	}
	if info.Size() > frameMaxBytes {
		return nil, fmt.Errorf("frame %s is %d bytes, over the %d byte limit", name, info.Size(), frameMaxBytes)
	}
	return os.ReadFile(file)
}

// stewardObserver maps a finished run onto the auto trigger (ADR-0047 §4).
// It never blocks: the trigger's Fire spawns the review in its own
// goroutine.
type stewardObserver struct {
	host    *stewardHost
	trigger *steward.AutoTrigger
	db      *store.Store
}

func newStewardObserver(h *stewardHost, db *store.Store) *stewardObserver {
	return &stewardObserver{
		host: h,
		db:   db,
		trigger: steward.NewAutoTrigger(configSteward, func(taskID int64) {
			crash.GoFatal("wsapi.stewardAutoReview", func() {
				if _, err := h.startReview(context.Background(), reviewParams{TaskID: taskID, Trigger: steward.TriggerAuto}); err != nil {
					slog.Warn("steward auto review", "task", taskID, "err", err)
				}
			})
		}),
	}
}

// OnRunFinished hands a finished user run to the auto trigger with the facts
// it judges: the run's profile name, whether the task is a root task with a
// pushed branch and a readable head, and its workspace title.
func (o *stewardObserver) OnRunFinished(f runs.RunFinished) {
	if p := f.Purpose; p != "" && p != store.RunPurposeUser {
		return
	}
	if f.Status != "done" {
		return
	}
	task, err := o.db.GetTask(f.TaskID)
	if err != nil {
		return
	}
	name := ""
	if run, err := o.db.GetRun(f.RunID); err == nil && run.ProfileID != 0 {
		if prof, err := o.db.GetAgentProfile(run.ProfileID); err == nil {
			name = prof.Name
		}
	}
	wsTitle := ""
	if ws, err := o.db.GetWorkspace(task.WorkspaceID); err == nil {
		wsTitle = ws.Title
	}
	hasHead := false
	if task.WorktreePath != nil && !taskHasNoVCS(o.db, task) {
		if _, err := validation.GitHead(context.Background(), *task.WorktreePath); err == nil {
			hasHead = true
		}
	}
	parent := int64(0)
	if task.ParentTaskID != nil {
		parent = *task.ParentTaskID
	}
	branch := ""
	if task.Branch != nil {
		branch = *task.Branch
	}
	o.trigger.OnRunFinished(steward.RunDone{
		RunID: f.RunID, TaskID: f.TaskID, Status: f.Status, ProfileName: name,
		ParentTaskID: parent, Branch: branch, HasHead: hasHead, WorkspaceTitle: wsTitle,
	})
}
