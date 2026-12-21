// Package codemode implements the smind-owned Code Mode (PTC) embedded
// JavaScript runtime (#1695). Each invocation creates a fresh isolated goja VM
// with no filesystem, OS, process, module-loading, or network globals, and
// binds only worktree-scoped, policy-checked host functions backed by
// internal/fasttools. Output, return values, and error text are scrubbed of
// secrets and capped in size.
package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
	"github.com/spacingmind/smind/internal/fasttools"
	"github.com/spacingmind/smind/internal/guardrail"
	"github.com/spacingmind/smind/internal/learning/redact"
)

// Resource and safety caps enforced on every code_run invocation.
const (
	// DefaultTimeout bounds a script when TimeoutMs is omitted or <= 0.
	DefaultTimeout = 15 * time.Second
	// MinTimeout is the minimum accepted script timeout.
	MinTimeout = 100 * time.Millisecond
	// MaxTimeout is the maximum accepted script timeout.
	MaxTimeout = 60 * time.Second
	// MaxCalls caps host tool calls (search/read/outline/list/edit/check) per script.
	MaxCalls = 100
	// MaxOutputBytes caps combined printed output and serialized return value.
	MaxOutputBytes = 64 << 10
	// truncatedSuffix marks output cut at MaxOutputBytes.
	truncatedSuffix = "\n...[truncated]"
)

// Options configures a Runner scoped to one worktree root.
type Options struct {
	// Root is the worktree directory the script's host functions may access.
	Root string
	// ReadCheck decides whether a resolved absolute path inside Root may be
	// read (search/read/outline/list). Nil allows every path inside Root.
	ReadCheck func(abs string) error
	// EditCheck decides whether a resolved absolute path inside Root may be
	// written by edit(). Nil refuses every edit.
	EditCheck func(abs string) error
	// CommandCheck decides whether check() may execute a shell command. Nil
	// refuses every command.
	CommandCheck func(command string) error
	// Guardrail optionally applies guardrail redaction/blocking on script
	// output, return value, and errors.
	Guardrail *guardrail.Config
	// ExactSecrets are extra exact secret strings scrubbed in addition to the
	// built-in secret patterns.
	ExactSecrets []string
}

