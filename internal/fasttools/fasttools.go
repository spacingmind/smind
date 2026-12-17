// Package fasttools is the bundled fast tools (#1296): tools an agent can call
// in place of many single-file turns. Stage 1 is read-only. A batched search
// (text, regex, glob and read-only git queries, up to MaxQueries per call),
// symbol outlines and targeted line slices. Every path is scoped to one
// worktree root (symlinks resolved, nothing outside it) and passed to a
// caller-supplied Check, which is where smind's permission policy decides
// whether the path may be read. All output is capped.
//
// Stage 1 only reads: it never writes a file, and the git queries it runs are
// a fixed list of read-only subcommands built with gitsafe.StrippedArgs. Stage
// 2 (#1653, check.go) runs check commands, each one only after a
// caller-supplied command check allows it, and stage 3 (#1654, edit.go)
// applies exact replacements across files as one change, each path allowed
// by a caller-supplied edit check first.
package fasttools

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/fsutil"
	"github.com/spacingmind/smind/internal/gitsafe"
)

// The caps. They bound one call, whatever the agent asks for.
const (
	// MaxQueries is the most queries, outline paths or slices in one call.
	MaxQueries = 20
	// MaxMatchesPerQuery caps the matches (or file names) one query returns.
	MaxMatchesPerQuery = 100
	// MaxBytesPerQuery caps the text one query returns.
	MaxBytesPerQuery = 16 << 10
	// MaxTotalBytes caps the text one call returns across its queries.
	MaxTotalBytes = 64 << 10
	// MaxFileBytes: larger files are skipped by a search and refused by an
	// outline or a slice.
	MaxFileBytes = 2 << 20
	// MaxSliceLines caps the lines of one slice.
	MaxSliceLines = 400
	// MaxOutlineEntries caps the entries of one outline.
	MaxOutlineEntries = 400
	// MaxFilesScanned caps the files one text, regex or glob query visits.
	MaxFilesScanned = 50000
	// MaxLineBytes cuts a long matched line.
	MaxLineBytes = 300
	// GitTimeout bounds one git query.
	GitTimeout = 20 * time.Second
)

// skipDirs are never walked: git's own data and installed dependency trees.
var skipDirs = map[string]bool{".git": true, "node_modules": true}

// ErrOutside is returned for a path that is not inside the root.
var ErrOutside = errors.New("path is outside the worktree")

// Tools runs the fast tools against one root.
type Tools struct {
	root  string
	check func(abs string) error
	git   func(ctx context.Context, dir string, args ...string) ([]byte, error)
	// cmdCheck decides whether fast_check may run a command (#1653); nil
	// refuses every command.
	cmdCheck func(command string) error
	// editCheck decides whether fast_edit may write a file (#1654); nil
	// refuses every edit.
	editCheck func(abs string) error
}

// New returns Tools scoped to root (resolved, must be a directory). check is
// called with the resolved absolute path of every file a call reads; an error
// refuses that path. Nil check allows every path inside the root.
func New(root string, check func(abs string) error) (*Tools, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(real)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("fast tools: %s is not a directory", root)
	}
	return &Tools{root: filepath.Clean(real), check: check, git: runGit}, nil
}

// Root is the resolved root.
func (t *Tools) Root() string { return t.root }

// within reports whether abs is the root or under it.
func (t *Tools) within(abs string) bool {
	if abs == t.root {
		return true
	}
	return strings.HasPrefix(abs, t.root+string(filepath.Separator))
}

// resolve turns a path given by the agent (relative to the root, or absolute)
// into a resolved absolute path inside the root, checked by the policy.
func (t *Tools) resolve(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		p = "."
	}
	var abs string
	if filepath.IsAbs(p) {
		abs = filepath.Clean(p)
	} else {
		abs = filepath.Join(t.root, filepath.FromSlash(p))
	}
	if !t.within(abs) {
		return "", ErrOutside
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	if !t.within(real) {
		return "", ErrOutside
	}
	if err := t.allow(real); err != nil {
		return "", err
	}
	return real, nil
}

