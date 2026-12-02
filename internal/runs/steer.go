package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/attach"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

const steerTextCap = 65536

const (
	steerStateSent     = "sent"
	steerStateEchoed   = "echoed"
	steerStateQueued   = "queued"
	steerStateFailed   = "failed"
	steerFallbackQueue = "queue"

	steerReasonSource      = "source"
	steerReasonUnsupported = "unsupported"
	steerReasonNoLiveTurn  = "no_live_turn"
	steerReasonWriteFailed = "write_failed"
)

var (
	errSteerAlreadyPending = errors.New("runs: steer: a steer is already pending")
	errSteerAttachments    = errors.New("runs: steer: attachments are not accepted")
	errSteerSettings       = errors.New("runs: steer: a steer cannot change the model, permission mode, autoAccept, or thinking level")
)

// steerBusy is the busy-chat path of whenBusy steer (ADR-0021 amendment).
// The speculative run has already been cancelled. The text is injected, or
// enqueued exactly once, or refused with nothing enqueued.
func (reg *Registry) steerBusy(ctx context.Context, runner *taskrunner.Runner, chatID int64, provider taskrunner.Provider, prompt string, perm taskrunner.PermissionSettings, thinkingLevel taskrunner.ThinkingLevel, model, source string, fromTaskID, fromChatID, replyChatID, profileID int64, attachments attach.Set, busyRunID string, noLive bool) (StartOutcome, error) {
	live := reg.runByID(busyRunID)
	if live != nil && !runStillGoing(live) {
		live = nil
	}

	// Human and orchestrator steer. Every other source degrades to the queue
	// and the provider is not called, even when the settings differ.
	if source != store.ChatQueueSourceHuman && source != store.ChatQueueSourceOrchestrator {
		return reg.fallbackSteer(live, chatID, prompt, provider, perm, thinkingLevel, model, source, fromTaskID, fromChatID, replyChatID, profileID, steerReasonSource)
	}
	if len(attachments.Items) > 0 {
		return StartOutcome{}, errSteerAttachments
	}
	if len(prompt) > steerTextCap {
		return StartOutcome{}, fmt.Errorf("runs: steer: text is %d bytes, the cap is %d", len(prompt), steerTextCap)
	}
	if live != nil && steerSettingsDiffer(live, provider, model, perm, thinkingLevel) {
		return StartOutcome{}, errSteerSettings
	}

	supports := false
	if runner != nil {
		if info, ok := runner.ProviderCatalogFor(provider); ok {
			supports = info.SupportsSteer
		}
	}
	if !supports || live == nil || noLive {
		reason := steerReasonNoLiveTurn
		if !supports {
			reason = steerReasonUnsupported
		}
		return reg.fallbackSteer(live, chatID, prompt, provider, perm, thinkingLevel, model, source, fromTaskID, fromChatID, replyChatID, profileID, reason)
	}

	ev, err := reg.openSteer(live, prompt, source)
	if err != nil {
		return StartOutcome{}, err
	}
	ack, werr := reg.writeSteer(ctx, runner, chatID, provider, prompt)
	if werr != nil {
		// A failed write is not dropped: enqueue the text once.
		return reg.failOpenSteer(live, model, steerWriteReason(werr))
	}
	if ack.EchoedNow {
		reg.markSteerEchoed(live, ev.SteerID, ack.TurnID)
	}
	return StartOutcome{Steered: true, RunID: live.id, SteerID: ev.SteerID, Model: model}, nil
}

func steerWriteReason(err error) string {
	if errors.Is(err, taskrunner.ErrNoLiveTurn) {
		return steerReasonNoLiveTurn
	}
	return steerReasonWriteFailed
}

func (reg *Registry) writeSteer(ctx context.Context, runner *taskrunner.Runner, chatID int64, provider taskrunner.Provider, text string) (taskrunner.SteerAck, error) {
	if reg.testSteer != nil {
		return reg.testSteer(ctx, chatID, provider, text)
	}
	if runner == nil {
		return taskrunner.SteerAck{}, taskrunner.ErrNoLiveTurn
	}
	return runner.Steer(ctx, chatID, provider, text)
}

func (reg *Registry) runByID(id string) *run {
	if id == "" {
		return nil
	}
	reg.mu.Lock()
	r := reg.runs[id]
	reg.mu.Unlock()
	return r
}

func runStillGoing(r *run) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status == StatusRunning
}

