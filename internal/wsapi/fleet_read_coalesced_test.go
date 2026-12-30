package wsapi

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/fleet/wire"
	"github.com/spacingmind/smind/internal/runs"
	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

func TestFleetRead_CoalescedRunPagesWithoutLoss(t *testing.T) {
	for _, limit := range []int{1, 2} {
		t.Run(fmt.Sprintf("limit=%d", limit), func(t *testing.T) {
			// A fresh env per limit: paging three runs exceeds one principal's rate-limit burst.
			e := newFleetEnv(t)
			st := e.fleetStore()
			ws, err := st.CreateWorkspace(store.Workspace{Path: t.TempDir(), Title: "coalesced reader", RoutingPolicy: "hard"})
			if err != nil {
				t.Fatal(err)
			}
			task, err := st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "compare storage formats", Status: "done"})
			if err != nil {
				t.Fatal(err)
			}
			seedCoalescedReaderRuns(t, st, task.ID, [3]string{"final ", "answer ", "here"})

			cl, caller := approvedConn(t, e)
			read := func(runID string, storedSeqs, visibleSeqs []int64) string {
				t.Helper()
				cursor := int64(-1)
				lastSeq := int64(-1)
				seen := make(map[int64]bool)
				var gotSeqs []int64
				var text strings.Builder
				var tools, done int
				for offset := 0; ; offset += limit {
					// Bound requests so a stuck cursor fails instead of hanging.
					if offset >= len(storedSeqs) {
						t.Fatalf("%s: pagination did not finish", runID)
					}
					var page wire.Activity
					params := wire.TaskActivityParams{Prov: okProv(caller), TaskID: task.ID, RunID: runID, Cursor: cursor, Limit: limit}
					if err := cl.Call(callCtx(), wire.MethodTaskActivity, params, &page); err != nil {
						t.Fatalf("%s cursor %d: %v", runID, cursor, err)
					}
					end := min(offset+limit, len(storedSeqs))
					wantCursor := storedSeqs[end-1]
					if page.RunID != runID || page.NextCursor != wantCursor || page.NextCursor <= cursor {
						t.Fatalf("%s: page=%+v, previous cursor=%d, want cursor=%d", runID, page, cursor, wantCursor)
					}
					if page.HasMore != (end < len(storedSeqs)) || len(page.Events) > limit {
						t.Fatalf("%s: unexpected page boundary: %+v", runID, page)
					}
					for _, event := range page.Events {
						if seen[event.Seq] || event.Seq <= lastSeq || event.Seq <= cursor || event.Seq > page.NextCursor {
							t.Fatalf("%s: repeated or unordered seq %d (last=%d, cursor=%d)", runID, event.Seq, lastSeq, cursor)
						}
						seen[event.Seq] = true
						lastSeq = event.Seq
						gotSeqs = append(gotSeqs, event.Seq)
						switch event.Type {
						case "text":
							text.WriteString(event.Text)
						case "tool_call":
							tools++
							if event.ToolName != "Read" || event.ToolStatus != "success" {
								t.Fatalf("%s: unexpected tool event: %+v", runID, event)
							}
						case "done":
							done++
							if event.StopReason != "end_turn" {
								t.Fatalf("%s: unexpected stop reason: %+v", runID, event)
							}
						default:
							t.Fatalf("%s: unexpected event: %+v", runID, event)
						}
					}
					cursor = page.NextCursor
					if !page.HasMore {
						break
					}
				}
				if !reflect.DeepEqual(gotSeqs, visibleSeqs) || tools != 1 || done != 1 {
					t.Fatalf("%s: seqs=%v, want %v; tools=%d, done=%d", runID, gotSeqs, visibleSeqs, tools, done)
				}
				// Resuming the final cursor must return no repeated rows.
				var exhausted wire.Activity
				if err := cl.Call(callCtx(), wire.MethodTaskActivity, wire.TaskActivityParams{
					Prov: okProv(caller), TaskID: task.ID, RunID: runID, Cursor: cursor, Limit: limit,
				}, &exhausted); err != nil {
					t.Fatal(err)
				}
				if len(exhausted.Events) != 0 || exhausted.HasMore || exhausted.NextCursor != cursor {
					t.Fatalf("%s: exhausted page=%+v", runID, exhausted)
				}
				return text.String()
			}
			legacy := read("legacy", []int64{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, []int64{3, 4, 5, 6, 7, 8, 9, 10})
			coal := read("coal", []int64{0, 3, 6, 7, 10}, []int64{3, 6, 7, 10})
			// The finalizer merges adjacent text rows into the first one's seq;
			// thinking rows stay (text dropped) but the wire never shows them.
			var skelStored []int64
			raw, err := st.ListRunEventsRaw("skel")
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range raw {
				skelStored = append(skelStored, row.Seq)
			}
			skel := read("skel", skelStored, []int64{3, 6, 7, 10})
			if legacy != "Hello worldfinal answer here" || coal != legacy || skel != legacy {
				t.Fatalf("text: legacy=%q, coalesced=%q, skeleton=%q", legacy, coal, skel)
			}
		})
	}
}

