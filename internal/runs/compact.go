package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// Chat compaction (#1151). A compaction is a VIEW over a chat's history: older
// turns become a bounded summary, the newest turns stay verbatim, and the pair
// is delivered once to the fresh provider session the next run starts. Nothing
// in the runs or their events is touched, so a compaction can be restored or
// redone. The summary of tool calls and permission decisions is a count marker
// the engine adds itself, so no Summariser can drop it.

// CompactTurn is one finished turn of a chat as the compaction sees it.
type CompactTurn struct {
	RunID  string
	Prompt string
	Answer string
	// Tool calls and permission decisions of the turn. Their payloads never
	// enter a summary; the counts become the omission marker.
	ToolCalls           int
	ToolFailures        int
	PermissionDecisions int
}

// Omitted counts what a compaction's summary left out.
type Omitted struct {
	Turns               int `json:"turns"`
	ToolCalls           int `json:"toolCalls"`
	ToolFailures        int `json:"toolFailures"`
	PermissionDecisions int `json:"permissionDecisions"`
}

// Summariser condenses the older turns into at most maxBytes of text. It is
// injected so tests (and a later provider-backed one) never share a code path
// with a live send. The engine, not the Summariser, adds the omission marker.
type Summariser interface {
	Summarise(ctx context.Context, older []CompactTurn, maxBytes int) (string, error)
}

// CompactOptions bounds a compaction.
type CompactOptions struct {
	// KeepTurns is how many of the newest turns stay verbatim (>= 1).
	KeepTurns int
	// BudgetTokens bounds the whole seed (summary, marker, kept turns), at
	// compactBytesPerToken bytes per token.
	BudgetTokens int
	Summariser   Summariser
}

// CompactResult is a built compaction, ready to store.
type CompactResult struct {
	Summary         string
	Seed            string
	KeptFromRunID   string
	TurnsSummarised int
	TurnsKept       int
	SizeBytes       int
	TokenEstimate   int
	Omitted         Omitted
}

// ErrNothingToCompact is returned when the chat has no more turns than the
// keep-recent window, so there is nothing older to summarise.
var ErrNothingToCompact = errors.New("nothing to compact: the chat has no turns older than the keep-recent window")

const (
	compactBytesPerToken = 4
	// compactKeptFieldMax is the first per-field cap on a kept turn's text; it
	// halves until the seed fits the budget. A turn that fits is never cut.
	compactKeptFieldMax = 16 << 10
	compactKeptFieldMin = 32
)

// EstimateTokens is the 4-bytes-per-token estimate used for budgets.
func EstimateTokens(bytes int) int { return (bytes + compactBytesPerToken - 1) / compactBytesPerToken }

// ExtractiveSummariser is the default Summariser: no model, no network. Each
// older turn becomes a short question/answer line, oldest dropped first (with a
// count) when maxBytes is tight.
type ExtractiveSummariser struct{}

// Summarise implements Summariser.
func (ExtractiveSummariser) Summarise(_ context.Context, older []CompactTurn, maxBytes int) (string, error) {
	const field = 240
	lines := make([]string, 0, len(older))
	for i, t := range older {
		line := fmt.Sprintf("%d. User: %s\n   Assistant: %s", i+1, oneLine(neutralise(clip(strings.TrimSpace(t.Prompt), field))), oneLine(neutralise(clip(strings.TrimSpace(t.Answer), field))))
		lines = append(lines, line)
	}
	// Newest summarised turns are the most useful: drop from the front.
	dropped := 0
	for len(lines) > 1 && joinedLen(lines) > maxBytes {
		lines = lines[1:]
		dropped++
	}
	out := strings.Join(lines, "\n")
	if dropped > 0 {
		out = fmt.Sprintf("(%d oldest summarised turn(s) are not described here.)\n", dropped) + out
	}
	return out, nil
}

