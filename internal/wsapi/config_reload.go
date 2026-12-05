package wsapi

import (
	"github.com/spacingmind/smind/internal/quota"
	"github.com/spacingmind/smind/internal/routing"
)

// SetQuotaPoller installs the quota poller used by config.reload for
// accountUsage.* live application.
func (a *API) SetQuotaPoller(p *quota.Poller) {
	a.quotaPoller = p
}

// SetRouter installs the routing router used by config.reload.
func (a *API) SetRouter(r *routing.Router) {
	a.router = r
}

// SetPassive installs the passive cooldown used by config.reload.
func (a *API) SetPassive(p *quota.Passive) {
	a.passive = p
}

// SetStallReloader installs the stall-alert reloader used by config.reload.
func (a *API) SetStallReloader(f func(int) error) {
	a.reloadStall = f
}
