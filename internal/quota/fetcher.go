package quota

import (
	"context"
	"time"

	"github.com/spacingmind/smind/internal/accounts"
)

// ReportFetcher retrieves an account's plan usage from its provider.
type ReportFetcher interface {
	Fetch(ctx context.Context, account accounts.Account) (Report, error)
}

// usageSource calls one provider's usage endpoint with a credential and
// parses the answer. Implementations never log or return the secret.
type usageSource interface {
	fetch(ctx context.Context, secret string) (Report, error)
}

// AccountFetcher is a no-op ReportFetcher for stored accounts now that
// subscription OAuth usage probes have been removed. It always returns
// unavailable/no_quota without making any network requests.
type AccountFetcher struct {
	now func() time.Time
}

var _ ReportFetcher = (*AccountFetcher)(nil)

// NewAccountFetcher returns the production AccountFetcher. It makes zero HTTP
// requests; plan usage windows come from official CLI sources instead.
func NewAccountFetcher() *AccountFetcher {
	return &AccountFetcher{now: time.Now}
}

// Fetch implements ReportFetcher.
func (f *AccountFetcher) Fetch(_ context.Context, account accounts.Account) (Report, error) {
	now := f.now()
	if account.CredentialType == accounts.CredentialTypeAPIKey {
		return unavailableReport(Problem{Kind: ProblemNoQuota, Detail: detailAPIKey}, now), nil
	}
	return unavailableReport(Problem{Kind: ProblemNoQuota, Detail: detailUnsupport}, now), nil
}
