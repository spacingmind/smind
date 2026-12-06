package tasktree

import "testing"

func TestTaskTree_JSON_BackwardCompatible(t *testing.T) {
	fact := RunFact{State: StateRunning, RunningRunIDs: []string{"r1"}}
	nodes, _ := Build([]Task{{ID: 1, WorkspaceID: 1, Title: "t", TaskStatus: "todo"}}, map[int64]RunFact{1: fact}, nil, Root{WorkspaceID: 1})
	if len(nodes) != 1 {
		t.Fatalf("len(nodes)=%d", len(nodes))
	}
	n := nodes[0]
	if n.Run.State != StateRunning || len(n.Run.RunningRunIDs) != 1 || n.Run.RunningRunIDs[0] != "r1" {
		t.Fatalf("node=%+v", n.Run)
	}
	if n.Run.NoProgress || n.Run.WaitingDecision || n.Run.WakeNoDispatch {
		t.Fatalf("new flags should be zero/omitted when false: %+v", n.Run)
	}
}
