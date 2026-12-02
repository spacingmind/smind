package taskrunner

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/spacingmind/smind/internal/providers"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// Re-executed test binary: never resolves or runs the installed grok.
func fakeGrok() {
	promptBytes, _ := io.ReadAll(os.Stdin)
	_ = os.WriteFile("grok-stdin", promptBytes, 0600)
	b, _ := json.Marshal(os.Args[1:])
	_ = os.WriteFile("grok-args.json", b, 0600)
	prompt, _ := os.ReadFile("grok-scenario")
	if string(prompt) == "partial" {
		fmt.Println(`{"type":"system","subtype":"init","session_id":"grok-session-1","model":"unknown"}`)
	} else {
		fmt.Println(`{"type":"system","subtype":"init","session_id":"grok-session-1","model":"grok-4.7"}`)
	}
	switch string(prompt) {
	case "hang":
		fmt.Println(`{"type":"thinking","subtype":"delta","text":"ready"}`)
		time.Sleep(time.Minute)
		return
	case "exit":
		os.Exit(7)
	case "malformed":
		fmt.Println(`{bad`)
		return
	case "bad-exit-result":
		fmt.Println(`{"type":"result","subtype":"success"}`)
		os.Exit(9)
	case "after-result":
		fmt.Println(`{"type":"result","subtype":"success"}`)
		fmt.Println(`{"type":"assistant"}`)
		return
	case "missing":
		return
	case "error":
		fmt.Println(`{"type":"result","is_error":true,"errors":["failed"]}`)
		return
	case "no-usage":
		fmt.Println(`{"type":"result","subtype":"success"}`)
		return
	case "partial":
		fmt.Println(`{"type":"result","usage":{"inputTokens":0,"outputTokens":4}}`)
		return
	}
	fmt.Println(`{"type":"thinking","subtype":"delta","text":"Thinking"}`)
	fmt.Println(`{"type":"assistant","message":{"content":[{"type":"text","text":"Hello"}]}}`)
	fmt.Println(`{"type":"tool_call","subtype":"started","call_id":"call-1","tool_call":{"function":{"name":"bash","arguments":"{\"command\":\"ls\"}"}}}`)
	fmt.Println(`{"type":"tool_call","subtype":"completed","call_id":"call-1","tool_call":{"function":{"name":"bash","arguments":"{}","result":{"success":{"stdout":"ok"}}}}}`)
	fmt.Println(`{"type":"result","subtype":"success","result":"Hello","session_id":"grok-session-1","usage":{"inputTokens":30,"cacheReadTokens":60,"cacheWriteTokens":10,"outputTokens":7,"reasoningTokens":3}}`)
}

func grokTestRunner(t *testing.T) (*Runner, int64, string) {
	t.Helper()
	wm, task := newTestTask(t, "")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := New(wm, WithProviderEnv(Provider("grok-native"), map[string]string{"TASKRUNNER_FAKE_GROK": "1"}))
	r.grokCommand = []string{self}
	return r, task.ID, *task.WorktreePath
}

func grokTurn(t *testing.T, r *Runner, taskID, chatID int64, perm PermissionSettings, level ThinkingLevel) ([]Event, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch := make(chan Event, 64)
	err := r.RunPrompt(ctx, taskID, chatID, Provider("grok-native"), "--prompt-is-data", nil, perm, level, "grok-4.7", ch)
	return drainEvents(ch), err
}

func grokArgs(t *testing.T, dir string) []string {
	t.Helper()
	b, err := os.ReadFile(dir + "/grok-args.json")
	if err != nil {
		t.Fatal(err)
	}
	var args []string
	if err = json.Unmarshal(b, &args); err != nil {
		t.Fatal(err)
	}
	return args
}
func hasGrokArg(args []string, k, v string) bool {
	for i, a := range args {
		if a == k && (v == "" || i+1 < len(args) && args[i+1] == v) {
			return true
		}
	}
	return false
}

func TestGrokNativeResume(t *testing.T) {
	r, id, dir := grokTestRunner(t)
	for turn := 0; turn < 2; turn++ {
		events, err := grokTurn(t, r, id, 101, PermissionSettings{}, ThinkingLevelLow)
		if err != nil {
			t.Fatal(err)
		}
		args := grokArgs(t, dir)
		stdin, _ := os.ReadFile(dir + "/grok-stdin")
		if string(stdin) != "--prompt-is-data" {
			t.Fatalf("stdin %q", stdin)
		}
		for k, v := range map[string]string{"--output-format": "stream-json", "--model": "grok-4.7", "--reasoning-effort": "low"} {
			if !hasGrokArg(args, k, v) {
				t.Fatalf("missing %s %s in %v", k, v, args)
			}
		}
		if !hasGrokArg(args, "-p", "") {
			t.Fatalf("not headless: %v", args)
		}
		if hasGrokArg(args, "--resume", "grok-session-1") != (turn == 1) {
			t.Fatalf("resume turn %d: %v", turn, args)
		}
		var texts string
		var usage *Usage
		tools := 0
		done := 0
		for _, e := range events {
			switch e.Type {
			case EventTypeText:
				texts += e.Text
			case EventTypeUsage:
				usage = e.Usage
			case EventTypeToolCall:
				tools++
			case EventTypeDone:
				done++
			}
		}
		if texts != "Hello" || tools != 2 || done != 1 {
			t.Fatalf("events: %+v", events)
		}
		if usage == nil || usage.Source != UsageSourceGrokResult || usage.CacheWrite == nil || *usage.CacheWrite != 10 || usage.Reasoning == nil || *usage.Reasoning != 3 || usage.Model == nil || *usage.Model != "grok-4.7" || usage.Input == nil || *usage.Input != 30 || usage.CachedInput == nil || *usage.CachedInput != 60 || usage.Output == nil || *usage.Output != 7 {
			t.Fatalf("usage %+v", usage)
		}
	}
	if _, err := grokTurn(t, r, id, 102, PermissionSettings{}, ""); err != nil {
		t.Fatal(err)
	}
	if hasGrokArg(grokArgs(t, dir), "--resume", "") {
		t.Fatal("resumed another chat")
	}
	r.sessionStore.Set(103, SessionHandle{Provider: ProviderGLM, SessionID: "foreign"})
	if _, err := grokTurn(t, r, id, 103, PermissionSettings{}, ""); err != nil {
		t.Fatal(err)
	}
	if hasGrokArg(grokArgs(t, dir), "--resume", "") {
		t.Fatal("resumed another provider")
	}
}

