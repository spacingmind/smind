package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mattn/go-isatty"

	"github.com/spacingmind/smind/internal/config"
	listenerfiles "github.com/spacingmind/smind/internal/listeners"
	"github.com/spacingmind/smind/internal/relay/bridge"
	"github.com/spacingmind/smind/internal/relay/client"
	"github.com/spacingmind/smind/internal/relay/connecturi"
	"github.com/spacingmind/smind/internal/relay/devices"
	"github.com/spacingmind/smind/internal/relay/e2ee"
	"github.com/spacingmind/smind/internal/relay/pairing"
	relaypb "github.com/spacingmind/smind/internal/relay/relaypb"
	"github.com/spacingmind/smind/internal/relay/server"
	"github.com/spacingmind/smind/internal/securefile"
	"github.com/spacingmind/smind/internal/wsapi"
)

// cmdRelay runs the self-hostable relay server (`smind relay`), or manages
// its relay host enrollments (`smind relay host ...`), or configures
// this daemon as a relay *client* (`smind relay connect`/`smind relay
// offer`) -- a different role from operating a relay: see internal/relay/
// bridge's doc comment.
//
//	smind relay [--listen <addr>] [--data-dir <dir>] [--max-devices-per-host <n>] [--allowed-origin <origin> ...]
//	           [--no-default-web-origin] [--tls-cert <pem> --tls-key <pem>]
//	smind relay host new <id> [--method grpc|socket]    (prints a relay:// URL once)
//	smind relay host ls
//	smind relay host rm <id>
//	smind relay host rotate <id> [--method grpc|socket] (prints a new relay:// URL once)
//	smind relay connect [--fingerprint <hex>] <relay-url>
//	smind relay connect [--fingerprint <hex>] <relay-address> <host-id> <secret>
//	smind relay offer [--desktop | --web] [--window <duration>] [--max-devices <n>]
//	smind relay devices ls [--pending] | approve <id> | revoke <id> | rename <id> <label>
//
// A "relay host" is one daemon's mailbox on a relay (a host id plus an
// admission secret). `smind relay workspace ...` is the deprecated name for
// `smind relay host ...`; the wire format (proto `workspace_id`, the offer's
// `ws` key) and the stored files keep the old word (ADR-0031 D12).
func cmdRelay(args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "host":
			return cmdRelayHost(args[1:])
		case "workspace":
			fmt.Fprintln(os.Stderr, "smind relay: \"relay workspace\" is deprecated; use \"smind relay host\"")
			return cmdRelayHost(args[1:])
		case "connect":
			return cmdRelayConnect(args[1:])
		case "offer":
			return cmdRelayOffer(args[1:])
		case "devices":
			return cmdRelayDevices(args[1:])
		case "ban":
			return cmdRelayBan(args[1:])
		case "-h", "--help", "help":
			printRelayUsage(os.Stdout)
			return 0
		}
	}

	cfg, code := parseRelayServeFlags(args, os.Stderr)
	if code != 0 {
		return code
	}
	if err := server.Run(context.Background(), cfg); err != nil {
		log.Fatalf("relay: %v", err)
	}
	return 0
}

// parseRelayServeFlags reads the flags of `smind relay` (the server). A
// non-zero code means the process should exit with it, usage having been
// printed to stderr.
func parseRelayServeFlags(args []string, stderr io.Writer) (server.Config, int) {
	fs := flag.NewFlagSet("relay", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", server.DefaultListenAddr, "listen address (native gRPC)")
	grpcWebListen := fs.String("grpc-web-listen", server.DefaultGRPCWebListenAddr, "listen address for the same RPCs over grpc-web")
	listenMux := fs.String("listen-mux", "", "single-port mux listen address serving native gRPC, grpc-web, and /healthz on one TLS/h2 (or h2c) listener")
	muxH2C := fs.Bool("mux-h2c", false, "with --listen-mux, serve plaintext HTTP/1.1 + h2c behind a TLS-terminating reverse proxy")
	dataDir := fs.String("data-dir", "", "relay data directory (default $SMIND_HOME/relay)")
	maxDevices := fs.Int("max-devices-per-host", server.DefaultMaxDevicesPerHost, "maximum devices attached to one relay host at once")
	maxStreamDuration := fs.Duration("max-stream-duration", server.DefaultMaxStreamDuration, "maximum lifetime of a control or data stream before closing cleanly for reconnect")
	openEnrolment := fs.Bool("open-enrolment", false, "enable the additive Enrol RPC so daemons can self-enrol (off by default)")
	var trustedProxyCIDRs originValues
	fs.Var(&trustedProxyCIDRs, "trusted-proxy-cidr", "proxy IP or CIDR whose forwarded client-IP headers are trusted (repeatable; SMIND_RELAY_TRUSTED_PROXY_CIDRS does the same)")
	maxHosts := fs.Int("max-hosts", server.DefaultMaxHosts, "maximum enrolled hosts held by the relay")
	enrolPerHour := fs.Int("enrol-per-ip-hour", server.DefaultEnrolPerIPHour, "maximum enrolments per client IP per hour")
	enrolPerDay := fs.Int("enrol-per-ip-day", server.DefaultEnrolPerIPDay, "maximum enrolments per client IP per day")
	maxConcurrentPerIP := fs.Int("max-concurrent-per-ip", server.DefaultMaxConcurrentAttemptsPerIP, "maximum concurrent connection attempts per client IP")
	unusedHostTTL := fs.Duration("unused-host-ttl", server.DefaultUnusedHostTTL, "garbage-collect self-enrolled hosts never admitted within this duration")
	idleHostTTL := fs.Duration("idle-host-ttl", server.DefaultIdleHostTTL, "garbage-collect hosts idle for this duration")
	tlsCert := fs.String("tls-cert", "", "serve this PEM certificate chain (e.g. Let's Encrypt) instead of a self-signed one; needs --tls-key")
	tlsKey := fs.String("tls-key", "", "the PEM private key for --tls-cert")
	var allowedOrigins originValues
	fs.Var(&allowedOrigins, "allowed-origin", "browser origin also accepted on the grpc-web listener (repeatable; browsers are otherwise accepted only from https://app.spacingmind.com)")
	noDefaultWebOrigin := fs.Bool("no-default-web-origin", false, "do not accept https://app.spacingmind.com as a browser origin (only the --allowed-origin ones remain)")
	if err := fs.Parse(args); err != nil {
		return server.Config{}, 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "smind relay: unexpected argument %q\n\n", fs.Arg(0))
		printRelayUsage(stderr)
		return server.Config{}, 2
	}
	if *dataDir == "" {
		*dataDir = server.RelayDir()
	}
	if *muxH2C && strings.TrimSpace(*listenMux) == "" {
		fmt.Fprintln(stderr, "smind relay: --mux-h2c requires --listen-mux")
		return server.Config{}, 2
	}
	if *maxDevices < 1 {
		fmt.Fprintln(stderr, "smind relay: --max-devices-per-host must be at least 1")
		return server.Config{}, 2
	}
	if *maxHosts < 1 {
		fmt.Fprintln(stderr, "smind relay: --max-hosts must be at least 1")
		return server.Config{}, 2
	}
	if *enrolPerHour < 1 || *enrolPerDay < 1 || *maxConcurrentPerIP < 1 {
		fmt.Fprintln(stderr, "smind relay: enrolment and concurrency limits must be at least 1")
		return server.Config{}, 2
	}
	if *maxStreamDuration < 0 || *unusedHostTTL < 0 || *idleHostTTL < 0 {
		fmt.Fprintln(stderr, "smind relay: duration flags must not be negative")
		return server.Config{}, 2
	}
	if (*tlsCert == "") != (*tlsKey == "") {
		fmt.Fprintln(stderr, "smind relay: --tls-cert and --tls-key must be given together")
		return server.Config{}, 2
	}
	origins, err := resolveRelayOrigins(allowedOrigins.values, os.Getenv(relayAllowedOriginsEnv))
	if err != nil {
		fmt.Fprintf(stderr, "smind relay: %v\n", err)
		return server.Config{}, 2
	}
	proxyCIDRs, err := resolveTrustedProxyCIDRs(trustedProxyCIDRs.values, os.Getenv(relayTrustedProxyCIDRsEnv))
	if err != nil {
		fmt.Fprintf(stderr, "smind relay: %v\n", err)
		return server.Config{}, 2
	}
	return server.Config{
		ListenAddr:         *listen,
		GRPCWebListenAddr:  *grpcWebListen,
		MuxListenAddr:      strings.TrimSpace(*listenMux),
		MuxH2C:             *muxH2C,
		DataDir:            *dataDir,
		MaxDevicesPerHost:  *maxDevices,
		MaxStreamDuration:  *maxStreamDuration,
		OpenEnrolment:      *openEnrolment,
		TrustedProxyCIDRs:  proxyCIDRs,
		MaxHosts:           *maxHosts,
		EnrolPerIPHour:     *enrolPerHour,
		EnrolPerIPDay:      *enrolPerDay,
		MaxConcurrentPerIP: *maxConcurrentPerIP,
		UnusedHostTTL:      *unusedHostTTL,
		IdleHostTTL:        *idleHostTTL,
		TLSCertFile:        *tlsCert,
		TLSKeyFile:         *tlsKey,
		ListenersDir:       filepath.Join(config.Dir(), "listeners"),
		AllowedOrigins:     origins,
		NoDefaultWebOrigin: *noDefaultWebOrigin,
	}, 0
}

