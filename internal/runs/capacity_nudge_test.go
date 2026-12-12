package runs

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/store"
)

type fakeCapacityForge struct {
	items  []forge.Item
	err    error
	calls  atomic.Int64
	search func(query string, limit int) (forge.SearchResult, error)
}

func (f *fakeCapacityForge) Name() string { return "fake" }
func (f *fakeCapacityForge) Search(_ context.Context, _, kind, query string, limit int) (forge.SearchResult, error) {
	f.calls.Add(1)
	if f.search != nil {
		return f.search(query, limit)
	}
	if f.err != nil {
		return forge.SearchResult{}, f.err
	}
	return forge.SearchResult{Repo: "o/r", Items: append([]forge.Item(nil), f.items...)}, nil
}
func (f *fakeCapacityForge) Get(context.Context, string, string, int, string) (*forge.Snapshot, error) {
	return nil, nil
}
func (f *fakeCapacityForge) Repo(context.Context, string) (forge.Repo, error) {
	return forge.Repo{}, nil
}
func (f *fakeCapacityForge) OpenPRs(context.Context, string) ([]forge.PR, error) { return nil, nil }
func (f *fakeCapacityForge) PRsByHead(context.Context, string, string) ([]forge.PR, error) {
	return nil, nil
}
func (f *fakeCapacityForge) PR(context.Context, string, int) (forge.PR, error) {
	return forge.PR{}, nil
}
func (f *fakeCapacityForge) PRDetails(context.Context, string, int) (forge.PRDetails, error) {
	return forge.PRDetails{}, nil
}
func (f *fakeCapacityForge) CheckLog(context.Context, string, int64, int64) (string, error) {
	return "", nil
}
func (f *fakeCapacityForge) CreatePR(context.Context, string, forge.CreatePRInput) (forge.PR, error) {
	return forge.PR{}, nil
}
func (f *fakeCapacityForge) EnqueuePR(context.Context, string, int, string) error { return nil }
func (f *fakeCapacityForge) Status(context.Context) (forge.AuthStatus, error) {
	return forge.AuthStatus{}, nil
}
func (f *fakeCapacityForge) Login(context.Context, string, string) error { return nil }
func (f *fakeCapacityForge) Logout(context.Context, string) error        { return nil }

type capacityNudgeEnv struct {
	st        *store.Store
	reg       *Registry
	ws        store.Workspace
	supProf   store.AgentProfile
	leadProf  store.AgentProfile
	supTask   store.Task
	supChat   store.Chat
	fakeForge *fakeCapacityForge
}

func int64Ptr(v int64) *int64 { return &v }

func newCapacityNudgeEnv(t *testing.T, targetLeads *int64) *capacityNudgeEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "smind.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	reg, err := New(st)
	if err != nil {
		t.Fatalf("runs.New: %v", err)
	}
	// Keep debounce > 0 so EnqueueChildEvent stays queued for inspection
	// without spawning a real provider run.
	reg.SetNotifyDebounce(time.Minute)
	t.Cleanup(reg.CloseAll)

	ws, err := st.CreateWorkspace(store.Workspace{
		Title: "repo",
		Path:  filepath.Join(dir, "repo"),
	})
	if err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	supProf, err := st.CreateAgentProfile(store.AgentProfile{
		Name:            "supervisor",
		Provider:        "glm",
		TargetLeadCount: targetLeads,
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(supervisor): %v", err)
	}
	leadProf, err := st.CreateAgentProfile(store.AgentProfile{
		Name:     "lead",
		Provider: "glm",
	})
	if err != nil {
		t.Fatalf("CreateAgentProfile(lead): %v", err)
	}

	supTask, err := st.CreateTask(store.Task{
		WorkspaceID: ws.ID,
		Title:       "Supervisor",
	})
	if err != nil {
		t.Fatalf("CreateTask(supervisor): %v", err)
	}
	supChat, err := st.CreateChat(supTask.ID, "main")
	if err != nil {
		t.Fatalf("CreateChat(supervisor): %v", err)
	}
	// Seed one finished run on the supervisor chat so liveParentChat sees a
	// runnable idle supervisor with its sticky profile.
	if _, err := st.CreateRun(store.Run{
		ID:        "sup-run-1",
		TaskID:    supTask.ID,
		ChatID:    supChat.ID,
		Provider:  "glm",
		ProfileID: supProf.ID,
		Prompt:    "start",
		Status:    string(StatusDone),
		StartedAt: time.Now().UTC().Add(-time.Hour),
	}); err != nil {
		t.Fatalf("CreateRun(supervisor): %v", err)
	}

	return &capacityNudgeEnv{
		st:        st,
		reg:       reg,
		ws:        ws,
		supProf:   supProf,
		leadProf:  leadProf,
		supTask:   supTask,
		supChat:   supChat,
		fakeForge: &fakeCapacityForge{},
	}
}

