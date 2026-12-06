package main

import (
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/server"
)

func TestParseServeDrainArgs(t *testing.T) {
	if _, ok, err := parseServeDrainArgs([]string{"--port", "1234"}); err != nil || ok {
		t.Fatalf("parseServeDrainArgs(--port) = ok:%v err:%v, want false, nil", ok, err)
	}
	if d, ok, err := parseServeDrainArgs([]string{"--drain"}); err != nil || !ok || d != server.DefaultDrainTimeout {
		t.Fatalf("parseServeDrainArgs(--drain) = %v, %v, %v", d, ok, err)
	}
	if d, ok, err := parseServeDrainArgs([]string{"--drain", "--timeout", "30s"}); err != nil || !ok || d != 30*time.Second {
		t.Fatalf("parseServeDrainArgs(--drain --timeout 30s) = %v, %v, %v", d, ok, err)
	}
	if d, ok, err := parseServeDrainArgs([]string{"--drain", "--timeout=45s"}); err != nil || !ok || d != 45*time.Second {
		t.Fatalf("parseServeDrainArgs(--drain --timeout=45s) = %v, %v, %v", d, ok, err)
	}
	if _, _, err := parseServeDrainArgs([]string{"--drain", "--timeout", "bad"}); err == nil {
		t.Fatalf("parseServeDrainArgs(bad timeout) = nil, want error")
	}
}
