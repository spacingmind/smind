package ghctx

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/forge"
)

// issueClient builds a Client whose repo view and label create are stubbed on
// the plain runner and whose issue create prints out.
func issueClient(t *testing.T, out string) (*Client, *[]stdinCall, *stubRunner) {
	t.Helper()
	plain := &stubRunner{fn: func(call stubCall) (string, error) {
		switch call.args[0] {
		case "repo":
			return repoViewJSON, nil
		case "label":
			return "", nil
		}
		t.Fatalf("unexpected gh call %v", call.args)
		return "", nil
	}}
	var calls []stdinCall
	c := New(WithRunner(plain.run), WithStdinRunner(func(_ context.Context, dir, stdin string, args ...string) (string, error) {
		calls = append(calls, stdinCall{dir, stdin, args})
		return out, nil
	}))
	return c, &calls, plain
}

func TestGhctx_CreateIssue_LabelFirstThenBodyOnStdin(t *testing.T) {
	c, calls, plain := issueClient(t, "https://github.com/spacingmind/smind/issues/42\n")
	body := "Goal 7\n$(rm -rf /)\n"
	ref, err := c.CreateIssue(context.Background(), "/w", forge.CreateIssueInput{Title: "Add a landing page", Body: body, Labels: []string{"goal:7"}})
	if err != nil {
		t.Fatalf("CreateIssue: %v", err)
	}
	if ref.Number != 42 || ref.URL != "https://github.com/spacingmind/smind/issues/42" {
		t.Fatalf("ref = %+v", ref)
	}
	labels := plain.callsWith("label")
	if len(labels) != 1 || labels[0].args[1] != "create" || labels[0].args[2] != "goal:7" || labels[0].args[len(labels[0].args)-1] != "--force" {
		t.Fatalf("label calls = %+v, want one `label create goal:7 ... --force`", labels)
	}
	want := []string{"issue", "create", "--title", "Add a landing page", "--label", "goal:7", "--body-file", "-"}
	if len(*calls) != 1 || strings.Join((*calls)[0].args, "\x00") != strings.Join(want, "\x00") || (*calls)[0].stdin != body {
		t.Fatalf("create calls = %+v, want argv %v with the body on stdin", *calls, want)
	}
}

func TestGhctx_CreateIssue_RejectsHostileURLAndBadInput(t *testing.T) {
	for _, out := range []string{
		"https://evil.example.com/spacingmind/smind/issues/5\n",
		"https://github.com/spacingmind/smind/pull/5\n",
		"",
	} {
		c, _, _ := issueClient(t, out)
		_, err := c.CreateIssue(context.Background(), "/w", forge.CreateIssueInput{Title: "t"})
		var fe *forge.Error
		if !errors.As(err, &fe) || fe.Code != forge.CodeError {
			t.Fatalf("output %q: err = %v, want forge_error", out, err)
		}
	}
	c, calls, plain := issueClient(t, "https://github.com/spacingmind/smind/issues/5")
	for _, in := range []forge.CreateIssueInput{
		{Title: " "}, {Title: "t", Labels: []string{"--repo"}}, {Title: "t", Labels: []string{"a,b"}}, {Title: "t", Labels: []string{""}},
	} {
		if _, err := c.CreateIssue(context.Background(), "/w", in); err == nil {
			t.Fatalf("CreateIssue(%+v) succeeded", in)
		}
	}
	if len(*calls) != 0 || len(plain.calls) != 0 {
		t.Fatalf("gh ran for invalid input: %+v %+v", *calls, plain.calls)
	}
}
