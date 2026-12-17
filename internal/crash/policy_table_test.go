package crash

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// goSitePolicy is the policy of every crash.Go / GoThen / GoFatal call site in
// the daemon packages, with the reason. The question asked of each goroutine:
// "was its panic fatal before, and is hiding it now harmless?". A panic that
// used to kill the daemon stays fatal (GoFatal: recorded, then it dies as
// before) unless losing the goroutine is harmless or a compensating action
// makes the loss visible (Go: contained and logged; GoThen: contained, with
// the action). A new site must be added here, with a reason.
var goSitePolicy = map[string]sitePolicy{
	"taskrunner.grok.wait":             {"contain", "one CLI wait: a defer closes the output pipe and sends a failure on panic, so the run returns an error instead of hanging; logged"},
	"wsapi.dispatch":                   {"contain", "one request: dispatch's own recover answers the caller with an internal error and the connection lives; this wrapper is a net"},
	"events.dispatcher":                {"contain", "E0 journal reader: it only prunes (no consumer is registered yet), so a panic leaves the journal unbounded until restart, logged; E1 registers the bus consumer and must revisit this to die"},
	"runs.drive":                       {"contain", "drive's own recover records and finishes the run as an error; this wrapper is a net"},
	"quota.fetch":                      {"contain", "one-shot usage fetch: a panic leaves the cached usage stale, as the recover() the poller already had; logged"},
	"taskrunner.hookWatch":             {"contain", "advisory stall-note ticker for one claude run: a panic only stops the notes (the run, its events and the stop-and-wait defer are untouched; hooksDone is closed by a defer); logged"},
	"taskrunner.memscope.cleanup":      {"contain", "best-effort reset of a finished turn's failed memory scope (#1141): a panic only leaves a failed unit listed in systemctl --user; the run already ended; logged"},
	"quota.spreadSkip":                 {"contain", "ends the post-resume spread wait when a forced refresh joins the flight: it only closes a context; a panic cannot touch usage state, logged"},
	"quota.providerFetch":              {"contain", "one-shot provider usage fetch: a panic leaves the cached usage stale; logged"},
	"quota.refreshAll":                 {"contain", "one-shot refresh fan-out: a panic leaves the cached usage stale; logged"},
	"wsapi.usageFetch":                 {"contain", "one-shot usage fetch behind a request: a panic leaves the cache stale; logged"},
	"smind.hostwatch":                  {"contain", "advisory-only host sampler: a panic stops host-pressure inbox advisories (it never blocks, stops or starts a run); logged"},
	"wsapi.browserResolve":             {"contain", "one DNS lookup for a linked peer's name on the live deny list: a panic is already a failed lookup (the last good answer stays, a never-resolved name fails the browser closed) and the flight is released by a defer; logged"},
	"wsapi.browserKillSwitchWatch":     {"contain", "polls the kill switch every two seconds: a panic stops the watcher, and the per-call and settings-change revocations still apply; logged"},
	"wsapi.goalPlanApply":              {"contain", "goal plan apply loop: a panic stops applying approved plans until the daemon restarts, and every item already applied is recorded so nothing is opened twice; done still closes by defer so StopGoalPlans returns; logged"},
	"wsapi.goalDigest":                 {"contain", "goal digest and alert loop: a panic stops the daily digest and goal alerts until the daemon restarts; written digests and noted alerts stay recorded, so nothing is sent twice; done still closes by defer so StopGoalDigest returns; logged"},
	"wsapi.autoEnqueue":                {"contain", "auto-enqueue loop (#1420): a panic stops the daemon's merge-queue enqueues until the daemon restarts; the merge_ready Inbox row still offers one-click enqueue and every audit row stays; done still closes by defer so StopAutoEnqueue returns; logged"},
	"wsapi.goalRunner":                 {"contain", "goal runner loop: a panic stops the runner's passes until the daemon restarts; goals keep their state and every recorded pass stays; done still closes by defer so StopGoalRunner returns; logged"},
	"wsapi.goalCriteria":               {"contain", "goal criteria schedule ticker: a panic stops scheduled measuring and goal.runCriteria still measures on demand; done still closes by defer so StopGoalCriteria returns; logged"},
	"wsapi.hostWatch":                  {"contain", "host-sample persist ticker (telemetry): a panic stops sampling and run.health reports the host as stale or unknown; done still closes by defer so StopHostWatch returns; logged"},
	"wsapi.providerUsageFetch":         {"contain", "one-shot provider usage fetch behind a request: a panic leaves the cache stale; logged"},
	"wsapi.providerCLILookup":          {"contain", "one-shot provider CLI lookup behind a cache: a panic leaves the answer unset; logged"},
	"wsapi.heavyRead":                  {"contain", "one deduplicated heavy read behind a request: a panic ends that call and is logged, the connection lives and the next identical request starts a fresh call"},
	"wsapi.requestLog":                 {"contain", "best-effort diagnostic request log writer: a panic stops writing lines (the bounded queue drops new entries instead of blocking dispatch) and defer wg.Done lets Close return; logged"},
	"wsapi.workspaceClone":             {"contain", "one async clone operation: its own defer releases the operation slot, cancels its context, decrements workers and sends a redacted failure; this wrapper is a net"},
	"wsapi.pumpEvents":                 {"contain+compensate", "closes the connection, so the client sees the drop instead of a silently dead event stream"},
	"wsapi.stewardModeCompleter":       {"contain+compensate", "one isolated model turn behind a request: the runner's defer closes events and the compensating send unblocks the caller instead of leaving it waiting on errCh; logged"},
	"runs.forwardEvents":               {"contain+compensate", "cancels the run and drains events, so the runner cannot block and drive finishes the run"},
	"wsapi.builderGateWait":            {"contain+compensate", "waits for one builder-gate subprocess: the compensating send unblocks the handoff.submit that is waiting on done (it kills the process group on timeout) instead of hanging; logged"},
	"wsapi.criteriaWait":               {"contain+compensate", "waits for one criteria script subprocess: the compensating send unblocks runCriteriaScript, which records the run as failed instead of hanging; logged"},
	"workspace.cloneWait":              {"contain+compensate", "waits for one clone subprocess: compensating send unblocks runClone so it kills the process group and returns an error instead of hanging"},
	"smind.serveListener":              {"die", "the daemon's front door: a contained panic would leave the daemon up with nothing listening or bridged"},
	"smind.relayBridge":                {"die", "the daemon's front door: a contained panic would leave the daemon up with nothing listening or bridged"},
	"gitstate.heartbeatLoop":           {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"push.run":                         {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"quota.passiveRun":                 {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"runs.pruneLoop":                   {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"server.tailscaleReconcile":        {"contain", "re-detects the optional tailnet address; a panic ends only that extra listener (its defer closes it) and loopback stays fully served"},
	"server.tailscaleServe":            {"contain", "serves the optional tailnet listener only; a panic ends that listener and loopback stays fully served"},
	"smind.workflowRun":                {"die", "background loop: contained, workflow runs would stop advancing silently; dying lets the supervisor restart it and the run resumes from its stored state"},
	"smind.automationRun":              {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"smind.finalizePending":            {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"smind.probeJanitor":               {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"smind.scratchSweep":               {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"smind.prwatchPoller":              {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"smind.stallDetector":              {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"smind.capacityNudge":              {"die", "background capacity-nudge loop: contained, nudges would stop silently; dying lets the supervisor restart it"},
	"smind.heldAskEscalation":          {"die", "background held-ask escalation loop: contained, escalations would stop silently; dying lets the supervisor restart it"},
	"smind.wakeReconcile":              {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"wsapi.connectivityProbe":          {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"wsapi.fleetIdemSweeper":           {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"wsapi.inboxLoop":                  {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"wsapi.pluginWatch":                {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"wsapi.policySweeper":              {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"wsapi.stewardPassWatch":           {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"wsapi.stewardSeatWatch":           {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"wsapi.validationWatch":            {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"wsapi.usageDrain":                 {"die", "background loop or sweeper: contained, its subsystem would stop silently; dying lets the supervisor restart it"},
	"taskrunner.acpModeProbe":          {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"taskrunner.forwardACPUpdates":     {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"taskrunner.forwardClaudeMessages": {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"taskrunner.forwardCodexUpdates":   {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"taskrunner.isolatedForward":       {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"taskrunner.probeForward":          {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"taskrunner.replayCollect":         {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"terminal.checkpointLoop":          {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"terminal.close":                   {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"terminal.readLoop":                {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"terminal.relay":                   {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"terminal.waitLoop":                {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"runs.storedRelay":                 {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"runs.subscribeRelay":              {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"wsapi.pluginPump":                 {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"wsapi.forgeRead":                  {"die", "per-session or per-run pump or forwarder: contained, that session or run would hang with no signal to anyone"},
	"gitstate.fetch":                   {"die", "state-changing worker: contained, the half-done state (a busy flag, a pending review, a queue slot, a setup) would be left behind"},
	"gitstate.invalidate":              {"die", "state-changing worker: contained, the half-done state (a busy flag, a pending review, a queue slot, a setup) would be left behind"},
	"gitstate.listWorker":              {"die", "state-changing worker: contained, the half-done state (a busy flag, a pending review, a queue slot, a setup) would be left behind"},
	"runs.deliverOne":                  {"die", "state-changing worker: contained, the half-done state (a busy flag, a pending review, a queue slot, a setup) would be left behind"},
	"runs.capacityNudgeDeliver":        {"die", "state-changing capacity-nudge delivery: contained, a half-done queue slot would be left behind"},
	"runs.fireTreeEvaluated":           {"die", "state-changing worker: contained, the half-done state (a busy flag, a pending review, a queue slot, a setup) would be left behind"},
	"follows.sweep":                    {"die", "state-changing worker: contained, the half-done state (a busy flag, a pending review, a queue slot, a setup) would be left behind"},
	"follows.resync":                   {"die", "state-changing worker: contained, the half-done state (a busy flag, a pending review, a queue slot, a setup) would be left behind"},
	"runs.stopRun":                     {"die", "state-changing worker: contained, the half-done state (a busy flag, a pending review, a queue slot, a setup) would be left behind"},
	"wsapi.stewardAutoReview":          {"die", "state-changing worker: contained, the half-done state (a busy flag, a pending review, a queue slot, a setup) would be left behind"},
	"wsapi.stewardRecheck":             {"die", "state-changing worker: contained, the half-done state (a busy flag, a pending review, a queue slot, a setup) would be left behind"},
	"wsapi.stewardRecheckPasses":       {"die", "state-changing worker: contained, the half-done state (a busy flag, a pending review, a queue slot, a setup) would be left behind"},
	"workspace.setupRun":               {"die", "state-changing worker: contained, the half-done state (a busy flag, a pending review, a queue slot, a setup) would be left behind"},
	"smind.mcpWaitRuns":                {"die", "state-changing worker: contained, the half-done state (a busy flag, a pending review, a queue slot, a setup) would be left behind"},
}

type sitePolicy struct{ kind, why string }

// kindOfHelper maps the crash helper a site calls to its policy kind.
var kindOfHelper = map[string]string{"Go": "contain", "GoThen": "contain+compensate", "GoFatal": "die"}

// TestCrashGoSitesHavePolicy: crash-go-sites-have-policy: every call site is
// in goSitePolicy with the kind that matches the helper it uses, every entry
// has a call site, and every reason is written.
func TestCrashGoSitesHavePolicy(t *testing.T) {
	root := filepath.Join("..", "..")
	found := map[string]string{} // site -> kind from the helper used
	for _, dir := range scannedDaemonPackages {
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, filepath.Join(root, dir, name), nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "crash" {
					return true
				}
				kind, ok := kindOfHelper[sel.Sel.Name]
				if !ok {
					return true
				}
				lit, ok := call.Args[0].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					t.Errorf("%s: crash.%s needs a string literal site", fset.Position(call.Pos()), sel.Sel.Name)
					return true
				}
				site, _ := strconv.Unquote(lit.Value)
				if prev, dup := found[site]; dup {
					t.Errorf("%s: site %q is used twice (a report could not tell the two apart; prev kind %s)", fset.Position(call.Pos()), site, prev)
				}
				found[site] = kind
				return true
			})
		}
	}
	for site, kind := range found {
		p, ok := goSitePolicy[site]
		if !ok {
			t.Errorf("site %q (%s) has no entry in goSitePolicy: decide contain / contain+compensate / die and say why", site, kind)
			continue
		}
		if p.kind != kind {
			t.Errorf("site %q: goSitePolicy says %s but the code uses the %s helper", site, p.kind, kind)
		}
	}
	for site, p := range goSitePolicy {
		if _, ok := found[site]; !ok {
			t.Errorf("stale goSitePolicy entry %q (no call site)", site)
		}
		if strings.TrimSpace(p.why) == "" {
			t.Errorf("site %q has no reason", site)
		}
	}
}
