package mergegate

import (
	"strings"
	"testing"
)

func readyCandidate() Candidate {
	return Candidate{
		ValidationReady: true, ValidatedSHA: "abc", PRState: "open", HeadSHA: "abc",
		HeadRef: "claude/issue-1420", BaseRef: "develop", Title: "feat: auto-enqueue",
		Checks: "success", IntegrationBranch: "develop",
	}
}

func TestAutoEnqueue_PassOnExactHead_Ready(t *testing.T) {
	if ok, why := Assess(readyCandidate()); !ok {
		t.Fatalf("Assess = false (%s), want ready", why)
	}
}

func TestAutoEnqueue_HeadMovedAfterValidation_Skips(t *testing.T) {
	c := readyCandidate()
	c.HeadSHA = "def"
	if ok, why := Assess(c); ok || why != SkipHeadMoved {
		t.Fatalf("Assess = %v %q, want skip %q", ok, why, SkipHeadMoved)
	}
}

func TestAutoEnqueue_BaseNotIntegrationBranch_Skips(t *testing.T) {
	c := readyCandidate()
	c.BaseRef = "master"
	ok, why := Assess(c)
	if ok || !strings.Contains(why, "master") || !strings.Contains(why, "develop") {
		t.Fatalf("Assess = %v %q, want a skip naming both branches", ok, why)
	}
	c.IntegrationBranch = ""
	if ok, why := Assess(c); ok || why != SkipNoIntegration {
		t.Fatalf("Assess = %v %q, want %q", ok, why, SkipNoIntegration)
	}
}

func TestAutoEnqueue_ReleaseOrDraftOrChecks_Skips(t *testing.T) {
	cases := map[string]struct {
		edit func(*Candidate)
		want string
	}{
		"draft":         {func(c *Candidate) { c.Draft = true }, SkipDraft},
		"closed":        {func(c *Candidate) { c.PRState = "merged" }, SkipNotOpen},
		"release ref":   {func(c *Candidate) { c.HeadRef = "release-please--branches--master" }, SkipRelease},
		"release title": {func(c *Candidate) { c.Title = "chore(release): 1.2.0" }, SkipRelease},
		"failing":       {func(c *Candidate) { c.Checks = "failure" }, SkipChecksFailing},
		"pending":       {func(c *Candidate) { c.Checks = "pending" }, SkipChecksPending},
		"no checks":     {func(c *Candidate) { c.Checks = "none" }, SkipChecksUnknown},
		"not current": {func(c *Candidate) {
			c.ValidationReady, c.NotReadyReason = false, "a newer contract exists"
		}, SkipNotValidated + ": a newer contract exists"},
	}
	for name, tc := range cases {
		c := readyCandidate()
		tc.edit(&c)
		if ok, why := Assess(c); ok || why != tc.want {
			t.Errorf("%s: Assess = %v %q, want skip %q", name, ok, why, tc.want)
		}
	}
}

func TestIsReleasePR(t *testing.T) {
	for _, ref := range []string{"release/1.2", "Release-Please--branches--develop"} {
		if !IsReleasePR(ref, "x") {
			t.Errorf("IsReleasePR(%q) = false", ref)
		}
	}
	if IsReleasePR("claude/issue-1-v2", "fix: releases page") {
		t.Error("a task branch was taken for a release PR")
	}
}
