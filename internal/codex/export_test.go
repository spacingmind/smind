package codex

import "testing"

// NewTestClientForTest exposes newTestClient to external codex_test tests.
func NewTestClientForTest(t *testing.T, scenario string, opts ...Option) (*Client, string) {
	return newTestClient(t, scenario, opts...)
}

// FakeAgentPathForTest exposes the compiled fakeagent binary path to external tests.
func FakeAgentPathForTest() string {
	return fakeAgentPath
}
