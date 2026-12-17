package wsapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/plugins"
)

// TestPluginBuiltins_ListsAndInstallsOverRPC: plugin.builtins lists the
// embedded pack with what the Recommended card shows (readable by a relay
// session like every other plugin read), plugin.install accepts
// builtin:engineering and records the source, plugin.list reports it, an
// update with no source re-copies from the running binary, and an unknown
// name keeps its typed error naming what this smind ships.
func TestPluginBuiltins_ListsAndInstallsOverRPC(t *testing.T) {
	h := newPluginHarness(t)

	// The list is a read, so a relay session gets it like plugin.list.
	res, err := h.call("plugin.builtins", relayRC(), nil)
	if err != nil {
		t.Fatalf("plugin.builtins: %v", err)
	}
	var bl struct {
		Builtins []plugins.BuiltinInfo `json:"builtins"`
	}
	b, _ := json.Marshal(res)
	if err := json.Unmarshal(b, &bl); err != nil {
		t.Fatalf("plugin.builtins = %s", b)
	}
	if len(bl.Builtins) != 3 || bl.Builtins[1].ID != "growth" || bl.Builtins[2].ID != "support" {
		t.Fatalf("builtins = %s", b)
	}
	e := bl.Builtins[0]
	if e.ID != "engineering" || e.Name == "" || e.Version == "" || e.Description == "" {
		t.Fatalf("builtins[0] = %+v", e)
	}
	if e.Skills < 1 || e.Commands < 1 || e.Profiles < 1 {
		t.Fatalf("builtins[0] counts = %+v", e)
	}

	// An agent connection cannot read it (not on RunScopedMethods) and is
	// refused before the handler runs.
	if runScopedSet["plugin.builtins"] {
		t.Fatal("plugin.builtins is on RunScopedMethods")
	}

	// A local human installs the embedded pack with no path at all.
	res, err = h.call("plugin.install", localRC(), map[string]any{"source": "builtin:engineering"})
	if err != nil {
		t.Fatalf("plugin.install builtin:engineering: %v", err)
	}
	in, ok := res.(plugins.Info)
	if !ok {
		t.Fatalf("plugin.install = %T", res)
	}
	if in.Source != "builtin:engineering" || in.SourceKind != "builtin" {
		t.Fatalf("source = %q (%s)", in.Source, in.SourceKind)
	}
	if in.Consent.DaemonVersion != "0.15.0" {
		t.Fatalf("daemonVersion = %q", in.Consent.DaemonVersion)
	}

	// plugin.list reports the source.
	res, err = h.call("plugin.list", relayRC(), nil)
	if err != nil {
		t.Fatalf("plugin.list: %v", err)
	}
	b, _ = json.Marshal(res)
	if !strings.Contains(string(b), `"source":"builtin:engineering"`) || !strings.Contains(string(b), `"sourceKind":"builtin"`) {
		t.Fatalf("plugin.list = %s", b)
	}

	// An update with no source re-copies from the running binary.
	res, err = h.call("plugin.update", localRC(), map[string]any{"id": "engineering", "source": ""})
	if err != nil {
		t.Fatalf("plugin.update: %v", err)
	}
	ub, _ := json.Marshal(res)
	if !strings.Contains(string(ub), `"applied":true`) {
		t.Fatalf("plugin.update = %s", ub)
	}

	// An unknown builtin keeps its typed error and names the shipped one.
	_, err = h.call("plugin.install", localRC(), map[string]any{"source": "builtin:nope"})
	var ce *rpcCodeError
	if !asRPCCode(err, &ce) || ce.RPCCode() != plugins.CodeBadSource || !strings.Contains(err.Error(), "builtin:engineering") {
		t.Fatalf("unknown builtin: %v", err)
	}
}
