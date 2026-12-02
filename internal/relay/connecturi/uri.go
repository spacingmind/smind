// Package connecturi parses a relay:// URL locally. It never fetches the URL.
// The secret stays in the query string and is never placed on an https URL.
package connecturi

import (
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

const (
	// OfficialHost is the public desktop relay. A missing port means 443.
	OfficialHost = "relay.spacingmind.com"
	defaultPort  = "443"
	maxURLBytes  = 4096
	maxHostID    = 128

	// MethodGRPC dials native gRPC at the URL's host and port.
	MethodGRPC = "grpc"
	// MethodSocket dials the grpc-web WebSocket transport at the URL's host
	// and port. The port is not derived by adding 1 to a gRPC port.
	MethodSocket = "socket"
)

var (
	// ErrBadLink means the text is not a relay:// URL this daemon can use.
	ErrBadLink = errors.New("that is not a relay link")
	// ErrNoSecret means the URL has no admission secret.
	ErrNoSecret = errors.New("the relay link has no secret")
	// ErrBadMethod means method is present and is not grpc or socket.
	ErrBadMethod = errors.New("the relay link's method must be grpc or socket")
	// ErrUntrusted means the certificate did not verify and the URL did not
	// pin a fingerprint. Nothing is saved. Fingerprint must not be called.
	ErrUntrusted = errors.New("the relay certificate is not trusted and was not pinned")
)

// Link is a parsed relay:// URL. SecretHex is the admission secret; callers
// must not log Link or put it on an https URL.
type Link struct {
	Address     string // host:port of the chosen transport
	HostID      string
	SecretHex   string
	Fingerprint string // empty: verify against system roots
	Method      string // grpc or socket
}

// Result is a link plus how its certificate was checked.
type Result struct {
	Link
	Trust string
}

// Probe is the connect-time TLS check. Verify and Fingerprint dial address
// (host:port); they do not fetch the relay:// URL.
type Probe interface {
	Verify(address string) error
	Fingerprint(address string) (string, error)
}

// Parse reads one relay:// URL. It does not dial and does not fetch.
// A missing port means 443. method is grpc when omitted. An unknown method
// is rejected. The port is the port of that transport.
func Parse(raw string) (Link, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxURLBytes || strings.Contains(raw, "#") {
		return Link{}, ErrBadLink
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "relay" || u.Host == "" || u.User != nil || u.Opaque != "" || u.Fragment != "" {
		return Link{}, ErrBadLink
	}
	host := u.Hostname()
	if host == "" {
		return Link{}, ErrBadLink
	}
	port := u.Port()
	if !validPort(port) {
		return Link{}, ErrBadLink
	}
	if port == "" {
		port = defaultPort
	}
	hostID, err := hostIDFrom(u)
	if err != nil {
		return Link{}, err
	}
	secret, fingerprint, method, err := queryOf(u)
	if err != nil {
		return Link{}, err
	}
	return Link{
		Address:     net.JoinHostPort(host, port),
		HostID:      hostID,
		SecretHex:   secret,
		Fingerprint: fingerprint,
		Method:      method,
	}, nil
}

func validPort(port string) bool {
	if port == "" {
		return true
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1 && n <= 65535
}

func hostIDFrom(u *url.URL) (string, error) {
	if strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
		return "", ErrBadLink
	}
	id := strings.TrimPrefix(u.Path, "/")
	if id == "" || strings.Contains(id, "/") || id == "." || id == ".." || len(id) > maxHostID {
		return "", ErrBadLink
	}
	for _, r := range id {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", ErrBadLink
		}
	}
	return id, nil
}

func queryOf(u *url.URL) (secret, fingerprint, method string, err error) {
	q := u.Query()
	for key := range q {
		switch key {
		case "secret", "fingerprint", "method":
		default:
			return "", "", "", ErrBadLink
		}
	}
	secrets := q["secret"]
	if len(secrets) != 1 {
		return "", "", "", ErrNoSecret
	}
	secret, err = normHex(secrets[0], 0)
	if err != nil {
		return "", "", "", ErrNoSecret
	}
	switch fps := q["fingerprint"]; len(fps) {
	case 0:
	case 1:
		fingerprint, err = normHex(fps[0], 32)
		if err != nil {
			return "", "", "", ErrBadLink
		}
	default:
		return "", "", "", ErrBadLink
	}
	switch methods := q["method"]; len(methods) {
	case 0:
		method = MethodGRPC
	case 1:
		switch methods[0] {
		case MethodGRPC, MethodSocket:
			method = methods[0]
		default:
			return "", "", "", ErrBadMethod
		}
	default:
		return "", "", "", ErrBadMethod
	}
	// The URL port is already the transport port. Do not add 1 for socket.
	return secret, fingerprint, method, nil
}

func normHex(s string, size int) (string, error) {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) == 0 || (size > 0 && len(b) != size) {
		return "", errors.New("bad hex")
	}
	return hex.EncodeToString(b), nil
}

// IsOfficial reports the public desktop relay at port 443.
func IsOfficial(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	return strings.EqualFold(host, OfficialHost) && port == defaultPort
}

// SentenceGRPC and SentenceSocket are the host-screen copy. They are exact.
const (
	SentenceGRPC   = "Desktop. Speaks native gRPC directly to the relay. Less overhead, so it is the faster choice for the desktop app."
	SentenceSocket = "Mobile and web. Uses a WebSocket so browsers and phones can connect, including through a proxy."
)

