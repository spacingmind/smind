package wsapi

import (
	"context"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/treechannel"
)

// runHeldResult is run.start's answer when a route is below the confidence
// floor (#1280): nothing was started. Question is what was asked; Posted says
// whether it reached the tree channel.
type runHeldResult struct {
	Held     bool    `json:"held"`
	Reason   string  `json:"reason"`
	Floor    float64 `json:"floor"`
	Question string  `json:"question"`
	Posted   bool    `json:"posted"`
}

// holdRoute does not start the child: it posts one question to the task tree,
// mentioning the sender's parent when it has one (otherwise the post is for the
// Human, who reads the tree), and answers held. The author is the calling seat
// for an agent caller, else the target task. A failed post (rate limit, no
// store) still returns the question, so the caller sees it.
func holdRoute(rc *requestContext, pf *preflightDeps, targetTaskID int64, r store.RunRoute, floor float64) runHeldResult {
	q := fmt.Sprintf("Route held for task #%d: profile %q chosen with confidence %.2f, below the floor %.2f (reason: %s). Confirm the profile or pick another, then send again.",
		targetTaskID, r.Profile, r.Confidence, floor, r.Reason)
	res := runHeldResult{Held: true, Reason: "route_below_floor", Floor: floor, Question: q}
	if pf == nil || pf.db == nil {
		return res
	}
	author := targetTaskID
	if rc != nil && rc.runScoped && rc.ident.taskID != 0 {
		author = rc.ident.taskID
	}
	root, err := treechannel.RootOf(pf.db, author)
	if err != nil {
		return res
	}
	var mention int64
	if t, err := pf.db.GetTask(author); err == nil && t.ParentTaskID != nil && *t.ParentTaskID != 0 {
		mention = *t.ParentTaskID
	}
	_, err = treechannel.PostMessage(context.Background(), pf.db, pf.treeLim, treechannel.PostInput{
		RootTaskID: root, AuthorTaskID: author, Body: q, MentionTask: mention,
	}, time.Now())
	res.Posted = err == nil
	return res
}
