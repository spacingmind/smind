package goal

import (
	"errors"
	"math"
	"testing"
)

func TestShare_SlotsFollowWeights(t *testing.T) {
	t.Parallel()
	weights := map[int64]int{1: 3, 2: 1}
	if got := RunSlots(weights, 1, 8); got != 6 {
		t.Fatalf("weight 3 of 4, 8 slots: %d, want 6", got)
	}
	if got := RunSlots(weights, 2, 8); got != 2 {
		t.Fatalf("weight 1 of 4, 8 slots: %d, want 2", got)
	}
	if got := RunSlots(weights, 2, 2); got != 1 {
		t.Fatalf("a small share still gets one slot: %d, want 1", got)
	}
	if got := RunSlots(weights, 9, 8); got != 0 {
		t.Fatalf("a goal with no share: %d, want 0", got)
	}
	if got := RunSlots(weights, 1, 0); got != 0 {
		t.Fatalf("shares off: %d, want 0", got)
	}
	if got := SpendShare(weights, 1, 20); math.Abs(got-15) > 1e-9 {
		t.Fatalf("spend share = %v, want 15", got)
	}
	if got := SpendShare(weights, 1, 0); got != 0 {
		t.Fatalf("spend share off = %v, want 0", got)
	}
}

func TestFields_Weight(t *testing.T) {
	t.Parallel()
	if WeightOf(nil) != MinWeight {
		t.Fatal("unset weight should count as the minimum")
	}
	for _, w := range []int{0, 11} {
		f := Fields{Title: "Ship", Weight: &w}.Normalize()
		if err := f.Validate(); !errors.Is(err, ErrInvalid) {
			t.Fatalf("weight %d: err = %v, want ErrInvalid", w, err)
		}
	}
	five := 5
	got, err := Edit{Weight: &five}.Apply(Fields{Title: "Ship"})
	if err != nil || got.Weight == nil || *got.Weight != 5 {
		t.Fatalf("set weight: %+v, %v", got, err)
	}
	got, err = Edit{ClearWeight: true}.Apply(got)
	if err != nil || got.Weight != nil {
		t.Fatalf("clear weight: %+v, %v", got, err)
	}
	if _, err := (Edit{Weight: &five, ClearWeight: true}).Apply(got); !errors.Is(err, ErrInvalid) {
		t.Fatalf("set and clear: err = %v, want ErrInvalid", err)
	}
	if (Edit{ClearWeight: true}).Empty() {
		t.Fatal("an edit that clears the weight is not empty")
	}
}
