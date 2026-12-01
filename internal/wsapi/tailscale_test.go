package wsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/tailnet"
)

// fakeTailscale stands in for the server's TailscaleManager (which wsapi cannot
// import).
type fakeTailscale struct {
	st          tailnet.Status
	conns       int
	err         error
	applied     int
	persistFail error
}

func (f *fakeTailscale) Status() tailnet.Status { s := f.st; s.Connections = f.conns; return s }
func (f *fakeTailscale) ApplyEnabled(enabled, confirmed bool, persist func() error) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	if !enabled && f.conns > 0 && !confirmed {
		return true, nil
	}
	if err := persist(); err != nil {
		return false, err
	}
	f.applied++
	f.st.Enabled = enabled
	if enabled {
		f.st.State = "on"
	} else {
		f.st.State = "off"
	}
	return false, nil
}

func newTailscaleEnv(t *testing.T) (*configSetEnv, *fakeTailscale) {
	t.Helper()
	e := newConfigSetEnv(t)
	f := &fakeTailscale{st: tailnet.Status{State: "off", Installed: true}}
	e.api.SetTailscale(f)
	return e, f
}

func (e *configSetEnv) tsSet(rc *requestContext, enabled, confirmed bool) (any, error) {
	raw, _ := json.Marshal(map[string]any{"enabled": enabled, "confirmed": confirmed})
	return e.api.hs["daemon.tailscale.set"](context.Background(), rc, raw)
}

func (e *configSetEnv) tsRefused(t *testing.T, rc *requestContext, want string, f *fakeTailscale) {
	t.Helper()
	before := e.file(t)
	res, err := e.tsSet(rc, true, false)
	if err == nil || res != nil {
		t.Fatalf("got (%v, %v), want a refusal", res, err)
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error %q does not contain %q", err, want)
	}
	if string(before) != string(e.file(t)) || f.applied != 0 {
		t.Error("a refused daemon.tailscale.set changed state")
	}
	if a := e.audit(t); len(a) == 0 || !strings.HasPrefix(a[len(a)-1].Outcome, "refused") {
		t.Errorf("no refused audit line: %+v", a)
	}
}

func Test_tailscale_get_status_shape(t *testing.T) {
	e, f := newTailscaleEnv(t)
	f.st = tailnet.Status{Enabled: true, State: "waiting", Installed: true, HasPassword: true}
	call := func(rc *requestContext) map[string]any {
		res, err := e.api.hs["daemon.tailscale.get"](context.Background(), rc, nil)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(res)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	m := call(localRC())
	for _, k := range []string{"enabled", "state", "address", "ip", "installed", "hasPassword", "canSet", "connections"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing %q in %v", k, m)
		}
	}
	if m["canSet"] != true || m["state"] != "waiting" {
		t.Errorf("unexpected %v", m)
	}
	if call(relayRC())["canSet"] != false {
		t.Error("relay caller canSet")
	}
	if call(&requestContext{local: true, channel: ChannelPlain})["canSet"] != false {
		t.Error("non-loopback caller canSet")
	}
	if strings.Contains(strings.ToLower(string(mustJSON(t, m))), "token") {
		t.Error("status carries a secret-like field")
	}
}

func Test_tailscale_get_refuses_run_scoped_caller(t *testing.T) {
	e, _ := newTailscaleEnv(t)
	if res, err := e.api.hs["daemon.tailscale.get"](context.Background(), agentRC(), nil); err == nil || res != nil {
		t.Fatalf("got (%v, %v)", res, err)
	}
}

func Test_tailscale_set_refuses_run_scoped_caller(t *testing.T) {
	e, f := newTailscaleEnv(t)
	e.tsRefused(t, &requestContext{local: true, runScoped: true, channel: ChannelLoopback}, "not available to agents", f)
}

func Test_tailscale_set_refuses_relay_caller(t *testing.T) {
	e, f := newTailscaleEnv(t)
	e.tsRefused(t, &requestContext{local: false, deviceID: "dev-1", channel: ChannelLoopback}, "not over the relay", f)
	e.tsRefused(t, relayRC(), "not over the relay", f)
}

