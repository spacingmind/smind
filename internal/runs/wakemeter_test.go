package runs

import (
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func meterInt(v int64) *int64       { return &v }
func meterFloat(v float64) *float64 { return &v }

func meterCount(s, sub string) int { return strings.Count(s, sub) }

// waitWakeRun waits for the delivered child-event wake on chat and returns
// it. Another wake (the init run's own follow notice) can be delivered first,
// so it selects by the child-event marker rather than by run order.
func waitWakeRun(t *testing.T, e *notifyEnv, chat int64) RunSummary {
	t.Helper()
	var wake RunSummary
	waitUntil(t, "child event wake delivered", func() bool {
		for _, r := range e.reg.List(chat) {
			if strings.Contains(r.Prompt, "<child-response") {
				wake = r
				return true
			}
		}
		return false
	})
	return wake
}

// TestWakeMeter_ChildEventReceiverScope: the meter on a child event is the
// receiving chat's last reported state, never the finished child's context,
// and the context is labelled last reported (not a live measurement).
func TestWakeMeter_ChildEventReceiverScope(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	chat := e.parentChat.ID
	initRun := e.reg.List(chat)[0].ID
	if err := e.st.UpsertRunUsage(store.RunUsage{
		RunID: initRun, TaskID: e.task.ID, ChatID: &chat,
		InputTokens: meterInt(1000), CachedInputTokens: meterInt(250), OutputTokens: meterInt(100),
		CostUSD: meterFloat(0.25), ContextUsed: meterInt(5000), ContextSize: meterInt(200000),
	}); err != nil {
		t.Fatalf("UpsertRunUsage(parent) error = %v", err)
	}

	// A finished child run with its own reported context: the meter must
	// never show it.
	const childRun = "child-meter"
	e.row(t, childRun, e.child.ID, "done", "", "user", chat, time.Now())
	if err := e.st.UpsertRunUsage(store.RunUsage{
		RunID: childRun, TaskID: e.child.ID,
		InputTokens: meterInt(999000), ContextUsed: meterInt(900000), ContextSize: meterInt(1000000),
	}); err != nil {
		t.Fatalf("UpsertRunUsage(child) error = %v", err)
	}
	evalFollows(t, e.reg, e.child.ID)

	wake := waitWakeRun(t, e, chat)
	if !strings.Contains(wake.Prompt, "- resources: context 5.0k/200.0k (last reported)") {
		t.Fatalf("meter did not carry the receiving chat's last reported context:\n%s", wake.Prompt)
	}
	for _, child := range []string{"900.0k", "1.0M", "999.0k"} {
		if strings.Contains(wake.Prompt, child) {
			t.Fatalf("meter leaked the finished child's facts (%s):\n%s", child, wake.Prompt)
		}
	}
}

// TestWakeMeter_BatchOneLine: a coalesced item holding several events gets
// exactly one meter line, after all of them.
func TestWakeMeter_BatchOneLine(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	chat := e.parentChat.ID
	in := store.ChildEventInput{
		ChatID: chat, Block: "- task #1 \"a\" run r1: done", RunConfig: "{}",
		Now: time.Now(), Debounce: time.Hour, MaxHold: time.Hour,
	}
	for _, block := range []string{"- task #1 \"a\" run r1: done", "- task #2 \"b\" run r2: error"} {
		in.Block = block
		if _, _, err := e.st.EnqueueChildEvent(in); err != nil {
			t.Fatalf("EnqueueChildEvent(%q) error = %v", block, err)
		}
	}
	// Due now: the held batch is delivered as one item.
	in.Block, in.Debounce = "- task #3 \"c\" run r3: done", 0
	if _, _, err := e.st.EnqueueChildEvent(in); err != nil {
		t.Fatalf("EnqueueChildEvent(due) error = %v", err)
	}
	e.reg.deliverOne(chat)

	wake := e.reg.List(chat)[0]
	if got := meterCount(wake.Prompt, wakeMeterPrefix); got != 1 {
		t.Fatalf("meter lines = %d, want exactly 1:\n%s", got, wake.Prompt)
	}
	for _, block := range []string{"task #1", "task #2", "task #3"} {
		if !strings.Contains(wake.Prompt, block) {
			t.Fatalf("batch lost %s:\n%s", block, wake.Prompt)
		}
	}
	if i, j := strings.Index(wake.Prompt, wakeMeterPrefix), strings.LastIndex(wake.Prompt, "task #3"); i < j {
		t.Fatalf("meter is not after the batch:\n%s", wake.Prompt)
	}
}

// TestWakeMeter_UnknownValuesAndNoBudget: nothing reported reads unknown or
// not configured, never zero.
func TestWakeMeter_UnknownValuesAndNoBudget(t *testing.T) {
	t.Parallel()
	line := BuildWakeMeterLine(WakeMeterFacts{})
	for _, want := range []string{
		"context unknown", "turn in unknown", "(cached unknown)", "out unknown",
		"cost turn unknown", "chat unknown", "chat elapsed unknown", "tree budget not configured",
	} {
		if !strings.Contains(line, want) {
			t.Fatalf("line %q lacks %q", line, want)
		}
	}
	for _, bad := range []string{"$0.00", "0%", "NaN", "Inf", "\n"} {
		if strings.Contains(line, bad) {
			t.Fatalf("unknown facts rendered as %q: %q", bad, line)
		}
	}
}

// TestWakeMeter_CachedShareZeroDenominator: a zero prompt total has no
// share (never 0/0), and a known share still renders.
func TestWakeMeter_CachedShareZeroDenominator(t *testing.T) {
	t.Parallel()
	zero := BuildWakeMeterLine(WakeMeterFacts{
		InputTokens: meterInt(0), CachedInputTokens: meterInt(0), CacheWriteTokens: meterInt(0),
	})
	if !strings.Contains(zero, "cached 0, share unknown") {
		t.Fatalf("0/0 share = %q, want share unknown", zero)
	}
	if strings.Contains(zero, "%") {
		t.Fatalf("0/0 share printed a percentage: %q", zero)
	}
	// A real denominator: 0 cached of 100 prompt tokens is a reported 0%.
	real := BuildWakeMeterLine(WakeMeterFacts{
		InputTokens: meterInt(0), CachedInputTokens: meterInt(0), CacheWriteTokens: meterInt(100),
	})
	if !strings.Contains(real, "cached 0, 0%") {
		t.Fatalf("0 of 100 = %q, want a 0%% share", real)
	}
	// Input unknown: the share has no denominator even with a cache read.
	partial := BuildWakeMeterLine(WakeMeterFacts{CachedInputTokens: meterInt(10)})
	if !strings.Contains(partial, "cached 10, share unknown") {
		t.Fatalf("missing input = %q, want share unknown", partial)
	}
}

// TestWakeMeter_TreeBudgetUnknownSpend: a tree budget with a run that
// reported no cost shows a bounded spend and remaining, never an exact one.
func TestWakeMeter_TreeBudgetUnknownSpend(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	budget := 10.0
	if err := e.st.SetTaskBudget(e.task.ID, &budget); err != nil {
		t.Fatalf("SetTaskBudget() error = %v", err)
	}
	initRun := e.reg.List(e.parentChat.ID)[0].ID
	if err := e.st.UpsertRunUsage(store.RunUsage{RunID: initRun, TaskID: e.task.ID, CostUSD: meterFloat(2)}); err != nil {
		t.Fatalf("UpsertRunUsage() error = %v", err)
	}

	// The child run finished without reporting a cost: one unknown run.
	e.childRun(t, e.child.ID, StatusDone)

	wake := waitWakeRun(t, e, e.parentChat.ID)
	if !strings.Contains(wake.Prompt, "tree budget $10.00, spent ≥ $2.00 (1 run unreported), left ≤ $8.00") {
		t.Fatalf("unknown spend not bounded in the meter:\n%s", wake.Prompt)
	}

	// The pure renderer still gives the exact form when every run reported.
	exact := BuildWakeMeterLine(WakeMeterFacts{
		TreeBudgetUSD: meterFloat(10), TreeSpentUSD: 2.5, TreeSpendKnown: true,
	})
	if !strings.Contains(exact, "tree budget $7.50 left of $10.00") {
		t.Fatalf("exact remaining = %q", exact)
	}
}

// TestWakeMeter_RetryFreshSampleNoExtraLine: a retried wake drops the old
// sample, renders exactly one fresh line at delivery, and computing a meter
// starts no run (no provider call).
func TestWakeMeter_RetryFreshSampleNoExtraLine(t *testing.T) {
	t.Parallel()
	e := newNotifyEnv(t)
	chat := e.parentChat.ID
	initRun := e.reg.List(chat)[0].ID
	if err := e.st.UpsertRunUsage(store.RunUsage{
		RunID: initRun, TaskID: e.task.ID, ChatID: &chat,
		InputTokens: meterInt(1000), ContextUsed: meterInt(1000), ContextSize: meterInt(100000),
	}); err != nil {
		t.Fatalf("UpsertRunUsage() error = %v", err)
	}
	e.childRun(t, e.child.ID, StatusDone)
	first := waitWakeRun(t, e, chat)
	if !strings.Contains(first.Prompt, "context 1.0k/100.0k") {
		t.Fatalf("first wake lacks the sample:\n%s", first.Prompt)
	}

	// A retry derived from the delivered prompt carries no stale meter.
	r := &run{id: first.ID, taskID: e.task.ID, chatID: chat, provider: taskrunner.ProviderGLM, prompt: first.Prompt}
	if !e.reg.enqueueRetry(r, transientRetryPreface, nil, true) {
		t.Fatal("enqueueRetry() = false, want the retry queued")
	}
	items, err := e.st.ListChatQueue(chat)
	if err != nil {
		t.Fatalf("ListChatQueue() error = %v", err)
	}
	var queued *store.ChatQueueItem
	for i := range items {
		if items[i].Status == store.ChatQueueStatusQueued {
			queued = &items[i]
		}
	}
	if queued == nil {
		t.Fatal("no queued retry item")
	}
	if strings.Contains(queued.Prompt, wakeMeterPrefix) {
		t.Fatalf("retry prompt kept the old meter:\n%s", queued.Prompt)
	}

	// A newer sample: delivery must use it, once.
	if err := e.st.UpsertRunUsage(store.RunUsage{
		RunID: initRun, TaskID: e.task.ID, ChatID: &chat,
		InputTokens: meterInt(7000), ContextUsed: meterInt(7000), ContextSize: meterInt(100000),
	}); err != nil {
		t.Fatalf("UpsertRunUsage(new) error = %v", err)
	}
	// No provider call, no extra run: computing the meter only reads.
	before := len(e.reg.List(chat))
	_ = e.reg.wakeMeterLine(chat)
	if after := len(e.reg.List(chat)); after != before {
		t.Fatalf("wakeMeterLine started a run: %d -> %d", before, after)
	}

	e.reg.deliverOne(chat)
	waitUntil(t, "retry delivered", func() bool { return len(e.reg.List(chat)) > before })
	retry := e.reg.List(chat)[0]
	if got := meterCount(retry.Prompt, wakeMeterPrefix); got != 1 {
		t.Fatalf("meter lines = %d, want exactly 1:\n%s", got, retry.Prompt)
	}
	if !strings.Contains(retry.Prompt, "context 7.0k/100.0k") || strings.Contains(retry.Prompt, "context 1.0k/100.0k") {
		t.Fatalf("retry did not use a fresh sample:\n%s", retry.Prompt)
	}
}

// TestWakeMeter_PreservesHandoffAndEventLimit: the meter is appended outside
// the untrusted element, the handoff block survives byte for byte, and the
// event stays within its documented bound.
func TestWakeMeter_PreservesHandoffAndEventLimit(t *testing.T) {
	t.Parallel()
	handoff := "```json\n{\"status\":\"done\",\"branch\":\"b\",\"commits\":[\"abc\"],\"tests_run\":\"go test\",\"not_verified\":\"\",\"notes\":\"" +
		strings.Repeat("x", 3000) + "\"}\n```"
	block := BuildChildEventBlock(ChildEventFacts{
		TaskID: 7, Title: "peer", RunID: "r1", Status: "done", LastText: "preamble " + handoff,
	})
	if !strings.Contains(block, handoff) {
		t.Fatal("the handoff block was not kept whole by BuildChildEventBlock")
	}
	line := BuildWakeMeterLine(WakeMeterFacts{ContextUsed: meterInt(10), ContextSize: meterInt(100)})
	delivered := appendWakeMeter(block, line)

	if !strings.Contains(delivered, handoff) {
		t.Fatal("the meter changed the handoff block")
	}
	meter := strings.Index(delivered, wakeMeterPrefix)
	close := strings.Index(delivered, "</child-response>")
	if meter < 0 || close < 0 || meter < close {
		t.Fatalf("meter is not outside the untrusted element (meter %d, close %d):\n%s", meter, close, delivered)
	}
	if got := strings.TrimSpace(delivered[:meter]); got != block {
		t.Fatalf("the original event changed:\n got %q\nwant %q", got, block)
	}
	if len(delivered) > 6*1024 {
		t.Fatalf("delivered event = %d bytes, over the documented 6 KiB bound", len(delivered))
	}
}
