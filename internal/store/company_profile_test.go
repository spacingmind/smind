package store

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCompanyProfile_RoundTripAndClear(t *testing.T) {
	t.Parallel()
	st, err := Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	p, at, err := st.GetCompanyProfile()
	if err != nil || !p.Empty() || !at.IsZero() {
		t.Fatalf("fresh database: profile %+v at %v (%v), want empty", p, at, err)
	}
	saved, at, err := st.SetCompanyProfile(CompanyProfile{Product: "  Invoicing for bakeries\r\n", NeverDo: "Promise refunds."})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Product != "Invoicing for bakeries" || at.IsZero() {
		t.Fatalf("saved %+v at %v, want trimmed product and a time", saved, at)
	}
	got, _, err := st.GetCompanyProfile()
	if err != nil || got != saved {
		t.Fatalf("read back %+v (%v), want %+v", got, err, saved)
	}
	if _, _, err := st.SetCompanyProfile(CompanyProfile{}); err != nil {
		t.Fatal(err)
	}
	if got, _, err := st.GetCompanyProfile(); err != nil || !got.Empty() {
		t.Fatalf("after clearing: %+v (%v), want empty", got, err)
	}
}

func TestCompanyProfile_Capped(t *testing.T) {
	t.Parallel()
	st, err := Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, _, err := st.SetCompanyProfile(CompanyProfile{Voice: strings.Repeat("v", CompanyProfileFieldMaxBytes+1)}); err == nil {
		t.Fatal("a field over the cap was stored")
	}
	big := strings.Repeat("x", CompanyProfileFieldMaxBytes)
	if _, _, err := st.SetCompanyProfile(CompanyProfile{Product: big, Customers: big, Voice: "y"}); err == nil {
		t.Fatal("a profile over the total cap was stored")
	}
	if _, _, err := st.SetCompanyProfile(CompanyProfile{Links: "\xff"}); err == nil {
		t.Fatal("invalid UTF-8 was stored")
	}
}
