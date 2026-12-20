// Command lintratchet checks golangci-lint findings against a baseline that
// only shrinks (issue #1416). It reads golangci-lint's JSON report on stdin.
//
//	golangci-lint run --output.json.path=stdout ./... | go run ./scripts/lintratchet -baseline .golangci-baseline.txt
//
// A finding is keyed by file, linter and message, without the line number, so
// an edit above it does not churn the baseline; the same key may repeat, and
// the baseline keeps the count. The check fails on any finding beyond the
// baseline's count for its key (a new finding) and on any baseline entry with
// fewer findings than listed (a fixed finding still listed: shrink the file
// with -update). -update rewrites the baseline from the report.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

// report is the part of golangci-lint's JSON output the ratchet reads.
type report struct {
	Issues []struct {
		FromLinter string `json:"FromLinter"`
		Text       string `json:"Text"`
		Pos        struct {
			Filename string `json:"Filename"`
			Line     int    `json:"Line"`
		} `json:"Pos"`
	} `json:"Issues"`
}

// finding is one report entry: Key for the baseline, Where for the reader.
type finding struct {
	Key   string
	Where string
}

func main() {
	baseline := flag.String("baseline", ".golangci-baseline.txt", "baseline file")
	update := flag.Bool("update", false, "rewrite the baseline from the report")
	flag.Parse()
	code, err := run(os.Stdin, os.Stdout, *baseline, *update)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lintratchet:", err)
	}
	os.Exit(code)
}

func run(in io.Reader, out io.Writer, baselinePath string, update bool) (int, error) {
	found, err := parseReport(in)
	if err != nil {
		return 2, err
	}
	if update {
		if err := os.WriteFile(baselinePath, []byte(formatBaseline(found)), 0o644); err != nil {
			return 2, err
		}
		fmt.Fprintf(out, "lintratchet: wrote %d findings to %s\n", len(found), baselinePath)
		return 0, nil
	}
	f, err := os.Open(baselinePath)
	if err != nil {
		return 2, err
	}
	defer f.Close()
	base, err := parseBaseline(f)
	if err != nil {
		return 2, err
	}
	added, fixed := compare(base, found)
	for _, a := range added {
		fmt.Fprintf(out, "new finding: %s: %s\n", a.Where, a.Key)
	}
	for _, k := range fixed {
		fmt.Fprintf(out, "fixed but still in the baseline: %s\n", k)
	}
	if len(added) > 0 || len(fixed) > 0 {
		fmt.Fprintf(out, "lintratchet: %d new, %d fixed-but-listed. Fix the new findings; after a fix, run `task lint:go:baseline` to shrink %s.\n", len(added), len(fixed), baselinePath)
		return 1, nil
	}
	fmt.Fprintf(out, "lintratchet: no new findings (%d baselined)\n", len(found))
	return 0, nil
}

func parseReport(in io.Reader) ([]finding, error) {
	var r report
	if err := json.NewDecoder(in).Decode(&r); err != nil {
		return nil, fmt.Errorf("read golangci-lint JSON: %w", err)
	}
	out := make([]finding, 0, len(r.Issues))
	for _, i := range r.Issues {
		key := keyOf(i.Pos.Filename, i.FromLinter, i.Text)
		out = append(out, finding{Key: key, Where: i.Pos.Filename + ":" + strconv.Itoa(i.Pos.Line)})
	}
	return out, nil
}

// keyOf is one baseline line's key; a newline in a message would split it.
func keyOf(file, linter, text string) string {
	text = strings.ReplaceAll(text, "\n", " ")
	return file + "\t" + linter + "\t" + text
}

// formatBaseline is "<count>\t<key>" per key, sorted, so a diff of the
// baseline reads as the findings that changed.
func formatBaseline(found []finding) string {
	counts := map[string]int{}
	for _, f := range found {
		counts[f.Key]++
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# golangci-lint baseline (issue #1416): count, file, linter, message. It only shrinks; see scripts/lintratchet.\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%d\t%s\n", counts[k], k)
	}
	return b.String()
}

func parseBaseline(in io.Reader) (map[string]int, error) {
	out := map[string]int{}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	line := 0
	for sc.Scan() {
		line++
		s := sc.Text()
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		n, key, ok := strings.Cut(s, "\t")
		count, err := strconv.Atoi(n)
		if !ok || err != nil || count < 1 {
			return nil, fmt.Errorf("baseline line %d: want <count>\\t<file>\\t<linter>\\t<message>", line)
		}
		out[key] += count
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 && line == 0 {
		return nil, errors.New("baseline is empty")
	}
	return out, nil
}

// compare returns the findings beyond the baseline's count for their key, and
// the baseline keys with fewer findings than listed.
func compare(base map[string]int, found []finding) (added []finding, fixed []string) {
	seen := map[string]int{}
	for _, f := range found {
		seen[f.Key]++
		if seen[f.Key] > base[f.Key] {
			added = append(added, f)
		}
	}
	for k, n := range base {
		if seen[k] < n {
			fixed = append(fixed, k)
		}
	}
	sort.Strings(fixed)
	return added, fixed
}
