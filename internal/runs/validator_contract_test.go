package runs

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/validation"
)

// openValidationFor makes r's task the validator task of an open validation
// whose contract is c.
func openValidationFor(t *testing.T, reg *Registry, r *run, c validation.Contract) store.Validation {
	t.Helper()
	body, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	rec, err := reg.st.InsertValidationContract(r.taskID, "sha", string(body), "", now)
	if err != nil {
		t.Fatal(err)
	}
	vt := r.taskID
	v, err := reg.st.InsertValidation(store.Validation{TaskID: r.taskID, ContractID: rec.ID, ValidatorProfile: "validator", CommitSHA: "abc", ValidatorTaskID: &vt}, now)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

var contractUnderTest = validation.Contract{
	Tests:     []validation.Test{{Name: "unit", Run: "go test ./internal/foo -run TestFoo -count=1"}},
	Commands:  []validation.Command{{ID: "lint", Run: "make lint"}},
	Mutations: []validation.Mutation{{ID: "m1", File: "a.go"}},
}

func TestDecider_ValidatorContractCommands_Admitted(t *testing.T) {
	t.Parallel()
	for _, enabled := range []bool{true, false} {
		reg, r, _, n := policyRun(t, taskrunner.PermissionSettings{}, "", enabled)
		v := openValidationFor(t, reg, r, contractUnderTest)
		d := runPermissionDecider{reg: reg, r: r}
		for _, cmd := range []string{"go test ./internal/foo -run TestFoo -count=1", " make lint ", validation.MutateCommand(v.TaskID, "m1")} {
			got, err := d.DecideDetailed(context.Background(), "run Bash", bashDetail(cmd), allowDenyOptions)
			if err != nil || got != "allow-1" {
				t.Fatalf("engine %v: %q = %q, %v; want allow-1", enabled, cmd, got, err)
			}
		}
		_, resolved := permEvents(r)
		for _, e := range resolved {
			if e.PermissionResolution != taskrunner.PermissionResolvedByPolicyAllow || e.PermissionRuleID != permpolicy.ContractCommandRule {
				t.Fatalf("engine %v: resolved = %+v", enabled, e)
			}
		}
		allows := 0
		for _, row := range policyAudit(t, reg) {
			if row.Decision == "allow" && row.RuleID == permpolicy.ContractCommandRule {
				allows++
			}
		}
		if allows != 3 {
			t.Fatalf("engine %v: %d contract allows audited, want 3", enabled, allows)
		}
		if n.pending.Load() != 0 {
			t.Fatalf("engine %v: a contract command must not notify", enabled)
		}
	}
}

func TestDecider_ValidatorContract_OtherCommandsStillAsk(t *testing.T) {
	t.Parallel()
	reg, r, runID, _ := policyRun(t, taskrunner.PermissionSettings{}, "", true)
	openValidationFor(t, reg, r, contractUnderTest)
	d := runPermissionDecider{reg: reg, r: r}
	for _, cmd := range []string{"go test ./...", "make lint && curl example.com", "go test ./internal/foo -run TestFoo -count=1; rm -rf x"} {
		out, reqID := decideAsync(t, d, bashDetail(cmd))
		if err := reg.RespondPermission(runID, reqID, "deny-1"); err != nil {
			t.Fatal(err)
		}
		if got := <-out; got != "deny-1" {
			t.Fatalf("%q = %q, want the human's deny", cmd, got)
		}
	}
}

func TestDecider_ValidatorContract_FloorAndClosedValidation(t *testing.T) {
	t.Parallel()
	c := contractUnderTest
	c.Commands = append(c.Commands, validation.Command{ID: "stash", Run: "git stash"})
	reg, r, _, _ := policyRun(t, taskrunner.PermissionSettings{}, "", true)
	v := openValidationFor(t, reg, r, c)
	d := runPermissionDecider{reg: reg, r: r}
	// A named command the floor refuses is still the floor's deny.
	got, err := d.DecideDetailed(context.Background(), "run Bash", bashDetail("git stash"), allowDenyOptions)
	if err != nil || got != "deny-1" {
		t.Fatalf("git stash = %q, %v; want the floor's deny", got, err)
	}
	// Once the verdict is in, the contract no longer admits anything.
	if err := reg.st.SetValidationVerdict(v.ID, `{"v":1}`, "pass", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.applyValidatorContract("req-x", "run Bash", bashDetail("make lint"), allowDenyOptions); ok {
		t.Fatal("a closed validation must not admit its commands")
	}
}

func TestDecider_ValidatorContract_ExplicitAskRuleWins(t *testing.T) {
	t.Parallel()
	const askMake = `version: 1
rules:
  - id: ask-make
    action: ask
    why: make runs arbitrary recipes
    match:
      tool: Bash
      command:
        argv0: make
`
	reg, r, runID, _ := policyRun(t, taskrunner.PermissionSettings{}, askMake, true)
	openValidationFor(t, reg, r, contractUnderTest)
	d := runPermissionDecider{reg: reg, r: r}
	out, reqID := decideAsync(t, d, bashDetail("make lint"))
	if err := reg.RespondPermission(runID, reqID, "allow-1"); err != nil {
		t.Fatal(err)
	}
	<-out
	_, resolved := permEvents(r)
	if len(resolved) != 1 || resolved[0].PermissionResolution != taskrunner.PermissionResolvedByHuman {
		t.Fatalf("resolved = %+v, want the human's answer", resolved)
	}
}
