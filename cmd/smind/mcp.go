package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spacingmind/smind/internal/goal"
	"github.com/spacingmind/smind/internal/steward"
	"github.com/spacingmind/smind/internal/version"
	"github.com/spacingmind/smind/internal/wsclient"
)

// cmdMcpUsage is printed when `mcp` is invoked with no (or an unknown)
// subcommand. The group covers both ADR-0017's orchestrator-facing MCP
// server (`serve`) and ADR-0018's agent-side MCP server management
// (add|ls|rm|enable|disable), which manage the daemon-global mcp_servers
// registry runs are handed (internal/mcpservers.Registry) -- unrelated
// registries sharing one command-group name, matching resolved decision 8.
const cmdMcpUsage = "usage: smind mcp <serve|browser|fast|lazy|code|add|ls|rm|enable|disable> ..."

// cmdMcp dispatches the `smind mcp` command group.
func cmdMcp(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, cmdMcpUsage)
		return 2
	}
	switch args[0] {
	case "serve":
		return cmdMcpServe(args[1:])
	case "browser":
		return cmdMcpBrowser(args[1:])
	case "fast":
		return cmdMcpFast(args[1:])
	case "lazy":
		return cmdMcpLazy(args[1:])
	case "code":
		return cmdMcpCode(args[1:])
	case "add":
		return cmdMcpAdd(args[1:])
	case "ls":
		return cmdMcpList(args[1:])
	case "rm":
		return cmdMcpRemove(args[1:])
	case "enable":
		return cmdMcpSetEnabled(args[1:], true)
	case "disable":
		return cmdMcpSetEnabled(args[1:], false)
	default:
		fmt.Fprintf(os.Stderr, "smind mcp: unknown subcommand %q\n", args[0])
		fmt.Fprintln(os.Stderr, cmdMcpUsage)
		return 2
	}
}

// cmdMcpServe runs the MCP server over stdio (ADR-0017): a thin client of
// the already-running daemon -- every tool call is a wsapi RPC over the
// one /ws connection dialed here, exactly like every other CLI
// subcommand. It dials before speaking any MCP so an unreachable daemon
// fails fast with a clear stderr message (resolved decision 5), rather
// than as a stream of per-tool-call transport errors; and it exits when
// stdin closes (the orchestrating client went away) or on SIGINT/SIGTERM.
func cmdMcpServe(args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, cmdMcpUsage)
		return 2
	}

	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "mcp serve: %v\n", err)
		return 1
	}
	defer client.Close()

	// ADR-0041 S2b: a seat run's built-in smind entry carries the run's id.
	// Identify as that run so the daemon applies its run-scoped rules (own
	// task/chat ids, no administrative methods). This is a drift guard, not
	// a sandbox (an agent with a shell can read the daemon token). Fail
	// closed: the agent sees this MCP server fail to start instead of
	// running with hidden full powers.
	if runID := os.Getenv("SMIND_RUN_ID"); runID != "" {
		if err := client.Call(context.Background(), "session.identify", map[string]any{"runId": runID}, nil); err != nil {
			fmt.Fprintf(os.Stderr, "mcp serve: identify as run %s: %v\n", runID, err)
			return 1
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// A daemon restart kills this /ws connection; without this race the
	// MCP server would keep serving (every tool call failing with a
	// transport error) until the host closed its stdin. Exiting non-zero
	// lets the MCP host notice and respawn us against the new daemon
	// (ADR-0017 resolved decision 5's "daemon must already be running"
	// read the same way at runtime, not just at startup).
	srv, err := seatServerFor(client)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mcp serve: %v\n", err)
		return 1
	}
	srvDone := make(chan error, 1)
	// not under crash.Go: only forwards srv.Run's result to a channel
	go func() { srvDone <- srv.Run(ctx, &mcp.StdioTransport{}) }()

	select {
	case err := <-srvDone:
		// A signal-driven shutdown or the client closing stdin are normal
		// ends for a stdio server, not failures.
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, io.EOF) {
			fmt.Fprintf(os.Stderr, "mcp serve: %v\n", err)
			return 1
		}
		return 0
	case <-client.Done():
		fmt.Fprintln(os.Stderr, "mcp serve: lost connection to the smind daemon (was it restarted?); exiting -- the MCP host should restart this server")
		return 1
	}
}

// seatServerFor is `mcp serve`'s catalogue decision, split out so a test
// can drive it without a daemon: the Lead's tools by default, or exactly
// one seat's catalogue (ADR-0045's validator, ADR-0047 §6's steward,
// #1589's Chief of Staff, #1585's Support seat, #1586's Growth seat). An
// invalid seat env fails closed, and both seat envs set is refused
// outright -- a seat serves one catalogue, never a blend.
func seatServerFor(client *wsclient.Client) (*mcp.Server, error) {
	senv, isSteward, serr := stewardEnvFromOS()
	venv, isValidator, verr := validatorEnvFromOS()
	if isValidator && isSteward {
		return nil, fmt.Errorf("both a validator seat env and %s are set: a seat serves exactly one catalogue, never both", steward.EnvReviewID)
	}
	seat, isGoalSeat, gerr := goalSeatFromOS()
	if isGoalSeat && (isValidator || isSteward) {
		return nil, fmt.Errorf("%s is set with another seat env: a seat serves exactly one catalogue, never both", goal.EnvSeat)
	}
	if isGoalSeat {
		if gerr != nil {
			return nil, gerr
		}
		switch seat {
		case goal.SupportSeatEnv:
			return newSupportMCPServer(client), nil
		case goal.GrowthSeatEnv:
			return newGrowthMCPServer(client), nil
		}
		return newChiefOfStaffMCPServer(client), nil
	}
	if isValidator {
		if verr != nil {
			return nil, verr
		}
		return newValidatorMCPServer(client, venv), nil
	}
	if isSteward {
		if serr != nil {
			return nil, serr
		}
		return newStewardMCPServer(client, senv), nil
	}
	allow, aerr := allowlistFromEnv()
	if aerr != nil {
		return nil, aerr
	}
	srv := newMCPServerFor(client, toolSwitchFrom(context.Background(), client))
	applyToolAllowlist(srv, allow)
	return srv, nil
}

// newMCPServer builds the MCP server and registers its tool catalog: the
// read-only/simple wrappers of ADR-0017's tool set. Approval tools are
// deliberately absent entirely (resolved decision 1) -- the human approves
// via `smind task approve` or the web UI, never the orchestrating agent.
func newMCPServer(client *wsclient.Client) *mcp.Server {
	return newMCPServerWith(client, mcpInstructions)
}

func newMCPServerWith(client *wsclient.Client, instructions string) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "smind",
		Title:   "sMind",
		Version: version.Version,
	}, &mcp.ServerOptions{Instructions: instructions})
	registerMCPTools(srv, client)
	return srv
}
