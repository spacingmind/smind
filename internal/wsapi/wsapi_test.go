package wsapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/spacingmind/smind/internal/plugins/host/hosttest"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/testutil"
	"github.com/spacingmind/smind/internal/workspace"
)

// fakeACPAgentPath is the compiled internal/taskrunner/fakeagent binary,
// reused here (rather than inventing a second scripted agent) so
// task.prompt tests can drive Runner's GLM path against a real ACP
// subprocess without depending on npx/network access.
var fakeACPAgentPath string

// fakeCodexAgentPath is the compiled internal/codex/fakeagent binary, for
// tests driving Runner's Codex-native path.
var fakeCodexAgentPath string

func TestMain(m *testing.M) {
	if hosttest.Main() { // re-executed as a plugin process by the plugin tests
		return
	}
	g := testutil.GuardHome()
	dir, err := os.MkdirTemp("", "smind-wsapi-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(g.Close(1))
	}

	fakeACPAgentPath = filepath.Join(dir, exeName("fakeagent"))
	build := exec.Command("go", "build", "-o", fakeACPAgentPath, "../taskrunner/fakeagent")
	build.Dir, err = os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		_ = os.RemoveAll(dir)
		os.Exit(g.Close(1))
	}
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build fakeagent: %v: %s\n", err, out)
		_ = os.RemoveAll(dir)
		os.Exit(g.Close(1))
	}

	fakeCodexAgentPath = filepath.Join(dir, exeName("codex-fakeagent"))
	buildCodex := exec.Command("go", "build", "-o", fakeCodexAgentPath, "../codex/fakeagent")
	buildCodex.Dir, err = os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		_ = os.RemoveAll(dir)
		os.Exit(g.Close(1))
	}
	if out, err := buildCodex.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build codex fakeagent: %v: %s\n", err, out)
		_ = os.RemoveAll(dir)
		os.Exit(g.Close(1))
	}

	// terminal.* tests spawn a real shell via internal/terminal's
	// resolveShell, which honors $SHELL -- force it to a plain /bin/bash
	// (when available) rather than the dev machine's own interactive
	// shell (zsh with dotfiles/oh-my-zsh/etc., in this sandbox), so
	// terminal output assertions aren't at the mercy of one developer's
	// shell config/startup chatter/slower startup under parallel load.
	// Same rationale as internal/terminal's own tests (see that package's
	// forceTestShell).
	if _, err := os.Stat("/bin/bash"); err == nil {
		os.Setenv("SHELL", "/bin/bash")
	}

	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(g.Close(code))
}

// newTestWorkspaceManager also returns the underlying store: newTestWSServer
// needs it to back the /ws API's runs.Registry persistence with the same
// database wm's tasks live in (runs.task_id references tasks(id), enforced
// via the foreign_keys pragma -- see store.sqliteDSN).
func newTestWorkspaceManager(t *testing.T) (*workspace.Manager, *store.Store) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("store.Close() error = %v", err)
		}
	})
	return workspace.New(s), s
}

// newTestRepo creates a real git repository in a temp dir with one commit,
// so worktree creation (via workspace.Manager.CreateTask) has a commit to
// branch from.
func newTestRepo(t *testing.T) string {
	t.Helper()
	// Workspace paths are canonical, including macOS /tmp symlinks.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	runGitT(t, dir, "init")
	runGitT(t, dir, "config", "core.autocrlf", "false")
	runGitT(t, dir, "config", "user.email", "test@example.com")
	runGitT(t, dir, "config", "user.name", "Test")

	readme := filepath.Join(dir, "README.md")
	if err := os.WriteFile(readme, []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGitT(t, dir, "add", "README.md")
	runGitT(t, dir, "commit", "-m", "initial commit")

	return dir
}

func runGitT(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, stderr.String())
	}
}

// newTestTask creates a workspace and a task with a real git worktree, and
// (if scenario is non-empty) writes it as the "scenario" file inside the
// worktree for the fake agent to read -- see internal/taskrunner/fakeagent.
func newTestTask(t *testing.T, wm *workspace.Manager, scenario string) store.Task {
	t.Helper()

	repo := newTestRepo(t)
	ws, err := wm.CreateWorkspace(repo, "W", "hard", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}
	task, err := wm.CreateTask(ws.ID, nil, "Task")
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}

	if scenario != "" {
		if err := os.WriteFile(filepath.Join(*task.WorktreePath, "scenario"), []byte(scenario), 0o644); err != nil {
			t.Fatalf("write scenario file: %v", err)
		}
	}

	return task
}

