//go:build linux

package workspace

import (
	"golang.org/x/sys/unix"
	"os"
)

func clonePublish(parent *os.File, from, to string) error {
	return unix.Renameat2(int(parent.Fd()), from, int(parent.Fd()), to, unix.RENAME_NOREPLACE)
}
