package wsapi

import (
	"encoding/json"
	"reflect"
	"testing"
)

// TestProfileUpdate_FormPayloadKeepsEveryFieldItDoesNotSend (#1734): the web form (and any
// client that builds the same payload) names only the fields it shows. Every other stored
// field -- the questions setting, the limits, the tool allowlist, the brief, the fast-tools
// and code-mode switches, the worktree default -- must still be there after the save.
func TestProfileUpdate_FormPayloadKeepsEveryFieldItDoesNotSend(t *testing.T) {
	t.Parallel()
	ws := newProfileFailoverWS(t)

	target, errMsg := profileCall(t, ws, "t", "profile.create", map[string]any{"name": "target", "provider": "glm"})
	if errMsg != "" {
		t.Fatalf("create target: %s", errMsg)
	}
	child, errMsg := profileCall(t, ws, "k", "profile.create", map[string]any{"name": "child", "provider": "glm"})
	if errMsg != "" {
		t.Fatalf("create child: %s", errMsg)
	}
	full := map[string]any{
		"name": "reviewer", "provider": "claude-native", "permissionMode": "plan", "thinkingLevel": "standard",
		"model": "haiku", "notes": "before", "onRateLimit": "fallback", "fallbackProfileId": target.ID,
		"questions": "decline", "orchestrationTools": true, "instructions": "Review the diff.",
		"skills": []string{}, "childPolicy": "profiles", "childProfileIds": []int64{child.ID},
		"defaultWorktree": "none", "tools": []string{"smind"}, "maxTurns": 30, "budgetUsd": 4.5,
		"maxConcurrentRuns": 2, "stuckAfterMinutes": 45, "targetLeadCount": 3, "trainsOnData": true,
		"brief": "required", "fastTools": false, "codeMode": true,
	}
	created, errMsg := profileCall(t, ws, "c", "profile.create", full)
	if errMsg != "" {
		t.Fatalf("create: %s", errMsg)
	}

	// What the form sends for this profile when the user only edits the notes.
	form := map[string]any{
		"id": created.ID, "name": "reviewer", "provider": "claude-native", "permissionMode": "plan",
		"autoAccept": false, "agentQuestions": false, "codeMode": true, "thinkingLevel": "standard",
		"model": "haiku", "notes": "after", "onRateLimit": "fallback", "fallbackProfileId": target.ID,
		"orchestrationTools": true, "instructions": "Review the diff.", "skills": []string{},
		"childPolicy": "profiles", "childProfileIds": []int64{child.ID},
	}
	updated, errMsg := profileCall(t, ws, "u", "profile.update", form)
	if errMsg != "" {
		t.Fatalf("update: %s", errMsg)
	}
	got, errMsg := profileCall(t, ws, "g", "profile.get", map[string]any{"id": created.ID})
	if errMsg != "" {
		t.Fatalf("get: %s", errMsg)
	}

	if got.Notes != "after" {
		t.Fatalf("Notes = %q, want the edited value", got.Notes)
	}
	// Everything but the edited notes and the bumped timestamp is what it was.
	want := created
	want.Notes = "after"
	want.UpdatedAt = got.UpdatedAt
	if len(want.Skills) == 0 && len(got.Skills) == 0 {
		want.Skills = got.Skills // [] and null are the same empty list
	}
	if !reflect.DeepEqual(got, want) {
		gb, _ := json.MarshalIndent(got, "", " ")
		wb, _ := json.MarshalIndent(want, "", " ")
		t.Fatalf("a form save changed fields it does not show\n got: %s\nwant: %s", gb, wb)
	}
	if !reflect.DeepEqual(updated.Questions, "decline") {
		t.Fatalf("update result Questions = %q, want decline", updated.Questions)
	}
}