func newTestRunner(wm *workspace.Manager) *taskrunner.Runner {
	return taskrunner.New(wm, taskrunner.WithACPCommand(taskrunner.ProviderGLM, []string{fakeACPAgentPath}))
}

func newTestWSServer(t *testing.T, wm *workspace.Manager, runner *taskrunner.Runner, db *store.Store, token string) *httptest.Server {
	t.Helper()
	api, err := New(wm, newTestAccountsRegistry(t), runner, db, token)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	return srv
}

func newTestWSServerWithAccounts(t *testing.T, wm *workspace.Manager, accounts *accounts.Registry, runner *taskrunner.Runner, db *store.Store, token string) *httptest.Server {
	t.Helper()
	api, err := New(wm, accounts, runner, db, token)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	t.Cleanup(api.Close)
	srv := httptest.NewServer(api.Handler)
	t.Cleanup(srv.Close)
	return srv
}

func newTestAccountsRegistry(t *testing.T) *accounts.Registry {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "accounts.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("store.Close() error = %v", err)
		}
	})
	return accounts.New(s)
}

func dialWS(t *testing.T, srv *httptest.Server, token string) *websocket.Conn {
	t.Helper()
	u := "ws" + srv.URL[len("http"):] + "/ws?token=" + token
	ws, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatalf("dial %s: %v", u, err)
	}
	t.Cleanup(func() { ws.Close() })
	return ws
}

func sendRequest(t *testing.T, ws *websocket.Conn, id, method string, params any) {
	t.Helper()
	raw := marshalOrNull(params)
	data, err := json.Marshal(envelope{ID: id, Method: method, Params: raw})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	if err := ws.WriteMessage(websocket.TextMessage, data); err != nil {
		t.Fatalf("WriteMessage() error = %v", err)
	}
}

func sendCancel(t *testing.T, ws *websocket.Conn, id string) {
	t.Helper()
	raw := marshalOrNull(cancelParams{ID: id})
	data, err := json.Marshal(envelope{Method: "task.cancel", Params: raw})
	if err != nil {
		t.Fatalf("marshal cancel: %v", err)
	}
	if err := ws.WriteMessage(websocket.TextMessage, data); err != nil {
		t.Fatalf("WriteMessage() error = %v", err)
	}
}

// readEnvelopeFor reads messages off ws, discarding any not addressed to
// id, until one addressed to id arrives or timeout elapses. Tests use this
// instead of assuming the very next message on the wire is theirs, since a
// single connection can have other requests' responses/events interleaved
// on it.
func readEnvelopeFor(t *testing.T, ws *websocket.Conn, id string, timeout time.Duration) envelope {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			t.Fatalf("timed out waiting for a message with id %q", id)
		}
		if err := ws.SetReadDeadline(deadline); err != nil {
			t.Fatalf("SetReadDeadline() error = %v", err)
		}
		_, data, err := ws.ReadMessage()
		if err != nil {
			t.Fatalf("ReadMessage() error = %v (waiting for id %q)", err, id)
		}
		var env envelope
		if err := json.Unmarshal(data, &env); err != nil {
			// Not an RPC message -- e.g. an ADR-0005 event notification
			// ({"event": {...}}, whose "event" is an object this envelope
			// type can't decode). Skip it; this helper only wants messages
			// addressed to id.
			continue
		}
		if env.ID == id {
			return env
		}
	}
}

// readEnvelopesFor reads until a message has arrived for each of ids and
// returns them by id. Use it instead of consecutive readEnvelopeFor calls
// when the responses can arrive in either order: readEnvelopeFor discards
// every message not addressed to the id it waits for.
func readEnvelopesFor(t *testing.T, ws *websocket.Conn, ids []string, timeout time.Duration) map[string]envelope {
	t.Helper()
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	got := make(map[string]envelope, len(ids))
	if err := ws.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		t.Fatalf("SetReadDeadline() error = %v", err)
	}
	for len(got) < len(want) {
		_, data, err := ws.ReadMessage()
		if err != nil {
			t.Fatalf("ReadMessage() error = %v (waiting for ids %v, have %d)", err, ids, len(got))
		}
		var env envelope
		if json.Unmarshal(data, &env) != nil {
			continue // an ADR-0005 event notification, not an RPC message
		}
		if want[env.ID] {
			if _, seen := got[env.ID]; !seen {
				got[env.ID] = env
			}
		}
	}
	return got
}

