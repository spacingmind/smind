package runs

import (
	"testing"

	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestDecodeStoredEvent_RoundTrip(t *testing.T) {
	t.Parallel()
	in := Event{Type: taskrunner.EventTypeText, Text: "héllo \"x\"\n"}
	data, err := encodeEvent(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := DecodeStoredEvent(data)
	if err != nil {
		t.Fatal(err)
	}
	if out.Type != in.Type || out.Text != in.Text {
		t.Fatalf("DecodeStoredEvent = %+v, want %+v", out, in)
	}
	if _, err := DecodeStoredEvent("{not json"); err == nil {
		t.Fatal("DecodeStoredEvent(garbage) succeeded")
	}
}

// TestEncodeDecodeEvent_PermissionResolution_RoundTrips: how a permission was
// decided (a person, Auto-accept, a timeout) is part of the event. Before it
// was persisted, a finished run replayed from run_events (run.logs) lost it: the timeline showed no badge and a human refusal
// was indistinguishable from an auto-resolution.
func TestEncodeDecodeEvent_PermissionResolution_RoundTrips(t *testing.T) {
	t.Parallel()

	for _, res := range []taskrunner.PermissionResolution{
		taskrunner.PermissionResolvedByHuman,
		taskrunner.PermissionResolvedByAutoAccept,
		taskrunner.PermissionResolvedByTimeout,
	} {
		want := taskrunner.Event{
			Type:                 taskrunner.EventTypePermissionResolved,
			PermissionRequestID:  "req-1",
			PermissionOptionID:   "deny",
			PermissionResolution: res,
		}
		data, err := encodeEvent(want)
		if err != nil {
			t.Fatalf("encodeEvent(%s) error = %v", res, err)
		}
		got, err := decodeEvent(data)
		if err != nil {
			t.Fatalf("decodeEvent(%s) error = %v", res, err)
		}
		if got.PermissionResolution != res || got.PermissionOptionID != "deny" || got.PermissionRequestID != "req-1" {
			t.Fatalf("round trip of %q = %+v, want resolution %q", res, got, res)
		}
	}
}
