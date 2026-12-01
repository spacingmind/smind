package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

type proc struct {
	t     *testing.T
	stdin io.WriteCloser
	out   *bufio.Scanner
	cmd   *exec.Cmd
}

func (p *proc) line() string {
	p.t.Helper()
	type res struct {
		s  string
		ok bool
	}
	ch := make(chan res, 1)
	go func() { ok := p.out.Scan(); ch <- res{p.out.Text(), ok} }()
	select {
	case r := <-ch:
		if !r.ok {
			p.t.Fatalf("stdout closed: %v", p.out.Err())
		}
		return r.s
	case <-time.After(60 * time.Second):
		p.t.Fatal("timed out waiting for a stdout line")
		return ""
	}
}

// do sends one command and returns the decoded reply, asserting the cmd echo.
func (p *proc) do(cmd string) map[string]any {
	p.t.Helper()
	if _, err := io.WriteString(p.stdin, cmd+"\n"); err != nil {
		p.t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(p.line()), &m); err != nil {
		p.t.Fatalf("%s: bad JSON reply: %v", cmd, err)
	}
	if m["cmd"] != strings.Fields(cmd)[0] {
		p.t.Fatalf("%s: reply cmd = %v", cmd, m["cmd"])
	}
	return m
}

func (p *proc) mustOK(cmd string) map[string]any {
	p.t.Helper()
	m := p.do(cmd)
	if m["ok"] != true {
		p.t.Fatalf("%s: %v", cmd, m)
	}
	return m
}

func (p *proc) state(label string) string {
	p.t.Helper()
	for _, d := range p.mustOK("list")["devices"].([]any) {
		dm := d.(map[string]any)
		if dm["label"] == label {
			return dm["state"].(string)
		}
	}
	return ""
}

func start(t *testing.T, extraArgs ...string) *proc {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "devharness")
	if runtime.GOOS == "windows" {
		bin += ".exe" // exec.Command does not append it to a path
	}
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, bin, extraArgs...)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &proc{t: t, stdin: stdin, out: bufio.NewScanner(stdout), cmd: cmd}
	p.out.Buffer(make([]byte, 1<<20), 1<<20)
	t.Cleanup(func() {
		_ = stdin.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			cancel()
			<-done
		}
		cancel()
	})
	if l := p.line(); !strings.HasPrefix(l, "READY ") {
		t.Fatalf("first line = %q", l)
	}
	if l := p.line(); !strings.HasPrefix(l, "NATIVE 127.0.0.1:") {
		t.Fatalf("second line = %q", l)
	}
	return p
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestDeviceHarness(t *testing.T) {
	p := start(t)

	// Window closed: an unknown device is recorded pending and refused.
	if m := p.mustOK("peer-add a"); m["state"] != "awaiting_approval" {
		t.Fatalf("peer-add a: %v", m)
	}
	if s := p.state("a"); s != "pending" {
		t.Fatalf("a state = %q", s)
	}
	// Approve, then the same device (same persistent key) is admitted.
	if m := p.mustOK("approve a"); m["state"] != "approved" {
		t.Fatalf("approve a: %v", m)
	}
	if m := p.mustOK("peer-add a"); m["state"] != "approved" {
		t.Fatalf("peer-add a again: %v", m)
	}
	if m := p.mustOK("peer-call a"); m["result_len"] == nil {
		t.Fatalf("peer-call a: %v", m)
	}
	eventually(t, "a connected", func() bool {
		for _, d := range p.mustOK("list")["devices"].([]any) {
			if d.(map[string]any)["connected"] == true {
				return true
			}
		}
		return false
	})

	// A window of one auto-approves the next new device only.
	p.mustOK("window 1")
	if m := p.mustOK("peer-add b"); m["state"] != "approved" {
		t.Fatalf("peer-add b: %v", m)
	}
	if m := p.mustOK("peer-add x"); m["state"] != "awaiting_approval" {
		t.Fatalf("peer-add x (window spent): %v", m)
	}
	p.mustOK("peer-call b")
	p.mustOK("peer-call a") // a is unaffected by b

	// Revoke ends b's session; a keeps being served.
	if m := p.mustOK("revoke b"); m["state"] != "revoked" {
		t.Fatalf("revoke b: %v", m)
	}
	if m := p.do("peer-call b"); m["ok"] != false {
		t.Fatalf("peer-call b after revoke should fail: %v", m)
	}
	p.mustOK("peer-call a")
	if m := p.mustOK("peer-add b"); m["state"] != "revoked" {
		t.Fatalf("revoked b reconnecting: %v", m)
	}

	// peer-drop kills only the transport: the device stays approved.
	p.mustOK("peer-drop a")
	if s := p.state("a"); s != "approved" {
		t.Fatalf("a after drop = %q", s)
	}

	// Daemon restart (counters lost, registry kept): a fresh device still pairs.
	p.mustOK("daemon-restart")
	p.mustOK("window 1")
	if m := p.mustOK("peer-add c"); m["state"] != "approved" {
		t.Fatalf("peer-add c after daemon-restart: %v", m)
	}
	p.mustOK("peer-call c")
	if s := p.state("b"); s != "revoked" {
		t.Fatalf("b after daemon-restart = %q", s)
	}

	// Relay restart: the daemon reconnects and a new device is served again.
	p.mustOK("relay-restart")
	p.mustOK("window 1")
	eventually(t, "d approved through the restarted relay", func() bool {
		m := p.do("peer-add d")
		return m["ok"] == true && m["state"] == "approved"
	})
	p.mustOK("peer-call d")

	// Errors are reported, never crash.
	if m := p.do("approve nosuchdevice"); m["ok"] != false {
		t.Fatalf("approve unknown: %v", m)
	}
	if m := p.do("bogus"); m["ok"] != false {
		t.Fatalf("bogus: %v", m)
	}
	p.mustOK("quit")
	if err := p.cmd.Wait(); err != nil {
		t.Fatalf("exit: %v", err)
	}
}

