package store

import (
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// Knowledge source kinds stored in knowledge_chunks.source (#1298).
const (
	KnowledgeSourceDoc     = "doc"
	KnowledgeSourcePlan    = "plan"
	KnowledgeSourceHandoff = "handoff"
	KnowledgeSourceMemory  = "memory"
)

// ValidKnowledgeSource reports whether s is a supported knowledge source kind.
func ValidKnowledgeSource(s string) bool {
	switch s {
	case KnowledgeSourceDoc, KnowledgeSourcePlan, KnowledgeSourceHandoff, KnowledgeSourceMemory:
		return true
	default:
		return false
	}
}

// KnowledgeChunk is one indexed slice of a workspace artifact.
type KnowledgeChunk struct {
	ID          int64
	WorkspaceID int64
	Source      string
	SourceID    string
	Path        string
	Title       string
	ChunkIndex  int
	StartLine   int
	EndLine     int
	ByteStart   int
	ByteEnd     int
	Content     string
	ContentHash string
	Embedding   []float32
	UpdatedAt   time.Time
}

// KnowledgeSearchHit pairs a matched chunk with its FTS5 BM25 rank (lower is better in SQLite).
type KnowledgeSearchHit struct {
	Chunk KnowledgeChunk
	Rank  float64
}

// KnowledgeIndexState tracks per-workspace index metadata and freshness (#1298).
type KnowledgeIndexState struct {
	WorkspaceID       int64
	LastIndexedAt     *time.Time
	LastJournalSeq    int64
	DocCount          int
	ChunkCount        int
	EmbeddingProvider string
	EmbeddingModel    string
	LastError         string
	UpdatedAt         time.Time
}

// EncodeEmbedding encodes a float32 vector as little-endian bytes for SQLite BLOB storage.
func EncodeEmbedding(vec []float32) []byte {
	if len(vec) == 0 {
		return nil
	}
	b := make([]byte, len(vec)*4)
	for i, v := range vec {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(v))
	}
	return b
}

