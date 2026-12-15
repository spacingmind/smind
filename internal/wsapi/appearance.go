package wsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// Synced appearance settings (#1300). Appearance is per-device by default;
// when a person turns on "sync across devices" for a setting group, the client
// stores that group's value here and every other client applies it.
//
//	appearance.get  {}               -> {groups: {<group>: {value, updatedAt}}}
//	appearance.set  {group, value}   -> {updatedAt}
//
// The daemon stores only groups some client chose to sync; an absent group is
// per-device. value is a JSON object the client owns, bounded by size only.

const maxAppearanceValueBytes = 4 << 10

// appearanceGroups are the setting groups a client may sync.
var appearanceGroups = map[string]bool{"theme": true, "accent": true, "fonts": true, "density": true, "accessibility": true}

type appearanceStore interface {
	ListAppearanceGroups() ([]store.AppearanceGroup, error)
	PutAppearanceGroup(g store.AppearanceGroup) error
}

type appearanceHost struct {
	db  appearanceStore
	now func() time.Time
}

func appearanceHandlers(db appearanceStore) map[string]handlerFunc {
	h := &appearanceHost{db: db, now: time.Now}
	return map[string]handlerFunc{"appearance.get": h.get, "appearance.set": h.set}
}

type appearanceGroupResult struct {
	Value     json.RawMessage `json:"value"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

type appearanceGetResult struct {
	Groups map[string]appearanceGroupResult `json:"groups"`
}

func (h *appearanceHost) get(_ context.Context, _ *requestContext, _ json.RawMessage) (any, error) {
	rows, err := h.db.ListAppearanceGroups()
	if err != nil {
		return nil, fmt.Errorf("appearance.get: %w", err)
	}
	res := appearanceGetResult{Groups: map[string]appearanceGroupResult{}}
	for _, r := range rows {
		if !appearanceGroups[r.Name] || !json.Valid([]byte(r.Value)) {
			continue
		}
		res.Groups[r.Name] = appearanceGroupResult{Value: json.RawMessage(r.Value), UpdatedAt: r.UpdatedAt.UTC()}
	}
	return res, nil
}

func (h *appearanceHost) set(_ context.Context, _ *requestContext, raw json.RawMessage) (any, error) {
	const method = "appearance.set"
	if len(raw) > maxAppearanceValueBytes+1024 {
		return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: value is larger than %d bytes", method, maxAppearanceValueBytes)}
	}
	var p struct {
		Group string          `json:"group"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: bad params: %v", method, err)}
	}
	if !appearanceGroups[p.Group] {
		return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: unknown group %q", method, p.Group)}
	}
	v := bytes.TrimSpace(p.Value)
	if len(v) == 0 || v[0] != '{' || !json.Valid(v) || len(v) > maxAppearanceValueBytes {
		return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: value must be a JSON object of at most %d bytes", method, maxAppearanceValueBytes)}
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, v); err != nil {
		return nil, &rpcCodeError{code: codeInvalid, msg: fmt.Sprintf("%s: %v", method, err)}
	}
	at := h.now().UTC()
	if err := h.db.PutAppearanceGroup(store.AppearanceGroup{Name: p.Group, Value: buf.String(), UpdatedAt: at}); err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	return map[string]any{"updatedAt": at}, nil
}