// expectNoMoreMessages asserts that no message for id arrives on ws within
// timeout, proving a request that already got its terminal response
// doesn't also emit a later, duplicate one.
func expectNoMoreMessages(t *testing.T, ws *websocket.Conn, id string, timeout time.Duration) {
	t.Helper()
	if err := ws.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		t.Fatalf("SetReadDeadline() error = %v", err)
	}
	_, data, err := ws.ReadMessage()
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return
	}
	if err != nil {
		t.Fatalf("ReadMessage() error = %v, want a read timeout", err)
	}
	var env envelope
	_ = json.Unmarshal(data, &env)
	if env.ID == id {
		t.Fatalf("received an unexpected extra message for id %q: %s", id, data)
	}
}

func TestServer_AccountAddListRoundTrip(t *testing.T) {
	t.Parallel()
	s, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	wm := workspace.New(s)
	registry := accounts.New(s)
	srv := newTestWSServerWithAccounts(t, wm, registry, nil, s, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "account.add", map[string]any{
		"provider": "anthropic", "label": "personal",
		"credential": `{"access_token":"access-test","refresh_token":"refresh-test","expires_at":"2030-01-02T03:04:05Z"}`,
	})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("account.add error = %v", resp.Error.Message)
	}
	if bytes.Contains(resp.Result, []byte("refresh-test")) || bytes.Contains(resp.Result, []byte("access-test")) {
		t.Fatalf("account.add returned credential material: %s", resp.Result)
	}
	var created accountResult
	if err := json.Unmarshal(resp.Result, &created); err != nil {
		t.Fatalf("decode account.add result: %v", err)
	}
	if created.CredentialType != accounts.CredentialTypeOAuth {
		t.Fatalf("credential type = %q, want %q", created.CredentialType, accounts.CredentialTypeOAuth)
	}
	stored, err := registry.Get(created.ID)
	if err != nil {
		t.Fatalf("registry.Get() error = %v", err)
	}
	if stored.OAuth == nil || stored.OAuth.RefreshToken != "refresh-test" {
		t.Fatalf("stored OAuth = %+v, want refresh credential", stored.OAuth)
	}

	sendRequest(t, ws, "2", "account.list", nil)
	resp = readEnvelopeFor(t, ws, "2", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("account.list error = %v", resp.Error.Message)
	}
	if bytes.Contains(resp.Result, []byte("refresh-test")) {
		t.Fatalf("account.list returned credential material: %s", resp.Result)
	}
	var listed []accountResult
	if err := json.Unmarshal(resp.Result, &listed); err != nil {
		t.Fatalf("decode account.list result: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != created.ID {
		t.Fatalf("account.list = %+v, want account %d", listed, created.ID)
	}
}

func TestServer_AccountAddWithBaseURL(t *testing.T) {
	t.Parallel()
	s, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	wm := workspace.New(s)
	registry := accounts.New(s)
	srv := newTestWSServerWithAccounts(t, wm, registry, nil, s, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "account.add", map[string]any{
		"provider": "anthropic", "label": "local",
		"credential": "sk-ant-test", "baseUrl": "http://127.0.0.1:8080",
	})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("account.add error = %v", resp.Error.Message)
	}
	var created accountResult
	if err := json.Unmarshal(resp.Result, &created); err != nil {
		t.Fatalf("decode account.add result: %v", err)
	}
	stored, err := registry.Get(created.ID)
	if err != nil {
		t.Fatalf("registry.Get() error = %v", err)
	}
	if stored.APIKey == nil || stored.APIKey.BaseURL != "http://127.0.0.1:8080" {
		t.Fatalf("stored APIKey = %+v, want base_url http://127.0.0.1:8080", stored.APIKey)
	}
}

