package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spacingmind/smind/internal/fsutil"
)

// Turn snapshot refs (ADR-0057 §4). They live in the worktree's object store
// and are never part of a branch push: every push refspec is refs/heads only.
const TurnRefPrefix = "refs/smind/turns/"

// Caps from ADR-0057 D5. A worktree over either cap records nothing.
const (
	TurnPathCap = 20000
	TurnByteCap = 500 << 20
)

// TreeCapture is one side of a turn's worktree snapshot.
type TreeCapture struct {
	SHA      string
	TooLarge bool
}

// ErrOutsideWorktree is a path that would leave the worktree root.
var ErrOutsideWorktree = errors.New("path escapes the worktree")

// ErrSymlink is a symlink where a directory component was required. Undo
// never follows one.
var ErrSymlink = errors.New("symlink in path")

// CaptureWorktreeTree writes the worktree's content as a git tree without
// touching the user's index, HEAD, or working files, and anchors it at
// refs/smind/turns/<runID>/<side>. side is "before" or "after". A worktree
// over the path or byte cap returns TooLarge and writes no ref.
func CaptureWorktreeTree(ctx context.Context, dir, runID, side string) (TreeCapture, error) {
	ref, err := turnRef(runID, side)
	if err != nil {
		return TreeCapture{}, err
	}
	n, err := countWorktreePaths(ctx, dir)
	if err != nil {
		return TreeCapture{}, err
	}
	changed, err := changedContentBytes(ctx, dir)
	if err != nil {
		return TreeCapture{}, err
	}
	if n > TurnPathCap || changed > TurnByteCap {
		return TreeCapture{TooLarge: true}, nil
	}
	tmp, err := os.CreateTemp("", "smind-turn-index-")
	if err != nil {
		return TreeCapture{}, err
	}
	tmpName := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpName)
	if index, ierr := gitIndexPath(ctx, dir); ierr == nil {
		if _, serr := os.Stat(index); serr == nil {
			if err := copyFile(index, tmpName); err != nil {
				return TreeCapture{}, err
			}
		}
	}
	if _, stderr, err := execGit(ctx, dir, envWithIndex(tmpName), "add", "-A"); err != nil {
		return TreeCapture{}, fmt.Errorf("turn tree add: %v: %s", err, strings.TrimSpace(stderr))
	}
	out, stderr, err := execGit(ctx, dir, envWithIndex(tmpName), "write-tree")
	if err != nil {
		return TreeCapture{}, fmt.Errorf("turn tree write: %v: %s", err, strings.TrimSpace(stderr))
	}
	sha := strings.TrimSpace(out)
	if sha == "" {
		return TreeCapture{}, errors.New("turn tree: empty write-tree")
	}
	if _, stderr, err = execGit(ctx, dir, nil, "update-ref", ref, sha); err != nil {
		return TreeCapture{}, fmt.Errorf("turn tree ref: %v: %s", err, strings.TrimSpace(stderr))
	}
	return TreeCapture{SHA: sha}, nil
}

// DeleteTurnRefs removes the before and after refs of one run. A ref that
// is already gone is not an error.
func DeleteTurnRefs(ctx context.Context, dir, runID string) error {
	for _, side := range []string{"before", "after"} {
		ref, err := turnRef(runID, side)
		if err != nil {
			return err
		}
		if _, _, err := execGit(ctx, dir, nil, "rev-parse", "--verify", "--quiet", ref); err != nil {
			continue
		}
		if _, stderr, err := execGit(ctx, dir, nil, "update-ref", "-d", ref); err != nil {
			return fmt.Errorf("delete %s: %v: %s", ref, err, strings.TrimSpace(stderr))
		}
	}
	return nil
}

// TurnRefExists reports whether refs/smind/turns/<runID>/<side> resolves.
func TurnRefExists(ctx context.Context, dir, runID, side string) bool {
	ref, err := turnRef(runID, side)
	if err != nil {
		return false
	}
	_, _, err = execGit(ctx, dir, nil, "rev-parse", "--verify", "--quiet", ref)
	return err == nil
}

