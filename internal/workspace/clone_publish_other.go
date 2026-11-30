//go:build !darwin && !linux

package workspace

import (
	"errors"
	"os"
)

func clonePublish(parent *os.File, from, to string) error {
	return errors.New("atomic clone publication is unsupported on this platform")
}
