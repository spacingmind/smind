package wsapi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/plugins"
	"github.com/spacingmind/smind/internal/plugins/host"
	"github.com/spacingmind/smind/internal/store"
)

// noticeHarness is a bound registry with a real store, a fake clock on the
// inbox.notify limiter and a poke counter.
type noticeHarness struct {
	reg   *pluginRegistry
	db    *store.Store
	now   time.Time
	pokes int
}

func newNoticeHarness(t *testing.T) *noticeHarness {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	h := &noticeHarness{db: db, now: time.Unix(1_700_000_000, 0)}
	h.reg = newPluginRegistry()
	h.reg.bind(map[string]handlerFunc{}, newEventBus())
	lim := newNoticeLimiter()
	lim.now = func() time.Time { return h.now }
	h.reg.bindNotifier(&pluginNotifier{db: db, lim: lim, poke: func() { h.pokes++ }})
	return h
}

func (h *noticeHarness) session(id string, caps ...string) host.Session {
	return h.reg.Open(host.Plugin{ID: id, Capabilities: caps}, func(string, any) error { return nil })
}

func notifyCall(s host.Session, params string) (any, *host.RPCError) {
	return s.Request(context.Background(), "inbox.notify", json.RawMessage(params))
}

func TestPluginNotify_NeedsCapability(t *testing.T) {
	h := newNoticeHarness(t)
	_, rerr := notifyCall(h.session("demo"), `{"key":"a","title":"t"}`)
	if rerr == nil || rerr.Code != host.ErrCodeForbidden || !strings.Contains(rerr.Message, "ui.notify") {
		t.Fatalf("without ui.notify: %+v", rerr)
	}
}