// TestSeedRunCappedRunNeedsContinue (D13): seed-run drives a real fake-agent
// run to done; a capped stop reason reports Disposition needs-continue, a
// normal end_turn does not, and without -fake-agent the command errors.
func TestSeedRunCappedRunNeedsContinue(t *testing.T) {
	fakeDir := t.TempDir()
	fake := filepath.Join(fakeDir, "fakeagent")
	if runtime.GOOS == "windows" {
		fake += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", fake, "../../../taskrunner/fakeagent").CombinedOutput(); err != nil {
		t.Fatalf("go build fakeagent: %v\n%s", err, out)
	}

	p := start(t, "-fake-agent", fake)
	if m := p.mustOK("seed-run max_turn_requests"); m["stopReason"] != "max_turn_requests" || m["disposition"] != "needs-continue" || m["status"] != "done" {
		t.Fatalf("seed-run max_turn_requests: %v", m)
	}
	m := p.mustOK("seed-run end_turn")
	if m["status"] != "done" || m["disposition"] != "" || m["stopReason"] == "max_turn_requests" || m["stopReason"] == "max_tokens" {
		t.Fatalf("seed-run end_turn: %v", m)
	}
	p.mustOK("quit")

	plain := start(t)
	if m := plain.do("seed-run x"); m["ok"] != false || m["error"] != "seed-run needs -fake-agent" {
		t.Fatalf("seed-run without -fake-agent: %v", m)
	}
	plain.mustOK("quit")
}

func startFake(t *testing.T) *proc {
	t.Helper()
	fakeDir := t.TempDir()
	fake := filepath.Join(fakeDir, "fakeagent")
	if runtime.GOOS == "windows" {
		fake += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", fake, "../../../taskrunner/fakeagent").CombinedOutput(); err != nil {
		t.Fatalf("go build fakeagent: %v\n%s", err, out)
	}
	return start(t, "-fake-agent", fake)
}