// relayTrustedProxyCIDRsEnv is the comma-separated counterpart of
// --trusted-proxy-cidr for container deployments.
const relayTrustedProxyCIDRsEnv = "SMIND_RELAY_TRUSTED_PROXY_CIDRS"

func resolveTrustedProxyCIDRs(flagValues []string, env string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(source string, values ...string) error {
		for _, v := range values {
			v = strings.TrimSpace(v)
			if v == "" || seen[v] {
				continue
			}
			seen[v] = true
			if _, err := server.ParseTrustedProxyCIDRs([]string{v}); err != nil {
				return fmt.Errorf("%s: %v", source, err)
			}
			out = append(out, v)
		}
		return nil
	}
	if err := add("--trusted-proxy-cidr", flagValues...); err != nil {
		return nil, err
	}
	if err := add(relayTrustedProxyCIDRsEnv, splitRelayOriginsEnv(env)...); err != nil {
		return nil, err
	}
	return out, nil
}

// relayAllowedOriginsEnv is the comma-separated counterpart of the
// repeatable --allowed-origin flag, for containers that cannot easily pass
// the flag.
const relayAllowedOriginsEnv = "SMIND_RELAY_ALLOWED_ORIGINS"

// parseRelayOrigins is the browser-origin validator the relay server owns.
var parseRelayOrigins = server.ParseAllowedOrigins

// originValues is the repeatable --allowed-origin flag: every occurrence
// appends one origin.
type originValues struct {
	values []string
}

func (o *originValues) String() string {
	if o == nil {
		return ""
	}
	return strings.Join(o.values, ",")
}

func (o *originValues) Set(v string) error {
	o.values = append(o.values, v)
	return nil
}

// splitRelayOriginsEnv splits a relayAllowedOriginsEnv value into origins:
// comma separated, each trimmed, empty items dropped.
func splitRelayOriginsEnv(env string) []string {
	var values []string
	for _, v := range strings.Split(env, ",") {
		if v = strings.TrimSpace(v); v != "" {
			values = append(values, v)
		}
	}
	return values
}

// resolveRelayOrigins merges the operator's browser origins for the
// grpc-web listener: the --allowed-origin values first, then the env
// values, de-duplicated by exact string, each validated and normalised by
// parseRelayOrigins. Nothing configured: nil, and the server applies its
// default origin. An invalid value's error names it and where it came
// from, so the relay refuses to start before it listens.
func resolveRelayOrigins(flagValues []string, env string) ([]string, error) {
	seen := map[string]bool{}
	var origins []string
	add := func(source string, values ...string) error {
		for _, v := range values {
			if seen[v] {
				continue
			}
			seen[v] = true
			parsed, err := parseRelayOrigins([]string{v})
			if err != nil {
				return fmt.Errorf("%s: %q: %v", source, v, err)
			}
			origins = append(origins, parsed...)
		}
		return nil
	}
	if err := add("--allowed-origin", flagValues...); err != nil {
		return nil, err
	}
	if err := add(relayAllowedOriginsEnv, splitRelayOriginsEnv(env)...); err != nil {
		return nil, err
	}
	return origins, nil
}

// relayConnectNote says what connecting does and does not do: the word
// "workspace" here is smind's own, which a relay host is unrelated to.
const relayConnectNote = "Connecting registers this daemon once with the relay; every paired client sees all of this daemon's workspaces, spaces and tasks; nothing is created in smind."

// relayHostSecretNote is printed after a host secret: it is shown once, and
// the relay restarts to pick up a store change.
const relayHostSecretNote = "Give this to the daemon's pairing flow; the relay stores only its hash."