func Test_tailscale_set_refuses_non_loopback_login(t *testing.T) {
	e, f := newTailscaleEnv(t)
	for _, ch := range []Channel{ChannelPlain, ChannelTLS} {
		e.tsRefused(t, &requestContext{local: true, channel: ch}, "loopback", f)
	}
}

func Test_tailscale_set_refuses_proxied_loopback(t *testing.T) {
	e, f := newTailscaleEnv(t)
	e.tsRefused(t, &requestContext{local: true, channel: ChannelLoopback, strictLocal: false}, "loopback", f)
}

func Test_tailscale_set_refused_for_plugin_session(t *testing.T) {
	e := newProcEnv(t)
	reg, calls := newSpyRegistry(t, e)
	sess := openAll(reg)
	defer sess.Close()
	for _, m := range []string{"daemon.tailscale.set", "daemon.tailscale.get", "daemon.setPassword"} {
		res, rerr := sess.Request(context.Background(), m, json.RawMessage(`{"enabled":true}`))
		if rerr == nil || res != nil {
			t.Errorf("%s resolved for a plugin session: %v", m, res)
		} else if !strings.Contains(rerr.Message, "never available to plugins") {
			t.Errorf("%s refused for the wrong reason: %q", m, rerr.Message)
		}
		if n := calls[m]; n != nil && *n != 0 {
			t.Errorf("%s: its handler ran", m)
		}
	}
}

func Test_tailscale_set_persists_and_applies(t *testing.T) {
	e, f := newTailscaleEnv(t)
	res, err := e.tsSet(localRC(), true, false)
	if err != nil {
		t.Fatal(err)
	}
	if v := res.(tailscaleView); !v.Enabled || v.State != "on" || v.ConfirmationRequired {
		t.Fatalf("%+v", v)
	}
	if !strings.Contains(string(e.file(t)), "tailscale") || !strings.Contains(string(e.file(t)), "# my config, hand written") {
		t.Fatalf("not persisted / comments lost:\n%s", e.file(t))
	}
	if f.applied != 1 {
		t.Fatal("not applied")
	}
	ev, err := config.Effective(tailscaleKey)
	if err != nil || ev.Value != "true" {
		t.Fatalf("effective %v %v", ev, err)
	}
	// The key is not writable through config.set.
	e.refused(t, localRC(), tailscaleKey, true, "read-only")
	// Typed errors.
	f.err = tailnet.ErrUnavailable
	if _, err := e.tsSet(localRC(), true, false); err == nil || !strings.Contains(err.Error(), "no Tailscale address") {
		t.Fatalf("unavailable: %v", err)
	}
	f.err = tailnet.ErrMain
	if _, err := e.tsSet(localRC(), true, false); err == nil || !strings.Contains(err.Error(), "main listener") {
		t.Fatalf("main: %v", err)
	}
	f.err = errors.New("x")
}

func Test_tailscale_set_writes_audit_line(t *testing.T) {
	e, _ := newTailscaleEnv(t)
	if _, err := e.tsSet(localRC(), true, false); err != nil {
		t.Fatal(err)
	}
	a := e.audit(t)
	if len(a) != 1 || a[0].Key != tailscaleKey || a[0].Outcome != "ok" || a[0].Caller != "human" || a[0].New != "true" {
		t.Fatalf("%+v", a)
	}
	_, _ = e.tsSet(relayRC(), true, false)
	if a := e.audit(t); len(a) != 2 || a[1].Caller != "relay" || !strings.HasPrefix(a[1].Outcome, "refused") {
		t.Fatalf("%+v", a)
	}
}

func Test_tailscale_set_requires_confirmation_with_connections(t *testing.T) {
	e, f := newTailscaleEnv(t)
	f.st.Enabled, f.st.State, f.conns = true, "on", 2
	res, err := e.tsSet(localRC(), false, false)
	if err != nil {
		t.Fatal(err)
	}
	v := res.(tailscaleView)
	if !v.ConfirmationRequired || !v.Enabled || f.applied != 0 {
		t.Fatalf("%+v applied=%d", v, f.applied)
	}
	if strings.Contains(string(e.file(t)), "tailscale") {
		t.Fatal("persisted without confirmation")
	}
	res, err = e.tsSet(localRC(), false, true)
	if err != nil || res.(tailscaleView).Enabled || f.applied != 1 {
		t.Fatalf("%v %v", res, err)
	}
}

