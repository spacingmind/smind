// Package workspace provides Workspace CRUD and Task lifecycle management
// on top of internal/store, with git worktrees, scratch folders or in-place
// folders according to workspace and task mode.
package workspace

import (
	"fmt"
	"github.com/spacingmind/smind/internal/realpath"
	"github.com/spacingmind/smind/internal/sshtarget"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/forge"
	"github.com/spacingmind/smind/internal/gitstate"
	"github.com/spacingmind/smind/internal/scratch"
	"github.com/spacingmind/smind/internal/store"
)

// Manager provides Workspace and Task operations backed by a store.Store.
type Manager struct {
	store *store.Store

	// notifier, if set via SetNotifier, receives workspace/space/task
	// lifecycle notifications (create/update/archive/delete, plus the
	// pre-existing task.status transitions) so a caller (the wsapi server)
	// can push them as ADR 0005/0009 subscription events from the point
	// state actually changed, rather than a client polling. Mirrors
	// internal/runs.Registry's Notifier/SetNotifier pattern.
	notifierMu sync.Mutex
	notifier   Notifier

	// maxTaskDepth caps a task's depth in the hierarchy (see CreateTask's
	// depth-guard doc comment); 0 means no limit, which is also
	// config.Default()'s value. cmd/smind/serve.go overrides it from the
	// loaded config via SetMaxDepth.
	maxTaskDepth int

	// attachmentCleanup, if set via SetAttachmentCleanup, is handed the
	// attachment set ids of deleted tasks once their rows are gone.
	attachmentCleanup func(setIDs []string)

	// scratchCleaner, if set via SetScratchCleaner (scratch_hook.go), is
	// called with a task's id once its row is archived or deleted.
	// scratchMgr, if set via SetScratchManager, creates per-task scratch
	// dirs for worktree:none tasks (issue #1107).
	scratchMu      sync.Mutex
	scratchCleaner ScratchCleaner
	scratchMgr     *scratch.Manager

	// wt holds the worktrees: config (ADR-0024); portMu serialises port
	// allocation.
	wtMu sync.Mutex
	// sshRunner runs git on SSH targets (#1297); nil means the system ssh
	// client. Guarded by sshMu.
	sshMu     sync.Mutex
	sshRunner sshtarget.Runner
	wt        WorktreesSettings
	portMu    sync.Mutex
	// portProbe reports whether a port can be bound; nil means probePort.
	// Tests inject a deterministic one so allocation never depends on which
	// real ports other processes hold (ports in the OS ephemeral range).
	portProbe func(int) bool

	// Setup-script runtime (setup_run.go): tracked goroutines so archive and
	// shutdown can cancel them; shLookup locates the POSIX shell the scripts
	// run under (sh on Unix; PATH then Git for Windows on Windows,
	// ADR-0029 D1) and is the seam tests use to simulate a machine without
	// one.
	// forgeFn yields the forge provider CreateTask asks about a PR (fork
	// gate, ADR-0039 section 7); nil or a nil result means unavailable.
	forgeMu sync.Mutex
	forgeFn func() forge.Provider

	// Archive branch cleanup and Restore (archive_branch.go): the source of a
	// task's fresh git state and the test seams for the base fetch and the
	// worktree add.
	archiveMu     sync.Mutex
	gitFacts      func(taskID int64) (gitstate.TaskGit, error)
	prLookup      func(taskID int64)
	fetchBaseFn   func(dir, base string)
	worktreeAddFn func(repoPath, worktreePath, branch string, trackOrigin bool) error
	restoring     map[int64]bool

	setupMu       sync.Mutex
	setupRuns     map[int64]*setupRun
	setupFinished func(taskID int64)
	shLookup      func() (string, error)
}

// WorktreesSettings is the Manager's view of config.WorktreesConfig with the
// port range already parsed.
type WorktreesSettings struct {
	HasPorts        bool
	PortLo, PortHi  int
	SetupTimeout    time.Duration
	TeardownTimeout time.Duration
}