// Sentence returns the copy for method. An unknown method has no sentence.
func Sentence(method string) string {
	switch method {
	case MethodGRPC:
		return SentenceGRPC
	case MethodSocket:
		return SentenceSocket
	default:
		return ""
	}
}

// ClientAddr is the host:port written into a relay:// URL for method.
// native and web are the addresses the relay bound (empty when it is not
// running). A wildcard host becomes 127.0.0.1. The production layout — native
// gRPC on a wildcard port 7400, WebSocket on loopback — advertises gRPC as
// relay.spacingmind.com:443. The socket URL keeps the WebSocket listener.
// Nothing here adds 1 to a port, and choosing socket does not build an app.
func ClientAddr(method, native, web string) (string, error) {
	if method != MethodGRPC && method != MethodSocket {
		return "", ErrBadMethod
	}
	nHost, nPort, nOK := splitBind(native)
	wHost, wPort, wOK := splitBind(web)
	if method == MethodSocket {
		return concrete(wHost, wPort, wOK, "127.0.0.1", "7401"), nil
	}
	if nOK && wOK && wildcardHost(nHost) && nPort == "7400" && loopbackHost(wHost) {
		return net.JoinHostPort(OfficialHost, defaultPort), nil
	}
	return concrete(nHost, nPort, nOK, "127.0.0.1", "7400"), nil
}

func splitBind(addr string) (host, port string, ok bool) {
	if addr == "" {
		return "", "", false
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || !validPort(port) || port == "" {
		return "", "", false
	}
	return host, port, true
}

func wildcardHost(host string) bool {
	return host == "" || host == "0.0.0.0" || host == "::"
}

func loopbackHost(host string) bool {
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}

func concrete(host, port string, ok bool, defHost, defPort string) string {
	if !ok {
		return net.JoinHostPort(defHost, defPort)
	}
	if wildcardHost(host) {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// Format builds a relay:// URL. The caller supplies the address, host id,
// secret, and method; the host does not type the query. Port 443 is omitted.
// An empty fingerprint is omitted. method is always written.
func Format(addr, hostID, secretHex, fingerprint, method string) (string, error) {
	if method != MethodGRPC && method != MethodSocket {
		return "", ErrBadMethod
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" || !validPort(port) || port == "" {
		return "", ErrBadLink
	}
	secret, err := normHex(secretHex, 0)
	if err != nil {
		return "", ErrNoSecret
	}
	var fp string
	if fingerprint != "" {
		fp, err = normHex(fingerprint, 32)
		if err != nil {
			return "", ErrBadLink
		}
	}
	if hostID == "" || strings.Contains(hostID, "/") || hostID == "." || hostID == ".." || len(hostID) > maxHostID {
		return "", ErrBadLink
	}
	u := url.URL{Scheme: "relay", Path: "/" + hostID}
	if port == defaultPort {
		if strings.Contains(host, ":") {
			u.Host = "[" + host + "]"
		} else {
			u.Host = host
		}
	} else {
		u.Host = net.JoinHostPort(host, port)
	}
	q := url.Values{}
	q.Set("secret", secret)
	if fp != "" {
		q.Set("fingerprint", fp)
	}
	q.Set("method", method)
	u.RawQuery = q.Encode()
	built := u.String()
	link, err := Parse(built)
	if err != nil {
		return "", err
	}
	if link.HostID != hostID || link.SecretHex != secret || link.Method != method || link.Fingerprint != fp {
		return "", ErrBadLink
	}
	if link.Address != net.JoinHostPort(host, port) {
		return "", ErrBadLink
	}
	return built, nil
}

// Dial parses raw and checks the certificate at the URL's own host:port.
// flagFingerprint is the CLI --fingerprint value; empty means the URL decides.
// When the URL has no fingerprint, a failed verification returns ErrUntrusted
// and does not call Probe.Fingerprint. notVerified is the probe error that
// means "the certificate did not verify" (bridge.ErrNotVerified).
func Dial(raw, flagFingerprint string, probe Probe, notVerified error) (Result, error) {
	link, err := Parse(raw)
	if err != nil {
		return Result{}, err
	}
	want := link.Fingerprint
	if flagFingerprint != "" {
		flag, ferr := normHex(strings.TrimSpace(flagFingerprint), 32)
		if ferr != nil {
			return Result{}, ErrBadLink
		}
		if want != "" && !strings.EqualFold(want, flag) {
			return Result{}, errors.New("the --fingerprint flag does not match the link")
		}
		want = flag
	}
	if want != "" {
		presented, ferr := probe.Fingerprint(link.Address)
		if ferr != nil {
			return Result{}, ferr
		}
		if !strings.EqualFold(presented, want) {
			return Result{}, errors.New("the relay presents a different certificate than the link; nothing was saved")
		}
		link.Fingerprint = presented
		return Result{Link: link, Trust: "pinned fingerprint " + presented}, nil
	}
	verr := probe.Verify(link.Address)
	if verr == nil {
		link.Fingerprint = ""
		return Result{Link: link, Trust: "certificate verified by system roots; no fingerprint to pin"}, nil
	}
	if errors.Is(verr, notVerified) {
		return Result{}, ErrUntrusted
	}
	return Result{}, verr
}
