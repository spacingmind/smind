package knowledge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
)

func openTestStore(t *testing.T) (*store.Store, store.Workspace, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "smind.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	wsDir := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatalf("mkdir workspace: %v", err)
	}
	ws, err := st.CreateWorkspace(store.Workspace{Path: wsDir, Title: "Test Workspace"})
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	return st, ws, wsDir
}

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

// TestKnowledge_KeywordSearch_CitedResults verifies per-workspace SQLite FTS5
// keyword search over docs, plans, handoffs, and active memory entries with
// verifiable citations, untrusted fencing, secret redaction, and boundary safety.
func TestKnowledge_KeywordSearch_CitedResults(t *testing.T) {
	ctx := context.Background()
	st, ws, wsDir := openTestStore(t)

	// Docs and plans inside workspace.
	writeTestFile(t, wsDir, "docs/architecture.md", "# Architecture\n\nThe daemon exposes a WebSocket RPC API and SQLite WAL store.\n")
	writeTestFile(t, wsDir, "docs/plans/rollout.md", "# Rollout Plan\n\nPhase one deploys the canary indexer with keyword fallback.\n")

	// Secret file and symlink outside workspace must NEVER be indexed.
	writeTestFile(t, wsDir, ".env", "SUPER_SECRET_CANARY_TOKEN=ghp_1234567890abcdefghijklmnopqrstuvwxyz\n")
	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("# Outside\nOUTSIDE_ESCAPE_MARKER\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(outside, filepath.Join(wsDir, "docs", "escape.md"))

	// Doc containing an inline secret: must be redacted before indexing.
	writeTestFile(t, wsDir, "docs/notes.md", "# Notes\n\nUse token ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ1234567890 for staging deployment.\n")

	// Trusted task + handoff.
	task, err := st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Feature task"})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if _, err := st.CreateRun(store.Run{ID: "run-handoff-1", TaskID: task.ID, Status: string(runs.StatusDone)}); err != nil {
		t.Fatalf("create run: %v", err)
	}
	if err := st.UpsertRunHandoff(store.RunHandoff{
		RunID:        "run-handoff-1",
		TaskID:       task.ID,
		Outcome:      store.HandoffDelivered,
		Summary:      "Implemented deterministic chunking for workspace retrieval.",
		ResidualRisk: "none",
		Ownership:    "internal/knowledge",
		SubmittedAt:  time.Now().UTC(),
	}); err != nil {
		t.Fatalf("upsert handoff: %v", err)
	}

	// Untrusted task handoff must NOT be indexed.
	untrustedTask, err := st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Fork PR task", UntrustedSource: true})
	if err != nil {
		t.Fatalf("create untrusted task: %v", err)
	}
	if _, err := st.CreateRun(store.Run{ID: "run-untrusted-1", TaskID: untrustedTask.ID, Status: string(runs.StatusDone)}); err != nil {
		t.Fatalf("create untrusted run: %v", err)
	}
	if err := st.UpsertRunHandoff(store.RunHandoff{
		RunID:        "run-untrusted-1",
		TaskID:       untrustedTask.ID,
		Outcome:      store.HandoffDelivered,
		Summary:      "UNTRUSTED_FORK_MARKER should never appear in knowledge index.",
		ResidualRisk: "none",
		Ownership:    "fork",
		SubmittedAt:  time.Now().UTC(),
	}); err != nil {
		t.Fatalf("upsert untrusted handoff: %v", err)
	}

	// Active memory entry (indexed) and pending memory entry (excluded).
	activeMem, err := st.CreateMemory(ws.ID, 0, store.MemoryWrite{
		Kind:   store.MemoryKindFact,
		Body:   "Always run task lint before merging knowledge index PRs.",
		Author: store.MemoryAuthorHuman,
	})
	if err != nil {
		t.Fatalf("create active memory: %v", err)
	}
	if _, err := st.CreateMemory(ws.ID, 0, store.MemoryWrite{
		Kind:    store.MemoryKindDecision,
		Body:    "PENDING_DECISION_MARKER must not leak before approval.",
		Author:  store.MemoryAgentAuthor(task.ID),
		Pending: true,
	}); err != nil {
		t.Fatalf("create pending memory: %v", err)
	}

	svc := NewService(st, Options{})

	// Before rebuild, freshness is empty.
	before, err := svc.Status(ws.ID)
	if err != nil {
		t.Fatalf("status before rebuild: %v", err)
	}
	if before.Status != FreshnessEmpty {
		t.Fatalf("status before rebuild = %q, want %q", before.Status, FreshnessEmpty)
	}

	rebuilt, err := svc.RebuildWorkspace(ctx, ws.ID)
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if rebuilt.Freshness.Status != FreshnessFresh {
		t.Fatalf("freshness after rebuild = %q, want %q", rebuilt.Freshness.Status, FreshnessFresh)
	}
	if rebuilt.Freshness.DocCount != 5 {
		t.Fatalf("docCount = %d, want 5 (3 docs/plans + 1 handoff + 1 active memory)", rebuilt.Freshness.DocCount)
	}

	// Search doc: must have file citation (path + startLine/endLine + byte offsets) and untrusted fence.
	res, err := svc.Search(ctx, SearchRequest{WorkspaceID: ws.ID, Query: "WebSocket WAL store"})
	if err != nil {
		t.Fatalf("search doc: %v", err)
	}
	if res.Mode != ModeKeyword {
		t.Fatalf("mode = %q, want %q", res.Mode, ModeKeyword)
	}
	if res.UntrustedNotice != UntrustedNotice {
		t.Fatalf("missing untrustedNotice: %q", res.UntrustedNotice)
	}
	if len(res.Untrusted.Results) == 0 {
		t.Fatalf("expected doc hit, got 0")
	}
	hit := res.Untrusted.Results[0]
	if hit.Source != store.KnowledgeSourceDoc || hit.Path != "docs/architecture.md" {
		t.Fatalf("unexpected hit: %+v", hit)
	}
	if hit.StartLine <= 0 || hit.EndLine < hit.StartLine || hit.ByteEnd <= hit.ByteStart {
		t.Fatalf("missing line/byte offsets in citation: %+v", hit)
	}
	if !strings.HasPrefix(hit.Citation, "docs/architecture.md:") {
		t.Fatalf("citation = %q, want docs/architecture.md:<lines>", hit.Citation)
	}

	// Search plan source filter.
	planRes, err := svc.Search(ctx, SearchRequest{WorkspaceID: ws.ID, Query: "canary indexer", Sources: []string{store.KnowledgeSourcePlan}})
	if err != nil {
		t.Fatalf("search plan: %v", err)
	}
	if len(planRes.Untrusted.Results) != 1 || planRes.Untrusted.Results[0].Source != store.KnowledgeSourcePlan {
		t.Fatalf("plan hits = %+v, want 1 plan hit", planRes.Untrusted.Results)
	}

	// Search handoff: recordId + byte offset citation.
	hRes, err := svc.Search(ctx, SearchRequest{WorkspaceID: ws.ID, Query: "deterministic chunking", Sources: []string{store.KnowledgeSourceHandoff}})
	if err != nil {
		t.Fatalf("search handoff: %v", err)
	}
	if len(hRes.Untrusted.Results) != 1 || hRes.Untrusted.Results[0].RecordID != "handoff:run-handoff-1" {
		t.Fatalf("handoff hits = %+v, want handoff:run-handoff-1", hRes.Untrusted.Results)
	}
	if !strings.HasPrefix(hRes.Untrusted.Results[0].Citation, "handoff:run-handoff-1@") {
		t.Fatalf("handoff citation = %q", hRes.Untrusted.Results[0].Citation)
	}

	// Search active memory: recordId + byte offset citation.
	mRes, err := svc.Search(ctx, SearchRequest{WorkspaceID: ws.ID, Query: "task lint", Sources: []string{store.KnowledgeSourceMemory}})
	if err != nil {
		t.Fatalf("search memory: %v", err)
	}
	wantMemID := "memory:" + itoa64(activeMem.ID)
	if len(mRes.Untrusted.Results) != 1 || mRes.Untrusted.Results[0].RecordID != wantMemID {
		t.Fatalf("memory hits = %+v, want %s", mRes.Untrusted.Results, wantMemID)
	}

	// Verify secrets, symlinks outside workspace, untrusted handoffs, and pending memory are NOT indexed.
	for _, forbidden := range []string{
		"SUPER_SECRET_CANARY_TOKEN",
		"ghp_ABCDEFGHIJKLMNOPQRSTUVWXYZ1234567890",
		"OUTSIDE_ESCAPE_MARKER",
		"UNTRUSTED_FORK_MARKER",
		"PENDING_DECISION_MARKER",
	} {
		chk, err := svc.Search(ctx, SearchRequest{WorkspaceID: ws.ID, Query: forbidden})
		if err != nil {
			t.Fatalf("search %q: %v", forbidden, err)
		}
		if len(chk.Untrusted.Results) != 0 {
			t.Fatalf("forbidden content %q was indexed: %+v", forbidden, chk.Untrusted.Results)
		}
	}

	// Inline secret in docs/notes.md was redacted while keeping non-secret text searchable.
	notesRes, err := svc.Search(ctx, SearchRequest{WorkspaceID: ws.ID, Query: "staging deployment"})
	if err != nil {
		t.Fatalf("search notes: %v", err)
	}
	if len(notesRes.Untrusted.Results) != 1 || !strings.Contains(notesRes.Untrusted.Results[0].Snippet, "[REDACTED]") {
		t.Fatalf("expected redacted snippet in docs/notes.md, got %+v", notesRes.Untrusted.Results)
	}
}

