package wsapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/plugins"
)

// examplePython finds python3 where a plugin process will look for it (the
// host's fixed PATH: a plugin never inherits the daemon's). Missing means the
// example cannot run on this machine: the test says so and skips, loudly.
func examplePython(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "windows" {
		for _, d := range []string{"/usr/local/bin", "/opt/homebrew/bin", "/usr/bin", "/bin"} {
			if st, err := os.Stat(filepath.Join(d, "python3")); err == nil && !st.IsDir() {
				return
			}
		}
	}
	t.Skip("SKIPPED, NOT VERIFIED: plugin-examples/hello-process needs python3 in /usr/local/bin, /opt/homebrew/bin or /usr/bin (the plugin host's fixed PATH); install Python 3 to run it")
}

// TestExamplePlugin_EndToEnd installs the shipped example through the same
// RPCs the CLI uses, against the real host: process, the RPC-backed slash
// command, the typed setting and the run.finished hook.
func TestExamplePlugin_EndToEnd(t *testing.T) {
	examplePython(t)
	e := newProcEnv(t)
	src, err := filepath.Abs("../../plugin-examples/hello-process")
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.call("plugin.install", localRC(), map[string]any{"source": src})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := e.call("plugin.enable", localRC(), map[string]any{"id": "hello-process", "confirm": res.(plugins.Info).Consent.Fingerprint}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	e.waitRunning(t, "hello-process")

	// the RPC-backed command is listed, with the rpc and no prompt text
	cmds, err := e.call("plugin.commands", relayRC(), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(cmds)
	if !strings.Contains(string(b), `"qualified":"hello-process:hello"`) || !strings.Contains(string(b), `"rpc":"echoPrompt"`) || strings.Contains(string(b), `"prompt"`) {
		t.Fatalf("plugin.commands = %s", b)
	}

	prompt := func(args string) string {
		t.Helper()
		got, err := e.pcall(relayRC(), "hello-process", "echoPrompt", map[string]any{"command": "hello-process:hello", "args": args})
		if err != nil {
			t.Fatalf("echoPrompt: %v", err)
		}
		var r struct{ Prompt string }
		if err := json.Unmarshal(got, &r); err != nil {
			t.Fatal(err)
		}
		return r.Prompt
	}
	if got := prompt("review the diff"); got != "Hello! review the diff" {
		t.Fatalf("prompt = %q", got)
	}

	// the typed setting reaches the process (a change restarts it)
	if _, err := e.call("plugin.settings.set", localRC(), map[string]any{"id": "hello-process", "values": map[string]any{"greeting": "Ahoy"}}); err != nil {
		t.Fatalf("settings: %v", err)
	}
	e.waitRunning(t, "hello-process")
	if got := prompt(""); !strings.HasPrefix(got, "Ahoy! ") {
		t.Fatalf("after the setting changed: %q", got)
	}

	// an undeclared method never reaches the script
	if _, err := e.pcall(localRC(), "hello-process", "nope", nil); err == nil {
		t.Fatal("undeclared rpc accepted")
	}

	// the run.finished hook logs
	e.api.plugins.NotifyRunFinished(plugins.RunFinishedInput{RunID: "run-42", TaskID: 7, Status: "done", Origin: "human"})
	end := time.Now().Add(10 * time.Second)
	for {
		logs, err := e.call("plugin.logs", localRC(), map[string]any{"id": "hello-process", "limit": 500})
		if err != nil {
			t.Fatal(err)
		}
		lb, _ := json.Marshal(logs)
		if strings.Contains(string(lb), "run finished: run=run-42 task=7 status=done") {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("the hook never logged; log = %s", lb)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestExamples_HelloProcess_PanelValid installs the shipped example and reads
// its panels the way a client does: both panels and the sidebar item are
// listed at ui 1, the file view and the process-backed view both come back
// validated, and a client that states no ui level is shown nothing.
func TestExamples_HelloProcess_PanelValid(t *testing.T) {
	examplePython(t)
	e := newProcEnv(t)
	src, err := filepath.Abs("../../plugin-examples/hello-process")
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.call("plugin.install", localRC(), map[string]any{"source": src})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := e.call("plugin.enable", localRC(), map[string]any{"id": "hello-process", "confirm": res.(plugins.Info).Consent.Fingerprint}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	e.waitRunning(t, "hello-process")

	marshal := func(v any) string {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	got, err := e.call("plugin.panels", relayRC(), map[string]any{"ui": 1})
	if err != nil {
		t.Fatalf("plugin.panels: %v", err)
	}
	listed := marshal(got)
	for _, want := range []string{`"plugin":"hello-process"`, `"id":"hello"`, `"id":"about"`, `"where":"task"`, `"where":"sidebar"`, `"opens":"about"`} {
		if !strings.Contains(listed, want) {
			t.Fatalf("plugin.panels lacks %s: %s", want, listed)
		}
	}

	views := map[string]string{}
	for _, panel := range []string{"about", "hello"} {
		v, err := e.call("plugin.view", relayRC(), map[string]any{"pluginId": "hello-process", "panelId": panel, "ui": 1})
		if err != nil {
			t.Fatalf("plugin.view %s: %v", panel, err)
		}
		views[panel] = marshal(v)
		if !strings.Contains(views[panel], `"view"`) || !strings.Contains(views[panel], `"type":"heading"`) {
			t.Fatalf("plugin.view %s = %s", panel, views[panel])
		}
	}
	if !strings.Contains(views["hello"], `"host":"example.com"`) {
		t.Fatalf("the openUrl action carries no host: %s", views["hello"])
	}

	got, err = e.call("plugin.panels", relayRC(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if b := marshal(got); b != `{"panels":[],"sidebar":[]}` {
		t.Fatalf("plugin.panels without ui must list nothing: %s", b)
	}
}

// TestExamples_InstallAndExercise discovers every example under plugin-examples/,
// installs and enables it against a real wsapi + plugins.Manager + host stack,
// exercises every contribution its manifest declares, then disables and removes
// it and checks that its contributions vanish.
func TestExamples_InstallAndExercise(t *testing.T) {
	root, err := filepath.Abs("../../plugin-examples")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read plugin-examples: %v", err)
	}
	var dirs []string
	for _, ent := range entries {
		if ent.IsDir() && !strings.HasPrefix(ent.Name(), ".") {
			dirs = append(dirs, ent.Name())
		}
	}
	if len(dirs) < 2 {
		t.Fatalf("expected at least 2 examples in plugin-examples/, found %d: %v", len(dirs), dirs)
	}

	// Track which contribution categories are exercised across all examples so
	// the example set together covers data-only and process contributions.
	covered := map[string]bool{}

	for _, name := range dirs {
		name := name
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(root, name)
			raw, err := os.ReadFile(filepath.Join(dir, plugins.ManifestFile))
			if err != nil {
				t.Fatalf("read manifest: %v", err)
			}
			var man plugins.Manifest
			if err := json.Unmarshal(raw, &man); err != nil {
				t.Fatalf("parse manifest: %v", err)
			}
			if man.ID == "" {
				t.Fatalf("manifest in %s has empty id", name)
			}
			if man.Process != nil && len(man.Process.Command) > 0 && man.Process.Command[0] == "python3" {
				examplePython(t)
			}

			e := newProcEnv(t)
			marshal := func(v any) string {
				t.Helper()
				b, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}

			res, err := e.call("plugin.install", localRC(), map[string]any{"source": dir})
			if err != nil {
				t.Fatalf("plugin.install %s: %v", name, err)
			}
			info := res.(plugins.Info)
			if _, err := e.call("plugin.enable", localRC(), map[string]any{"id": man.ID, "confirm": info.Consent.Fingerprint}); err != nil {
				t.Fatalf("plugin.enable %s: %v", name, err)
			}
			if man.Process != nil {
				covered["process"] = true
				e.waitRunning(t, man.ID)
			} else {
				covered["data-only"] = true
			}

			// Commands (prompt-backed and rpc-backed).
			if len(man.Contributes.Commands) > 0 {
				cmdsRaw := marshal(mustCall(t, e, "plugin.commands", relayRC(), nil))
				for _, cmd := range man.Contributes.Commands {
					qual := man.ID + ":" + cmd.Name
					if !strings.Contains(cmdsRaw, `"qualified":"`+qual+`"`) {
						t.Fatalf("plugin.commands missing %s: %s", qual, cmdsRaw)
					}
					if cmd.Prompt != "" {
						covered["command.prompt"] = true
						if !strings.Contains(cmdsRaw, `"prompt":`) {
							t.Fatalf("prompt command %s missing prompt text: %s", qual, cmdsRaw)
						}
					}
					if cmd.RPC != "" {
						covered["command.rpc"] = true
						got, err := e.pcall(relayRC(), man.ID, cmd.RPC, map[string]any{"command": qual, "args": "smoke"})
						if err != nil {
							t.Fatalf("rpc command %s (%s): %v", qual, cmd.RPC, err)
						}
						if !strings.Contains(string(got), `"prompt"`) {
							t.Fatalf("rpc command %s returned no prompt: %s", qual, got)
						}
					}
				}
			}

			// Undeclared RPC must always fail if the plugin has a process.
			if man.Process != nil && len(man.Contributes.RPC) > 0 {
				covered["rpc"] = true
				if _, err := e.pcall(localRC(), man.ID, "undeclared_example_check", nil); err == nil {
					t.Fatal("undeclared rpc unexpectedly succeeded")
				}
			}

			// Hooks (run.finished).
			for _, h := range man.Contributes.Hooks {
				if h.Event == plugins.HookRunFinished {
					covered["hook.run.finished"] = true
					e.api.plugins.NotifyRunFinished(plugins.RunFinishedInput{RunID: "ex-run-1", TaskID: 1, Status: "done", Origin: "human"})
					deadline := time.Now().Add(10 * time.Second)
					for {
						logs := marshal(mustCall(t, e, "plugin.logs", localRC(), map[string]any{"id": man.ID, "limit": 200}))
						if strings.Contains(logs, "ex-run-1") {
							break
						}
						if time.Now().After(deadline) {
							t.Fatalf("run.finished hook did not log ex-run-1: %s", logs)
						}
						time.Sleep(20 * time.Millisecond)
					}
				}
			}

			// Panels & sidebar.
			if len(man.Contributes.Panels) > 0 {
				panelsRaw := marshal(mustCall(t, e, "plugin.panels", relayRC(), map[string]any{"ui": 1}))
				for _, p := range man.Contributes.Panels {
					covered["panel."+p.Where] = true
					for _, want := range []string{`"plugin":"` + man.ID + `"`, `"id":"` + p.ID + `"`, `"where":"` + p.Where + `"`} {
						if !strings.Contains(panelsRaw, want) {
							t.Fatalf("plugin.panels missing %s: %s", want, panelsRaw)
						}
					}
					viewRaw := marshal(mustCall(t, e, "plugin.view", relayRC(), map[string]any{"pluginId": man.ID, "panelId": p.ID, "ui": 1}))
					if !strings.Contains(viewRaw, `"view"`) || !strings.Contains(viewRaw, `"ui":1`) {
						t.Fatalf("plugin.view %s/%s invalid: %s", man.ID, p.ID, viewRaw)
					}
				}
				for _, sb := range man.Contributes.Sidebar {
					covered["sidebar"] = true
					if !strings.Contains(panelsRaw, `"opens":"`+sb.Opens+`"`) {
						t.Fatalf("plugin.panels missing sidebar opens %s: %s", sb.Opens, panelsRaw)
					}
				}
			}

			// Themes.
			if len(man.Contributes.Themes) > 0 {
				covered["themes"] = true
				themesRaw := marshal(mustCall(t, e, "plugin.themes", relayRC(), nil))
				for _, th := range man.Contributes.Themes {
					if !strings.Contains(themesRaw, `"id":"`+man.ID+`:`+th.ID+`"`) && !strings.Contains(themesRaw, `"id":"`+th.ID+`"`) {
						t.Fatalf("plugin.themes missing %s: %s", th.ID, themesRaw)
					}
					if !strings.Contains(themesRaw, `"plugin":"`+man.ID+`"`) {
						t.Fatalf("plugin.themes missing plugin owner %s: %s", man.ID, themesRaw)
					}
				}
			}

			// Skills.
			if len(man.Contributes.Skills) > 0 {
				covered["skills"] = true
				skillsRaw := marshal(mustCall(t, e, "skill.list", relayRC(), nil))
				for _, sp := range man.Contributes.Skills {
					skName := filepath.Base(sp)
					want := man.ID + ":" + skName
					if !strings.Contains(skillsRaw, want) {
						t.Fatalf("skill.list missing %s: %s", want, skillsRaw)
					}
				}
			}

			// Profiles.
			if len(man.Contributes.Profiles) > 0 {
				covered["profiles"] = true
				profsRaw := marshal(mustCall(t, e, "profile.list", relayRC(), nil))
				if !strings.Contains(profsRaw, `"owner":{"plugin":"`+man.ID+`"`) && !strings.Contains(profsRaw, man.ID+":") {
					t.Fatalf("profile.list missing plugin %s profile: %s", man.ID, profsRaw)
				}
			}

			// MCP servers.
			if len(man.Contributes.McpServers) > 0 {
				covered["mcpServers"] = true
				mcpRaw := marshal(mustCall(t, e, "mcp.list", relayRC(), nil))
				for _, srv := range man.Contributes.McpServers {
					want := man.ID + ":" + srv.Name
					if !strings.Contains(mcpRaw, want) {
						t.Fatalf("mcp.list missing %s: %s", want, mcpRaw)
					}
				}
			}

			// Providers (forward-compatible for Wave D examples).
			if len(man.Contributes.Providers) > 0 {
				covered["providers"] = true
				provRaw := marshal(mustCall(t, e, "provider.list", relayRC(), nil))
				for _, pr := range man.Contributes.Providers {
					want := man.ID + "/" + pr.ID
					if !strings.Contains(provRaw, want) {
						t.Fatalf("provider.list missing %s: %s", want, provRaw)
					}
				}
			}

			// Disable -> contributions vanish.
			if _, err := e.call("plugin.disable", localRC(), map[string]any{"id": man.ID}); err != nil {
				t.Fatalf("plugin.disable %s: %v", name, err)
			}
			for _, method := range []string{"plugin.commands", "plugin.themes", "skill.list", "profile.list", "mcp.list"} {
				after := marshal(mustCall(t, e, method, relayRC(), nil))
				if strings.Contains(after, man.ID+":") {
					t.Fatalf("%s still lists %s after disable: %s", method, man.ID, after)
				}
			}
			if afterPanels := marshal(mustCall(t, e, "plugin.panels", relayRC(), map[string]any{"ui": 1})); strings.Contains(afterPanels, `"plugin":"`+man.ID+`"`) {
				t.Fatalf("plugin.panels still lists %s after disable: %s", man.ID, afterPanels)
			}

			// Remove -> clean uninstall.
			if _, err := e.call("plugin.remove", localRC(), map[string]any{"id": man.ID}); err != nil {
				t.Fatalf("plugin.remove %s: %v", name, err)
			}
		})
	}

	for _, req := range []string{"data-only", "command.prompt", "themes", "skills", "profiles", "mcpServers", "panel.palette"} {
		if !covered[req] {
			t.Errorf("plugin-examples/ does not cover contribution %q across all examples (covered=%v)", req, covered)
		}
	}
}

func mustCall(t *testing.T, e *procEnv, method string, rc *requestContext, params any) any {
	t.Helper()
	res, err := e.call(method, rc, params)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return res
}