// DecodeEmbedding decodes a little-endian float32 BLOB back into a slice.
func DecodeEmbedding(b []byte) []float32 {
	if len(b) == 0 || len(b)%4 != 0 {
		return nil
	}
	vec := make([]float32, len(b)/4)
	for i := range vec {
		vec[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return vec
}

// ReplaceWorkspaceKnowledge atomically replaces all indexed chunks and metadata
// for workspaceID (used by full rebuild).
func (s *Store) ReplaceWorkspaceKnowledge(workspaceID int64, chunks []KnowledgeChunk, state KnowledgeIndexState) error {
	now := time.Now().UTC()
	if state.UpdatedAt.IsZero() {
		state.UpdatedAt = now
	}
	if state.LastIndexedAt == nil {
		t := now
		state.LastIndexedAt = &t
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("replace workspace knowledge %d: begin: %w", workspaceID, err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM knowledge_chunks_fts WHERE workspace_id = ?`, workspaceID); err != nil {
		return fmt.Errorf("replace workspace knowledge %d: clear fts: %w", workspaceID, err)
	}
	if _, err := tx.Exec(`DELETE FROM knowledge_chunks WHERE workspace_id = ?`, workspaceID); err != nil {
		return fmt.Errorf("replace workspace knowledge %d: clear chunks: %w", workspaceID, err)
	}

	if err := insertKnowledgeChunksTx(tx, workspaceID, chunks, now); err != nil {
		return fmt.Errorf("replace workspace knowledge %d: %w", workspaceID, err)
	}

	docCount, chunkCount, err := countKnowledgeTx(tx, workspaceID)
	if err != nil {
		return fmt.Errorf("replace workspace knowledge %d: count: %w", workspaceID, err)
	}
	state.WorkspaceID = workspaceID
	state.DocCount = docCount
	state.ChunkCount = chunkCount

	if err := upsertKnowledgeStateTx(tx, state); err != nil {
		return fmt.Errorf("replace workspace knowledge %d: state: %w", workspaceID, err)
	}
	return tx.Commit()
}

// UpsertKnowledgeSource replaces the chunks for one (workspace, source, sourceID)
// record and updates the workspace's freshness counts and journal watermark.
func (s *Store) UpsertKnowledgeSource(workspaceID int64, source, sourceID string, chunks []KnowledgeChunk, journalSeq int64, embProvider, embModel string) error {
	now := time.Now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("upsert knowledge source %d/%s/%s: begin: %w", workspaceID, source, sourceID, err)
	}
	defer tx.Rollback()

	if err := deleteKnowledgeSourceTx(tx, workspaceID, source, sourceID); err != nil {
		return fmt.Errorf("upsert knowledge source %d/%s/%s: %w", workspaceID, source, sourceID, err)
	}
	if err := insertKnowledgeChunksTx(tx, workspaceID, chunks, now); err != nil {
		return fmt.Errorf("upsert knowledge source %d/%s/%s: %w", workspaceID, source, sourceID, err)
	}
	if err := refreshKnowledgeStateTx(tx, workspaceID, journalSeq, embProvider, embModel, now); err != nil {
		return fmt.Errorf("upsert knowledge source %d/%s/%s: state: %w", workspaceID, source, sourceID, err)
	}
	return tx.Commit()
}

// DeleteKnowledgeSource removes all chunks for one (workspace, source, sourceID)
// record and updates the workspace's freshness counts and journal watermark.
func (s *Store) DeleteKnowledgeSource(workspaceID int64, source, sourceID string, journalSeq int64) error {
	now := time.Now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("delete knowledge source %d/%s/%s: begin: %w", workspaceID, source, sourceID, err)
	}
	defer tx.Rollback()

	if err := deleteKnowledgeSourceTx(tx, workspaceID, source, sourceID); err != nil {
		return fmt.Errorf("delete knowledge source %d/%s/%s: %w", workspaceID, source, sourceID, err)
	}
	if err := refreshKnowledgeStateTx(tx, workspaceID, journalSeq, "", "", now); err != nil {
		return fmt.Errorf("delete knowledge source %d/%s/%s: state: %w", workspaceID, source, sourceID, err)
	}
	return tx.Commit()
}

// DeleteWorkspaceKnowledge removes all chunks and index state for workspaceID.
func (s *Store) DeleteWorkspaceKnowledge(workspaceID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("delete workspace knowledge %d: begin: %w", workspaceID, err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM knowledge_chunks_fts WHERE workspace_id = ?`, workspaceID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM knowledge_chunks WHERE workspace_id = ?`, workspaceID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM knowledge_index_state WHERE workspace_id = ?`, workspaceID); err != nil {
		return err
	}
	return tx.Commit()
}

// MarkAllKnowledgeStale resets last_journal_seq to 0 and records reason on every
// indexed workspace (used when the journal retention floor passes the consumer cursor).
func (s *Store) MarkAllKnowledgeStale(reason string) error {
	_, err := s.db.Exec(
		`UPDATE knowledge_index_state SET last_journal_seq = 0, last_error = ?, updated_at = ?`,
		reason, time.Now().UTC(),
	)
	return err
}

// MarkKnowledgeStale is MarkAllKnowledgeStale for one workspace; a workspace
// without an index is left alone.
func (s *Store) MarkKnowledgeStale(workspaceID int64, reason string) error {
	_, err := s.db.Exec(
		`UPDATE knowledge_index_state SET last_journal_seq = 0, last_error = ?, updated_at = ? WHERE workspace_id = ?`,
		reason, time.Now().UTC(), workspaceID,
	)
	return err
}

// AdvanceKnowledgeJournalSeq advances a workspace's last_journal_seq watermark
// if it already has an index state row (monotonic).
func (s *Store) AdvanceKnowledgeJournalSeq(workspaceID, seq int64) error {
	if workspaceID <= 0 || seq <= 0 {
		return nil
	}
	_, err := s.db.Exec(
		`UPDATE knowledge_index_state SET last_journal_seq = MAX(last_journal_seq, ?), updated_at = ? WHERE workspace_id = ?`,
		seq, time.Now().UTC(), workspaceID,
	)
	return err
}

// GetKnowledgeIndexState returns the stored index state for workspaceID.
func (s *Store) GetKnowledgeIndexState(workspaceID int64) (KnowledgeIndexState, bool, error) {
	var st KnowledgeIndexState
	var lastIdx sql.NullTime
	err := s.db.QueryRow(
		`SELECT workspace_id, last_indexed_at, last_journal_seq, doc_count, chunk_count,
		        embedding_provider, embedding_model, last_error, updated_at
		 FROM knowledge_index_state WHERE workspace_id = ?`, workspaceID,
	).Scan(
		&st.WorkspaceID, &lastIdx, &st.LastJournalSeq, &st.DocCount, &st.ChunkCount,
		&st.EmbeddingProvider, &st.EmbeddingModel, &st.LastError, &st.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return KnowledgeIndexState{WorkspaceID: workspaceID}, false, nil
	}
	if err != nil {
		return KnowledgeIndexState{}, false, fmt.Errorf("get knowledge index state %d: %w", workspaceID, err)
	}
	st.LastIndexedAt = nullToTimePtr(lastIdx)
	return st, true, nil
}

// SearchKnowledgeFTS runs a workspace-scoped FTS5 BM25 query over knowledge_chunks_fts.
func (s *Store) SearchKnowledgeFTS(workspaceID int64, ftsQuery string, sources []string, limit int) ([]KnowledgeSearchHit, error) {
	if strings.TrimSpace(ftsQuery) == "" || limit <= 0 {
		return nil, nil
	}
	var args []any
	q := `SELECT c.id, c.workspace_id, c.source, c.source_id, c.path, c.title,
	             c.chunk_index, c.start_line, c.end_line, c.byte_start, c.byte_end,
	             c.content, c.content_hash, c.embedding, c.updated_at,
	             bm25(knowledge_chunks_fts, 2.0, 1.5, 1.0) AS rank
	      FROM knowledge_chunks_fts
	      JOIN knowledge_chunks c ON c.id = knowledge_chunks_fts.rowid
	      WHERE knowledge_chunks_fts MATCH ?
	        AND knowledge_chunks_fts.workspace_id = ?`
	args = append(args, ftsQuery, workspaceID)

	if len(sources) > 0 {
		placeholders := make([]string, len(sources))
		for i, src := range sources {
			placeholders[i] = "?"
			args = append(args, src)
		}
		q += ` AND knowledge_chunks_fts.source IN (` + strings.Join(placeholders, ",") + `)`
	}
	q += ` ORDER BY rank ASC, c.id ASC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("search knowledge fts: %w", err)
	}
	defer rows.Close()

	var hits []KnowledgeSearchHit
	for rows.Next() {
		var h KnowledgeSearchHit
		var emb []byte
		if err := rows.Scan(
			&h.Chunk.ID, &h.Chunk.WorkspaceID, &h.Chunk.Source, &h.Chunk.SourceID,
			&h.Chunk.Path, &h.Chunk.Title, &h.Chunk.ChunkIndex,
			&h.Chunk.StartLine, &h.Chunk.EndLine, &h.Chunk.ByteStart, &h.Chunk.ByteEnd,
			&h.Chunk.Content, &h.Chunk.ContentHash, &emb, &h.Chunk.UpdatedAt, &h.Rank,
		); err != nil {
			return nil, fmt.Errorf("scan knowledge fts hit: %w", err)
		}
		h.Chunk.Embedding = DecodeEmbedding(emb)
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

// ListKnowledgeEmbeddings returns chunks in workspaceID that carry a stored embedding vector.
func (s *Store) ListKnowledgeEmbeddings(workspaceID int64, sources []string) ([]KnowledgeChunk, error) {
	var args []any
	q := `SELECT id, workspace_id, source, source_id, path, title,
	             chunk_index, start_line, end_line, byte_start, byte_end,
	             content, content_hash, embedding, updated_at
	      FROM knowledge_chunks
	      WHERE workspace_id = ? AND embedding IS NOT NULL AND length(embedding) > 0`
	args = append(args, workspaceID)
	if len(sources) > 0 {
		placeholders := make([]string, len(sources))
		for i, src := range sources {
			placeholders[i] = "?"
			args = append(args, src)
		}
		q += ` AND source IN (` + strings.Join(placeholders, ",") + `)`
	}
	q += ` ORDER BY id ASC`

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("list knowledge embeddings: %w", err)
	}
	defer rows.Close()

	var out []KnowledgeChunk
	for rows.Next() {
		var c KnowledgeChunk
		var emb []byte
		if err := rows.Scan(
			&c.ID, &c.WorkspaceID, &c.Source, &c.SourceID,
			&c.Path, &c.Title, &c.ChunkIndex,
			&c.StartLine, &c.EndLine, &c.ByteStart, &c.ByteEnd,
			&c.Content, &c.ContentHash, &emb, &c.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan knowledge embedding: %w", err)
		}
		c.Embedding = DecodeEmbedding(emb)
		if len(c.Embedding) > 0 {
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

func deleteKnowledgeSourceTx(tx *sql.Tx, workspaceID int64, source, sourceID string) error {
	if _, err := tx.Exec(
		`DELETE FROM knowledge_chunks_fts WHERE rowid IN (SELECT id FROM knowledge_chunks WHERE workspace_id = ? AND source = ? AND source_id = ?)`,
		workspaceID, source, sourceID,
	); err != nil {
		return fmt.Errorf("delete fts: %w", err)
	}
	if _, err := tx.Exec(
		`DELETE FROM knowledge_chunks WHERE workspace_id = ? AND source = ? AND source_id = ?`,
		workspaceID, source, sourceID,
	); err != nil {
		return fmt.Errorf("delete chunks: %w", err)
	}
	return nil
}

func insertKnowledgeChunksTx(tx *sql.Tx, workspaceID int64, chunks []KnowledgeChunk, now time.Time) error {
	if len(chunks) == 0 {
		return nil
	}
	chunkStmt, err := tx.Prepare(
		`INSERT INTO knowledge_chunks
		 (workspace_id, source, source_id, path, title, chunk_index, start_line, end_line, byte_start, byte_end, content, content_hash, embedding, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("prepare chunk insert: %w", err)
	}
	defer chunkStmt.Close()

	ftsStmt, err := tx.Prepare(
		`INSERT INTO knowledge_chunks_fts (rowid, title, path, content, workspace_id, source)
		 VALUES (?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return fmt.Errorf("prepare fts insert: %w", err)
	}
	defer ftsStmt.Close()

	for _, c := range chunks {
		ts := c.UpdatedAt
		if ts.IsZero() {
			ts = now
		}
		res, err := chunkStmt.Exec(
			workspaceID, c.Source, c.SourceID, c.Path, c.Title, c.ChunkIndex,
			c.StartLine, c.EndLine, c.ByteStart, c.ByteEnd, c.Content, c.ContentHash,
			EncodeEmbedding(c.Embedding), ts,
		)
		if err != nil {
			return fmt.Errorf("insert chunk %s/%s#%d: %w", c.Source, c.SourceID, c.ChunkIndex, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return fmt.Errorf("chunk insert id: %w", err)
		}
		if _, err := ftsStmt.Exec(id, c.Title, c.Path, c.Content, workspaceID, c.Source); err != nil {
			return fmt.Errorf("insert fts %d: %w", id, err)
		}
	}
	return nil
}

func countKnowledgeTx(tx *sql.Tx, workspaceID int64) (docCount, chunkCount int, err error) {
	err = tx.QueryRow(
		`SELECT COUNT(DISTINCT source || ':' || source_id), COUNT(*) FROM knowledge_chunks WHERE workspace_id = ?`,
		workspaceID,
	).Scan(&docCount, &chunkCount)
	return docCount, chunkCount, err
}

func upsertKnowledgeStateTx(tx *sql.Tx, st KnowledgeIndexState) error {
	_, err := tx.Exec(
		`INSERT INTO knowledge_index_state
		 (workspace_id, last_indexed_at, last_journal_seq, doc_count, chunk_count, embedding_provider, embedding_model, last_error, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(workspace_id) DO UPDATE SET
		   last_indexed_at = excluded.last_indexed_at,
		   last_journal_seq = excluded.last_journal_seq,
		   doc_count = excluded.doc_count,
		   chunk_count = excluded.chunk_count,
		   embedding_provider = excluded.embedding_provider,
		   embedding_model = excluded.embedding_model,
		   last_error = excluded.last_error,
		   updated_at = excluded.updated_at`,
		st.WorkspaceID, st.LastIndexedAt, st.LastJournalSeq, st.DocCount, st.ChunkCount,
		st.EmbeddingProvider, st.EmbeddingModel, st.LastError, st.UpdatedAt,
	)
	return err
}

func refreshKnowledgeStateTx(tx *sql.Tx, workspaceID, journalSeq int64, embProvider, embModel string, now time.Time) error {
	docCount, chunkCount, err := countKnowledgeTx(tx, workspaceID)
	if err != nil {
		return err
	}
	var prevSeq int64
	var prevProv, prevModel string
	err = tx.QueryRow(
		`SELECT last_journal_seq, embedding_provider, embedding_model FROM knowledge_index_state WHERE workspace_id = ?`,
		workspaceID,
	).Scan(&prevSeq, &prevProv, &prevModel)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if journalSeq < prevSeq {
		journalSeq = prevSeq
	}
	if embProvider == "" {
		embProvider = prevProv
	}
	if embModel == "" {
		embModel = prevModel
	}
	t := now
	return upsertKnowledgeStateTx(tx, KnowledgeIndexState{
		WorkspaceID:       workspaceID,
		LastIndexedAt:     &t,
		LastJournalSeq:    journalSeq,
		DocCount:          docCount,
		ChunkCount:        chunkCount,
		EmbeddingProvider: embProvider,
		EmbeddingModel:    embModel,
		LastError:         "",
		UpdatedAt:         now,
	})
}