// TestKnowledge_IncrementalUpdate_FromJournal verifies that the journal
// consumer incrementally updates the per-workspace index on memory.changed and
// run.settled events, and updates the visible freshness marker.
func TestKnowledge_IncrementalUpdate_FromJournal(t *testing.T) {
	ctx := context.Background()
	st, ws, _ := openTestStore(t)
	svc := NewService(st, Options{})

	// Initial empty rebuild so workspace has a baseline index state.
	if _, err := svc.RebuildWorkspace(ctx, ws.ID); err != nil {
		t.Fatalf("initial rebuild: %v", err)
	}

	disp := events.NewDispatcher(st.DB(), events.Retention{})
	if err := disp.Register(ctx, svc.Consumer(), events.FromLatest); err != nil {
		t.Fatalf("register consumer: %v", err)
	}

	// 1. Write a new active memory entry (journals memory.changed).
	mem, err := st.CreateMemory(ws.ID, 0, store.MemoryWrite{
		Kind:   store.MemoryKindFact,
		Body:   "Incremental journal indexing uses SQLite FTS5 triggers-free updates.",
		Author: store.MemoryAuthorHuman,
	})
	if err != nil {
		t.Fatalf("create memory: %v", err)
	}

	// Before dispatcher runs, freshness must show stale (head > lastJournalSeq).
	stale, err := svc.Status(ws.ID)
	if err != nil {
		t.Fatalf("status before dispatch: %v", err)
	}
	if stale.Status != FreshnessStale {
		t.Fatalf("status before dispatch = %q, want %q", stale.Status, FreshnessStale)
	}

	// Dispatch journal batch -> consumer incrementally indexes the new memory entry.
	if _, err := disp.DispatchOnce(ctx); err != nil {
		t.Fatalf("dispatch once: %v", err)
	}

	res, err := svc.Search(ctx, SearchRequest{WorkspaceID: ws.ID, Query: "SQLite FTS5"})
	if err != nil {
		t.Fatalf("search after incremental memory create: %v", err)
	}
	if res.Freshness.Status != FreshnessFresh {
		t.Fatalf("freshness after dispatch = %q, want %q", res.Freshness.Status, FreshnessFresh)
	}
	if len(res.Untrusted.Results) != 1 || res.Untrusted.Results[0].RecordID != "memory:"+itoa64(mem.ID) {
		t.Fatalf("expected incrementally indexed memory hit, got %+v", res.Untrusted.Results)
	}

	// 2. Submit a handoff and journal run.settled -> consumer indexes handoff incrementally.
	task, err := st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "Journal handoff task"})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if _, err := st.CreateRun(store.Run{ID: "run-inc-99", TaskID: task.ID, Status: string(runs.StatusDone)}); err != nil {
		t.Fatalf("create run: %v", err)
	}
	if err := st.UpsertRunHandoff(store.RunHandoff{
		RunID:        "run-inc-99",
		TaskID:       task.ID,
		Outcome:      store.HandoffDelivered,
		Summary:      "Completed incremental handoff indexing verification.",
		ResidualRisk: "none",
		Ownership:    "internal/knowledge",
		SubmittedAt:  time.Now().UTC(),
	}); err != nil {
		t.Fatalf("upsert handoff: %v", err)
	}
	if err := st.JournalRunSettled(task.ID, "run-inc-99", 0); err != nil {
		t.Fatalf("journal run.settled: %v", err)
	}
	if _, err := disp.DispatchOnce(ctx); err != nil {
		t.Fatalf("dispatch handoff: %v", err)
	}
	hRes, err := svc.Search(ctx, SearchRequest{WorkspaceID: ws.ID, Query: "incremental handoff indexing"})
	if err != nil {
		t.Fatalf("search handoff: %v", err)
	}
	if len(hRes.Untrusted.Results) != 1 || hRes.Untrusted.Results[0].RecordID != "handoff:run-inc-99" {
		t.Fatalf("expected handoff:run-inc-99 hit, got %+v", hRes.Untrusted.Results)
	}

	// 3. Delete the memory entry -> consumer removes it from the index.
	if _, err := st.DeleteMemory(mem.ID); err != nil {
		t.Fatalf("delete memory: %v", err)
	}
	if _, err := disp.DispatchOnce(ctx); err != nil {
		t.Fatalf("dispatch delete: %v", err)
	}
	afterDel, err := svc.Search(ctx, SearchRequest{WorkspaceID: ws.ID, Query: "SQLite FTS5"})
	if err != nil {
		t.Fatalf("search after delete: %v", err)
	}
	if len(afterDel.Untrusted.Results) != 0 {
		t.Fatalf("expected deleted memory to be removed from index, got %+v", afterDel.Untrusted.Results)
	}
}