func (e *capacityNudgeEnv) addLeadChild(t *testing.T, title string) store.Task {
	t.Helper()
	child, err := e.st.CreateTask(store.Task{
		WorkspaceID:  e.ws.ID,
		Title:        title,
		ParentTaskID: &e.supTask.ID,
	})
	if err != nil {
		t.Fatalf("CreateTask(%q): %v", title, err)
	}
	ch, err := e.st.CreateChat(child.ID, "main")
	if err != nil {
		t.Fatalf("CreateChat(%q): %v", title, err)
	}
	if _, err := e.st.CreateRun(store.Run{
		ID:        "lead-run-" + title,
		TaskID:    child.ID,
		ChatID:    ch.ID,
		Provider:  "glm",
		ProfileID: e.leadProf.ID,
		Prompt:    "work",
		Status:    string(StatusDone),
		StartedAt: time.Now().UTC().Add(-10 * time.Minute),
	}); err != nil {
		t.Fatalf("CreateRun(%q): %v", title, err)
	}
	return child
}

func (e *capacityNudgeEnv) queuedChildEvents(t *testing.T) []store.ChatQueueItem {
	t.Helper()
	items, err := e.st.ListChatQueue(e.supChat.ID)
	if err != nil {
		t.Fatalf("ListChatQueue: %v", err)
	}
	var out []store.ChatQueueItem
	for _, it := range items {
		if it.Source == store.ChatQueueSourceChildEvent && it.Status == store.ChatQueueStatusQueued {
			out = append(out, it)
		}
	}
	return out
}

func (e *capacityNudgeEnv) markQueuedDelivered(t *testing.T) {
	t.Helper()
	items := e.queuedChildEvents(t)
	for _, it := range items {
		if err := e.st.MarkDelivered(it.ID, "delivered-run"); err != nil {
			t.Fatalf("MarkDelivered(%d): %v", it.ID, err)
		}
	}
}

func TestCapacityNudge_EligibleP1BeyondFirst30Ineligible_StillNudged(t *testing.T) {
	for _, crowd := range []string{"unlabelled", "blocked", "P2"} {
		t.Run(crowd, func(t *testing.T) {
			e := newCapacityNudgeEnv(t, int64Ptr(2))
			var backlog []forge.Item
			for i := 1; i <= 30; i++ {
				labels := []string{"enhancement"}
				if crowd == "blocked" {
					labels = []string{"priority: P1", "blocked"}
				} else if crowd == "P2" {
					labels = []string{"priority: P2"}
				}
				backlog = append(backlog, forge.Item{Number: i, State: "open", Labels: labels})
			}
			backlog = append(backlog, forge.Item{
				Number: 31, Title: "Eligible P1", State: "open", Labels: []string{"priority: P1"},
			})
			// Serve a search page: apply the remote query before limiting. An
			// unfiltered search returns only the first 30, hiding issue #31.
			e.fakeForge.search = func(query string, limit int) (forge.SearchResult, error) {
				if limit != 30 {
					t.Fatalf("search limit = %d, want bounded page of 30", limit)
				}
				var page []forge.Item
				for _, item := range backlog {
					if query != "" {
						if !strings.Contains(query, "is:open") || !strings.Contains(query, "is:issue") {
							t.Fatalf("missing state/kind filters: %q", query)
						}
						wantLabel := "priority: P2"
						if strings.Contains(query, `label:"P1"`) {
							wantLabel = "priority: P1"
						}
						if !strings.Contains(query, `"`+wantLabel+`"`) {
							t.Fatalf("missing priority alias: %q", query)
						}
						matches, blocked := false, false
						for _, label := range item.Labels {
							matches = matches || label == wantLabel
							blocked = blocked || label == "blocked"
						}
						if !matches || (blocked && strings.Contains(query, "-label:blocked")) {
							continue
						}
					}
					page = append(page, item)
					if len(page) == limit {
						break
					}
				}
				return forge.SearchResult{Repo: "o/r", Items: page}, nil
			}
			nudger := NewCapacityNudger(CapacityNudgerConfig{
				Registry: e.reg, Forge: func() forge.Provider { return e.fakeForge },
				Gate: func() bool { return true }, MaxCandidates: 1,
			})
			if got := nudger.Evaluate(context.Background()); got != 1 {
				t.Fatalf("Evaluate() = %d, want 1", got)
			}
			queued := e.queuedChildEvents(t)
			if len(queued) != 1 || !strings.Contains(queued[0].Prompt, "#31 [P1]") {
				t.Fatalf("expected eligible P1 #31 in nudge: %+v", queued)
			}
			if !strings.Contains(queued[0].Prompt, "free lead slots: 2") {
				t.Fatalf("expected two free slots: %s", queued[0].Prompt)
			}
			if got := nudger.Evaluate(context.Background()); got != 0 {
				t.Fatalf("cached Evaluate() = %d, want 0", got)
			}
			if calls := e.fakeForge.calls.Load(); calls != 2 {
				t.Fatalf("forge calls = %d, want two cached priority pages", calls)
			}
		})
	}
}

