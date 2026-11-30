package workspace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/spacingmind/smind/internal/fsutil"
	"github.com/spacingmind/smind/internal/gitsafe"
	"github.com/spacingmind/smind/internal/realpath"
	"github.com/spacingmind/smind/internal/store"
)

const cloneTimeout = 10 * time.Minute
const cloneOutputCap = 64 * 1024

// Safe sentinel errors that RPC handlers may map to fixed user-facing guidance
// without exposing filesystem paths or raw git diagnostics.
var (
	ErrCloneDestinationExists  = errors.New("destination already exists")
	ErrCloneInvalidDestination = errors.New("invalid clone destination")
	ErrCloneEmptyRepo          = errors.New("cloned repository has no usable default branch or commits")
	ErrCloneOverlap            = errors.New("destination overlaps an existing workspace")
	ErrClonePublishFailed      = errors.New("cannot publish cloned folder on this filesystem")
)

// CloneRequest contains no credentials; authentication belongs to the daemon host.
type CloneRequest struct {
	URL    string `json:"url"`
	Parent string `json:"parent"`
	Name   string `json:"name"`
	Title  string `json:"title,omitempty"`
}

type cloneRunner func(context.Context, *os.File, []string, []string, io.Writer) error

var cloneUser = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
var cloneRepo = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

