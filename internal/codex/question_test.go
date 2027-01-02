package codex_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/acp"
	"github.com/spacingmind/smind/internal/codex"
	"github.com/spacingmind/smind/internal/taskrunner"
)

type fakeQuestionDecider struct {
	taskrunner.PermissionDecider
	decide func(ctx context.Context, req taskrunner.QuestionRequest) (taskrunner.QuestionOutcome, error)
	got    *taskrunner.QuestionRequest
}

func (f *fakeQuestionDecider) Decide(context.Context, string, []taskrunner.PermissionOption) (string, error) {
	return "", nil
}

func (f *fakeQuestionDecider) DecideQuestion(ctx context.Context, req taskrunner.QuestionRequest) (taskrunner.QuestionOutcome, error) {
	cp := req
	f.got = &cp
	if f.decide != nil {
		return f.decide(ctx, req)
	}
	if taskrunner.AsksForSecret(req) {
		return taskrunner.QuestionOutcome{
			Resolution: taskrunner.QuestionResolvedSecret,
			Answer:     taskrunner.QuestionAnswer{Action: taskrunner.QuestionActionDecline, Note: taskrunner.QuestionNoteSecret},
		}, nil
	}
	return taskrunner.QuestionOutcome{
		Resolution: taskrunner.QuestionResolvedDeclined,
		Answer:     taskrunner.QuestionAnswer{Action: taskrunner.QuestionActionDecline, Note: "declined"},
	}, nil
}

type fakeRPCResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *codex.RPCError `json:"error"`
}

func runCodexScenario(t *testing.T, scenario string, opts ...codex.Option) (string, fakeRPCResponse) {
	t.Helper()
	c, cwd := codex.NewTestClientForTest(t, scenario, opts...)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	threadID, err := c.NewSession(ctx, cwd)
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	updates := make(chan codex.Update, 16)
	if _, err := c.Prompt(ctx, threadID, "hi", updates); err != nil {
		t.Fatalf("Prompt() error = %v", err)
	}
	for range updates {
	}

	raw, err := os.ReadFile(filepath.Join(cwd, "rpc-response"))
	if err != nil {
		return cwd, fakeRPCResponse{}
	}
	var resp fakeRPCResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("decode rpc-response %q: %v", raw, err)
	}
	return cwd, resp
}

func TestCodex_InitializeAdvertisesExperimentalOnlyWhenAsk(t *testing.T) {
	t.Parallel()

	readInit := func(t *testing.T, opts ...codex.Option) map[string]any {
		t.Helper()
		cwd, _ := runCodexScenario(t, "", opts...)
		raw, err := os.ReadFile(filepath.Join(cwd, "initialize-params"))
		if err != nil {
			t.Fatalf("read initialize-params: %v", err)
		}
		var params map[string]any
		if err := json.Unmarshal(raw, &params); err != nil {
			t.Fatalf("decode initialize-params: %v", err)
		}
		return params
	}

	// Default (no WithAgentQuestions): no capabilities / experimentalApi.
	without := readInit(t)
	if _, ok := without["capabilities"]; ok {
		t.Fatalf("initialize without WithAgentQuestions sent capabilities: %v", without)
	}

	// Nil policy: still no capabilities / experimentalApi.
	withNil := readInit(t, codex.WithAgentQuestions(nil))
	if _, ok := withNil["capabilities"]; ok {
		t.Fatalf("initialize with nil WithAgentQuestions sent capabilities: %v", withNil)
	}

	// Opted-in policy: capabilities.experimentalApi == true.
	qd := &fakeQuestionDecider{}
	withOptIn := readInit(t, codex.WithAgentQuestions(taskrunner.NewCodexQuestionPolicy(qd)))
	caps, ok := withOptIn["capabilities"].(map[string]any)
	if !ok || caps["experimentalApi"] != true {
		t.Fatalf("initialize with WithAgentQuestions = %v, want capabilities.experimentalApi=true", withOptIn)
	}
}