func TestServer_AccountAddRejectsInvalidBaseURL(t *testing.T) {
	t.Parallel()
	s, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	wm := workspace.New(s)
	registry := accounts.New(s)
	srv := newTestWSServerWithAccounts(t, wm, registry, nil, s, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "account.add", map[string]any{
		"provider": "anthropic", "label": "local",
		"credential": "sk-ant-test", "baseUrl": "http://example.com",
	})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error == nil {
		t.Fatalf("account.add with non-loopback http base_url succeeded, want error")
	}
}

func TestServer_WorkspaceSpaceTaskCRUDRoundTrip(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	repo := newTestRepo(t)

	sendRequest(t, ws, "1", "workspace.create", map[string]any{
		"path": repo, "title": "W1", "routingPolicy": "hard", "accountIds": []int64{},
	})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("workspace.create error = %v", resp.Error.Message)
	}
	var createdWorkspace store.Workspace
	if err := json.Unmarshal(resp.Result, &createdWorkspace); err != nil {
		t.Fatalf("decode workspace.create result: %v", err)
	}
	if createdWorkspace.Title != "W1" {
		t.Fatalf("workspace.Title = %q, want %q", createdWorkspace.Title, "W1")
	}

	sendRequest(t, ws, "2", "workspace.list", nil)
	resp = readEnvelopeFor(t, ws, "2", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("workspace.list error = %v", resp.Error.Message)
	}
	var workspaces []store.Workspace
	if err := json.Unmarshal(resp.Result, &workspaces); err != nil {
		t.Fatalf("decode workspace.list result: %v", err)
	}
	if len(workspaces) != 1 {
		t.Fatalf("got %d workspaces, want 1", len(workspaces))
	}

	sendRequest(t, ws, "3", "workspace.get", map[string]any{"id": createdWorkspace.ID})
	resp = readEnvelopeFor(t, ws, "3", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("workspace.get error = %v", resp.Error.Message)
	}
	var gotWorkspace store.Workspace
	if err := json.Unmarshal(resp.Result, &gotWorkspace); err != nil {
		t.Fatalf("decode workspace.get result: %v", err)
	}
	if gotWorkspace.ID != createdWorkspace.ID {
		t.Fatalf("workspace.get id = %d, want %d", gotWorkspace.ID, createdWorkspace.ID)
	}

	sendRequest(t, ws, "4", "space.create", map[string]any{
		"workspaceId": createdWorkspace.ID, "title": "S1", "envData": "{}",
	})
	resp = readEnvelopeFor(t, ws, "4", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("space.create error = %v", resp.Error.Message)
	}
	var createdSpace store.Space
	if err := json.Unmarshal(resp.Result, &createdSpace); err != nil {
		t.Fatalf("decode space.create result: %v", err)
	}

	sendRequest(t, ws, "5", "space.list", map[string]any{"workspaceId": createdWorkspace.ID})
	resp = readEnvelopeFor(t, ws, "5", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("space.list error = %v", resp.Error.Message)
	}
	var spaces []store.Space
	if err := json.Unmarshal(resp.Result, &spaces); err != nil {
		t.Fatalf("decode space.list result: %v", err)
	}
	if len(spaces) != 1 {
		t.Fatalf("got %d spaces, want 1", len(spaces))
	}

	sendRequest(t, ws, "6", "space.get", map[string]any{"id": createdSpace.ID})
	resp = readEnvelopeFor(t, ws, "6", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("space.get error = %v", resp.Error.Message)
	}

	sendRequest(t, ws, "7", "task.create", map[string]any{
		"workspaceId": createdWorkspace.ID, "title": "T1",
	})
	resp = readEnvelopeFor(t, ws, "7", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("task.create error = %v", resp.Error.Message)
	}
	var createdTask store.Task
	if err := json.Unmarshal(resp.Result, &createdTask); err != nil {
		t.Fatalf("decode task.create result: %v", err)
	}

	sendRequest(t, ws, "8", "task.list", map[string]any{"workspaceId": createdWorkspace.ID})
	resp = readEnvelopeFor(t, ws, "8", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("task.list error = %v", resp.Error.Message)
	}
	var tasks []store.Task
	if err := json.Unmarshal(resp.Result, &tasks); err != nil {
		t.Fatalf("decode task.list result: %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("got %d tasks, want 1", len(tasks))
	}

	sendRequest(t, ws, "9", "task.get", map[string]any{"id": createdTask.ID})
	resp = readEnvelopeFor(t, ws, "9", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("task.get error = %v", resp.Error.Message)
	}

	sendRequest(t, ws, "9b", "task.move", map[string]any{"id": createdTask.ID, "spaceId": createdSpace.ID})
	resp = readEnvelopeFor(t, ws, "9b", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("task.move error = %v", resp.Error.Message)
	}
	var movedTask store.Task
	if err := json.Unmarshal(resp.Result, &movedTask); err != nil {
		t.Fatalf("decode task.move result: %v", err)
	}
	if movedTask.SpaceID == nil || *movedTask.SpaceID != createdSpace.ID {
		t.Fatalf("task.move: SpaceID = %v, want %d", movedTask.SpaceID, createdSpace.ID)
	}

	sendRequest(t, ws, "10", "task.archive", map[string]any{"id": createdTask.ID})
	resp = readEnvelopeFor(t, ws, "10", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("task.archive error = %v", resp.Error.Message)
	}
	var archivedTask store.Task
	if err := json.Unmarshal(resp.Result, &archivedTask); err != nil {
		t.Fatalf("decode task.archive result: %v", err)
	}
	if archivedTask.ArchivedAt == nil {
		t.Fatal("task.archive: ArchivedAt is nil, want set")
	}
}

