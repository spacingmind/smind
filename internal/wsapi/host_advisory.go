package wsapi

import (
	"github.com/spacingmind/smind/internal/hostwatch"
	"github.com/spacingmind/smind/internal/inbox"
	"github.com/spacingmind/smind/internal/toolsets"
)

// SetHostAdvisor wires the host-pressure advisor (#1460) into the inbox: its
// advisories surface as host_pressure items and a new one pokes the inbox. It
// is advisory only; nothing here touches a run.
func (a *API) SetHostAdvisor(adv *hostwatch.Advisor) {
	if a.inbox == nil || adv == nil {
		return
	}
	a.inbox.setHostAdvisories(func() []inbox.HostAdvisory {
		list := adv.Advisories()
		out := make([]inbox.HostAdvisory, 0, len(list))
		for _, x := range list {
			out = append(out, inbox.HostAdvisory{TaskID: x.TaskID, ChatID: x.ChatID, Level: x.Level.String(), Summary: x.Summary, At: x.At})
		}
		return out
	})
	adv.SetOnRaise(a.inbox.Poke)
}

// HostAdvisorChats lists the live chats of running tasks, for hostwatch.NewAdvisor;
// none while the supervision tool set is off.
func (a *API) HostAdvisorChats() []hostwatch.ChatRef {
	if !a.Runs.ToolOn(toolsets.Supervision) {
		return nil
	}
	rc := a.Runs.RunningChats()
	out := make([]hostwatch.ChatRef, 0, len(rc))
	for _, c := range rc {
		out = append(out, hostwatch.ChatRef{TaskID: c.TaskID, ChatID: c.ChatID})
	}
	return out
}
