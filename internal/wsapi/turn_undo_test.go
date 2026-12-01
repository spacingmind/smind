package wsapi

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/spacingmind/smind/internal/permpolicy"
)

func TestRPC_ForkRetryUndoAreHumanOnly(t *testing.T) {
	for _, m := range []string{"turn.undo", "chat.fork", "chat.forkSeed"} {
		if slices.Contains(RunScopedMethods, m) {
			t.Fatalf("%s is run-scoped", m)
		}
		if !slices.Contains(permpolicy.HumanOnlyRPCs, m) {
			t.Fatalf("%s is not human-only", m)
		}
	}
	e := newIdentEnv(t, "hang")
	h, ok := e.api.hs["turn.undo"]
	if !ok {
		t.Fatal("turn.undo is not registered")
	}
	if _, ok := e.api.hs["chat.fork"]; !ok {
		t.Fatal("chat.fork is not registered")
	}
	_, err := h(context.Background(), &requestContext{runScoped: true}, json.RawMessage(`{"runId":"nope"}`))
	ce, ok := err.(*rpcCodeError)
	if !ok || ce.code != codeForbidden {
		t.Fatalf("run-scoped turn.undo error = %v, want forbidden", err)
	}
}