func (t *Tools) allow(abs string) error {
	if t.check == nil {
		return nil
	}
	return t.check(abs)
}

// rel is abs relative to the root, with forward slashes.
func (t *Tools) rel(abs string) string {
	r, err := filepath.Rel(t.root, abs)
	if err != nil {
		return abs
	}
	return filepath.ToSlash(r)
}

// Query is one search. Kind is text (a literal), regex (RE2), glob (file
// names) or git (a read-only git command: Args, starting with the
// subcommand). Path narrows the search to a directory or a file, Glob filters
// the files a text or regex query reads.
type Query struct {
	Kind       string   `json:"kind"`
	Pattern    string   `json:"pattern,omitempty"`
	Path       string   `json:"path,omitempty"`
	Glob       string   `json:"glob,omitempty"`
	IgnoreCase bool     `json:"ignoreCase,omitempty"`
	Args       []string `json:"args,omitempty"`
}

// Match is one matched line.
type Match struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// Result is one query's answer. Error is set when the query itself failed;
// the other queries of the call still run.
type Result struct {
	Kind      string   `json:"kind"`
	Pattern   string   `json:"pattern,omitempty"`
	Matches   []Match  `json:"matches,omitempty"`
	Files     []string `json:"files,omitempty"`
	Output    string   `json:"output,omitempty"`
	Skipped   int      `json:"skipped,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// budget tracks the bytes a call may still return.
type budget struct{ left int }

func (b *budget) take(n int) bool {
	if n > b.left {
		return false
	}
	b.left -= n
	return true
}

// Search runs up to MaxQueries queries and returns one Result per query, in
// order.
func (t *Tools) Search(ctx context.Context, qs []Query) ([]Result, error) {
	if len(qs) == 0 {
		return nil, errors.New("fast_search: at least one query is required")
	}
	if len(qs) > MaxQueries {
		return nil, fmt.Errorf("fast_search: at most %d queries per call, got %d", MaxQueries, len(qs))
	}
	b := &budget{left: MaxTotalBytes}
	out := make([]Result, 0, len(qs))
	for _, q := range qs {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		r := Result{Kind: q.Kind, Pattern: q.Pattern}
		var err error
		switch q.Kind {
		case "text", "regex":
			err = t.grep(ctx, q, &r, b)
		case "glob":
			err = t.glob(ctx, q, &r, b)
		case "git":
			err = t.gitQuery(ctx, q, &r, b)
		default:
			err = fmt.Errorf("unknown kind %q (want text, regex, glob or git)", q.Kind)
		}
		if err != nil {
			r.Error = err.Error()
		}
		out = append(out, r)
	}
	return out, nil
}

// walk visits the regular files under base (a resolved path inside the root),
// skipping skipDirs, files the policy refuses (counted in skipped) and
// symlinks that leave the root. fn returns false to stop.
func (t *Tools) walk(ctx context.Context, base string, fn func(abs, rel string) bool) (skipped int, truncated bool, err error) {
	fi, err := os.Stat(base)
	if err != nil {
		return 0, false, err
	}
	if !fi.IsDir() {
		fn(base, t.rel(base))
		return 0, false, nil
	}
	visited := 0
	stop := errors.New("stop")
	err = filepath.WalkDir(base, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			if p != base && skipDirs[d.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		abs := p
		if fsutil.IsLink(d.Type()) {
			real, rerr := filepath.EvalSymlinks(p)
			if rerr != nil || !t.within(real) {
				return nil
			}
			st, serr := os.Stat(real)
			if serr != nil || !st.Mode().IsRegular() {
				return nil
			}
			abs = real
		} else if !d.Type().IsRegular() {
			return nil
		}
		visited++
		if visited > MaxFilesScanned {
			truncated = true
			return stop
		}
		if t.allow(abs) != nil {
			skipped++
			return nil
		}
		if !fn(abs, t.rel(p)) {
			truncated = true
			return stop
		}
		return nil
	})
	if errors.Is(err, stop) {
		err = nil
	}
	return skipped, truncated, err
}

func (t *Tools) grep(ctx context.Context, q Query, r *Result, b *budget) error {
	if q.Pattern == "" {
		return errors.New("pattern is required")
	}
	var re *regexp.Regexp
	if q.Kind == "regex" {
		expr := q.Pattern
		if q.IgnoreCase {
			expr = "(?i)" + expr
		}
		var err error
		if re, err = regexp.Compile(expr); err != nil {
			return fmt.Errorf("bad regex: %w", err)
		}
	}
	needle := q.Pattern
	if q.IgnoreCase {
		needle = strings.ToLower(needle)
	}
	var filter *regexp.Regexp
	if q.Glob != "" {
		var err error
		if filter, err = globRegexp(q.Glob); err != nil {
			return err
		}
	}
	base, err := t.resolve(q.Path)
	if err != nil {
		return err
	}
	used := 0
	skipped, truncated, err := t.walk(ctx, base, func(abs, rel string) bool {
		if filter != nil && !globMatch(filter, q.Glob, rel) {
			return true
		}
		data, ok := readText(abs)
		if !ok {
			return true
		}
		line := 0
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 0, 64<<10), MaxFileBytes)
		for sc.Scan() {
			line++
			text := sc.Text()
			var hit bool
			if re != nil {
				hit = re.MatchString(text)
			} else if q.IgnoreCase {
				hit = strings.Contains(strings.ToLower(text), needle)
			} else {
				hit = strings.Contains(text, needle)
			}
			if !hit {
				continue
			}
			m := Match{Path: rel, Line: line, Text: cut(text, MaxLineBytes)}
			n := len(m.Path) + len(m.Text) + 16
			if len(r.Matches) >= MaxMatchesPerQuery || used+n > MaxBytesPerQuery || !b.take(n) {
				r.Truncated = true
				return false
			}
			used += n
			r.Matches = append(r.Matches, m)
		}
		return true
	})
	r.Skipped = skipped
	r.Truncated = r.Truncated || truncated
	return err
}

func (t *Tools) glob(ctx context.Context, q Query, r *Result, b *budget) error {
	if q.Pattern == "" {
		return errors.New("pattern is required")
	}
	re, err := globRegexp(q.Pattern)
	if err != nil {
		return err
	}
	base, err := t.resolve(q.Path)
	if err != nil {
		return err
	}
	used := 0
	skipped, truncated, err := t.walk(ctx, base, func(abs, rel string) bool {
		if !globMatch(re, q.Pattern, rel) {
			return true
		}
		n := len(rel) + 4
		if len(r.Files) >= MaxMatchesPerQuery || used+n > MaxBytesPerQuery || !b.take(n) {
			r.Truncated = true
			return false
		}
		used += n
		r.Files = append(r.Files, rel)
		return true
	})
	sort.Strings(r.Files)
	r.Skipped = skipped
	r.Truncated = r.Truncated || truncated
	return err
}

// readText reads a regular file for a search: false for one too large or
// binary (a NUL in its first 8000 bytes).
func readText(abs string) ([]byte, bool) {
	fi, err := os.Stat(abs)
	if err != nil || fi.Size() > MaxFileBytes {
		return nil, false
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, false
	}
	head := data
	if len(head) > 8000 {
		head = head[:8000]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return nil, false
	}
	return data, true
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// globRegexp compiles a glob: * and ? stay within one path segment, ** spans
// segments, {a,b} is an alternative. A pattern without a slash matches the
// file's base name.
func globRegexp(pattern string) (*regexp.Regexp, error) {
	var sb strings.Builder
	sb.WriteString("^")
	depth := 0
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				i++
				if i+1 < len(pattern) && pattern[i+1] == '/' {
					i++
					sb.WriteString("(?:.*/)?")
				} else {
					sb.WriteString(".*")
				}
			} else {
				sb.WriteString("[^/]*")
			}
		case '?':
			sb.WriteString("[^/]")
		case '{':
			depth++
			sb.WriteString("(?:")
		case '}':
			if depth == 0 {
				return nil, fmt.Errorf("bad glob %q: unmatched }", pattern)
			}
			depth--
			sb.WriteString(")")
		case ',':
			if depth > 0 {
				sb.WriteString("|")
			} else {
				sb.WriteString(",")
			}
		default:
			sb.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	if depth != 0 {
		return nil, fmt.Errorf("bad glob %q: unmatched {", pattern)
	}
	sb.WriteString("$")
	return regexp.Compile(sb.String())
}

func globMatch(re *regexp.Regexp, pattern, rel string) bool {
	if !strings.Contains(pattern, "/") {
		return re.MatchString(filepath.Base(filepath.FromSlash(rel)))
	}
	return re.MatchString(rel)
}

// gitSubcommands are the read-only git subcommands a git query may run.
var gitSubcommands = map[string]bool{
	"log": true, "show": true, "diff": true, "ls-files": true, "grep": true,
	"blame": true, "status": true, "rev-parse": true, "shortlog": true,
	"ls-tree": true, "cat-file": true,
}

// gitRefused are options a git query may never carry: they write a file, run
// a program, open a pager or point git at another repository or file.
var gitRefused = []string{
	"--output", "--ext-diff", "--textconv", "--exec", "--open-files-in-pager",
	"-O", "--contents", "--git-dir", "--work-tree", "--namespace",
	"--super-prefix", "--upload-pack", "--paginate", "--filters",
	"--no-index", "--config-env", "--batch-command",
}

// checkGitArgs refuses a git query outside the read-only list.
func checkGitArgs(args []string) error {
	if len(args) == 0 {
		return errors.New("args are required (the git subcommand first)")
	}
	if !gitSubcommands[args[0]] {
		return fmt.Errorf("git %s is not a read-only query (allowed: %s)", args[0], strings.Join(sortedKeys(gitSubcommands), ", "))
	}
	for _, a := range args[1:] {
		for _, bad := range gitRefused {
			if a == bad || strings.HasPrefix(a, bad+"=") || (bad == "-O" && strings.HasPrefix(a, "-O")) {
				return fmt.Errorf("git option %s is not allowed in a fast query", bad)
			}
		}
		if a == "-c" || strings.HasPrefix(a, "-c=") {
			return errors.New("git -c is not allowed in a fast query")
		}
	}
	return nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (t *Tools) gitQuery(ctx context.Context, q Query, r *Result, b *budget) error {
	if err := checkGitArgs(q.Args); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, GitTimeout)
	defer cancel()
	out, err := t.git(ctx, t.root, q.Args...)
	text := string(out)
	limit := MaxBytesPerQuery
	if b.left < limit {
		limit = b.left
	}
	if len(text) > limit {
		text = text[:limit]
		r.Truncated = true
	}
	b.take(len(text))
	r.Output = text
	if err != nil {
		return fmt.Errorf("git %s: %w", q.Args[0], err)
	}
	return nil
}

// runGit runs one read-only git query in dir, in stripped mode (no hooks,
// drivers or helpers the repository names), with no pager, no prompt and no
// optional locks.
func runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	full, err := gitsafe.StrippedArgs(ctx, dir, args...)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = dir
	cmd.Env = append(gitsafe.StrippedEnv(nil), "GIT_PAGER=cat", "PAGER=cat", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	cmd.Stdin = nil
	var stdout bytes.Buffer
	cmd.Stdout = &limitWriter{w: &stdout, n: MaxBytesPerQuery + 1}
	var stderr bytes.Buffer
	cmd.Stderr = &limitWriter{w: &stderr, n: 2048}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return stdout.Bytes(), fmt.Errorf("%w: %s", err, msg)
		}
		return stdout.Bytes(), err
	}
	return stdout.Bytes(), nil
}

// limitWriter keeps the first n bytes and drops the rest without failing the
// writer (so git does not die on a broken pipe).
type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := len(p)
		if k > l.n {
			k = l.n
		}
		_, _ = l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}
