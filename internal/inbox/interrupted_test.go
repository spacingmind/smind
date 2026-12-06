package inbox

import (
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/store"
)

func TestInbox_InterruptedRuns_SideEffectsAndSecondInterruption(t *testing.T) {
	now := time.Now().UTC()
	svc := &Service{
		TaskTitle: func(id int64) string { return "task" },
		InterruptedRuns: func() []InterruptedRun {
			return []InterruptedRun{
				{RunID: "r-se", TaskID: 1, SideEffects: store.SideEffectsSome, FinishedAt: now},
				{RunID: "r-2nd", TaskID: 2, SideEffects: store.SideEffectsNone, SecondInterruption: true, FinishedAt: now},
				{RunID: "r-skip", TaskID: 3, SideEffects: store.SideEffectsNone, SecondInterruption: false, FinishedAt: now},
			}
		},
	}
	items, err := svc.derive()
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("derived items = %d, want 2: %+v", len(items), items)
	}
	if items[0].Kind != KindRunInterrupted || !strings.Contains(items[0].Summary, "may have changed things") {
		t.Fatalf("item[0] = %+v", items[0])
	}
	if items[1].Kind != KindRunInterrupted || !strings.Contains(items[1].Summary, "second time") {
		t.Fatalf("item[1] = %+v", items[1])
	}
}