func steerSettingsDiffer(r *run, provider taskrunner.Provider, model string, perm taskrunner.PermissionSettings, thinking taskrunner.ThinkingLevel) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.provider != provider || r.model != model || r.perm.Mode != perm.Mode || r.perm.AutoAccept != perm.AutoAccept {
		return true
	}
	if thinking != "" && thinking != r.thinkingLevel {
		return true
	}
	return false
}

// openSteer records user_steer state sent and marks it in flight. The
// one-steer-in-flight guard is the check under r.mu: a second steer while
// state is sent returns errSteerAlreadyPending and does not call the provider.
func (reg *Registry) openSteer(r *run, text, source string) (taskrunner.SteerEvent, error) {
	id, err := newRunID()
	if err != nil {
		return taskrunner.SteerEvent{}, err
	}
	ev := taskrunner.SteerEvent{SteerID: id, Text: text, Source: source, State: steerStateSent, At: time.Now().UTC()}
	r.mu.Lock()
	if r.steer != nil && r.steer.State == steerStateSent {
		r.mu.Unlock()
		return taskrunner.SteerEvent{}, errSteerAlreadyPending
	}
	cp := ev
	r.steer = &cp
	r.mu.Unlock()
	reg.recordSteer(r, ev)
	return ev, nil
}

func (reg *Registry) markSteerEchoed(r *run, steerID, turnID string) {
	r.mu.Lock()
	if r.steer == nil || r.steer.SteerID != steerID {
		r.mu.Unlock()
		return
	}
	r.steer.State = steerStateEchoed
	r.steer.TurnID = turnID
	ev := *r.steer
	r.mu.Unlock()
	reg.recordSteer(r, ev)
}

// failOpenSteer claims an in-flight sent steer and enqueues it once. The
// loser of the race with finish returns the item finish already queued.
func (reg *Registry) failOpenSteer(r *run, model, reason string) (StartOutcome, error) {
	r.mu.Lock()
	if r.steer == nil || r.steer.State != steerStateSent {
		text, id := "", ""
		if r.steer != nil {
			text, id = r.steer.Text, r.steer.SteerID
		}
		chatID := r.chatID
		r.mu.Unlock()
		return reg.lookupSteerOutcome(chatID, text, model, id, reason)
	}
	ev := *r.steer
	ev.State = steerStateQueued
	r.steer.State = steerStateQueued
	provider, perm, thinking := r.provider, r.perm, r.thinkingLevel
	source := ev.Source
	reply, profile, chatID := r.replyChatID, r.profileID, r.chatID
	if model == "" {
		model = r.model
	}
	r.mu.Unlock()

	item, err := reg.enqueueSteerItem(chatID, ev.Text, provider, perm, thinking, model, source, 0, 0, reply, profile)
	if err != nil {
		ev.State = steerStateFailed
		r.mu.Lock()
		if r.steer != nil && r.steer.SteerID == ev.SteerID {
			r.steer.State = steerStateFailed
		}
		r.mu.Unlock()
		reg.recordSteer(r, ev)
		return StartOutcome{}, err
	}
	reg.recordSteer(r, ev)
	reg.notifyQueueUpdated(chatID)
	reg.deliverOne(chatID)
	reg.armQueueWake()
	return StartOutcome{
		Queued: true, QueueItemID: item.ID, Model: model,
		SteerID: ev.SteerID, SteerFallback: steerFallbackQueue, SteerFallbackReason: reason,
	}, nil
}

// fallbackSteer enqueues text that was never written to the provider.
// It records user_steer state queued when a live run exists, and does not
// mark a steer in flight.
func (reg *Registry) fallbackSteer(live *run, chatID int64, prompt string, provider taskrunner.Provider, perm taskrunner.PermissionSettings, thinking taskrunner.ThinkingLevel, model, source string, fromTaskID, fromChatID, replyChatID, profileID int64, reason string) (StartOutcome, error) {
	id, err := newRunID()
	if err != nil {
		return StartOutcome{}, err
	}
	ev := taskrunner.SteerEvent{SteerID: id, Text: prompt, Source: source, State: steerStateQueued, At: time.Now().UTC()}
	item, err := reg.enqueueSteerItem(chatID, prompt, provider, perm, thinking, model, source, fromTaskID, fromChatID, replyChatID, profileID)
	if err != nil {
		if live != nil {
			ev.State = steerStateFailed
			reg.recordSteer(live, ev)
		}
		return StartOutcome{}, err
	}
	if live != nil {
		reg.recordSteer(live, ev)
	}
	reg.notifyQueueUpdated(chatID)
	reg.deliverOne(chatID)
	reg.armQueueWake()
	return StartOutcome{
		Queued: true, QueueItemID: item.ID, Model: model,
		SteerID: id, SteerFallback: steerFallbackQueue, SteerFallbackReason: reason,
	}, nil
}

