package store

import "testing"

// TestSize_ClassFromPoints pins SizeClassOf (#1068, ADR-0027 R8): the
// protocol's five axes scored 0-2 give 0-10 points, mapping to the size
// classes its route table names (S/M together cover 0-5, L 6-8, XL 9-10).
// The score is advisory: an unset or out-of-range value maps to "", never
// an error, and nothing ever gates a run on it.
func TestSize_ClassFromPoints(t *testing.T) {
	t.Parallel()
	cases := []struct {
		points *int64
		want   string
	}{
		{nil, ""},
		{i64(0), "S"},
		{i64(1), "S"},
		{i64(2), "S"},
		{i64(3), "M"},
		{i64(5), "M"},
		{i64(6), "L"},
		{i64(8), "L"},
		{i64(9), "XL"},
		{i64(10), "XL"},
		{i64(-1), ""},
		{i64(11), ""},
		{i64(100), ""},
	}
	for _, c := range cases {
		if got := SizeClassOf(c.points); got != c.want {
			t.Errorf("SizeClassOf(%v) = %q, want %q", derefI64(c.points), got, c.want)
		}
	}
	// The plan's own example: "Size: L (6) -- scope 2, PRs 1, risk 1,
	// decisions 1, verify 1".
	if got := SizeClassOf(i64(6)); got != "L" {
		t.Fatalf("the protocol's worked example (6 points) maps to %q, want L", got)
	}
}

func i64(v int64) *int64 { return &v }

func derefI64(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}
