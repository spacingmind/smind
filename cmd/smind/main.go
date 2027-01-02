// Command smind is both the Spacing Mind daemon (`smind serve`) and the
// CLI client that talks to it (`smind workspace ...`, `smind task ...`) --
// one binary, subcommand-dispatched, modeled on Paseo's real CLI
// (refs/paseo/public-docs/cli.md) but much smaller in scope: no
// project/plugin/schedule/hub/permission/agent-mode/multi-host machinery,
// no --host remote daemon support (smind is single-machine for now), and
// no persistent multi-turn sessions (every send/prompt is a fresh one-shot
// subprocess turn -- see (removed 2026-12-09, see git history)).
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spacingmind/smind/internal/claudecli"
	"github.com/spacingmind/smind/internal/config"
	"github.com/spacingmind/smind/internal/memscope"
	"github.com/spacingmind/smind/internal/permpolicy"
	"github.com/spacingmind/smind/internal/selfupdate"
	"github.com/spacingmind/smind/internal/sshtarget"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func main() {
	// Windows only: the daemon starts smind.exe itself as the Claude CLI's
	// launcher (a Job Object around the real claude.exe, so killing the
	// launcher kills the whole tree). Must run before anything parses args;
	// a no-op everywhere else and whenever the launch env var is unset.
	if code, handled := claudecli.MaybeRunLauncher(); handled {
		os.Exit(code)
	}
	// Linux with runs.memoryMax set (#1141): the daemon starts smind as the
	// Claude CLI's launcher, which execs the CLI inside the run's memory
	// scope. Only returns when the exec failed.
	if handled, err := memscope.MaybeExec(); handled {
		fmt.Fprintf(os.Stderr, "smind (memory scope launcher): %v\n", err)
		os.Exit(127)
	}
	// SSH targets (#1297): the daemon starts smind as the Claude CLI's launcher,
	// which pipes the CLI's stdio through ssh to the remote agent. Only returns
	// when the launch failed.
	if handled, err := sshtarget.MaybeExec(); handled {
		fmt.Fprintf(os.Stderr, "smind (ssh launcher): %v\n", err)
		os.Exit(127)
	}
	cleanupAfterUpdate()
	os.Exit(run(os.Args[1:]))
}

// cleanupAfterUpdate deletes the smind.exe.old a previous `smind update` could
// not remove while that binary was still running (Windows only; a file that is
// still in use is simply left for next time).
func cleanupAfterUpdate() {
	if !selfupdate.RenameAside {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real // update replaced the resolved file, so its leftovers sit next to that
	}
	selfupdate.CleanupStale(exe)
}

// inAgentRun reports whether this process runs inside an agent's run: the
// daemon sets SMIND_AGENT_RUN in every agent launch and SMIND_RUN_ID in the MCP
// entry. It is a drift guard, not a sandbox: an agent can unset either, and the
// policy engine's no-self-approve floor rule is what judges that command.
func inAgentRun() bool {
	return os.Getenv(taskrunner.AgentRunEnv) != "" || os.Getenv(taskrunner.RunIDEnv) != ""
}

// nonFlagWords is the first n words of args that are not flags: the command
// the refusal names.
func nonFlagWords(args []string, n int) []string {
	var out []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") && len(out) < n {
			out = append(out, a)
		}
	}
	return out
}