type stubEmbedder struct {
	name  string
	model string
	fn    func(ctx context.Context, texts []string) ([][]float32, error)
}

func (s *stubEmbedder) Name() string  { return s.name }
func (s *stubEmbedder) Model() string { return s.model }
func (s *stubEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	return s.fn(ctx, texts)
}

// TestKnowledge_EmbeddingOff_FallsBackToKeyword verifies that embeddings are
// off by default (keyword-only mode), that an optional embedding provider
// enables hybrid retrieval when healthy, and that embedding errors fall back
// cleanly to keyword search.
func TestKnowledge_EmbeddingOff_FallsBackToKeyword(t *testing.T) {
	ctx := context.Background()
	st, ws, wsDir := openTestStore(t)

	writeTestFile(t, wsDir, "docs/retrieval.md", "# Retrieval\n\nHybrid retrieval combines BM25 keyword search with dense vector similarity.\n")

	// Default config ("off") returns nil embedder.
	emb, err := NewEmbedder(EmbeddingConfig{Provider: "off"})
	if err != nil {
		t.Fatalf("NewEmbedder(off): %v", err)
	}
	if emb != nil {
		t.Fatalf("NewEmbedder(off) = %v, want nil", emb)
	}

	// 1. Embeddings off: keyword search works without any embedder.
	svc := NewService(st, Options{Embedder: emb})
	if _, err := svc.RebuildWorkspace(ctx, ws.ID); err != nil {
		t.Fatalf("rebuild (off): %v", err)
	}
	offRes, err := svc.Search(ctx, SearchRequest{WorkspaceID: ws.ID, Query: "BM25 keyword"})
	if err != nil {
		t.Fatalf("search (off): %v", err)
	}
	if offRes.Mode != ModeKeyword || offRes.FallbackReason != "" {
		t.Fatalf("off mode=%q fallback=%q, want keyword with empty fallback", offRes.Mode, offRes.FallbackReason)
	}
	if len(offRes.Untrusted.Results) != 1 {
		t.Fatalf("off hits = %d, want 1", len(offRes.Untrusted.Results))
	}

	// 2. Embeddings enabled with healthy mock embedder: hybrid mode.
	goodEmb := &stubEmbedder{
		name:  "mock",
		model: "mock-v1",
		fn: func(_ context.Context, texts []string) ([][]float32, error) {
			out := make([][]float32, len(texts))
			for i := range texts {
				out[i] = []float32{0.8, 0.6}
			}
			return out, nil
		},
	}
	svc.SetEmbedder(goodEmb)
	if _, err := svc.RebuildWorkspace(ctx, ws.ID); err != nil {
		t.Fatalf("rebuild (hybrid): %v", err)
	}
	hybRes, err := svc.Search(ctx, SearchRequest{WorkspaceID: ws.ID, Query: "semantic concept"})
	if err != nil {
		t.Fatalf("search (hybrid): %v", err)
	}
	if hybRes.Mode != ModeHybrid {
		t.Fatalf("hybrid mode = %q, want %q", hybRes.Mode, ModeHybrid)
	}
	if len(hybRes.Untrusted.Results) != 1 {
		t.Fatalf("hybrid hits = %d, want 1", len(hybRes.Untrusted.Results))
	}

	// 3. Embedding provider fails at query time: falls back to keyword search cleanly.
	svc.SetEmbedder(&stubEmbedder{
		name:  "mock",
		model: "mock-v1",
		fn: func(_ context.Context, _ []string) ([][]float32, error) {
			return nil, errors.New("provider unreachable")
		},
	})
	fbRes, err := svc.Search(ctx, SearchRequest{WorkspaceID: ws.ID, Query: "BM25 keyword"})
	if err != nil {
		t.Fatalf("search (fallback): %v", err)
	}
	if fbRes.Mode != ModeKeyword {
		t.Fatalf("fallback mode = %q, want %q", fbRes.Mode, ModeKeyword)
	}
	if !strings.Contains(fbRes.FallbackReason, "provider unreachable") {
		t.Fatalf("fallbackReason = %q, want provider unreachable", fbRes.FallbackReason)
	}
	if len(fbRes.Untrusted.Results) != 1 {
		t.Fatalf("fallback hits = %d, want 1", len(fbRes.Untrusted.Results))
	}
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// While the knowledge set is off the consumer indexes and embeds nothing, and
// the index asks for a rebuild.
func TestKnowledge_OffIndexesNothing(t *testing.T) {
	ctx := context.Background()
	st, ws, _ := openTestStore(t)
	svc := NewService(st, Options{})
	if _, err := svc.RebuildWorkspace(ctx, ws.ID); err != nil {
		t.Fatal(err)
	}
	svc.SetSwitch(func() bool { return false })
	disp := events.NewDispatcher(st.DB(), events.Retention{})
	if err := disp.Register(ctx, svc.Consumer(), events.FromLatest); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMemory(ws.ID, 0, store.MemoryWrite{Kind: store.MemoryKindFact, Body: "Kept out of the index.", Author: store.MemoryAuthorHuman}); err != nil {
		t.Fatal(err)
	}
	if _, err := disp.DispatchOnce(ctx); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Search(ctx, SearchRequest{WorkspaceID: ws.ID, Query: "Kept out"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Untrusted.Results) != 0 || res.Freshness.Status != FreshnessStale {
		t.Fatalf("results = %+v, freshness = %q; want none and stale", res.Untrusted.Results, res.Freshness.Status)
	}
}
