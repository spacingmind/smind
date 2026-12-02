package taskrunner

import (
	"context"
	"testing"
	"time"
)

func TestClaudeSession_CloseNotBlockedByControlCall(t *testing.T) {
	r := New(nil)
	client := &blockingClaudeModeClient{
		entered:   make(chan struct{}),
		release:   make(chan struct{}),
		effective: ClaudeModeDefault,
	}
	release := client.release
	defer func() {
		if release != nil {
			close(release)
		}
	}()
	r.trackClaudeClient(13, client)

	errCh := make(chan error, 1)
	go func() {
		errCh <- r.SetPermissionMode(context.Background(), 13, ProviderClaudeNative, ClaudeModeDefault)
	}()
	select {
	case <-client.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("SetPermissionMode() did not enter the control call")
	}

	done := make(chan struct{})
	go func() {
		r.untrackClaudeClient(13)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("untrackClaudeClient() blocked on the control call")
	}

	// Release only after teardown has completed, then wait for the call to finish.
	close(release)
	release = nil
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("SetPermissionMode() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SetPermissionMode() blocked after release")
	}
}
