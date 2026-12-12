package store

import (
	"math"
	"strings"
	"testing"
)

func TestRunRoute_ValidateAndRoundTrip(t *testing.T) {
	t.Parallel()
	good := RunRoute{Profile: "peer-oc-beam", Reason: "small Go fix", Confidence: 0.8}
	if err := good.Validate(); err != nil {
		t.Fatalf("Validate(good) = %v", err)
	}
	got, ok := DecodeRunRoute(EncodeRunRoute(good))
	if !ok || got != good {
		t.Fatalf("round trip = %+v ok=%v, want %+v", got, ok, good)
	}
	if _, ok := DecodeRunRoute(""); ok {
		t.Fatal("empty column decoded as a route")
	}
	for name, r := range map[string]RunRoute{
		"no profile":  {Confidence: 0.5},
		"over one":    {Profile: "p", Confidence: 1.01},
		"negative":    {Profile: "p", Confidence: -0.01},
		"nan":         {Profile: "p", Confidence: math.NaN()},
		"long reason": {Profile: "p", Reason: strings.Repeat("x", 501), Confidence: 0.5},
	} {
		if err := r.Validate(); err == nil {
			t.Errorf("%s: Validate accepted %+v", name, r)
		}
	}
}