func TestCodex_RequestUserInputAnswerShape(t *testing.T) {
	t.Parallel()

	t.Run("answered", func(t *testing.T) {
		t.Parallel()
		qd := &fakeQuestionDecider{
			decide: func(_ context.Context, req taskrunner.QuestionRequest) (taskrunner.QuestionOutcome, error) {
				if req.Source != taskrunner.QuestionSourceCodex {
					t.Fatalf("source = %q, want %q", req.Source, taskrunner.QuestionSourceCodex)
				}
				if len(req.Questions) != 2 {
					t.Fatalf("questions = %+v, want 2", req.Questions)
				}
				q0, q1 := req.Questions[0], req.Questions[1]
				if q0.ID != "q_choice" || q0.Kind != taskrunner.QuestionSingle || !q0.AllowOther || len(q0.Options) != 2 {
					t.Fatalf("q0 = %+v", q0)
				}
				if q1.ID != "q_text" || q1.Kind != taskrunner.QuestionText || q1.AllowOther || len(q1.Options) != 0 {
					t.Fatalf("q1 = %+v", q1)
				}
				return taskrunner.QuestionOutcome{
					Resolution: taskrunner.QuestionResolvedByHuman,
					Answer: taskrunner.QuestionAnswer{
						Action: taskrunner.QuestionActionAnswer,
						Answers: []taskrunner.QuestionAnswerItem{
							{QuestionID: "q_choice", OptionIDs: []string{"o0"}},
							{QuestionID: "q_text", Text: "looks clean"},
						},
					},
				}, nil
			},
		}

		_, resp := runCodexScenario(t, "request-user-input", codex.WithAgentQuestions(taskrunner.NewCodexQuestionPolicy(qd)))
		if resp.Error != nil {
			t.Fatalf("unexpected RPC error: %+v", resp.Error)
		}
		var wire codex.UserInputResponse
		if err := json.Unmarshal(resp.Result, &wire); err != nil {
			t.Fatalf("decode result %s: %v", resp.Result, err)
		}
		want := codex.UserInputResponse{
			Answers: map[string]codex.UserInputAnswer{
				"q_choice": {Answers: []string{"Blue"}},
				"q_text":   {Answers: []string{"looks clean"}},
			},
		}
		if !reflect.DeepEqual(wire, want) {
			t.Fatalf("wire response = %+v, want %+v", wire, want)
		}
	})

	t.Run("declined fallback is JSON-RPC error with note", func(t *testing.T) {
		t.Parallel()
		qd := &fakeQuestionDecider{
			decide: func(_ context.Context, _ taskrunner.QuestionRequest) (taskrunner.QuestionOutcome, error) {
				return taskrunner.QuestionOutcome{
					Resolution: taskrunner.QuestionResolvedDeclined,
					Answer:     taskrunner.QuestionAnswer{Action: taskrunner.QuestionActionDecline, Note: "not right now"},
				}, nil
			},
		}
		_, resp := runCodexScenario(t, "request-user-input-decline", codex.WithAgentQuestions(taskrunner.NewCodexQuestionPolicy(qd)))
		if resp.Error == nil || !strings.Contains(resp.Error.Message, "not right now") {
			t.Fatalf("decline response = %+v, want JSON-RPC error carrying note", resp)
		}
	})
}

func TestCodex_IsSecretRefused(t *testing.T) {
	t.Parallel()

	qd := &fakeQuestionDecider{}
	_, resp := runCodexScenario(t, "request-user-input-secret", codex.WithAgentQuestions(taskrunner.NewCodexQuestionPolicy(qd)))
	if qd.got == nil {
		t.Fatal("decider was not invoked")
	}
	if !taskrunner.AsksForSecret(*qd.got) {
		t.Fatal("AsksForSecret() = false for isSecret:true question, want true")
	}
	if resp.Error == nil || !strings.Contains(resp.Error.Message, taskrunner.QuestionNoteSecret) {
		t.Fatalf("secret response = %+v, want JSON-RPC error with secret refusal note", resp)
	}
}

func TestCodex_NonBlockingAnswersEmpty(t *testing.T) {
	t.Parallel()

	qd := &fakeQuestionDecider{
		decide: func(_ context.Context, req taskrunner.QuestionRequest) (taskrunner.QuestionOutcome, error) {
			if !req.NonBlocking {
				t.Fatal("req.NonBlocking = false, want true")
			}
			// Even if a decider returns non-empty answers, isBlocking:false
			// must still answer empty so the model continues.
			return taskrunner.QuestionOutcome{
				Resolution: taskrunner.QuestionResolvedNonBlocking,
				Answer: taskrunner.QuestionAnswer{
					Action:  taskrunner.QuestionActionAnswer,
					Answers: []taskrunner.QuestionAnswerItem{{QuestionID: "q_nb", Text: "should be ignored"}},
				},
			}, nil
		},
	}

	_, resp := runCodexScenario(t, "request-user-input-nonblocking", codex.WithAgentQuestions(taskrunner.NewCodexQuestionPolicy(qd)))
	if resp.Error != nil {
		t.Fatalf("unexpected RPC error: %+v", resp.Error)
	}
	if string(resp.Result) != `{"answers":{}}` {
		t.Fatalf("non-blocking wire result = %s, want {\"answers\":{}}", resp.Result)
	}
}

