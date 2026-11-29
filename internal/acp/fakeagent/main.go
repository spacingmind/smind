// Command fakeagent is a minimal, scripted ACP agent used only by
// internal/acp's tests. It speaks just enough real JSON-RPC-over-stdio ACP
// to drive one full initialize -> session/new -> session/prompt turn,
// including an fs/read_text_file callback and a session/request_permission
// callback, so most of internal/acp's tests run offline without depending
// on npx/network access.
//
// Its prompt script waits for a "_test/release" notification from the
// client before continuing past the first streamed chunk; tests use that
// gate to prove updates are forwarded incrementally rather than buffered.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const sessionID = "fake-session-1"

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

var (
	writeMu sync.Mutex
	nextID  int64

	pendingMu sync.Mutex
	pending   = map[int64]chan message{}

	// elicitMode is scripted via an "elicit=<form|url|badtype|none>"
	// os.Args entry (default none: today's behaviour, unchanged). When
	// set, the prompt script asks the client an elicitation/create request
	// of that shape between the initial chunks and the final "world!"
	// chunk (see runElicitationScript).
	elicitMode string

	// clientElicitCaps is the clientCapabilities.elicitation JSON the
	// client sent at initialize ("none" when it advertised none), echoed
	// back as a "caps:<json>" chunk so a test sees exactly what was
	// advertised.
	clientElicitCaps = []byte("none")

	releaseOnce sync.Once
	releaseCh   = make(chan struct{})

	// mcpCaps is scripted via an "mcp=stdio,http,sse" os.Args entry (any
	// subset; "mcp=none" or absent advertises no mcp capability key at
	// all). "mcp=" emits the v1 shape (mcpCapabilities booleans; stdio is
	// implicitly mandatory in v1 so a stdio entry is ignored), "mcp2="
	// emits the v2 object shape ("mcp":{"stdio":{},...}; an empty list
	// emits "mcp":{}).
	mcpCaps      []string
	mcpCaps2     bool
	mcpCaps2List []string

	// lastMcpServers holds the raw mcpServers JSON the most recent
	// session/new|load|resume carried, served back on
	// "_test/last_mcp_servers" so tests can assert the exact wire shape.
	lastMcpServers = []byte("[]")

	// logMu serializes appends to FAKEAGENT_METHOD_LOG across goroutines.
	logMu sync.Mutex

	// agyModelsMode is enabled via the "agy-models" os.Args entry or
	// FAKEAGENT_PER_MODEL_THINKING=1. When enabled, session/new and
	// session/set_config_option advertise per-model thought_level options
	// where "gemini-4-neon" supports low/medium/high and "orchestrator"
	// has no thought_level option.
	agyModelsMode bool
	agyMu         sync.Mutex
	agyModel      = "gemini-4-neon"
	agyThoughtLvl = "medium"
)

func writeMessage(msg message) {
	data, err := json.Marshal(msg)
	if err != nil {
		panic(err)
	}
	data = append(data, '\n')

	writeMu.Lock()
	defer writeMu.Unlock()
	os.Stdout.Write(data)
}

func notify(method string, params any) {
	raw, _ := json.Marshal(params)
	writeMessage(message{JSONRPC: "2.0", Method: method, Params: raw})
}

// call sends a request from the agent to the client (e.g.
// fs/read_text_file) and blocks for the matching response.
func call(method string, params any) message {
	raw, _ := json.Marshal(params)
	id := atomic.AddInt64(&nextID, 1)
	idJSON, _ := json.Marshal(id)

	ch := make(chan message, 1)
	pendingMu.Lock()
	pending[id] = ch
	pendingMu.Unlock()

	writeMessage(message{JSONRPC: "2.0", ID: idJSON, Method: method, Params: raw})
	return <-ch
}

func respond(id json.RawMessage, result any) {
	raw, _ := json.Marshal(result)
	writeMessage(message{JSONRPC: "2.0", ID: id, Result: raw})
}

