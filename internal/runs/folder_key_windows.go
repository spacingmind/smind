//go:build windows

package runs

// fileIdentity has no cheap equivalent here; the resolved path is the key.
func fileIdentity(string) (string, bool) { return "", false }
