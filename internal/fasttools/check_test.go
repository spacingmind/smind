package fasttools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/testutil"
)

func checkTools(t *testing.T, check func(string) error) *Tools {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("check commands run with sh")
	}
	tools, _ := newTools(t, nil)
	tools.SetCommandCheck(check)
	return tools
}

// Every command is put to the command check before it runs; a refused one is
// not run and the rest still are.
func TestFastCheck_PolicyCheckedPerCommand(t *testing.T) {
	testutil.Integration(t)
	var asked []string
	tools := checkTools(t, func(cmd string) error {
		asked = append(asked, cmd)
		if strings.Contains(cmd, "touch") {
			return errors.New("refused by the permission policy")
		}
		return nil
	})
	res, err := tools.Check(context.Background(), []CheckCommand{
		{Command: "echo first"},
		{Command: "touch should-not-exist"},
		{Command: "echo third; exit 3"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 3 {
		t.Fatalf("asked = %v, want every command", asked)
	}
	if res[0].Status != CheckPassed || !strings.Contains(res[0].Output, "first") || *res[0].ExitCode != 0 {
		t.Fatalf("first = %+v", res[0])
	}
	if res[1].Status != CheckRefused || res[1].ExitCode != nil {
		t.Fatalf("refused = %+v", res[1])
	}
	if _, err := os.Stat(filepath.Join(tools.Root(), "should-not-exist")); err == nil {
		t.Fatal("a refused command ran")
	}
	if res[2].Status != CheckFailed || *res[2].ExitCode != 3 || !strings.Contains(res[2].Output, "third") {
		t.Fatalf("third = %+v", res[2])
	}
}

// With no command check set, nothing runs.
func TestFastCheck_NoCommandCheck_RefusesAll(t *testing.T) {
	tools, _ := newTools(t, nil)
	res, err := tools.Check(context.Background(), []CheckCommand{{Command: "echo hi"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Status != CheckRefused {
		t.Fatalf("got %+v", res[0])
	}
}

// A command past its timeout is killed with its process tree.
func TestFastCheck_TimeoutKillsCommand(t *testing.T) {
	testutil.Integration(t)
	tools := checkTools(t, func(string) error { return nil })
	res, err := tools.Check(context.Background(), []CheckCommand{
		{Command: "echo started; sleep 30 & wait", TimeoutSeconds: 1},
		{Command: "echo after"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Status != CheckTimeout || res[0].DurationMs > 10000 || !strings.Contains(res[0].Output, "started") {
		t.Fatalf("timeout = %+v", res[0])
	}
	if res[1].Status != CheckPassed {
		t.Fatalf("after = %+v", res[1])
	}
}

// Output past the cap keeps its end and says it was cut.
func TestFastCheck_OutputCapped(t *testing.T) {
	testutil.Integration(t)
	tools := checkTools(t, func(string) error { return nil })
	res, err := tools.Check(context.Background(), []CheckCommand{
		{Command: "i=0; while [ $i -lt 4000 ]; do echo line-$i; i=$((i+1)); done; echo LAST-LINE"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	r := res[0]
	if !r.Truncated || len(r.Output) > MaxCheckOutputBytes || !strings.HasSuffix(strings.TrimSpace(r.Output), "LAST-LINE") || strings.Contains(r.Output, "line-0\n") {
		t.Fatalf("truncated=%v len=%d tail=%q", r.Truncated, len(r.Output), r.Output[len(r.Output)-20:])
	}
}

// stopOnFailure skips the commands after the first one that does not pass.
func TestFastCheck_StopOnFailureSkipsRest(t *testing.T) {
	testutil.Integration(t)
	tools := checkTools(t, func(string) error { return nil })
	res, err := tools.Check(context.Background(), []CheckCommand{{Command: "exit 1"}, {Command: "echo never"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Status != CheckFailed || res[1].Status != CheckSkipped || res[1].Output != "" {
		t.Fatalf("got %+v", res)
	}
}

// Bad input is refused before anything runs.
func TestFastCheck_Limits(t *testing.T) {
	tools, _ := newTools(t, nil)
	tools.SetCommandCheck(func(string) error { t.Fatal("checked a bad command"); return nil })
	if _, err := tools.Check(context.Background(), nil, false); err == nil {
		t.Fatal("no commands accepted")
	}
	if _, err := tools.Check(context.Background(), make([]CheckCommand, MaxChecks+1), false); err == nil {
		t.Fatal("too many commands accepted")
	}
	res, err := tools.Check(context.Background(), []CheckCommand{
		{Command: "  "},
		{Command: "echo x", TimeoutSeconds: 601},
		{Command: strings.Repeat("x", MaxCheckCommandBytes+1)},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range res {
		if r.Status != CheckError {
			t.Fatalf("%d = %+v", i, r)
		}
	}
}

func TestCheckEnv_DropsSmindIdentity(t *testing.T) {
	env := checkEnv([]string{"PATH=/bin", "SMIND_RUN_ID=r1", "SMIND_HOME=/h", "GIT_TERMINAL_PROMPT=1"})
	got := strings.Join(env, " ")
	if strings.Contains(got, "SMIND_") || !strings.Contains(got, "PATH=/bin") || !strings.Contains(got, "GIT_TERMINAL_PROMPT=0") || strings.Contains(got, "PROMPT=1") {
		t.Fatalf("env = %v", env)
	}
}
