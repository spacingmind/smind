package store

import "testing"

func TestAppearance_PerDeviceByDefault(t *testing.T) {
	s := newTestStore(t)
	got, err := s.ListAppearanceGroups()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("fresh store must sync nothing, got %v", got)
	}
}

func TestAppearance_PutReplaces(t *testing.T) {
	s := newTestStore(t)
	for _, v := range []string{`{"a":1}`, `{"a":2}`} {
		if err := s.PutAppearanceGroup(AppearanceGroup{Name: "accent", Value: v}); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := s.ListAppearanceGroups()
	if len(got) != 1 || got[0].Value != `{"a":2}` {
		t.Fatalf("got %v", got)
	}
}