func main() {
	// FAKEAGENT_ENV_DUMP, when set, makes the agent write its own
	// environment (one KEY=value per line) to that file at start, so tests
	// can prove what the client's launch env actually gave the agent.
	if p := os.Getenv("FAKEAGENT_ENV_DUMP"); p != "" {
		_ = os.WriteFile(p, []byte(strings.Join(os.Environ(), "\n")), 0o644)
	}

	for _, a := range os.Args[1:] {
		if v, ok := strings.CutPrefix(a, "mcp2="); ok {
			mcpCaps2 = true
			if v != "" && v != "none" {
				mcpCaps2List = strings.Split(v, ",")
			}
		} else if v, ok := strings.CutPrefix(a, "mcp="); ok && v != "none" {
			mcpCaps = strings.Split(v, ",")
		} else if v, ok := strings.CutPrefix(a, "elicit="); ok {
			elicitMode = v
		} else if a == "agy-models" {
			agyModelsMode = true
		}
	}
	if os.Getenv("FAKEAGENT_PER_MODEL_THINKING") == "1" {
		agyModelsMode = true
	}

	reader := bufio.NewReaderSize(os.Stdin, 1<<20)
	var sessionCwd string

	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			var msg message
			if jsonErr := json.Unmarshal([]byte(line), &msg); jsonErr == nil {
				handle(msg, &sessionCwd)
			}
		}
		if err != nil {
			return
		}
	}
}

