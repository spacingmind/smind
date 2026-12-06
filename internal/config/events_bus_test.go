package config

import "testing"

// TestEventsBusFromJournal_OffByDefaultAndLive: events.busFromJournal (E1,
// #1272) is in the allowlist as a live-reloadable key that defaults to off.
func TestEventsBusFromJournal_OffByDefaultAndLive(t *testing.T) {
	ck, ok := LookupConfigKey("events.busFromJournal")
	if !ok {
		t.Fatal("events.busFromJournal missing from the allowlist")
	}
	if ck.Reload != ReloadLive || ck.Default != "false" || ck.Kind != kindBool {
		t.Fatalf("row = %+v, want a live bool defaulting to false", ck)
	}
	if Default().Events.BusFromJournal {
		t.Fatal("Default().Events.BusFromJournal = true, want false")
	}
}
