// Package fakeclaude is a scripted stand-in for the `claude` CLI's headless
// stream-json protocol, for tests only (never imported by production code).
// A test binary re-executes itself as the fake CLI: its TestMain calls Run
// when an env switch is set, and the Runner is pointed at os.Executable()
// (taskrunner.WithClaudeCLIPath).
package fakeclaude

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/securefile"
)

// ScenarioEnv, when set, names the scenario instead of the "scenario" file in
// the working directory -- for callers whose cwd is cleaned between runs.
const ScenarioEnv = "FAKE_CLAUDE_SCENARIO"

// ArgvLogEnv, when set, names a file every spawn appends its argv to (one
// line, arguments joined by ArgvSep), whatever the scenario: for tests that
// assert the flags of several launches (a "args" file in the working
// directory holds only the last one and only for the echo-args scenario).
const ArgvLogEnv = "FAKE_CLAUDE_ARGV_LOG"

// ReportedModeEnv, when set, is the `permissionMode` the "mode-init" scenario
// reports on its init frame instead of echoing the requested one ("-" omits
// the field, "#" reports a number): how a test plays a CLI that silently
// downgraded (or raised) the mode.
const ReportedModeEnv = "FAKE_CLAUDE_REPORTED_MODE"

// RepeatInitEnv, when set, makes the "mode-init" scenario emit its init frame twice.
const RepeatInitEnv = "FAKE_CLAUDE_REPEAT_INIT"

// ReportedEffortEnv, when set, is the `effort` the "mode-init" scenario
// reports on its init frame ("-" omits the field, "#" reports a number).
// Unset omits the field, so a CLI that reports no applied effort stays the
// default (#1061 D6).
const ReportedEffortEnv = "FAKE_CLAUDE_REPORTED_EFFORT"

// ArgvSep separates the arguments on an ArgvLogEnv line.
const ArgvSep = "\x1f"