func TestPluginNotify_AddsOneTextOnlyInboxItem(t *testing.T) {
	h := newNoticeHarness(t)
	s := h.session("deploy", CapUINotify)
	if _, rerr := notifyCall(s, `{"key":"a","title":"t","run":"smind update"}`); rerr == nil || rerr.Code != host.ErrCodeInvalidParams {
		t.Fatalf("an unknown field must be refused: %+v", rerr)
	}
	if _, rerr := notifyCall(s, `{"key":"","title":"t"}`); rerr == nil || rerr.Code != host.ErrCodeInvalidParams {
		t.Fatalf("an empty key must be refused: %+v", rerr)
	}
	res, rerr := notifyCall(s, `{"key":"merged:7:abc","title":"PR #7   merged","body":"The update is yours to run: smind update --from-source"}`)
	if rerr != nil || !res.(inboxNotifyResult).Added {
		t.Fatalf("notify = %+v, %+v", res, rerr)
	}
	again, rerr := notifyCall(s, `{"key":"merged:7:abc","title":"other"}`)
	if rerr != nil || again.(inboxNotifyResult).Added || again.(inboxNotifyResult).Key != res.(inboxNotifyResult).Key {
		t.Fatalf("a repeated key = %+v, %+v; want the same key, not added", again, rerr)
	}
	if h.pokes != 1 {
		t.Fatalf("inbox poked %d times, want 1", h.pokes)
	}
	svc := &inbox.Service{DB: h.db, PluginNotices: func() []store.PluginNotice { ns, _ := h.db.ListPluginNotices(); return ns }}
	items, err := svc.List(inbox.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	it := items[0]
	if it.Kind != inbox.KindPluginNotice || it.Title != "[plugin deploy] PR #7 merged" || it.Action != nil || it.Links.PluginID != "deploy" {
		t.Fatalf("item = %+v; want a text-only plugin_notice", it)
	}
	if err := svc.Resolve([]string{it.Key}, "human"); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if items, err := svc.List(inbox.Filter{}); err != nil || len(items) != 0 {
		t.Fatalf("after resolve = %+v, %v", items, err)
	}
}

func TestPluginNotify_RateLimitedPerPlugin(t *testing.T) {
	h := newNoticeHarness(t)
	s := h.session("chatty", CapUINotify)
	for i := 0; i < pluginNoticesPerHour; i++ {
		if _, rerr := notifyCall(s, `{"key":"k`+string(rune('a'+i))+`","title":"t"}`); rerr != nil {
			t.Fatalf("notice %d: %+v", i, rerr)
		}
	}
	if _, rerr := notifyCall(s, `{"key":"over","title":"t"}`); rerr == nil || rerr.Code != host.ErrCodeRateLimited {
		t.Fatalf("past the limit: %+v", rerr)
	}
	if _, rerr := notifyCall(h.session("quiet", CapUINotify), `{"key":"a","title":"t"}`); rerr != nil {
		t.Fatalf("another plugin has its own budget: %+v", rerr)
	}
	h.now = h.now.Add(time.Hour)
	if _, rerr := notifyCall(s, `{"key":"later","title":"t"}`); rerr != nil {
		t.Fatalf("an hour later: %+v", rerr)
	}
}

// TestDeployOnMergePlugin_NoCapability_InboxOnly installs the shipped
// deploy-on-merge example: told that its pull request merged, it adds one
// Inbox notice and runs nothing; it declares ui.notify and nothing else.
func TestDeployOnMergePlugin_NoCapability_InboxOnly(t *testing.T) {
	examplePython(t)
	e := newProcEnv(t)
	src, err := filepath.Abs("../../plugin-examples/deploy-on-merge")
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.call("plugin.install", localRC(), map[string]any{"source": src})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	info := res.(plugins.Info)
	if got := strings.Join(info.Consent.Capabilities, ","); got != CapUINotify {
		t.Fatalf("capabilities = %q, want only ui.notify", got)
	}
	if _, err := e.call("plugin.enable", localRC(), map[string]any{"id": "deploy-on-merge", "confirm": info.Consent.Fingerprint}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	e.waitRunning(t, "deploy-on-merge")
	pull := map[string]any{"pull": map[string]any{"number": 42, "merged": true, "merge_commit_sha": "0123456789abcdef", "base": map[string]any{"ref": "develop"}}}
	for i := 0; i < 2; i++ {
		got, err := e.pcall(relayRC(), "deploy-on-merge", "check", pull)
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		var r struct{ Merged, Notified bool }
		if err := json.Unmarshal(got, &r); err != nil || !r.Merged || r.Notified != (i == 0) {
			t.Fatalf("check %d = %s", i, got)
		}
	}
	ns, err := e.db.ListPluginNotices()
	if err != nil || len(ns) != 1 {
		t.Fatalf("notices = %+v, %v; want exactly one", ns, err)
	}
	if ns[0].PluginID != "deploy-on-merge" || ns[0].Title != "PR #42 merged into develop" || !strings.Contains(ns[0].Body, "smind update --from-source") {
		t.Fatalf("notice = %+v", ns[0])
	}
}

// TestBoardSyncPlugin_PRReferencesIssue_InProgress runs the shipped
// board-sync example's rule: an open pull request that closes an issue moves
// it to In Progress, a closed issue moves to Done, a closed pull request
// moves nothing. The plugin declares no capability.
func TestBoardSyncPlugin_PRReferencesIssue_InProgress(t *testing.T) {
	examplePython(t)
	e := newProcEnv(t)
	src, err := filepath.Abs("../../plugin-examples/board-sync")
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.call("plugin.install", localRC(), map[string]any{"source": src})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	info := res.(plugins.Info)
	if len(info.Consent.Capabilities) != 0 {
		t.Fatalf("capabilities = %v, want none", info.Consent.Capabilities)
	}
	if _, err := e.call("plugin.enable", localRC(), map[string]any{"id": "board-sync", "confirm": info.Consent.Fingerprint}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	e.waitRunning(t, "board-sync")
	got, err := e.pcall(relayRC(), "board-sync", "planMoves", map[string]any{
		"issues": []map[string]any{{"number": 3, "state": "closed"}, {"number": 4, "state": "open"}, {"number": 9, "state": "closed", "pull_request": map[string]any{}}},
		"pulls": []map[string]any{
			{"number": 10, "state": "open", "title": "feat: board", "body": "Fixes #4"},
			{"number": 11, "state": "closed", "body": "Closes #5"},
		},
	})
	if err != nil {
		t.Fatalf("planMoves: %v", err)
	}
	var r struct {
		Moves []struct {
			Issue  int
			Status string
		}
	}
	if err := json.Unmarshal(got, &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Moves) != 2 || r.Moves[0].Issue != 3 || r.Moves[0].Status != "Done" || r.Moves[1].Issue != 4 || r.Moves[1].Status != "In Progress" {
		t.Fatalf("moves = %s", got)
	}
	if ns, _ := e.db.ListPluginNotices(); len(ns) != 0 {
		t.Fatalf("board-sync must not touch the Inbox: %+v", ns)
	}
}
