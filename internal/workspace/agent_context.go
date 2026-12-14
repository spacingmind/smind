package workspace

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

// Workspace agent context (#1170): what a new chat's first prompt carries
// about its folder, for every provider, so the agent does not spend its
// first turns exploring. The snapshot is computed in a bounded time, never
// exceeds the workspace's byte cap, and degrades to fewer sections (or
// none) on a slow, huge, non-git or skipped folder.

// AgentSnapshotTimeBudget bounds how long one snapshot may take.
const AgentSnapshotTimeBudget = 1500 * time.Millisecond

const (
	snapshotHeader = "[Workspace snapshot taken when this chat started]\n"
	snapshotFooter = "[End of workspace snapshot]\n"
	notesHeader    = "[Workspace notes from the Human]\n"
	notesFooter    = "[End of workspace notes]\n"
	// treeTopMax is how many top-level entries the tree lists.
	treeTopMax = 40
	// treeChildMax is how many entries a folder may have and still be
	// expanded at the second level; a bigger one shows as a count.
	treeChildMax = 15
	// readDirMax bounds the entries read from one folder.
	readDirMax = 500
	// commandsMax bounds the names listed per command source.
	commandsMax = 25
	// commandFileMax bounds the bytes read from one command file.
	commandFileMax = 512 << 10
)

// snapshotSkipDirs are folders the tree never expands: dependencies,
// build output, caches and tool state.
var snapshotSkipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "out": true, "target": true,
	"venv": true, "__pycache__": true, "coverage": true, "Pods": true, "bower_components": true,
	"DerivedData": true, "tmp": true,
}

// AgentContextSeed is the text put ahead of a new chat's first prompt: the
// snapshot when the workspace switched it on, then the Human's notes when
// there are any. "" when there is nothing to add. dir is the folder the
// agent runs in; gitless skips the git section.
func AgentContextSeed(ctx context.Context, dir string, gitless bool, c store.WorkspaceAgentContext) string {
	c = c.Normalize()
	var b strings.Builder
	if c.Snapshot {
		b.WriteString(AgentSnapshot(ctx, dir, gitless, c))
	}
	if c.Notes != "" {
		b.WriteString(notesHeader + c.Notes + "\n" + notesFooter)
	}
	if b.Len() == 0 {
		return ""
	}
	return b.String() + "\n"
}

// AgentSnapshot builds the workspace snapshot block for dir under c's
// section switches and byte cap, whether or not c.Snapshot is on (the
// settings preview shows it before the Human turns it on). It returns ""
// for the home directory, a filesystem root, a missing folder, or when no
// section has anything to say.
func AgentSnapshot(ctx context.Context, dir string, gitless bool, c store.WorkspaceAgentContext) string {
	c = c.Normalize()
	if snapshotSkippedFolder(dir) {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, AgentSnapshotTimeBudget)
	defer cancel()

	var gitLine string
	if c.Git && !gitless {
		gitLine = snapshotGit(ctx, dir)
	}
	var tree []string
	if c.Tree {
		tree = snapshotTree(ctx, dir)
	}
	var commands []string
	if c.Commands {
		commands = snapshotCommands(dir)
	}
	return fitSnapshot(gitLine, tree, commands, c.ByteCap)
}

// snapshotSkippedFolder reports a folder no snapshot is taken of: the home
// directory, a filesystem root, or anything that is not a directory.
func snapshotSkippedFolder(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return true
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return true
	}
	abs = filepath.Clean(abs)
	if filepath.Dir(abs) == abs {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && filepath.Clean(home) == abs {
		return true
	}
	fi, err := os.Stat(abs)
	return err != nil || !fi.IsDir()
}