func TestGrokNativePermissions(t *testing.T) {
	for _, mode := range []string{"", "default", "acceptEdits", "plan", "auto", "dontAsk", "bypassPermissions"} {
		for _, aa := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%v", mode, aa), func(t *testing.T) {
				r, id, dir := grokTestRunner(t)
				if _, err := grokTurn(t, r, id, id, PermissionSettings{Mode: mode, AutoAccept: aa}, ""); err != nil {
					t.Fatal(err)
				}
				args := grokArgs(t, dir)
				want := mode
				if want == "" {
					want = "default"
				}
				if !hasGrokArg(args, "--permission-mode", want) || hasGrokArg(args, "--always-approve", "") != aa {
					t.Fatalf("args %v", args)
				}
			})
		}
	}
	r, id, _ := grokTestRunner(t)
	if _, err := grokTurn(t, r, id, id, PermissionSettings{Mode: "invented"}, ""); err == nil {
		t.Fatal("invalid mode accepted")
	}
}

func TestGrokNativeUsage(t *testing.T) {
	for _, scenario := range []string{"no-usage", "partial"} {
		t.Run(scenario, func(t *testing.T) {
			r, id, dir := grokTestRunner(t)
			_ = os.WriteFile(dir+"/grok-scenario", []byte(scenario), 0600)
			events, err := grokTurn(t, r, id, id, PermissionSettings{}, "")
			if err != nil {
				t.Fatal(err)
			}
			var u *Usage
			for _, e := range events {
				if e.Type == EventTypeUsage {
					u = e.Usage
				}
			}
			if u == nil || u.CachedInput != nil {
				t.Fatalf("usage %+v", u)
			}
			if scenario == "no-usage" {
				if u.Source != UsageSourceNotReported || u.Input != nil {
					t.Fatalf("usage %+v", u)
				}
			} else if u.Model != nil || u.Input == nil || *u.Input != 0 || u.Output == nil || *u.Output != 4 {
				t.Fatalf("usage %+v", u)
			}
		})
	}
}

func TestGrokNativeFailures(t *testing.T) {
	for _, scenario := range []string{"exit", "malformed", "missing", "error", "hang", "bad-exit-result", "after-result"} {
		t.Run(scenario, func(t *testing.T) {
			r, id, dir := grokTestRunner(t)
			_ = os.WriteFile(dir+"/grok-scenario", []byte(scenario), 0600)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			ch := make(chan Event, 64)
			errCh := make(chan error, 1)
			go func() {
				errCh <- r.RunPrompt(ctx, id, id, Provider("grok-native"), "test", nil, PermissionSettings{}, "", "", ch)
			}()
			for e := range ch {
				if scenario == "hang" && e.Type == EventTypeThinking {
					cancel()
				}
				if e.Type == EventTypeDone {
					t.Fatal("success event after failure")
				}
			}
			if err := <-errCh; err == nil {
				t.Fatal("expected failure")
			}

			h, ok := r.sessionStore.Get(id)
			if !ok || !strings.HasPrefix(h.SessionID, "grok-session") {
				t.Fatal("init session lost", h)
			}
		})
	}
}

func TestGrokNativeKeepsACP(t *testing.T) {
	wm, task := newTestTask(t, "")
	registry := providers.New()
	if err := registry.SetCustom([]providers.Spec{{ID: "grok", Command: []string{"grok", "agent", "stdio"}}}); err != nil {
		t.Fatal(err)
	}
	r := glmRunner(wm)
	r.registry = registry
	if r.RunnerKind(Provider("grok")) != providers.RunnerACP || r.RunnerKind(ProviderGrokNative) != providers.RunnerGrok {
		t.Fatal("wrong runner")
	}
	ch := make(chan Event, 64)
	if err := r.RunPrompt(context.Background(), task.ID, task.ID, Provider("grok"), "hi", nil, PermissionSettings{}, "", "", ch); err != nil {
		t.Fatal(err)
	}
	events := drainEvents(ch)
	if len(events) == 0 || events[len(events)-1].Type != EventTypeDone {
		t.Fatalf("events %+v", events)
	}
}