func daemonPasswordCall(e *configSetEnv, rc *requestContext, pw string) (any, error) {
	raw, _ := json.Marshal(map[string]string{"password": pw})
	return e.api.hs["daemon.setPassword"](context.Background(), rc, raw)
}

const goodPassword = "correct horse battery staple"

func Test_daemon_set_password_arms_login_live(t *testing.T) {
	e, _ := newTailscaleEnv(t)
	var armed string
	e.api.SetPasswordArmer(func(h string) { armed = h })
	if _, err := daemonPasswordCall(e, localRC(), goodPassword); err != nil {
		t.Fatal(err)
	}
	if !auth.CheckPassword(armed, goodPassword) {
		t.Fatal("armed hash does not verify")
	}
	if !strings.Contains(string(e.file(t)), "passwordHash") {
		t.Fatal("hash not stored")
	}
}

func Test_daemon_set_password_refused_for_agents_and_remote(t *testing.T) {
	e, _ := newTailscaleEnv(t)
	armed := false
	e.api.SetPasswordArmer(func(string) { armed = true })
	before := e.file(t)
	for _, rc := range []*requestContext{
		{local: true, runScoped: true, channel: ChannelLoopback},
		relayRC(),
		{local: true, channel: ChannelPlain},
		{local: true, channel: ChannelLoopback},
	} {
		if res, err := daemonPasswordCall(e, rc, goodPassword); err == nil || res != nil {
			t.Fatalf("%+v: got (%v, %v)", rc, res, err)
		}
	}
	if armed || string(before) != string(e.file(t)) {
		t.Fatal("a refused call changed state")
	}
}

func Test_daemon_set_password_never_logged_or_audited(t *testing.T) {
	e, _ := newTailscaleEnv(t)
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	_, _ = daemonPasswordCall(e, localRC(), goodPassword)
	_, _ = daemonPasswordCall(e, localRC(), "short")
	_, _ = daemonPasswordCall(e, relayRC(), goodPassword)
	b, _ := os.ReadFile(filepath.Join(e.home, "config-audit.jsonl"))
	for _, secret := range []string{goodPassword, "short"} {
		if strings.Contains(string(b), secret) || strings.Contains(logs.String(), secret) {
			t.Fatalf("password %q leaked:\n%s\n%s", secret, b, logs.String())
		}
	}
	if len(e.audit(t)) != 3 {
		t.Fatalf("want one audit line per attempt: %s", b)
	}
}

func Test_daemon_set_password_rejects_weak_password(t *testing.T) {
	e, _ := newTailscaleEnv(t)
	armed := false
	e.api.SetPasswordArmer(func(string) { armed = true })
	before := e.file(t)
	for _, pw := range []string{"", "short", "1234567"} {
		if res, err := daemonPasswordCall(e, localRC(), pw); err == nil || res != nil {
			t.Fatalf("%q accepted", pw)
		}
	}
	if armed || string(before) != string(e.file(t)) {
		t.Fatal("weak password changed state")
	}
}

// SMIND_PASSWORD wins at every start, so a dialog password would silently stop working after a restart: refuse.
func Test_daemon_set_password_refused_when_env_password_set(t *testing.T) {
	e, _ := newTailscaleEnv(t)
	t.Setenv("SMIND_PASSWORD", "from-the-environment")
	armed := false
	e.api.SetPasswordArmer(func(string) { armed = true })
	before := e.file(t)
	if res, err := daemonPasswordCall(e, localRC(), "a-long-enough-password"); err == nil || res != nil {
		t.Fatal("accepted while SMIND_PASSWORD is set")
	}
	if armed || string(before) != string(e.file(t)) {
		t.Fatal("changed state")
	}
}
