package runs

import (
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

	// Connectivity returns: release held retries for the provider.
	tr.MarkUp("opencode.ai")
	n, err := e.reg.ReleaseNetworkRetries(string(r.provider))
	if err != nil {
		t.Fatalf("ReleaseNetworkRetries: %v", err)
	}
	if n != 1 {
		t.Fatalf("released=%d, want 1", n)
	}

	got, err := e.st.GetChatQueueItem(items[0].ID)
	if err != nil {
		t.Fatalf("GetChatQueueItem: %v", err)
	}
	if got.NotBefore != nil {
		t.Fatalf("NotBefore=%v, want nil (released)", got.NotBefore)
	}
}
