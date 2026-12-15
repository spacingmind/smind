package wsapi

import (
	"strings"
	"testing"
)

// TestContractSubmit_RefusesCommandsOutsideValidatorPolicy (#1211): a contract
// that names a command the validator seat could not run without asking is
// refused at submit, naming the command and the rule.
func TestContractSubmit_RefusesCommandsOutsideValidatorPolicy(t *testing.T) {
	t.Parallel()
	e := newVEnv(t)
	human := &requestContext{}
	doc := func(run string) string {
		return "---\nv: 1\nmilestone: \"P1\"\nbase: origin/develop\nacs:\n  - { id: AC1, text: \"one\", covers: { tests: [TestA], commands: [C1] } }\n" +
			"tests:\n  - { name: TestA, run: \"go test ./x\" }\ncommands:\n  - { id: C1, run: \"" + run + "\" }\n---\n"
	}
	for run, want := range map[string]string{
		"git push --force origin develop": "no-force-push",
		"git stash":                       "no-stash",
		"cat ~/.smind/config.yaml":        "floor",
		"cp x /elsewhere/f":               "no-destructive-outside",
	} {
		_, err := budgetCall(t, e.api, human, "validation.contract.submit", map[string]any{"taskId": e.seatTask.ID, "source": "inline", "body": doc(run)})
		r := wantErrCode(t, err, codeInvalid)
		if !strings.Contains(r.Message, "command C1") || !strings.Contains(r.Message, want) {
			t.Errorf("%q: message = %q, want command C1 and %q", run, r.Message, want)
		}
	}
	if res := e.call(t, human, "validation.contract.submit", map[string]any{"taskId": e.seatTask.ID, "source": "inline", "body": doc("go vet ./x")}); res["version"] == nil {
		t.Fatalf("a contract with a plain command must be accepted: %v", res)
	}
}