// cmdRelayHost enrolls, lists, removes, or rotates a relay host. new and
// rotate print one relay:// URL. --method grpc|socket (default grpc) is
// written as method= on that URL. The operator does not type the address,
// the port, or the query. The verb switch stays in this function: the docs
// command tree reads these case labels and rejects an unknown verb.
func cmdRelayHost(args []string) int {
	dataDir := server.RelayDir()
	listenersDir := filepath.Join(config.Dir(), "listeners")
	stdout, stderr := os.Stdout, os.Stderr
	fs := flag.NewFlagSet("relay host", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, "usage: smind relay host new|rotate <id> [--method grpc|socket]\n       smind relay host ls\n       smind relay host rm <id>\n")
	}
	methodFlag := fs.String("method", connecturi.MethodGRPC, "transport written into the relay URL: grpc or socket")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(pos) == 0 {
		printRelayUsage(stderr)
		return 2
	}
	method := strings.TrimSpace(*methodFlag)
	if method != connecturi.MethodGRPC && method != connecturi.MethodSocket {
		fmt.Fprintln(stderr, "smind relay host: --method must be grpc or socket")
		return 2
	}
	switch pos[0] {
	case "new", "rotate":
		if len(pos) != 2 {
			fmt.Fprintf(stderr, "usage: smind relay host %s <id>\n", pos[0])
			return 2
		}
		issue, verb := server.EnrollHost, "enrolled"
		if pos[0] == "rotate" {
			issue, verb = server.RotateHost, "rotated (the old secret stops admitting once the relay restarts)"
		}
		secret, err := issue(dataDir, pos[1])
		if err != nil {
			log.Fatalf("relay: %v", err)
		}
		link, _, _, err := buildHostURLs(dataDir, listenersDir, pos[1], secretHex(secret), method)
		if err != nil {
			fmt.Fprintln(stderr, "smind relay host: could not write the relay link; nothing was printed")
			return 1
		}
		fmt.Fprintf(stdout, "relay host %q %s. Raw secret (shown ONCE, not retrievable again):\n\n  %s\n\n%s\n%s\n\n%s\n", pos[1], verb, link, connecturi.SentenceGRPC, connecturi.SentenceSocket, relayHostSecretNote)
		return 0
	case "rm":
		if len(pos) != 2 {
			fmt.Fprintln(stderr, "usage: smind relay host rm <id>")
			return 2
		}
		if err := server.RemoveHost(dataDir, pos[1]); err != nil {
			log.Fatalf("relay: %v", err)
		}
		fmt.Fprintf(stdout, "relay host %q removed (it stops admitting once the relay restarts)\n", pos[1])
		return 0
	case "ls":
		if len(pos) != 1 {
			fmt.Fprintln(stderr, "usage: smind relay host ls")
			return 2
		}
		ids, err := server.ListHosts(dataDir)
		if err != nil {
			log.Fatalf("relay: %v", err)
		}
		sort.Strings(ids)
		if len(ids) == 0 {
			fmt.Fprintln(stdout, "(no relay hosts enrolled)")
			return 0
		}
		for _, id := range ids {
			fmt.Fprintln(stdout, id)
		}
		return 0
	default:
		fmt.Fprintf(stderr, "smind relay host: unknown subcommand %q\n\n", pos[0])
		printRelayUsage(stderr)
		return 2
	}
}

// buildHostURLs writes both transports from one enrollment. shown is the URL
// for method. The secret is only inside the URLs.
func buildHostURLs(dataDir, listenersDir, id, secretHex, method string) (shown, grpcURL, socketURL string, err error) {
	fp := server.StoredCertFingerprint(dataDir)
	native, web := relayListenerAddrs(listenersDir)
	grpcAddr, err := connecturi.ClientAddr(connecturi.MethodGRPC, native, web)
	if err != nil {
		return "", "", "", err
	}
	sockAddr, err := connecturi.ClientAddr(connecturi.MethodSocket, native, web)
	if err != nil {
		return "", "", "", err
	}
	grpcURL, err = connecturi.Format(grpcAddr, id, secretHex, fp, connecturi.MethodGRPC)
	if err != nil {
		return "", "", "", err
	}
	socketURL, err = connecturi.Format(sockAddr, id, secretHex, fp, connecturi.MethodSocket)
	if err != nil {
		return "", "", "", err
	}
	if method == connecturi.MethodSocket {
		return socketURL, grpcURL, socketURL, nil
	}
	return grpcURL, grpcURL, socketURL, nil
}

func relayListenerAddrs(dir string) (native, web string) {
	entries, err := listenerfiles.Read(dir, listenerfiles.ProcessAlive)
	if err != nil {
		return "", ""
	}
	for _, e := range entries {
		switch e.Name {
		case "relay":
			if native == "" {
				native = e.Addr
			}
		case "grpcweb":
			if web == "" {
				web = e.Addr
			}
		}
	}
	return native, web
}

// cmdRelayBan manages the relay server's persisted ban list (bans.json).
// The verb switch stays in this function so docs_drift_test.go discovers it.
func cmdRelayBan(args []string) int {
	return runRelayBan(args, server.RelayDir(), os.Stdout, os.Stderr)
}

