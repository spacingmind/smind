package wsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/workspace"
)

const (
	TopicWorkspaceCloneProgress = "workspace.clone.progress"
	TopicWorkspaceCloneDone     = "workspace.clone.done"
	TopicWorkspaceCloneFailed   = "workspace.clone.failed"
)

var cloneTopics = []string{TopicWorkspaceCloneProgress, TopicWorkspaceCloneDone, TopicWorkspaceCloneFailed}

type workspaceCloneFunc func(context.Context, workspace.CloneRequest, func(string)) (store.Workspace, error)
type cloneOperation struct {
	owner  *conn
	cancel context.CancelFunc
}
type cloneHost struct {
	mu         sync.Mutex
	operations map[string]*cloneOperation
	closed     bool
	workers    sync.WaitGroup
	clone      workspaceCloneFunc
}

func newCloneHost(wm *workspace.Manager) *cloneHost {
	return &cloneHost{operations: make(map[string]*cloneOperation), clone: wm.CloneWorkspace}
}
func (h *cloneHost) close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.closed = true
	for _, op := range h.operations {
		op.cancel()
	}
	h.mu.Unlock()
	h.workers.Wait()
}
func cloneParams(raw json.RawMessage, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return errors.New("invalid clone parameters")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("invalid clone parameters")
	}
	return nil
}
func (h *cloneHost) start(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	if rc.conn == nil || rc.conn.eventsSub == nil || rc.connectionContext == nil {
		return nil, errors.New("clone requires a live human connection")
	}
	var req workspace.CloneRequest
	if err := cloneParams(raw, &req); err != nil {
		return nil, err
	}
	if _, err := workspace.NormalizeCloneURL(req.URL); err != nil {
		return nil, err
	}
	if req.Parent == "" || req.Name == "" {
		return nil, errors.New("clone requires a destination parent and folder name")
	}
	h.mu.Lock()
	if h.closed || len(h.operations) >= 4 {
		h.mu.Unlock()
		return nil, errors.New("clone unavailable: shutting down or too many active clones")
	}
	ctx, cancel := context.WithTimeout(rc.connectionContext, 10*time.Minute)
	id := uuid.NewString()
	h.operations[id] = &cloneOperation{owner: rc.conn, cancel: cancel}
	h.workers.Add(1)
	// Subscribe on this exact connection before scheduling any work. Events
	// use its normal notification queue and never the shared bus or fleet.
	rc.conn.eventsSub.subscribe(cloneTopics)
	ready := make(chan struct{})
	rc.afterResponse = func() { close(ready) }
	h.mu.Unlock()
	crash.Go("wsapi.workspaceClone", func() {
		defer h.workers.Done()
		defer cancel()
		defer func() { h.mu.Lock(); delete(h.operations, id); h.mu.Unlock() }()
		// A blocked response cannot hold API.Close hostage. Cancellation also
		// releases operations whose start response could not be delivered.
		select {
		case <-ready:
		case <-ctx.Done():
			// Still emit the terminal failure for a cancellation accepted before
			// execution was released. The subscriber was installed at reservation.
		}
		var w store.Workspace
		err := ctx.Err()
		// Convert panics to a terminal failure without retaining any operation.
		if err == nil {
			func() {
				defer func() {
					if recover() != nil {
						err = errors.New("clone failed")
					}
				}()
				w, err = h.clone(ctx, req, func(output string) {
					rc.conn.eventsSub.offer(Event{Topic: TopicWorkspaceCloneProgress, Payload: map[string]any{"id": id, "output": output}})
				})
			}()
		}
		h.mu.Lock()
		delete(h.operations, id)
		h.mu.Unlock()
		if err != nil {
			message := "Clone failed. Check the repository URL and sign in with git or gh on the daemon host."
			cancelled := errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled)
			if cancelled {
				message = "Clone cancelled."
			} else if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
				message = "Clone timed out after ten minutes."
			} else if errors.Is(err, workspace.ErrCloneDestinationExists) {
				message = "A file or folder with that name already exists in the chosen parent."
			} else if errors.Is(err, workspace.ErrClonePublishFailed) {
				message = "Cannot publish the cloned folder on this filesystem."
			} else if errors.Is(err, workspace.ErrCloneInvalidDestination) {
				message = "Choose an existing parent folder and a valid single-segment folder name."
			} else if errors.Is(err, workspace.ErrCloneOverlap) {
				message = "That destination overlaps an existing workspace or cannot be registered."
			} else if errors.Is(err, workspace.ErrCloneEmptyRepo) {
				message = "The cloned repository has no commits or default branch to register."
			}
			// Core errors can carry filesystem paths, git/helper diagnostics or
			// secrets from injected implementations. Only fixed guidance crosses RPC.
			payload := map[string]any{"id": id, "error": message}
			if cancelled {
				payload["cancelled"] = true
			}
			rc.conn.eventsSub.offer(Event{Topic: TopicWorkspaceCloneFailed, Payload: payload})
			return
		}
		rc.conn.eventsSub.offer(Event{Topic: TopicWorkspaceCloneDone, Payload: map[string]any{"id": id, "workspace": w}})
	})
	return map[string]string{"id": id}, nil
}
func (h *cloneHost) cancel(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	var p struct {
		ID string `json:"id"`
	}
	if err := cloneParams(raw, &p); err != nil || p.ID == "" {
		return nil, fmt.Errorf("clone cancellation requires an operation id")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	op := h.operations[p.ID]
	cancelled := op != nil && op.owner == rc.conn
	if cancelled {
		op.cancel()
	}
	return map[string]bool{"cancelled": cancelled}, nil
}
