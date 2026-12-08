package failure

import "testing"

func TestFailureKind_NetworkErrorsClassified(t *testing.T) {
	// DNS/TLS/refused/timeout fixtures per provider-shaped error string.
	cases := []struct {
		name     string
		provider string
		vendor   string
		err      string
		host     string
	}{
		{"dns_enotfound", "opencode-go", "generic", "Can't reach opencode.ai … getaddrinfo ENOTFOUND opencode.ai", "opencode.ai"},
		{"dns_lookup", "claude-native", "anthropic", "Post \"https://api.anthropic.com/v1/messages\": dial tcp: lookup api.anthropic.com: no such host", "api.anthropic.com"},
		{"tls_cert_expired", "codex-native", "openai", "Get \"https://api.openai.com/v1/models\": x509: certificate has expired or is not yet valid: CERT_HAS_EXPIRED", "api.openai.com"},
		{"connection_refused", "glm", "zai", "dial tcp 203.0.113.10:443: connect: connection refused", "203.0.113.10"},
		{"timeout", "kimi", "generic", "Post \"https://api.moonshot.cn/v1/chat/completions\": dial tcp 1.2.3.4:443: i/o timeout", "1.2.3.4"},
		{"client_timeout", "opencode-go", "generic", "Post \"https://opencode.ai/zen/v1/responses\": context deadline exceeded (Client.Timeout exceeded while awaiting headers)", "opencode.ai"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := Classify(Input{Provider: c.provider, Vendor: c.vendor, Err: c.err}, at(2026, 10, 22, 15, 0, 0))
			if r.Kind != KindNetwork {
				t.Fatalf("kind = %q, want %q (result=%+v)", r.Kind, KindNetwork, r)
			}
			if c.host != "" && r.Host != c.host {
				t.Fatalf("host = %q, want %q", r.Host, c.host)
			}
		})
	}
}

func TestClassify_NetworkDoesNotSwallowPlanLimit(t *testing.T) {
	// A plan-limit error that happens to mention a host in text should remain a plan limit.
	r := Classify(Input{Provider: "glm", Vendor: "zai", Err: glmText}, at(2026, 10, 22, 15, 10, 0))
	if r.Kind != KindPlanWindowExhausted {
		t.Fatalf("kind = %q, want %q", r.Kind, KindPlanWindowExhausted)
	}
}
