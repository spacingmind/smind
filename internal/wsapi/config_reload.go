package wsapi

import (
	"github.com/spacingmind/smind/internal/quota"
)

// SetQuotaPoller installs the quota poller used by config.reload for
// accountUsage.* live application.
func (a *API) SetQuotaPoller(p *quota.Poller) {
	a.quotaPoller = p
}

// SetPassive installs the passive cooldown used by config.reload.
func (a *API) SetPassive(p *quota.Passive) {
	a.passive = p
}

// SetStallReloader installs the stall-alert reloader used by config.reload.
func (a *API) SetStallReloader(f func(int) error) {
	a.reloadStall = f
}
