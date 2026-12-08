package runs

import (
	"context"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/connectivity"
	"github.com/spacingmind/smind/internal/runs/failure"
)

func TestConnectivity_RecoveryResumesWaitingRuns(t *testing.T) {
	e := newQueuedTestEnv(t, "")
	tr := connectivity.New()
	e.reg.SetConnectivity(tr)
	profID := profileWith(t, e.st, "wait")
	r := e.failedRun(t, "run-net-1", failedOpts{profileID: profID})

	// Network failure: mark down + enqueue held retry.
	e.reg.applyRateLimitPolicy(r, failure.Result{Kind: failure.KindNetwork, Host: "opencode.ai"})

	downs := tr.Down()
	if len(downs) != 1 || downs[0].Host != "opencode.ai" {
		t.Fatalf("downs=%+v, want opencode.ai down", downs)
	}

	items, err := e.st.ListChatQueue(r.chatID)
	if err != nil {
		t.Fatalf("ListChatQueue: %v", err)
	}
	if len(items) != 1 || items[0].NotBefore == nil {
		t.Fatalf("items=%+v, want one held retry", items)
	}
	if !items[0].NotBefore.After(time.Now()) {
		t.Fatalf("notBefore should be in future: %v", items[0].NotBefore)
	}

	// Connectivity returns: a successful probe marks the host up, and the
	// daemon's OnUp hook releases the held retry -- no manual release.
	tr.OnUp(func(s connectivity.HostState) {
		if s.Provider != "" {
			_, _ = e.reg.ReleaseNetworkRetries(s.Provider)
		}
	})
	p := connectivity.NewProber(connectivity.ProberOptions{
		Tracker: tr,
		Probe:   func(context.Context, string) error { return nil },
	})
	p.Tick(time.Now())
	if tr.IsDown("opencode.ai") {
		t.Fatal("host still down after a successful probe")
	}

	got, err := e.st.GetChatQueueItem(items[0].ID)
	if err != nil {
		t.Fatalf("GetChatQueueItem: %v", err)
	}
	if got.NotBefore != nil {
		t.Fatalf("NotBefore=%v, want nil (released)", got.NotBefore)
	}
}