// fitSnapshot assembles the block and keeps it within limit bytes: tree
// lines are cut from the end first (with a note), then whole lines from the
// end of the block. An empty result means nothing fits or nothing was found.
func fitSnapshot(gitLine string, tree, commands []string, limit int) string {
	if gitLine == "" && len(tree) == 0 && len(commands) == 0 {
		return ""
	}
	build := func(tree []string, cut bool) string {
		var b strings.Builder
		b.WriteString(snapshotHeader)
		if gitLine != "" {
			b.WriteString(gitLine + "\n")
		}
		if len(tree) > 0 {
			b.WriteString("Tree (two levels; hidden entries left out, dependency and build folders not expanded):\n")
			for _, l := range tree {
				b.WriteString(l + "\n")
			}
			if cut {
				b.WriteString("  (tree cut to fit the snapshot size cap)\n")
			}
		}
		if len(commands) > 0 {
			b.WriteString("Commands found in the repo:\n")
			for _, l := range commands {
				b.WriteString(l + "\n")
			}
		}
		b.WriteString(snapshotFooter)
		return b.String()
	}
	out := build(tree, false)
	for n := len(tree) - 1; len(out) > limit && n >= 0; n-- {
		out = build(tree[:n], true)
	}
	if len(out) <= limit {
		return out
	}
	// Still too big without a tree: keep whole lines of the body that fit.
	budget := limit - len(snapshotHeader) - len(snapshotFooter)
	if budget <= 0 {
		return ""
	}
	body := strings.TrimPrefix(strings.TrimSuffix(build(nil, false), snapshotFooter), snapshotHeader)
	var kept strings.Builder
	for _, line := range strings.SplitAfter(body, "\n") {
		if kept.Len()+len(line) > budget {
			break
		}
		kept.WriteString(line)
	}
	if kept.Len() == 0 {
		return ""
	}
	return snapshotHeader + kept.String() + snapshotFooter
}

// snapshotGit is one line of git state: branch, upstream with ahead/behind,
// and a count of changed and untracked files. "" when git fails or times out.
func snapshotGit(ctx context.Context, dir string) string {
	out, err := runGitOutputEnvCtx(ctx, dir, nil, "status", "--porcelain=v1", "--branch", "--untracked-files=normal")
	if err != nil {
		return ""
	}
	return formatGitStatus(out)
}

// formatGitStatus turns `git status --porcelain=v1 --branch` output into the
// snapshot's git line.
func formatGitStatus(out string) string {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "## ") {
		return ""
	}
	head := strings.TrimPrefix(lines[0], "## ")
	var where string
	switch {
	case strings.HasPrefix(head, "No commits yet on "):
		where = "on " + strings.TrimPrefix(head, "No commits yet on ") + " (no commits yet)"
	case strings.HasPrefix(head, "Initial commit on "):
		where = "on " + strings.TrimPrefix(head, "Initial commit on ") + " (no commits yet)"
	case strings.HasPrefix(head, "HEAD (no branch)"):
		where = "detached HEAD"
	default:
		branch, rest, _ := strings.Cut(head, "...")
		where = "on " + strings.TrimSpace(branch)
		if rest != "" {
			upstream, track, _ := strings.Cut(rest, " ")
			track = strings.Trim(strings.TrimSpace(track), "[]")
			switch {
			case track == "gone":
				where += ", upstream " + upstream + " is gone"
			case track == "":
				where += ", up to date with " + upstream
			default:
				where += ", " + track + " vs " + upstream
			}
		} else if i := strings.IndexByte(head, ' '); i < 0 {
			where += " (no upstream)"
		}
	}
	changed, untracked := 0, 0
	for _, l := range lines[1:] {
		switch {
		case l == "":
		case strings.HasPrefix(l, "?? "):
			untracked++
		default:
			changed++
		}
	}
	state := "clean"
	if changed > 0 || untracked > 0 {
		state = fmt.Sprintf("%d changed, %d untracked", changed, untracked)
	}
	return "Git: " + where + "; " + state + "."
}

// snapshotTree lists dir two levels deep. Hidden entries (except .github)
// are left out, dependency and build folders are not expanded; a folder with many entries
// shows as a count. Stops early when ctx expires.
func snapshotTree(ctx context.Context, dir string) []string {
	dirs, files, more := readSnapshotDir(dir)
	var lines []string
	shown := 0
	for _, d := range dirs {
		if ctx.Err() != nil {
			return lines
		}
		if shown >= treeTopMax {
			break
		}
		shown++
		if snapshotSkipDirs[d] {
			lines = append(lines, d+"/ (not expanded)")
			continue
		}
		cd, cf, cmore := readSnapshotDir(filepath.Join(dir, d))
		n := len(cd) + len(cf)
		if cmore || n > treeChildMax {
			count := strconv.Itoa(n)
			if cmore {
				count = "over " + count
			}
			lines = append(lines, d+"/ ("+count+" entries)")
			continue
		}
		lines = append(lines, d+"/")
		for _, c := range cd {
			lines = append(lines, "  "+c+"/")
		}
		for _, c := range cf {
			lines = append(lines, "  "+c)
		}
	}
	for _, f := range files {
		if shown >= treeTopMax {
			break
		}
		shown++
		lines = append(lines, f)
	}
	switch rest := len(dirs) + len(files) - shown; {
	case more:
		lines = append(lines, fmt.Sprintf("(over %d more entries not listed)", rest))
	case rest > 0:
		lines = append(lines, fmt.Sprintf("(%d more entries not listed)", rest))
	}
	return lines
}

