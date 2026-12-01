package connecturi

import (
	"strings"
	"testing"
)

func TestFormatWritesMethodAndOmitsPort443(t *testing.T) {
	secret := strings.Repeat("ab", 32)
	fp := strings.Repeat("cd", 32)
	got, err := Format("relay.spacingmind.com:443", "phone", secret, fp, MethodGRPC)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, ":443") || strings.Contains(got, ":444") {
		t.Fatalf("port should be omitted: %s", got)
	}
	if !strings.Contains(got, "method=grpc") || !strings.Contains(got, "fingerprint="+fp) || !strings.HasPrefix(got, "relay://relay.spacingmind.com/phone?") {
		t.Fatalf("%s", got)
	}
	sock, err := Format("127.0.0.1:7401", "homelab", secret, "", MethodSocket)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sock, "method=socket") || strings.Contains(sock, ":7402") || strings.Contains(sock, ":444") || strings.Contains(sock, "fingerprint=") {
		t.Fatalf("%s", sock)
	}
	link, err := Parse(sock)
	if err != nil || link.Address != "127.0.0.1:7401" {
		t.Fatalf("round trip %+v %v", link, err)
	}
}

func TestClientAddrKeepsTheSocketPort(t *testing.T) {
	got, err := ClientAddr(MethodSocket, "0.0.0.0:7400", "127.0.0.1:7401")
	if err != nil || got != "127.0.0.1:7401" {
		t.Fatalf("socket addr %q %v", got, err)
	}
	grpc, err := ClientAddr(MethodGRPC, "0.0.0.0:7400", "127.0.0.1:7401")
	if err != nil || grpc != "relay.spacingmind.com:443" {
		t.Fatalf("public grpc addr %q %v", grpc, err)
	}
	home, err := ClientAddr(MethodGRPC, "[::]:7400", "[::]:7401")
	if err != nil || home != "127.0.0.1:7400" {
		t.Fatalf("homelab grpc addr %q %v", home, err)
	}
	def, err := ClientAddr(MethodGRPC, "", "")
	if err != nil || def != "127.0.0.1:7400" {
		t.Fatalf("default grpc %q %v", def, err)
	}
}

func TestSentencesAreExact(t *testing.T) {
	if Sentence(MethodGRPC) != "Desktop. Speaks native gRPC directly to the relay. Less overhead, so it is the faster choice for the desktop app." {
		t.Fatalf("grpc sentence %q", Sentence(MethodGRPC))
	}
	if Sentence(MethodSocket) != "Mobile and web. Uses a WebSocket so browsers and phones can connect, including through a proxy." {
		t.Fatalf("socket sentence %q", Sentence(MethodSocket))
	}
}
