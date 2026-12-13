package store

import (
	"errors"
	"testing"
	"time"
)

func TestClearFleetPeers_ForgetsHostsKeepsAudit(t *testing.T) {
	s := newTestStore(t)
	links := []FleetLink{{HostID: "h1", Direction: FleetOutbound, Enabled: true}, {HostID: "h1", Direction: FleetInbound}}
	if err := s.CreateFleetPair(FleetHost{HostID: "h1", Alias: "alice", Pub: []byte{1}, State: "paired"}, links); err != nil {
		t.Fatal(err)
	}
	w := FleetWatch{HostID: "h1", RemoteTaskID: "rt-1", Notify: true}
	if _, err := s.PutFleetRemoteTaskAndWatch(FleetRemoteTask{HostID: "h1", RemoteTaskID: "rt-1"}, &w); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendFleetAudit(FleetAuditRow{TS: time.Now(), Direction: "out", HostID: "h1", Method: "fleet.hello", Outcome: "ok"}); err != nil {
		t.Fatal(err)
	}

	p, err := s.ListFleetPeers()
	if err != nil || len(p.Hosts) != 1 || len(p.Links) != 2 {
		t.Fatalf("ListFleetPeers() = %+v, %v; want 1 host, 2 links", p, err)
	}
	if err := s.ClearFleetPeers(); err != nil {
		t.Fatalf("ClearFleetPeers() = %v", err)
	}
	if n, _ := s.CountFleetHosts(); n != 0 {
		t.Fatalf("hosts after clear = %d, want 0", n)
	}
	if _, err := s.GetFleetRemoteTask("h1", "rt-1"); !errors.Is(err, ErrFleetNotFound) {
		t.Fatalf("remote task after clear: err = %v, want not found", err)
	}
	if open, _ := s.ListOpenFleetWatches(); len(open) != 0 {
		t.Fatalf("open watches after clear = %d, want 0", len(open))
	}
	if rows, _ := s.ListFleetAudit("h1", time.Time{}, 10); len(rows) != 1 {
		t.Fatalf("audit rows after clear = %d, want 1 (history is kept)", len(rows))
	}
}