// RunRequest is one code_run invocation.
type RunRequest struct {
	Script    string `json:"script"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

// Result is the structured output of one code_run invocation.
type Result struct {
	Output     string `json:"output,omitempty"`
	Result     any    `json:"result,omitempty"`
	Calls      int    `json:"calls"`
	Truncated  bool   `json:"truncated,omitempty"`
	DurationMs int64  `json:"durationMs"`
	Error      string `json:"error,omitempty"`
}

// Runner executes sandboxed JavaScript scripts against one worktree.
type Runner struct {
	tools    *fasttools.Tools
	redactor *redact.Redactor
	guard    guardrail.Config
}

// New constructs a Runner for opts.Root with the supplied policy checks.
func New(opts Options) (*Runner, error) {
	tools, err := fasttools.New(opts.Root, opts.ReadCheck)
	if err != nil {
		return nil, err
	}
	if opts.EditCheck != nil {
		tools.SetEditCheck(opts.EditCheck)
	}
	if opts.CommandCheck != nil {
		tools.SetCommandCheck(opts.CommandCheck)
	}
	var guardCfg guardrail.Config
	if opts.Guardrail != nil {
		norm, err := opts.Guardrail.Normalize()
		if err != nil {
			return nil, err
		}
		guardCfg = norm
	}
	return &Runner{
		tools:    tools,
		redactor: redact.New(opts.ExactSecrets, nil),
		guard:    guardCfg,
	}, nil
}

// Root returns the resolved worktree root.
func (r *Runner) Root() string { return r.tools.Root() }

// clampTimeout resolves TimeoutMs into [MinTimeout, MaxTimeout], using
// DefaultTimeout when TimeoutMs <= 0.
func clampTimeout(timeoutMs int) time.Duration {
	if timeoutMs <= 0 {
		return DefaultTimeout
	}
	d := time.Duration(timeoutMs) * time.Millisecond
	if d < MinTimeout {
		return MinTimeout
	}
	if d > MaxTimeout {
		return MaxTimeout
	}
	return d
}

// Run executes req.Script in a fresh isolated goja VM. A script error
// (syntax error, thrown exception, timeout, call cap exceeded, policy refusal)
// is reported in Result.Error rather than as a Go error; a non-nil Go error is
// reserved for invalid requests (e.g. empty script).
func (r *Runner) Run(ctx context.Context, req RunRequest) (Result, error) {
	if strings.TrimSpace(req.Script) == "" {
		return Result{}, errors.New("code_run: script is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	start := time.Now()
	timeout := clampTimeout(req.TimeoutMs)
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	vm := goja.New()
	state := &execState{
		ctx:    runCtx,
		vm:     vm,
		tools:  r.tools,
		maxOut: MaxOutputBytes,
	}
	if err := state.installBindings(); err != nil {
		return Result{}, fmt.Errorf("code_run: bind host functions: %w", err)
	}

	prog, err := compileScript(req.Script)
	if err != nil {
		res := Result{
			DurationMs: time.Since(start).Milliseconds(),
			Error:      r.scrubText(err.Error()),
		}
		return res, nil
	}

	var interruptReason atomic.Value
	stopWatcher := make(chan struct{})
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		select {
		case <-runCtx.Done():
			reason := "cancelled"
			if ctx.Err() == nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
				reason = "timeout"
			}
			interruptReason.Store(reason)
			vm.Interrupt(reason)
		case <-stopWatcher:
		}
	}()
	// Stop and join the watcher before returning (and before cancel() runs) so
	// no goroutine can outlive Run.
	defer func() {
		close(stopWatcher)
		<-watcherDone
	}()

	val, runErr := vm.RunProgram(prog)
	durMs := time.Since(start).Milliseconds()

	res := Result{
		Output:     state.buf.String(),
		Calls:      state.calls,
		Truncated:  state.truncated,
		DurationMs: durMs,
	}

	if runErr != nil {
		res.Error = formatRunError(runErr, interruptReason.Load(), timeout)
	} else if val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
		res.Result = normalizeReturnValue(val)
	}

	return r.finalizeResult(res), nil
}

// compileScript compiles script directly, or wraps it in an IIFE if it uses
// a top-level return statement.
func compileScript(script string) (*goja.Program, error) {
	prog, err := goja.Compile("code_run.js", script, false)
	if err == nil {
		return prog, nil
	}
	if strings.Contains(err.Error(), "Illegal return statement") {
		wrapped := "(function(){\n" + script + "\n})()"
		if wprog, werr := goja.Compile("code_run.js", wrapped, false); werr == nil {
			return wprog, nil
		}
	}
	return nil, err
}

func formatRunError(err error, interrupt any, timeout time.Duration) string {
	var intr *goja.InterruptedError
	if errors.As(err, &intr) {
		reason, _ := interrupt.(string)
		if reason == "" {
			reason = fmt.Sprint(intr.Value())
		}
		if reason == "timeout" {
			return fmt.Sprintf("script interrupted: timeout after %s", timeout)
		}
		return "script interrupted: " + reason
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Sprintf("script interrupted: timeout after %s", timeout)
	}
	if errors.Is(err, context.Canceled) {
		return "script interrupted: cancelled"
	}
	var ex *goja.Exception
	if errors.As(err, &ex) {
		// Unwrap Go errors thrown via vm.NewGoError cleanly without stack noise
		// when a host binding returned a policy/limit error.
		if unwrapped := errors.Unwrap(ex); unwrapped != nil {
			return unwrapped.Error()
		}
		if v := ex.Value(); v != nil {
			if obj, ok := v.(*goja.Object); ok {
				if msg := obj.Get("message"); msg != nil && !goja.IsUndefined(msg) {
					return msg.String()
				}
			}
		}
		return ex.Error()
	}
	return err.Error()
}

// normalizeReturnValue turns a goja value into a plain JSON-serializable Go
// value so downstream scrubbing and JSON marshaling are deterministic.
func normalizeReturnValue(val goja.Value) any {
	exported := val.Export()
	raw, err := json.Marshal(exported)
	if err != nil {
		return val.String()
	}
	var plain any
	if err := json.Unmarshal(raw, &plain); err != nil {
		return val.String()
	}
	return plain
}

// finalizeResult scrubs secrets, applies any configured guardrail, and enforces
// MaxOutputBytes across combined output and serialized result.
func (r *Runner) finalizeResult(res Result) Result {
	if r.guard.ToolResultsOn() && r.guard.ToolResults == guardrail.ModeBlock {
		var findings []guardrail.Finding
		if res.Output != "" {
			fs, _ := guardrail.CheckText(res.Output, r.guard.Detectors, nil)
			findings = append(findings, fs...)
		}
		if res.Result != nil {
			fs, _ := guardrail.CheckValue(res.Result, r.guard.Detectors, nil)
			findings = append(findings, fs...)
		}
		if len(findings) > 0 {
			res.Output = ""
			res.Result = nil
			res.Error = "blocked by content guardrail: " + guardrail.Summary(findings)
			return res
		}
	}

	res.Output = r.scrubText(res.Output)
	res.Error = r.scrubText(res.Error)
	if res.Result != nil {
		res.Result = r.scrubValue(res.Result)
	}

	// Enforce combined MaxOutputBytes across Output + JSON(Result).
	if len(res.Output) > MaxOutputBytes {
		res.Output = truncateUTF8(res.Output, MaxOutputBytes-len(truncatedSuffix)) + truncatedSuffix
		res.Truncated = true
	} else if res.Truncated && !strings.HasSuffix(res.Output, truncatedSuffix) {
		// Output was already truncated during print(); ensure the marker is present
		// while staying within MaxOutputBytes.
		res.Output = truncateUTF8(res.Output, MaxOutputBytes-len(truncatedSuffix)) + truncatedSuffix
	}

	if res.Result != nil {
		raw, err := json.Marshal(res.Result)
		if err != nil {
			res.Result = nil
		} else {
			rem := MaxOutputBytes - len(res.Output)
			if len(raw) > rem {
				res.Truncated = true
				switch s := res.Result.(type) {
				case string:
					// Leave room for JSON quotes and suffix.
					budget := rem - len(truncatedSuffix) - 2
					if budget <= 0 {
						res.Result = "[truncated]"
					} else {
						res.Result = truncateUTF8(s, budget) + truncatedSuffix
					}
				default:
					budget := rem - len(truncatedSuffix) - 2
					if budget <= 0 {
						res.Result = "[truncated]"
					} else {
						res.Result = truncateUTF8(string(raw), budget) + truncatedSuffix
					}
				}
			}
		}
	}

	return res
}

func (r *Runner) scrubText(s string) string {
	if s == "" {
		return ""
	}
	s = r.redactor.String(s)
	if r.guard.ToolResultsOn() && r.guard.ToolResults == guardrail.ModeRedact {
		_, s = guardrail.CheckText(s, r.guard.Detectors, nil)
	}
	return s
}

func (r *Runner) scrubValue(v any) any {
	switch t := v.(type) {
	case string:
		return r.scrubText(t)
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = r.scrubValue(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = r.scrubValue(val)
		}
		return out
	default:
		return v
	}
}

func truncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// execState holds per-invocation mutable state shared by the host bindings.
type execState struct {
	ctx       context.Context
	vm        *goja.Runtime
	tools     *fasttools.Tools
	calls     int
	buf       strings.Builder
	maxOut    int
	truncated bool
}

func (s *execState) chargeCall() {
	if err := s.ctx.Err(); err != nil {
		panic(s.vm.NewGoError(err))
	}
	if s.calls >= MaxCalls {
		panic(s.vm.NewGoError(fmt.Errorf("call limit exceeded: at most %d host tool calls per script", MaxCalls)))
	}
	s.calls++
}

func (s *execState) writeOut(line string) {
	if s.buf.Len() >= s.maxOut {
		s.truncated = true
		return
	}
	rem := s.maxOut - s.buf.Len()
	if len(line) > rem {
		s.buf.WriteString(truncateUTF8(line, rem))
		s.truncated = true
		return
	}
	s.buf.WriteString(line)
}

func (s *execState) printCall(call goja.FunctionCall) goja.Value {
	parts := make([]string, len(call.Arguments))
	for i, arg := range call.Arguments {
		parts[i] = formatJSArg(arg)
	}
	s.writeOut(strings.Join(parts, " ") + "\n")
	return goja.Undefined()
}

func formatJSArg(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) {
		return "undefined"
	}
	if goja.IsNull(v) {
		return "null"
	}
	exported := v.Export()
	switch x := exported.(type) {
	case string:
		return x
	case bool, int64, float64:
		return fmt.Sprint(x)
	default:
		if raw, err := json.Marshal(exported); err == nil {
			return string(raw)
		}
		return v.String()
	}
}

func (s *execState) toJS(v any) goja.Value {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(s.vm.NewGoError(err))
	}
	var plain any
	if err := json.Unmarshal(raw, &plain); err != nil {
		panic(s.vm.NewGoError(err))
	}
	return s.vm.ToValue(plain)
}

func (s *execState) installBindings() error {
	if err := s.vm.Set("print", s.printCall); err != nil {
		return err
	}
	consoleObj := s.vm.NewObject()
	for _, m := range []string{"log", "info", "warn", "error"} {
		if err := consoleObj.Set(m, s.printCall); err != nil {
			return err
		}
	}
	if err := s.vm.Set("console", consoleObj); err != nil {
		return err
	}
	if err := s.vm.Set("search", s.jsSearch); err != nil {
		return err
	}
	if err := s.vm.Set("read", s.jsRead); err != nil {
		return err
	}
	if err := s.vm.Set("outline", s.jsOutline); err != nil {
		return err
	}
	if err := s.vm.Set("list", s.jsList); err != nil {
		return err
	}
	if err := s.vm.Set("edit", s.jsEdit); err != nil {
		return err
	}
	if err := s.vm.Set("check", s.jsCheck); err != nil {
		return err
	}
	return nil
}

func decodeInto(v goja.Value, dst any) error {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return errors.New("missing required argument")
	}
	raw, err := json.Marshal(v.Export())
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func (s *execState) jsSearch(call goja.FunctionCall) goja.Value {
	s.chargeCall()
	arg := call.Argument(0)
	if arg == nil || goja.IsUndefined(arg) || goja.IsNull(arg) {
		panic(s.vm.NewGoError(errors.New("search: queries argument is required")))
	}
	var qs []fasttools.Query
	switch x := arg.Export().(type) {
	case string:
		qs = []fasttools.Query{{Kind: "text", Pattern: x}}
	case []any:
		if err := decodeInto(arg, &qs); err != nil {
			panic(s.vm.NewGoError(fmt.Errorf("search: invalid queries: %w", err)))
		}
	case map[string]any:
		var q fasttools.Query
		if err := decodeInto(arg, &q); err != nil {
			panic(s.vm.NewGoError(fmt.Errorf("search: invalid query: %w", err)))
		}
		qs = []fasttools.Query{q}
	default:
		panic(s.vm.NewGoError(errors.New("search: expected query array, query object, or pattern string")))
	}
	res, err := s.tools.Search(s.ctx, qs)
	if err != nil {
		panic(s.vm.NewGoError(err))
	}
	return s.toJS(res)
}

type readOpts struct {
	Start  int `json:"start,omitempty"`
	End    int `json:"end,omitempty"`
	Offset int `json:"offset,omitempty"`
	Limit  int `json:"limit,omitempty"`
}

func (s *execState) jsRead(call goja.FunctionCall) goja.Value {
	s.chargeCall()
	pathArg := call.Argument(0)
	if pathArg == nil || goja.IsUndefined(pathArg) || goja.IsNull(pathArg) {
		panic(s.vm.NewGoError(errors.New("read: path argument is required")))
	}
	path := pathArg.String()
	var opts readOpts
	if optArg := call.Argument(1); optArg != nil && !goja.IsUndefined(optArg) && !goja.IsNull(optArg) {
		if err := decodeInto(optArg, &opts); err != nil {
			panic(s.vm.NewGoError(fmt.Errorf("read: invalid opts: %w", err)))
		}
	}
	start := opts.Start
	if start <= 0 && opts.Offset > 0 {
		start = opts.Offset
	}
	end := opts.End
	if end <= 0 && opts.Limit > 0 {
		base := start
		if base <= 0 {
			base = 1
		}
		end = base + opts.Limit - 1
	}
	slices, err := s.tools.Slices([]fasttools.SliceRequest{{Path: path, Start: start, End: end}})
	if err != nil {
		panic(s.vm.NewGoError(err))
	}
	if len(slices) == 0 {
		panic(s.vm.NewGoError(errors.New("read: no slice returned")))
	}
	if slices[0].Error != "" {
		panic(s.vm.NewGoError(errors.New(slices[0].Error)))
	}
	return s.toJS(slices[0])
}

func (s *execState) jsOutline(call goja.FunctionCall) goja.Value {
	s.chargeCall()
	arg := call.Argument(0)
	if arg == nil || goja.IsUndefined(arg) || goja.IsNull(arg) {
		panic(s.vm.NewGoError(errors.New("outline: paths argument is required")))
	}
	single := false
	var paths []string
	switch arg.Export().(type) {
	case string:
		single = true
		paths = []string{arg.String()}
	case []any:
		if err := decodeInto(arg, &paths); err != nil {
			panic(s.vm.NewGoError(fmt.Errorf("outline: invalid paths: %w", err)))
		}
	default:
		panic(s.vm.NewGoError(errors.New("outline: expected path string or array of paths")))
	}
	out, err := s.tools.Outlines(paths)
	if err != nil {
		panic(s.vm.NewGoError(err))
	}
	if single {
		if out[0].Error != "" {
			panic(s.vm.NewGoError(errors.New(out[0].Error)))
		}
		return s.toJS(out[0])
	}
	return s.toJS(out)
}

func (s *execState) jsList(call goja.FunctionCall) goja.Value {
	s.chargeCall()
	dir := "."
	if arg := call.Argument(0); arg != nil && !goja.IsUndefined(arg) && !goja.IsNull(arg) {
		dir = arg.String()
	}
	res, err := s.tools.List(dir)
	if err != nil {
		panic(s.vm.NewGoError(err))
	}
	return s.toJS(res)
}

type jsEditItem struct {
	Path       string `json:"path"`
	OldText    string `json:"oldText"`
	NewText    string `json:"newText"`
	ReplaceAll bool   `json:"replaceAll,omitempty"`
}

type jsCheckItem struct {
	Command        string `json:"command"`
	TimeoutSeconds int    `json:"timeoutSeconds,omitempty"`
}

func (s *execState) jsEdit(call goja.FunctionCall) goja.Value {
	s.chargeCall()
	arg := call.Argument(0)
	if arg == nil || goja.IsUndefined(arg) || goja.IsNull(arg) {
		panic(s.vm.NewGoError(errors.New("edit: edits argument is required")))
	}
	var items []jsEditItem
	switch arg.Export().(type) {
	case []any:
		if err := decodeInto(arg, &items); err != nil {
			panic(s.vm.NewGoError(fmt.Errorf("edit: invalid edits: %w", err)))
		}
	case map[string]any:
		var one jsEditItem
		if err := decodeInto(arg, &one); err != nil {
			panic(s.vm.NewGoError(fmt.Errorf("edit: invalid edit: %w", err)))
		}
		items = []jsEditItem{one}
	default:
		panic(s.vm.NewGoError(errors.New("edit: expected edit object or array of edit objects")))
	}
	edits := make([]fasttools.Edit, 0, len(items))
	for _, it := range items {
		edits = append(edits, fasttools.Edit{
			Path:       it.Path,
			OldText:    it.OldText,
			NewText:    it.NewText,
			ReplaceAll: it.ReplaceAll,
		})
	}
	var verify *fasttools.CheckCommand
	if vArg := call.Argument(1); vArg != nil && !goja.IsUndefined(vArg) && !goja.IsNull(vArg) {
		switch vArg.Export().(type) {
		case string:
			verify = &fasttools.CheckCommand{Command: vArg.String()}
		case map[string]any:
			var vc jsCheckItem
			if err := decodeInto(vArg, &vc); err != nil {
				panic(s.vm.NewGoError(fmt.Errorf("edit: invalid verify: %w", err)))
			}
			verify = &fasttools.CheckCommand{Command: vc.Command, TimeoutSeconds: vc.TimeoutSeconds}
		default:
			panic(s.vm.NewGoError(errors.New("edit: verify must be a command string or {command, timeoutSeconds}")))
		}
	}
	res, err := s.tools.Edit(s.ctx, edits, verify)
	if err != nil {
		panic(s.vm.NewGoError(err))
	}
	if !res.Applied && res.Error != "" {
		panic(s.vm.NewGoError(errors.New(res.Error)))
	}
	return s.toJS(res)
}

func (s *execState) jsCheck(call goja.FunctionCall) goja.Value {
	s.chargeCall()
	arg := call.Argument(0)
	if arg == nil || goja.IsUndefined(arg) || goja.IsNull(arg) {
		panic(s.vm.NewGoError(errors.New("check: command argument is required")))
	}
	single := true
	var cmds []fasttools.CheckCommand
	switch arg.Export().(type) {
	case string:
		cmd := fasttools.CheckCommand{Command: arg.String()}
		if optArg := call.Argument(1); optArg != nil && !goja.IsUndefined(optArg) && !goja.IsNull(optArg) {
			var opts struct {
				TimeoutSeconds int `json:"timeoutSeconds,omitempty"`
			}
			if err := decodeInto(optArg, &opts); err != nil {
				panic(s.vm.NewGoError(fmt.Errorf("check: invalid opts: %w", err)))
			}
			cmd.TimeoutSeconds = opts.TimeoutSeconds
		}
		cmds = []fasttools.CheckCommand{cmd}
	case map[string]any:
		var one jsCheckItem
		if err := decodeInto(arg, &one); err != nil {
			panic(s.vm.NewGoError(fmt.Errorf("check: invalid command object: %w", err)))
		}
		cmds = []fasttools.CheckCommand{{Command: one.Command, TimeoutSeconds: one.TimeoutSeconds}}
	case []any:
		single = false
		var items []jsCheckItem
		if err := decodeInto(arg, &items); err != nil {
			// Also accept array of command strings.
			var strs []string
			if serr := decodeInto(arg, &strs); serr != nil {
				panic(s.vm.NewGoError(fmt.Errorf("check: invalid commands: %w", err)))
			}
			for _, str := range strs {
				cmds = append(cmds, fasttools.CheckCommand{Command: str})
			}
		} else {
			for _, it := range items {
				cmds = append(cmds, fasttools.CheckCommand{Command: it.Command, TimeoutSeconds: it.TimeoutSeconds})
			}
		}
	default:
		panic(s.vm.NewGoError(errors.New("check: expected command string, object, or array")))
	}

	res, err := s.tools.Check(s.ctx, cmds, false)
	if err != nil {
		panic(s.vm.NewGoError(err))
	}
	if single {
		if len(res) == 0 {
			panic(s.vm.NewGoError(errors.New("check: no result returned")))
		}
		if res[0].Status == fasttools.CheckRefused || res[0].Status == fasttools.CheckError {
			panic(s.vm.NewGoError(errors.New(res[0].Error)))
		}
		return s.toJS(res[0])
	}
	for _, r := range res {
		if r.Status == fasttools.CheckRefused {
			panic(s.vm.NewGoError(errors.New(r.Error)))
		}
	}
	return s.toJS(res)
}