// run dispatches to a subcommand and returns the process exit code, rather
// than calling os.Exit itself, so it stays testable (and so deferred
// cleanup in subcommands, e.g. closing a *wsclient.Client, actually runs
// before the process exits).
func run(args []string) int {
	if len(args) == 0 {
		printShortUsage(os.Stderr)
		return 2
	}

	if permpolicy.HumanOnlyCLI(args) && inAgentRun() {
		if w := nonFlagWords(args, 2); len(w) == 2 && w[0] == "config" {
			fmt.Fprintf(os.Stderr, "smind config %s is for people, not agents: it changes the daemon's own settings, and an agent cannot change what governs it. "+
				"To configure a scratch daemon you start for a test, give that process its own home and address: SMIND_HOME=<dir> %s=127.0.0.1:<port> smind serve (smind serve takes no flags).\n", w[1], config.EnvListen)
			return 1
		}
		fmt.Fprintf(os.Stderr, "smind %s is for humans, not agents: an agent cannot answer, approve or deny its own requests\n", strings.Join(nonFlagWords(args, 2), " "))
		return 1
	}

	if code, blocked := checkCLIRole(args, os.Stderr); blocked {
		return code
	}

	switch args[0] {
	case "serve":
		return cmdServe(args[1:])
	case "stop":
		return cmdStop(args[1:])
	case "status":
		return cmdStatus(args[1:])
	case "relay":
		return cmdRelay(args[1:])
	case "host":
		return cmdHost(args[1:])
	case "identity":
		return cmdIdentity(args[1:])
	case "script":
		return cmdScript(args[1:])
	case "workspace":
		return cmdWorkspace(args[1:])
	case "account":
		return cmdAccount(args[1:])
	case "space":
		return cmdSpace(args[1:])
	case "task":
		return cmdTask(args[1:])
	case "line":
		return cmdLine(args[1:])
	case "memory":
		return cmdMemory(args[1:])
	case "knowledge":
		return cmdKnowledge(args[1:])
	case "company":
		return cmdCompany(args[1:])
	case "goal":
		return cmdGoal(args[1:])
	case "turn":
		return cmdTurn(args[1:])
	case "profile":
		return cmdProfile(args[1:])
	case "usage":
		return cmdUsage(args[1:])
	case "scratch":
		return cmdScratch(args[1:])
	case "cache":
		return cmdCache(args[1:])
	case "mcp":
		return cmdMcp(args[1:])
	case "tools":
		return cmdTools(args[1:])
	case "plugin":
		return cmdPlugin(args[1:])
	case "automation":
		return cmdAutomation(args[1:])
	case "validation":
		return cmdValidation(args[1:])
	case "eval":
		return cmdEval(args[1:])
	case "skill":
		return cmdSkill(args[1:])
	case "policy":
		return cmdPolicy(args[1:])
	case "guardrail":
		return cmdGuardrail(args[1:])
	case "permission":
		return cmdPermission(args[1:])
	case "browser":
		return cmdBrowser(args[1:])
	case "push":
		return cmdPush(args[1:])
	case "cooldown":
		return cmdCooldown(args[1:])
	case "debug":
		return cmdDebug(args[1:])
	case "run":
		return cmdRun(args[1:])
	case "runs":
		return cmdRuns(args[1:])
	case "db":
		return cmdDB(args[1:])
	case "doctor":
		return cmdDoctor(args[1:])
	case "model":
		return cmdModel(args[1:])
	case "provider":
		return cmdProvider(args[1:])
	case "config":
		return cmdConfig(args[1:])
	case "set-password":
		return cmdSetPassword(args[1:])
	case "user":
		return cmdUser(args[1:])
	case "update":
		return cmdUpdate(args[1:])
	case "service":
		return cmdService(args[1:])
	case "version", "--version", "-v":
		return cmdVersion(osStdout)
	case "-h", "--help", "help":
		if slices.Contains(args[1:], "--all") {
			printUsage(os.Stdout)
		} else {
			printShortUsage(os.Stdout)
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "smind: unknown command %q\nRun \"smind help\" to see the commands.\n", args[0])
		return 2
	}
}

