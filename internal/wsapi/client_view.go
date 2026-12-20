package wsapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// Per-client view state (#1143). The daemon keeps, for each client, the view
// it last reported: the open workspace and task, and each task's tabs, panes,
// focused pane and split sizes. A client that reconnects (after sleep, a
// daemon restart, a cleared browser) restores its own layout from here instead
// of rebuilding it from local state.
//
//	client.view.get  {clientId, window}        -> {view|null, updatedAt?}
//	client.view.set  {clientId, window, view}  -> {updatedAt}
//
// Who the client is comes from the connection, not the params, wherever the
// connection proves it: a relay session is keyed by its verified device id
// ("device:<id>") and any clientId it sends is ignored, so a device reads and
// writes only its own rows. A direct connection (local /ws, tailnet, password
// login) is one authenticated human with no per-device identity, so its
// browser names itself with a random clientId ("local:<clientId>"). window is
// the client's window label, so two desktop windows keep separate layouts.
//
// Bounds: one view is at most maxClientViewBytes and names at most
// maxClientViewTasks tasks; at most maxClientViewRows views are kept, the
// least recently written going first. A revoked device's rows are deleted
// (relay.device.revoke, and on startup for any device no longer approved),
// and a read never returns a task or workspace the daemon no longer has.
// Neither method is available to agents or plugins.

const (
	maxClientViewBytes = 64 << 10
	maxClientViewTasks = 50
	maxClientViewRows  = 64
	clientViewVersion  = 1
)

// clientViewTokenRE bounds the clientId and window strings that become part
// of a row key: short, printable ASCII, no key separator.
var clientViewTokenRE = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)

// clientViewStore is the part of the store the client.view.* methods use.
type clientViewStore interface {
	GetClientViewState(clientID string) (store.ClientViewState, bool, error)
	PutClientViewState(v store.ClientViewState, maxRows int) error
	DeleteClientViewStates(prefix string) (int64, error)
	ListClientViewIDs() ([]string, error)
	GetTask(id int64) (store.Task, error)
	GetWorkspace(id int64) (store.Workspace, error)
}

// clientViewHost serves client.view.*.
type clientViewHost struct {
	db  clientViewStore
	now func() time.Time
	// deviceApproved reports whether a relay device is still approved; set by
	// SetRelayDevices. nil means no device registry: every device row reads.
	deviceApproved func(id string) bool
}

func newClientViewHost(db clientViewStore) *clientViewHost {
	return &clientViewHost{db: db, now: time.Now}
}

// clientView is the stored shape. Tasks maps a task id to that task's layout,
// which the daemon keeps as the client sent it (bounded by size only).
type clientView struct {
	V           int                        `json:"v"`
	WorkspaceID *int64                     `json:"workspaceId"`
	TaskID      *int64                     `json:"taskId"`
	Tasks       map[string]json.RawMessage `json:"tasks"`
}

type clientViewParams struct {
	ClientID string          `json:"clientId"`
	Window   string          `json:"window"`
	View     json.RawMessage `json:"view"`
}

type clientViewGetResult struct {
	View      *clientView `json:"view"`
	UpdatedAt *time.Time  `json:"updatedAt,omitempty"`
}

type clientViewSetResult struct {
	UpdatedAt time.Time `json:"updatedAt"`
}

func clientViewHandlers(h *clientViewHost) map[string]handlerFunc {
	return map[string]handlerFunc{
		"client.view.get": h.get,
		"client.view.set": h.set,
		"client.whoami":   h.whoami,
	}
}

func devicePrincipal(deviceID string) string { return "device:" + deviceID }

// clientPrincipal is who a human connection is, for labels such as the
// workspace's createdByClient (#1142): a relay device by its verified id,
// a direct connection by the clientId its browser sends. It is "" for an
// agent run or when neither is known. It is a label, never an authority.
func clientPrincipal(rc *requestContext, clientID string) string {
	if rc == nil || rc.runScoped {
		return ""
	}
	if rc.deviceID != "" {
		return devicePrincipal(rc.deviceID)
	}
	if !clientViewTokenRE.MatchString(clientID) {
		return ""
	}
	return "local:" + clientID
}