// TestServer_WorkspaceDelete_HappyPath proves workspace.delete round-trips
// over a real WebSocket connection: it reports the actual counts removed,
// and a following workspace.list/task.list no longer show the removed rows.
func TestServer_WorkspaceDelete_HappyPath(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	srv := newTestWSServer(t, wm, nil, db, "tok")
	ws := dialWS(t, srv, "tok")
	repo := newTestRepo(t)

	createdWorkspace, err := wm.CreateWorkspace(repo, "W1", "hard", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}
	createdSpace, err := wm.CreateSpace(createdWorkspace.ID, "S1", "{}")
	if err != nil {
		t.Fatalf("CreateSpace() error = %v", err)
	}
	spaceID := createdSpace.ID
	if _, err := wm.CreateTask(createdWorkspace.ID, &spaceID, "in space"); err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	if _, err := wm.CreateTask(createdWorkspace.ID, nil, "ungrouped"); err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}

	sendRequest(t, ws, "1", "workspace.delete", map[string]any{"id": createdWorkspace.ID})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("workspace.delete error = %v", resp.Error.Message)
	}
	var summary deleteSummaryResult
	if err := json.Unmarshal(resp.Result, &summary); err != nil {
		t.Fatalf("decode workspace.delete result: %v", err)
	}
	if summary.TasksRemoved != 2 || summary.SpacesRemoved != 1 {
		t.Fatalf("workspace.delete summary = %+v, want {TasksRemoved: 2, SpacesRemoved: 1}", summary)
	}

	sendRequest(t, ws, "2", "workspace.list", nil)
	resp = readEnvelopeFor(t, ws, "2", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("workspace.list error = %v", resp.Error.Message)
	}
	var workspaces []store.Workspace
	if err := json.Unmarshal(resp.Result, &workspaces); err != nil {
		t.Fatalf("decode workspace.list result: %v", err)
	}
	if len(workspaces) != 0 {
		t.Fatalf("workspace.list after delete = %+v, want empty", workspaces)
	}
}

// TestServer_WorkspaceDelete_Nonexistent proves deleting a workspace that
// doesn't exist surfaces as a clear RPC error, not a silent success.
func TestServer_WorkspaceDelete_Nonexistent(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	srv := newTestWSServer(t, wm, nil, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "workspace.delete", map[string]any{"id": 999})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error == nil {
		t.Fatal("workspace.delete(nonexistent) error = nil, want an error")
	}
}

