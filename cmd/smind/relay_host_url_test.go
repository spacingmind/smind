package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/listeners"
	"github.com/spacingmind/smind/internal/relay/connecturi"
	"github.com/spacingmind/smind/internal/relay/server"
)

func TestRelayHostURLDefaultIsGRPC(t *testing.T) {
	data := t.TempDir()
	var out, errOut bytes.Buffer
	code := runRelayHost([]string{"new", "phone"}, data, t.TempDir(), &out, &errOut)
	if code != 0 {
		t.Fatalf("code %d stderr %q stdout %q", code, errOut.String(), out.String())
	}
	text := out.String()
	if !strings.Contains(text, `relay host "phone" enrolled`) || !strings.Contains(text, "shown ONCE") {
		t.Fatalf("stdout %q", text)
	}
	if !strings.Contains(text, "method=grpc") || strings.Contains(text, "method=socket") {
		t.Fatalf("method was not written as grpc: %s", text)
	}
	if !strings.Contains(text, connecturi.SentenceGRPC) || !strings.Contains(text, connecturi.SentenceSocket) {
		t.Fatalf("sentences missing: %s", text)
	}
	if strings.Contains(text, ":7402") || strings.Contains(text, ":444") {
		t.Fatalf("derived port in %s", text)
	}
	link := hostURLLine(t, text)
	parsed, err := connecturi.Parse(link)
	if err != nil || parsed.Method != "grpc" || parsed.Address != "127.0.0.1:7400" || parsed.HostID != "phone" {
		t.Fatalf("parsed %+v %v from %s", parsed, err, link)
	}
}

func TestRelayHostURLMethodSocket(t *testing.T) {
	data := t.TempDir()
	var out, errOut bytes.Buffer
	code := runRelayHost([]string{"--method", "socket", "new", "phone"}, data, t.TempDir(), &out, &errOut)
	if code != 0 {
		t.Fatalf("code %d stderr %q", code, errOut.String())
	}
	text := out.String()
	link := hostURLLine(t, text)
	parsed, err := connecturi.Parse(link)
	if err != nil || parsed.Method != "socket" || parsed.Address != "127.0.0.1:7401" {
		t.Fatalf("parsed %+v %v link %s", parsed, err, link)
	}
	if strings.Contains(text, ":7402") || strings.Contains(text, ":444") {
		t.Fatalf("derived port in %s", text)
	}
	if !strings.Contains(text, connecturi.SentenceSocket) {
		t.Fatalf("socket sentence missing: %s", text)
	}
	ids, err := server.ListHosts(data)
	if err != nil || len(ids) != 1 || ids[0] != "phone" {
		t.Fatalf("hosts %v %v", ids, err)
	}
}

func TestRelayHostURLRejectsUnknownMethod(t *testing.T) {
	data := t.TempDir()
	var out, errOut bytes.Buffer
	code := runRelayHost([]string{"new", "phone", "--method", "nope"}, data, t.TempDir(), &out, &errOut)
	if code != 2 || out.Len() != 0 {
		t.Fatalf("code %d stdout %q stderr %q", code, out.String(), errOut.String())
	}
	ids, err := server.ListHosts(data)
	if err != nil || len(ids) != 0 {
		t.Fatalf("enrolled despite a bad method: %v %v", ids, err)
	}
}

func TestRelayHostURLPublicLayoutOmitsPort(t *testing.T) {
	data := t.TempDir()
	lis := t.TempDir()
	writeListener(t, lis, "relay", "0.0.0.0:7400")
	writeListener(t, lis, "grpcweb", "127.0.0.1:7401")
	var out, errOut bytes.Buffer
	code := runRelayHost([]string{"new", "phone"}, data, lis, &out, &errOut)
	if code != 0 {
		t.Fatalf("code %d stderr %q", code, errOut.String())
	}
	link := hostURLLine(t, out.String())
	parsed, err := connecturi.Parse(link)
	if err != nil || parsed.Address != "relay.spacingmind.com:443" || parsed.Method != "grpc" {
		t.Fatalf("parsed %+v %v link %s", parsed, err, link)
	}
	if strings.Contains(link, ":443") || strings.Contains(link, ":7400") || strings.Contains(link, ":444") {
		t.Fatalf("link should omit the public port: %s", link)
	}
	var sockOut, sockErr bytes.Buffer
	if code := runRelayHost([]string{"new", "web", "--method", "socket"}, data, lis, &sockOut, &sockErr); code != 0 {
		t.Fatalf("socket code %d %s", code, sockErr.String())
	}
	sock := hostURLLine(t, sockOut.String())
	parsed, err = connecturi.Parse(sock)
	if err != nil || parsed.Address != "127.0.0.1:7401" || parsed.Method != "socket" {
		t.Fatalf("socket %+v %v %s", parsed, err, sock)
	}
	if strings.Contains(sock, ":7402") || strings.Contains(sock, ":444") {
		t.Fatalf("socket derived a port: %s", sock)
	}
}

func TestRelayHostURLPinsStoredFingerprint(t *testing.T) {
	data := t.TempDir()
	cert, err := server.LoadOrCreateCert(data)
	if err != nil {
		t.Fatal(err)
	}
	fp := server.CertFingerprint(cert)
	var out, errOut bytes.Buffer
	if code := runRelayHost([]string{"new", "phone"}, data, t.TempDir(), &out, &errOut); code != 0 {
		t.Fatal(errOut.String())
	}
	link := hostURLLine(t, out.String())
	parsed, err := connecturi.Parse(link)
	if err != nil || parsed.Fingerprint != fp {
		t.Fatalf("parsed %+v %v", parsed, err)
	}
}

func hostURLLine(t *testing.T, text string) string {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "relay://") {
			return line
		}
	}
	t.Fatalf("no relay URL in %q", text)
	return ""
}

func writeListener(t *testing.T, dir, name, addr string) {
	t.Helper()
	data, err := json.Marshal(listeners.Entry{Name: name, Addr: addr, PID: os.Getpid()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "1-"+name+"-test.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}
