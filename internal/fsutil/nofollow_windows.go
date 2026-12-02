//go:build windows

package fsutil

// OpenNoFollow is zero on Windows; callers must check links with IsLink.
const OpenNoFollow = 0