func turnRef(runID, side string) (string, error) {
	if side != "before" && side != "after" {
		return "", fmt.Errorf("turn ref side %q", side)
	}
	if runID == "" || strings.Contains(runID, "/") || strings.Contains(runID, "..") || strings.ContainsAny(runID, " ~^:?*[\\") {
		return "", fmt.Errorf("turn ref run id %q", runID)
	}
	return TurnRefPrefix + runID + "/" + side, nil
}

// TreeEntry is one path a turn changed, from git diff-tree before after.
type TreeEntry struct {
	Path       string
	BeforeMode string
	BeforeSHA  string
	AfterMode  string
	AfterSHA   string
}

// DiffTurnTrees lists paths whose content differs between the two trees.
// Renames are reported as a delete plus an add.
func DiffTurnTrees(ctx context.Context, dir, before, after string) ([]TreeEntry, error) {
	out, stderr, err := execGit(ctx, dir, nil, "diff-tree", "-z", "-r", "--no-renames", "--raw", before, after)
	if err != nil {
		return nil, fmt.Errorf("diff-tree: %v: %s", err, strings.TrimSpace(stderr))
	}
	return parseDiffTreeZ(out), nil
}

func parseDiffTreeZ(out string) []TreeEntry {
	parts := strings.Split(out, "\x00")
	var entries []TreeEntry
	for i := 0; i+1 < len(parts); i += 2 {
		meta := parts[i]
		path := parts[i+1]
		if path == "" || !strings.HasPrefix(meta, ":") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(meta, ":"))
		if len(fields) < 5 {
			continue
		}
		entries = append(entries, TreeEntry{
			Path:       path,
			BeforeMode: fields[0],
			AfterMode:  fields[1],
			BeforeSHA:  fields[2],
			AfterSHA:   fields[3],
		})
	}
	return entries
}

// BlobAbsent is a zero git object id: the path does not exist on that side.
func BlobAbsent(sha string) bool {
	return sha == "" || strings.Trim(sha, "0") == ""
}

// PathMatchesBlob reports whether the worktree path currently has the same
// kind, mode, and bytes as the blob. A symlink is never opened: a symlink
// where the blob is a regular file does not match.
// GuardPath rejects a path that escapes the worktree or crosses a symlink.
// A missing parent is allowed: restore creates it, and a missing path is
// how a deleted file matches the after blob.
func GuardPath(root, rel string) (string, error) {
	abs, err := lexicalPath(root, rel)
	if err != nil {
		return "", err
	}
	relClean, err := filepath.Rel(root, abs)
	if err != nil {
		return "", err
	}
	cur := root
	parts := strings.Split(relClean, string(filepath.Separator))
	for i, p := range parts {
		next := filepath.Join(cur, p)
		if i == len(parts)-1 {
			return next, nil
		}
		fi, lerr := os.Lstat(next)
		if os.IsNotExist(lerr) {
			return next, nil
		}
		if lerr != nil {
			return "", lerr
		}
		if fsutil.IsLink(fi.Mode()) {
			return "", ErrSymlink
		}
		if !fi.IsDir() {
			return "", ErrOutsideWorktree
		}
		cur = next
	}
	return abs, nil
}

func PathMatchesBlob(ctx context.Context, root string, eMode, sha, rel string) (bool, error) {
	abs, err := GuardPath(root, rel)
	if err != nil {
		return false, err
	}
	fi, lerr := os.Lstat(abs)
	if BlobAbsent(sha) {
		return os.IsNotExist(lerr), nil
	}
	if lerr != nil {
		return false, nil
	}
	if fsutil.IsLink(fi.Mode()) {
		if eMode != "120000" {
			return false, nil
		}
		target, err := os.Readlink(abs)
		if err != nil {
			return false, err
		}
		blob, err := catBlob(ctx, root, sha)
		if err != nil {
			return false, err
		}
		return target == string(blob), nil
	}
	if !fi.Mode().IsRegular() || (eMode != "100644" && eMode != "100755") {
		return false, nil
	}
	execBit := fi.Mode().Perm()&0o111 != 0
	if execBit != (eMode == "100755") {
		return false, nil
	}
	f, err := os.OpenFile(abs, os.O_RDONLY|fsutil.OpenNoFollow, 0)
	if err != nil {
		return false, nil
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, TurnByteCap+1))
	if err != nil {
		return false, err
	}
	blob, err := catBlob(ctx, root, sha)
	if err != nil {
		return false, err
	}
	return bytes.Equal(body, blob), nil
}

