package config

import (
	"testing"
)

func TestConfigRegistry_EveryFieldHasReloadKind(t *testing.T) {
	for _, ck := range ConfigKeys() {
		if ck.Reload != ReloadLive && ck.Reload != ReloadRestart {
			t.Errorf("key %q has invalid Reload %q", ck.Key, ck.Reload)
		}
		if ck.Reload == "" {
			t.Errorf("key %q missing Reload", ck.Key)
		}
	}
}
