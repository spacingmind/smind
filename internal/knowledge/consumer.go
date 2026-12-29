package knowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/store"
)

// Consumer incrementally updates the per-workspace knowledge index from the
// event journal (#1298). It implements events.Processor and events.Resyncer.
type Consumer struct {
	svc *Service
}

// NewConsumer returns the journal consumer for svc.
func (s *Service) Consumer() *Consumer {
	return &Consumer{svc: s}
}

func (c *Consumer) Name() string { return "knowledge" }

// Process applies a batch of journal events incrementally.
//   - memory.changed: re-indexes active memory entries, removes deleted/pending ones.
//   - run.settled: indexes any submitted run_handoffs row for that run.
//   - workspace.deleted: removes the workspace's index chunks and state.
//   - other workspace-scoped events: advances the workspace's journal watermark.
func (c *Consumer) Process(ctx context.Context, batch []events.Event) error {
	for _, ev := range batch {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch ev.Kind {
		case events.KindMemoryChanged:
			if err := c.handleMemoryChanged(ctx, ev); err != nil {
				return err
			}
		case events.KindRunSettled:
			if err := c.handleRunSettled(ctx, ev); err != nil {
				return err
			}
		case events.KindWorkspaceDeleted:
			if ev.WorkspaceID > 0 {
				if err := c.svc.st.DeleteWorkspaceKnowledge(ev.WorkspaceID); err != nil {
					return err
				}
			}
		default:
			if ev.WorkspaceID > 0 {
				if err := c.svc.st.AdvanceKnowledgeJournalSeq(ev.WorkspaceID, ev.Seq); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// ResyncRequired is called by the event dispatcher when journal retention
// pruned past this consumer's cursor. It marks indexed workspaces stale so the
// visible freshness marker reflects that a rebuild is needed.
func (c *Consumer) ResyncRequired(_ context.Context, cursor, floor int64) error {
	reason := fmt.Sprintf("journal pruned past cursor (%d < %d); rebuild recommended", cursor, floor)
	return c.svc.st.MarkAllKnowledgeStale(reason)
}

// skip leaves a source out of the index while the knowledge set is off, and
// marks an existing index so a rebuild is asked for.
func (c *Consumer) skip(workspaceID int64) error {
	return c.svc.st.MarkKnowledgeStale(workspaceID, "sources changed while knowledge search was off; rebuild recommended")
}

func (c *Consumer) handleMemoryChanged(ctx context.Context, ev events.Event) error {
	var p struct {
		ID          int64  `json:"id"`
		WorkspaceID int64  `json:"workspaceId"`
		Op          string `json:"op"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return nil // malformed payload: skip rather than poison the consumer
	}
	wsID := p.WorkspaceID
	if wsID <= 0 {
		wsID = ev.WorkspaceID
	}
	if wsID <= 0 || p.ID <= 0 {
		return nil
	}
	recID := fmt.Sprintf("memory:%d", p.ID)

	if p.Op == "deleted" {
		return c.svc.st.DeleteKnowledgeSource(wsID, store.KnowledgeSourceMemory, recID, ev.Seq)
	}
	entry, err := c.svc.st.GetMemory(p.ID)
	if errors.Is(err, store.ErrMemoryNotFound) {
		return c.svc.st.DeleteKnowledgeSource(wsID, store.KnowledgeSourceMemory, recID, ev.Seq)
	}
	if err != nil {
		return err
	}
	if entry.Status != store.MemoryStatusActive {
		return c.svc.st.DeleteKnowledgeSource(wsID, store.KnowledgeSourceMemory, recID, ev.Seq)
	}
	if entry.TaskID != nil {
		if t, err := c.svc.st.GetTask(*entry.TaskID); err == nil && t.UntrustedSource {
			return c.svc.st.DeleteKnowledgeSource(wsID, store.KnowledgeSourceMemory, recID, ev.Seq)
		}
	}

	if !c.svc.indexing() {
		return c.skip(wsID)
	}
	c.svc.mu.RLock()
	opts := c.svc.opts
	emb := c.svc.embedder
	c.svc.mu.RUnlock()

	title := fmt.Sprintf("Memory #%d (%s/%s)", entry.ID, entry.Scope, entry.Kind)
	chunks := c.svc.chunkArtifact(wsID, store.KnowledgeSourceMemory, recID, "", title, entry.Body, opts)
	var embProv, embModel string
	if emb != nil && len(chunks) > 0 {
		if err := attachEmbeddings(ctx, emb, chunks); err != nil {
			log.Printf("knowledge: incremental memory %d embed failed, keeping keyword: %v", entry.ID, err)
		} else {
			embProv, embModel = emb.Name(), emb.Model()
		}
	}
	return c.svc.st.UpsertKnowledgeSource(wsID, store.KnowledgeSourceMemory, recID, chunks, ev.Seq, embProv, embModel)
}

func (c *Consumer) handleRunSettled(ctx context.Context, ev events.Event) error {
	if ev.WorkspaceID <= 0 {
		return nil
	}
	if ev.RunID == "" {
		return c.svc.st.AdvanceKnowledgeJournalSeq(ev.WorkspaceID, ev.Seq)
	}
	h, err := c.svc.st.GetRunHandoff(ev.RunID)
	if errors.Is(err, sql.ErrNoRows) {
		return c.svc.st.AdvanceKnowledgeJournalSeq(ev.WorkspaceID, ev.Seq)
	}
	if err != nil {
		return err
	}
	if t, err := c.svc.st.GetTask(h.TaskID); err == nil && t.UntrustedSource {
		return c.svc.st.AdvanceKnowledgeJournalSeq(ev.WorkspaceID, ev.Seq)
	}

	body := formatHandoffText(h)
	if body == "" {
		return c.svc.st.AdvanceKnowledgeJournalSeq(ev.WorkspaceID, ev.Seq)
	}

	if !c.svc.indexing() {
		return c.skip(ev.WorkspaceID)
	}
	c.svc.mu.RLock()
	opts := c.svc.opts
	emb := c.svc.embedder
	c.svc.mu.RUnlock()

	recID := "handoff:" + h.RunID
	title := fmt.Sprintf("Handoff %s (%s)", h.RunID, h.Outcome)
	chunks := c.svc.chunkArtifact(ev.WorkspaceID, store.KnowledgeSourceHandoff, recID, "", title, body, opts)
	var embProv, embModel string
	if emb != nil && len(chunks) > 0 {
		if err := attachEmbeddings(ctx, emb, chunks); err != nil {
			log.Printf("knowledge: incremental handoff %s embed failed, keeping keyword: %v", h.RunID, err)
		} else {
			embProv, embModel = emb.Name(), emb.Model()
		}
	}
	return c.svc.st.UpsertKnowledgeSource(ev.WorkspaceID, store.KnowledgeSourceHandoff, recID, chunks, ev.Seq, embProv, embModel)
}
