package runs

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/spacingmind/smind/internal/store"
	"github.com/spacingmind/smind/internal/taskrunner"
)

// background_wait.go -- a turn that ended waiting on a background job (#1524).
// A CLI's background job (Claude's Bash run_in_background, its Monitor tool)
// and the notification it promises belong to that CLI process. When the agent
// ends its turn to "wait for the notification", the job dies with the run and
// nothing resumes the seat: the run looks like a normal end_turn and the tree
// sits idle. The cause is derived from the run's own tool calls and closing
// text as they are recorded, and finish stores it in the run's err text, so
// `task runs`, the run row and the parent's child event all say what happened.

// BackgroundWaitPrefix starts the end cause of a run that ended waiting on a
// background job that stopped with it.
const BackgroundWaitPrefix = "ended waiting on background work: "

// bgTailRunes caps the closing text kept to judge the turn's last words.
const bgTailRunes = 2000

// bgWaitWords matches closing text that says the turn is waiting on something
// to finish or to notify it. It only applies when a background job is still
// open, so a plain summary of finished work does not match on its own.
var bgWaitWords = regexp.MustCompile(`(?i)\b(wait|waiting|waits|notif(y|ied|ication)|will (check|report|continue|resume)|i'll (check|report|continue|resume)|once (it|they|the \w+) (finish|finishes|complete|completes|is done|are done)|when (it|they|the \w+) (finish|finishes|complete|completes|is done|are done))\b`)

// bgState is a run's background-job bookkeeping. In memory only, like
// permCause; finish turns it into the end cause.
type bgState struct {
	open    map[string]string // tool call id -> what it started, for jobs not stopped
	last    string            // summary of the newest open job
	killed  int               // stop calls seen (KillShell / KillBash)
	closing strings.Builder   // assistant text since the last tool call
}

// noteBackgroundEventLocked updates the run's background state from one
// event. r.mu must be held.
func (r *run) noteBackgroundEventLocked(e taskrunner.Event) {
	switch e.Type {
	case taskrunner.EventTypeText:
		if r.bg.closing.Len() < bgTailRunes*4 {
			r.bg.closing.WriteString(e.Text)
		}
	case taskrunner.EventTypeToolCall:
		if e.ToolStatus == taskrunner.ToolStatusRunning || e.ToolStatus == "" {
			r.bg.closing.Reset()
		}
		if e.ToolCallID == "" {
			return
		}
		if _, seen := r.bg.open[e.ToolCallID]; seen {
			return
		}
		if isBackgroundStop(e.ToolName) && (e.ToolStatus == taskrunner.ToolStatusRunning || e.ToolStatus == "") {
			r.bg.killed++
			return
		}
		what, ok := backgroundStart(e.ToolName, e.ToolInput)
		if !ok {
			return
		}
		if r.bg.open == nil {
			r.bg.open = make(map[string]string)
		}
		r.bg.open[e.ToolCallID] = what
		r.bg.last = what
	}
}

// backgroundWaitCauseLocked is the end cause of a done end_turn run whose
// last words wait on a background job that is still open; "" otherwise.
// r.mu must be held.
func (r *run) backgroundWaitCauseLocked(stopReason string) string {
	if stopReason != "end_turn" {
		return ""
	}
	open := len(r.bg.open) - r.bg.killed
	if open <= 0 {
		return ""
	}
	closing := strings.TrimSpace(r.bg.closing.String())
	if closing == "" || !bgWaitWords.MatchString(closing) {
		return ""
	}
	return BackgroundWaitPrefix + quoteSummary(r.bg.last) +
		" ran in the background and stopped with the run, so no notification will come and nothing resumes this turn. Re-run it in the foreground or resend the task."
}

// backgroundStart reports whether a tool call starts a job that outlives the
// call inside the agent's process, and what it runs.
func backgroundStart(name string, input json.RawMessage) (string, bool) {
	switch name {
	case "Bash":
		var in struct {
			Command         string `json:"command"`
			RunInBackground bool   `json:"run_in_background"`
		}
		if len(input) == 0 || json.Unmarshal(input, &in) != nil || !in.RunInBackground {
			return "", false
		}
		return in.Command, true
	case "Monitor":
		var in struct {
			Command     string `json:"command"`
			Description string `json:"description"`
		}
		_ = json.Unmarshal(input, &in)
		if in.Command != "" {
			return in.Command, true
		}
		if in.Description != "" {
			return in.Description, true
		}
		return "a monitor", true
	}
	return "", false
}

func isBackgroundStop(name string) bool {
	return name == "KillShell" || name == "KillBash"
}

// stallRunFacts is what a stall notice says about the stalled task's runs
// (#1524), so the follower does not dismiss it as "still active" when the
// task has nothing running or queued. It ends with a space, or is "" when the
// store cannot say.
func (reg *Registry) stallRunFacts(taskID int64) string {
	runs, err := reg.st.ListRunsByTask(taskID, 1)
	if err != nil {
		return ""
	}
	if len(runs) > 0 && runs[0].Status == string(StatusRunning) {
		return "A run is in progress (" + runs[0].ID + "). "
	}
	queued := 0
	if chats, err := reg.st.ListChatsByTask(taskID, false); err == nil {
		for _, ch := range chats {
			items, err := reg.st.ListChatQueue(ch.ID)
			if err != nil {
				continue
			}
			for _, it := range items {
				if it.Status == store.ChatQueueStatusQueued {
					queued++
				}
			}
		}
	}
	if queued > 0 {
		return fmt.Sprintf("No run is in progress; %d message(s) are queued for it. ", queued)
	}
	if len(runs) == 0 {
		return "It has no running or queued run, and no run yet: nothing will start it until you send it work. "
	}
	last := runs[0]
	end := last.Status
	if last.StopReason != "" {
		end += " (" + last.StopReason + ")"
	}
	out := "It has no running or queued run: its last run " + last.ID + " ended " + end
	if strings.HasPrefix(last.ErrMsg, BackgroundWaitPrefix) || strings.HasPrefix(last.ErrMsg, StopReasonCancelled+": permission ") {
		out += ", " + strings.Join(strings.Fields(last.ErrMsg), " ")
	}
	return out + ". Nothing will resume it by itself. "
}