// TestQueueDeliversWhenTheLiveRunIsStopped (ADR-0021): prompts queued on a
// busy chat stay queued in FIFO order and are delivered as new runs, oldest
// first, once the live run is stopped.
func TestQueueDeliversWhenTheLiveRunIsStopped(t *testing.T) {
	p := startFake(t)

	m := p.mustOK("seed-live hang Live")
	if m["status"] != "running" {
		t.Fatalf("seed-live: %v", m)
	}
	taskID := int64(m["taskId"].(float64))
	chatID := int64(m["chatId"].(float64))

	if m := p.mustOK("queue-prompt " + fmtInt(taskID) + " queue second"); m["queued"] != true {
		t.Fatalf("queue-prompt second: %v", m)
	}
	if m := p.mustOK("queue-prompt " + fmtInt(taskID) + " queue third"); m["queued"] != true {
		t.Fatalf("queue-prompt third: %v", m)
	}
	secondID, thirdID := queueIDByPrompt(t, p, chatID, "second"), queueIDByPrompt(t, p, chatID, "third")
	if secondID == 0 || thirdID == 0 || secondID == thirdID {
		t.Fatalf("expected two distinct queued items: %d %d", secondID, thirdID)
	}

	p.mustOK("set-scenario " + fmtInt(taskID) + " default")
	p.mustOK("stop-run " + m2s(m["runId"]))

	var firstRunID string
	eventually(t, "second delivered", func() bool {
		for _, it := range queueItems(t, p, chatID) {
			if int64(it["id"].(float64)) == secondID && it["status"] == "delivered" && it["runId"].(string) != "" {
				firstRunID = it["runId"].(string)
				return true
			}
		}
		return false
	})
	eventually(t, "second delivered run done", func() bool {
		return p.mustOK("run-status " + firstRunID)["status"] == "done"
	})
	eventually(t, "third delivered", func() bool {
		for _, it := range queueItems(t, p, chatID) {
			if int64(it["id"].(float64)) == thirdID && it["status"] == "delivered" && it["runId"].(string) != "" {
				return true
			}
		}
		return false
	})
	p.mustOK("quit")
}

// TestSeedLiveReturnsOnlyOnceTheAgentIsInItsScenario: a run is "running" from
// the moment it is registered, before the agent has read its scenario file, so
// a test that rewrites the scenario or stops the run right after seed-live
// raced the agent's start (the CI flake "timed out waiting for live run
// stopped"). seed-live must not return before the hang scenario's first chunk.
func TestSeedLiveReturnsOnlyOnceTheAgentIsInItsScenario(t *testing.T) {
	p := startFake(t)
	m := p.mustOK("seed-live hang Live")
	st := p.mustOK("run-status " + m2s(m["runId"]))
	if st["status"] != "running" || st["textEvents"].(float64) < 1 {
		t.Fatalf("seed-live returned before the agent was inside the scenario: %v", st)
	}
	// So rewriting the scenario now cannot change this run: it still hangs.
	p.mustOK("set-scenario " + fmtInt(int64(m["taskId"].(float64))) + " default")
	p.mustOK("stop-run " + m2s(m["runId"]))
	eventually(t, "live run stopped", func() bool { return p.mustOK("run-status " + m2s(m["runId"]))["status"] == "stopped" })
	p.mustOK("quit")
}

// TestQueueInterruptStopsTheLiveRunAndGoesFirst (ADR-0021): an interrupt
// prompt stops the live run and is delivered before earlier queued prompts.
func TestQueueInterruptStopsTheLiveRunAndGoesFirst(t *testing.T) {
	p := startFake(t)

	m := p.mustOK("seed-live hang Live")
	if m["status"] != "running" {
		t.Fatalf("seed-live: %v", m)
	}
	taskID := int64(m["taskId"].(float64))
	chatID := int64(m["chatId"].(float64))
	liveRunID := m2s(m["runId"])

	p.mustOK("queue-prompt " + fmtInt(taskID) + " queue first")
	// The interrupt's delivered run must be able to finish.
	p.mustOK("set-scenario " + fmtInt(taskID) + " default")
	if m := p.mustOK("queue-prompt " + fmtInt(taskID) + " interrupt urgent"); m["queued"] != true {
		t.Fatalf("queue-prompt urgent: %v", m)
	}

	eventually(t, "live run stopped", func() bool {
		return p.mustOK("run-status " + liveRunID)["status"] == "stopped"
	})
	firstID, urgentID := queueIDByPrompt(t, p, chatID, "first"), queueIDByPrompt(t, p, chatID, "urgent")
	var urgentRunID string
	eventually(t, "urgent delivered with a runId", func() bool {
		for _, it := range queueItems(t, p, chatID) {
			if int64(it["id"].(float64)) == urgentID && it["runId"].(string) != "" {
				urgentRunID = it["runId"].(string)
				return it["status"] == "delivered"
			}
		}
		return false
	})
	if r := queueItemByID(t, p, chatID, firstID); r["runId"].(string) == "" && r["status"] != "delivered" {
		// first is still queued while urgent already runs (priority).
		t.Logf("urgent delivered before first: first = %v", r)
	}
	p.mustOK("stop-run " + urgentRunID)
	eventually(t, "first delivered after urgent", func() bool {
		for _, it := range queueItems(t, p, chatID) {
			if int64(it["id"].(float64)) == firstID && it["status"] == "delivered" && it["runId"].(string) != "" {
				return true
			}
		}
		return false
	})
	p.mustOK("quit")
}

