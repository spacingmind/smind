//go:build darwin

package hostwatch

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"golang.org/x/sys/unix"
)

const darwinIOStatTimeout = 2 * time.Second

type darwinReader struct{}

func newPlatformReader() Reader {
	return darwinReader{}
}

func (darwinReader) ReadLoadAvg(context.Context) (LoadAvg, bool, error) {
	raw, err := unix.SysctlRaw("vm.loadavg")
	if err != nil {
		return LoadAvg{}, false, nil
	}
	la, err := ParseDarwinLoadavgRaw(raw)
	if err != nil {
		return LoadAvg{}, false, nil
	}
	return la, true, nil
}

func (darwinReader) ReadLogicalCPU(context.Context) (int, error) {
	if n, err := unix.SysctlUint32("hw.logicalcpu"); err == nil && n > 0 {
		return int(n), nil
	}
	return runtime.NumCPU(), nil
}

func (darwinReader) ReadDiskCounters(ctx context.Context) ([]DiskCounter, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmdCtx, cancel := context.WithTimeout(ctx, darwinIOStatTimeout)
	defer cancel()

	out, err := exec.CommandContext(cmdCtx, "iostat", "-d", "-I", "-n", "64").Output()
	if err != nil {
		return nil, false, nil
	}
	counters, err := ParseDarwinIOStat(string(out))
	if err != nil || len(counters) == 0 {
		return nil, false, nil
	}
	return counters, true, nil
}

func (darwinReader) ReadVolumeStat(_ context.Context, path string) (VolumeStat, bool, error) {
	target := nearestExistingDir(path)
	if target == "" {
		return VolumeStat{}, false, nil
	}
	var st unix.Statfs_t
	if err := unix.Statfs(target, &st); err != nil {
		return VolumeStat{}, false, nil
	}
	bsize := uint64(st.Bsize)
	return VolumeStat{
		MountPoint: unix.ByteSliceToString(st.Mntonname[:]),
		Device:     unix.ByteSliceToString(st.Mntfromname[:]),
		FreeBytes:  st.Bavail * bsize,
		TotalBytes: st.Blocks * bsize,
	}, true, nil
}

// nearestExistingDir walks up from path until it finds an existing path so
// statfs still reports free space for a root directory that has not been
// created yet.
func nearestExistingDir(path string) string {
	if path == "" {
		return ""
	}
	cur := filepath.Clean(path)
	for {
		if _, err := os.Stat(cur); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}