func TestCapacityNudge_FreeSlotsAndBacklog_NudgesOnce(t *testing.T) {
	t.Parallel()
	e := newCapacityNudgeEnv(t, int64Ptr(3))
	e.addLeadChild(t, "Lead working on #50") // 1/3 live leads -> 2 free slots

	// Also add a validator child: validators must not consume a product lead slot.
	valProf, err := e.st.CreateAgentProfile(store.AgentProfile{Name: "validator", Provider: "glm"})
	if err != nil {
		t.Fatalf("CreateAgentProfile(validator): %v", err)
	}
	valTask, err := e.st.CreateTask(store.Task{
		WorkspaceID:  e.ws.ID,
		Title:        "Validate #50",
		ParentTaskID: &e.supTask.ID,
	})
	if err != nil {
		t.Fatalf("CreateTask(validator): %v", err)
	}
	valChat, err := e.st.CreateChat(valTask.ID, "main")
	if err != nil {
		t.Fatalf("CreateChat(validator): %v", err)
	}
	if _, err := e.st.CreateRun(store.Run{
		ID: "val-run-1", TaskID: valTask.ID, ChatID: valChat.ID,
		Provider: "glm", ProfileID: valProf.ID, Prompt: "validate",
		Status: string(StatusDone), StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("CreateRun(validator): %v", err)
	}

	e.fakeForge.items = []forge.Item{
		{Number: 200, Title: "P2 task", State: "open", Labels: []string{"priority: P2"}},
		{Number: 105, Title: "Second P1", State: "open", Labels: []string{"priority: P1"}},
		{Number: 101, Title: "First P1", State: "open", Labels: []string{"priority: P1"}},
		{Number: 102, Title: "Blocked P1", State: "open", Labels: []string{"priority: P1", "blocked"}},
		{Number: 103, Title: "Closed P1", State: "closed", Labels: []string{"priority: P1"}},
		{Number: 300, Title: "No priority", State: "open", Labels: []string{"enhancement"}},
	}

	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	nudger := NewCapacityNudger(CapacityNudgerConfig{
		Registry: e.reg,
		Forge:    func() forge.Provider { return e.fakeForge },
		Gate:     func() bool { return true },
		Now:      func() time.Time { return now },
	})

	if got := nudger.Evaluate(context.Background()); got != 1 {
		t.Fatalf("Evaluate() = %d, want 1", got)
	}
	queued := e.queuedChildEvents(t)
	if len(queued) != 1 {
		t.Fatalf("queued child_event items = %d, want 1", len(queued))
	}
	msg := queued[0].Prompt
	if !strings.Contains(msg, "free lead slots: 2 (1/3 live leads") {
		t.Fatalf("nudge missing free slot count:\n%s", msg)
	}
	i101 := strings.Index(msg, "#101 [P1]")
	i105 := strings.Index(msg, "#105 [P1]")
	i200 := strings.Index(msg, "#200 [P2]")
	if i101 < 0 || i105 < 0 || i200 < 0 || !(i101 < i105 && i105 < i200) {
		t.Fatalf("nudge issues not ordered by priority (#101, #105, #200):\n%s", msg)
	}
	for _, excluded := range []string{"#102", "#103", "#300"} {
		if strings.Contains(msg, excluded) {
			t.Fatalf("nudge must not offer ineligible issue %s:\n%s", excluded, msg)
		}
	}

	// Second tick with the same state does not nudge again and does not re-query forge.
	if got := nudger.Evaluate(context.Background()); got != 0 {
		t.Fatalf("second Evaluate() = %d, want 0", got)
	}
	if calls := e.fakeForge.calls.Load(); calls != 2 {
		t.Fatalf("forge calls = %d, want 2 (bounded priority pages + cached)", calls)
	}

	// Default unset targetLeadCount disables the feature with zero forge calls.
	eOff := newCapacityNudgeEnv(t, nil)
	eOff.fakeForge.items = e.fakeForge.items
	nudgerOff := NewCapacityNudger(CapacityNudgerConfig{
		Registry: eOff.reg,
		Forge:    func() forge.Provider { return eOff.fakeForge },
		Gate:     func() bool { return true },
		Now:      func() time.Time { return now },
	})
	if got := nudgerOff.Evaluate(context.Background()); got != 0 {
		t.Fatalf("unset targetLeadCount Evaluate() = %d, want 0", got)
	}
	if calls := eOff.fakeForge.calls.Load(); calls != 0 {
		t.Fatalf("unset targetLeadCount forge calls = %d, want 0", calls)
	}

	// All slots full: no nudge and zero forge calls.
	eFull := newCapacityNudgeEnv(t, int64Ptr(1))
	eFull.addLeadChild(t, "Lead filling only slot")
	eFull.fakeForge.items = e.fakeForge.items
	nudgerFull := NewCapacityNudger(CapacityNudgerConfig{
		Registry: eFull.reg,
		Forge:    func() forge.Provider { return eFull.fakeForge },
		Gate:     func() bool { return true },
		Now:      func() time.Time { return now },
	})
	if got := nudgerFull.Evaluate(context.Background()); got != 0 {
		t.Fatalf("full slots Evaluate() = %d, want 0", got)
	}
	if calls := eFull.fakeForge.calls.Load(); calls != 0 {
		t.Fatalf("full slots forge calls = %d, want 0", calls)
	}
}

func TestCapacityNudge_GateFails_NoNudge(t *testing.T) {
	t.Parallel()
	e := newCapacityNudgeEnv(t, int64Ptr(2))
	e.fakeForge.items = []forge.Item{
		{Number: 101, Title: "Urgent P1", State: "open", Labels: []string{"priority: P1"}},
	}

	gateOK := false
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	nudger := NewCapacityNudger(CapacityNudgerConfig{
		Registry: e.reg,
		Forge:    func() forge.Provider { return e.fakeForge },
		Gate:     func() bool { return gateOK },
		Now:      func() time.Time { return now },
	})

	if got := nudger.Evaluate(context.Background()); got != 0 {
		t.Fatalf("Evaluate() with failing gate = %d, want 0", got)
	}
	if len(e.queuedChildEvents(t)) != 0 {
		t.Fatalf("expected 0 queued nudges while gate fails")
	}
	if calls := e.fakeForge.calls.Load(); calls != 0 {
		t.Fatalf("forge calls while gate fails = %d, want 0", calls)
	}

	// Once the gate passes, the idle supervisor gets nudged.
	gateOK = true
	if got := nudger.Evaluate(context.Background()); got != 1 {
		t.Fatalf("Evaluate() after gate recovers = %d, want 1", got)
	}
	if len(e.queuedChildEvents(t)) != 1 {
		t.Fatalf("expected 1 queued nudge after gate recovers")
	}
}

func TestCapacityNudge_IssueInLiveTask_NotOffered(t *testing.T) {
	t.Parallel()
	e := newCapacityNudgeEnv(t, int64Ptr(4))
	// Live tasks claiming #101 and #102.
	e.addLeadChild(t, "Fix #101 startup panic")
	e.addLeadChild(t, "Implement issue 102 cache")
	// Archived task naming #103 must NOT block #103 from being offered.
	archTask, err := e.st.CreateTask(store.Task{
		WorkspaceID: e.ws.ID,
		Title:       "Old attempt for #103",
	})
	if err != nil {
		t.Fatalf("CreateTask(archived): %v", err)
	}
	if _, err := e.st.ArchiveTask(archTask.ID); err != nil {
		t.Fatalf("ArchiveTask: %v", err)
	}

	e.fakeForge.items = []forge.Item{
		{Number: 101, Title: "Startup panic", State: "open", Labels: []string{"priority: P1"}},
		{Number: 102, Title: "Cache layer", State: "open", Labels: []string{"priority: P1"}},
		{Number: 103, Title: "Waiting work", State: "open", Labels: []string{"priority: P2"}},
	}

	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	nudger := NewCapacityNudger(CapacityNudgerConfig{
		Registry: e.reg,
		Forge:    func() forge.Provider { return e.fakeForge },
		Gate:     func() bool { return true },
		Now:      func() time.Time { return now },
	})

	if got := nudger.Evaluate(context.Background()); got != 1 {
		t.Fatalf("Evaluate() = %d, want 1", got)
	}
	queued := e.queuedChildEvents(t)
	if len(queued) != 1 {
		t.Fatalf("queued = %d, want 1", len(queued))
	}
	msg := queued[0].Prompt
	if strings.Contains(msg, "#101") || strings.Contains(msg, "#102") {
		t.Fatalf("issues in live tasks must not be offered:\n%s", msg)
	}
	if !strings.Contains(msg, "#103 [P2]") {
		t.Fatalf("expected #103 (only in archived task) to be offered:\n%s", msg)
	}

	// Claim #103 in a live task too: no eligible issues left -> no nudge.
	e.markQueuedDelivered(t)
	e.addLeadChild(t, "Take #103 waiting work")
	now = now.Add(20 * time.Minute)
	if got := nudger.Evaluate(context.Background()); got != 0 {
		t.Fatalf("Evaluate() with all issues claimed = %d, want 0", got)
	}
}

func TestCapacityNudge_RateLimited(t *testing.T) {
	t.Parallel()
	e := newCapacityNudgeEnv(t, int64Ptr(3))
	lead1 := e.addLeadChild(t, "Lead on #50")

	e.fakeForge.items = []forge.Item{
		{Number: 101, Title: "Waiting P1", State: "open", Labels: []string{"priority: P1"}},
	}

	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	nudger := NewCapacityNudger(CapacityNudgerConfig{
		Registry:      e.reg,
		Forge:         func() forge.Provider { return e.fakeForge },
		Gate:          func() bool { return true },
		Now:           func() time.Time { return now },
		NudgeWindow:   15 * time.Minute,
		IssueCacheTTL: 5 * time.Minute,
	})

	// First tick nudges.
	if got := nudger.Evaluate(context.Background()); got != 1 {
		t.Fatalf("tick 1 Evaluate() = %d, want 1", got)
	}
	e.markQueuedDelivered(t)

	// Repeated idle ticks inside the window with unchanged state do not spam.
	now = now.Add(5 * time.Minute)
	if got := nudger.Evaluate(context.Background()); got != 0 {
		t.Fatalf("tick 2 (within window) Evaluate() = %d, want 0", got)
	}
	now = now.Add(9*time.Minute + 59*time.Second)
	if got := nudger.Evaluate(context.Background()); got != 0 {
		t.Fatalf("tick 3 (still within window) Evaluate() = %d, want 0", got)
	}
	if len(e.queuedChildEvents(t)) != 0 {
		t.Fatalf("expected 0 nudges during rate-limit window")
	}

	// Once the window elapses, a new nudge is allowed.
	now = now.Add(1 * time.Second)
	if got := nudger.Evaluate(context.Background()); got != 1 {
		t.Fatalf("tick 4 (after window) Evaluate() = %d, want 1", got)
	}
	e.markQueuedDelivered(t)

	// Inside the new window, a state change (free slots change when lead1 is
	// archived) bypasses the identical-state dedupe and nudges immediately.
	if _, err := e.st.ArchiveTask(lead1.ID); err != nil {
		t.Fatalf("ArchiveTask(lead1): %v", err)
	}
	now = now.Add(1 * time.Minute)
	if got := nudger.Evaluate(context.Background()); got != 1 {
		t.Fatalf("tick 5 (slot count changed) Evaluate() = %d, want 1", got)
	}
	queued := e.queuedChildEvents(t)
	if len(queued) != 1 || !strings.Contains(queued[0].Prompt, "free lead slots: 3 (0/3 live leads") {
		t.Fatalf("expected updated slot count 3 in nudge, got %+v", queued)
	}
}