func runRelayBan(args []string, defaultDataDir string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("relay ban", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, "usage: smind relay ban ls [--data-dir <dir>]\n       smind relay ban add <ip-or-cidr-or-host-id> [--data-dir <dir>]\n       smind relay ban rm <ip-or-cidr-or-host-id> [--data-dir <dir>]\n")
	}
	dataDir := fs.String("data-dir", defaultDataDir, "relay data directory (default $SMIND_HOME/relay)")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(pos) == 0 {
		fs.Usage()
		return 2
	}
	isIPOrCIDR := func(s string) bool {
		if _, err := netip.ParsePrefix(s); err == nil {
			return true
		}
		_, err := netip.ParseAddr(s)
		return err == nil
	}
	switch pos[0] {
	case "ls":
		if len(pos) != 1 {
			fs.Usage()
			return 2
		}
		ips, hosts, err := server.ListBans(*dataDir)
		if err != nil {
			fmt.Fprintf(stderr, "smind relay ban: %v\n", err)
			return 1
		}
		if len(ips) == 0 && len(hosts) == 0 {
			fmt.Fprintln(stdout, "(no bans configured)")
			return 0
		}
		for _, ip := range ips {
			fmt.Fprintf(stdout, "ip\t%s\n", ip)
		}
		for _, h := range hosts {
			fmt.Fprintf(stdout, "host\t%s\n", h)
		}
		return 0
	case "add":
		if len(pos) != 2 {
			fs.Usage()
			return 2
		}
		target := strings.TrimSpace(pos[1])
		if isIPOrCIDR(target) {
			if err := server.BanIP(*dataDir, target); err != nil {
				fmt.Fprintf(stderr, "smind relay ban: %v\n", err)
				return 1
			}
			fmt.Fprintf(stdout, "banned IP %s (restart the relay to reload bans.json)\n", target)
			return 0
		}
		if err := server.BanHost(*dataDir, target); err != nil {
			fmt.Fprintf(stderr, "smind relay ban: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "banned host %q (restart the relay to reload bans.json)\n", target)
		return 0
	case "rm":
		if len(pos) != 2 {
			fs.Usage()
			return 2
		}
		target := strings.TrimSpace(pos[1])
		if isIPOrCIDR(target) {
			if err := server.UnbanIP(*dataDir, target); err != nil {
				fmt.Fprintf(stderr, "smind relay ban: %v\n", err)
				return 1
			}
			fmt.Fprintf(stdout, "unbanned IP %s (restart the relay to reload bans.json)\n", target)
			return 0
		}
		if err := server.UnbanHost(*dataDir, target); err != nil {
			fmt.Fprintf(stderr, "smind relay ban: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "unbanned host %q (restart the relay to reload bans.json)\n", target)
		return 0
	default:
		fmt.Fprintf(stderr, "smind relay ban: unknown subcommand %q\n\n", pos[0])
		fs.Usage()
		return 2
	}
}

// cmdRelayConnect implements `smind relay connect`:
//   - No positional args (P16): open enrolment against the default hosted relay
//     (or `--relay <addr>` / SMIND_RELAY_ADDRESS). Requires a daemon password,
//     shows a consent notice (unless `--yes`), verifies TLS, calls `Enrol`,
//     and saves credentials at mode 0600.
//   - `<relay-url>`: pastes one `relay://` URL.
//   - `<relay-address> <host-id> <secret>`: manual self-hosted pairing.
func cmdRelayConnect(args []string) int {
	return runRelayConnect(args, config.Dir(), bridge.TLSProbe{}, os.Stdin, os.Stdout, os.Stderr)
}

// relayTLSProbe is what runRelayConnect needs from bridge.TLSProbe, so a test
// can stand in for the network.
type relayTLSProbe interface {
	Verify(address string) error
	Fingerprint(address string) (string, error)
}

// relayEnroller calls the relay's additive Enrol RPC. Tests may inject a fake
// or rely on defaultRelayEnroller with custom CA roots.
type relayEnroller interface {
	Enrol(ctx context.Context, address, fingerprint string) (hostID string, secret []byte, err error)
}

type defaultRelayEnroller struct {
	roots *x509.CertPool
}

func (e defaultRelayEnroller) Enrol(ctx context.Context, address, fingerprint string) (string, []byte, error) {
	var opts []client.DialOption
	if e.roots != nil {
		opts = append(opts, client.WithRootCAs(e.roots))
	}
	conn, err := client.Dial(address, fingerprint, opts...)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = conn.Close() }()
	return client.Enrol(ctx, relaypb.NewRelayClient(conn))
}

func rootsFromProbe(probe relayTLSProbe) *x509.CertPool {
	if tp, ok := probe.(bridge.TLSProbe); ok {
		return tp.Roots
	}
	if tp, ok := probe.(*bridge.TLSProbe); ok && tp != nil {
		return tp.Roots
	}
	return nil
}

const relayAddressEnv = "SMIND_RELAY_ADDRESS"

const relayConnectUsage = `usage: smind relay connect [--relay <addr>] [--fingerprint <hex>] [--yes]
       smind relay connect [--fingerprint <hex>] <relay-url>
       smind relay connect [--fingerprint <hex>] <relay-address> <host-id> <secret>

With no positional arguments, enrols this daemon on the hosted relay (or the
relay named by --relay / SMIND_RELAY_ADDRESS) after showing a consent notice.
Requires a daemon password first (run "smind set-password"). Pass --yes to
accept the consent notice non-interactively.

Or paste one relay:// URL. method=grpc (or omitted) dials native gRPC.
method=socket dials the WebSocket at the URL's own host and port. No port
means 443.

A relay with a certificate from a public CA is verified normally. For a
self-signed relay the certificate's fingerprint is shown and you confirm it
(compare it with the one "smind relay" printed), or pass it as --fingerprint.
The URL form does not prompt: a fingerprint in the URL is pinned, and no
fingerprint uses the system roots.
`

func runRelayConnect(args []string, dir string, probe relayTLSProbe, stdin io.Reader, stdout, stderr io.Writer) int {
	return runRelayConnectWith(args, dir, probe, defaultRelayEnroller{roots: rootsFromProbe(probe)}, stdin, stdout, stderr)
}

func runRelayConnectWith(args []string, dir string, probe relayTLSProbe, enroller relayEnroller, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("relay connect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, relayConnectUsage) }
	wantFP := fs.String("fingerprint", "", "pin this hex SHA-256 certificate fingerprint (no prompt); the relay must present it")
	relayAddr := fs.String("relay", "", "relay address for open enrolment (default relay.spacingmind.com:443 or SMIND_RELAY_ADDRESS)")
	yes := fs.Bool("yes", false, "accept the enrolment consent notice without prompting")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(pos) == 0 {
		return connectRelayEnrol(strings.TrimSpace(*relayAddr), strings.TrimSpace(*wantFP), *yes, dir, probe, enroller, stdin, stdout, stderr)
	}
	if strings.TrimSpace(*relayAddr) != "" {
		fmt.Fprintln(stderr, "smind relay connect: --relay cannot be combined with positional arguments")
		return 2
	}
	if len(pos) == 1 && strings.HasPrefix(strings.TrimSpace(pos[0]), "relay://") {
		return connectRelayURL(strings.TrimSpace(pos[0]), strings.TrimSpace(*wantFP), dir, probe, stdout, stderr)
	}
	if len(pos) != 3 {
		fs.Usage()
		return 2
	}
	if strings.HasPrefix(pos[0], "relay://") {
		fmt.Fprintln(stderr, "smind relay connect: pass the relay:// URL as the only argument")
		return 2
	}
	address, hostID, secret := pos[0], pos[1], pos[2]
	if _, err := hex.DecodeString(secret); err != nil {
		fmt.Fprintf(stderr, "smind relay connect: secret is not valid hex: %v\n", err)
		return 2
	}
	var pin []byte
	if *wantFP != "" {
		pin, err = hex.DecodeString(strings.TrimSpace(*wantFP))
		if err != nil || len(pin) != sha256.Size {
			fmt.Fprintln(stderr, "smind relay connect: --fingerprint must be 64 hex characters (the SHA-256 of the relay's certificate)")
			return 2
		}
	}

	fingerprint, trust, code := resolveRelayTrust(address, hex.EncodeToString(pin), probe, stdin, stdout, stderr)
	if code != 0 {
		return code
	}
	if err := bridge.SaveConfig(dir, bridge.Config{
		RelayAddress: address,
		WorkspaceID:  hostID, // bridge.Config keeps the wire name; it is the relay host id
		SecretHex:    secret,
		Fingerprint:  fingerprint,
	}); err != nil {
		fmt.Fprintf(stderr, "smind relay connect: %v\n", err)
		return 1
	}
	finishRelayConnect(stdout, address, hostID, trust, "")
	return 0
}

func normalizeRelayConnectAddr(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv(relayAddressEnv))
	}
	if raw == "" {
		raw = net.JoinHostPort(connecturi.OfficialHost, "443")
	}
	if strings.Contains(raw, "://") {
		return "", fmt.Errorf("relay address must be host or host:port, not a URL")
	}
	if host, port, err := net.SplitHostPort(raw); err == nil {
		if host == "" || port == "" {
			return "", fmt.Errorf("invalid relay address %q", raw)
		}
		return net.JoinHostPort(host, port), nil
	}
	if strings.ContainsAny(raw, "/ \t\r\n") {
		return "", fmt.Errorf("invalid relay address %q", raw)
	}
	return net.JoinHostPort(raw, "443"), nil
}

// connectRelayEnrol implements P16 zero-arg / `--relay` open enrolment:
// refuses without a daemon password, prints consent (requiring confirmation
// unless --yes), checks TLS trust (never silently pinning), calls Enrol, and
// saves credentials at mode 0600.
func connectRelayEnrol(relayFlag, wantFP string, yes bool, dir string, probe relayTLSProbe, enroller relayEnroller, stdin io.Reader, stdout, stderr io.Writer) int {
	address, err := normalizeRelayConnectAddr(relayFlag)
	if err != nil {
		fmt.Fprintf(stderr, "smind relay connect: %v\n", err)
		return 2
	}
	var suppliedFP string
	if wantFP != "" {
		pin, err := hex.DecodeString(wantFP)
		if err != nil || len(pin) != sha256.Size {
			fmt.Fprintln(stderr, "smind relay connect: --fingerprint must be 64 hex characters (the SHA-256 of the relay's certificate)")
			return 2
		}
		suppliedFP = hex.EncodeToString(pin)
	}

	// Gate 1: daemon password must be configured before enrolling.
	cfg, err := config.LoadFile(filepath.Join(dir, "config.yaml"))
	if err != nil {
		fmt.Fprintf(stderr, "smind relay connect: could not read daemon config: %v\n", err)
		return 1
	}
	if !cfg.Server.HasPassword() {
		fmt.Fprintln(stderr, `smind relay connect: a daemon password is required before enrolling with a relay; run "smind set-password" first (nothing was saved)`)
		return 1
	}

	// Gate 2: clear consent notice (+ interactive confirmation unless --yes).
	fmt.Fprintf(stdout, "Enrolling this daemon with relay %s:\n", address)
	fmt.Fprintln(stdout, "  - Traffic between this daemon and paired clients is end-to-end encrypted; the relay cannot read your code or messages.")
	fmt.Fprintln(stdout, "  - The relay sees connection metadata (IP address, host id, frame sizes and timing) for routing and abuse prevention (see docs/relay-privacy.md).")
	fmt.Fprintf(stdout, "  - %s\n", relayConnectNote)
	if !yes {
		fmt.Fprint(stdout, "Continue and enrol this daemon? [y/N] ")
		answer, _ := bufio.NewReader(stdin).ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "y", "yes":
		default:
			fmt.Fprintln(stderr, "smind relay connect: aborted; nothing was saved")
			return 1
		}
	}

	// Gate 3: TLS trust check. Even with --yes, never silently pin an untrusted cert.
	var (
		fingerprint string
		trust       string
		code        int
	)
	if suppliedFP != "" || !yes {
		fingerprint, trust, code = resolveRelayTrust(address, suppliedFP, probe, stdin, stdout, stderr)
		if code != 0 {
			return code
		}
	} else {
		verr := probe.Verify(address)
		switch {
		case verr == nil:
			fingerprint = ""
			trust = "certificate verified by system roots; no fingerprint to pin"
		case errors.Is(verr, bridge.ErrNotVerified):
			fmt.Fprintf(stderr, "smind relay connect: %s certificate is not trusted by system roots and will not be pinned silently under --yes; pass --fingerprint <hex> or run interactively; nothing was saved\n", address)
			return 1
		default:
			fmt.Fprintf(stderr, "smind relay connect: %v\n", verr)
			return 1
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	hostID, secret, err := enroller.Enrol(ctx, address, fingerprint)
	if err != nil {
		fmt.Fprintf(stderr, "smind relay connect: enrolment failed: %v\n", err)
		return 1
	}

	if err := bridge.SaveConfig(dir, bridge.Config{
		RelayAddress: address,
		WorkspaceID:  hostID,
		SecretHex:    secretHex(secret),
		Fingerprint:  fingerprint,
		Method:       connecturi.MethodGRPC,
	}); err != nil {
		fmt.Fprintf(stderr, "smind relay connect: %v\n", err)
		return 1
	}
	finishRelayConnect(stdout, address, hostID, trust, "native gRPC")
	return 0
}

// connectRelayURL dials the URL's own host and port with the method written
// in the URL. It does not prompt. A missing fingerprint that fails CA
// verification saves nothing and does not pin.
func connectRelayURL(raw, flagFP, dir string, probe relayTLSProbe, stdout, stderr io.Writer) int {
	result, err := connecturi.Dial(raw, flagFP, probe, bridge.ErrNotVerified)
	if err != nil {
		return connectURLFail(err, raw, stderr)
	}
	if err := bridge.SaveConfig(dir, bridge.Config{
		RelayAddress: result.Address,
		WorkspaceID:  result.HostID,
		SecretHex:    result.SecretHex,
		Fingerprint:  result.Fingerprint,
		Method:       result.Method,
	}); err != nil {
		fmt.Fprintln(stderr, "smind relay connect: could not save the relay link; nothing was saved")
		return 1
	}
	transport := "native gRPC"
	if result.Method == connecturi.MethodSocket {
		transport = "WebSocket"
	}
	finishRelayConnect(stdout, result.Address, result.HostID, result.Trust, transport)
	return 0
}

func finishRelayConnect(stdout io.Writer, address, hostID, trust, transport string) {
	if transport == "" {
		fmt.Fprintf(stdout, "connected to relay %s (relay host %q, %s)\n\n", address, hostID, trust)
	} else {
		fmt.Fprintf(stdout, "connected to relay %s (relay host %q, %s) using %s\n\n", address, hostID, trust, transport)
	}
	fmt.Fprintf(stdout, "`smind serve` will now dial this relay automatically. %s\n\n%s\n\n%s\n", relayConnectFollowup(address), relayLinkWarning, relayConnectNote)
}

func relayConnectFollowup(address string) string {
	if connecturi.IsOfficial(address) {
		return "The public host is desktop-only for now. Mobile is not supported on it."
	}
	return "Run `smind relay offer` for a pairing link for a mobile device or the desktop app."
}

func connectURLFail(err error, raw string, stderr io.Writer) int {
	msg := err.Error()
	if raw != "" && strings.Contains(msg, raw) {
		msg = "that relay link could not be used; nothing was saved"
	} else if link, perr := connecturi.Parse(raw); perr == nil && link.SecretHex != "" && strings.Contains(strings.ToLower(msg), link.SecretHex) {
		msg = "that relay link could not be used; nothing was saved"
	}
	switch {
	case errors.Is(err, connecturi.ErrBadLink), errors.Is(err, connecturi.ErrNoSecret), errors.Is(err, connecturi.ErrBadMethod):
		fmt.Fprintf(stderr, "smind relay connect: %s\n", msg)
		return 2
	case errors.Is(err, connecturi.ErrUntrusted):
		fmt.Fprintln(stderr, "smind relay connect: the relay certificate is not trusted and was not pinned; nothing was saved")
		return 1
	default:
		fmt.Fprintf(stderr, "smind relay connect: %s\n", msg)
		return 1
	}
}

// resolveRelayTrust decides what to store as the relay's fingerprint and how
// to describe it: "" for a CA-verified relay, the confirmed (or supplied)
// fingerprint otherwise. A non-zero code means connect must stop, having
// said why.
func resolveRelayTrust(address, suppliedFP string, probe relayTLSProbe, stdin io.Reader, stdout, stderr io.Writer) (fingerprint, trust string, code int) {
	if suppliedFP != "" {
		presented, err := probe.Fingerprint(address)
		if err != nil {
			fmt.Fprintf(stderr, "smind relay connect: %v\n", err)
			return "", "", 1
		}
		if presented != suppliedFP {
			fmt.Fprintf(stderr, "smind relay connect: %s presents certificate %s, not the --fingerprint you gave (%s); nothing was saved\n", address, presented, suppliedFP)
			return "", "", 1
		}
		return presented, "pinned fingerprint " + presented, 0
	}

	verr := probe.Verify(address)
	if verr == nil {
		return "", "certificate verified by system roots; no fingerprint to pin", 0
	}
	if !errors.Is(verr, bridge.ErrNotVerified) {
		fmt.Fprintf(stderr, "smind relay connect: %v\n", verr)
		return "", "", 1
	}
	presented, err := probe.Fingerprint(address)
	if err != nil {
		fmt.Fprintf(stderr, "smind relay connect: %v\n", err)
		return "", "", 1
	}
	fmt.Fprintf(stdout, "The relay at %s does not present a certificate your system trusts:\n  %v\n\nIts certificate fingerprint is\n\n  %s\n\nCompare it with the fingerprint \"smind relay\" printed when it started. Anyone who can answer this connection\nright now could present a different certificate, so only continue if they match.\nPin it and connect? [y/N] ", address, verr, presented)
	answer, _ := bufio.NewReader(stdin).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return presented, "pinned fingerprint " + presented, 0
	}
	fmt.Fprintln(stderr, "\nsmind relay connect: not confirmed; nothing was saved. (Run it again and confirm, pass --fingerprint <hex>, or give the relay a certificate from a public CA with \"smind relay --tls-cert/--tls-key\".)")
	return "", "", 1
}

// parseInterspersed is fs.Parse that also accepts flags after positional
// arguments (`connect addr host secret --fingerprint x`), returning the
// positionals in order.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// cmdRelayOffer implements `smind relay offer`: prints the pairing deep
// link (internal/relay/pairing.Offer.URL) for the relay connection `smind
// relay connect` configured, using this daemon's persisted long-lived E2EE
// keypair (generated on first use, see internal/relay/e2ee.LoadOrCreateKeyPair)
// as the offer's public key.
//
// With --desktop the additive native/method fields carry the exact gRPC endpoint.
// Legacy/mobile offers still use the grpc-web URL described below.
// The offer's Relay field carries the relay's grpc-web address, not the
// native-gRPC one `relay connect`/bridge.Config store for the daemon's own
// dial: a mobile client speaks grpc-web only (see Item 2's plan notes on
// why), so it needs the other listener. Since `smind relay connect` takes
// a single address (matching the plan's literal CLI signature) and has no
// way to learn the operator's actual --grpc-web-listen choice, this
// derives it by the same convention `smind relay`'s own flag defaults use
// (native port + 1, i.e. :7400 native / :7401 grpc-web) -- correct for the
// common default-ports case this milestone's own manual verification
// exercises, and clearly not general: an operator running a customized,
// non-adjacent pair of ports needs a real fix (recording the grpc-web
// address explicitly), which is Milestone 2 scope, not this one's.
func cmdRelayOffer(args []string) int {
	return runRelayOffer(args, config.Dir(), os.Stdout, os.Stderr, isatty.IsTerminal(os.Stdout.Fd()) || isatty.IsCygwinTerminal(os.Stdout.Fd()))
}

// relayLinkWarning is the consent wording printed whenever a person (not a
// script capturing stdout) is looking at an offer. It names the rotate
// command because the offer carries the relay host's admission secret, so
// rotating that secret is the only revocation.
const relayLinkWarning = pairing.LinkWarning

const defaultWebPairURL = pairing.DefaultWebURL

// runRelayOffer is cmdRelayOffer with its environment injected. stdout gets
// only the pairing URL, exactly as before, so `$(smind relay offer)` stays
// clean; everything meant for a person (the terminal QR, the warning, notes)
// goes to stderr. stdoutIsTTY or --qr turns the QR on; --png writes it to a
// file. An offer too long for any QR code is not an error: the URL is still
// printed and the QR is skipped with a note.
func runRelayOffer(args []string, dir string, stdout, stderr io.Writer, stdoutIsTTY bool) int {
	fs := flag.NewFlagSet("relay offer", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, `usage: smind relay offer [--desktop | --web] [--web-url <base>] [--window <duration>] [--max-devices <n>] [--qr] [--png <file> [--force]]

Prints a pairing link for a mobile device or the desktop app. The link goes to
stdout; with a terminal on stdout, or --qr, a QR code is drawn on stderr too.
--png writes the QR code to a file (mode 0600; --force overwrites).
--desktop prints a native gRPC pairing link for another desktop, including port 443 relays.
--web prints a browser pairing link instead.
--web-url <base> uses a self-hosted browser bundle and implies --web; the base
must be HTTPS (HTTP only for localhost), without a query or fragment.

Printing the link also opens a pairing window (--window, default 10m): the next
--max-devices (default 1) new devices that connect in that time are approved
automatically; any other new device waits for "smind relay devices approve".

`+relayLinkWarning+"\n")
	}
	desktop := fs.Bool("desktop", false, "print a native gRPC desktop pairing link")
	web := fs.Bool("web", false, "print a browser pairing link")
	webURL := fs.String("web-url", "", "browser bundle base URL (implies --web)")
	qr := fs.Bool("qr", false, "also draw the QR code on stderr (the default when stdout is a terminal)")
	pngPath := fs.String("png", "", "write the QR code as a PNG to `file`")
	force := fs.Bool("force", false, "with --png, overwrite an existing file")
	window := fs.Duration("window", devices.DefaultWindowDuration, "how long new devices are approved automatically after this offer")
	maxDevices := fs.Int("max-devices", devices.DefaultWindowSlots, "how many new devices the pairing window approves automatically")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 || (*force && *pngPath == "") {
		fs.Usage()
		return 2
	}
	if *window < time.Second || *maxDevices < 1 {
		fmt.Fprintln(stderr, "smind relay offer: --window must be at least 1s and --max-devices at least 1")
		return 2
	}

	webURLSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "web-url" {
			webURLSet = true
		}
	})
	base := ""
	if webURLSet {
		if err := pairing.ValidateWebURL(*webURL); err != nil {
			fmt.Fprintln(stderr, "smind relay offer: --web-url must be an https URL (http only for localhost) without a query or fragment")
			return 2
		}
		*web = true
		base = *webURL
	} else if *web {
		base = defaultWebPairURL
	}

	if *desktop && (*web || webURLSet) {
		fs.Usage()
		return 2
	}

	cfg, ok, err := bridge.LoadConfig(dir)
	if err != nil {
		fmt.Fprintf(stderr, "smind relay offer: %v\n", err)
		return 1
	}
	if !ok {
		fmt.Fprintln(stderr, "smind relay offer: no relay connection configured; run `smind relay connect '<relay-url>'` first")
		return 1
	}
	kp, err := e2ee.LoadOrCreateKeyPair(dir)
	if err != nil {
		fmt.Fprintf(stderr, "smind relay offer: %v\n", err)
		return 1
	}
	url, err := pairing.CreateURL(pairing.Connection{
		DaemonID: bridge.DaemonKeyID(kp), PublicKey: kp.Public(),
		RelayAddress: cfg.RelayAddress, SecretHex: cfg.SecretHex,
		Fingerprint: cfg.Fingerprint, WorkspaceID: cfg.WorkspaceID, RelayMethod: cfg.Method,
	}, base, *desktop)
	if err != nil {
		if errors.Is(err, pairing.ErrPublicRelayMobile) {
			fmt.Fprintln(stderr, "smind relay offer: mobile pairing is not available on the public host yet. The public host is desktop-only for now. Mobile is not supported on it.")
			return 1
		}
		fmt.Fprintf(stderr, "smind relay offer: %v\n", err)
		return 1
	}
	openOfferWindow(dir, *window, *maxDevices, stderr)
	fmt.Fprintln(stdout, url)

	showQR := *qr || stdoutIsTTY
	if !showQR && *pngPath == "" {
		return 0
	}
	code, err := pairing.EncodeQRFit(url)
	if errors.Is(err, pairing.ErrContentTooLong) {
		fmt.Fprintf(stderr, "\nThis link is too long for a QR code (%d bytes); copy the link above instead.\n", len(url))
	} else if err != nil {
		fmt.Fprintf(stderr, "smind relay offer: %v\n", err)
		return 1
	} else {
		if showQR {
			fmt.Fprintf(stderr, "\nScan with a mobile device or the desktop app:\n\n%s", code.Text())
		}
		if *pngPath != "" {
			if err := writeOfferPNG(*pngPath, code, *force); err != nil {
				fmt.Fprintf(stderr, "smind relay offer: %v\n", err)
				return 1
			}
			fmt.Fprintf(stderr, "\nQR code written to %s\n", *pngPath)
		}
	}
	fmt.Fprintf(stderr, "\n%s\n", relayLinkWarning)
	if !*web && showQR {
		fmt.Fprintln(stderr, "To pair a browser instead of a phone, run `smind relay offer --web`.")
	}
	return 0
}