func handle(msg message, sessionCwd *string) {
	logMethod(msg.Method)
	switch {
	case msg.Method == "initialize":
		var init struct {
			ClientCapabilities struct {
				Elicitation json.RawMessage `json:"elicitation"`
			} `json:"clientCapabilities"`
		}
		if err := json.Unmarshal(msg.Params, &init); err == nil && len(init.ClientCapabilities.Elicitation) > 0 &&
			string(init.ClientCapabilities.Elicitation) != "null" {
			clientElicitCaps = append([]byte(nil), init.ClientCapabilities.Elicitation...)
		}
		caps := map[string]any{
			"loadSession":         true,
			"sessionCapabilities": map[string]any{"resume": map[string]any{}},
		}
		if mcpCaps2 {
			mcp := map[string]any{}
			for _, c := range mcpCaps2List {
				mcp[c] = map[string]any{}
			}
			caps["mcp"] = mcp
		} else if len(mcpCaps) > 0 {
			mcpCapsObj := map[string]any{}
			for _, c := range mcpCaps {
				switch c {
				case "http", "sse":
					mcpCapsObj[c] = true
				}
			}
			if len(mcpCapsObj) > 0 {
				caps["mcpCapabilities"] = mcpCapsObj
			}
		}
		respond(msg.ID, map[string]any{
			"protocolVersion":   1,
			"agentCapabilities": caps,
		})
	case msg.Method == "session/new":
		var params struct {
			Cwd        string          `json:"cwd"`
			McpServers json.RawMessage `json:"mcpServers"`
		}
		_ = json.Unmarshal(msg.Params, &params)
		recordMcpServers(params.McpServers)
		*sessionCwd = params.Cwd
		// Scripts a select-kind option (with its own enumerated choices,
		// like GLM's real thinking-level tiers) and a boolean-kind option
		// (no choices at all) -- proving Client.NewSession decodes both
		// shapes, including a select's Options list, intact and in order.
		configOptions := []map[string]any{
			{
				"configId":     "thinking-level",
				"name":         "Thinking Level",
				"description":  "How much the model reasons before responding",
				"category":     "thought_level",
				"type":         "select",
				"currentValue": "medium",
				"options": []map[string]any{
					{"value": "minimal", "name": "Minimal"},
					{"value": "low", "name": "Low"},
					{"value": "medium", "name": "Medium"},
					{"value": "high", "name": "High", "description": "Reasons the longest"},
				},
			},
			{
				"configId":     "web-search",
				"name":         "Web Search",
				"type":         "boolean",
				"currentValue": true,
			},
		}
		if agyModelsMode {
			configOptions = agyConfigOptions()
		}
		initialMode := os.Getenv("FAKEAGENT_INITIAL_MODE")
		if initialMode == "" {
			initialMode = "default"
		}
		respond(msg.ID, map[string]any{
			"sessionId": sessionID,
			// Mirrors GLM's user-reported advertised modes (ADR-0019).
			"modes": map[string]any{
				"currentModeId": initialMode,
				"availableModes": []map[string]any{
					{"id": "default", "name": "Default"},
					{"id": "accept_edits", "name": "Accept Edits", "description": "Edits run without prompting"},
					{"id": "plan", "name": "Plan"},
					{"id": "bypass_permissions", "name": "Bypass Permissions"},
				},
			},
			"configOptions": configOptions,
		})
		if rawMS := os.Getenv("FAKEAGENT_LATE_COMMANDS_MS"); rawMS != "" {
			if ms, err := strconv.Atoi(rawMS); err == nil && ms >= 0 {
				go func(delay time.Duration) {
					time.Sleep(delay)
					logMethod("sent:available_commands_update")
					sessionUpdate(map[string]any{
						"sessionUpdate": "available_commands_update",
						"availableCommands": []map[string]any{
							{"name": "help", "description": "Show help"},
						},
					})
				}(time.Duration(ms) * time.Millisecond)
			}
		}
	case msg.Method == "session/load" || msg.Method == "session/resume":
		var params struct {
			SessionID  string          `json:"sessionId"`
			Cwd        string          `json:"cwd"`
			McpServers json.RawMessage `json:"mcpServers"`
		}
		_ = json.Unmarshal(msg.Params, &params)
		if params.SessionID != sessionID {
			writeMessage(message{JSONRPC: "2.0", ID: msg.ID, Error: &rpcError{
				Code: -32000, Message: "unknown session: " + params.SessionID,
			}})
			return
		}
		recordMcpServers(params.McpServers)
		*sessionCwd = params.Cwd
		if msg.Method == "session/load" {
			replaySession()
			if p := os.Getenv("FAKEAGENT_LOAD_FS"); p != "" {
				// Try a write and a read through the client while loading (off the read
				// loop, which must stay free to receive the answers); the outcomes go to
				// the file p, one "write:ok|error" and one "read:ok|error" line.
				go func(cwd string, id json.RawMessage) {
					w := call("fs/write_text_file", map[string]any{"sessionId": sessionID, "path": cwd + "/fs-probe.txt", "content": "written by the agent"})
					r := call("fs/read_text_file", map[string]any{"sessionId": sessionID, "path": cwd + "/fs-probe.txt"})
					out := func(m message) string {
						if m.Error != nil {
							return "error"
						}
						return "ok"
					}
					_ = os.WriteFile(p, []byte("write:"+out(w)+"\nread:"+out(r)+"\n"), 0o644)
					respond(id, map[string]any{"configOptions": []map[string]any{}})
				}(params.Cwd, msg.ID)
				return
			}
		}
		respond(msg.ID, map[string]any{
			"configOptions": []map[string]any{{
				"configId":     "thinking-level",
				"name":         "Thinking Level",
				"type":         "select",
				"currentValue": "medium",
			}},
		})
		if msg.Method == "session/load" {
			if lateFile := os.Getenv("FAKEAGENT_LATE_REPLAY"); lateFile != "" {
				var delay time.Duration
				if rawMS := os.Getenv("FAKEAGENT_LATE_REPLAY_MS"); rawMS != "" {
					if ms, err := strconv.Atoi(rawMS); err == nil && ms >= 0 {
						delay = time.Duration(ms) * time.Millisecond
					}
				}
				go func(path string, d time.Duration) {
					time.Sleep(d)
					replayFile(path)
				}(lateFile, delay)
			}
		}
	case msg.Method == "session/set_config_option":
		handleSetConfigOption(msg)
	case msg.Method == "session/set_mode":
		var params struct {
			SessionID string `json:"sessionId"`
			ModeID    string `json:"modeId"`
		}
		_ = json.Unmarshal(msg.Params, &params)
		logMethod("session/set_mode:" + params.ModeID)
		switch params.ModeID {
		case "default", "accept_edits", "plan", "bypass_permissions":
			respond(msg.ID, map[string]any{})
		default:
			writeMessage(message{JSONRPC: "2.0", ID: msg.ID, Error: &rpcError{Code: -32602, Message: "unknown mode: " + params.ModeID}})
		}
	case msg.Method == "session/prompt":
		go runPromptScript(msg, *sessionCwd)
	case msg.Method == "_test/last_mcp_servers":
		respond(msg.ID, map[string]any{"mcpServers": json.RawMessage(lastMcpServers)})
	case msg.Method == "_test/release":
		releaseOnce.Do(func() { close(releaseCh) })
	case msg.Method == "" && len(msg.ID) > 0:
		var id int64
		if err := json.Unmarshal(msg.ID, &id); err == nil {
			pendingMu.Lock()
			ch, ok := pending[id]
			delete(pending, id)
			pendingMu.Unlock()
			if ok {
				ch <- msg
			}
		}
	}
}

func recordMcpServers(raw json.RawMessage) {
	if len(raw) == 0 {
		raw = json.RawMessage("[]")
	}
	lastMcpServers = append([]byte(nil), raw...)
}

