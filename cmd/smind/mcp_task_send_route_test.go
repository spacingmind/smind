package main

import (
	"encoding/json"
	"testing"
)

// TestMCPTaskSend_RouteRidesRunStart: a route given to task_send reaches
// run.start unchanged, and a send without one carries none (#1280).
func TestMCPTaskSend_RouteRidesRunStart(t *testing.T) {
	t.Parallel()
	send := newTaskSendRecorder(t)

	p := send(map[string]any{
		"taskId": 5, "prompt": "go", "provider": "glm",
		"route": map[string]any{"profile": "peer-oc-beam", "reason": "Go fix", "confidence": 0.9},
	})
	var got struct {
		Profile    string  `json:"profile"`
		Reason     string  `json:"reason"`
		Confidence float64 `json:"confidence"`
	}
	raw, ok := p["route"]
	if !ok {
		t.Fatalf("run.start params carry no route: %v", p)
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode route: %v", err)
	}
	if got.Profile != "peer-oc-beam" || got.Reason != "Go fix" || got.Confidence != 0.9 {
		t.Fatalf("route = %+v, want the one sent", got)
	}

	plain := send(map[string]any{"taskId": 5, "prompt": "go", "provider": "glm"})
	if _, ok := plain["route"]; ok {
		t.Fatalf("a send without route carried one: %v", plain["route"])
	}
}