// TestServer_SpaceDelete_HappyPath proves space.delete round-trips over a
// real WebSocket connection: it reports the actual task count removed, and
// a following task.list no longer shows the removed tasks, while the
// workspace itself and any other space/task survive.
func TestServer_SpaceDelete_HappyPath(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	srv := newTestWSServer(t, wm, nil, db, "tok")
	ws := dialWS(t, srv, "tok")
	repo := newTestRepo(t)

	createdWorkspace, err := wm.CreateWorkspace(repo, "W1", "hard", nil)
	if err != nil {
		t.Fatalf("CreateWorkspace() error = %v", err)
	}
	createdSpace, err := wm.CreateSpace(createdWorkspace.ID, "S1", "{}")
	if err != nil {
		t.Fatalf("CreateSpace() error = %v", err)
	}
	spaceID := createdSpace.ID
	if _, err := wm.CreateTask(createdWorkspace.ID, &spaceID, "in space"); err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}
	survivor, err := wm.CreateTask(createdWorkspace.ID, nil, "ungrouped")
	if err != nil {
		t.Fatalf("CreateTask() error = %v", err)
	}

	sendRequest(t, ws, "1", "space.delete", map[string]any{"id": createdSpace.ID})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("space.delete error = %v", resp.Error.Message)
	}
	var summary deleteSummaryResult
	if err := json.Unmarshal(resp.Result, &summary); err != nil {
		t.Fatalf("decode space.delete result: %v", err)
	}
	if summary.TasksRemoved != 1 || summary.SpacesRemoved != 1 {
		t.Fatalf("space.delete summary = %+v, want {TasksRemoved: 1, SpacesRemoved: 1}", summary)
	}

	sendRequest(t, ws, "2", "task.list", map[string]any{"workspaceId": createdWorkspace.ID})
	resp = readEnvelopeFor(t, ws, "2", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("task.list error = %v", resp.Error.Message)
	}
	var tasks []store.Task
	if err := json.Unmarshal(resp.Result, &tasks); err != nil {
		t.Fatalf("decode task.list result: %v", err)
	}
	if len(tasks) != 1 || tasks[0].ID != survivor.ID {
		t.Fatalf("task.list after delete = %+v, want only the ungrouped survivor %d", tasks, survivor.ID)
	}
}

// TestServer_SpaceDelete_Nonexistent proves deleting a space that doesn't
// exist surfaces as a clear RPC error, not a silent success.
func TestServer_SpaceDelete_Nonexistent(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	srv := newTestWSServer(t, wm, nil, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "space.delete", map[string]any{"id": 999})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error == nil {
		t.Fatal("space.delete(nonexistent) error = nil, want an error")
	}
}

// TestServer_FsListDir_HappyPath proves fs.listDir round-trips over a real
// WebSocket connection: it lists a directory's real subdirectories,
// flagging the one that's a git repo.
func TestServer_FsListDir_HappyPath(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	srv := newTestWSServer(t, wm, nil, db, "tok")
	ws := dialWS(t, srv, "tok")

	repo := newTestRepo(t)
	if err := os.Mkdir(filepath.Join(repo, "plain"), 0o755); err != nil {
		t.Fatalf("mkdir plain: %v", err)
	}

	sendRequest(t, ws, "1", "fs.listDir", map[string]any{"path": repo})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("fs.listDir error = %v", resp.Error.Message)
	}
	var result fsListDirResult
	if err := json.Unmarshal(resp.Result, &result); err != nil {
		t.Fatalf("decode fs.listDir result: %v", err)
	}
	if len(result.Entries) != 1 || result.Entries[0].Name != "plain" {
		t.Fatalf("fs.listDir entries = %+v, want [plain]", result.Entries)
	}
	if result.Entries[0].IsGitRepo {
		t.Errorf("plain.IsGitRepo = true, want false")
	}
}

// TestServer_FsListDir_NonexistentPath proves an unlistable path surfaces
// as an RPC error over the wire, not a panic or an empty success.
func TestServer_FsListDir_NonexistentPath(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	srv := newTestWSServer(t, wm, nil, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "fs.listDir", map[string]any{
		"path": filepath.Join(t.TempDir(), "does-not-exist"),
	})
	resp := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if resp.Error == nil {
		t.Fatal("fs.listDir(nonexistent) error = nil, want an error")
	}
}

func TestServer_AuthRejection(t *testing.T) {
	t.Parallel()
	_, db := newTestWorkspaceManager(t)
	srv := newTestWSServer(t, nil, nil, db, "correct-token")

	tests := []struct {
		name  string
		token string
	}{
		{name: "missing token", token: ""},
		{name: "wrong token", token: "wrong"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u := "ws" + srv.URL[len("http"):] + "/ws"
			if tt.token != "" {
				u += "?token=" + tt.token
			}
			_, resp, err := websocket.DefaultDialer.Dial(u, nil)
			if err == nil {
				t.Fatal("Dial() error = nil, want a rejected upgrade")
			}
			if resp == nil {
				t.Fatalf("Dial() error = %v, want an HTTP response", err)
			}
			if resp.StatusCode != 401 {
				t.Fatalf("status = %d, want 401", resp.StatusCode)
			}
		})
	}
}

