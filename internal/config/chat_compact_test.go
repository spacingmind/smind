package config

import "testing"

// TestChatCompact_AutoOffByDefault: chat.autoCompact (#1151) is a live bool
// in the reload registry and defaults to off, so compaction stays manual.
func TestChatCompact_AutoOffByDefault(t *testing.T) {
	ck, ok := LookupConfigKey("chat.autoCompact")
	if !ok {
		t.Fatal("chat.autoCompact missing from the allowlist")
	}
	if ck.Reload != ReloadLive || ck.Default != "false" || ck.Kind != kindBool {
		t.Fatalf("row = %+v, want a live bool defaulting to false", ck)
	}
	d := Default().Chat
	if d.AutoCompact {
		t.Fatal("Default().Chat.AutoCompact = true, want false")
	}
	if d.CompactKeepTurns != DefaultChatCompactKeepTurns || d.CompactBudget != DefaultChatCompactBudget {
		t.Fatalf("defaults = %+v", d)
	}
	for _, k := range []string{"chat.compactKeepTurns", "chat.compactBudget"} {
		if ck, ok := LookupConfigKey(k); !ok || ck.Reload != ReloadLive {
			t.Fatalf("%s: %+v ok=%v, want a live key", k, ck, ok)
		}
	}
}