// Notifier receives workspace/space/task lifecycle notifications. Every
// method is called synchronously from the Manager method that made the
// change, after the underlying store write committed; implementations
// (internal/wsapi's bus adapter) must not block.
type Notifier interface {
	// NotifyTaskStatus fires after every task status transition
	// (created/running/archived) -- wsapi's task.status topic (ADR 0005),
	// unchanged by ADR 0009.
	NotifyTaskStatus(taskID int64, status string)

	// The rest are ADR 0009's lifecycle topics: workspace.created/deleted,
	// space.created/deleted, task.created/updated/archived/deleted.
	NotifyWorkspaceCreated(w store.Workspace)
	NotifyWorkspaceDeleted(id int64)
	NotifySpaceCreated(sp store.Space)
	NotifySpaceDeleted(id, workspaceID int64)
	NotifyTaskCreated(t store.Task)
	NotifyTaskUpdated(t store.Task)
	NotifyTaskArchived(t store.Task)
	NotifyTaskDeleted(id, workspaceID int64, spaceID *int64)

	// Chat lifecycle topics ((removed 2026-12-09, see git history),
	// following ADR 0009's own create/update/archive shape -- a chat, like
	// a task, is archived rather than deleted, so there is no
	// NotifyChatDeleted).
	NotifyChatCreated(c store.Chat)
	NotifyChatUpdated(c store.Chat)
	NotifyChatArchived(c store.Chat)
}

// SetNotifier registers n. Nil-safe: notifications with no notifier
// registered are no-ops, and a nil *Manager (wsapi tests construct the
// server without a workspace manager) accepts the call rather than
// panicking.
func (m *Manager) SetNotifier(n Notifier) {
	if m == nil {
		return
	}
	m.notifierMu.Lock()
	m.notifier = n
	m.notifierMu.Unlock()
}

// getNotifier returns the registered Notifier, or nil if none is set (or m
// itself is nil) -- callers check for nil rather than getNotifier itself
// no-oping, matching internal/runs.Registry.getNotifier's shape.
func (m *Manager) getNotifier() Notifier {
	if m == nil {
		return nil
	}
	m.notifierMu.Lock()
	n := m.notifier
	m.notifierMu.Unlock()
	return n
}

// notifyTask fires NotifyTaskStatus for t's current status -- the
// pre-ADR-0009 task.status notification path, called in addition to (and
// after) the lifecycle-specific Notify* call at each of CreateTask/
// RunTask/ArchiveTask's call sites, so a client subscribed to both a
// lifecycle topic and task.status sees the row before its status.
func (m *Manager) notifyTask(t store.Task) {
	if n := m.getNotifier(); n != nil {
		n.NotifyTaskStatus(t.ID, t.Status)
	}
}

// New returns a Manager backed by s.
func New(s *store.Store) *Manager {
	d := config.Default().Worktrees
	m := &Manager{
		store:        s,
		maxTaskDepth: config.Default().Orchestration.MaxDepth,
		wt: WorktreesSettings{
			SetupTimeout:    time.Duration(d.SetupTimeoutSeconds) * time.Second,
			TeardownTimeout: time.Duration(d.TeardownTimeoutSeconds) * time.Second,
		},
		setupRuns: map[int64]*setupRun{},
		shLookup:  defaultShLookup,
	}
	m.failInterruptedSetups()
	return m
}

// SetMaxDepth overrides the task hierarchy depth limit CreateTask enforces
// (0 = no limit; default config.Default().Orchestration.MaxDepth). Nil-safe like
// SetNotifier, for the same reason.
func (m *Manager) SetMaxDepth(n int) {
	if m == nil {
		return
	}
	m.maxTaskDepth = n
}

// MaxDepth reports the configured task hierarchy depth limit.
func (m *Manager) MaxDepth() int {
	if m == nil {
		return config.Default().Orchestration.MaxDepth
	}
	return m.maxTaskDepth
}