// enqueueUnackedSteer queues a steer that was written and never acked.
// Called at the start of finish, while the run is still running.
func (reg *Registry) enqueueUnackedSteer(r *run) {
	r.mu.Lock()
	if r.steer == nil || r.steer.State != steerStateSent {
		r.mu.Unlock()
		return
	}
	ev := *r.steer
	ev.State = steerStateQueued
	r.steer.State = steerStateQueued
	provider, perm, thinking, model := r.provider, r.perm, r.thinkingLevel, r.model
	source := ev.Source
	reply, profile, chatID := r.replyChatID, r.profileID, r.chatID
	r.mu.Unlock()

	_, err := reg.enqueueSteerItem(chatID, ev.Text, provider, perm, thinking, model, source, 0, 0, reply, profile)
	if err != nil {
		ev.State = steerStateFailed
		r.mu.Lock()
		if r.steer != nil && r.steer.SteerID == ev.SteerID {
			r.steer.State = steerStateFailed
		}
		r.mu.Unlock()
		reg.recordSteer(r, ev)
		return
	}
	reg.recordSteer(r, ev)
	reg.notifyQueueUpdated(chatID)
	reg.deliverOne(chatID)
	reg.armQueueWake()
}

func (reg *Registry) enqueueSteerItem(chatID int64, prompt string, provider taskrunner.Provider, perm taskrunner.PermissionSettings, thinking taskrunner.ThinkingLevel, model, source string, fromTaskID, fromChatID, replyChatID, profileID int64) (store.ChatQueueItem, error) {
	cfg, err := json.Marshal(chatQueueRunConfig{
		Provider: string(provider), PermissionMode: perm.Mode, AutoAccept: perm.AutoAccept,
		ThinkingLevel: string(thinking), Model: model, ReplyChatID: replyChatID, ProfileID: profileID,
	})
	if err != nil {
		return store.ChatQueueItem{}, fmt.Errorf("runs: steer: encode run config: %w", err)
	}
	item, err := reg.st.EnqueueChatPromptAttach(chatID, prompt, string(cfg), source, 0, fromTaskID, fromChatID, "")
	if err != nil {
		return store.ChatQueueItem{}, fmt.Errorf("runs: steer: %w", err)
	}
	return item, nil
}

func (reg *Registry) lookupSteerOutcome(chatID int64, prompt, model, steerID, reason string) (StartOutcome, error) {
	items, err := reg.st.ListChatQueue(chatID)
	if err != nil {
		return StartOutcome{}, err
	}
	var id int64
	for _, it := range items {
		if it.Prompt == prompt {
			id = it.ID
			break
		}
	}
	return StartOutcome{
		Queued: true, QueueItemID: id, Model: model,
		SteerID: steerID, SteerFallback: steerFallbackQueue, SteerFallbackReason: reason,
	}, nil
}

func (reg *Registry) recordSteer(r *run, ev taskrunner.SteerEvent) {
	cp := ev
	reg.record(r, Event{Type: taskrunner.EventTypeUserSteer, Text: ev.Text, Steer: &cp})
}

// absorbClaudeUserLine turns a replayed Claude user line into user_steer
// echoed when it matches the pending steer, and drops the prompt echo.
// It reports whether the line was consumed.
func (reg *Registry) absorbClaudeUserLine(r *run, text string) bool {
	r.mu.Lock()
	prompt, delivered := r.prompt, r.deliveredPrompt
	var echoed *taskrunner.SteerEvent
	if r.steer != nil && r.steer.State == steerStateSent && r.steer.Text == text {
		r.steer.State = steerStateEchoed
		cp := *r.steer
		echoed = &cp
	}
	r.mu.Unlock()
	if echoed != nil {
		reg.recordSteer(r, *echoed)
		return true
	}
	if text == prompt || (delivered != "" && text == delivered) {
		return true
	}
	return false
}