// openOfferWindow opens the pairing window the offer being printed relies on
// (through the daemon when it runs, else in the registry file). A failure is
// a warning, not an error: the offer is still valid, new devices just wait for
// "smind relay devices approve" instead of being admitted automatically.
func openOfferWindow(dir string, window time.Duration, maxDevices int, stderr io.Writer) {
	ctx := context.Background()
	ctl, closeFn, err := openDeviceControl(ctx, dir, stderr, "opening the pairing window in the device registry file directly; it applies when the daemon next starts")
	if err == nil {
		defer closeFn()
		_, err = ctl.openWindow(ctx, window, maxDevices)
	}
	if err != nil {
		fmt.Fprintf(stderr, "smind relay offer: warning: could not open the pairing window (%s); new devices will wait for `smind relay devices approve`\n", deviceErrMessage(err))
		return
	}
	fmt.Fprintf(stderr, "Pairing window open for %s or until %s; other new devices wait for `smind relay devices approve`.\n", window, newDevicesPhrase(maxDevices))
}

func newDevicesPhrase(n int) string {
	if n == 1 {
		return "1 new device connects"
	}
	return fmt.Sprintf("%d new devices connect", n)
}

// offerPNGModuleSize is the pixel size of one QR module in --png output: at
// the largest symbol (77 modules) that is a ~700px image, comfortable to scan
// from a screen.
const offerPNGModuleSize = 8

