//go:build !windows

package runs

import (
	"fmt"
	"os"
	"syscall"
)

// fileIdentity is "dev:ino" of path.
func fileIdentity(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%d:%d", st.Dev, st.Ino), true
}