// Run is a minimal NDJSON scripted stand-in for the `claude`
// CLI's headless stream-json protocol. Like fakeagent, its scenario comes
// from a "scenario" file in its working directory (claudecode.Client sets
// the subprocess's cmd.Dir to the task's worktree).
func Run() {
	wd, err := os.Getwd()
	if err != nil {
		os.Exit(1)
	}
	if path := os.Getenv(ArgvLogEnv); path != "" {
		if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fmt.Fprintln(f, strings.Join(os.Args[1:], ArgvSep))
			f.Close()
		}
	}
	scenario := "reply"
	if v := os.Getenv(ScenarioEnv); v != "" {
		scenario = v
	} else if data, err := os.ReadFile(filepath.Join(wd, "scenario")); err == nil {
		scenario = strings.TrimSpace(string(data))
	}

	if scenario == "resume-fails" {
		for _, a := range os.Args[1:] {
			if strings.HasPrefix(a, "--resume=") {
				// Simulate a stale/unknown session id: exit before even
				// acknowledging the initialize control_request -- matching
				// the real `claude` CLI's observed live behavior (probed
				// 2026-09-27 with a bogus --resume value): the SDK's own
				// New() fails with "connection closed", before any prompt
				// is ever sent.
				os.Exit(1)
			}
		}
		// No --resume flag: behaves exactly like "reply" -- proving the
		// runner's own fallback retry (without WithResume) succeeds.
		scenario = "reply"
	}

	stdin := bufio.NewScanner(os.Stdin)
	stdin.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	writeLine := func(v any) {
		data, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(os.Stdout, "%s\n", data)
	}

	// The client always sends an initialize control_request in New(),
	// before any prompt -- mirrors claude-agent-sdk-go's own
	// fakecli_test.go ackInitialize helper. Every scenario below assumes
	// the control channel is already established by the time it starts
	// reading the actual prompt line.
	if !stdin.Scan() {
		os.Exit(1)
	}
	var initEnv struct {
		Type      string `json:"type"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(stdin.Bytes(), &initEnv); err != nil || initEnv.Type != "control_request" {
		fmt.Fprintf(os.Stderr, "fake claude cli: expected initialize control_request, got %q\n", stdin.Text())
		os.Exit(1)
	}
	writeLine(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": initEnv.RequestID,
			"response":   map[string]any{"success": true},
		},
	})

	switch scenario {
	case "reply":
		stdin.Scan() // consume the prompt line

		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"model": "claude-fake",
				"content": []any{
					map[string]any{"type": "text", "text": "hello "},
					map[string]any{"type": "text", "text": "from claude"},
				},
			},
		})

		writeLine(map[string]any{
			"type":        "result",
			"is_error":    false,
			"num_turns":   1,
			"session_id":  "sess-1",
			"stop_reason": "end_turn",
			"result":      "done",
		})

	case "init-then-exit":
		// The CLI reports its session id (the init system message), then dies
		// before any result: what a cancelled first turn of a fork looks like.
		stdin.Scan()
		writeLine(map[string]any{"type": "system", "subtype": "init", "session_id": "fork-sess"})
		os.Exit(3)

	case "cli-exit-nonzero", "cli-exit-signal", "cli-exit-zero":
		// The CLI streams one API message's usage (two messages: the first
		// complete, the second cut off before its message_delta) and some
		// stderr, then dies before any result: exit 3, a SIGKILL, or a clean
		// exit 0 (the SDK's "cli exited before sending a result message").
		stdin.Scan() // consume the prompt line
		streamEvent := func(ev map[string]any) {
			writeLine(map[string]any{"type": "stream_event", "session_id": "sess-1", "uuid": "u", "event": ev})
		}
		streamEvent(map[string]any{"type": "message_start", "message": map[string]any{
			"model": "claude-fake",
			"usage": map[string]any{"input_tokens": 100, "cache_read_input_tokens": 40, "cache_creation_input_tokens": 10, "output_tokens": 1},
		}})
		streamEvent(map[string]any{"type": "message_delta", "usage": map[string]any{"output_tokens": 25}})
		streamEvent(map[string]any{"type": "message_start", "message": map[string]any{
			"model": "claude-fake",
			"usage": map[string]any{"input_tokens": 200, "cache_read_input_tokens": 0, "cache_creation_input_tokens": 0, "output_tokens": 2},
		}})
		fmt.Fprintln(os.Stderr, "fatal: heap out of memory")
		fmt.Fprintln(os.Stderr, "ANTHROPIC_API_KEY=sk-ant-api03-FAKEFAKEFAKEFAKEFAKEFAKE0123456789")
		// Redaction tests: echo one launch-env VALUE bare on stderr (the
		// env NAME comes from FAKE_CLAUDE_STDERR_ECHO_ENV) -- bare, so no
		// generic key=value rule can catch it and only the exact-secret
		// scrub does -- and record it in "stderr-echoed" so a test can
		// prove the echo actually ran.
		if name := os.Getenv("FAKE_CLAUDE_STDERR_ECHO_ENV"); name != "" {
			if v, ok := os.LookupEnv(name); ok && v != "" {
				fmt.Fprintln(os.Stderr, v)
				_ = os.WriteFile(filepath.Join(wd, "stderr-echoed"), []byte(v), 0o644)
			}
		}
		switch scenario {
		case "cli-exit-signal":
			if p, err := os.FindProcess(os.Getpid()); err == nil {
				_ = p.Kill()
			}
			select {} // the kill is asynchronous on some platforms
		case "cli-exit-zero":
			os.Exit(0)
		}
		os.Exit(3)

	case "cli-exit-chunks", "cli-exit-held", "cli-exit-nostderr":
		// Dies without a result like cli-exit-nonzero, but with a scripted
		// stderr: three chunks with pauses between them (chunks), a
		// grandchild that keeps the stderr pipe open for 6s after the exit
		// (held), or none at all (nostderr).
		stdin.Scan() // consume the prompt line
		writeLine(map[string]any{"type": "stream_event", "session_id": "sess-1", "uuid": "u", "event": map[string]any{"type": "message_start", "message": map[string]any{
			"model": "claude-fake", "usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
		}}})
		switch scenario {
		case "cli-exit-chunks":
			fmt.Fprintln(os.Stderr, "chunk-one")
			// The stream ends at stdout EOF: the later chunks arrive after
			// the SDK has already seen the stream close.
			_ = os.Stdout.Close()
			for _, c := range []string{"chunk-two", "chunk-three"} {
				time.Sleep(80 * time.Millisecond)
				fmt.Fprintln(os.Stderr, c)
			}
		case "cli-exit-held":
			fmt.Fprintln(os.Stderr, "held-line")
			holder := exec.Command("sleep", "6")
			holder.Stderr = os.Stderr
			_ = holder.Start()
		}
		os.Exit(3)

	case "rate-limit-rejected":
		// A rejected rate_limit_event, then a normal result.
		stdin.Scan() // consume the prompt line
		writeLine(map[string]any{
			"type": "rate_limit_event",
			"rate_limit_info": map[string]any{
				"status": "rejected", "resetsAt": 1790000000, "rateLimitType": "five_hour",
			},
			"uuid": "rl-1", "session_id": "sess-1",
		})
		writeLine(map[string]any{
			"type": "result", "is_error": false, "num_turns": 1,
			"session_id": "sess-1", "stop_reason": "end_turn", "result": "done",
		})

	case "session-limit":
		// Claude Code's refusal for an exhausted account: one short assistant
		// text, then an empty "successful" result (no tokens, no tools).
		stdin.Scan() // consume the prompt line
		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"model": "claude-fake",
				"content": []any{
					map[string]any{"type": "text", "text": "You've hit your session limit · resets 1pm (Asia/Saigon)"},
				},
			},
		})
		writeLine(map[string]any{
			"type": "result", "is_error": false, "num_turns": 0,
			"session_id": "sess-1", "stop_reason": "stop_sequence", "result": "",
		})

	case "stale-notification":
		// Resuming a session whose previous run left a background shell
		// command behind: before it handles the prompt the CLI reports the
		// command lost (task_notification) and answers that with its own
		// empty zero-turn result (observed against claude 2.1.303). The real
		// reply is the next result. The runner must not stop at the first.
		stdin.Scan() // consume the prompt line

		writeLine(map[string]any{
			"type":       "system",
			"subtype":    "task_notification",
			"task_id":    "bg-1",
			"status":     "stopped",
			"summary":    "Background shell command didn't finish before the previous session ended",
			"session_id": "sess-1",
		})
		writeLine(map[string]any{
			"type":        "result",
			"subtype":     "success",
			"is_error":    false,
			"num_turns":   0,
			"session_id":  "sess-1",
			"stop_reason": nil,
			"result":      "",
			"usage":       map[string]any{"input_tokens": 0, "output_tokens": 0},
			// Under the SDK's session the stale result repeats the previous
			// turn's modelUsage (observed live), so it is not empty.
			"modelUsage": map[string]any{"claude-fake": map[string]any{"inputTokens": 1220, "outputTokens": 185}},
		})
		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"model": "claude-fake",
				"content": []any{
					map[string]any{"type": "text", "text": "pong"},
				},
			},
		})
		writeLine(map[string]any{
			"type":        "result",
			"is_error":    false,
			"num_turns":   1,
			"session_id":  "sess-1",
			"stop_reason": "end_turn",
			"result":      "pong",
		})

	case "empty-result-no-notification":
		// A genuinely empty result with no task_notification before it (a
		// local slash command with no output): the run must end here, not
		// wait for another result.
		stdin.Scan() // consume the prompt line
		writeLine(map[string]any{
			"type":        "result",
			"is_error":    false,
			"num_turns":   0,
			"session_id":  "sess-1",
			"stop_reason": nil,
			"result":      "",
			"modelUsage":  map[string]any{},
		})

	case "usage", "usage-no-model":
		// A result carrying per-model usage and cost, for the usage event.
		stdin.Scan() // consume the prompt line
		result := map[string]any{
			"type":           "result",
			"subtype":        "success",
			"session_id":     "sess-1",
			"stop_reason":    "end_turn",
			"result":         "done",
			"total_cost_usd": 0.5,
			"modelUsage": map[string]any{
				"claude-small": map[string]any{"inputTokens": 10, "outputTokens": 5, "costUSD": 0.1, "contextWindow": 200000},
				"claude-big": map[string]any{
					"inputTokens": 100, "outputTokens": 40, "cacheReadInputTokens": 300,
					"cacheCreationInputTokens": 20, "costUSD": 0.4, "contextWindow": 1000000,
				},
			},
		}
		if scenario == "usage-no-model" {
			delete(result, "modelUsage")
			delete(result, "total_cost_usd")
		}
		writeLine(result)

	case "steer-hold":
		// Writes argv, emits one assistant line, then reads one later stdin
		// line (a mid-turn Query), echoes it as a user message, and ends
		// the turn once.
		if err := os.WriteFile(filepath.Join(wd, "args"), []byte(strings.Join(os.Args[1:], "\n")), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "fake claude cli: write args: %v\n", err)
			os.Exit(1)
		}
		if !stdin.Scan() {
			os.Exit(1)
		}
		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"model": "claude-fake",
				"content": []any{
					map[string]any{"type": "text", "text": "holding"},
				},
			},
		})
		if !stdin.Scan() {
			os.Exit(1)
		}
		line := append([]byte(nil), stdin.Bytes()...)
		if err := os.WriteFile(filepath.Join(wd, "steer-stdin"), line, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "fake claude cli: write steer-stdin: %v\n", err)
			os.Exit(1)
		}
		writeLine(map[string]any{
			"type": "user",
			"message": map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "text", "text": claudeSteerText(line)},
				},
			},
		})
		writeLine(map[string]any{
			"type":        "result",
			"is_error":    false,
			"num_turns":   1,
			"session_id":  "sess-1",
			"stop_reason": "end_turn",
			"result":      "done",
		})

	case "hang":
		stdin.Scan() // consume the prompt line, then never respond or exit
		time.Sleep(time.Hour)

	case "init-hang":
		// Emits the init system message carrying the session id, one text
		// chunk to synchronize on, then blocks forever -- so a test can
		// cancel the run after the session id exists but before the turn
		// completes, proving the handle was already stored (runClaudeNative
		// captures it from the init message, not only the result).
		stdin.Scan() // consume the prompt line
		writeLine(map[string]any{
			"type":       "system",
			"subtype":    "init",
			"session_id": "sess-1",
		})
		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"model": "claude-fake",
				"content": []any{
					map[string]any{"type": "text", "text": "before hang"},
				},
			},
		})
		// Unlike the plain "hang" scenario, block on stdin EOF rather than
		// sleeping: Close()'s stdin-close -> grace -> force-kill teardown
		// reaches this process's EOF immediately, so the test isn't slowed
		// by the grace period after a cancelled run.
		for stdin.Scan() {
		}

	case "echo-args":
		// Writes the CLI argv back to an "args" file in the working
		// directory, so a test can assert exactly which flags RunPrompt
		// spawned the CLI with (e.g. --permission-mode) --
		// the flags aren't observable through the wire protocol itself.
		if err := os.WriteFile(filepath.Join(wd, "args"), []byte(strings.Join(os.Args[1:], "\n")), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "fake claude cli: write args: %v\n", err)
			os.Exit(1)
		}
		// Dumps the dialog-timeout env var the subprocess received, so a
		// test can assert runClaudeNative wired CLAUDE_CODE_USER_DIALOG_TIMEOUT_MS
		// onto the CLI's environment -- like argv, not observable through
		// the wire protocol.
		if err := os.WriteFile(filepath.Join(wd, "env"), []byte(os.Getenv("CLAUDE_CODE_USER_DIALOG_TIMEOUT_MS")), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "fake claude cli: write env: %v\n", err)
			os.Exit(1)
		}
		// The whole environment, one KEY=value per line, for tests that assert
		// what the launch added (plugin hook env) or refused to override.
		if err := os.WriteFile(filepath.Join(wd, "env-all"), []byte(strings.Join(os.Environ(), "\n")), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "fake claude cli: write env-all: %v\n", err)
			os.Exit(1)
		}
		// And the CLAUDE_CONFIG_DIR the CLI would read its login from (a path,
		// not a secret), for the provider launch-env tests.
		if err := os.WriteFile(filepath.Join(wd, "env-config-dir"), []byte(os.Getenv("CLAUDE_CONFIG_DIR")), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "fake claude cli: write env-config-dir: %v\n", err)
			os.Exit(1)
		}
		// Same for the claude.ai-connectors opt-out, which only isolated
		// runs set.
		if err := os.WriteFile(filepath.Join(wd, "env-claudeai-mcp"), []byte(os.Getenv("ENABLE_CLAUDEAI_MCP_SERVERS")), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "fake claude cli: write env-claudeai-mcp: %v\n", err)
			os.Exit(1)
		}
		// Same for the Code Mode kill switch (issue #1105).
		if err := os.WriteFile(filepath.Join(wd, "env-code-mode"), []byte(os.Getenv("CLAUDE_CODE_EXPERIMENTAL_CODE_MODE")), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "fake claude cli: write env-code-mode: %v\n", err)
			os.Exit(1)
		}
		// When --mcp-config names a file, snapshot its contents and the
		// file/dir permission bits at spawn time (the runner removes the
		// file once the run ends), so a test can assert on them.
		for i, a := range os.Args[1:] {
			if a != "--mcp-config" || i+2 >= len(os.Args) {
				continue
			}
			cfg := os.Args[i+2]
			if data, err := os.ReadFile(cfg); err == nil {
				_ = os.WriteFile(filepath.Join(wd, "mcp-config-content"), data, 0o644)
				fi, _ := os.Stat(cfg)
				di, _ := os.Stat(filepath.Dir(cfg))
				fileMode, dirMode := fmt.Sprintf("%o", fi.Mode().Perm()), fmt.Sprintf("%o", di.Mode().Perm())
				if runtime.GOOS == "windows" {
					// No POSIX mode bits: the file must be owner-only by
					// ACL (internal/securefile); the temp dir sits under the
					// user's %TEMP% and has no mode to assert.
					fileMode, dirMode = "not-private", "n/a"
					if private, err := securefile.IsPrivate(cfg); err == nil && private {
						fileMode = "600"
					}
				}
				modes := fileMode + " " + dirMode
				_ = os.WriteFile(filepath.Join(wd, "mcp-config-modes"), []byte(modes), 0o644)
			}
		}
		// With an endpoint configured (a recipe instance), the real CLI
		// would call its API: POST /v1/messages with the auth token as a
		// Bearer header. The fake records the status so a test can prove
		// the launch env reached the CLI whole -- a real key is never in
		// play, tests use a sentinel.
		if base := os.Getenv("ANTHROPIC_BASE_URL"); base != "" {
			status := "error"
			req, err := http.NewRequest(http.MethodPost, base+"/v1/messages",
				strings.NewReader(`{"model":"fake","max_tokens":1,"messages":[{"role":"user","content":"hi"}]}`))
			if err == nil {
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+os.Getenv("ANTHROPIC_AUTH_TOKEN"))
				if resp, err := http.DefaultClient.Do(req); err == nil {
					resp.Body.Close()
					status = strconv.Itoa(resp.StatusCode)
				}
			}
			_ = os.WriteFile(filepath.Join(wd, "http-status"), []byte(status), 0o644)
		}
		stdin.Scan() // consume the prompt line
		// The raw stream-json user message, for tests asserting what the
		// prompt text carried (e.g. appended attachment blocks).
		_ = os.WriteFile(filepath.Join(wd, "prompt-line"), []byte(stdin.Text()), 0o644)
		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"role": "assistant",
				"content": []map[string]any{
					{"type": "text", "text": "ok"},
				},
			},
		})
		writeLine(map[string]any{
			"type":       "result",
			"subtype":    "success",
			"session_id": "sess-1",
			"result":     "ok",
		})

	case "system-notes":
		// An init frame with plugin problems, then informational frames at
		// several levels (one repeated), the way the 2.1.x CLI sends them.
		stdin.Scan() // consume the prompt line
		writeLine(map[string]any{
			"type": "system", "subtype": "init", "session_id": "sess-1",
			"plugin_errors": []map[string]any{{"plugin": "acme", "type": "load", "message": "manifest invalid", "path": "/private/plugin-dir"}},
		})
		for _, f := range []map[string]any{
			{"content": "just so you know", "level": "notice"},
			{"content": "a hook callback failed", "level": "warning"},
			{"content": "a hook callback failed", "level": "warning"},
		} {
			f["type"], f["subtype"], f["session_id"] = "system", "informational", "sess-1"
			writeLine(f)
		}
		writeLine(map[string]any{
			"type": "assistant", "session_id": "sess-1",
			"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "text", "text": "ok"}}},
		})
		writeLine(map[string]any{"type": "result", "subtype": "success", "session_id": "sess-1", "result": "ok"})

	case "mcp-init":
		// Emits an init system message reporting MCP server statuses the
		// way the real CLI does, so a test can assert failed servers are
		// surfaced.
		stdin.Scan() // consume the prompt line
		writeLine(map[string]any{
			"type":       "system",
			"subtype":    "init",
			"session_id": "sess-1",
			"mcp_servers": []map[string]any{
				{"name": "pw", "status": "connected"},
				{"name": "broken", "status": "failed"},
			},
		})
		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"role":    "assistant",
				"content": []map[string]any{{"type": "text", "text": "ok"}},
			},
		})
		writeLine(map[string]any{
			"type":       "result",
			"subtype":    "success",
			"session_id": "sess-1",
			"result":     "ok",
		})

	case "mode-init":
		// An init system message carrying `permissionMode` the way the real
		// CLI does (probed 2026-11-15): the mode this spawn was asked for
		// (--permission-mode), unless ReportedModeEnv overrides it. "-" omits
		// the field and "#" reports a number (a malformed value).
		stdin.Scan() // consume the prompt line
		reported := os.Getenv(ReportedModeEnv)
		if reported == "" {
			for i, a := range os.Args[1:] {
				if a == "--permission-mode" && i+2 < len(os.Args) {
					reported = os.Args[i+2]
				}
			}
		}
		initMsg := map[string]any{"type": "system", "subtype": "init", "session_id": "sess-1"}
		switch reported {
		case "-":
		case "#":
			initMsg["permissionMode"] = 7
		default:
			initMsg["permissionMode"] = reported
		}
		switch effort := os.Getenv(ReportedEffortEnv); effort {
		case "", "-":
		case "#":
			initMsg["effort"] = 7
		default:
			initMsg["effort"] = effort
		}
		writeLine(initMsg)
		if os.Getenv(RepeatInitEnv) != "" {
			writeLine(initMsg) // a second init frame inside one spawn
		}
		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"role":    "assistant",
				"content": []map[string]any{{"type": "text", "text": "ok"}},
			},
		})
		writeLine(map[string]any{
			"type":       "result",
			"subtype":    "success",
			"session_id": "sess-1",
			"result":     "ok",
		})

	case "init-with-tools", "init-clean", "init-builtin-plugins", "init-user-plugin":
		// An init system message as the real CLI emits it: the isolated
		// run must abort when it lists tools, and proceed when it lists
		// only empty collections and the CLI's built-in plugins.
		stdin.Scan() // consume the prompt line
		initMsg := map[string]any{
			"type":           "system",
			"subtype":        "init",
			"session_id":     "sess-1",
			"tools":          []any{},
			"mcp_servers":    []any{},
			"slash_commands": []any{},
			"skills":         []any{},
			"plugins":        []any{},
			"agents":         []any{"general-purpose"},
		}
		builtin := func(name string) map[string]any {
			return map[string]any{"name": name, "path": "builtin", "source": name + "@builtin"}
		}
		switch scenario {
		case "init-with-tools":
			initMsg["tools"] = []any{"Bash"}
		case "init-builtin-plugins":
			// The real CLI lists its compiled-in plugins even with
			// --setting-sources= (live-confirmed, claude 2.1.293).
			initMsg["plugins"] = []any{builtin("cc-plugin-sec-default"), builtin("cc-plugin-agents-md")}
		case "init-user-plugin":
			initMsg["plugins"] = []any{builtin("cc-plugin-sec-default"), map[string]any{"name": "mine", "path": "/home/u/.claude/plugins/mine", "source": "mine@local"}}
		}
		writeLine(initMsg)
		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"model":   "claude-fake",
				"content": []any{map[string]any{"type": "text", "text": "after init"}},
			},
		})
		if scenario == "init-with-tools" || scenario == "init-user-plugin" {
			for stdin.Scan() {
			}
			return
		}
		writeLine(map[string]any{
			"type":        "result",
			"is_error":    false,
			"session_id":  "sess-1",
			"stop_reason": "end_turn",
			"result":      "done",
		})

	case "result-error":
		stdin.Scan() // consume the prompt line
		writeLine(map[string]any{
			"type":        "result",
			"subtype":     "error_max_turns",
			"is_error":    true,
			"session_id":  "sess-1",
			"stop_reason": "tool_use",
			"result":      "max turns reached",
		})

	case "result-error-usage", "result-denials-usage":
		// The failing results above, carrying the usage the real CLI
		// reports (a billed call): the isolated run must meter it.
		stdin.Scan() // consume the prompt line
		res := map[string]any{
			"type":           "result",
			"session_id":     "sess-1",
			"total_cost_usd": 0.0339,
			"modelUsage": map[string]any{"claude-sonnet-5-5": map[string]any{
				"inputTokens": 2, "outputTokens": 494, "cacheReadInputTokens": 100, "cacheCreationInputTokens": 7099, "costUSD": 0.0339,
			}},
		}
		if scenario == "result-error-usage" {
			res["subtype"], res["is_error"], res["stop_reason"], res["result"] = "error_max_turns", true, "tool_use", "max turns reached"
		} else {
			res["is_error"], res["stop_reason"], res["result"] = false, "end_turn", "done"
			res["permission_denials"] = []any{map[string]any{"tool_name": "Bash", "tool_use_id": "t1", "tool_input": map[string]any{}}}
		}
		writeLine(res)

	case "result-permission-denials":
		stdin.Scan() // consume the prompt line
		writeLine(map[string]any{
			"type":               "result",
			"is_error":           false,
			"session_id":         "sess-1",
			"stop_reason":        "end_turn",
			"result":             "done",
			"permission_denials": []any{map[string]any{"tool_name": "Bash", "tool_use_id": "t1", "tool_input": map[string]any{}}},
		})

	case "tool-attempt":
		// An assistant turn that calls a tool (which an isolated run, with
		// --tools "", must never do), followed by more text that must never
		// reach the caller, then blocks until the CLI is killed.
		stdin.Scan() // consume the prompt line
		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"model": "claude-fake",
				"content": []any{
					map[string]any{"type": "tool_use", "id": "tool-1", "name": "Bash", "input": map[string]any{"command": "echo hi"}},
				},
			},
		})
		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"model":   "claude-fake",
				"content": []any{map[string]any{"type": "text", "text": "after the tool"}},
			},
		})
		for stdin.Scan() {
		}

	case "permission":
		// Mirrors claude-agent-sdk-go's own fakecli_test.go
		// "streaming_and_permission" scenario: issues a real can_use_tool
		// control request and streams back which behavior the client
		// decided on, proving Runner's PermissionDecider wiring drives a
		// real control-request round trip end to end.
		stdin.Scan() // consume the prompt line

		writeLine(map[string]any{
			"type":       "control_request",
			"request_id": "req-1",
			"request": map[string]any{
				"subtype":     "can_use_tool",
				"tool_name":   "Bash",
				"input":       map[string]any{"command": permissionCommand()},
				"tool_use_id": "tool-1",
			},
		})

		stdin.Scan()
		var resp struct {
			Response struct {
				Response struct {
					Behavior string `json:"behavior"`
				} `json:"response"`
			} `json:"response"`
		}
		_ = json.Unmarshal(stdin.Bytes(), &resp)
		behavior := resp.Response.Response.Behavior
		if behavior == "" {
			behavior = "unknown"
		}

		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"model": "claude-fake",
				"content": []any{
					map[string]any{"type": "text", "text": "chose:" + behavior},
				},
			},
		})

		writeLine(map[string]any{
			"type":        "result",
			"is_error":    false,
			"num_turns":   1,
			"session_id":  "sess-1",
			"stop_reason": "end_turn",
			"result":      "done",
		})

	case "tool_call":
		// Exercises every new claudecode.Message kind
		// (removed 2026-12-09, see git history) added support for:
		// a ThinkingBlock, two ToolUseBlocks (one that later succeeds, one
		// that later fails), and their matching ToolResultBlocks arriving
		// on a subsequent "user" message -- proving Runner's claudeEvents
		// translates each into its own taskrunner.EventType.
		stdin.Scan() // consume the prompt line

		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"model": "claude-fake",
				"content": []any{
					map[string]any{"type": "thinking", "thinking": "let me check"},
					map[string]any{"type": "tool_use", "id": "tool-1", "name": "Bash", "input": map[string]any{"command": "echo hi"}},
					map[string]any{"type": "tool_use", "id": "tool-2", "name": "Bash", "input": map[string]any{"command": "false"}},
				},
			},
		})

		writeLine(map[string]any{
			"type":       "user",
			"session_id": "sess-1",
			"message": map[string]any{
				"content": []any{
					map[string]any{"type": "tool_result", "tool_use_id": "tool-1", "content": "hi", "is_error": false},
					map[string]any{"type": "tool_result", "tool_use_id": "tool-2", "content": "boom", "is_error": true},
				},
			},
		})

		writeLine(map[string]any{
			"type":       "assistant",
			"session_id": "sess-1",
			"message": map[string]any{
				"model": "claude-fake",
				"content": []any{
					map[string]any{"type": "text", "text": "done"},
				},
			},
		})

		writeLine(map[string]any{
			"type":        "result",
			"is_error":    false,
			"num_turns":   1,
			"session_id":  "sess-1",
			"stop_reason": "end_turn",
			"result":      "done",
		})

	case "probe-ok", "probe-unreported", "probe-bad-tools", "probe-max-turns", "probe-max-budget",
		"probe-flood", "probe-hang", "probe-child", "probe-env", "probe-tools", "probe-orphan-result":
		// Probe arm (ADR-0037) stand-ins. Every one reports the arm's exact
		// tool allowlist at init except probe-bad-tools; the others differ in
		// how the run ends. They run with cwd = the arm dir.
		if scenario == "probe-env" {
			// Dump argv and the environment NAMES (never values) for the test.
			_ = os.WriteFile(filepath.Join(wd, "args"), []byte(strings.Join(os.Args[1:], "\n")), 0o644)
			var names []string
			for _, kv := range os.Environ() {
				k, v, _ := strings.Cut(kv, "=")
				if k == "ENABLE_CLAUDEAI_MCP_SERVERS" {
					k += "=" + v
				}
				names = append(names, k)
			}
			_ = os.WriteFile(filepath.Join(wd, "env-names"), []byte(strings.Join(names, "\n")), 0o644)
			_ = os.WriteFile(filepath.Join(wd, "env-config-dir"), []byte(os.Getenv("CLAUDE_CONFIG_DIR")), 0o644)
		}
		stdin.Scan() // consume the prompt line
		if pf := os.Getenv("FAKE_CLAUDE_CLOBBER_PIDFILE"); pf != "" {
			// Corrupt the launcher's pidfile, so the arm cleanup cannot trust it.
			_ = os.WriteFile(pf, []byte("garbage"), 0o600)
		}
		if scenario == "probe-child" {
			// A background process in the CLI's process group, like a command
			// the agent detached with &.
			cmd := exec.Command("sleep", "300")
			if err := cmd.Start(); err == nil {
				_ = os.WriteFile(filepath.Join(wd, "child.pid"), []byte(fmt.Sprint(cmd.Process.Pid)), 0o644)
			}
		}
		tools := []any{"Bash", "Read", "Edit", "Write", "Glob", "Grep", "NotebookEdit", "Skill"}
		if scenario == "probe-bad-tools" {
			tools = append(tools, "WebFetch")
		}
		writeLine(map[string]any{
			"type": "system", "subtype": "init", "session_id": "sess-1",
			"tools": tools, "mcp_servers": []any{}, "plugins": []any{},
			"slash_commands": []any{}, "skills": []any{},
		})
		text := func(s string) {
			writeLine(map[string]any{
				"type": "assistant", "session_id": "sess-1",
				"message": map[string]any{"model": "claude-fake", "content": []any{map[string]any{"type": "text", "text": s}}},
			})
		}
		text("after init")
		switch scenario {
		case "probe-tools", "probe-orphan-result":
			// A Bash call and its result: the result event carries the call id
			// but not the tool name (the real CLI does the same). The orphan
			// variant sends a result for an id that never had a tool_use.
			id := "tool-1"
			if scenario == "probe-tools" {
				writeLine(map[string]any{
					"type": "assistant", "session_id": "sess-1",
					"message": map[string]any{"model": "claude-fake", "content": []any{
						map[string]any{"type": "tool_use", "id": id, "name": "Bash", "input": map[string]any{"command": "echo hi"}}}},
				})
			} else {
				id = "tool-never-started"
			}
			writeLine(map[string]any{
				"type": "user", "session_id": "sess-1",
				"message": map[string]any{"content": []any{
					map[string]any{"type": "tool_result", "tool_use_id": id, "content": "hi", "is_error": false}}},
			})
		case "probe-flood":
			text(strings.Repeat("x", 200_000))
			for stdin.Scan() {
			}
			return
		case "probe-hang":
			for stdin.Scan() {
			}
			return
		case "probe-bad-tools":
			for stdin.Scan() {
			}
			return
		}
		result := map[string]any{
			"type": "result", "subtype": "success", "is_error": false, "session_id": "sess-1",
			"stop_reason": "end_turn", "result": "done", "num_turns": 2,
			"permission_denials": []any{"denied-1", "denied-2"},
		}
		if scenario != "probe-unreported" {
			result["total_cost_usd"] = 0.001
		}
		switch scenario {
		case "probe-max-turns":
			result["subtype"], result["is_error"], result["terminal_reason"] = "error_max_turns", true, "max_turns"
		case "probe-max-budget":
			result["subtype"], result["is_error"], result["terminal_reason"] = "error_max_budget_usd", true, "max_budget"
			result["total_cost_usd"] = 0.02
		}
		writeLine(result)

	default:
		fmt.Fprintf(os.Stderr, "fake claude cli: unknown scenario %q\n", scenario)
		os.Exit(1)
	}

	// Block until the real client closes its side (transport.close's
	// stdin.Close() is always its first shutdown step, ahead of any
	// SIGTERM/SIGKILL escalation) instead of exiting right after the last
	// write: claude-agent-sdk-go reaps this process (cmd.Wait, which closes
	// the stdout pipe once the process has exited) and drains its stdout
	// scanner in two independent, concurrently-started goroutines, so a CLI
	// that exits immediately races them -- Wait can win and have the pipe
	// closed before the scanner reads the already-written "result" line,
	// discarding it even though this process exited cleanly (exit 0).
	// Waiting for stdin EOF here guarantees the client already read every
	// line (Client.Close, which triggers the stdin close, only runs once
	// RunPrompt's Prompt call has returned) before this process -- and
	// therefore Wait -- can complete.
	for stdin.Scan() {
	}
	os.Exit(0)
}

// permissionCommand is the Bash command the "permission" scenario asks about:
// FAKECLAUDE_PERMISSION_COMMAND when set (screenshot seeding), else "echo hi".
func permissionCommand() string {
	if c := os.Getenv("FAKECLAUDE_PERMISSION_COMMAND"); c != "" {
		return c
	}
	return "echo hi"
}

// claudeSteerText pulls the user text out of one Query stdin line. Content
// may be a string or a list of text blocks.
func claudeSteerText(line []byte) string {
	var msg struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &msg) != nil || len(msg.Message.Content) == 0 {
		return string(line)
	}
	var s string
	if json.Unmarshal(msg.Message.Content, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(msg.Message.Content, &blocks) == nil {
		for _, b := range blocks {
			if b.Text != "" {
				return b.Text
			}
		}
	}
	return string(line)
}