// readSnapshotDir reads at most readDirMax entries of dir and returns the
// folder and file names, each sorted; more is true when dir has more.
// Hidden entries are left out, except .github. Symlinks count as files:
// the tree never follows them.
func readSnapshotDir(dir string) (dirs, files []string, more bool) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, nil, false
	}
	defer f.Close()
	entries, err := f.ReadDir(readDirMax + 1)
	if err != nil && err != io.EOF && len(entries) == 0 {
		return nil, nil, false
	}
	if len(entries) > readDirMax {
		entries, more = entries[:readDirMax], true
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			if strings.HasPrefix(name, ".") && name != ".github" {
				continue
			}
			dirs = append(dirs, name)
			continue
		}
		if strings.HasPrefix(name, ".") {
			continue
		}
		files = append(files, name)
	}
	sort.Strings(dirs)
	sort.Strings(files)
	return dirs, files, more
}

// snapshotCommands lists the build/test/lint entry points found at dir's
// root: Taskfile tasks, package.json scripts and Makefile targets.
func snapshotCommands(dir string) []string {
	var out []string
	for _, name := range []string{"Taskfile.yml", "Taskfile.yaml", "taskfile.yml", "taskfile.yaml"} {
		if tasks := taskfileTasks(filepath.Join(dir, name)); len(tasks) > 0 {
			out = append(out, commandLine(name+" (task <name>)", tasks))
			break
		}
	}
	if scripts := packageScripts(filepath.Join(dir, "package.json")); len(scripts) > 0 {
		out = append(out, commandLine("package.json ("+packageRunner(dir)+" <name>)", scripts))
	}
	for _, name := range []string{"Makefile", "makefile", "GNUmakefile"} {
		if targets := makeTargets(filepath.Join(dir, name)); len(targets) > 0 {
			out = append(out, commandLine(name+" (make <name>)", targets))
			break
		}
	}
	return out
}

func commandLine(label string, names []string) string {
	more := ""
	if len(names) > commandsMax {
		more = fmt.Sprintf(", and %d more", len(names)-commandsMax)
		names = names[:commandsMax]
	}
	return "- " + label + ": " + strings.Join(names, ", ") + more
}

// packageRunner names the package manager a repo uses, from its lock file.
func packageRunner(dir string) string {
	for _, c := range []struct{ file, runner string }{
		{"bun.lock", "bun run"}, {"bun.lockb", "bun run"}, {"pnpm-lock.yaml", "pnpm run"}, {"yarn.lock", "yarn run"},
	} {
		if _, err := os.Stat(filepath.Join(dir, c.file)); err == nil {
			return c.runner
		}
	}
	return "npm run"
}

// readCommandFile reads at most commandFileMax bytes of path.
func readCommandFile(path string) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(f, commandFileMax))
	if err != nil {
		return nil, false
	}
	return b, true
}

func packageScripts(path string) []string {
	b, ok := readCommandFile(path)
	if !ok {
		return nil
	}
	var pkg struct {
		Scripts map[string]json.RawMessage `json:"scripts"`
	}
	if json.Unmarshal(b, &pkg) != nil {
		return nil
	}
	names := make([]string, 0, len(pkg.Scripts))
	for n := range pkg.Scripts {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

var taskfileTaskRe = regexp.MustCompile(`^  ([A-Za-z0-9_][A-Za-z0-9_:.\-]*):(\s|$)`)

// taskfileTasks reads the task names under a Taskfile's top-level "tasks:"
// key (two-space indented keys), without a YAML parser.
func taskfileTasks(path string) []string {
	b, ok := readCommandFile(path)
	if !ok {
		return nil
	}
	var names []string
	in := false
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	sc.Buffer(make([]byte, 64<<10), commandFileMax)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \t\r")
		if line == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			in = strings.HasPrefix(line, "tasks:")
			continue
		}
		if !in {
			continue
		}
		if m := taskfileTaskRe.FindStringSubmatch(line); m != nil {
			names = append(names, m[1])
		}
	}
	return names
}

var makeTargetRe = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9_./\-]*)\s*:([^=]|$)`)

// makeTargets reads a Makefile's explicit targets (no pattern rules, no
// special targets), in file order without duplicates.
func makeTargets(path string) []string {
	b, ok := readCommandFile(path)
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	var names []string
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	sc.Buffer(make([]byte, 64<<10), commandFileMax)
	for sc.Scan() {
		m := makeTargetRe.FindStringSubmatch(sc.Text())
		if m == nil || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		names = append(names, m[1])
	}
	return names
}