// RestoreEntry makes rel match the before side of a turn. It removes a
// symlink at the final path instead of writing through it, and it refuses
// a symlink in any parent directory.
func RestoreEntry(ctx context.Context, root string, ent TreeEntry) error {
	abs, err := ensureParents(root, ent.Path)
	if err != nil {
		return err
	}
	if BlobAbsent(ent.BeforeSHA) {
		return removeFinal(abs)
	}
	if err := removeFinal(abs); err != nil && !os.IsNotExist(err) {
		return err
	}
	blob, err := catBlob(ctx, root, ent.BeforeSHA)
	if err != nil {
		return err
	}
	if ent.BeforeMode == "120000" {
		return os.Symlink(string(blob), abs)
	}
	mode := os.FileMode(0o644)
	if ent.BeforeMode == "100755" {
		mode = 0o755
	}
	f, err := os.OpenFile(abs, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|fsutil.OpenNoFollow, mode)
	if err != nil {
		return err
	}
	_, werr := f.Write(blob)
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	return cerr
}

func removeFinal(abs string) error {
	fi, err := os.Lstat(abs)
	if err != nil {
		return err
	}
	if fi.IsDir() && !fsutil.IsLink(fi.Mode()) {
		return fmt.Errorf("refusing to remove directory %s", abs)
	}
	return os.Remove(abs)
}

func ensureParents(root, rel string) (string, error) {
	if _, err := GuardPath(root, rel); err != nil {
		return "", err
	}
	abs, err := lexicalPath(root, rel)
	if err != nil {
		return "", err
	}
	relClean, err := filepath.Rel(root, abs)
	if err != nil {
		return "", err
	}
	cur := root
	parts := strings.Split(relClean, string(filepath.Separator))
	for i, p := range parts {
		next := filepath.Join(cur, p)
		if i == len(parts)-1 {
			return next, nil
		}
		fi, lerr := os.Lstat(next)
		if os.IsNotExist(lerr) {
			if err := os.Mkdir(next, 0o755); err != nil {
				return "", err
			}
			cur = next
			continue
		}
		if lerr != nil {
			return "", lerr
		}
		if fsutil.IsLink(fi.Mode()) {
			return "", ErrSymlink
		}
		if !fi.IsDir() {
			return "", ErrOutsideWorktree
		}
		cur = next
	}
	return abs, nil
}

func lexicalPath(root, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, "\x00") {
		return "", ErrOutsideWorktree
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", ErrOutsideWorktree
	}
	abs := filepath.Join(root, clean)
	back, err := filepath.Rel(root, abs)
	if err != nil || back == ".." || strings.HasPrefix(back, ".."+string(filepath.Separator)) {
		return "", ErrOutsideWorktree
	}
	return abs, nil
}

func catBlob(ctx context.Context, dir, sha string) ([]byte, error) {
	out, stderr, err := execGit(ctx, dir, nil, "cat-file", "blob", sha)
	if err != nil {
		return nil, fmt.Errorf("cat-file %s: %v: %s", sha, err, strings.TrimSpace(stderr))
	}
	return []byte(out), nil
}

