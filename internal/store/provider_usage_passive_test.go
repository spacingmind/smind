package store

import (
	"testing"
	"time"
)

func TestProviderUsagePassive_SaveListRoundTrip(t *testing.T) {
	t.Parallel()

	s := newTestStore(t)
	now := time.Now().UTC().Truncate(time.Second)

	if err := s.SaveProviderUsagePassive(ProviderUsagePassive{InstanceID: "claude-default", ReportJSON: `{"v":2,"status":"available"}`, UpdatedAt: now}); err != nil {
		t.Fatalf("SaveProviderUsagePassive(default): %v", err)
	}
	if err := s.SaveProviderUsagePassive(ProviderUsagePassive{InstanceID: "claude-native", ReportJSON: `{"v":2,"status":"unavailable"}`, UpdatedAt: now}); err != nil {
		t.Fatalf("SaveProviderUsagePassive(native): %v", err)
	}
	// Update first id.
	if err := s.SaveProviderUsagePassive(ProviderUsagePassive{InstanceID: "claude-default", ReportJSON: `{"v":2,"status":"available","windows":[{"id":"five_hour"}]}`, UpdatedAt: now.Add(time.Minute)}); err != nil {
		t.Fatalf("SaveProviderUsagePassive(update): %v", err)
	}

	got, err := s.ListProviderUsagePassive()
	if err != nil {
		t.Fatalf("ListProviderUsagePassive(): %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2: %#v", len(got), got)
	}
	byID := map[string]ProviderUsagePassive{}
	for _, row := range got {
		byID[row.InstanceID] = row
	}
	if byID["claude-default"].ReportJSON != `{"v":2,"status":"available","windows":[{"id":"five_hour"}]}` {
		t.Fatalf("claude-default = %#v", byID["claude-default"])
	}
	if byID["claude-native"].ReportJSON != `{"v":2,"status":"unavailable"}` {
		t.Fatalf("claude-native = %#v", byID["claude-native"])
	}
}