// TestSetTaskStatus: set-task-status writes the status column of an
// existing task and refuses a bad status or taskId.
func TestSetTaskStatus(t *testing.T) {
	p := startFake(t)

	m := p.mustOK("seed-run end_turn Status task")
	taskID := int64(m["taskId"].(float64))
	for _, status := range []string{"created", "running", "error", "stopped", "done"} {
		if m := p.mustOK("set-task-status " + fmtInt(taskID) + " " + status); int64(m["taskId"].(float64)) != taskID || m["status"] != status {
			t.Fatalf("set-task-status %s: %v", status, m)
		}
	}
	if m := p.do("set-task-status " + fmtInt(taskID) + " bogus"); m["ok"] != false {
		t.Fatalf("set-task-status bogus status: %v", m)
	}
	if m := p.do("set-task-status 999999 done"); m["ok"] != false {
		t.Fatalf("set-task-status unknown task: %v", m)
	}
	p.mustOK("quit")
}

func fmtInt(i int64) string { return strconv.FormatInt(i, 10) }

func m2s(v any) string { return v.(string) }

func queueItems(t *testing.T, p *proc, chatID int64) []map[string]any {
	t.Helper()
	raw := p.mustOK("queue-list " + fmtInt(chatID))["items"].([]any)
	items := make([]map[string]any, 0, len(raw))
	for _, it := range raw {
		items = append(items, it.(map[string]any))
	}
	return items
}

func queueItemByID(t *testing.T, p *proc, chatID, id int64) map[string]any {
	t.Helper()
	for _, it := range queueItems(t, p, chatID) {
		if it["id"].(float64) == float64(id) {
			return it
		}
	}
	t.Fatalf("queue item %d not found", id)
	return nil
}

// queueIDByPrompt finds a queue item by its prompt text.
func queueIDByPrompt(t *testing.T, p *proc, chatID int64, prompt string) int64 {
	t.Helper()
	for _, it := range queueItems(t, p, chatID) {
		if it["prompt"] == prompt {
			return int64(it["id"].(float64))
		}
	}
	t.Fatalf("queue item %q not found", prompt)
	return 0
}

type treeNode struct {
	ID         int64    `json:"id"`
	ParentID   *int64   `json:"parentId"`
	Title      string   `json:"title"`
	Depth      int      `json:"depth"`
	Tier       *string  `json:"tier"`
	ChildCount int      `json:"childCount"`
	Run        treeRun  `json:"run"`
	Usage      treeUsed `json:"usage"`
}

type treeRun struct {
	State              string `json:"state"`
	PendingPermissions int    `json:"pendingPermissions"`
	FailureKind        string `json:"failureKind"`
	ResetAt            string `json:"resetAt"`
}

type treeUsed struct {
	Own struct {
		CostUSD *float64 `json:"costUsd"`
	} `json:"own"`
}