func TestCodex_McpElicitationFormMapped_UrlDeclined(t *testing.T) {
	t.Parallel()

	t.Run("form mode mapped through shared ACP form mapping", func(t *testing.T) {
		t.Parallel()
		qd := &fakeQuestionDecider{
			decide: func(_ context.Context, req taskrunner.QuestionRequest) (taskrunner.QuestionOutcome, error) {
				if req.Source != taskrunner.QuestionSourceMCP {
					t.Fatalf("source = %q, want %q", req.Source, taskrunner.QuestionSourceMCP)
				}
				if len(req.Questions) != 2 {
					t.Fatalf("questions = %+v, want 2", req.Questions)
				}
				items := make([]taskrunner.QuestionAnswerItem, 0, len(req.Questions))
				for _, q := range req.Questions {
					switch q.Header {
					case "Count":
						items = append(items, taskrunner.QuestionAnswerItem{QuestionID: q.ID, Text: "3"})
					case "Environment":
						items = append(items, taskrunner.QuestionAnswerItem{QuestionID: q.ID, OptionIDs: []string{"o1"}})
					default:
						t.Fatalf("unexpected question header %q", q.Header)
					}
				}
				return taskrunner.QuestionOutcome{
					Resolution: taskrunner.QuestionResolvedByHuman,
					Answer:     taskrunner.QuestionAnswer{Action: taskrunner.QuestionActionAnswer, Answers: items},
				}, nil
			},
		}

		_, resp := runCodexScenario(t, "mcp-elicitation-form", codex.WithAgentQuestions(taskrunner.NewCodexQuestionPolicy(qd)))
		if resp.Error != nil {
			t.Fatalf("unexpected RPC error: %+v", resp.Error)
		}
		var wire struct {
			Action  string         `json:"action"`
			Content map[string]any `json:"content"`
		}
		if err := json.Unmarshal(resp.Result, &wire); err != nil {
			t.Fatalf("decode result %s: %v", resp.Result, err)
		}
		if wire.Action != acp.ElicitationAccept || wire.Content["env"] != "stg" || wire.Content["count"] != float64(3) {
			t.Fatalf("wire response = %+v, want accept with env=stg count=3", wire)
		}
	})

	t.Run("url mode declined without invoking policy", func(t *testing.T) {
		t.Parallel()
		qd := &fakeQuestionDecider{
			decide: func(_ context.Context, _ taskrunner.QuestionRequest) (taskrunner.QuestionOutcome, error) {
				t.Fatal("policy must not be called for url-mode elicitation")
				return taskrunner.QuestionOutcome{}, nil
			},
		}
		_, resp := runCodexScenario(t, "mcp-elicitation-url", codex.WithAgentQuestions(taskrunner.NewCodexQuestionPolicy(qd)))
		if qd.got != nil {
			t.Fatal("decider was called for url-mode elicitation")
		}
		if resp.Error == nil || !strings.Contains(strings.ToLower(resp.Error.Message), "url") {
			t.Fatalf("url response = %+v, want JSON-RPC error fallback explaining url-mode decline", resp)
		}
	})
}

type mcpToolPolicy struct {
	codex.AutoDenyPolicy
	accept bool
	got    *codex.McpToolCallApprovalRequest
}

func (p mcpToolPolicy) DecideMcpToolCall(_ context.Context, req codex.McpToolCallApprovalRequest) (bool, error) {
	*p.got = req
	return p.accept, nil
}

// #1776: Codex asks to approve an MCP tool call as an elicitation. It is a
// permission, so it needs no agent-question policy.
func TestClient_McpToolCallApproval(t *testing.T) {
	t.Parallel()
	for accept, want := range map[bool]string{true: acp.ElicitationAccept, false: acp.ElicitationDecline} {
		var got codex.McpToolCallApprovalRequest
		_, resp := runCodexScenario(t, "mcp-tool-approval", codex.WithPermissionPolicy(mcpToolPolicy{accept: accept, got: &got}))
		if resp.Error != nil {
			t.Fatalf("unexpected RPC error: %+v", resp.Error)
		}
		if want := (codex.McpToolCallApprovalRequest{Server: "smind", Tool: "task_new", Input: map[string]any{"title": "t"}}); !reflect.DeepEqual(got, want) {
			t.Errorf("request = %+v, want %+v", got, want)
		}
		var wire struct {
			Action string `json:"action"`
		}
		if err := json.Unmarshal(resp.Result, &wire); err != nil || wire.Action != want {
			t.Errorf("accept=%v: result = %s (%v), want action %s", accept, resp.Result, err, want)
		}
	}
}
