package runs

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spacingmind/smind/internal/events"
	"github.com/spacingmind/smind/internal/store"
)

func TestFollowProperty_legal_terminal_states(t *testing.T)   { followProperty(t) }
func TestFollowProperty_notice_at_most_once(t *testing.T)     { followProperty(t) }
func TestFollowProperty_replay_enqueues_nothing(t *testing.T) { followProperty(t) }

type followPropertyNotice struct {
	follower, chat int64
	run, state     string
}

// Each operation has a small independent oracle. Every seed runs every operation
// once (in shuffled order), then a random suffix. There are no live providers or
// asynchronous dispatchers: the durable enqueue is the delivery boundary here.
func followProperty(t *testing.T) {
	t.Helper()
	seeds := []int64{1413, 1225, 0}
	if raw := os.Getenv("SMIND_FOLLOW_SEED"); raw != "" {
		seed, err := strconv.ParseInt(raw, 0, 64)
		if err != nil {
			t.Fatalf("SMIND_FOLLOW_SEED: %v", err)
		}
		seeds = []int64{seed}
	}
	if raw := os.Getenv("SMIND_FOLLOW_SEEDS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 10000 {
			t.Fatal("SMIND_FOLLOW_SEEDS must be 1..10000")
		}
		seeds = nil
		for i := 0; i < n; i++ {
			seeds = append(seeds, int64(i))
		}
	}
	for _, seed := range seeds {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			var trace []string
			defer func() {
				if t.Failed() {
					t.Logf("SMIND_FOLLOW_SEED=%d operations=%v", seed, trace)
				}
			}()
			st, err := store.Open(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := st.Close(); err != nil {
					t.Error(err)
				}
			}()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			reg, err := New(st)
			must(err)
			// Suppress wake timers, retaining the normal enqueue path.
			reg.draining.Store(true)
			reg.SetNotifyDebounce(time.Hour)
			defer func() { reg.CloseAll() }()
			ws, err := st.CreateWorkspace(store.Workspace{Path: "/follow-property", Title: "property"})
			must(err)
			var follower, target store.Task
			var chat, targetChat store.Chat
			states := map[int64]string{}
			var notices []followPropertyNotice
			var journal []events.Event
			standing := int64(0)
			serial := 0
			newPair := func() {
				follower, err = st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "watcher"})
				must(err)
				target, err = st.CreateTask(store.Task{WorkspaceID: ws.ID, Title: "target"})
				must(err)
				chat, err = st.CreateChat(follower.ID, "watcher")
				must(err)
				targetChat, err = st.CreateChat(target.ID, "target")
				must(err)
				now := time.Now().UTC()
				_, err = st.CreateRun(store.Run{ID: fmt.Sprintf("init-%d", follower.ID), TaskID: follower.ID, ChatID: chat.ID, Provider: "glm", Status: "done", StartedAt: now, FinishedAt: &now})
				must(err)
				standing = 0
			}
			follow := func() {
				f, suppressed, err := st.CreateExplicitFollow(follower.ID, chat.ID, target.ID, "run", nil)
				must(err)
				if suppressed != "" {
					t.Fatal(suppressed)
				}
				standing = f.ID
				states[f.ID] = store.FollowActive
			}
			cancel := func() {
				_, err := st.CancelFollowsOf(follower.ID, target.ID)
				must(err)
				fs, err := st.ListFollowsOfFollower(follower.ID)
				must(err)
				for _, f := range fs {
					if states[f.ID] != store.FollowSettled {
						states[f.ID] = store.FollowCancelled
					}
				}
				standing = 0
			}
			start := func(send bool) (string, int64) {
				serial++
				id := fmt.Sprintf("property-%d-end", serial)
				reply := int64(0)
				if send {
					reply = chat.ID
				}
				_, err := st.CreateRun(store.Run{ID: id, TaskID: target.ID, ChatID: targetChat.ID, Provider: "glm", Status: "running", StartedAt: time.Now().UTC(), ReplyChatID: reply})
				must(err)
				var fid int64
				if send {
					fs, err := st.ListFollowsOfFollower(follower.ID)
					must(err)
					for _, f := range fs {
						if f.DispatchRunID == id {
							fid = f.ID
							states[f.ID] = store.FollowActive
						} else if states[f.ID] == store.FollowActive || states[f.ID] == store.FollowPending {
							states[f.ID] = store.FollowSuperseded
						}
					}
					if fid == 0 {
						t.Fatal("send did not create a follow")
					}
				}
				return id, fid
			}
			finish := func(id string) {
				_, err := st.UpdateRunStatus(id, "done", ptrTime(time.Now().UTC()), "", "")
				must(err)
				must(st.JournalRunSettled(target.ID, id, targetChat.ID))
				journal = append(journal, events.Event{Kind: events.KindRunSettled, TaskID: target.ID, RunID: id})
			}
			poke := func() { must(reg.FollowConsumer().EvaluateTask(context.Background(), target.ID)) }
			expect := func(id, state string) {
				notices = append(notices, followPropertyNotice{follower.ID, chat.ID, id, state})
			}
			check := func() {
				for id, want := range states {
					f, err := st.GetFollow(id)
					must(err)
					if f.State != want {
						t.Fatalf("follow %d state=%s want=%s", id, f.State, want)
					}
				}
				wantRows := 0
				for _, want := range notices {
					var count int
					must(st.DB().QueryRow(`SELECT COUNT(*) FROM follow_notices WHERE notice_id = ? AND state = ?`, store.FollowNoticeID(want.follower, want.run), want.state).Scan(&count))
					if want.state != "" {
						wantRows++
						if count != 1 {
							t.Fatalf("notice %s state=%s count=%d want=1 (lost notice)", want.run, want.state, count)
						}
					}
					items, err := st.ListChatQueue(want.chat)
					must(err)
					blocks := 0
					for _, item := range items {
						if item.Source == store.ChatQueueSourceChildEvent {
							blocks += strings.Count(item.Prompt, "run "+want.run+":")
						}
					}
					wantBlocks := 0
					if want.state == store.NoticeQueued {
						wantBlocks = 1
					}
					if blocks != wantBlocks {
						t.Fatalf("notice %s queue blocks=%d want=%d", want.run, blocks, wantBlocks)
					}
				}
				var rows int
				must(st.DB().QueryRow(`SELECT COUNT(*) FROM follow_notices`).Scan(&rows))
				if rows != wantRows {
					t.Fatalf("notice ledger rows=%d want=%d", rows, wantRows)
				}
			}
			snapshot := func() string {
				rows, err := st.DB().Query(`SELECT id, prompt, status FROM chat_queue ORDER BY id`)
				must(err)
				defer rows.Close()
				var b strings.Builder
				for rows.Next() {
					var id int64
					var prompt, status string
					must(rows.Scan(&id, &prompt, &status))
					fmt.Fprintf(&b, "%d:%q:%s\n", id, prompt, status)
				}
				must(rows.Err())
				return b.String()
			}
			newPair()
			follow()
			ops := []string{"follow", "unfollow", "settle", "pending", "supersede", "cancel", "archive-target", "archive-follower", "restart", "restart-unseen", "replay", "gap", "poke", "claim-replay"}
			// A queued notice precedes every shuffled prefix, making claim replay
			// non-vacuous even when the random suffix contains no settlements.
			id, _ := start(false)
			finish(id)
			poke()
			expect(id, store.NoticeQueued)
			check()
			order := rng.Perm(len(ops))
			for i := 0; i < 35; i++ {
				order = append(order, rng.Intn(len(ops)))
			}
			for _, index := range order {
				op := ops[index]
				trace = append(trace, op)
				switch op {
				case "follow":
					follow()
				case "unfollow":
					cancel()
				case "settle", "gap":
					id, _ := start(false)
					finish(id)
					if op == "gap" {
						reg.FollowConsumer().Sweep(context.Background())
					} else {
						poke()
					}
					state := ""
					if standing != 0 {
						state = store.NoticeQueued
					}
					expect(id, state)
				case "pending":
					follow()
					item, err := st.EnqueueChatPrompt(targetChat.ID, "hold", "{}", store.ChatQueueSourceHuman, 0, 0, 0)
					must(err)
					id, _ := start(false)
					finish(id)
					poke()
					states[standing] = store.FollowPending
					expect(id, "")
					check()
					must(st.MarkCancelled(item.ID, "cancelled", "property release"))
					poke()
					states[standing] = store.FollowActive
					notices[len(notices)-1].state = store.NoticeQueued
				case "supersede":
					cancel()
					old, _ := start(true)
					next, fid := start(true)
					finish(old)
					poke()
					expect(old, store.NoticeStale)
					finish(next)
					poke()
					expect(next, store.NoticeQueued)
					states[fid] = store.FollowSettled
				case "cancel":
					cancel()
					id, _ := start(true)
					cancel()
					finish(id)
					poke()
					expect(id, "")
				case "archive-target", "archive-follower":
					follow()
					id, _ := start(false)
					which := target.ID
					if op == "archive-follower" {
						which = follower.ID
					}
					_, err := st.ArchiveTask(which)
					must(err)
					for fid, state := range states {
						f, err := st.GetFollow(fid)
						must(err)
						if (f.FollowerTaskID == which || f.TargetTaskID == which) && state != store.FollowSettled && state != store.FollowCancelled {
							states[fid] = store.FollowCancelled
						}
					}
					finish(id)
					poke()
					expect(id, "")
					check()
					_, suppressed, err := st.CreateExplicitFollow(follower.ID, chat.ID, target.ID, "run", nil)
					must(err)
					if suppressed == "" {
						t.Fatal("archived side allowed a follow")
					}
					newPair()
					follow()
				case "restart-unseen":
					follow()
					id, _ := start(false)
					finish(id) // crash window: durable finish, consumer has not run
					reg.CloseAll()
					reg, err = New(st)
					must(err)
					reg.draining.Store(true)
					reg.SetNotifyDebounce(time.Hour)
					reg.FollowConsumer().Sweep(context.Background())
					expect(id, store.NoticeQueued)
				case "restart", "replay":
					before := snapshot()
					if op == "restart" {
						reg.CloseAll()
						reg, err = New(st)
						must(err)
						reg.draining.Store(true)
						reg.SetNotifyDebounce(time.Hour)
						reg.FollowConsumer().Sweep(context.Background())
					}
					must(reg.FollowConsumer().Process(context.Background(), journal))
					reg.FollowConsumer().AfterProcess()
					if after := snapshot(); after != before {
						t.Fatalf("%s changed queue: before=%s after=%s", op, before, after)
					}
				case "poke":
					poke()
				case "claim-replay":
					// Exercise the transaction even though the consumer's read-side
					// dedupe normally filters a claimed run before enqueueing.
					want := notices[0]
					_, _, err := st.EnqueueChildEvent(store.ChildEventInput{ChatID: want.chat, Block: "DUPLICATE", Notices: []string{store.FollowNoticeID(want.follower, want.run)}, NoticeRunIDs: []string{want.run}, Now: time.Now()})
					if !errors.Is(err, store.ErrChildEventAlreadyNotified) {
						t.Fatalf("claim replay error=%v want ErrChildEventAlreadyNotified", err)
					}
				}
				check()
			}
		})
	}
}
