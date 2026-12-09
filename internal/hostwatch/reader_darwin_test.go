//go:build darwin

package hostwatch

import (
	"context"
	"path/filepath"
	"testing"
)

func TestDarwinPlatformSource_Smoke(t *testing.T) {
	tmp := t.TempDir()
	// Include one existing directory and one not-yet-created nested directory
	// to verify ancestor fallback without ever touching ~/.smind.
	roots := DefaultRoots(filepath.Join(tmp, "worktrees", "nested"), tmp, tmp)
	src := NewPlatformSource(roots)

	s, err := src.Sample(context.Background())
	if err != nil {
		t.Fatalf("Darwin Sample returned error: %v", err)
	}
	if s.Status != StatusOK {
		t.Fatalf("s.Status = %q, want %q", s.Status, StatusOK)
	}
	if s.LogicalCPU <= 0 {
		t.Fatalf("s.LogicalCPU = %d, want > 0", s.LogicalCPU)
	}
	if s.Load1 == nil || s.Load15 == nil || *s.Load1 < 0 || *s.Load15 < 0 {
		t.Fatalf("unexpected load values: load1=%v load15=%v", s.Load1, s.Load15)
	}
	if len(s.Volumes) != 3 {
		t.Fatalf("s.Volumes len = %d, want 3", len(s.Volumes))
	}
	for _, v := range s.Volumes {
		if v.Status != StatusOK || v.FreeBytes == nil || v.TotalBytes == nil || *v.TotalBytes == 0 {
			t.Fatalf("darwin volume %s incomplete: %+v", v.Role, v)
		}
	}
}
