//go:build windows

package runs

import "golang.org/x/sys/windows"

// ProcessAlivePID reports whether the OS process with pid is still alive,
// using OpenProcess + GetExitCodeProcess (STILL_ACTIVE means alive).
func ProcessAlivePID(pid int) bool {
	if pid <= 0 {
		return true
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		// Access denied means the process exists; anything else means gone.
		return err == windows.ERROR_ACCESS_DENIED
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return true
	}
	return code == 259 // STILL_ACTIVE
}
