//go:build !unix

package memscope

// MaybeExec never handles anything off Unix: caps are Linux-only, so no
// launcher is ever started.
func MaybeExec() (handled bool, err error) { return false, nil }