// replaySession emits the session/update objects listed in the JSON file
// at FAKEAGENT_REPLAY (an array of update payloads, same shape as the
// update field of a session/update notification), in order -- mimicking
// the history replay a real agent streams on session/load. Off unless the
// env var is set.
func replaySession() {
	p := os.Getenv("FAKEAGENT_REPLAY")
	if p == "" {
		return
	}
	replayFile(p)
}

func replayFile(p string) {
	data, err := os.ReadFile(p)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakeagent: replay:", err)
		return
	}
	var updates []map[string]any
	if err := json.Unmarshal(data, &updates); err != nil {
		fmt.Fprintln(os.Stderr, "fakeagent: replay is not a JSON array:", err)
		return
	}
	for _, u := range updates {
		sessionUpdate(u)
	}
}

// logMethod appends one line per received JSON-RPC request method name to
// the file at FAKEAGENT_METHOD_LOG, so tests can assert exactly which
// methods the client sent. Off unless the env var is set; responses to
// the agent's own requests carry no method and are skipped.
func logMethod(method string) {
	p := os.Getenv("FAKEAGENT_METHOD_LOG")
	if p == "" || method == "" {
		return
	}
	logMu.Lock()
	defer logMu.Unlock()
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, method)
}

func sessionUpdate(update map[string]any) {
	notify("session/update", map[string]any{
		"sessionId": sessionID,
		"update":    update,
	})
}

func textChunk(text string) map[string]any {
	return map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": text},
	}
}

// runElicitationScript is the "elicit=<mode>" os.Args scenario: it first
// streams a "caps:<json>" chunk with the elicitation capability the client
// advertised at initialize (so a test sees it), then sends a real
// elicitation/create request and streams the response back as
// "elicitation:<raw result JSON>" (or "elicitation:error:<message>").
func runElicitationScript() {
	sessionUpdate(textChunk("caps:" + string(clientElicitCaps)))
	resp := call("elicitation/create", elicitParams())
	if resp.Error != nil {
		sessionUpdate(textChunk("elicitation:error:" + resp.Error.Message))
		return
	}
	sessionUpdate(textChunk("elicitation:" + string(resp.Result)))
}

// elicitParams is the elicitation/create request body of each elicit mode.
func elicitParams() any {
	switch elicitMode {
	case "url":
		return json.RawMessage(`{"mode":"url","sessionId":"fake-session-1","message":"Open the link","elicitationId":"e1","url":"https://example.invalid/x"}`)
	case "badtype":
		return json.RawMessage(`{"mode":"form","sessionId":"fake-session-1","message":"Pick","requestedSchema":{"type":"object","properties":{"nested":{"type":"object","title":"Nested"}}}}`)
	default: // "form"
		return json.RawMessage(`{"mode":"form","sessionId":"fake-session-1","message":"Pick a deploy target","requestedSchema":{"type":"object","properties":{` +
			`"env":{"type":"string","title":"Environment","oneOf":[{"const":"prod","title":"Production"},{"const":"stg","title":"Staging"}]},` +
			`"tags":{"type":"array","title":"Tags","items":{"type":"string","enum":["a","b","c"]}},` +
			`"count":{"type":"integer","title":"Count","minimum":1,"maximum":5},` +
			`"note":{"type":"string","title":"Note","maxLength":20},` +
			`"ok":{"type":"boolean","title":"Confirm"}},"required":["env"]}}`)
	}
}

