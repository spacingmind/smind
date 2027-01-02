package wsapi

import (
	"testing"

	"github.com/spacingmind/smind/internal/taskrunner"
)

// A user_steer event is its own wire type. The default branch would render
// the injected line as an assistant chunk.
func TestToRunLogEvent_UserSteer(t *testing.T) {
	got := toRunLogEvent(taskrunner.NewToolCallElider(), taskrunner.Event{
		Type:  taskrunner.EventTypeUserSteer,
		Text:  "nudge",
		Steer: &taskrunner.SteerEvent{SteerID: "s1", Text: "nudge", Source: "human", State: "sent"},
	})
	if got.Type != "user_steer" || got.Text != "nudge" || got.SteerID != "s1" || got.SteerState != "sent" || got.SteerSource != "human" {
		t.Fatalf("user_steer = %+v, want type user_steer with steer fields", got)
	}
}
