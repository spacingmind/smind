// Command tierslow reads `go test -json` output on stdin and fails when a Go
// test took longer than -threshold without calling testutil.Integration (the
// integration tier, #1240). testdata/slow_baseline.txt lists the tests that
// predate the guard ("package:Test"); it only shrinks. A baseline entry that is
// now fast or marked is reported, so the file cannot rot.
//
//	go test -json ./... | go run ./scripts/tierslow
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

const marker = "tier: integration" // testutil.IntegrationMarker

type event struct {
	Action  string
	Package string
	Test    string
	Output  string
	Elapsed float64
}

// Slow returns the sorted "package:Test" keys of top-level tests slower than
// threshold seconds that never logged the integration marker.
func Slow(r io.Reader, threshold float64) ([]string, error) {
	marked := map[string]bool{}
	slow := map[string]float64{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var e event
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.Test == "" || strings.Contains(e.Test, "/") {
			continue
		}
		key := e.Package + ":" + e.Test
		switch e.Action {
		case "output":
			if strings.Contains(e.Output, marker) {
				marked[key] = true
			}
		case "pass", "fail":
			if e.Elapsed > threshold {
				slow[key] = e.Elapsed
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	var out []string
	for k := range slow {
		if !marked[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out, nil
}

func readSet(path string) (map[string]bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, l := range strings.Split(string(data), "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			set[l] = true
		}
	}
	return set, nil
}

func main() {
	threshold := flag.Float64("threshold", 1.0, "seconds")
	baseline := flag.String("baseline", "scripts/tierslow/slow_baseline.txt", "baseline of known slow unmarked tests")
	print := flag.Bool("print", false, "print the slow unmarked tests (to regenerate the baseline) and exit 0")
	flag.Parse()
	slow, err := Slow(os.Stdin, *threshold)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tierslow:", err)
		os.Exit(2)
	}
	if *print {
		for _, s := range slow {
			fmt.Println(s)
		}
		return
	}
	base, err := readSet(*baseline)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tierslow:", err)
		os.Exit(2)
	}
	bad := 0
	found := map[string]bool{}
	for _, s := range slow {
		found[s] = true
		if !base[s] {
			fmt.Printf("SLOW %s took over %.1fs without testutil.Integration(t): mark it as an integration test or make it faster\n", s, *threshold)
			bad++
		}
	}
	// A baselined test that did not show up slow is stale only when it ran;
	// with a partial run we cannot know, so stale entries are advisory.
	for b := range base {
		if !found[b] {
			fmt.Printf("note: baseline entry %s was not slow in this run\n", b)
		}
	}
	if bad > 0 {
		os.Exit(1)
	}
}