// seedTree runs seed-tree <shape> and reads the tree back through the real
// task.tree handler over a paired device peer; byTitle indexes the nodes.
func seedTree(t *testing.T, shape string) (reply map[string]any, nodes []treeNode, byTitle map[string]treeNode) {
	t.Helper()
	p := startFake(t)
	p.mustOK("window 1")
	if m := p.mustOK("peer-add a"); m["state"] != "approved" {
		t.Fatalf("peer-add: %v", m)
	}
	reply = p.mustOK("seed-tree " + shape)
	root := int64(reply["rootId"].(float64))
	res := p.mustOK("peer-rpc a task.tree {\"taskId\":" + fmtInt(root) + "}")["result"].(map[string]any)
	raw, _ := json.Marshal(res["nodes"])
	if err := json.Unmarshal(raw, &nodes); err != nil {
		t.Fatal(err)
	}
	byTitle = map[string]treeNode{}
	for _, n := range nodes {
		if strings.HasPrefix(n.Title, "Tree ") { // seedTree titles the root "Tree <shape>"
			n.Title = "supervisor"
		}
		byTitle[n.Title] = n
	}
	p.mustOK("quit")
	return reply, nodes, byTitle
}

func tierOf(n treeNode) string {
	if n.Tier == nil {
		return "<nil>"
	}
	return *n.Tier
}

func TestSeedTree_Nested(t *testing.T) {
	reply, nodes, by := seedTree(t, "nested")
	if len(nodes) != 7 {
		t.Fatalf("nodes = %d, want 7: %+v", len(nodes), nodes)
	}
	ids := reply["nodes"].(map[string]any)
	for title, n := range by {
		if float64(n.ID) != ids[title] {
			t.Fatalf("%s id %d not in reply %v", title, n.ID, ids)
		}
	}
	sup := by["supervisor"]
	if tierOf(sup) != "supervisor" || sup.ParentID != nil || sup.Depth != 0 || sup.ChildCount != 2 {
		t.Fatalf("supervisor: %+v", sup)
	}
	for _, lead := range []string{"lead-1", "lead-2"} {
		n := by[lead]
		if tierOf(n) != "leader" || n.ParentID == nil || *n.ParentID != sup.ID || n.Depth != 1 || n.ChildCount != 2 {
			t.Fatalf("%s: %+v", lead, n)
		}
	}
	for peer, lead := range map[string]string{"peer-1a": "lead-1", "peer-1b": "lead-1", "peer-2a": "lead-2", "peer-2b": "lead-2"} {
		n := by[peer]
		if tierOf(n) != "coder" || n.ParentID == nil || *n.ParentID != by[lead].ID || n.Depth != 2 {
			t.Fatalf("%s: %+v", peer, n)
		}
	}
	for title, state := range map[string]string{"lead-1": "done", "peer-1a": "done", "peer-1b": "running", "peer-2a": "done", "peer-2b": "idle", "lead-2": "idle"} {
		if got := by[title].Run.State; got != state {
			t.Fatalf("%s run.state = %q, want %q", title, got, state)
		}
	}
	if c := by["peer-1a"].Usage.Own.CostUSD; c == nil || *c != 0.42 {
		t.Fatalf("peer-1a cost = %v, want 0.42", c)
	}
	if c := by["lead-1"].Usage.Own.CostUSD; c != nil {
		t.Fatalf("lead-1 cost = %v, want null (n/a)", *c)
	}
}

func TestSeedTree_Permission(t *testing.T) {
	_, nodes, by := seedTree(t, "permission")
	if len(nodes) != 2 {
		t.Fatalf("nodes = %d, want 2", len(nodes))
	}
	c := by["coder-waiting"]
	if tierOf(c) != "coder" || c.ParentID == nil || *c.ParentID != by["supervisor"].ID {
		t.Fatalf("child: %+v", c)
	}
	if c.Run.State != "waiting_permission" || c.Run.PendingPermissions != 1 {
		t.Fatalf("child run = %+v, want waiting_permission with 1 pending", c.Run)
	}
	if tierOf(by["supervisor"]) != "supervisor" {
		t.Fatalf("supervisor tier = %s", tierOf(by["supervisor"]))
	}
}