func runPromptScript(promptMsg message, cwd string) {
	if scenario := os.Getenv("FAKEAGENT_DEFER_SCENARIO"); scenario != "" {
		runDeferScenario(promptMsg, scenario)
		return
	}

	sessionUpdate(textChunk("Hello, "))

	<-releaseCh

	readResp := call("fs/read_text_file", map[string]any{
		"sessionId": sessionID,
		"path":      cwd + "/hello.txt",
	})
	fileContent := ""
	if readResp.Error == nil {
		var result struct {
			Content string `json:"content"`
		}
		_ = json.Unmarshal(readResp.Result, &result)
		fileContent = result.Content
	}
	sessionUpdate(textChunk("read:" + fileContent))

	permResp := call("session/request_permission", map[string]any{
		"sessionId": sessionID,
		"toolCall":  map[string]any{"toolCallId": "tc-1"},
		"options": []map[string]any{
			{"optionId": "allow-1", "name": "Allow", "kind": "allow_once"},
			{"optionId": "reject-1", "name": "Reject", "kind": "reject_once"},
		},
	})
	optionID := ""
	if permResp.Error == nil {
		var result struct {
			Outcome struct {
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		}
		_ = json.Unmarshal(permResp.Result, &result)
		optionID = result.Outcome.OptionID
	}
	sessionUpdate(textChunk("permission:" + optionID))

	if elicitMode != "" {
		runElicitationScript()
	}

	sessionUpdate(textChunk("world!"))

	respond(promptMsg.ID, map[string]any{"stopReason": "end_turn"})
}

func runDeferScenario(promptMsg message, scenario string) {
	switch scenario {
	case "running":
		sessionUpdate(map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    "tc-bg",
			"title":         "run_command",
			"kind":          "execute",
			"status":        "in_progress",
			"rawInput":      map[string]any{"CommandLine": "sleep"},
		})
		respond(promptMsg.ID, map[string]any{"stopReason": "end_turn"})
		time.Sleep(40 * time.Millisecond)
		sessionUpdate(map[string]any{
			"sessionUpdate": "tool_call_update",
			"toolCallId":    "tc-bg",
			"status":        "completed",
		})
		sessionUpdate(textChunk("follow-up done"))
		sessionUpdate(map[string]any{
			"sessionUpdate": "usage_update",
			"used":          100,
			"size":          1000,
		})
	case "daemon":
		sessionUpdate(map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    "tc-daemon",
			"title":         "run_command",
			"kind":          "execute",
			"status":        "in_progress",
			"rawInput":      map[string]any{"CommandLine": "dev-server", "IsDaemon": true},
		})
		respond(promptMsg.ID, map[string]any{"stopReason": "end_turn"})
	case "recurring_schedule":
		sessionUpdate(map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    "tc-cron",
			"title":         "schedule",
			"kind":          "other",
			"status":        "in_progress",
			"rawInput":      map[string]any{"CronExpression": "*/5 * * * *", "Prompt": "ping"},
		})
		respond(promptMsg.ID, map[string]any{"stopReason": "end_turn"})
	case "quiet_limit":
		sessionUpdate(map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    "tc-quiet",
			"title":         "run_command",
			"kind":          "execute",
			"status":        "in_progress",
			"rawInput":      map[string]any{"CommandLine": "sleep"},
		})
		respond(promptMsg.ID, map[string]any{"stopReason": "end_turn"})
		time.Sleep(40 * time.Millisecond)
		sessionUpdate(map[string]any{
			"sessionUpdate": "tool_call_update",
			"toolCallId":    "tc-quiet",
			"status":        "completed",
		})
	case "hang":
		sessionUpdate(map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    "tc-hang",
			"title":         "run_command",
			"kind":          "execute",
			"status":        "in_progress",
			"rawInput":      map[string]any{"CommandLine": "sleep 999"},
		})
		respond(promptMsg.ID, map[string]any{"stopReason": "end_turn"})
	case "mode_updates":
		for _, m := range strings.Split(os.Getenv("FAKEAGENT_MODE_UPDATES"), ",") {
			if m = strings.TrimSpace(m); m != "" {
				sessionUpdate(map[string]any{
					"sessionUpdate": "current_mode_update",
					"currentModeId": m,
				})
			}
		}
		respond(promptMsg.ID, map[string]any{"stopReason": "end_turn"})
	default:
		respond(promptMsg.ID, map[string]any{"stopReason": "end_turn"})
	}
}

func agyConfigOptions() []map[string]any {
	agyMu.Lock()
	model := agyModel
	thought := agyThoughtLvl
	agyMu.Unlock()

	opts := []map[string]any{
		{
			"configId":     "model",
			"name":         "Model",
			"category":     "model",
			"type":         "select",
			"currentValue": model,
			"options": []map[string]any{
				{"value": "gemini-4-neon", "name": "Gemini 4 Neon"},
				{"value": "orchestrator", "name": "Orchestrator"},
			},
		},
	}
	if model == "gemini-4-neon" {
		opts = append(opts, map[string]any{
			"configId":     "thought-level",
			"name":         "Thinking Level",
			"category":     "thought_level",
			"type":         "select",
			"currentValue": thought,
			"options": []map[string]any{
				{"value": "low", "name": "Low"},
				{"value": "medium", "name": "Medium"},
				{"value": "high", "name": "High"},
			},
		})
	}
	return opts
}
