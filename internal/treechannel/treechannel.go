package treechannel

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/store"
)

const (
	// ReadPageBytes is the maximum serialized payload size of one tree_read page.
	ReadPageBytes = 10 * 1024
	// RateLimitPerMinute caps posts per root tree per minute.
	RateLimitPerMinute = 30
	// MaxBodyBytes caps a post body (must fit in the journal payload with metadata).
	MaxBodyBytes = 1400
)

var (
	ErrNotInTree   = errors.New("tree channel: task is not in the tree")
	ErrDeadMention = errors.New("tree channel: mention target is outside the tree")
	ErrRateLimited = errors.New("tree channel: rate limit exceeded")
	ErrEmptyBody   = errors.New("tree channel: body is empty")
	ErrBodyTooLong = errors.New("tree channel: body too long")
)

// Post is the stored shape of a tree channel post.
type Post struct {
	Seq        int64     `json:"seq"`
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	RootTaskID int64     `json:"rootTaskId"`
	AuthorTask int64     `json:"authorTaskId"`
	Body       string    `json:"body,omitempty"`
	Mention    int64     `json:"mentionTaskId,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

// ReadResult is the page returned by Read.
type ReadResult struct {
	Posts      []Post `json:"posts"`
	NextCursor int64  `json:"nextCursor"`
	// Resync is true when the requested cursor fell below the retention floor;
	// the caller must restart from NextCursor (the floor). No posts are skipped.
	Resync bool `json:"resync,omitempty"`
}

// Limiter enforces the per-root rate cap.
type Limiter struct {
	mu   sync.Mutex
	hits map[int64][]time.Time
}

func NewLimiter() *Limiter { return &Limiter{hits: map[int64][]time.Time{}} }

func (l *Limiter) Allow(rootTaskID int64, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-time.Minute)
	keep := l.hits[rootTaskID][:0]
	for _, t := range l.hits[rootTaskID] {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= RateLimitPerMinute {
		l.hits[rootTaskID] = keep
		return false
	}
	l.hits[rootTaskID] = append(keep, now)
	return true
}

// RootOf returns the root task id of the tree containing taskID.
func RootOf(st *store.Store, taskID int64) (int64, error) {
	cur := taskID
	for hops := 0; cur != 0 && hops < 256; hops++ {
		t, err := st.GetTask(cur)
		if err != nil {
			return 0, fmt.Errorf("tree channel: resolve root: %w", err)
		}
		if t.ParentTaskID == nil || *t.ParentTaskID == 0 {
			return t.ID, nil
		}
		cur = *t.ParentTaskID
	}
	return 0, fmt.Errorf("tree channel: resolve root: cycle or depth exceeded")
}

// InTree reports whether taskID is rootID or a descendant of it.
func InTree(st *store.Store, rootID, taskID int64) (bool, error) {
	if rootID == 0 || taskID == 0 {
		return false, nil
	}
	cur := taskID
	for hops := 0; cur != 0 && hops < 256; hops++ {
		if cur == rootID {
			return true, nil
		}
		t, err := st.GetTask(cur)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return false, nil
			}
			return false, err
		}
		if t.ParentTaskID == nil || *t.ParentTaskID == 0 {
			return false, nil
		}
		cur = *t.ParentTaskID
	}
	return false, nil
}

// PostInput is the input to PostMessage.
type PostInput struct {
	RootTaskID   int64
	AuthorTaskID int64
	Body         string
	MentionTask  int64 // 0 means no mention
}

// PostResult describes what was appended.
type PostResult struct {
	PostSeq    int64  `json:"postSeq"`
	MentionSeq int64  `json:"mentionSeq,omitempty"`
	RootTaskID int64  `json:"rootTaskId"`
	PostID     string `json:"postId"`
}

// PostMessage appends a tree.post (and a tree.mention when MentionTask is set).
// It validates membership, mention target, body, and rate limit.
func PostMessage(ctx context.Context, st *store.Store, lim *Limiter, in PostInput, now time.Time) (PostResult, error) {
	_ = ctx
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return PostResult{}, ErrEmptyBody
	}
	if len(body) > MaxBodyBytes {
		return PostResult{}, ErrBodyTooLong
	}
	if in.RootTaskID == 0 {
		return PostResult{}, fmt.Errorf("tree channel: rootTaskId is required")
	}
	if in.AuthorTaskID == 0 {
		return PostResult{}, fmt.Errorf("tree channel: authorTaskId is required")
	}
	ok, err := InTree(st, in.RootTaskID, in.AuthorTaskID)
	if err != nil {
		return PostResult{}, err
	}
	if !ok {
		return PostResult{}, ErrNotInTree
	}
	if in.MentionTask != 0 {
		mok, err := InTree(st, in.RootTaskID, in.MentionTask)
		if err != nil {
			return PostResult{}, err
		}
		if !mok {
			return PostResult{}, fmt.Errorf("%w: task %d", ErrDeadMention, in.MentionTask)
		}
	}
	if lim != nil && !lim.Allow(in.RootTaskID, now) {
		return PostResult{}, ErrRateLimited
	}

	payload := map[string]any{"root": in.RootTaskID, "author": in.AuthorTaskID, "body": body}
	if in.MentionTask != 0 {
		payload["mention"] = in.MentionTask
	}
	ws := st.WorkspaceOfTask(in.RootTaskID)
	post := withIDs(mustEvent(events.KindTreePost, payload), ws, in.RootTaskID, "", 0)
	evs := []events.Event{post}
	if in.MentionTask != 0 {
		m := withIDs(mustEvent(events.KindTreeMention, payload), ws, in.RootTaskID, "", 0)
		evs = append(evs, m)
	}
	stored, err := st.AppendEventsReturning(evs)
	if err != nil {
		return PostResult{}, err
	}
	res := PostResult{RootTaskID: in.RootTaskID}
	for _, e := range stored {
		switch e.Kind {
		case events.KindTreePost:
			res.PostSeq = e.Seq
			res.PostID = e.ID
		case events.KindTreeMention:
			res.MentionSeq = e.Seq
		}
	}
	return res, nil
}

func mustEvent(kind string, payload any) events.Event {
	e, err := events.New(kind, payload)
	if err != nil {
		panic(err)
	}
	return e
}

func withIDs(e events.Event, workspaceID, taskID int64, runID string, chatID int64) events.Event {
	e.WorkspaceID, e.TaskID, e.RunID, e.ChatID = workspaceID, taskID, runID, chatID
	return e
}

// Read returns a page of tree posts for rootTaskID after cursor.
// If cursor is below the retention floor, it returns Resync=true and NextCursor=floor.
func Read(ctx context.Context, db *sql.DB, rootTaskID int64, cursor int64, maxBytes int) (ReadResult, error) {
	if maxBytes <= 0 || maxBytes > ReadPageBytes {
		maxBytes = ReadPageBytes
	}
	floor, err := events.Floor(ctx, db)
	if err != nil {
		return ReadResult{}, err
	}
	if cursor < floor {
		return ReadResult{Posts: []Post{}, NextCursor: floor, Resync: true}, nil
	}
	// Read in batches until we fill the byte budget.
	const batch = 200
	next := cursor
	var posts []Post
	size := 2 // []
	for {
		evs, err := readTreeEvents(ctx, db, rootTaskID, next, 1<<62, batch)
		if err != nil {
			return ReadResult{}, err
		}
		if len(evs) == 0 {
			return ReadResult{Posts: postsOrEmpty(posts), NextCursor: next}, nil
		}
		for _, e := range evs {
			p, ok := eventToPost(e)
			if !ok {
				next = e.Seq
				continue
			}
			b, _ := json.Marshal(p)
			need := len(b)
			if len(posts) > 0 {
				need++
			}
			if size+need > maxBytes && len(posts) > 0 {
				return ReadResult{Posts: posts, NextCursor: next}, nil
			}
			posts = append(posts, p)
			size += need
			next = e.Seq
			if size >= maxBytes {
				return ReadResult{Posts: posts, NextCursor: next}, nil
			}
		}
		if len(evs) < batch {
			return ReadResult{Posts: postsOrEmpty(posts), NextCursor: next}, nil
		}
	}
}

func postsOrEmpty(posts []Post) []Post {
	if posts == nil {
		return []Post{}
	}
	return posts
}

func readTreeEvents(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, rootTaskID int64, after, upTo int64, limit int) ([]events.Event, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT seq, id, kind, v, workspace_id, task_id, run_id, chat_id, correlation, causation, wake, payload, created_at
		 FROM events WHERE seq > ? AND seq <= ? AND task_id = ? AND kind IN (?, ?) ORDER BY seq LIMIT ?`,
		after, upTo, rootTaskID, events.KindTreePost, events.KindTreeMention, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []events.Event
	for rows.Next() {
		var e events.Event
		var wake, payload string
		if err := rows.Scan(&e.Seq, &e.ID, &e.Kind, &e.V, &e.WorkspaceID, &e.TaskID, &e.RunID, &e.ChatID, &e.Correlation, &e.Causation, &wake, &payload, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Wake, e.Payload = events.Wake(wake), []byte(payload)
		out = append(out, e)
	}
	return out, rows.Err()
}

func eventToPost(e events.Event) (Post, bool) {
	if e.Kind != events.KindTreePost && e.Kind != events.KindTreeMention {
		return Post{}, false
	}
	var p struct {
		Root    int64  `json:"root"`
		Author  int64  `json:"author"`
		Body    string `json:"body"`
		Mention int64  `json:"mention"`
	}
	_ = json.Unmarshal(e.Payload, &p)
	root := p.Root
	if root == 0 {
		root = e.TaskID
	}
	return Post{Seq: e.Seq, ID: e.ID, Kind: e.Kind, RootTaskID: root, AuthorTask: p.Author, Body: p.Body, Mention: p.Mention, CreatedAt: e.CreatedAt}, true
}
