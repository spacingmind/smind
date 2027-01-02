package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// DevScript is one named command a person stores on a workspace (#1776).
type DevScript struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	// Service says the command serves on a port: it gets its own SMIND_PORT.
	Service bool `json:"service"`
}

const maxDevScripts, maxDevScriptName = 50, 64

// ValidateDevScripts refuses a list that cannot be stored.
func ValidateDevScripts(list []DevScript) error {
	if len(list) > maxDevScripts {
		return fmt.Errorf("at most %d dev scripts", maxDevScripts)
	}
	seen := map[string]bool{}
	for _, s := range list {
		switch {
		case s.Name == "" || s.Name != strings.TrimSpace(s.Name) || len(s.Name) > maxDevScriptName || strings.ContainsFunc(s.Name, unicode.IsControl):
			return fmt.Errorf("invalid dev script name %q: 1 to %d characters, no leading or trailing space", s.Name, maxDevScriptName)
		case seen[s.Name]:
			return fmt.Errorf("dev script %q is listed twice", s.Name)
		case strings.TrimSpace(s.Command) == "":
			return fmt.Errorf("dev script %q has no command", s.Name)
		}
		seen[s.Name] = true
	}
	return nil
}

// SetWorkspaceDevScripts replaces a workspace's dev scripts.
func (s *Store) SetWorkspaceDevScripts(id int64, list []DevScript) (Workspace, error) {
	if err := ValidateDevScripts(list); err != nil {
		return Workspace{}, err
	}
	var val any
	if len(list) > 0 {
		b, err := json.Marshal(list)
		if err != nil {
			return Workspace{}, err
		}
		val = string(b)
	}
	if _, err := s.db.Exec(`UPDATE workspaces SET dev_scripts = ?, updated_at = ? WHERE id = ?`, val, time.Now().UTC(), id); err != nil {
		return Workspace{}, fmt.Errorf("set workspace %d dev scripts: %w", id, err)
	}
	return s.GetWorkspace(id)
}

func decodeDevScripts(s string) []DevScript {
	out := []DevScript{}
	if s == "" || json.Unmarshal([]byte(s), &out) != nil {
		return []DevScript{}
	}
	return out
}
