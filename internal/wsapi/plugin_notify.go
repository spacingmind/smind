package wsapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/plugins/host"
	"github.com/spacingmind/smind/internal/store"
)

// inbox.notify (#1426, capability ui.notify): a plugin puts one line of text
// in the Human's Inbox. It is a native plugin-session method, not a wsapi
// method. A notice is text only: it carries no button, no command and no link
// smind acts on, so a plugin can tell the Human that a step is theirs (a PR
// merged, an update is waiting) but cannot make smind do that step. The text
// goes through the plugin redactor, is clipped, and the method is rate limited
// per plugin. A repeated key is answered with the stored notice and adds
// nothing, so a poller that asks twice raises one Inbox item.

const (
	CapUINotify         = "ui.notify"
	pluginRPCInboxNotif = "inbox.notify"

	pluginNoticesPerHour     = 10
	maxPluginNoticeKeyBytes  = 128
	maxPluginNoticeTitleRune = 120
	maxPluginNoticeBodyRune  = inbox.MaxSummary
)

// noticeLimiter counts accepted notices per plugin in a one-hour window.
type noticeLimiter struct {
	mu   sync.Mutex
	now  func() time.Time
	seen map[string][]time.Time
}

func newNoticeLimiter() *noticeLimiter {
	return &noticeLimiter{now: time.Now, seen: map[string][]time.Time{}}
}

// allow reports whether one more notice fits; it records nothing (record does
// that once a notice is really added, so a repeated key costs no budget).
func (l *noticeLimiter) allow(plugin string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	ts := trimWindow(l.seen[plugin], now, time.Hour)
	l.seen[plugin] = ts
	if len(ts) >= pluginNoticesPerHour {
		return false, ts[0].Add(time.Hour).Sub(now)
	}
	return true, 0
}

func (l *noticeLimiter) record(plugin string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seen[plugin] = append(l.seen[plugin], l.now())
}

// pluginNotifier stores notices and pokes the Inbox.
type pluginNotifier struct {
	db   *store.Store
	lim  *noticeLimiter
	poke func()
}

// bindNotifier installs what inbox.notify needs.
func (r *pluginRegistry) bindNotifier(n *pluginNotifier) {
	r.mu.Lock()
	r.notifier = n
	r.mu.Unlock()
}

type inboxNotifyResult struct {
	Key   string `json:"key"`
	Added bool   `json:"added"`
}

func clipNotice(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-3]) + "..."
}

// notify resolves inbox.notify.
func (s *pluginSession) notify(params json.RawMessage) (any, *host.RPCError) {
	if len(params) == 0 || string(params) == "null" {
		params = json.RawMessage("{}")
	}
	var p struct {
		Key   string `json:"key"`
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	dec := json.NewDecoder(bytes.NewReader(params))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, rpcErr(host.ErrCodeInvalidParams, "inbox.notify: params are {key, title, body}; no other field is accepted", nil)
	}
	p.Key, p.Title = strings.TrimSpace(p.Key), strings.TrimSpace(p.Title)
	if p.Key == "" || len(p.Key) > maxPluginNoticeKeyBytes || !utf8.ValidString(p.Key) {
		return nil, rpcErr(host.ErrCodeInvalidParams, fmt.Sprintf("inbox.notify: key is required, at most %d bytes", maxPluginNoticeKeyBytes), nil)
	}
	if p.Title == "" {
		return nil, rpcErr(host.ErrCodeInvalidParams, "inbox.notify: title is required", nil)
	}
	s.reg.mu.RLock()
	n, red := s.reg.notifier, s.reg.red
	s.reg.mu.RUnlock()
	if n == nil || n.db == nil || red == nil {
		return nil, rpcErr(host.ErrCodeMethodNotFound, "method inbox.notify is not available", nil)
	}
	title := clipNotice(strings.Join(strings.Fields(red.String(p.Title)), " "), maxPluginNoticeTitleRune)
	body := clipNotice(strings.TrimSpace(red.String(p.Body)), maxPluginNoticeBodyRune)
	ok, wait := n.lim.allow(s.id)
	if !ok {
		return nil, rpcErr(host.ErrCodeRateLimited, fmt.Sprintf("inbox.notify refused: plugin %s sent %d notices in the last hour (limit %d per hour); retry in %s", s.id, pluginNoticesPerHour, pluginNoticesPerHour, retryIn(wait)), nil)
	}
	stored, added, err := n.db.AddPluginNotice(s.id, p.Key, title, body, time.Now())
	if err != nil {
		return nil, rpcErr(host.ErrCodeInternal, "inbox.notify: the notice could not be stored", nil)
	}
	if added {
		n.lim.record(s.id)
		if n.poke != nil {
			n.poke()
		}
	}
	return inboxNotifyResult{Key: inbox.PluginNoticeKey(stored.ID), Added: added}, nil
}