func joinedLen(lines []string) int {
	n := 0
	for _, l := range lines {
		n += len(l) + 1
	}
	return n
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// BuildCompaction summarises turns[:len-KeepTurns] and keeps the rest
// verbatim, within BudgetTokens. It never reads a provider session or a
// network. The omission marker (tool calls, failures, permission decisions and
// turns that the summary does not carry) is part of every seed.
func BuildCompaction(ctx context.Context, turns []CompactTurn, opt CompactOptions) (CompactResult, error) {
	if opt.KeepTurns < 1 {
		opt.KeepTurns = 1
	}
	if opt.Summariser == nil {
		opt.Summariser = ExtractiveSummariser{}
	}
	if len(turns) <= opt.KeepTurns {
		return CompactResult{}, ErrNothingToCompact
	}
	budget := opt.BudgetTokens * compactBytesPerToken

	// Kept turns first: halve their per-field cap until the seed can hold a
	// non-empty summary within the budget; if even the smallest cap does not
	// fit, the oldest kept turn moves to the summarised side.
	keep := opt.KeepTurns
	var older, kept []CompactTurn
	var om Omitted
	var marker, keptText string
	for {
		older, kept = turns[:len(turns)-keep], turns[len(turns)-keep:]
		om = Omitted{Turns: len(older)}
		for _, t := range older {
			om.ToolCalls += t.ToolCalls
			om.ToolFailures += t.ToolFailures
			om.PermissionDecisions += t.PermissionDecisions
		}
		marker = omissionMarker(om)
		fieldMax := compactKeptFieldMax
		for {
			keptText = renderKept(kept, fieldMax)
			if compactFixedLen(marker, keptText)+compactSummaryFloor <= budget || fieldMax <= compactKeptFieldMin {
				break
			}
			fieldMax /= 2
		}
		if compactFixedLen(marker, keptText)+compactSummaryFloor <= budget || keep == 1 {
			break
		}
		keep--
	}
	room := budget - compactFixedLen(marker, keptText)
	if room < compactSummaryFloor {
		room = compactSummaryFloor
	}
	summary, err := opt.Summariser.Summarise(ctx, older, room)
	if err != nil {
		return CompactResult{}, fmt.Errorf("summarise: %w", err)
	}
	summary = strings.TrimSpace(summary)
	if len(summary) > room {
		summary = clip(summary, room-len(" ..."))
	}
	seed := compactSeed(summary, marker, keptText)
	keptFrom := ""
	if len(kept) > 0 {
		keptFrom = kept[0].RunID
	}
	return CompactResult{
		Summary:         summary,
		Seed:            seed,
		KeptFromRunID:   keptFrom,
		TurnsSummarised: len(older),
		TurnsKept:       len(kept),
		SizeBytes:       len(seed),
		TokenEstimate:   EstimateTokens(len(seed)),
		Omitted:         om,
	}, nil
}

// compactSummaryFloor is the least room the summary is given, so an absurdly
// long kept window still leaves the summary and its marker something to say.
const compactSummaryFloor = 256

const compactSeedHead = "This conversation continues an earlier one that was compacted. A summary of the older turns follows, then the most recent turns verbatim. Tool calls, file contents and reasoning of the older turns are not available to you, only what was said; the omission note says what was left out.\n\n"

func compactFixedLen(marker, keptText string) int {
	return len(compactSeedHead) + len("Summary of older turns:\n\n") + len(marker) + len("\n\nRecent turns, verbatim:\n\n") + len(keptText) + len("\n\n"+forkSeedEnd+"\n\n")
}

func compactSeed(summary, marker, keptText string) string {
	var b strings.Builder
	b.WriteString(compactSeedHead)
	b.WriteString("Summary of older turns:\n" + summary + "\n" + marker)
	b.WriteString("\n\nRecent turns, verbatim:\n\n" + keptText)
	b.WriteString("\n\n" + forkSeedEnd + "\n\n")
	return b.String()
}

// omissionMarker is the line that says what the summary does not carry. It is
// always present, even when the counts are zero, so a reader can tell "nothing
// omitted" from "not reported".
func omissionMarker(om Omitted) string {
	if om.ToolCalls == 0 && om.PermissionDecisions == 0 {
		return fmt.Sprintf("[Omitted from the summary: nothing but wording; the %d summarised turn(s) had no tool calls or permission decisions.]", om.Turns)
	}
	return fmt.Sprintf("[Omitted from the summary: %d tool call(s) and their results (%d failed) and %d permission decision(s) across %d turn(s). They are not described above; ask the user or re-run a tool if one matters.]", om.ToolCalls, om.ToolFailures, om.PermissionDecisions, om.Turns)
}

func renderKept(kept []CompactTurn, fieldMax int) string {
	parts := make([]string, 0, len(kept))
	for _, t := range kept {
		part := fmt.Sprintf("User: %s\nAssistant: %s", neutralise(clip(strings.TrimSpace(t.Prompt), fieldMax)), neutralise(clip(strings.TrimSpace(t.Answer), fieldMax)))
		if t.ToolCalls > 0 || t.PermissionDecisions > 0 {
			part += fmt.Sprintf("\n[this turn ran %d tool call(s) (%d failed) and %d permission decision(s); their payloads are not shown]", t.ToolCalls, t.ToolFailures, t.PermissionDecisions)
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "\n\n")
}

// OmittedJSON is the stored form of an Omitted.
func (o Omitted) JSON() string {
	b, _ := json.Marshal(o)
	return string(b)
}

// turnDigest reads runID's stored events and counts its tool calls, failed
// tool calls and permission decisions. It never loads the run into memory.
func (reg *Registry) turnDigest(runID string) (calls, failures, decisions int, err error) {
	seen := map[string]bool{}
	failed := map[string]bool{}
	err = reg.st.StreamRunEvents(runID, func(se store.RunEvent) error {
		e, derr := decodeEvent(se.EventData)
		if derr != nil {
			return nil // an undecodable row is skipped, never fatal to a compaction
		}
		switch e.Type {
		case taskrunner.EventTypeToolCall:
			id := e.ToolCallID
			if id == "" {
				id = fmt.Sprintf("seq-%d", se.Seq)
			}
			seen[id] = true
			if e.ToolStatus == taskrunner.ToolStatusFailure {
				failed[id] = true
			}
		case taskrunner.EventTypePermissionResolved:
			decisions++
		}
		return nil
	})
	return len(seen), len(failed), decisions, err
}

// chatCompactTurns lists chatID's finished user turns, oldest first, with their
// tool and permission counts. A run still running is left out. skipRunID is a
// run to leave out as well (the one about to start).
func (reg *Registry) chatCompactTurns(chatID int64, skipRunID string) ([]CompactTurn, error) {
	all, err := reg.st.ListUserRunsByChat(chatID)
	if err != nil {
		return nil, err
	}
	var turns []CompactTurn
	for _, r := range all {
		if r.ID == skipRunID || r.FinishedAt == nil {
			continue
		}
		answer, terr := reg.FinalAgentText(r.ID)
		if terr != nil {
			answer = "" // a pruned or unreadable history still counts as a turn
		}
		if strings.TrimSpace(r.Prompt) == "" && strings.TrimSpace(answer) == "" {
			continue
		}
		calls, failures, decisions, derr := reg.turnDigest(r.ID)
		if derr != nil {
			calls, failures, decisions = 0, 0, 0
		}
		turns = append(turns, CompactTurn{RunID: r.ID, Prompt: r.Prompt, Answer: answer, ToolCalls: calls, ToolFailures: failures, PermissionDecisions: decisions})
	}
	return turns, nil
}

// ErrChatBusy is returned by CompactChat while a run of the chat is running.
var ErrChatBusy = errors.New("chat has a running run")

// CompactChat builds and stores a compaction of chatID from its full stored
// history. The summariser is injected (nil = ExtractiveSummariser). actor is
// "human" or "auto". The chat's provider session handle is replaced, not its
// history.
func (reg *Registry) CompactChat(ctx context.Context, chatID int64, actor string, opt CompactOptions) (store.ChatCompaction, error) {
	if reg.chatHasRunningRun(chatID) {
		return store.ChatCompaction{}, ErrChatBusy
	}
	return reg.compactChat(ctx, chatID, actor, opt, "")
}

// compactChat is CompactChat without the busy check; skipRunID is the run about
// to start (auto compaction runs inside it), left out of the turns.
func (reg *Registry) compactChat(ctx context.Context, chatID int64, actor string, opt CompactOptions, skipRunID string) (store.ChatCompaction, error) {
	chat, err := reg.st.GetChat(chatID)
	if err != nil {
		return store.ChatCompaction{}, err
	}
	if chat.ArchivedAt != nil {
		return store.ChatCompaction{}, errors.New("chat is archived")
	}
	turns, err := reg.chatCompactTurns(chatID, skipRunID)
	if err != nil {
		return store.ChatCompaction{}, err
	}
	res, err := BuildCompaction(ctx, turns, opt)
	if err != nil {
		return store.ChatCompaction{}, err
	}
	return reg.st.CreateChatCompaction(store.ChatCompaction{
		ChatID: chatID, Actor: actor, Summary: res.Summary, Seed: res.Seed, KeptFromRunID: res.KeptFromRunID,
		TurnsSummarised: res.TurnsSummarised, TurnsKept: res.TurnsKept, SizeBytes: res.SizeBytes, TokenEstimate: res.TokenEstimate,
		OmittedJSON: res.Omitted.JSON(),
	})
}

// CompactSettings are the live chat.* config values compaction and
// cross-provider timeline switching read.
type CompactSettings struct {
	// Auto is chat.autoCompact: compact a chat past Budget before a run starts.
	// Default false.
	Auto bool
	// KeepTurns is chat.compactKeepTurns, Budget chat.compactBudget (tokens).
	KeepTurns int
	Budget    int
	// SwitchBudget is chat.switchBudget (tokens) for seeded continuation on
	// provider switch (#1295); 0 falls back to Budget (or 6000).
	SwitchBudget int
	// FallbackInPlace is chat.fallbackInPlace (#1295): switch providers in
	// place on the same chat instead of forking a sibling chat on fallback.
	FallbackInPlace bool
}

// DefaultCompactSettings are the config defaults: manual compaction only.
func DefaultCompactSettings() CompactSettings {
	return CompactSettings{Auto: false, KeepTurns: 6, Budget: 6000, SwitchBudget: 6000}
}

type compactState struct {
	mu         sync.Mutex
	set        CompactSettings
	have       bool
	summariser Summariser
}

// SetCompactSettings applies the chat.* config (startup and config.reload).
func (reg *Registry) SetCompactSettings(s CompactSettings) {
	reg.compact.mu.Lock()
	reg.compact.set, reg.compact.have = s, true
	reg.compact.mu.Unlock()
}

// SetCompactSummariser injects the Summariser compactions use (nil restores the
// extractive default). Tests inject a fake; nothing here sends to a provider.
func (reg *Registry) SetCompactSummariser(s Summariser) {
	reg.compact.mu.Lock()
	reg.compact.summariser = s
	reg.compact.mu.Unlock()
}

// CompactSettings returns the settings in force.
func (reg *Registry) CompactSettings() CompactSettings {
	reg.compact.mu.Lock()
	defer reg.compact.mu.Unlock()
	if !reg.compact.have {
		return DefaultCompactSettings()
	}
	return reg.compact.set
}

// SwitchBudgetTokens returns the active token budget for seeded continuation
// on a provider switch (#1295).
func (reg *Registry) SwitchBudgetTokens() int {
	s := reg.CompactSettings()
	if s.SwitchBudget > 0 {
		return s.SwitchBudget
	}
	if s.Budget > 0 {
		return s.Budget
	}
	return DefaultCompactSettings().SwitchBudget
}

// FallbackInPlace reports whether quota/failure fallback switches providers in
// place on the same chat instead of forking a sibling chat (#1295).
func (reg *Registry) FallbackInPlace() bool {
	return reg.CompactSettings().FallbackInPlace
}

// SetFallbackInPlace updates chat.fallbackInPlace on the live settings.
func (reg *Registry) SetFallbackInPlace(on bool) {
	reg.compact.mu.Lock()
	if !reg.compact.have {
		reg.compact.set = DefaultCompactSettings()
		reg.compact.have = true
	}
	reg.compact.set.FallbackInPlace = on
	reg.compact.mu.Unlock()
}

// CompactOptions are the options a manual compaction uses: the live settings
// and the injected summariser; keepTurns > 0 overrides the keep window.
func (reg *Registry) CompactOptions(keepTurns int) CompactOptions {
	set := reg.CompactSettings()
	if keepTurns > 0 {
		set.KeepTurns = keepTurns
	}
	reg.compact.mu.Lock()
	defer reg.compact.mu.Unlock()
	return CompactOptions{KeepTurns: set.KeepTurns, BudgetTokens: set.Budget, Summariser: reg.compact.summariser}
}

// autoCompactBeforeRun is chat.autoCompact (default off): when on, a chat whose
// turns outside any compacted view exceed the budget is compacted before r
// starts. A failure is logged and the run starts anyway; the provider's own
// context-window error stays the backstop.
func (reg *Registry) autoCompactBeforeRun(ctx context.Context, r *run) {
	set := reg.CompactSettings()
	if !set.Auto || r.chatID == 0 {
		return
	}
	chat, err := reg.st.GetChat(r.chatID)
	if err != nil || chat.AgentSession == nil {
		return // no provider session holds this chat's history: nothing to shrink
	}
	turns, err := reg.chatCompactTurns(r.chatID, r.id)
	if err != nil {
		return
	}
	if active, aerr := reg.st.ActiveChatCompaction(r.chatID); aerr == nil && active.SeedUsedAt != nil {
		// Only the turns since the compacted view count toward the window.
		var since []CompactTurn
		for _, t := range turns {
			if row, rerr := reg.st.GetRun(t.RunID); rerr == nil && row.StartedAt.After(active.CreatedAt) {
				since = append(since, t)
			}
		}
		turns = since
	}
	size := 0
	for _, t := range turns {
		size += len(t.Prompt) + len(t.Answer)
	}
	if EstimateTokens(size) <= set.Budget || len(turns) <= set.KeepTurns {
		return
	}
	if _, err := reg.compactChat(ctx, r.chatID, "auto", reg.CompactOptions(0), r.id); err != nil {
		log.Printf("runs: run %s: auto compact chat %d: %v", r.id, r.chatID, err)
	}
}
