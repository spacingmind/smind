//go:build windows

package workspace

import (
	"context"
	"errors"
	"io"
	"os"
)

func runClone(context.Context, *os.File, []string, []string, io.Writer) error {
	return errors.New("anchored clone is unsupported on this platform")
}
func cloneDefaultBranch(context.Context, *os.File, []string) (string, error) {
	return "", errors.New("unsupported platform")
}
