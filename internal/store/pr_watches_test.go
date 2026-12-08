package store

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestWatchStore_CapAndLifecycle(t *testing.T) {
	st, ws := openAutomationStore(t)
	now := time.Now()
	if MaxActivePRWatches != 20 {
		t.Fatalf("the active-watch cap is %d, decided as 20 on #1385", MaxActivePRWatches)
	}
	mk := func(i int) PRWatch {
		task, err := st.CreateTask(Task{WorkspaceID: ws.ID, Title: fmt.Sprintf("t%d", i)})
		if err != nil {
			t.Fatal(err)
		}
		w, fresh, err := st.CreatePRWatch(PRWatch{TaskID: task.ID, WorkspaceID: ws.ID, Repo: "o/r", PRNumber: i + 1, CreatedBy: "human", PollMinutes: 5}, now)
		if err != nil || !fresh {
			t.Fatalf("watch %d: fresh=%v err=%v", i, fresh, err)
		}
		return w
	}
	first := mk(0)
	// One active watch per task: a second create returns the same row.
	again, fresh, err := st.CreatePRWatch(PRWatch{TaskID: first.TaskID, WorkspaceID: ws.ID, Repo: "o/r", PRNumber: 1}, now)
	if err != nil || fresh || again.ID != first.ID {
		t.Fatalf("duplicate: %+v fresh=%v err=%v", again, fresh, err)
	}
	for i := 1; i < MaxActivePRWatches; i++ {
		mk(i)
	}
	task, _ := st.CreateTask(Task{WorkspaceID: ws.ID, Title: "over"})
	if _, _, err := st.CreatePRWatch(PRWatch{TaskID: task.ID, WorkspaceID: ws.ID, Repo: "o/r", PRNumber: 99}, now); !errors.Is(err, ErrPRWatchCap) {
		t.Fatalf("over the cap: %v", err)
	}
	// Ending one frees a slot.
	if ok, err := st.EndPRWatch(first.TaskID, PRWatchEnded, now); err != nil || !ok {
		t.Fatalf("end: %v %v", ok, err)
	}
	if _, _, err := st.CreatePRWatch(PRWatch{TaskID: task.ID, WorkspaceID: ws.ID, Repo: "o/r", PRNumber: 99}, now); err != nil {
		t.Fatalf("after end: %v", err)
	}
	// The ack cursor only moves forward.
	_ = st.AckPRWatch(first.ID, 7, now)
	_ = st.AckPRWatch(first.ID, 3, now)
	if w, _ := st.GetPRWatch(first.ID); w.AckedEventID != 7 {
		t.Fatalf("ack = %d", w.AckedEventID)
	}
}

func TestWatchStore_EventFingerprintDedupe(t *testing.T) {
	st, ws := openAutomationStore(t)
	now := time.Now()
	task, _ := st.CreateTask(Task{WorkspaceID: ws.ID, Title: "t"})
	w, _, _ := st.CreatePRWatch(PRWatch{TaskID: task.ID, WorkspaceID: ws.ID, Repo: "o/r", PRNumber: 1}, now)
	ev := PRWatchEvent{WatchID: w.ID, Fingerprint: "ghpr:o/r:1:checks:abc:failure", Event: "check_failed", HeadSha: "abc", Payload: "{}"}
	if _, fresh, err := st.InsertPRWatchEvent(ev, now); err != nil || !fresh {
		t.Fatalf("first: %v %v", fresh, err)
	}
	if _, fresh, err := st.InsertPRWatchEvent(ev, now); err != nil || fresh {
		t.Fatalf("second must dedupe: %v %v", fresh, err)
	}
}
