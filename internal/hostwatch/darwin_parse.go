package hostwatch

import (
	"encoding/binary"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// ParseDarwinLoadavgRaw parses the raw bytes returned by Darwin's sysctl
// "vm.loadavg" (struct loadavg { uint32 ldavg[3]; [pad]; long fscale; }).
// Supports both 64-bit Darwin (24 bytes) and 32-bit Darwin (16 bytes).
func ParseDarwinLoadavgRaw(b []byte) (LoadAvg, error) {
	var fscale uint64
	switch len(b) {
	case 24:
		fscale = binary.LittleEndian.Uint64(b[16:24])
	case 16:
		fscale = uint64(binary.LittleEndian.Uint32(b[12:16]))
	default:
		return LoadAvg{}, fmt.Errorf("darwin vm.loadavg raw length = %d, want 16 or 24", len(b))
	}
	if fscale == 0 {
		return LoadAvg{}, fmt.Errorf("darwin vm.loadavg fscale is zero")
	}
	ld1 := binary.LittleEndian.Uint32(b[0:4])
	ld15 := binary.LittleEndian.Uint32(b[8:12])
	return LoadAvg{
		Load1:  float64(ld1) / float64(fscale),
		Load15: float64(ld15) / float64(fscale),
	}, nil
}

// ParseDarwinLoadavgText parses the text shape emitted by `sysctl -n vm.loadavg`,
// e.g. "{ 1.34 1.55 2.21 }".
func ParseDarwinLoadavgText(s string) (LoadAvg, error) {
	trimmed := strings.TrimSpace(s)
	trimmed = strings.TrimPrefix(trimmed, "{")
	trimmed = strings.TrimSuffix(trimmed, "}")
	fields := strings.Fields(trimmed)
	if len(fields) != 3 {
		return LoadAvg{}, fmt.Errorf("darwin vm.loadavg text %q: want 3 fields, got %d", s, len(fields))
	}
	l1, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return LoadAvg{}, fmt.Errorf("darwin vm.loadavg load1 %q: %w", fields[0], err)
	}
	if _, err := strconv.ParseFloat(fields[1], 64); err != nil {
		return LoadAvg{}, fmt.Errorf("darwin vm.loadavg load5 %q: %w", fields[1], err)
	}
	l15, err := strconv.ParseFloat(fields[2], 64)
	if err != nil {
		return LoadAvg{}, fmt.Errorf("darwin vm.loadavg load15 %q: %w", fields[2], err)
	}
	return LoadAvg{Load1: l1, Load15: l15}, nil
}

// ParseDarwinIOStat parses the output of Darwin `iostat -d -I` (cumulative
// columns `KB/t xfrs MB`) or `iostat -d` (rate columns `KB/t tps MB/s`).
func ParseDarwinIOStat(s string) ([]DiskCounter, error) {
	rawLines := strings.Split(s, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	if len(lines) < 3 {
		return nil, fmt.Errorf("darwin iostat output: want at least 3 non-empty lines, got %d", len(lines))
	}

	devices := strings.Fields(lines[0])
	headers := strings.Fields(lines[1])
	values := strings.Fields(lines[len(lines)-1])

	if len(devices) == 0 {
		return nil, fmt.Errorf("darwin iostat output: no devices in header")
	}
	if len(headers) != len(devices)*3 {
		return nil, fmt.Errorf("darwin iostat output: %d header fields for %d devices", len(headers), len(devices))
	}
	if len(values) != len(devices)*3 {
		return nil, fmt.Errorf("darwin iostat output: %d value fields for %d devices", len(values), len(devices))
	}

	out := make([]DiskCounter, 0, len(devices))
	for i, dev := range devices {
		col1 := headers[i*3+1]
		v1, err := strconv.ParseFloat(values[i*3+1], 64)
		if err != nil {
			return nil, fmt.Errorf("darwin iostat %s col1 %q: %w", dev, values[i*3+1], err)
		}
		v2, err := strconv.ParseFloat(values[i*3+2], 64)
		if err != nil {
			return nil, fmt.Errorf("darwin iostat %s col2 %q: %w", dev, values[i*3+2], err)
		}
		switch col1 {
		case "xfrs":
			out = append(out, DiskCounter{
				Device:    dev,
				Transfers: v1,
				TotalMB:   v2,
			})
		case "tps":
			out = append(out, DiskCounter{
				Device:   dev,
				HasRates: true,
				TPS:      v1,
				MBPerSec: v2,
			})
		default:
			return nil, fmt.Errorf("darwin iostat %s: unsupported column header %q", dev, col1)
		}
	}
	return out, nil
}

// BaseDiskName normalizes a Darwin block device path (e.g. "/dev/disk3s1s1" or
// "/dev/rdisk0s2") to its base disk identifier ("disk3", "disk0"). Returns ""
// when device does not name a Darwin disk.
func BaseDiskName(device string) string {
	if device == "" {
		return ""
	}
	base := filepath.Base(device)
	base = strings.TrimPrefix(base, "r")
	if !strings.HasPrefix(base, "disk") {
		return ""
	}
	rest := base[len("disk"):]
	if rest == "" {
		return ""
	}
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	if end == 0 {
		return ""
	}
	return "disk" + rest[:end]
}