// writeOfferPNG writes code to path for the current user only (the QR is as
// sensitive as the link). Without force it refuses to replace a file.
func writeOfferPNG(path string, code *pairing.Code, force bool) error {
	data, err := code.PNG(offerPNGModuleSize, 4)
	if err != nil {
		return err
	}
	if force {
		return securefile.WriteFile(path, data)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s already exists; pass --force to overwrite it", path)
	}
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return werr
	}
	return securefile.Restrict(path)
}

// deriveGRPCWebAddress guesses the relay's grpc-web listen address from its
// native one, by the convention `smind relay`'s own flag defaults use
// (grpc-web = native port + 1). See cmdRelayOffer's doc comment for why
// this is a documented milestone-1 simplification, not a general solution.
func deriveGRPCWebAddress(nativeAddr string) (string, error) {
	return pairing.GRPCWebAddress(nativeAddr)
}

func secretHex(secret []byte) string {
	const hex = "0123456789abcdef"
	var b strings.Builder
	for _, v := range secret {
		b.WriteByte(hex[v>>4])
		b.WriteByte(hex[v&0xf])
	}
	return b.String()
}

func printRelayUsage(w io.Writer) {
	fmt.Fprint(w, `smind relay — self-hostable E2EE relay server

Usage:
  smind relay [--listen <addr>] [--grpc-web-listen <addr>] [--listen-mux <addr> [--mux-h2c]]
              [--data-dir <dir>] [--max-devices-per-host <n>] [--max-stream-duration <duration>]
              [--open-enrolment] [--trusted-proxy-cidr <cidr>] [--max-hosts <n>]
              [--enrol-per-ip-hour <n>] [--enrol-per-ip-day <n>] [--max-concurrent-per-ip <n>]
              [--unused-host-ttl <duration>] [--idle-host-ttl <duration>]
              [--allowed-origin <origin>] [--no-default-web-origin]
              [--tls-cert <pem> --tls-key <pem>]           start the relay server (default 16 devices per relay host,
                                                           60m max stream duration); --listen-mux serves gRPC,
                                                           grpc-web, and /healthz on one TLS/h2 (or --mux-h2c behind
                                                           a TLS-terminating proxy) listener; --open-enrolment turns
                                                           on the Enrol RPC (off by default); --trusted-proxy-cidr
                                                           (or SMIND_RELAY_TRUSTED_PROXY_CIDRS) names proxies whose
                                                           forwarded client-IP headers are trusted;
                                                           with --tls-cert/--tls-key it serves your CA certificate
                                                           (e.g. Let's Encrypt) instead of a self-signed one
                                                           --allowed-origin <origin> accepts one more browser origin
                                                           on the grpc-web listener (repeatable; the comma-separated
                                                           SMIND_RELAY_ALLOWED_ORIGINS environment variable does the
                                                           same for containers); browsers are otherwise accepted
                                                           only from https://app.spacingmind.com
                                                           --no-default-web-origin drops that default origin,
                                                           leaving only the ones you allowed
  smind relay host new <id> [--method grpc|socket]        enroll a relay host and print a relay:// URL (default method grpc)
  smind relay host ls                                     list enrolled relay hosts
  smind relay host rm <id>                                remove a relay host
  smind relay host rotate <id> [--method grpc|socket]     issue a new secret as a relay:// URL (the old one stops admitting)
  smind relay ban ls [--data-dir <dir>]                   list banned IPs, CIDRs, and relay host ids
  smind relay ban add <ip|cidr|host-id> [--data-dir <dir>]
                                                           ban an IP, CIDR, or relay host id
  smind relay ban rm <ip|cidr|host-id> [--data-dir <dir>] remove an IP, CIDR, or relay host id from the ban list
  smind relay connect [--relay <addr>] [--fingerprint <hex>] [--yes]
                                                           enrol this daemon on a relay with open enrolment (default
                                                           relay.spacingmind.com:443); requires a daemon password and
                                                           consent (--yes skips the prompt)
  smind relay connect [--fingerprint <hex>] <relay-url>   paste one relay:// URL (method=grpc or method=socket; omitted means grpc)
  smind relay connect [--fingerprint <hex>] <address> <host-id> <secret>
                                                           configure this daemon to use a relay
  smind relay offer [--desktop | --web] [--window <duration>] [--max-devices <n>] [--qr] [--png <file> [--force]]
                                                           print a pairing link (and QR code) for a mobile device or the desktop app
                                                           and open a pairing window (default 10m, 1 new device)
  smind relay devices ls [--pending]                      list paired devices (and those awaiting approval)
  smind relay devices approve <id>                        approve a pending device
  smind relay devices revoke <id>                         revoke a device (it is disconnected and cannot return)
  smind relay devices rename <id> <label>                 change a device's label

Device ids accept any unique prefix. With the daemon running, "relay devices"
and "relay offer" go through it; otherwise they edit the device registry file
directly and the change applies when the daemon next starts.

Trusting the relay's certificate: "relay connect" first verifies it like a web
browser would (public CA, matching host name, not expired); if that works nothing
is pinned. Otherwise (a self-signed relay, the default) it shows the certificate
fingerprint and asks you to confirm it, or takes --fingerprint <hex>; it never
pins a certificate silently.

The public host is desktop-only for now. Mobile is not supported on it.
A relay:// URL writes method=grpc or method=socket. No port means 443. The
port is the port of that transport. Choosing WebSocket does not build a
mobile app; it only records method=socket and dials the existing WebSocket.

A relay host is one daemon's mailbox on a relay: a host id plus an admission
secret. ("smind relay workspace ..." is the deprecated name for "smind relay
host ...".) Host changes take effect when the relay restarts.

"smind relay offer --desktop" carries the native gRPC address for a second desktop,
including relay.spacingmind.com:443. Mobile and browser offers still refuse there.

"smind relay offer" prints the pairing link on stdout; on a terminal, or with
--qr, it also draws a QR code on stderr, and --png writes one to a file. Treat
the link like a password: anyone with it can reach this daemon through the
relay; to revoke it, run "smind relay host rotate". Traffic is end-to-end
encrypted; the relay cannot read your code or messages.

The relay is a dumb pipe: it authenticates relay hosts (SCRAM-style
challenge-response) and forwards opaque ciphertext between the daemon and
paired mobile devices. It never sees plaintext. Data lives under
$SMIND_HOME/relay (default ~/.smind/relay): a self-signed TLS
certificate (pin its fingerprint, printed at startup, at pairing time)
and the relay host secret hashes.

"smind relay connect"/"smind relay offer" are the OTHER side: they make
this daemon a client of some relay (self-hosted or not), so "smind serve"
dials out to it in the background and a paired mobile device can reach
this daemon's workspaces through it.

Connecting registers this daemon once with the relay; every paired client sees all of this daemon's workspaces, spaces and tasks; nothing is created in smind.
`)
}

