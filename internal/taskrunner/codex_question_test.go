package taskrunner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/codex"
)

func TestBuildCodexQuestionRequest_CapsAndSecretBeforeCap(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", maxQuestionText+50) + " api_key"
	opts := make([]codex.UserInputOption, maxQuestionOptions+2)
	for i := range opts {
		opts[i] = codex.UserInputOption{Label: "Opt", Description: strings.Repeat("d", maxOptionDesc+20)}
	}
	qr := BuildCodexQuestionRequest(codex.UserInputRequest{
		Questions: []codex.UserInputQuestion{
			{ID: "q1", Header: strings.Repeat("H", maxQuestionHeader+10), Question: long, IsOther: true, Options: opts},
		},
	})
	if qr.Refuse != "" || !qr.Truncated {
		t.Fatalf("qr = %+v, want non-refused truncated request", qr)
	}
	if !AsksForSecret(qr) {
		t.Fatal("AsksForSecret() = false when secret word appeared past cap")
	}
	q := qr.Questions[0]
	if len([]rune(q.Header)) != maxQuestionHeader || len([]rune(q.Text)) != maxQuestionText || len(q.Options) != maxQuestionOptions {
		t.Fatalf("caps not enforced: header=%d text=%d opts=%d", len([]rune(q.Header)), len([]rune(q.Text)), len(q.Options))
	}
	if !q.AllowOther || q.Kind != QuestionSingle {
		t.Fatalf("q = %+v, want single with AllowOther", q)
	}
}

func TestRunCodexNative_AdvertisesExperimentalOnlyWhenElicitationEnabled(t *testing.T) {
	t.Parallel()

	runWithCtx := func(t *testing.T, ctx context.Context) map[string]any {
		t.Helper()
		_, wm, _ := newTestStoreAndManager(t)
		task := newTestTaskUnder(t, wm)
		r := codexRunner(wm)
		events := make(chan Event)
		errCh := make(chan error, 1)
		qd := &fakeQD{out: QuestionOutcome{Resolution: QuestionResolvedDeclined, Answer: QuestionAnswer{Action: QuestionActionDecline}}}
		go func() {
			errCh <- r.RunPrompt(ctx, task.ID, task.ID, ProviderCodexNative, "hi", qd, PermissionSettings{}, "", "", events)
		}()
		drainEvents(events)
		if err := <-errCh; err != nil {
			t.Fatalf("RunPrompt() error = %v", err)
		}
		raw, err := os.ReadFile(filepath.Join(*task.WorktreePath, "initialize-params"))
		if err != nil {
			t.Fatalf("read initialize-params: %v", err)
		}
		var params map[string]any
		if err := json.Unmarshal(raw, &params); err != nil {
			t.Fatalf("decode initialize-params: %v", err)
		}
		return params
	}

	without := runWithCtx(t, context.Background())
	if _, ok := without["capabilities"]; ok {
		t.Fatalf("without WithElicitation sent capabilities: %v", without)
	}

	with := runWithCtx(t, WithElicitation(context.Background(), true))
	caps, ok := with["capabilities"].(map[string]any)
	if !ok || caps["experimentalApi"] != true {
		t.Fatalf("with WithElicitation(true) = %v, want capabilities.experimentalApi=true", with)
	}
}
