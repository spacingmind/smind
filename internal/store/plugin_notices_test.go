package store

import (
	"fmt"
	"testing"
	"time"
)

// #1426: a repeated key adds nothing, each plugin keeps its newest notices,
// and removing a plugin's notices leaves the others.
func TestStore_PluginNotices(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	at := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	n, added, err := s.AddPluginNotice("deploy", "merged:1", "PR #1 merged", "update is yours", at)
	if err != nil || !added || n.ID == 0 || n.Title != "PR #1 merged" {
		t.Fatalf("first add = %+v, %v, %v", n, added, err)
	}
	again, added, err := s.AddPluginNotice("deploy", "merged:1", "changed title", "", at)
	if err != nil || added || again.ID != n.ID || again.Title != "PR #1 merged" {
		t.Fatalf("repeated key = %+v, %v, %v; want the stored notice, not added", again, added, err)
	}
	if _, _, err := s.AddPluginNotice("other", "merged:1", "same key, other plugin", "", at); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxPluginNoticesPerPlugin+5; i++ {
		if _, _, err := s.AddPluginNotice("deploy", fmt.Sprintf("k%d", i), "t", "", at); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.ListPluginNotices()
	if err != nil {
		t.Fatal(err)
	}
	per := map[string]int{}
	for _, x := range all {
		per[x.PluginID]++
		if x.PluginID == "deploy" && x.Key == "merged:1" {
			t.Fatalf("the oldest deploy notice should have been pruned")
		}
	}
	if per["deploy"] != MaxPluginNoticesPerPlugin || per["other"] != 1 {
		t.Fatalf("notices per plugin = %v", per)
	}
	if err := s.DeletePluginNotices("deploy"); err != nil {
		t.Fatal(err)
	}
	if all, _ = s.ListPluginNotices(); len(all) != 1 || all[0].PluginID != "other" {
		t.Fatalf("after delete = %+v", all)
	}
}
