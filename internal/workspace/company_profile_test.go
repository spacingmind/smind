package workspace

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spacingmind/smind/internal/store"
)

func TestCompanyProfileSeed_EmptyAddsNothing(t *testing.T) {
	t.Parallel()
	if s := CompanyProfileSeed(store.CompanyProfile{Voice: "  \n "}, store.CompanyProfilePromptCap); s != "" {
		t.Fatalf("empty profile seeded %q", s)
	}
}

func TestCompanyProfileSeed_LabeledFieldsInOrder(t *testing.T) {
	t.Parallel()
	got := CompanyProfileSeed(store.CompanyProfile{Product: "Invoicing for bakeries", NeverDo: "Promise refunds."}, store.CompanyProfilePromptCap)
	want := "[Company profile from the Human]\nProduct:\nInvoicing for bakeries\nNever do:\nPromise refunds.\n[End of company profile]\n"
	if got != want {
		t.Fatalf("seed = %q, want %q", got, want)
	}
}

func TestCompanyProfileSeed_CutAtCap(t *testing.T) {
	t.Parallel()
	p := store.CompanyProfile{Product: strings.Repeat("é", 3000)}
	for _, capBytes := range []int{200, 1001, store.CompanyProfilePromptCap} {
		s := CompanyProfileSeed(p, capBytes)
		if len(s) > capBytes {
			t.Fatalf("cap %d: seed is %d bytes", capBytes, len(s))
		}
		if !utf8.ValidString(s) || !strings.HasPrefix(s, companyHeader) || !strings.HasSuffix(s, companyCut+companyFooter) {
			t.Fatalf("cap %d: seed %q is not a cut, fenced, valid block", capBytes, s)
		}
	}
}
