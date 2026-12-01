package config

import "testing"

func TestTailscaleConfig(t *testing.T) {
	useHome(t, "# keep\nserver:\n  port: 4648\n")
	ck, ok := LookupConfigKey("server.tailscale.enabled")
	if !ok || ck.Writable || ck.Restart || ck.LoopbackOnly || ck.Env != "" || ck.Default != "false" {
		t.Fatalf("%+v", ck)
	}
	ev, err := Effective(ck.Key)
	if err != nil || ev.Value != "false" || Default().Server.Tailscale.Enabled {
		t.Fatalf("%+v %v", ev, err)
	}
	if err := SetTailscaleEnabled(true); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil || !cfg.Server.Tailscale.Enabled {
		t.Fatalf("%+v %v", cfg.Server.Tailscale, err)
	}
	ev, err = Effective(ck.Key)
	if err != nil || ev.Value != "true" || ev.Source != "file" {
		t.Fatalf("%+v %v", ev, err)
	}
}
