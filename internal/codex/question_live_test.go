//go:build liveprobe

package codex_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/acp"
	"github.com/spacingmind/smind/internal/codex"
)

// probeDeclineNote is the note the probe declines with. It is unusual on
// purpose: if it shows up in the model's reply, the note reached the model.
const probeDeclineNote = "SMIND-PROBE-DECLINE-7f3a: the user declined to answer."

// probePolicy declines every blocking question with probeDeclineNote and
// records what the real app-server sent.
type probePolicy struct {
	mu   sync.Mutex
	reqs []json.RawMessage
}

func (p *probePolicy) DecideUserInput(_ context.Context, req codex.UserInputRequest) (codex.UserInputResponse, error) {
	p.mu.Lock()
	p.reqs = append(p.reqs, append(json.RawMessage(nil), req.Raw...))
	p.mu.Unlock()
	return codex.UserInputResponse{}, &codex.DeclineError{Note: probeDeclineNote}
}

func (p *probePolicy) DecideMcpElicitation(context.Context, acp.ElicitationRequest) (acp.ElicitationResponse, error) {
	return acp.ElicitationResponse{Action: acp.ElicitationDecline}, nil
}

func (p *probePolicy) requests() []json.RawMessage {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]json.RawMessage(nil), p.reqs...)
}

// TestLiveProbe_CodexQuestionDecline is the ADR-0055 AC9 live check: ONE real
// Codex turn through `codex app-server`, using the caller's own Codex login,
// in which the model is told to ask one question through its user-input tool.
// smind declines it with the JSON-RPC error fallback (code -32000 and the
// note) and the probe reports what the real app-server did next. The three
// outcomes and what each means are in docs/orchestration.md ("Codex decline
// encoding"). Gated on the liveprobe build tag and SMIND_LIVE_PROBE=1; never
// run by CI.
//
// Model: SMIND_CODEX_PROBE_MODEL when set; otherwise no model is sent, so the
// app-server runs its own default for the logged-in account (what `codex`
// itself would run), and the probe logs model/list's default for the record.
func TestLiveProbe_CodexQuestionDecline(t *testing.T) {
	if os.Getenv("SMIND_LIVE_PROBE") != "1" {
		t.Skip("set SMIND_LIVE_PROBE=1 to make one live Codex turn")
	}
	bin := os.Getenv("SMIND_CODEX_PROBE_BIN")
	if bin == "" {
		bin = "codex"
	}
	if _, err := exec.LookPath(bin); err != nil {
		t.Skipf("%s not on PATH", bin)
	}
	model := strings.TrimSpace(os.Getenv("SMIND_CODEX_PROBE_MODEL"))

	var stderr bytes.Buffer
	policy := &probePolicy{}
	opts := []codex.Option{
		codex.WithAgentQuestions(policy),
		codex.WithPermissionPolicy(codex.AutoDenyPolicy{}),
		codex.WithThreadPolicy("on-request", "read-only"),
		codex.WithLogWriter(&stderr),
	}
	if model != "" {
		opts = append(opts, codex.WithModel(model))
	}
	c, err := codex.New([]string{bin, "app-server"}, opts...)
	if err != nil {
		t.Fatalf("start %s app-server: %v", bin, err)
	}
	t.Cleanup(func() {
		_ = c.Close()
		if s := strings.TrimSpace(stderr.String()); s != "" {
			if len(s) > 4000 {
				s = s[len(s)-4000:]
			}
			t.Logf("app-server stderr (tail):\n%s", s)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	if err := c.Initialize(ctx); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if models, err := c.ListModels(ctx); err != nil {
		t.Logf("model/list: %v", err)
	} else {
		for _, m := range models {
			if m.IsDefault {
				t.Logf("model/list default for this login: %s", m.ID)
			}
		}
	}
	if model == "" {
		t.Logf("model: none sent (the app-server's own default)")
	} else {
		t.Logf("model: %s (SMIND_CODEX_PROBE_MODEL)", model)
	}

	threadID, err := c.NewSession(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("thread/start: %v", err)
	}
	prompt := "This is a protocol test. Use your request_user_input tool exactly once to ask me one question: " +
		"\"Pick a colour\" with the options \"red\" and \"blue\". Do not run any command or edit any file. " +
		"After the tool returns, reply with one line that starts with RESULT: followed by the exact text " +
		"the tool returned to you, including any error text, verbatim."
	updates := make(chan codex.Update, 64)
	var reply strings.Builder
	done := make(chan struct{})
	go func() {
		defer close(done)
		for u := range updates {
			reply.WriteString(u.Text)
		}
	}()
	status, promptErr := c.Prompt(ctx, threadID, prompt, updates)
	<-done

	reqs := policy.requests()
	t.Logf("turn status: %q, error: %v", status, promptErr)
	t.Logf("item/tool/requestUserInput requests received: %d", len(reqs))
	for i, r := range reqs {
		t.Logf("request %d params: %s", i, r)
	}
	t.Logf("smind answered each blocking request with: {\"error\":{\"code\":%d,\"message\":%q}}", codex.ErrCodeRequestDeclined, probeDeclineNote)
	t.Logf("model reply: %s", reply.String())

	if len(reqs) == 0 {
		t.Fatalf("INCONCLUSIVE: the app-server sent no item/tool/requestUserInput, so the decline encoding was not exercised (see docs/orchestration.md, Codex decline encoding)")
	}
	var params struct {
		IsBlocking *bool `json:"isBlocking"`
	}
	if err := json.Unmarshal(reqs[0], &params); err == nil && params.IsBlocking != nil && !*params.IsBlocking {
		t.Logf("first request had isBlocking: false, so smind answered {\"answers\":{}} instead of the decline error")
	}
	if promptErr != nil {
		t.Fatalf("OUTCOME B (turn failed): the app-server ended the turn on the decline error: %v", promptErr)
	}
	if !strings.Contains(reply.String(), "SMIND-PROBE-DECLINE-7f3a") {
		t.Fatalf("OUTCOME C (note lost): the turn completed but the model's reply does not carry the decline note")
	}
	t.Logf("OUTCOME A (verified): the turn completed and the model read the decline note")
}