// SetCreatedByClient labels workspace id with the client that added it
// (#1142); see store.SetWorkspaceCreatedByClient.
func (m *Manager) SetCreatedByClient(id int64, principal string) error {
	return m.store.SetWorkspaceCreatedByClient(id, principal)
}

// CreateWorkspace resolves an absolute path to an existing folder, checks
// that it is safe to use as a workspace, creates the Workspace row, and adds
// each of accountIDs to its candidate account pool.
//
// store exposes no transactions (adding that is out of scope here), so if
// an AddWorkspaceAccount call fails partway through accountIDs, there's no
// way to roll back the workspace row and any accounts already added across
// separate SQL statements. Rather than attempt a fragile manual rollback,
// CreateWorkspace leaves the partial state in place and returns an error
// naming which account failed and how many succeeded, so the caller can see
// exactly what happened and retry or clean up explicitly.
func (m *Manager) CreateWorkspace(path, title, routingPolicy string, accountIDs []int64) (store.Workspace, error) {
	return m.createWorkspace(path, title, routingPolicy, accountIDs, "")
}

func (m *Manager) createWorkspace(path, title, routingPolicy string, accountIDs []int64, agentRunID string) (store.Workspace, error) {
	real, vcs, err := resolveWorkspaceFolder(path)
	if err != nil {
		return store.Workspace{}, err
	}
	existing, listErr := m.store.ListWorkspaces()
	if listErr != nil {
		return store.Workspace{}, fmt.Errorf("create workspace: list workspaces: %w", listErr)
	}
	for _, ws := range existing {
		// A folder without git never overlaps another project; a git workspace never overlaps one WITHOUT git (daemon git
		// work on it could rewrite files an in-place agent is writing). Git over git keeps today's behaviour exactly.
		if vcs == store.VcsGit && ws.Vcs != store.VcsNone {
			continue
		}
		if sameFolderOrWithin(ws.Path, real) || sameFolderOrWithin(real, ws.Path) {
			return store.Workspace{}, &FolderRefusedError{Path: real, Reason: "this folder is already a project, or is inside or contains another project"}
		}
	}
	if strings.TrimSpace(title) == "" {
		title = filepath.Base(path)
	}

	var w store.Workspace
	if agentRunID != "" {
		if vcs != store.VcsGit || !isGitCheckout(real) {
			return store.Workspace{}, fmt.Errorf("an existing Git checkout is required")
		}
		w, err = m.store.CreateAgentWorkspace(real, title, agentRunID)
	} else {
		w, err = m.store.CreateWorkspaceWithVcs(real, title, routingPolicy, vcs)
	}
	if err != nil {
		return store.Workspace{}, fmt.Errorf("create workspace: %w", err)
	}
	if n := m.getNotifier(); n != nil {
		n.NotifyWorkspaceCreated(w)
	}

	for i, accountID := range accountIDs {
		if err := m.store.AddWorkspaceAccount(w.ID, accountID); err != nil {
			return store.Workspace{}, fmt.Errorf(
				"workspace %d created, but failed adding account %d (%d/%d accounts added): %w",
				w.ID, accountID, i, len(accountIDs), err,
			)
		}
	}

	return w, nil
}

// FolderRefusedError identifies a folder that cannot be used as a workspace.
type FolderRefusedError struct {
	Path   string
	Reason string
}

func (e *FolderRefusedError) Error() string {
	return fmt.Sprintf("workspace path %q is refused: %s", e.Path, e.Reason)
}

