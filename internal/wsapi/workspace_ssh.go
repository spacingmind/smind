package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/sshtarget"
	"github.com/spacingmind/smind/internal/store"
)

// The workspace SSH target RPCs (#1297, Discussion #1139). get is open to any
// non-agent. set and clear decide which machine executes a workspace's agents,
// so they are HUMAN-ONLY (no agent, no relay session, only a direct local
// connection: the same gate as workspace.mode.set) and both names are on
// permpolicy.HumanOnlyRPCs. The target holds a host, user, port and paths; there
// is no field for a key, passphrase or password (the SSH agent supplies them).
var workspaceSSHMethods = []string{"workspace.sshTarget.get", "workspace.sshTarget.set", "workspace.sshTarget.clear"}

type workspaceSSHView struct {
	WorkspaceID int64             `json:"workspaceId"`
	Enabled     bool              `json:"enabled"`
	Target      *sshtarget.Target `json:"target,omitempty"`
	Display     string            `json:"display,omitempty"`
	UpdatedAt   *time.Time        `json:"updatedAt,omitempty"`
}

func workspaceSSHHandlers(db *store.Store) map[string]handlerFunc {
	view := func(id int64) (workspaceSSHView, error) {
		row, ok, err := db.GetWorkspaceSSHTarget(id)
		if err != nil {
			return workspaceSSHView{}, err
		}
		v := workspaceSSHView{WorkspaceID: id}
		if ok {
			t := sshtarget.Target{User: row.User, Host: row.Host, Port: row.Port, RepoPath: row.RepoPath, Claude: row.Claude}
			at := row.UpdatedAt.UTC()
			v.Enabled, v.Target, v.Display, v.UpdatedAt = true, &t, t.String(), &at
		}
		return v, nil
	}
	checkWS := func(method string, id int64) error {
		if id <= 0 {
			return fmt.Errorf("%s: workspaceId is required", method)
		}
		if _, err := db.GetWorkspace(id); err != nil {
			return &rpcCodeError{code: codeNotFound, msg: fmt.Sprintf("%s: unknown workspace %d", method, id)}
		}
		return nil
	}
	return map[string]handlerFunc{
		"workspace.sshTarget.get": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "workspace.sshTarget.get"
			if err := refuseAgent(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				WorkspaceID int64 `json:"workspaceId"`
			}
			if err := decodeModeParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := checkWS(m, p.WorkspaceID); err != nil {
				return nil, err
			}
			return view(p.WorkspaceID)
		},
		"workspace.sshTarget.set": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "workspace.sshTarget.set"
			if err := workspaceModeHumanLocal(m, rc); err != nil {
				return nil, err
			}
			// Either target (a "[user@]host:/path" or ssh:// string) or the
			// structured fields; never both.
			var p struct {
				WorkspaceID int64  `json:"workspaceId"`
				Target      string `json:"target"`
				User        string `json:"user"`
				Host        string `json:"host"`
				Port        int    `json:"port"`
				RepoPath    string `json:"repoPath"`
				Claude      string `json:"claude"`
			}
			if err := decodeModeParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := checkWS(m, p.WorkspaceID); err != nil {
				return nil, err
			}
			var t sshtarget.Target
			if p.Target != "" {
				if p.Host != "" || p.User != "" || p.RepoPath != "" || p.Port != 0 {
					return nil, fmt.Errorf("%s: pass either target or host/user/port/repoPath, not both", m)
				}
				parsed, err := sshtarget.Parse(p.Target)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", m, err)
				}
				t = parsed
			} else {
				t = sshtarget.Target{User: p.User, Host: p.Host, Port: p.Port, RepoPath: p.RepoPath}
			}
			t.Claude = p.Claude
			if err := t.Validate(); err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			if err := db.SetWorkspaceSSHTarget(store.WorkspaceSSHTarget{
				WorkspaceID: p.WorkspaceID, Host: t.Host, User: t.User, Port: t.Port, RepoPath: t.RepoPath, Claude: t.Claude,
			}); err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			return view(p.WorkspaceID)
		},
		"workspace.sshTarget.clear": func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
			const m = "workspace.sshTarget.clear"
			if err := workspaceModeHumanLocal(m, rc); err != nil {
				return nil, err
			}
			var p struct {
				WorkspaceID int64 `json:"workspaceId"`
			}
			if err := decodeModeParams(m, raw, &p); err != nil {
				return nil, err
			}
			if err := checkWS(m, p.WorkspaceID); err != nil {
				return nil, err
			}
			if err := db.ClearWorkspaceSSHTarget(p.WorkspaceID); err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			return view(p.WorkspaceID)
		},
	}
}
