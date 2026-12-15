package wsapi

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/spacingmind/smind/internal/store"
)

type fakeAppearanceStore struct {
	rows map[string]store.AppearanceGroup
}

func (f *fakeAppearanceStore) ListAppearanceGroups() ([]store.AppearanceGroup, error) {
	var out []store.AppearanceGroup
	for _, g := range f.rows {
		out = append(out, g)
	}
	return out, nil
}
func (f *fakeAppearanceStore) PutAppearanceGroup(g store.AppearanceGroup) error {
	f.rows[g.Name] = g
	return nil
}

func callAppearance(t *testing.T, hs map[string]handlerFunc, method, params string) (any, error) {
	t.Helper()
	return hs[method](context.Background(), &requestContext{}, json.RawMessage(params))
}

func TestAppearance_PerDeviceByDefault(t *testing.T) {
	hs := appearanceHandlers(&fakeAppearanceStore{rows: map[string]store.AppearanceGroup{}})
	res, err := callAppearance(t, hs, "appearance.get", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(res.(appearanceGetResult).Groups); n != 0 {
		t.Fatalf("nothing is synced by default, got %d groups", n)
	}
}

func TestAppearance_SyncedGroup_AppliesOnOtherClient(t *testing.T) {
	hs := appearanceHandlers(&fakeAppearanceStore{rows: map[string]store.AppearanceGroup{}})
	if _, err := callAppearance(t, hs, "appearance.set", `{"group":"accent","value":{"id":"violet"}}`); err != nil {
		t.Fatal(err)
	}
	// A different client's connection reads the same group.
	res, err := callAppearance(t, hs, "appearance.get", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	g, ok := res.(appearanceGetResult).Groups["accent"]
	if !ok || string(g.Value) != `{"id":"violet"}` {
		t.Fatalf("got %+v", res)
	}
}

func TestAppearance_SetRejectsBadInput(t *testing.T) {
	hs := appearanceHandlers(&fakeAppearanceStore{rows: map[string]store.AppearanceGroup{}})
	for _, p := range []string{`{"group":"nope","value":{}}`, `{"group":"theme","value":"x"}`, `{"group":"theme"}`, `x`} {
		if _, err := callAppearance(t, hs, "appearance.set", p); err == nil {
			t.Errorf("%s: want error", p)
		}
	}
}