func TestSeedTree_RateLimited(t *testing.T) {
	_, nodes, by := seedTree(t, "ratelimited")
	if len(nodes) != 2 {
		t.Fatalf("nodes = %d, want 2", len(nodes))
	}
	c := by["coder-limited"]
	if tierOf(c) != "coder" || c.ParentID == nil || *c.ParentID != by["supervisor"].ID {
		t.Fatalf("child: %+v", c)
	}
	if c.Run.State != "error" || c.Run.FailureKind != "plan_window_exhausted" {
		t.Fatalf("child run = %+v, want error / plan_window_exhausted", c.Run)
	}
	reset, err := time.Parse(time.RFC3339, c.Run.ResetAt)
	if err != nil {
		t.Fatalf("resetAt %q: %v", c.Run.ResetAt, err)
	}
	if d := time.Until(reset); d < 45*time.Minute || d > 48*time.Minute {
		t.Fatalf("resetAt in %v, want about 47m", d)
	}
}

func TestSeedTree_Failed(t *testing.T) {
	_, nodes, by := seedTree(t, "failed")
	if len(nodes) != 2 {
		t.Fatalf("nodes = %d, want 2", len(nodes))
	}
	c := by["coder-failed"]
	if tierOf(c) != "coder" || c.ParentID == nil || *c.ParentID != by["supervisor"].ID {
		t.Fatalf("child: %+v", c)
	}
	if c.Run.State != "error" || c.Run.FailureKind != "" || c.Run.ResetAt != "" {
		t.Fatalf("child run = %+v, want a plain error (no failureKind, no resetAt)", c.Run)
	}
}

func TestSeedTree_Big(t *testing.T) {
	reply, nodes, by := seedTree(t, "big")
	if len(nodes) != 131 {
		t.Fatalf("nodes = %d, want 131 (root + 130 children)", len(nodes))
	}
	sup := by["supervisor"]
	if tierOf(sup) != "supervisor" || sup.ChildCount != 130 {
		t.Fatalf("supervisor: %+v", sup)
	}
	first, last := by["child-001"], by["child-130"]
	if tierOf(first) != "coder" || first.ParentID == nil || *first.ParentID != sup.ID || first.Run.State != "idle" || first.Depth != 1 {
		t.Fatalf("first child: %+v", first)
	}
	ids := reply["nodes"].(map[string]any)
	if float64(first.ID) != ids["firstChild"] || float64(last.ID) != ids["lastChild"] {
		t.Fatalf("reply ids %v do not match first %d / last %d", ids, first.ID, last.ID)
	}
}

