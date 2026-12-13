package runs

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/taskrunner"
)

type heldAskRecorder struct {
	*resolvedRecorder
	human atomic.Bool
	calls atomic.Int32
}

func (n *heldAskRecorder) HumanConnected() bool { return n.human.Load() }
func (n *heldAskRecorder) NotifyHeldAskEscalated(string, int64, int64, string, string) {
	n.calls.Add(1)
}

func TestHeldAsk_Unattended_EscalatesOnceNoAutoResolve(t *testing.T) {
	for _, kind := range []string{"permission", "question"} {
		t.Run(kind, func(t *testing.T) {
			wm, st := newTestWorkspaceManager(t)
			task := newTestTask(t, wm, "hang")
			reg := newTestRegistry(t, st)
			runID, err := reg.Start(context.Background(), wm, newTestRunner(wm), task.ID, 0,
				taskrunner.ProviderGLM, "hi", taskrunner.PermissionSettings{}, "")
			if err != nil {
				t.Fatal(err)
			}
			waitForHistoryLen(t, reg, runID, 1, 5*time.Second)
			reg.mu.Lock()
			r := reg.runs[runID]
			reg.mu.Unlock()
			n := &heldAskRecorder{resolvedRecorder: newResolvedRecorder()}
			reg.SetNotifier(n)
			reg.SetPermissionTimeout(20 * time.Millisecond)
			// A non-default wait proves the configured duration is used.
			reg.SetHeldAskEscalationAfter(3 * time.Minute)
			var id string
			var permissionOut <-chan string
			var questionOut <-chan qResult
			if kind == "permission" {
				permissionOut, id = decideAsync(t, runPermissionDecider{reg: reg, r: r}, bashDetail("ls"))
				waitHeld(t, r)
			} else {
				questionOut, id = askAsync(t, runPermissionDecider{reg: reg, r: r}, colourQ("Choose a colour"))
				deadline := time.Now().Add(3 * time.Second)
				for {
					r.mu.Lock()
					held := r.pendingQuestions[id] != nil && r.pendingQuestions[id].held
					r.mu.Unlock()
					if held {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("question was not held")
					}
					time.Sleep(time.Millisecond)
				}
			}
			r.mu.Lock()
			var askedAt time.Time
			if kind == "permission" {
				askedAt = r.pendingPermissions[id].askedAt
			} else {
				askedAt = r.pendingQuestions[id].askedAt
			}
			r.mu.Unlock()
			if reg.EscalateHeldAsks(askedAt.Add(3*time.Minute-time.Nanosecond)) != 0 {
				t.Fatal("early escalation")
			}
			n.human.Store(true)
			if reg.EscalateHeldAsks(askedAt.Add(4*time.Minute)) != 0 {
				t.Fatal("attended ask escalated")
			}
			n.human.Store(false)
			if reg.EscalateHeldAsks(askedAt.Add(4*time.Minute)) != 1 {
				t.Fatal("missing escalation")
			}
			if reg.EscalateHeldAsks(askedAt.Add(time.Hour)) != 0 || n.calls.Load() != 1 {
				t.Fatal("duplicate escalation")
			}
			select {
			case <-permissionOut:
				t.Fatal("permission auto-resolved")
			case <-questionOut:
				t.Fatal("question auto-resolved")
			default:
			}
			if _, resolved := permEvents(r); len(resolved) != 0 {
				t.Fatal("permission resolution was recorded")
			}
			if _, resolved := questionEvents(r); len(resolved) != 0 {
				t.Fatal("question resolution was recorded")
			}
			// A late Human answer still unblocks the actual decider.
			if kind == "permission" {
				if pendingCount(r) != 1 {
					t.Fatal("permission no longer pending")
				}
				if err := reg.RespondPermission(runID, id, "allow-1"); err != nil {
					t.Fatal(err)
				}
				select {
				case got := <-permissionOut:
					if got != "allow-1" {
						t.Fatalf("answer = %q", got)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("late answer lost")
				}
			} else {
				if len(reg.PendingQuestions()) != 1 {
					t.Fatal("question no longer pending")
				}
				if err := reg.RespondQuestion(runID, id, pickBlue()); err != nil {
					t.Fatal(err)
				}
				select {
				case got := <-questionOut:
					if got.err != nil || got.out.Resolution != taskrunner.QuestionResolvedByHuman {
						t.Fatalf("answer = %+v", got)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("late answer lost")
				}
			}
			if reg.EscalateHeldAsks(askedAt.Add(2*time.Hour)) != 0 {
				t.Fatal("answered ask escalated")
			}
		})
	}
}
