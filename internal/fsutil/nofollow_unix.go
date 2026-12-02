//go:build !windows

package fsutil

import "syscall"

// OpenNoFollow prevents opening a symlink on platforms that support it.
const OpenNoFollow = syscall.O_NOFOLLOW
