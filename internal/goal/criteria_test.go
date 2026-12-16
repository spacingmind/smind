package goal

import (
	"errors"
	"testing"
)

func TestParseCriteria(t *testing.T) {
	for _, c := range []struct {
		in   string
		kind CriteriaKind
		path string
	}{
		{"", CriteriaNone, ""},
		{"script:signups.sh", CriteriaScript, ".smind/criteria/signups.sh"},
		{"  script: revenue_v2.py ", CriteriaScript, ".smind/criteria/revenue_v2.py"},
		{"metric:stripe.mrr", CriteriaMetric, ""},
		{"100 paying customers", CriteriaText, ""},
	} {
		got, err := ParseCriteria(c.in)
		if err != nil || got.Kind != c.kind || got.Path() != c.path {
			t.Fatalf("ParseCriteria(%q) = %+v (%q), %v; want %s %q", c.in, got, got.Path(), err, c.kind, c.path)
		}
	}
	for _, bad := range []string{"script:", "script:../x", "script:a/b", "script:.hidden", "script:-x", "script:a..b", `script:a\b`} {
		if _, err := ParseCriteria(bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("ParseCriteria(%q) err = %v, want invalid", bad, err)
		}
	}
	f := Fields{Title: "G", Criteria: "script:../../etc/passwd"}.Normalize()
	if err := f.Validate(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Validate with an escaping script: err = %v, want invalid", err)
	}
}

func TestClassifyCriteria(t *testing.T) {
	for _, c := range []struct {
		exit    int
		timeout bool
		want    string
	}{{0, false, CriteriaPass}, {1, false, CriteriaFail}, {2, false, CriteriaInconclusive}, {127, false, CriteriaFail}, {0, true, CriteriaInconclusive}} {
		if got := ClassifyCriteria(c.exit, c.timeout); got != c.want {
			t.Fatalf("ClassifyCriteria(%d, %v) = %q, want %q", c.exit, c.timeout, got, c.want)
		}
	}
}

func TestCriteriaValue(t *testing.T) {
	if v := CriteriaValue("checking\n0.93\n\n"); v == nil || *v != 0.93 {
		t.Fatalf("value = %v, want 0.93", v)
	}
	for _, out := range []string{"", "done", "42 users", "NaN", "Inf"} {
		if v := CriteriaValue(out); v != nil {
			t.Fatalf("CriteriaValue(%q) = %v, want nil", out, *v)
		}
	}
}