func cloneHost(host string) bool {
	if host == "" || strings.HasPrefix(host, "-") {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// NormalizeCloneURL rejects local paths and every transport-helper spelling.
func NormalizeCloneURL(raw string) (string, error) {
	bad := func() (string, error) {
		return "", errors.New("use an HTTPS or SSH repository URL, or owner/repo; credentials must be configured on the daemon host")
	}
	if raw == "" || strings.HasPrefix(raw, "-") || (!strings.Contains(raw, "://") && strings.Contains(raw, "::")) {
		return bad()
	}
	for _, c := range raw {
		if unicode.IsSpace(c) || unicode.IsControl(c) || unicode.Is(unicode.Cf, c) || c == '\\' {
			return bad()
		}
	}
	if !strings.Contains(raw, ":") && strings.Count(raw, "/") == 1 {
		parts := strings.Split(raw, "/")
		if cloneRepo.MatchString(parts[0]) && cloneRepo.MatchString(parts[1]) && parts[0] != "." && parts[0] != ".." && parts[1] != "." && parts[1] != ".." {
			return "https://github.com/" + parts[0] + "/" + strings.TrimSuffix(parts[1], ".git") + ".git", nil
		}
		return bad()
	}
	if !strings.Contains(raw, "://") {
		userHost, path, ok := strings.Cut(raw, ":")
		user, host, hasUser := strings.Cut(userHost, "@")
		if !ok || !hasUser || !cloneUser.MatchString(user) || !cloneHost(host) || path == "" || strings.HasPrefix(path, "-") {
			return bad()
		}
		return raw, nil
	}
	if !strings.HasPrefix(raw, "https://") && !strings.HasPrefix(raw, "ssh://") {
		return bad()
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "ssh") || !cloneHost(u.Hostname()) || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" || u.Path == "" || u.Path == "/" {
		return bad()
	}
	if u.User != nil {
		if u.Scheme != "ssh" {
			return bad()
		}
		if _, password := u.User.Password(); password || !cloneUser.MatchString(u.User.Username()) {
			return bad()
		}
	}
	if u.Port() != "" {
		for _, c := range u.Port() {
			if c < '0' || c > '9' {
				return bad()
			}
		}
	}
	decoded, err := url.PathUnescape(u.EscapedPath())
	if err != nil {
		return bad()
	}
	for _, c := range decoded {
		if unicode.IsControl(c) || unicode.IsSpace(c) {
			return bad()
		}
	}
	return raw, nil
}

// CloneWorkspace clones only into an owned hidden staging directory. The row
// is created before atomic publication, so registration failure never requires
// recursively deleting a published directory. No notifier runs before publish.
func (m *Manager) CloneWorkspace(ctx context.Context, req CloneRequest, progress func(string)) (store.Workspace, error) {
	return m.cloneWorkspace(ctx, req, progress, runClone)
}

func (m *Manager) cloneWorkspace(ctx context.Context, req CloneRequest, progress func(string), runner cloneRunner) (w store.Workspace, err error) {
	remote, err := NormalizeCloneURL(req.URL)
	if err != nil {
		return w, err
	}
	if err = validateNewFolderName(req.Name); err != nil {
		return w, fmt.Errorf("%w: %w", ErrCloneInvalidDestination, err)
	}
	if !filepath.IsAbs(req.Parent) || strings.ContainsRune(req.Parent, 0) {
		return w, fmt.Errorf("%w: parent must be an existing absolute directory", ErrCloneInvalidDestination)
	}
	parent, err := realpath.Resolve(req.Parent)
	if err != nil {
		return w, fmt.Errorf("%w: parent must be an existing absolute directory", ErrCloneInvalidDestination)
	}
	root, err := os.OpenRoot(parent)
	if err != nil {
		return w, fmt.Errorf("%w: cannot open parent directory", ErrCloneInvalidDestination)
	}
	defer root.Close()
	parentInfo, err := root.Stat(".")
	if err != nil {
		return w, err
	}
	target := filepath.Join(parent, req.Name)
	if err = m.checkNewFolderOverlap(target, store.VcsGit); err != nil {
		return w, fmt.Errorf("%w: %w", ErrCloneOverlap, err)
	}
	if _, e := root.Lstat(req.Name); !errors.Is(e, os.ErrNotExist) {
		return w, fmt.Errorf("%w: destination already exists or cannot be inspected", ErrCloneDestinationExists)
	}
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return w, err
	}
	stageName := ".smind-clone-" + hex.EncodeToString(nonce[:])
	if err = root.Mkdir(stageName, 0700); err != nil {
		return w, err
	}
	// Compare the directory entry with the opened root before granting
	// cleanup ownership; a substituted symlink must never grant ownership
	// over another directory within the parent.
	createdInfo, err := root.Lstat(stageName)
	if err != nil || !createdInfo.IsDir() || fsutil.IsLink(createdInfo.Mode()) {
		return w, errors.New("created clone staging directory changed")
	}
	removeEmptyStage := func() {
		if current, e := root.Lstat(stageName); e == nil && os.SameFile(current, createdInfo) {
			_ = root.Remove(stageName)
		}
	}
	stage, err := root.OpenRoot(stageName)
	if err != nil {
		removeEmptyStage()
		return w, err
	}
	defer stage.Close()
	stageInfo, err := stage.Stat(".")
	if err != nil || !os.SameFile(createdInfo, stageInfo) {
		removeEmptyStage()
		return w, errors.New("created clone staging directory changed")
	}
	published := false
	defer func() {
		if published {
			return
		}
		// Delete children through the opened staging handle, never through a
		// possibly substituted name. Only remove the directory entry if identical.
		entries, e := stage.Open(".")
		if e == nil {
			names, readErr := entries.Readdirnames(-1)
			_ = entries.Close()
			if readErr == nil {
				for _, name := range names {
					if e = stage.RemoveAll(name); e != nil {
						err = errors.Join(err, errors.New("cannot clean clone staging"))
					}
				}
			}
		}
		current, e := root.Lstat(stageName)
		if e == nil && os.SameFile(current, stageInfo) {
			if e = root.Remove(stageName); e != nil {
				err = errors.Join(err, errors.New("cannot remove clone staging"))
			}
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, cloneTimeout)
	defer cancel()
	if err = ctx.Err(); err != nil {
		return w, err
	}
	stagePath := filepath.Join(parent, stageName)
	args, env, err := gitsafe.CloneCommand(ctx, stagePath, "clone", "--no-recurse-submodules", "--template=", "--progress", "--", remote, ".")
	if err != nil {
		return w, errors.New("cannot prepare safe clone")
	}
	handle, err := stage.Open(".")
	if err != nil {
		return w, err
	}
	defer handle.Close()
	output := &cloneProgress{emit: progress}
	if err = runner(ctx, handle, args, env, output); err != nil {
		if ctx.Err() != nil {
			return w, ctx.Err()
		}
		return w, errors.New("clone failed; check the repository URL and sign in with git or gh on the daemon host")
	}
	if err = ctx.Err(); err != nil {
		return w, err
	}
	gitInfo, e := stage.Lstat(".git")
	if e != nil || !gitInfo.IsDir() || fsutil.IsLink(gitInfo.Mode()) {
		return w, errors.New("clone did not create a local git repository")
	}
	// Ref detection uses the same isolated configuration and inherited-env
	// stripping as the clone, not daemon ambient Git selectors.
	branch, e := cloneDefaultBranch(ctx, handle, env)
	if ctx.Err() != nil {
		return w, ctx.Err()
	}
	if e != nil || branch == "" {
		return w, ErrCloneEmptyRepo
	}
	if current, e := root.Lstat(stageName); e != nil || !os.SameFile(current, stageInfo) {
		return w, errors.New("clone staging directory changed")
	}
	if current, e := os.Stat(parent); e != nil || !os.SameFile(current, parentInfo) {
		return w, errors.New("clone parent directory changed")
	}
	if _, _, e := resolveWorkspaceFolder(stagePath); e != nil {
		return w, e
	}
	if err = m.checkNewFolderOverlap(target, store.VcsGit); err != nil {
		return w, fmt.Errorf("%w: %w", ErrCloneOverlap, err)
	}
	title := req.Title
	if strings.TrimSpace(title) == "" {
		title = req.Name
	}
	w, err = m.store.CreateWorkspaceWithVcs(target, title, "", store.VcsGit)
	if err != nil {
		return store.Workspace{}, errors.New("cannot register cloned workspace")
	}
	rollback := func() {
		if e := m.store.DeleteWorkspace(w.ID); e != nil {
			err = errors.Join(err, errors.New("cannot roll back cloned workspace registration"))
		}
	}
	parentHandle, e := root.Open(".")
	if e != nil {
		err = e
		rollback()
		return store.Workspace{}, err
	}
	defer parentHandle.Close()
	if err = ctx.Err(); err != nil {
		rollback()
		return store.Workspace{}, err
	}
	if err = clonePublish(parentHandle, stageName, req.Name); err != nil {
		rollback()
		if errors.Is(err, os.ErrExist) || errors.Is(err, syscall.EEXIST) || errors.Is(err, syscall.ENOTEMPTY) {
			return store.Workspace{}, fmt.Errorf("%w: cannot publish clone", ErrCloneDestinationExists)
		}
		return store.Workspace{}, fmt.Errorf("%w: %w", ErrClonePublishFailed, err)
	}
	published = true
	// Publication is irrevocable for cleanup purposes. If an ancestor or
	// staging entry was substituted during rename, remove only the row.
	currentParent, pe := os.Stat(parent)
	currentTarget, te := root.Lstat(req.Name)
	if pe != nil || te != nil || !os.SameFile(currentParent, parentInfo) || !os.SameFile(currentTarget, stageInfo) {
		err = errors.New("clone destination changed during publication")
		rollback()
		return store.Workspace{}, err
	}
	if n := m.getNotifier(); n != nil {
		n.NotifyWorkspaceCreated(w)
	}
	return w, nil
}

// Raw subprocess text may include credentials from remote servers or helpers.
// Forward only fixed text and byte counts, in batches, with a total input cap.
type cloneProgress struct {
	mu             sync.Mutex
	seen, reported int
	emit           func(string)
}

func (p *cloneProgress) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := len(b)
	remaining := cloneOutputCap - p.seen
	if remaining <= 0 {
		return n, nil
	}
	if len(b) > remaining {
		b = b[:remaining]
	}
	p.seen += len(b)
	if p.emit != nil && (p.seen-p.reported >= 4096 || p.reported == 0) {
		p.reported = p.seen
		p.emit(fmt.Sprintf("Cloning repository… (%d bytes of progress)\n", p.seen))
	}
	return n, nil
}