// IsSecretPath reports a credential-shaped path. Undo refuses the whole
// turn when any changed path matches, and it never reads the file.
func IsSecretPath(rel string) bool {
	base := strings.ToLower(filepath.Base(rel))
	if base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasPrefix(base, ".env_") || strings.HasPrefix(base, ".env-") {
		return true
	}
	switch base {
	case "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519",
		"id_rsa.pub", "id_dsa.pub", "id_ecdsa.pub", "id_ed25519.pub",
		"credentials", "credentials.json", ".credentials":
		return true
	}
	for _, suf := range []string{".pem", ".p12", ".pfx", ".key"} {
		if strings.HasSuffix(base, suf) {
			return true
		}
	}
	if strings.Contains(base, "token") && !strings.HasSuffix(base, ".go") && !strings.HasSuffix(base, ".ts") && !strings.HasSuffix(base, ".tsx") && !strings.HasSuffix(base, ".js") && !strings.HasSuffix(base, ".md") {
		return true
	}
	return false
}

// SupportedEntryMode is a file mode undo knows how to restore.
func SupportedEntryMode(mode, sha string) bool {
	if BlobAbsent(sha) {
		return true
	}
	return mode == "100644" || mode == "100755" || mode == "120000"
}

func countWorktreePaths(ctx context.Context, dir string) (int, error) {
	out, stderr, err := execGit(ctx, dir, nil, "ls-files", "-z", "-c", "-o", "--exclude-standard")
	if err != nil {
		return 0, fmt.Errorf("ls-files: %v: %s", err, strings.TrimSpace(stderr))
	}
	if out == "" {
		return 0, nil
	}
	n := strings.Count(out, "\x00")
	if !strings.HasSuffix(out, "\x00") {
		n++
	}
	return n, nil
}

func changedContentBytes(ctx context.Context, dir string) (int64, error) {
	out, stderr, err := execGit(ctx, dir, nil, "status", "--porcelain=v1", "-z", "--ignore-submodules=all")
	if err != nil {
		return 0, fmt.Errorf("status: %v: %s", err, strings.TrimSpace(stderr))
	}
	if out == "" {
		return 0, nil
	}
	parts := strings.Split(out, "\x00")
	var sum int64
	for i := 0; i < len(parts); i++ {
		rec := parts[i]
		if len(rec) < 4 {
			continue
		}
		path := rec[3:]
		xy := rec[:2]
		if (xy[0] == 'R' || xy[0] == 'C') && i+1 < len(parts) {
			i++
			path = parts[i]
		}
		if path == "" || strings.Contains(path, "..") {
			continue
		}
		abs := filepath.Join(dir, filepath.Clean(path))
		fi, err := os.Lstat(abs)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		sum += fi.Size()
		if sum > TurnByteCap {
			return sum, nil
		}
	}
	return sum, nil
}

func gitIndexPath(ctx context.Context, dir string) (string, error) {
	out, stderr, err := execGit(ctx, dir, nil, "rev-parse", "--git-path", "index")
	if err != nil {
		return "", fmt.Errorf("git-path index: %v: %s", err, strings.TrimSpace(stderr))
	}
	p := strings.TrimSpace(out)
	if p == "" {
		return "", errors.New("empty index path")
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return p, nil
}

func envWithIndex(index string) []string {
	base := os.Environ()
	out := make([]string, 0, len(base)+1)
	for _, e := range base {
		if strings.HasPrefix(e, "GIT_INDEX_FILE=") {
			continue
		}
		out = append(out, e)
	}
	return append(out, "GIT_INDEX_FILE="+index)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	cerr := out.Close()
	if err != nil {
		return err
	}
	return cerr
}

// HeadsOnlyRefspec is the refspec every smind push sends: one branch, never
// forced, never refs/smind.
func HeadsOnlyRefspec(branch, dest string) string {
	return "refs/heads/" + branch + ":refs/heads/" + dest
}

// RefuseNonBranchPush rejects a refspec that is not a plain branch update.
// Snapshot refs under refs/smind/turns must not be pushed.
func RefuseNonBranchPush(spec string) error {
	local, remote, ok := strings.Cut(spec, ":")
	if !ok || strings.HasPrefix(local, "+") || strings.Contains(spec, "refs/smind/") ||
		!strings.HasPrefix(local, "refs/heads/") || !strings.HasPrefix(remote, "refs/heads/") ||
		strings.Contains(spec, "*") {
		return fmt.Errorf("refusing push refspec %q", spec)
	}
	return nil
}
