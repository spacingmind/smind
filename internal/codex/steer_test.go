package codex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func waitForActiveTurn(t *testing.T, c *Client, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c.mu.Lock()
		got := c.activeTurn
		c.mu.Unlock()
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("activeTurn = %q, want %q", got, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func startHangTurn(t *testing.T) (*Client, string, context.CancelFunc) {
	t.Helper()
	c, cwd := newTestClient(t, "hang")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	threadID, err := c.NewSession(ctx, cwd)
	if err != nil {
		cancel()
		t.Fatalf("NewSession: %v", err)
	}
	updates := make(chan Update, 8)
	go func() {
		for range updates {
		}
	}()
	go func() {
		_, _ = c.Prompt(ctx, threadID, "hi", updates)
	}()
	waitForActiveTurn(t, c, "fake-turn-1")
	return c, cwd, cancel
}

func TestCodex_TurnIDTrackedFromTurnStart(t *testing.T) {
	_, _, cancel := startHangTurn(t)
	defer cancel()
}

func TestCodex_TurnSteerUsesActiveTurnID(t *testing.T) {
	c, cwd, cancel := startHangTurn(t)
	defer cancel()

	turnID, err := c.Steer(context.Background(), "nudge")
	if err != nil {
		t.Fatalf("Steer: %v", err)
	}
	if turnID != "fake-turn-1" {
		t.Fatalf("turn id = %q, want fake-turn-1", turnID)
	}
	raw, err := os.ReadFile(filepath.Join(cwd, "steer-params"))
	if err != nil {
		t.Fatal(err)
	}
	var params struct {
		ExpectedTurnID string `json:"expectedTurnId"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		t.Fatal(err)
	}
	if params.ExpectedTurnID != "fake-turn-1" {
		t.Fatalf("expectedTurnId = %q, body %s", params.ExpectedTurnID, raw)
	}
}