// relayClientConnect saves a pasted relay:// URL. The probe dials the URL's
// host and port. The returned view has no secret field.
func relayClientConnect(dir string) wsapi.RelayConnectFunc {
	return func(raw string) (wsapi.RelayConnectView, error) {
		result, err := connecturi.Dial(raw, "", bridge.TLSProbe{}, bridge.ErrNotVerified)
		if err != nil {
			return wsapi.RelayConnectView{}, err
		}
		if err := bridge.SaveConfig(dir, bridge.Config{
			RelayAddress: result.Address,
			WorkspaceID:  result.HostID,
			SecretHex:    result.SecretHex,
			Fingerprint:  result.Fingerprint,
			Method:       result.Method,
		}); err != nil {
			return wsapi.RelayConnectView{}, errors.New("could not save the relay link; nothing was saved")
		}
		return wsapi.RelayConnectView{
			RelayAddress: result.Address,
			HostID:       result.HostID,
			Method:       result.Method,
			Fingerprint:  result.Fingerprint,
			Trust:        result.Trust,
		}, nil
	}
}

// relayHostURL enrolls a relay host and returns the relay:// URLs for both
// transports. The host does not type the address, the port, or the query.
// Choosing socket records method=socket. It does not build a mobile app.
func relayHostURL() wsapi.RelayHostURLFunc {
	return func(id, method string) (wsapi.RelayHostURLView, error) {
		if method == "" {
			method = connecturi.MethodGRPC
		}
		if method != connecturi.MethodGRPC && method != connecturi.MethodSocket {
			return wsapi.RelayHostURLView{}, connecturi.ErrBadMethod
		}
		id = strings.TrimSpace(id)
		if id == "" || strings.Contains(id, "/") {
			return wsapi.RelayHostURLView{}, errors.New("a host id is required")
		}
		dataDir := server.RelayDir()
		secret, err := server.EnrollHost(dataDir, id)
		if err != nil {
			return wsapi.RelayHostURLView{}, errors.New("could not create the relay link")
		}
		shown, grpcURL, socketURL, err := buildHostURLs(dataDir, filepath.Join(config.Dir(), "listeners"), id, secretHex(secret), method)
		if err != nil {
			return wsapi.RelayHostURLView{}, errors.New("could not write the relay link")
		}
		return wsapi.RelayHostURLView{
			Method:         method,
			URL:            shown,
			GRPCURL:        grpcURL,
			SocketURL:      socketURL,
			GRPCSentence:   connecturi.SentenceGRPC,
			SocketSentence: connecturi.SentenceSocket,
		}, nil
	}
}

// relayOfferCreator defers all credential reads until wsapi has checked origin.
func relayOfferCreator(dir string) func(string, bool) (string, error) {
	return func(base string, desktop bool) (string, error) {
		cfg, ok, err := bridge.LoadConfig(dir)
		if err != nil || !ok {
			return "", errors.New("relay configuration unavailable")
		}
		kp, err := e2ee.LoadOrCreateKeyPair(dir)
		if err != nil {
			return "", errors.New("daemon identity unavailable")
		}
		return pairing.CreateURL(pairing.Connection{
			DaemonID: bridge.DaemonKeyID(kp), PublicKey: kp.Public(), RelayAddress: cfg.RelayAddress,
			SecretHex: cfg.SecretHex, Fingerprint: cfg.Fingerprint, WorkspaceID: cfg.WorkspaceID, RelayMethod: cfg.Method,
		}, base, desktop)
	}
}
