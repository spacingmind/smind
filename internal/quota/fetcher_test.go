package quota

import (
	"context"
	"testing"

	"github.com/spacingmind/smind/internal/accounts"
)

func TestAccountFetcher_ReturnsNoQuotaWithoutNetworkCalls(t *testing.T) {
	t.Parallel()

	f := NewAccountFetcher()
	cases := []struct {
		name    string
		account accounts.Account
		detail  string
	}{
		{
			name: "api_key account",
			account: accounts.Account{
				ID:             1,
				Provider:       "anthropic",
				CredentialType: accounts.CredentialTypeAPIKey,
				APIKey:         &accounts.APIKeyCredential{Key: "sk-test"},
			},
			detail: detailAPIKey,
		},
		{
			name: "other provider",
			account: accounts.Account{
				ID:       2,
				Provider: "openai",
			},
			detail: detailUnsupport,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep, err := f.Fetch(context.Background(), tc.account)
			if err != nil {
				t.Fatalf("Fetch() error = %v, want nil", err)
			}
			if rep.Status != StatusUnavailable {
				t.Fatalf("Status = %q, want %q", rep.Status, StatusUnavailable)
			}
			if rep.Problem == nil || rep.Problem.Kind != ProblemNoQuota || rep.Problem.Detail != tc.detail {
				t.Fatalf("Problem = %+v, want kind=%q detail=%q", rep.Problem, ProblemNoQuota, tc.detail)
			}
		})
	}
}