func TestServer_ConcurrentInFlightRequests(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "prompt", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})

	chunk := readEnvelopeFor(t, ws, "prompt", 5*time.Second)
	if chunk.Event != "chunk" {
		t.Fatalf("first message for prompt = %+v, want a chunk event", chunk)
	}
	var chunkParams taskChunkParams
	if err := json.Unmarshal(chunk.Params, &chunkParams); err != nil {
		t.Fatalf("decode chunk params: %v", err)
	}
	if chunkParams.Text != "before hang" {
		t.Fatalf("chunk text = %q, want %q", chunkParams.Text, "before hang")
	}

	// task.prompt is now mid-turn and will not produce anything else for an
	// hour (the fake agent's "hang" scenario). workspace.list on the same
	// connection must still be answered promptly, proving one connection
	// truly multiplexes concurrent in-flight requests rather than
	// serializing behind whichever request arrived first.
	sendRequest(t, ws, "list", "workspace.list", nil)
	resp := readEnvelopeFor(t, ws, "list", 5*time.Second)
	if resp.Error != nil {
		t.Fatalf("workspace.list error = %v", resp.Error.Message)
	}

	sendCancel(t, ws, "prompt")
	term := readEnvelopeFor(t, ws, "prompt", 5*time.Second)
	if term.Error == nil {
		t.Fatal("task.prompt after cancel: error = nil, want an error")
	}
}

// TestServer_TaskPromptStreamsIncrementally proves task.prompt forwards
// each chunk as it arrives rather than buffering until the turn completes:
// the fake agent's "hang" scenario sends one chunk and then blocks for an
// hour, so receiving that chunk within the test's read deadline is only
// possible if it was delivered as its own message, not queued behind a
// response the agent will never send in time.
func TestServer_TaskPromptStreamsIncrementally(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})

	chunk := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if chunk.Event != "chunk" {
		t.Fatalf("got %+v, want a chunk event", chunk)
	}
	var chunkParams taskChunkParams
	if err := json.Unmarshal(chunk.Params, &chunkParams); err != nil {
		t.Fatalf("decode chunk params: %v", err)
	}
	if chunkParams.Text != "before hang" {
		t.Fatalf("chunk text = %q, want %q", chunkParams.Text, "before hang")
	}

	sendCancel(t, ws, "1")
	term := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if term.Error == nil {
		t.Fatal("task.prompt after cancel: error = nil, want an error")
	}
}

// TestServer_TaskCancel_StopsRunningTurn proves task.cancel both stops an
// in-progress turn promptly (rather than the client having to wait out the
// fake agent's hour-long hang) and produces exactly one terminal message
// for the cancelled request's id, no duplicate or late second one.
func TestServer_TaskCancel_StopsRunningTurn(t *testing.T) {
	t.Parallel()
	wm, db := newTestWorkspaceManager(t)
	task := newTestTask(t, wm, "hang")
	runner := newTestRunner(wm)
	srv := newTestWSServer(t, wm, runner, db, "tok")
	ws := dialWS(t, srv, "tok")

	sendRequest(t, ws, "1", "task.prompt", map[string]any{
		"taskId": task.ID, "provider": "glm", "prompt": "hi",
	})

	chunk := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if chunk.Event != "chunk" {
		t.Fatalf("got %+v, want a chunk event", chunk)
	}

	start := time.Now()
	sendCancel(t, ws, "1")
	term := readEnvelopeFor(t, ws, "1", 5*time.Second)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("cancel took %s to take effect, want well under the fake agent's 1h hang", elapsed)
	}
	if term.Event != "" {
		t.Fatalf("got another event %+v after cancel, want the terminal response", term)
	}
	if term.Error == nil {
		t.Fatal("task.prompt after cancel: error = nil, want an error")
	}

	expectNoMoreMessages(t, ws, "1", time.Second)
}