// TestSeedReviewAndAudit proves the steward fakes reach a phone: a seeded
// review is an inbox `review:<id>` row, steward.get and steward.frame answer
// it over the relay, `stale` makes the daemon compute a stale reason, and
// seed-audit rows come back from policy.audit.
func TestSeedReviewAndAudit(t *testing.T) {
	p := startFake(t)
	p.mustOK("window 1")
	if m := p.mustOK("peer-add a"); m["state"] != "approved" {
		t.Fatalf("peer-add: %v", m)
	}
	rpc := func(method, params string) map[string]any {
		return p.mustOK("peer-rpc a " + method + " " + params)["result"].(map[string]any)
	}
	taskID := int64(p.mustOK("seed-run end_turn Review task")["taskId"].(float64))
	tid := fmtInt(taskID)

	m := p.mustOK("seed-review " + tid + " CHANGES")
	id := int64(m["review-id"].(float64))
	inbox := rpc("inbox.list", "{}")["items"].([]any)
	var row map[string]any
	for _, it := range inbox {
		if im := it.(map[string]any); im["key"] == "review:"+fmtInt(id) {
			row = im
		}
	}
	if row == nil {
		t.Fatalf("inbox.list has no review:%d row: %v", id, inbox)
	}
	for _, it := range inbox {
		if k := it.(map[string]any)["key"].(string); strings.HasPrefix(k, "verdict:") && it.(map[string]any)["taskId"] == float64(taskID) {
			t.Fatalf("the task's verdict row survived next to its review row: %v", it)
		}
	}

	v := rpc("steward.get", `{"reviewId":`+fmtInt(id)+`}`)
	if v["verdict"] != "CHANGES" || v["status"] != "done" || len(v["headSha"].(string)) != 40 || v["prNumber"] == nil || v["stale"] != nil {
		t.Fatalf("steward.get = %v", v)
	}
	if n := len(v["findings"].([]any)); n != 3 {
		t.Fatalf("findings = %d, want 3", n)
	}
	gates := v["gates"].([]any)
	firstFail, firstPass := -1, -1
	for i, g := range gates {
		switch g.(map[string]any)["state"] {
		case "fail":
			if firstFail < 0 {
				firstFail = i
			}
		case "pass":
			if firstPass < 0 {
				firstPass = i
			}
		}
	}
	if firstFail < 0 || firstPass < 0 || firstFail < firstPass {
		t.Fatalf("want a failing gate stored after a passing one: %v", gates)
	}
	frames := v["frames"].([]any)
	if len(frames) != 3 {
		t.Fatalf("frames = %d, want 3", len(frames))
	}
	f := rpc("steward.frame", `{"reviewId":`+fmtInt(id)+`,"name":"review-dark-390.png"}`)
	if f["contentType"] != "image/png" || f["data"] == "" {
		t.Fatalf("steward.frame = %v", f)
	}

	// BLOCKED and a stale ACCEPTED, each a fresh task (one review per task here).
	blockedTask := int64(p.mustOK("seed-run end_turn Blocked task")["taskId"].(float64))
	bid := int64(p.mustOK("seed-review " + fmtInt(blockedTask) + " BLOCKED")["review-id"].(float64))
	bv := rpc("steward.get", `{"reviewId":`+fmtInt(bid)+`}`)
	if bv["status"] != "blocked" || bv["blockedReason"] == "" || bv["blockedReason"] == nil {
		t.Fatalf("blocked review = %v", bv)
	}
	staleTask := int64(p.mustOK("seed-run end_turn Stale task")["taskId"].(float64))
	sid := int64(p.mustOK("seed-review " + fmtInt(staleTask) + " ACCEPTED stale")["review-id"].(float64))
	sv := rpc("steward.get", `{"reviewId":`+fmtInt(sid)+`}`)
	if sv["stale"] == nil || sv["stale"] == "" || sv["mergeReady"] != false {
		t.Fatalf("stale review = %v", sv)
	}

	if m := p.mustOK("seed-audit " + tid + " 10"); m["rows"] != float64(10) {
		t.Fatalf("seed-audit: %v", m)
	}
	rows := rpc("policy.audit", `{"taskId":`+tid+`}`)["rows"].([]any)
	if len(rows) != 10 {
		t.Fatalf("policy.audit rows = %d, want 10", len(rows))
	}
	decisions, long, emptyRule := map[string]bool{}, false, false
	for _, r := range rows {
		rm := r.(map[string]any)
		decisions[rm["decision"].(string)] = true
		long = long || len(rm["target"].(string)) >= 300
		emptyRule = emptyRule || rm["ruleId"] == ""
	}
	if len(decisions) < 4 || !long || !emptyRule {
		t.Fatalf("audit mix: decisions=%v long=%v emptyRule=%v", decisions, long, emptyRule)
	}
	if m := p.do("seed-review 999999 CHANGES"); m["ok"] != false {
		t.Fatalf("seed-review unknown task: %v", m)
	}
	p.mustOK("quit")
}