// whoami answers client.whoami {clientId} -> {principal}: the principal this
// connection's rows are labelled with, so a client can tell its own
// workspaces from other clients' (#1142).
func (h *clientViewHost) whoami(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	const m = "client.whoami"
	if err := refuseAgent(m, rc); err != nil {
		return nil, err
	}
	var p struct {
		ClientID string `json:"clientId"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, &rpcCodeError{code: codeInvalid, msg: m + ": invalid params"}
		}
	}
	return map[string]string{"principal": clientPrincipal(rc, p.ClientID)}, nil
}

// key derives the row key from the connection and the params.
func (h *clientViewHost) key(method string, rc *requestContext, p clientViewParams) (string, error) {
	if err := refuseAgent(method, rc); err != nil {
		return "", err
	}
	window := p.Window
	if window == "" {
		window = "main"
	}
	if !clientViewTokenRE.MatchString(window) {
		return "", &rpcCodeError{code: codeInvalid, msg: method + ": window must be 1-64 letters, digits, '.', '_', ':' or '-'"}
	}
	if rc.deviceID != "" {
		return devicePrincipal(rc.deviceID) + "/" + window, nil
	}
	if !clientViewTokenRE.MatchString(p.ClientID) {
		return "", &rpcCodeError{code: codeInvalid, msg: method + ": clientId must be 1-64 letters, digits, '.', '_', ':' or '-'"}
	}
	return "local:" + p.ClientID + "/" + window, nil
}

func decodeClientViewParams(method string, raw json.RawMessage) (clientViewParams, error) {
	var p clientViewParams
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &p); err != nil {
			return p, &rpcCodeError{code: codeInvalid, msg: method + ": invalid params"}
		}
	}
	return p, nil
}

func (h *clientViewHost) get(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	const method = "client.view.get"
	p, err := decodeClientViewParams(method, raw)
	if err != nil {
		return nil, err
	}
	key, err := h.key(method, rc, p)
	if err != nil {
		return nil, err
	}
	if rc.deviceID != "" && h.deviceApproved != nil && !h.deviceApproved(rc.deviceID) {
		if _, err := h.db.DeleteClientViewStates(devicePrincipal(rc.deviceID) + "/"); err != nil {
			return nil, fmt.Errorf("%s: %w", method, err)
		}
		return clientViewGetResult{}, nil
	}
	row, ok, err := h.db.GetClientViewState(key)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	if !ok {
		return clientViewGetResult{}, nil
	}
	var v clientView
	if err := json.Unmarshal([]byte(row.State), &v); err != nil || v.V != clientViewVersion {
		// An unreadable or older-version row is no view at all; the client writes a fresh one.
		return clientViewGetResult{}, nil
	}
	if err := h.prune(&v); err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	at := row.UpdatedAt.UTC()
	return clientViewGetResult{View: &v, UpdatedAt: &at}, nil
}

func (h *clientViewHost) set(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
	const method = "client.view.set"
	if len(raw) > maxClientViewBytes+1024 {
		return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: view is larger than %d bytes", method, maxClientViewBytes)}
	}
	p, err := decodeClientViewParams(method, raw)
	if err != nil {
		return nil, err
	}
	key, err := h.key(method, rc, p)
	if err != nil {
		return nil, err
	}
	state, err := validateClientView(method, p.View)
	if err != nil {
		return nil, err
	}
	at := h.now().UTC()
	if err := h.db.PutClientViewState(store.ClientViewState{ClientID: key, State: state, UpdatedAt: at}, maxClientViewRows); err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	return clientViewSetResult{UpdatedAt: at}, nil
}

// validateClientView checks the bounds and returns the compact JSON to store.
func validateClientView(method string, raw json.RawMessage) (string, error) {
	invalid := func(msg string) error { return &rpcCodeError{code: codeInvalid, msg: method + ": " + msg} }
	if len(raw) == 0 || raw[0] != '{' {
		return "", invalid("view must be an object")
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return "", invalid("view is not valid JSON")
	}
	if compact.Len() > maxClientViewBytes {
		return "", invalid(fmt.Sprintf("view is larger than %d bytes", maxClientViewBytes))
	}
	var v clientView
	if err := json.Unmarshal(compact.Bytes(), &v); err != nil {
		return "", invalid("view does not have the expected shape")
	}
	if v.V != clientViewVersion {
		return "", invalid(fmt.Sprintf("view version must be %d", clientViewVersion))
	}
	if len(v.Tasks) > maxClientViewTasks {
		return "", invalid(fmt.Sprintf("view names more than %d tasks", maxClientViewTasks))
	}
	for k, layout := range v.Tasks {
		if id, err := strconv.ParseInt(k, 10, 64); err != nil || id <= 0 || strconv.FormatInt(id, 10) != k {
			return "", invalid("view task keys must be task ids")
		}
		if len(layout) == 0 || layout[0] != '{' {
			return "", invalid("each task layout must be an object")
		}
	}
	return compact.String(), nil
}

// prune drops the tasks and workspace the daemon no longer has (deleted, or
// archived for a task), so a restored view never resurrects a ghost row.
func (h *clientViewHost) prune(v *clientView) error {
	live := func(id int64) (bool, error) {
		t, err := h.db.GetTask(id)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return t.ArchivedAt == nil, nil
	}
	if v.Tasks == nil {
		v.Tasks = map[string]json.RawMessage{}
	}
	for k := range v.Tasks {
		id, _ := strconv.ParseInt(k, 10, 64)
		ok, err := live(id)
		if err != nil {
			return err
		}
		if !ok {
			delete(v.Tasks, k)
		}
	}
	if v.TaskID != nil {
		ok, err := live(*v.TaskID)
		if err != nil {
			return err
		}
		if !ok {
			v.TaskID = nil
		}
	}
	if v.WorkspaceID != nil {
		_, err := h.db.GetWorkspace(*v.WorkspaceID)
		if errors.Is(err, sql.ErrNoRows) {
			v.WorkspaceID = nil
		} else if err != nil {
			return err
		}
	}
	return nil
}

// forgetDevice deletes every view row of a device (each of its windows).
func (h *clientViewHost) forgetDevice(deviceID string) {
	if deviceID == "" {
		return
	}
	if _, err := h.db.DeleteClientViewStates(devicePrincipal(deviceID) + "/"); err != nil {
		log.Printf("client.view: forget revoked device: %v", err)
	}
}

// pruneDevices deletes the rows of every device that is no longer approved
// (revoked while the daemon was down, or through a path that bypassed the
// RPC). It runs once when the device registry is wired.
func (h *clientViewHost) pruneDevices() {
	if h.deviceApproved == nil {
		return
	}
	ids, err := h.db.ListClientViewIDs()
	if err != nil {
		log.Printf("client.view: prune devices: %v", err)
		return
	}
	seen := map[string]bool{}
	for _, id := range ids {
		rest, ok := strings.CutPrefix(id, "device:")
		if !ok {
			continue
		}
		dev, _, _ := strings.Cut(rest, "/")
		if seen[dev] {
			continue
		}
		seen[dev] = true
		if !h.deviceApproved(dev) {
			h.forgetDevice(dev)
		}
	}
}
