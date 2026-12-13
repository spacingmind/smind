package config

import (
	"path/filepath"
	"testing"
)

func TestInstanceID_FileAndEnv(t *testing.T) {
	t.Setenv(EnvInstanceID, "")
	cfg, err := loadRelayYAML(t, "instance:\n  id: vm-file\n")
	if err != nil || cfg.Instance.ID != "vm-file" {
		t.Fatalf("instance.id from file = %q, %v; want vm-file", cfg.Instance.ID, err)
	}

	t.Setenv(EnvInstanceID, " vm-env ")
	cfg, err = loadRelayYAML(t, "instance:\n  id: vm-file\n")
	if err != nil || cfg.Instance.ID != "vm-env" {
		t.Fatalf("instance.id with %s set = %q, %v; want vm-env", EnvInstanceID, cfg.Instance.ID, err)
	}

	cfg, err = LoadFile(filepath.Join(t.TempDir(), "absent.yaml"))
	if err != nil || cfg.Instance.ID != "vm-env" {
		t.Fatalf("instance.id with no file = %q, %v; want vm-env", cfg.Instance.ID, err)
	}
}

func TestInstanceID_DefaultEmpty(t *testing.T) {
	if id := Default().Instance.ID; id != "" {
		t.Fatalf("Default().Instance.ID = %q, want empty", id)
	}
}