func resolveWorkspaceFolder(path string) (real string, vcs string, err error) {
	if !filepath.IsAbs(path) {
		return "", "", fmt.Errorf("workspace path %q must be absolute", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", "", fmt.Errorf("workspace path %q: %w", path, err)
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("workspace path %q is not a directory", path)
	}
	real, err = realpath.Resolve(path)
	if err != nil {
		return "", "", fmt.Errorf("workspace path %q: %w", path, err)
	}
	vcs = store.VcsNone
	// A .git entry of any kind marks a git workspace, exactly as before this slice (existing workspaces and tests rely on
	// it; RecheckVcs is stricter on purpose because it CHANGES a workspace's mode). Known and accepted: a stray empty .git in
	// the home folder lets that folder be added as a "git" workspace, which is what the previous release did too.
	if _, statErr := os.Lstat(filepath.Join(real, ".git")); statErr == nil {
		vcs = store.VcsGit
	}
	// ADR-0063 decision 4: these folders are refused WITHOUT git (an agent in place there could reach everything);
	// a git repository keeps working wherever it is, exactly as before.
	if vcs == store.VcsNone {
		if real == filepath.Dir(real) {
			return "", "", &FolderRefusedError{Path: real, Reason: "the filesystem root"}
		}
		home, homeErr := os.UserHomeDir()
		if homeErr != nil || home == "" {
			return "", "", &FolderRefusedError{Path: real, Reason: "could not check your home folder"}
		}
		resolvedHome, resolveErr := realpath.Resolve(home)
		if resolveErr != nil {
			return "", "", &FolderRefusedError{Path: real, Reason: "could not check your home folder"}
		}
		// The folder is home, or contains it (home lies inside the folder).
		if sameFolderOrWithin(real, resolvedHome) {
			return "", "", &FolderRefusedError{Path: real, Reason: "your home folder itself or a folder that contains it"}
		}
		// The data folder may not exist yet on a fresh install: resolve it through its nearest existing ancestor.
		data := resolveForIdentity(config.Dir())
		// The data folder itself or an ancestor of it (by identity); folders
		// inside it are fine, as are siblings such as .smind-project.
		if sameFolderOrWithin(real, data) {
			return "", "", &FolderRefusedError{Path: real, Reason: "sMind's own data folder"}
		}
	}
	return real, vcs, nil
}

// GetWorkspace returns the workspace with the given id.
func (m *Manager) GetWorkspace(id int64) (store.Workspace, error) {
	return m.store.GetWorkspace(id)
}

// ListWorkspaces returns all workspaces, ordered by id. It's a thin wrapper
// over store.ListWorkspaces: a workspace's candidate account ids are a
// separate concern (store.ListWorkspaceAccountIDs), and folding them in here
// would mean either N+1 queries on every list call or a richer return type
// that most callers don't need. Callers that want account ids per workspace
// can call ListWorkspaceAccountIDs themselves for the workspaces they care
// about.
func (m *Manager) ListWorkspaces() ([]store.Workspace, error) {
	return m.store.ListWorkspaces()
}

// SetWorkspaceDevScripts replaces a workspace's dev scripts. Like the setup
// scripts, only workspace.setScripts calls it.
func (m *Manager) SetWorkspaceDevScripts(id int64, list []store.DevScript) (store.Workspace, error) {
	return m.store.SetWorkspaceDevScripts(id, list)
}

// ScriptShell is the POSIX shell that runs workspace scripts.
func (m *Manager) ScriptShell() (string, error) { return m.shLookup() }

// ListWorkspaceAccountIDs returns the candidate account ids for workspaceID.
func (m *Manager) ListWorkspaceAccountIDs(workspaceID int64) ([]int64, error) {
	return m.store.ListWorkspaceAccountIDs(workspaceID)
}

// SetWorkspaceScripts updates a workspace's human-authored setup/teardown
// scripts (ADR-0024): a nil argument keeps the stored script, a pointer to
// "" clears it. Only wsapi's workspace.setScripts calls this; there is
// deliberately no MCP route to it.
func (m *Manager) SetWorkspaceScripts(id int64, setup, teardown *string) (store.Workspace, error) {
	return m.store.SetWorkspaceScripts(id, setup, teardown)
}
