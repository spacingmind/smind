package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/spacingmind/smind/internal/toolsets"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spacingmind/smind/internal/accounts"
	"github.com/spacingmind/smind/internal/acp"
	"github.com/spacingmind/smind/internal/auth"
	"github.com/spacingmind/smind/internal/automation"
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/connectivity"
	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/hostwatch"
	"github.com/spacingmind/smind/internal/knowledge"
	listenerfiles "github.com/spacingmind/smind/internal/listeners"
	"github.com/spacingmind/smind/internal/logging"
	"github.com/spacingmind/smind/internal/mcpservers"
	"github.com/spacingmind/smind/internal/memscope"
	"github.com/spacingmind/smind/internal/providers"
	"github.com/spacingmind/smind/internal/prwatch"
	"github.com/spacingmind/smind/internal/quota"
	"github.com/spacingmind/smind/internal/relay/bridge"
	"github.com/spacingmind/smind/internal/relay/devices"
	"github.com/spacingmind/smind/internal/relay/e2ee"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/server"
	"github.com/spacingmind/smind/internal/service"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
	"github.com/spacingmind/smind/internal/version"
	"github.com/spacingmind/smind/internal/workspace"
	"github.com/spacingmind/smind/internal/wsapi"
)

// cmdServe starts the daemon: HTTP API (proxy endpoints + /ws) plus the
// embedded web UI, until SIGINT/SIGTERM, then shuts down gracefully. This
// is the previous (pre-subcommand) main()'s entire body, unchanged except
// for the SMIND_ACP_COMMAND hook below.
func cmdServe(args []string) int {
	// Before anything starts a goroutine: a panic anywhere in the daemon is
	// recorded locally (redacted, never uploaded). The main goroutine's own
	// panic is recorded and then still ends the process.
	initCrash()
	defer crash.RecordAndRepanic("serve")
	if len(args) != 0 {
		// Launch flags were removed (ADR-0031 D10): one documented place
		// configures the daemon, the same for a terminal, a service and Docker.
		// Exception (#1207): `smind serve --drain [--timeout <duration>]` is
		// the documented upgrade path that drains the running daemon and waits
		// for it to exit.
		if drainTimeout, ok, err := parseServeDrainArgs(args); err != nil {
			fmt.Fprintf(os.Stderr, "smind serve: %v\n", err)
			return 2
		} else if ok {
			return cmdDrain(drainTimeout)
		}
		for _, a := range args {
			if strings.HasPrefix(a, "--port") || strings.HasPrefix(a, "--listen") || strings.HasPrefix(a, "--host") || strings.HasPrefix(a, "--bind") || strings.HasPrefix(a, "--password") {
				fmt.Fprintf(os.Stderr, "smind serve: %s was removed; use `smind config set server.listen <host:port>` (or server.port, server.hostnames), `smind set-password`, then restart\n", strings.SplitN(a, "=", 2)[0])
				return 2
			}
		}
		fmt.Fprintln(os.Stderr, "usage: smind serve [--drain [--timeout <duration>]]")
		return 2
	}

	// The unit/plist `smind service install` writes sets SMIND_SUPERVISOR so
	// /healthz can say an OS service manager owns this process (ADR-0031
	// decision 6). Take it out of the environment: agents and shells this
	// daemon spawns inherit it otherwise, and a `smind serve` started by one of
	// them would wrongly claim to be service-managed too.
	supervisor := takeSupervisorEnv()

	cfg, err := config.Load()
	if err != nil {
		log.Printf("config: %v (continuing with defaults)", err)
	}

	// The password is in cfg now. Take it out of the environment, like
	// SMIND_SUPERVISOR above: every shell and agent this daemon spawns would
	// inherit it, and `env` in an agent would put the login credential into a
	// transcript and the stored run logs.
	_ = os.Unsetenv(config.EnvPassword)

	closeLog := setupDaemonLog(cfg.Log, os.Stderr)
	defer closeLog()

	db, err := store.Open(store.DefaultPath())
	if err != nil {
		if errors.Is(err, store.ErrSchemaTooNew) {
			// Distinct exit so the desktop supervisor can stop retrying and show
			// a clear "update the app" message instead of a restart loop (#1260).
			fmt.Fprintln(os.Stderr, schemaTooNewMarker(err))
			os.Exit(schemaTooNewExitCode)
		}
		log.Fatalf("open store: %v", err)
	}
	defer db.Close()

	applyInstanceID(cfg, db)

	registry := accounts.New(db)
	// The poller makes no request until a user surface asks (ADR-0028 §3):
	// no fetch at startup, on account events, or on a timer.
	uc := cfg.AccountUsage
	// Passive rejection cooldown (ADR-0028 §7): learns only from responses
	// the proxy already receives, so it adds no usage call. Off with either
	// accountUsage.enabled or accountUsage.passive false. A credential change
	// drops the account's cooldown.
	passive := quota.NewPassive(db, quota.WithPassiveEnabled(uc.Enabled && uc.Passive))
	defer passive.Close()
	registry.SetCredentialReplacedHook(passive.ClearCooldown)
	poller := quota.New(db, registry, quota.NewAccountFetcher(),
		quota.WithEnabled(uc.Enabled),
		quota.WithTTL(time.Duration(uc.TTLSeconds)*time.Second),
		quota.WithCooldowns(passive))
	defer poller.Close()
	wm := workspace.New(db)
	wm.SetMaxDepth(cfg.Orchestration.MaxDepth)
	// ADR-0039: one-time, best-effort fill of base_sha/base_ref/branch_owned
	// for tasks that predate them (idempotent; unrecoverable ones stay empty).
	if n := wm.BackfillTaskBases(); n > 0 {
		log.Printf("backfilled the base commit of %d task(s)", n)
	}
	wtSettings := workspace.WorktreesSettings{
		SetupTimeout:    time.Duration(cfg.Worktrees.SetupTimeoutSeconds) * time.Second,
		TeardownTimeout: time.Duration(cfg.Worktrees.TeardownTimeoutSeconds) * time.Second,
	}
	if lo, hi, ok, err := cfg.Worktrees.Ports.PortRange(); err != nil {
		log.Fatalf("config: %v", err)
	} else if ok {
		wtSettings.HasPorts, wtSettings.PortLo, wtSettings.PortHi = true, lo, hi
	}
	wm.SetWorktreesConfig(wtSettings)

	// Per-task scratch dirs ((removed 2026-12-09, see git history)): every agent
	// run gets scratch/<taskID>/ as TMPDIR, closed tasks' dirs are cleaned on
	// archive/delete and swept periodically, and the shared build caches join
	// the launch env. scratchW.start (below, once the server exists) attaches
	// the human-only scratch.usage/scratch.clean RPCs.
	scratchOpts, scratchW := wireScratch(cfg, db, wm)

	// providers.custom (ACP entries and instances) joins the built-in providers
	// before anything dispatches; config load already validated it.
	if err := providers.Default().SetCustom(config.ProviderSpecs(cfg.Providers.Custom)); err != nil {
		log.Fatalf("config: providers.custom%v", err)
	}

	// A second Registry over the same db is fine: it only reads.
	runnerOpts := []taskrunner.Option{taskrunner.WithSessionStore(taskrunner.NewChatSessionStore(db)), taskrunner.WithACPModeProbe(), taskrunner.WithMcpServers(mcpservers.New(db)), taskrunner.WithProviderSecrets(db)}
	runnerOpts = append(runnerOpts, scratchOpts...)
	if mt := cfg.Agents.GLM.MaxTurns; mt != nil {
		runnerOpts = append(runnerOpts, taskrunner.WithACPCommand(taskrunner.ProviderGLM, acp.GLMCommand(acp.WithMaxTurns(*mt))))
	}
	for _, id := range config.DefaultModelProviders {
		if m := cfg.DefaultModel(id); m != "" {
			runnerOpts = append(runnerOpts, taskrunner.WithDefaultModel(taskrunner.Provider(id), m))
		}
		if env := cfg.ProviderEnv(id); len(env) > 0 {
			runnerOpts = append(runnerOpts, taskrunner.WithProviderEnv(taskrunner.Provider(id), env))
		}
	}
	if cmd := os.Getenv("SMIND_ACP_COMMAND"); cmd != "" {
		// Testing-only hook: lets a manual/integration test point
		// ProviderGLM turns at a fake ACP agent binary (see
		// internal/taskrunner/fakeagent) instead of the real, npx-installed
		// GLM agent, so the daemon can be smoke-tested end-to-end without
		// real GLM credentials or network access. Unset (the normal case),
		// this changes nothing: taskrunner.New's own default
		// (acp.GLMCommand()) applies exactly as before.
		runnerOpts = append(runnerOpts, taskrunner.WithACPCommand(taskrunner.ProviderGLM, strings.Fields(cmd)))
	}
	// #1141: optional per-run memory caps (Linux, off by default). Checked
	// once here so the log says at start whether they are in force.
	memScopes := memscope.New(memscope.Limits{MemoryMax: cfg.Runs.MemoryMax, SwapMax: cfg.Runs.SwapMax})
	memScopes.Check()
	runnerOpts = append(runnerOpts, taskrunner.WithMemoryScopes(memScopes))
	runner := taskrunner.New(wm, runnerOpts...)

	// Stored provider secrets outlive the config entries that referenced
	// them: drop the ones whose instance is gone, once at startup. The log
	// carries a count only, never a name or value.
	if n, err := runner.PruneProviderSecrets(); err != nil {
		log.Printf("prune provider secrets: %v", err)
	} else if n > 0 {
		log.Printf("pruned %d provider secret(s) of removed instances", n)
	}

	token, err := auth.LoadOrCreateToken(config.Dir())
	if err != nil {
		log.Fatalf("auth: %v", err)
	}
	log.Printf("auth token: %s", auth.TokenPath(config.Dir()))

	srv, err := server.New(cfg, registry, wm, runner, db, token, server.WithManagedBy(supervisor))
	if err != nil {
		log.Fatalf("server: %v", err)
	}
	srv.API().AttachUsage(poller, registry, passive)
	zsrc := &zaiInstanceSource{reg: providers.Default(), secrets: db}
	cliSrc := &cliInstanceSource{reg: providers.Default(), secrets: db}
	combinedSrc := &combinedUsageInstances{sources: []wsapi.ProviderUsageInstances{zsrc, cliSrc}}
	cliFetcher := &cliInstanceFetcher{reg: providers.Default()}
	combinedFetcher := &combinedInstanceFetcher{reg: providers.Default(), zai: quota.NewZaiInstanceFetcher(zsrc, nil), cli: cliFetcher}
	pu := quota.NewProviderUsage(combinedFetcher, quota.WithProviderUsageEnabled(uc.Enabled))
	hydratePassiveProviderUsage(db, pu)
	defer pu.Close()
	srv.API().AttachProviderUsage(pu, combinedSrc)
	srv.API().Runs.SetProviderQuota(&providerQuotaAdapter{pu: pu, inst: zsrc, routing: uc.Routing, thresholdPct: float64(uc.ExhaustThresholdPct)})
	srv.API().Runs.SetProviderUsageRecorder(&providerUsageRecorderAdapter{pu: pu, store: db, reg: providers.Default()})
	srv.API().Runs.SetHeadroomSource(&cachedHeadroomAdapter{reg: providers.Default(), pu: pu, poller: poller, accts: registry, passive: passive})
	for _, s := range toolsets.All() {
		toolsets.On(s.ID) // reads each switch once, so a later broken config.yaml keeps it
	}
	srv.API().Runs.SetToolSwitch(toolsets.On)
	srv.API().Runs.SetHeadroomScope(cfg.Orchestration.Headroom.Scope)
	srv.API().Runs.SetHeadroomStaleAfter(time.Duration(cfg.Orchestration.Headroom.StaleMinutes) * time.Minute)
	srv.API().Runs.SetHeadroomPreferenceOrder(cfg.Orchestration.Headroom.PreferenceOrder)
	srv.API().Runs.SetHeadroomExhaustThreshold(float64(uc.ExhaustThresholdPct))
	srv.API().Runs.SetMaxConcurrentRunsPerTree(cfg.Orchestration.MaxConcurrentRunsPerTree)
	srv.API().Runs.SetGoalShare(cfg.Orchestration.GoalShareRunSlots, cfg.Orchestration.GoalShareDailyUSD)
	srv.API().Runs.SetSmindHome(config.Dir())
	srv.API().Runs.SetNotifyParent(cfg.Orchestration.NotifyParent)
	srv.API().Runs.SetCompactSettings(runs.CompactSettings{
		Auto:            cfg.Chat.AutoCompact,
		KeepTurns:       cfg.Chat.CompactKeepTurns,
		Budget:          cfg.Chat.CompactBudget,
		SwitchBudget:    cfg.Chat.SwitchBudget,
		FallbackInPlace: cfg.Chat.FallbackInPlace,
	})
	srv.API().Runs.SetTracingConfig(cfg.Tracing)
	srv.API().Runs.SetHoldOnAskTimeout(cfg.Permissions.OnAskTimeout != config.OnAskTimeoutDeny)
	srv.API().Runs.SetHeldAskEscalationAfter(time.Duration(cfg.Permissions.HeldAskMinutes) * time.Minute)
	if cfg.Logging.Requests {
		if rl, err := wsapi.NewRequestLog(); err != nil {
			log.Printf("wsapi request log: %v (request logging disabled)", err)
		} else {
			srv.API().SetRequestLog(rl)
		}
	}
	srv.API().Runs.SetNotifyDebounce(time.Duration(cfg.Orchestration.NotifyDebounceSeconds) * time.Second)
	srv.API().Runs.SetNoProgressThreshold(time.Duration(cfg.Orchestration.NoProgressMinutes) * time.Minute)
	srv.API().Runs.SetLoopDetector(cfg.Orchestration.LoopRepeats, cfg.Orchestration.LoopWindow)
	srv.API().Runs.SetMemorySettings(runs.MemorySettings{ReadBudgetTokens: cfg.Orchestration.Memory.ReadBudgetTokens, Approve: cfg.Orchestration.Memory.Approve})
	if ksvc := srv.API().Knowledge(); ksvc != nil {
		ksvc.SetSwitch(func() bool { return toolsets.On(toolsets.Knowledge) })
		emb, err := knowledge.NewEmbedder(knowledge.EmbeddingConfig{
			Provider:  cfg.Knowledge.Embedding.Provider,
			Model:     cfg.Knowledge.Embedding.Model,
			BaseURL:   cfg.Knowledge.Embedding.BaseURL,
			APIKeyEnv: cfg.Knowledge.Embedding.APIKeyEnv,
			Timeout:   time.Duration(cfg.Knowledge.Embedding.TimeoutSeconds) * time.Second,
		})
		if err != nil {
			log.Printf("knowledge: embedding config ignored (keyword fallback): %v", err)
		} else if emb != nil {
			ksvc.SetEmbedder(emb)
		}
	}
	srv.API().Runs.SetMaxParentChildExchanges(cfg.Orchestration.MaxParentChildExchanges)
	srv.API().Runs.SetRouteConfidenceFloor(cfg.Orchestration.RouteConfidenceFloor)
	srv.API().Runs.SetAutoResumeAfterRestart(cfg.Orchestration.AutoResumeAfterRestart)
	srv.API().Runs.SetProgressDigest(time.Duration(cfg.Orchestration.ProgressDigestSeconds) * time.Second)
	// E6 (#1275): run.progress summaries go to the event journal, where the
	// progress consumer derives liveness, the #1210 flags and stall.
	srv.API().Runs.SetProgressSink(func(s runs.ProgressSummary) {
		if err := db.JournalRunProgress(s.TaskID, s.RunID, s); err != nil {
			log.Printf("runs: journal progress for %s: %v", s.RunID, err)
		}
	})
	srv.API().SetQuotaPoller(poller)
	srv.API().SetPassive(passive)
	srv.API().Runs.SetFollowPendingLimit(time.Duration(cfg.Orchestration.Follow.PendingLimitMinutes) * time.Minute)
	srv.API().Runs.SetFollowOnSend(cfg.Orchestration.Follow.OnSend)
	wireAttachments(srv.API(), wm, db)
	// Push and fetch to an https origin use the forge login (ADR-0039 O9),
	// per invocation and only while it is signed in.
	workspace.SetNetworkGitConfig(srv.API().NetworkGitConfig())
	// The relay device admin methods must be registered before the first
	// connection is served (SetRelayDevices is not safe against concurrent
	// requests).
	hub := newRelayHub(srv, cfg.Relay)
	defer newFleet(srv, cfg, config.Dir(), version.Version, db, hub)()
	// Same startup-only rule for the push.* methods (ADR-0040).
	pushRT := wirePush(srv.API(), hub, db, cfg.Push)
	// #1387: probe known provider hosts while seat work is active, so an
	// outage is noticed and recovered without waiting for another run to fail;
	// the push notifier above taps the resulting down notices.
	srv.API().StartConnectivityProbes(connectivity.ProbeDNS)
	startHostWatch(srv.API(), db, cfg)
	// #1576: measure goals with script criteria on the daemon's schedule.
	srv.API().StartGoalCriteria(wsapi.CriteriaInterval)
	// #1578: turn approved goal plans into issues and tasks.
	srv.API().StartGoalPlans(wsapi.PlanApplyInterval)
	// #1580: pass over active goals on events and hourly; stop the stalled.
	srv.API().SetGoalStallPasses(cfg.Orchestration.GoalStallPasses)
	srv.API().StartGoalRunner(wsapi.GoalRunnerInterval)
	// #1420: enqueue merge-ready pull requests into the merge queue.
	srv.API().StartAutoEnqueue(wsapi.AutoEnqueueInterval)
	if at, err := config.ParseDigestTime(cfg.Orchestration.GoalDigestTime); err == nil {
		srv.API().StartGoalDigest(at, wsapi.GoalDigestInterval)
	}
	httpSrv := &http.Server{
		Addr:              srv.Addr(),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	// Bind every address before announcing anything, so a port conflict
	// fails the start instead of leaving a half-listening daemon.
	var listeners []net.Listener
	for _, b := range srv.Binds() {
		ln, err := net.Listen(b.Network, b.Addr)
		if err != nil {
			log.Fatalf("listen: %v", err)
		}
		listeners = append(listeners, ln)
		// Record the address for the agent browser's deny list (a page must never
		// reach it); removed when the daemon stops.
		// Register returns a working remove even on error (the entry then lives in
		// memory and the record is retried): always defer it.
		rm, lerr := listenerfiles.Register(filepath.Join(config.Dir(), "listeners"), "daemon", ln.Addr().String())
		defer rm()
		if lerr != nil {
			log.Printf("listener file for %s not written: %v", ln.Addr(), lerr)
		}
	}
	if !cfg.Server.ListenIsLoopback() {
		var bound []string
		for _, ln := range listeners {
			bound = append(bound, ln.Addr().String())
		}
		log.Printf("WARNING: listening beyond this machine on %s: login is by password over plain HTTP (anyone on the network path can read it); use a trusted network, Tailscale, an SSH tunnel or a TLS-terminating proxy", strings.Join(bound, ", "))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Attach the scratch RPCs and start the sweep loop before any listener
	// serves: the handler table is read when a connection starts.
	scratchW.start(ctx, srv.API(), srv.API().Runs)
	// #1452: the human-only cache.usage/cache.trim RPCs over the shared
	// toolchain caches (resolved on first use).
	wireCache(srv.API(), scratchW.mgr.Root())

	// ADR-0039 §4: the git state loop idles until a client subscribes to task.git.
	// Run events retention: first pass two minutes after start, then daily.
	srv.API().Pruner.Start(ctx)
	// Event journal (#1230 E0, #1274 E5): the dispatcher prunes by
	// events.retentionDays / events.maxRows, wakes on each journalling commit,
	// and feeds the durable inbox and push consumers.
	evDisp := events.NewDispatcher(db.DB(), events.Retention{Days: cfg.Events.RetentionDays, MaxRows: cfg.Events.MaxRows})
	// Follows (#1246, E3): the follow consumer turns run.settled and queue events
	// into parent and per-send notices. First start after the migration begins at
	// the journal head; the sweep covers runs that ended while no consumer ran.
	followC := srv.API().Runs.FollowConsumer()
	if err := evDisp.Register(ctx, followC, events.FromLatest); err != nil {
		log.Fatalf("events: register follow consumer: %v", err)
	}
	if err := evDisp.Register(ctx, srv.API().InboxConsumer(), events.FromLatest); err != nil {
		log.Printf("events: register inbox consumer: %v", err)
	}
	if pushRT.consumer != nil {
		if err := evDisp.Register(ctx, pushRT.consumer, events.FromLatest); err != nil {
			log.Printf("events: register push consumer: %v", err)
		}
	}
	// Progress and liveness (E6, #1275): the consumer derives the #1210 flags
	// and stall liveness from run.progress summaries.
	if err := evDisp.Register(ctx, srv.API().Runs.ProgressConsumer(), events.FromLatest); err != nil {
		log.Fatalf("events: register progress consumer: %v", err)
	}
	// Tree channel narrator (E9, #1278): keeps per-root overview and mention wakes.
	if tn := srv.API().TreeNarrator(); tn != nil {
		if err := evDisp.Register(ctx, tn, events.FromLatest); err != nil {
			log.Printf("events: register tree narrator: %v", err)
		}
	}
	// Workspace knowledge index (#1298): incrementally indexes memory and handoffs from the journal.
	if kc := srv.API().KnowledgeConsumer(); kc != nil {
		if err := evDisp.Register(ctx, kc, events.FromLatest); err != nil {
			log.Printf("events: register knowledge consumer: %v", err)
		}
	}
	db.SetEventWake(evDisp.Notify)
	// E1 (#1272): the live bus reads the journal while events.busFromJournal is
	// on; config.reload flips it at runtime.
	srv.API().SetEventDispatcher(evDisp)
	if cfg.Events.BusFromJournal {
		if err := srv.API().SetBusFromJournal(ctx, true); err != nil {
			log.Printf("events.busFromJournal: %v", err)
		}
	}
	crash.GoFatal("follows.sweep", func() { followC.Sweep(ctx) })
	crash.Go("events.dispatcher", func() { evDisp.Run(ctx) })
	// ADR-0053: runs that were running at an upgrade or interrupted by a crash
	// never reached finish; collapse their rows to skeleton form now.
	crash.GoFatal("smind.finalizePending", func() { srv.API().Runs.FinalizePending(ctx) })
	crash.GoFatal("smind.heldAskEscalation", func() { srv.API().Runs.RunHeldAskEscalation(ctx) })
	stopGitState := srv.API().StartGitState(ctx)

	// ADR-0042: tidy install leftovers and re-validate enabled plugins.
	srv.API().StartPlugins()
	stopPluginWatch := srv.API().WatchPlugins(ctx)

	// ADR-0044: the automation engine ticks only while automations.enabled is
	// true in config.yaml (read on every tick); it is off by default.
	// #1294: workflows continue from their stored state after a restart.
	workflows, stopWorkflows := wireWorkflows(ctx, db, srv.API(), wm, runner)
	stopAutomations := wireAutomations(ctx, db, srv.API(), wm, runner, workflows,
		automation.NewGitHubSource(db, srv.API().ForgeProvider), automation.NewEventSource(db), automation.NewPRSource(db))
	srv.API().Runs.ResumeSupervisorsAfterRestart(func(ws store.Workspace) bool {
		return supervisorRestartEnabled(db, cfg, ws.ID)
	})
	srv.API().Runs.DeliverQueued()

	// #1385: the PR watch poller. A watch is a persisted declared interest, so
	// it polls with no client connected and needs no automations.enabled; zero
	// watches means zero forge calls. Its calls book the prwatch budget lane.
	prPoller := &prwatch.Poller{
		DB:       db,
		Provider: srv.API().ForgeProvider,
		Sink:     prwatch.JournalSink{DB: db},
		NotifyOwner: func(n prwatch.OwnerNotice) error {
			noticeID := fmt.Sprintf("prwatch-owner:%d:%d", n.WatchID, n.EventID)
			return srv.API().Runs.NotifyTaskPRFailure(n.TaskID, noticeID, prwatch.FormatOwnerNotice(n))
		},
	}
	crash.GoFatal("smind.prwatchPoller", func() { prPoller.Run(ctx, 30*time.Second) })

	// #1460: host-pressure advisories over the notice path. The loop samples
	// the host, evaluates the orchestration.hostWatch thresholds and raises
	// advisory inbox items for the live chats of running tasks; it never
	// blocks a tool call, stops a run or starts one.
	wtRoot, _ := cfg.Worktrees.ResolveRoot()
	hostSrc := hostwatch.NewPlatformSource(hostwatch.DefaultRoots(wtRoot, config.Dir(), ""))
	hostAdv := wireHostWatch(ctx, cfg.Orchestration.HostWatch, srv.API(), hostSrc)

	// #1422: capacity nudge for idle Supervisors with targetLeadCount set.
	// Uses the host-pressure advisor as its machine gate, queries open issues
	// lazily through the forge seam with caching, and delivers nudges through
	// the existing child_event notice queue.
	capNudger := runs.NewCapacityNudger(runs.CapacityNudgerConfig{
		Registry: srv.API().Runs,
		Forge:    srv.API().ForgeProvider,
		Gate:     func() bool { return hostAdv.Level() == hostwatch.LevelOK },
	})
	crash.GoFatal("smind.capacityNudge", func() {
		capNudger.Run(ctx, runs.DefaultCapacityNudgeInterval)
	})

	stopStall := wireStallAlert(ctx, db, srv.API(), srv.API().Runs, cfg.Orchestration.StallAlertMinutes)
	srv.API().SetStallReloader(func(minutes int) error {
		stopStall()
		stopStall = wireStallAlert(ctx, db, srv.API(), srv.API().Runs, minutes)
		return nil
	})

	wakeDet := wireWakeReconcile(srv.API(), runner, time.Now, nil)
	crash.GoFatal("smind.wakeReconcile", func() { wakeDet.Run(ctx, 30*time.Second) })

	stopLearning := wireLearning(ctx, learningWiring{
		Cfg: cfg, DB: db, API: srv.API(), WM: wm, Runner: runner, Reg: srv.API().Runs,
		Home: config.Dir(), Secrets: []string{token},
	})

	for _, ln := range listeners {
		crash.GoFatal("smind.serveListener", func() {
			log.Printf("smind listening on http://%s", ln.Addr())
			if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatalf("listen: %v", err)
			}
		})
	}

	// Live Tailscale listener (#1084): one extra listener on the detected tailnet
	// IP, served by the same http.Server and registered in the deny list.
	tsHost, tsPortStr, _ := net.SplitHostPort(srv.Addr())
	tsPort, _ := strconv.Atoi(tsPortStr)
	tsMgr := server.NewTailscaleManager(server.TailscaleOptions{
		Serve:        httpSrv.Serve,
		Host:         tsHost,
		Port:         tsPort,
		ListenersDir: filepath.Join(config.Dir(), "listeners"),
		Enabled:      func() bool { return cfg.Server.Tailscale.Enabled },
		HasPassword:  srv.HasPassword,
	})
	srv.SetTailscaleManager(tsMgr)
	srv.API().SetTailscale(tsMgr)
	srv.API().SetPasswordArmer(srv.ArmPassword)
	tsMgr.Start(ctx)
	defer tsMgr.Close()

	startRelayBridge(ctx, srv, hub)

	// One shutdown path for all triggers: the signal context (SIGINT/
	// SIGTERM), the authenticated POST /api/shutdown, and POST /api/drain
	// (which waits for in-flight runs up to its timeout before falling through
	// to the identical graceful-shutdown sequence below).
	select {
	case <-ctx.Done():
	case <-srv.ShutdownSignal():
	case drainTimeout, ok := <-srv.DrainSignal():
		if ok {
			log.Printf("smind draining in-flight runs (timeout %s)", drainTimeout)
			drainCtx, drainCancel := context.WithTimeout(ctx, drainTimeout)
			if err := srv.API().Runs.Drain(drainCtx); err != nil {
				log.Printf("smind drain deadline reached; stopping remaining runs")
			}
			drainCancel()
		}
	}

	srv.API().CloseConnections() // clients see the stop immediately instead of after run teardown
	stopLearning()               // before the run registry closes: in-flight jobs end failed, watermarks untouched
	stopGitState()
	stopPluginWatch()
	stopAutomations()
	stopWorkflows()
	// SIGTERM, grace, then kill the process group of every plugin: none may outlive the daemon.
	srv.API().StopPlugins()
	stopStall()    // no tick may publish after the push runtime closes
	pushRT.Close() // no push goroutine may outlive the daemon
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tsMgr.Close()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
	wm.CancelSetups() // kill any still-running setup script's process group
	srv.Close()       // kill every still-running terminal session's shell/PTY
	log.Printf("smind stopped")
	return 0
}

const (
	// schemaTooNewExitCode is the serve exit code when the local database was
	// written by a newer smind. Distinct from a generic failure so a supervisor
	// (the desktop app) can stop restarting and surface an update message (#1260).
	schemaTooNewExitCode = 78
	// schemaTooNewMarkerPrefix is the stable, machine-readable line prefix
	// emitted on stderr before that exit. The rest of the line carries the
	// store error (database path and schema versions).
	schemaTooNewMarkerPrefix = "smind: schema too new:"
)

func schemaTooNewMarker(err error) string {
	return schemaTooNewMarkerPrefix + " " + err.Error()
}

// takeSupervisorEnv reads SMIND_SUPERVISOR and removes it from the process
// environment, so the agents and shells this daemon spawns do not inherit it.
func takeSupervisorEnv() string {
	v := strings.TrimSpace(os.Getenv(service.SupervisorEnv))
	_ = os.Unsetenv(service.SupervisorEnv)
	return v
}

// setupDaemonLog points the standard logger at stderr *and* the daemon's own
// rotating log, $SMIND_HOME/daemon.log, so `smind service logs` reads the same
// thing on every OS and no unit has to redirect output (ADR-0031 decision 7).
// The file is best effort: if it cannot be opened the daemon logs to stderr
// only, and a write error never reaches the stderr copy. The returned func
// closes the file.
func setupDaemonLog(lc config.LogConfig, stderr io.Writer) func() {
	dir := config.Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Printf("log file: %v (logging to stderr only)", err)
		return func() {}
	}
	path := filepath.Join(dir, logging.FileName)
	rf, err := logging.OpenRotating(path, int64(lc.MaxSizeMB)<<20, lc.MaxFiles)
	if err != nil {
		log.Printf("log file %s: %v (logging to stderr only)", path, err)
		return func() {}
	}
	// Both best effort: io.MultiWriter stops at the first failing writer, and a
	// closed terminal or pipe on stderr must not silence the file (or the other
	// way round).
	log.SetOutput(io.MultiWriter(logging.BestEffort{W: stderr}, logging.BestEffort{W: rf}))
	// Panic traces must land in daemon.log too (under systemd that is the
	// journal's job, under launchd/the Windows task nobody reads stderr).
	// Best effort: on failure the daemon continues with stderr-only traces.
	co, err := logging.InstallCrashOutput(path)
	if err != nil {
		log.Printf("crash output: %v (panic traces go to stderr only)", err)
	} else {
		rf.OnRotate(func() { _ = co.Reopen() })
	}
	// The crash output is NOT unset here: deferred funcs run during panic
	// unwinding, before the runtime prints the trace — unsetting it would
	// lose the trace we installed it for. The process exits right after.
	return func() { _ = rf.Close() }
}