// printShortUsage is what `smind help` shows: the commands a new user needs
// first. Every command here is also in printUsage.
func printShortUsage(w io.Writer) {
	fmt.Fprint(w, `sMind is the Spacing Mind daemon and CLI.

Start and stop
  smind serve                                   start the daemon and web UI
  smind status                                  which daemon the CLI talks to
  smind stop                                    shut the daemon down

Workspaces
  smind workspace create <repoPath> <name> hard register a repository
  smind workspace ls                            list workspaces

Tasks
  smind task new <workspaceId> <title>          create a task
  smind task ls <workspaceId>                   list tasks
  smind task send <taskId> <provider> <prompt>  start a run and stream it
  smind task logs <runId> [-f]                  show or follow a run
  smind task approve <runId>                    allow a waiting permission request

Accounts and models
  smind account add <provider> <label>          add an API key (read from stdin)
  smind account ls                              list accounts
  smind model suggest                           rank models by remaining quota

Settings
  smind config get                              show settings (change: config set)
  smind tools                                   optional tool sets, off by default
  smind doctor                                  check provider session retention

Run "smind help --all" to list every command.
`)
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `sMind is the Spacing Mind daemon and CLI.

Usage:
  smind serve [--drain [--timeout <duration>]]            start the daemon (or drain in-flight runs and stop for upgrade)

  smind stop                                              ask the running daemon to shut down gracefully
  smind status                                            which daemon (address, home, config) the CLI talks to

  smind config get [path]                                 show the settable keys as stored (server.*, providers.<id>.defaultModel,
                                                           fleet.enabled, plugins.enabled, automations.enabled|paused)
  smind config set <path> <value>                         change one (comments kept; fleet.enabled needs a restart).
                                                           Refused inside an agent run; get is allowed
  smind config unset <path>                               restore its default (also refused inside an agent run)
  smind set-password [--password-stdin]                   set the password remote clients log in with
                                                           (bcrypt hash in config.yaml; needed to listen beyond localhost)
  smind user list|add|remove|set-role|token               manage optional users and roles (read-only, operator, admin, service-account)
  smind service install|uninstall|status|start|stop|restart [--system]
                                                           run the daemon under systemd (Linux) or launchd (macOS)
  smind service install [--system] [--home <dir>] [--path <PATH>] [--no-start]
  smind service logs [-f] [-n <lines>]                    tail the daemon's own log (daemon.log)

  smind relay [--listen <addr>] [--data-dir <dir>]        start the self-hostable E2EE relay
  smind relay host new|ls|rm|rotate [<id>]                manage relay hosts (prints a relay:// URL once)
  smind host add|ls|rm|invite|approve|reject|enable-reverse|disable-reverse|rename|test|route|audit   pair and manage connected hosts (needs fleet.enabled)
  smind identity reset [--yes]                            give this copy a new relay and host identity, forget pairings
                                                           (daemon stopped; backs up to identity-backups/; humans only)

  smind workspace create <repoPath> <name> <policy>       register a workspace
  smind workspace rename <id> <name>                      rename a workspace
  smind workspace ls                                      list workspaces
  smind workspace setup show|set|clear <workspaceId>      worktree setup/teardown scripts
  smind workspace readiness [workspaceId] [--json]        check whether a repo is ready for agents
                                                           [--setup-file F|-] [--teardown-file F|-]
  smind script ls|set|rm|start|stop <task> [name]         dev scripts of the task's workspace
  smind workspace ssh <workspaceId> [set <target>|clear]  run a workspace's tasks on a Linux SSH target without a remote daemon

  smind account add [--base-url <url>] <provider> <label> < credential
                                                           register an API-key account (key from stdin)
  smind account ls                                        list accounts
  smind account rm <id>                                    remove an account
  smind account test <provider>                           check whether a provider looks ready to run
  smind account usage [--refresh] [--json]               plan usage windows from CLI sources

  smind space create <workspaceId> <title>                create a space within a workspace
  smind space ls <workspaceId>                             list a workspace's spaces

  smind task new <workspaceId> <title> [--space <id>]     create a task, optionally scoped to a space
      [--no-worktree] [--profile <id>]                       use scratch cwd, or select a profile’s default worktree mode
      [--ssh-target <target>] [--ssh-claude <cmd>]           run this task on a Linux SSH target
      [--budget <usd>]                                     cap the reported cost of its task tree (root tasks only)
  smind task budget <taskId> [<usd> | --clear]            show, set or clear a root task's tree budget (humans only)
  smind task keep <taskId> [--off]                        never garbage-collect this task's worktree (humans only)
  smind task ls <workspaceId>                              list a workspace's tasks
  smind task tree <workspaceId> | --task <taskId> [--json]  show the task hierarchy with run state, permissions and cost
  smind task send <taskId> <provider> <prompt>            start a run, stream it (Ctrl+C to detach)
                                                           [--chat <chatId>] [--mode <permissionMode>] [--auto-accept]
  smind task runs <taskId> [--chat <chatId>]              list a task's runs, optionally per chat
  smind task chat ls <taskId> [--all]                     list a task's chats (ID, title, provider, archived)
  smind task handoff show <taskId>                        print current handoff note
  smind task chat new <taskId> [title] [--no-seed]        create a chat
  smind task chat fork <chatId> --at <runId> [--seeded]    fork a chat at a finished turn
  smind turn undo <runId> [--dry-run] [--confirm-shared]  restore the files one turn changed (humans only)
  smind task chat rename <chatId> <title>                 rename a chat
  smind task chat archive <chatId>                        archive a chat
  smind task mode <runId> [--auto-accept on|off] [<mode>]  change a live run's permission mode or auto-accept (humans only)
  smind task attach <runId>                                stream a run (Ctrl+C to detach)
  smind task logs <runId> [-f|--follow] [--tail N]        show (or follow) a run's history
  smind task approve <runId> [<requestId>] [<optionId>]   allow a run's pending permission request
  smind task stop <runId>                                  stop a running run
  smind task archive <taskId> [--delete-branch] [--force]  archive a task (shows what it puts at risk first)
  smind task follow <followerTaskId> <targetTaskId>      hear about a task's finished runs without sending to it
      [--kinds run|failure|handoff] [--until <RFC3339>] [--chat <chatId>]
  smind task unfollow <followId> | <followerTaskId> <targetTaskId>  cancel an explicit follow
  smind line status|stop|release --workspace <id>          workspace line stop (pull/refuse new runs; release is human-only)
  smind line report [--since 7d] [--workspace <id>] [--json]
                                                           per-station first-pass rate, rework, wait/work latency and Human touches (read-only)
                                                           stop: --reason <reason> [--halt-runs]
  smind memory list|show|add|edit|approve|delete           review the scoped agent memory (edit/approve/delete are human-only)
  smind knowledge search|rebuild|status                    query, rebuild, or inspect a workspace's knowledge search index
  smind company show|set|clear                             the Human's company profile new chats start with (set/clear are human-only)
  smind goal ls|show|create|edit|stop|export|import        the Human's goals; agents read them, every write is human-only

  smind profile add <name> <provider> [--mode <permissionMode>] [--auto-accept]
      [--thinking-level=<level>] [--model=<model>] [--code-mode=true|false|default]
      [--notes=<text>]                                    create an agent profile
  smind profile ls                                         list agent profiles
  smind profile rm <id>                                    remove an agent profile
  smind profile seed roles [--check | --diff [seat[.field]] | --apply
      [--backup-dir <dir>] [--take <seat>[.<field>]]... [--dry-run]]
                                                           create the missing role-pack seats; --check, --diff
                                                           and --apply sync their fields with the pack

  smind usage [--since <RFC3339>] [--until <RFC3339>]     token usage per run, provider, model, or task
      [--scope runs|all] [--by workspace|task|chat|run|provider|model]

  smind scratch usage|clean [--json]                      scratch disk usage (task temp dirs), or delete closed tasks' scratch

  smind cache usage [--json] [--paths]                    toolchain cache sizes (Go build and module caches, npm, bun, scratch)
  smind cache trim [--budget <size>] [--yes] [--json]     trim the Go build cache to a budget (default 60G; dry run without --yes)

  smind tools [ls|enable|disable] [<id>...]               optional tool sets (goals, memory, validation, ...); all off by default
  smind plugin install <source>                           install a plugin DISABLED and show what it would run
                                                           (a directory, git+<url>@<40-hex sha>, <archive>#sha256=<hash>, or builtin:<name>)
  smind plugin link <dir>                                 use a directory in place (development; never copied or deleted)
  smind plugin list|show|enable|disable|remove|update|reload|logs
                                                           manage plugins (humans only, local only; run "smind plugin" for flags)

  smind automation list|show|create|enable|disable|resume|fire|audit|memory|delete
                                                           signal -> task rules (humans only, local only; run "smind automation" for flags)
  smind validation contract submit|show, list|show        write a validation contract before code; read validator verdicts
                                                           (run "smind validation" for flags; smind never merges)
  smind eval run|scheduled|ls|show|compare                 agent eval sets; run and scheduled are live actions (humans only; run "smind eval" for flags)

  smind skill ls [--target claude|agents|codex|all]       bundled orchestration skills x targets (installed/modified/missing)
  smind skill install [--target ...] [--force] [name...]  install the bundled skills (explicit; no daemon needed)
  smind skill uninstall [--target ...] [name...]          remove only the files smind installed


  smind policy init|show|test|audit                       permission policy engine: write the template, show rules, explain a command, list decisions
                                                           (humans only; the engine is off until steward.policy.enabled; run "smind policy" for flags)

  smind guardrail show|set|clear|hits|allow|revoke         opt-in content guardrail on prompts and smind tool results
                                                           (set, clear, allow and revoke are for humans; run "smind guardrail" for flags)

  smind permission show --reveal [--index N] <requestId> | --run <runId> --call <toolCallId>
                                                           print one redacted heredoc body elided from a permission card or tool call (humans only)

  smind browser <status|enable|disable|allow add <host>|allow rm <host>|clear> --workspace <id>
                                                           the per-workspace agent browser switch and allowlist (humans only;
                                                           only as strong as the local principal: a local connection that
                                                           does not identify itself counts as the human)

  smind push test [<device id prefix>]                    send a test notification to phones registered for push

  smind cooldown ls                                       list providers cooling down after a rate limit
  smind cooldown clear <provider>                         I reset my quota: clear a provider cooldown, retry held runs now (humans only)

  smind run health [--stale <minutes>] [--overdue <duration>] [--json]
                                                           running runs that are stale, overdue or rate-limited (read-only)
  smind runs efficiency <run-id|--profile <id|name>> [--json]
                                                           per-run or per-profile/provider efficiency summary (turns, TTFT, tool splits, cache)
  smind runs prune [--dry-run]                            delete detailed history of finished runs older than runs.historyRetentionDays (humans only)
  smind db compact                                        shrink smind.db after pruning (holds the write lock; humans only)
  smind doctor [--json]                                   check provider session retention (read-only; never edits a CLI setting)
  smind debug memory [--json]                             the running daemon's memory: Go heap, RSS/footprint, run history cache (local only)

  smind model suggest [--kind quick|default|deep] [--free] [--json]   rank models using cached quota
  smind provider update <id> [--models a,b] [--add-models a,b]   edit an instance in config.yaml: its model list, extra models, disallowed tools
      [--disallow T,U] [--inherit-claude-config=true|false]     (humans only; applied live; keys stay on the Providers settings)

  smind update [--check] [--version <v>] [--force]        update this binary to the latest release (SHA-256 verified)
      [--dry-run] [--json]                                 --check only reports; refuses while runs are active unless --force
  smind update --from-source <ref> [--repo <path>]        build a git ref and install it (humans only): back up the binary and DB,
      [--app] [--drain-timeout <duration>]                 drain, swap, restart from a login shell, roll back if unhealthy

Every subcommand except "serve", "skill", "config", "set-password", "user" and "update" talks to a locally running daemon over its
WebSocket API, authenticating with the token the daemon itself wrote to
~/.smind/token (override the home directory with $SMIND_HOME).
`)
}
