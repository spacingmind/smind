package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPermissionsOnAskTimeout(t *testing.T) {
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	write := func(y string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(y), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := Load()
	if err != nil || cfg.Permissions.OnAskTimeout != OnAskTimeoutHold {
		t.Fatalf("default = %q, %v; want hold", cfg.Permissions.OnAskTimeout, err)
	}
	write("permissions:\n  onAskTimeout: deny\n")
	if cfg, err = Load(); err != nil || cfg.Permissions.OnAskTimeout != OnAskTimeoutDeny {
		t.Fatalf("deny = %q, %v", cfg.Permissions.OnAskTimeout, err)
	}
	write("permissions:\n  onAskTimeout: allow\n")
	if _, err = Load(); err == nil {
		t.Fatal("an unknown onAskTimeout must be refused")
	}
	if ck, ok := LookupConfigKey("permissions.onAskTimeout"); !ok || ck.Reload != ReloadLive || ck.Default != "hold" {
		t.Fatalf("row = %+v ok=%v", ck, ok)
	}
}
