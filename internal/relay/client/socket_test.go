package client

import (
	"crypto/tls"
	"strings"
	"testing"
)

func TestSocketClientKeepsTheURLPort(t *testing.T) {
	c := newWebClient("127.0.0.1:7401", &tls.Config{})
	if c.httpBase != "https://127.0.0.1:7401" || c.wsBase != "wss://127.0.0.1:7401" {
		t.Fatalf("socket client = %s %s, want port 7401", c.httpBase, c.wsBase)
	}
	if strings.Contains(c.httpBase, ":7402") || strings.Contains(c.wsBase, ":444") || strings.Contains(c.httpBase, ":444") {
		t.Fatalf("socket client derived another port: %s %s", c.httpBase, c.wsBase)
	}
}
