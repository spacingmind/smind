package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/spacingmind/smind/internal/fleet/client"
	"github.com/spacingmind/smind/internal/fleet/registry"
	"github.com/spacingmind/smind/internal/fleet/wire"
)

// remote.targets (issue #1142) answers the client's host picker: which
// connected hosts a new task may be created on right now, and why the others
// may not. The peer's own grant decides (its fleet.info limits name the ops it
// lets this host call), so the picker never offers a host that would refuse
// the create; remote.write is still the authority and the peer still checks.

// Reason codes of a refused target. The text beside them is for display.
const (
	targetNotConnected = "host_unavailable"
	targetNotGranted   = wire.CodeNotGranted
)

// remoteTarget is one approved host as the picker shows it.
type remoteTarget struct {
	Alias  string `json:"alias"`
	HostID string `json:"hostId"`
	// Create is true when the link is up and the host's grant allows create.
	Create bool `json:"create"`
	// Code and Reason say why Create is false; both are empty when it is true.
	Code   string `json:"code,omitempty"`
	Reason string `json:"reason,omitempty"`
	// ProjectRoots are the folders "Add project" may make a new project
	// under on this host (its grant's project op); empty when it may not.
	ProjectRoots []string `json:"projectRoots,omitempty"`
}

type remoteTargetsResult struct {
	Hosts []remoteTarget `json:"hosts"`
}

func (r *fleetRemote) handleTargets(ctx context.Context, _ *requestContext, _ json.RawMessage) (any, error) {
	hosts, err := r.f.opts.Registry.List()
	if err != nil {
		return nil, fmt.Errorf("remote.targets: %w", err)
	}
	out := remoteTargetsResult{Hosts: []remoteTarget{}}
	for _, h := range hosts {
		if h.State != registry.StateApproved {
			continue
		}
		out.Hosts = append(out.Hosts, r.target(ctx, h))
	}
	return out, nil
}

// target reads one host's create eligibility. Only a connected host is asked;
// any failure to read its limits refuses the target (fails closed).
func (r *fleetRemote) target(ctx context.Context, h registry.Host) remoteTarget {
	t := remoteTarget{Alias: h.Alias, HostID: h.HostID}
	if _, state := r.o.Conn(h.HostID); state != client.LinkConnected {
		t.Code = targetNotConnected
		t.Reason = "Not connected"
		if state == client.LinkConnecting {
			t.Reason = "Still connecting"
		}
		return t
	}
	info, err := r.client.Info(ctx, h.HostID, client.CallOpts{})
	switch {
	case err != nil:
		t.Code, t.Reason = targetNotConnected, "Couldn't reach this host"
		if client.IsCode(err, wire.CodeNotGranted) {
			t.Code, t.Reason = targetNotGranted, "This host doesn't let this computer create tasks"
		}
	case !slices.Contains(info.Limits.Ops, registry.OpCreate):
		t.Code, t.Reason = targetNotGranted, "This host doesn't let this computer create tasks"
	default:
		t.Create = true
	}
	if err == nil && slices.Contains(info.Limits.Ops, registry.OpProject) {
		t.ProjectRoots = info.Limits.ProjectRoots
	}
	return t
}
