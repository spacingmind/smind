package wsapi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/plugins"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/version"
)

// helloProviderPython reports whether python3 is a regular file on the fixed
// PATH a plugin provider looks up (never the daemon's PATH).
func helloProviderPython() bool {
	if runtime.GOOS == "windows" {
		return false
	}
	for _, d := range []string{"/usr/local/bin", "/opt/homebrew/bin", "/usr/bin", "/bin"} {
		st, err := os.Stat(filepath.Join(d, "python3"))
		if err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// TestExamples_HelloProvider_ManifestValid_AndAgentAnswers loads the shipped
// provider example, installs and enables it through the real plugin RPCs, and
// (when python3 is on the fixed PATH) runs one prompt turn through
// hello-provider/echo.
func TestExamples_HelloProvider_ManifestValid_AndAgentAnswers(t *testing.T) {
	t.Cleanup(func() { providers.Default().SetPlugins(nil) })

	src, err := filepath.Abs("../../plugin-examples/hello-provider")
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(filepath.Join(src, "agent.py"))
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode()&0o111 == 0 {
			t.Fatal("agent.py is not executable")
		}
	}
	raw, err := os.ReadFile(filepath.Join(src, plugins.ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	man, err := plugins.ParseManifest(raw, version.Version)
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if man.ID != "hello-provider" {
		t.Fatalf("id = %q", man.ID)
	}
	if len(man.Contributes.Providers) != 1 || man.Contributes.Providers[0].ID != "echo" {
		t.Fatalf("providers = %+v", man.Contributes.Providers)
	}
	cmd := man.Contributes.Providers[0].ACP.Command
	if len(cmd) < 2 || cmd[0] != "python3" || cmd[1] != "-c" {
		t.Fatalf("acp.command = %#v", cmd)
	}

	e := newProcEnv(t)
	res, err := e.call("plugin.install", localRC(), map[string]any{"source": src})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := e.call("plugin.enable", localRC(), map[string]any{"id": "hello-provider", "confirm": res.(plugins.Info).Consent.Fingerprint}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	listed, err := e.call("provider.list", localRC(), nil)
	if err != nil {
		t.Fatal(err)
	}
	lb, err := json.Marshal(listed)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(lb), "hello-provider/echo") {
		t.Fatalf("provider.list missing hello-provider/echo: %s", lb)
	}
	if !helloProviderPython() {
		t.Skip("NOT VERIFIED: python3 not on fixed PATH")
	}

	out, err := e.api.Runs.StartWhenBusy(context.Background(), e.wm, e.runner, e.task.ID, 0, taskrunner.Provider("hello-provider/echo"), "say hello",
		taskrunner.PermissionSettings{}, taskrunner.ThinkingLevelUnspecified, runs.WhenBusyReject, store.ChatQueueSourceHuman, 0, 0)
	if err != nil {
		t.Fatalf("start run: %v", err)
	}
	st := e.waitRun(t, out.RunID)
	evs, _, err := e.api.Runs.History(out.RunID)
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, ev := range evs {
		if ev.Type == taskrunner.EventTypeText {
			text.WriteString(ev.Text)
		}
	}
	if st.Status != runs.StatusDone || st.StopReason != "end_turn" || !strings.Contains(text.String(), "Hello, ") || !strings.Contains(text.String(), "world!") {
		t.Fatalf("status=%s stop=%q err=%q text=%q", st.Status, st.StopReason, st.Err, text.String())
	}
}