// seedCoalescedReaderRuns stores the same stream in both formats. Merged
// rows retain the first chunk's seq; tool and done retain their original seqs.
func seedCoalescedReaderRuns(t *testing.T, db *store.Store, taskID int64, finalChunks [3]string) {
	t.Helper()
	chunk := func(kind taskrunner.EventType, text string) map[string]any {
		return map[string]any{"type": int(kind), "text": text}
	}
	stream := []map[string]any{
		chunk(taskrunner.EventTypeThinking, "a"),
		chunk(taskrunner.EventTypeThinking, "b"),
		chunk(taskrunner.EventTypeThinking, "c"),
		chunk(taskrunner.EventTypeText, "Hello "),
		chunk(taskrunner.EventTypeText, "wor"),
		chunk(taskrunner.EventTypeText, "ld"),
		{
			"type": int(taskrunner.EventTypeToolCall), "toolName": "Read", "toolStatus": "success",
			// Over the 512-byte inline cap, so the finalizer moves both to run_excerpts.
			"toolInput":  strings.Repeat("i", 1500),
			"toolResult": strings.Repeat("r", 3000),
		},
		chunk(taskrunner.EventTypeText, finalChunks[0]),
		chunk(taskrunner.EventTypeText, finalChunks[1]),
		chunk(taskrunner.EventTypeText, finalChunks[2]),
		{"type": int(taskrunner.EventTypeDone), "stopReason": "end_turn"},
	}
	for _, runID := range []string{"legacy", "coal", "skel"} {
		if _, err := db.CreateRun(store.Run{ID: runID, TaskID: taskID, Provider: "glm", Status: "done", StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		rows := make(map[int]map[string]any, len(stream))
		for seq, event := range stream {
			rows[seq] = event
		}
		if runID == "coal" {
			rows[0] = chunk(taskrunner.EventTypeThinking, "abc")
			rows[3] = chunk(taskrunner.EventTypeText, "Hello world")
			rows[7] = chunk(taskrunner.EventTypeText, finalChunks[0]+finalChunks[1]+finalChunks[2])
			for _, seq := range []int{1, 2, 4, 5, 8, 9} {
				delete(rows, seq)
			}
		}
		for seq := range stream {
			event, ok := rows[seq]
			if !ok {
				continue
			}
			data, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.AppendRunEvent(runID, int64(seq), string(data)); err != nil {
				t.Fatal(err)
			}
		}
	}
	// "skel" holds the legacy rows collapsed in place by the finalizer.
	if err := runs.Skeletonize(db, "skel"); err != nil {
		t.Fatalf("skeletonize: %v", err)
	}
	if sk, err := db.GetRunSkeleton("skel"); err != nil || sk.SkeletonAt == nil {
		t.Fatalf("skel run not converted: %+v, %v", sk, err)
	}
	raw, err := db.ListRunEventsRaw("skel")
	if err != nil {
		t.Fatal(err)
	}
	var v2 int
	for _, row := range raw {
		if strings.Contains(row.EventData, `"v":2`) {
			v2++
		}
	}
	if v2 == 0 {
		t.Fatalf("no v2 rows after skeletonize: %+v", raw)
	}
}
