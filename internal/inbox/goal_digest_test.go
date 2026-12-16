package inbox

import (
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/goal"
)

func TestGoalDigestItem_LinksGoalsAndDecisions(t *testing.T) {
	it := goalDigestItem(GoalDigest{ID: 7, WorkspaceTitle: "repo", Day: "2026-12-16", At: time.Now(), Body: goal.Digest{Goals: []goal.DigestGoal{{
		GoalID: 3, Title: "Ship v2", Moved: []string{"task #9 linked"}, SpentUSD: 1.5,
		Waiting: []goal.DigestDecision{{ID: 11, Kind: goal.DecisionStalled}},
		Drafts:  []goal.DigestDecision{{ID: 12, Kind: goal.DecisionDraftApproval}},
	}}}})
	if it.Key != GoalDigestKey(7) || it.Kind != KindGoalDigest || it.Title != "Daily digest 2026-12-16: repo" {
		t.Fatalf("item = %+v", it)
	}
	if len(it.Digest) != 1 {
		t.Fatalf("digest lines = %+v", it.Digest)
	}
	l := it.Digest[0]
	if l.GoalID != 3 || l.Waiting != 1 || l.Drafts != 1 || len(l.DecisionKeys) != 2 ||
		l.DecisionKeys[0] != GoalDecisionKey(11) || l.DecisionKeys[1] != GoalDecisionKey(12) {
		t.Fatalf("digest line = %+v", l)
	}
	if it.Summary != "Ship v2: 1 moved, $1.50 spent, 1 waiting on you, 1 drafts to approve" {
		t.Fatalf("summary = %q", it.Summary)
	}
	if noWS := goalDigestItem(GoalDigest{ID: 8, Day: "2026-12-16"}); noWS.Title != "Daily digest 2026-12-16: goals without a workspace" {
		t.Fatalf("no-workspace title = %q", noWS.Title)
	}
}