// newRelayHub builds the daemon's relay device hub and wires its registry
// into the API's relay.device.* admin methods (what `smind relay devices`
// talks to). It is wired whether or not a relay is configured, so devices can
// be listed and pre-approved before the first relay connection. Call it
// before the HTTP server starts serving.
func newRelayHub(srv *server.Server, rc config.RelayConfig) *bridge.Hub {
	reg, err := devices.Open(devices.RegistryPath(config.Dir()))
	if err != nil {
		// Never reset a registry we cannot read: that would silently forget
		// revocations. Devices that identify themselves are refused until the
		// file is fixed; legacy clients are unaffected.
		log.Printf("relay devices: %v (device identity disabled until the file is fixed)", err)
		reg = nil
	}
	if rc.LegacyDevices {
		log.Printf("relay: WARNING: relay.legacyDevices is true — a relay client without device identity is served WITHOUT approval and cannot be revoked (anyone with the relay host secret and this daemon's public key can connect). Update the desktop/mobile apps and remove the setting.")
	}
	hub := bridge.NewHub(bridge.Options{Registry: reg, LegacyDevices: rc.LegacyDevices, MaxDevices: rc.MaxDevices, Password: srv.RelayPasswordGate()})
	if reg != nil {
		srv.API().SetRelayDevices(hub)
	}
	srv.API().SetRelayOffer(relayOfferCreator(config.Dir()), hub)
	srv.API().SetRelayConnect(relayClientConnect(config.Dir()))
	srv.API().SetRelayHostURL(relayHostURL())
	return hub
}

// startRelayBridge runs the hub against the relay `smind relay connect`
// configured, if and only if one is persisted -- with no config present,
// nothing dials a relay and smind serve's startup/behavior are exactly as
// before this feature existed ((removed 2026-12-09, see git history)'s
// Item 1 opt-in requirement). It runs until ctx is cancelled, alongside the
// HTTP server.
func startRelayBridge(ctx context.Context, srv *server.Server, hub *bridge.Hub) {
	dir := config.Dir()
	cfg, ok, err := bridge.LoadConfig(dir)
	if err != nil {
		log.Printf("relay bridge: %v (continuing without relay connectivity)", err)
		return
	}
	if !ok {
		return
	}
	kp, err := e2ee.LoadOrCreateKeyPair(dir)
	if err != nil {
		log.Printf("relay bridge: keypair: %v (continuing without relay connectivity)", err)
		return
	}
	crash.GoFatal("smind.relayBridge", func() {
		if err := hub.Run(ctx, cfg, kp, srv.API()); err != nil {
			log.Printf("relay bridge: %v", err)
		}
	})
}