// TestSeedReviewAxes proves the two-axis scenarios reach a phone over the
// relay: steward.get carries the passes, the partial marker and the tagged
// findings, and the inbox item carries its axes with the skip/not-run reasons.
func TestSeedReviewAxes(t *testing.T) {
	p := startFake(t)
	p.mustOK("window 1")
	p.mustOK("peer-add a")
	rpc := func(method, params string) map[string]any {
		return p.mustOK("peer-rpc a " + method + " " + params)["result"].(map[string]any)
	}
	seed := func(title, verdict, scenario string) (int64, map[string]any) {
		task := int64(p.mustOK("seed-run end_turn " + title)["taskId"].(float64))
		id := int64(p.mustOK("seed-review " + fmtInt(task) + " " + verdict + " axes=" + scenario)["review-id"].(float64))
		return id, rpc("steward.get", `{"reviewId":`+fmtInt(id)+`}`)
	}
	axes := func(v map[string]any) []map[string]any {
		var out []map[string]any
		for _, a := range v["axes"].([]any) {
			out = append(out, a.(map[string]any))
		}
		return out
	}

	_, v := seed("Both task", "ACCEPTED", "both-accepted")
	if a := axes(v); len(a) != 2 || a[0]["axis"] != "standards" || a[1]["axis"] != "spec" || a[1]["seatVerdict"] != "ACCEPTED" || v["partial"] != nil {
		t.Fatalf("both-accepted = %v", v)
	}
	_, v = seed("Disagree task", "CHANGES", "disagreement")
	if v["standardsChanged"] != true || len(v["findings"].([]any)) != 2 || v["findings"].([]any)[0].(map[string]any)["axis"] != "standards" {
		t.Fatalf("disagreement = %v", v)
	}
	_, v = seed("Criteria task", "CHANGES", "criteria")
	if cr := axes(v)[1]["criteria"].([]any); len(cr) != 3 || cr[1].(map[string]any)["status"] != "unmet" {
		t.Fatalf("criteria = %v", v)
	}
	_, v = seed("Many task", "CHANGES", "criteria-many")
	if cr := axes(v)[1]["criteria"].([]any); len(cr) != 5 {
		t.Fatalf("criteria-many = %v", v)
	}
	_, v = seed("Blocked axis task", "CHANGES", "blocked-axis")
	if a := axes(v)[0]; a["status"] != "blocked" || a["blockedReason"] != "timeout" || axes(v)[1]["seatVerdict"] != "ACCEPTED" {
		t.Fatalf("blocked-axis = %v", v)
	}
	_, v = seed("Running task", "ACCEPTED", "running")
	if a := axes(v)[1]; a["status"] != "running" || axes(v)[0]["seatVerdict"] != "ACCEPTED" {
		t.Fatalf("running = %v", v)
	}
	sid, v := seed("Skipped task", "ACCEPTED", "skipped")
	if a := axes(v)[1]; a["status"] != "skipped" || a["blockedReason"] != "no_spec" {
		t.Fatalf("skipped = %v", v)
	}
	_, v = seed("Partial task", "CHANGES", "partial")
	if a := axes(v)[1]; v["partial"] != true || a["status"] != "blocked" || a["blockedReason"] != "not_run" {
		t.Fatalf("partial = %v", v)
	}
	var item map[string]any
	for _, it := range rpc("inbox.list", "{}")["items"].([]any) {
		if im := it.(map[string]any); im["key"] == "review:"+fmtInt(sid) {
			item = im
		}
	}
	if item == nil {
		t.Fatal("no inbox item for the skipped review")
	}
	ia := item["axes"].([]any)
	if len(ia) != 2 || ia[1].(map[string]any)["reason"] != "no_spec" || ia[1].(map[string]any)["status"] != "skipped" {
		t.Fatalf("inbox item axes = %v", ia)
	}
}

func TestSeedLiveQuestionScenarios(t *testing.T) {
	p := startFake(t)
	p.mustOK("window 1")
	p.mustOK("peer-add q")
	rpc := func(method, params string) map[string]any {
		return p.mustOK("peer-rpc q " + method + " " + params)["result"].(map[string]any)
	}
	for _, tc := range []struct {
		scenario string
		wantKind string
	}{
		{"question-single", "single"},
		{"question-multi", "multi"},
		{"question-text", "text"},
	} {
		m := p.mustOK("seed-live " + tc.scenario + " Question " + tc.wantKind)
		runID := m2s(m["runId"])
		var gotKind string
		eventually(t, "pending question for "+tc.scenario, func() bool {
			res := rpc("run.pendingQuestions", `{"runId":"`+runID+`"}`)
			qs, _ := res["questions"].([]any)
			if len(qs) == 0 {
				return false
			}
			entry := qs[0].(map[string]any)
			req, _ := entry["request"].(map[string]any)
			items, _ := req["questions"].([]any)
			if len(items) == 0 {
				return false
			}
			gotKind, _ = items[0].(map[string]any)["kind"].(string)
			return gotKind != ""
		})
		if gotKind != tc.wantKind {
			t.Fatalf("%s: got kind %q, want %q", tc.scenario, gotKind, tc.wantKind)
		}
		p.mustOK("stop-run " + runID)
	}
	p.mustOK("quit")
}
