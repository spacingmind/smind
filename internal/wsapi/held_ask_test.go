package wsapi

import (
	"testing"

	"github.com/spacingmind/smind/internal/push"
)

func TestHeldAsk_HumanPresenceExcludesAgentsAndHosts(t *testing.T) {
	p := &humanPresence{}
	agent := &conn{runScoped: true}
	host := &conn{host: &hostPrincipal{}}
	p.add(agent)
	p.add(host)
	if p.connected() {
		t.Fatal("agent/host counted as Human")
	}
	human := &conn{}
	p.add(human)
	if !p.connected() {
		t.Fatal("Human transport not counted")
	}
	p.remove(human)
	if p.connected() {
		t.Fatal("disconnected Human still counted")
	}
}

func TestHeldAsk_EscalationReachesPushAndInbox(t *testing.T) {
	bus := newEventBus()
	var got []Event
	bus.setTap(func(e Event) { got = append(got, e) })
	b := busRunNotifier{bus: bus}
	for _, kind := range []string{"permission", "question"} {
		got = nil
		b.NotifyHeldAskEscalated("r", 1, 2, "ask", kind)
		if len(got) != 2 || got[0].Topic != TopicHeldAskEscalated || got[1].Topic != TopicInboxChanged {
			t.Fatalf("events = %+v", got)
		}
		in, ok := pushInput(got[0])
		wantKind := push.KindPermission
		if kind == "question" {
			wantKind = push.KindQuestion
		}
		if !ok || in.Kind != wantKind || in.Key != "held:r:"+kind+":ask" || in.TaskID != 1 || in.ChatID != 2 || in.RunID != "r" {
			t.Fatalf("push = %+v, %v", in, ok)
		}
	}
}
