package store

import (
	"strings"
	"testing"
	"time"
)

func TestClientViewState_StoreBoundAndPrefixDelete(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i, id := range []string{"device:a/main", "device:a/task-1", "device:ab/main", "local:x/main"} {
		if err := s.PutClientViewState(ClientViewState{ClientID: id, State: `{"v":1}`, UpdatedAt: t0.Add(time.Duration(i) * time.Second)}, 0); err != nil {
			t.Fatal(err)
		}
	}
	got, ok, err := s.GetClientViewState("device:a/main")
	if err != nil || !ok || got.State != `{"v":1}` || !got.UpdatedAt.Equal(t0) {
		t.Fatalf("get = %+v %v %v", got, ok, err)
	}
	if _, ok, _ := s.GetClientViewState("nobody"); ok {
		t.Fatal("missing row reported present")
	}
	// "device:a/" removes both of a's windows and not the device whose id merely starts with "a".
	if n, err := s.DeleteClientViewStates("device:a/"); err != nil || n != 2 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	if n, _ := s.DeleteClientViewStates(""); n != 0 {
		t.Fatal("an empty prefix deleted rows")
	}
	ids, _ := s.ListClientViewIDs()
	if strings.Join(ids, ",") != "device:ab/main,local:x/main" {
		t.Fatalf("ids = %v", ids)
	}
	// A put with maxRows keeps the newest rows, always including the one written.
	if err := s.PutClientViewState(ClientViewState{ClientID: "local:y/main", State: `{}`, UpdatedAt: t0}, 2); err != nil {
		t.Fatal(err)
	}
	ids, _ = s.ListClientViewIDs()
	if strings.Join(ids, ",") != "local:y/main,local:x/main" {
		t.Fatalf("bounded ids = %v", ids)
	}
}
