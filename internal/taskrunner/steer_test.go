package taskrunner

import (
	"context"
	"sync"
	"testing"
	"time"

	claudecode "github.com/spacingmind/claude-agent-sdk-go"
)

// serialClaude counts overlapping stdin writes. Query and
// SetPermissionModeEffective both call enter.
type serialClaude struct {
	mu         sync.Mutex
	depth      int
	overlapped bool
}

func (s *serialClaude) enter() {
	s.mu.Lock()
	s.depth++
	if s.depth > 1 {
		s.overlapped = true
	}
	s.mu.Unlock()
	time.Sleep(40 * time.Millisecond)
	s.mu.Lock()
	s.depth--
	s.mu.Unlock()
}

func (s *serialClaude) Prompt(context.Context, string, chan<- claudecode.Message) (claudecode.ResultMessage, error) {
	return claudecode.ResultMessage{}, nil
}
func (s *serialClaude) PromptBlocks(context.Context, []claudecode.PromptBlock, chan<- claudecode.Message) (claudecode.ResultMessage, error) {
	return claudecode.ResultMessage{}, nil
}
func (s *serialClaude) SetPermissionModeEffective(context.Context, string) (string, error) {
	s.enter()
	return "plan", nil
}
func (s *serialClaude) SetModel(context.Context, *string) error { return nil }
func (s *serialClaude) Close() error                            { return nil }
func (s *serialClaude) Query(context.Context, string) error {
	s.enter()
	return nil
}

func TestClaudeStdinWritesAreSerialized(t *testing.T) {
	r := New(nil)
	stub := &serialClaude{}
	r.trackClaudeClient(7, stub)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := r.SetPermissionMode(context.Background(), 7, ProviderClaudeNative, "plan"); err != nil {
			t.Errorf("SetPermissionMode: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		if _, err := r.Steer(context.Background(), 7, ProviderClaudeNative, "nudge"); err != nil {
			t.Errorf("Steer: %v", err)
		}
	}()
	wg.Wait()
	if stub.overlapped {
		t.Fatal("Query and SetPermissionModeEffective overlapped")
	}
}
