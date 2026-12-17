package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// fakeCacheDial answers one method with a canned raw result and records the
// params it was sent.
func fakeCacheDial(t *testing.T, wantMethod, rawResult string) (func(context.Context) (wsCaller, error), *any) {
	t.Helper()
	got := new(any)
	return func(context.Context) (wsCaller, error) {
		return func(_ context.Context, method string, params any, out any) error {
			if method != wantMethod {
				t.Fatalf("method = %q, want %q", method, wantMethod)
			}
			*got = params
			return json.Unmarshal([]byte(rawResult), out)
		}, nil
	}, got
}

const cacheUsageFixture = `{"roots":[
 {"name":"GOCACHE","trimmable":true,"total":{"bytes":171798691840,"files":900},"untouched7":{"bytes":0,"files":0},"untouched30":{"bytes":1073741824,"files":10},"untouched90":{"bytes":0,"files":0}},
 {"name":"GOMODCACHE","total":{"bytes":2147483648,"files":50},"untouched7":{"bytes":0,"files":0},"untouched30":{"bytes":0,"files":0},"untouched90":{"bytes":0,"files":0},"skipped":2},
 {"name":"BUN_INSTALL_CACHE_DIR","missing":true,"total":{"bytes":0,"files":0},"untouched7":{"bytes":0,"files":0},"untouched30":{"bytes":0,"files":0},"untouched90":{"bytes":0,"files":0}}
],"warn":true,"warnBytes":161061273600,"budget":64424509440}`

// TestCacheCLI_UsageOutput: sizes per root, the warning above 150 GB, and no
// paths unless --paths asked for them.
func TestCacheCLI_UsageOutput(t *testing.T) {
	dial, params := fakeCacheDial(t, "cache.usage", cacheUsageFixture)
	var out, errOut bytes.Buffer
	if code := runCacheUsage(context.Background(), dial, false, false, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if *params != nil {
		t.Fatalf("params = %v, want nil without --paths", *params)
	}
	s := out.String()
	for _, want := range []string{"GOCACHE (trimmable)", "160.0 GB", "GOMODCACHE", "2.0 GB", "BUN_INSTALL_CACHE_DIR", "none",
		"2 unreadable entries", "Warning: the Go build cache is above 150.0 GB", "60.0 GB"} {
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q:\n%s", want, s)
		}
	}
}

// TestCacheCLI_NoPathsLeak: the default output carries no filesystem path,
// and --paths asks the daemon for them.
func TestCacheCLI_NoPathsLeak(t *testing.T) {
	dial, _ := fakeCacheDial(t, "cache.usage", cacheUsageFixture)
	var out bytes.Buffer
	if code := runCacheUsage(context.Background(), dial, false, false, &out, &bytes.Buffer{}); code != 0 {
		t.Fatal(code)
	}
	if strings.Contains(out.String(), "/") || strings.Contains(out.String(), "PATH") {
		t.Fatalf("default output shows a path:\n%s", out.String())
	}
	withPaths := strings.Replace(cacheUsageFixture, `"name":"GOCACHE",`, `"name":"GOCACHE","path":"/srv/go-build",`, 1)
	dial, params := fakeCacheDial(t, "cache.usage", withPaths)
	out.Reset()
	if code := runCacheUsage(context.Background(), dial, false, true, &out, &bytes.Buffer{}); code != 0 {
		t.Fatal(code)
	}
	if p, ok := (*params).(map[string]any); !ok || p["paths"] != true {
		t.Fatalf("params = %v, want paths true", *params)
	}
	if !strings.Contains(out.String(), "/srv/go-build") {
		t.Fatalf("--paths output lacks the path:\n%s", out.String())
	}
}

// TestCacheCLI_TrimDryRunByDefault: without --yes the CLI asks for a plan
// only and says how to apply it.
func TestCacheCLI_TrimDryRunByDefault(t *testing.T) {
	dial, params := fakeCacheDial(t, "cache.trim",
		`{"budget":64424509440,"before":{"bytes":85899345920,"files":100},"after":{"bytes":64424509440,"files":75},"evict":{"bytes":21474836480,"files":25},"applied":false}`)
	var out bytes.Buffer
	if code := runCacheTrim(context.Background(), dial, nil, false, false, &out, &bytes.Buffer{}); code != 0 {
		t.Fatal(code)
	}
	p := (*params).(map[string]any)
	if p["apply"] != false {
		t.Fatalf("apply = %v, want false", p["apply"])
	}
	if _, ok := p["budgetBytes"]; ok {
		t.Fatalf("budgetBytes sent without --budget: %v", p)
	}
	s := out.String()
	if !strings.Contains(s, "would remove 20.0 GB in 25 files") || !strings.Contains(s, "--yes") {
		t.Fatalf("dry-run output:\n%s", s)
	}
}

func TestCacheCLI_TrimApplied(t *testing.T) {
	dial, params := fakeCacheDial(t, "cache.trim",
		`{"budget":1073741824,"before":{"bytes":3221225472,"files":30},"after":{"bytes":1073741824,"files":10},"evict":{"bytes":2147483648,"files":20},"applied":true}`)
	budget := int64(1 << 30)
	var out bytes.Buffer
	if code := runCacheTrim(context.Background(), dial, &budget, true, false, &out, &bytes.Buffer{}); code != 0 {
		t.Fatal(code)
	}
	p := (*params).(map[string]any)
	if p["apply"] != true || p["budgetBytes"] != budget {
		t.Fatalf("params = %v", p)
	}
	if !strings.Contains(out.String(), "Removed 2.0 GB in 20 files. The cache is now 1.0 GB.") {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestParseCacheSize(t *testing.T) {
	for in, want := range map[string]int64{"60G": 60 << 30, "60GB": 60 << 30, "60GiB": 60 << 30, "500m": 500 << 20, "1T": 1 << 40, "1024": 1024, "0": 0, "1.5G": 3 << 29} {
		got, err := parseCacheSize(in)
		if err != nil || got != want {
			t.Errorf("parseCacheSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "G", "-1G", "lots", "60X"} {
		if _, err := parseCacheSize(bad); err == nil {
			t.Errorf("parseCacheSize(%q) accepted", bad)
		}
	}
}

func TestCacheCLI_BadArgs(t *testing.T) {
	for _, args := range [][]string{nil, {"purge"}, {"usage", "--all"}, {"trim", "--budget"}, {"trim", "--budget", "lots"}} {
		if code := cmdCache(args); code != 2 {
			t.Errorf("cmdCache(%q) = %d, want 2", args, code)
		}
	}
}
