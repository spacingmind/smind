// Package toolsets is the table of smind's optional tool sets: the heavier
// workflows (validation, gates, goals, memory, ...) that are off until a
// person turns them on with `smind tools enable`, in Settings > Tools or in
// config.yaml.
//
// Off means two things: the set's MCP tools are not offered to agents, and none
// of its automatic behaviour runs. A person's explicit command still works, and
// stored data is kept.
//
// A set that Loosens lifts a protection and needs an explicit opt-in.
package toolsets

import (
	"slices"
	"sync"

	"github.com/spacingmind/smind/internal/config"
)

// The ids code asks for by name.
const (
	Validation  = "validation"
	BuilderGate = "builder-gate"
	AutoEnqueue = "auto-enqueue"
	Handoffs    = "handoffs"
	Goals       = "goals"
	Supervision = "supervision"
	Memory      = "memory"
	Knowledge   = "knowledge"
	TreeChannel = "tree-channel"
	SeatRules   = "seat-rules"
	Terminals   = "terminals"

	FullAuto     = "full-auto"
	AnyWorkspace = "any-workspace"
	AutoContinue = "auto-continue"

	PermissionAnswers = "permission-answers"
	Workspaces        = "workspaces"
)

// Set is one optional tool set.
type Set struct {
	ID      string
	Title   string
	Summary string
	// Key is the bool config key that turns the set on.
	Key string
	// Tools are the MCP tools the set adds to an agent's catalogue.
	Tools []string
	// Loosens says the set lifts a protection: `enable all` leaves it out, and it
	// is off where no switch is wired.
	Loosens bool
}

var handoffTools = []string{"handoff_submit", "handoff_review"}

var sets = []Set{
	{Validation, "Validation", "A second agent checks a finished change against a written contract.", "tools.validation",
		append([]string{"validation_contract_submit", "validation_request", "validation_get"}, handoffTools...), false},
	{BuilderGate, "Builder gate", "Runs the workspace's check command before a finished change is accepted.", "tools.builderGate", handoffTools, false},
	{AutoEnqueue, "Auto-enqueue", "Puts a validated pull request with green checks in the merge queue.", "tools.autoEnqueue", nil, false},
	{Handoffs, "Handoffs", "Agents report results in a fixed format that the parent accepts or rejects.", "tools.handoffs", handoffTools, false},
	{Goals, "Goals", "Agents plan and work toward goals you write, with a daily digest.", "tools.goals", []string{"goal_read", "goal_plan_submit"}, false},
	{Supervision, "Supervision", "Run health, line stop and Inbox tools, capacity nudges and host-load notices.", "tools.supervision",
		[]string{"run_health", "line_stop_pull", "line_stop_status", "inbox_list", "inbox_count"}, false},
	{Memory, "Agent memory", "Agents keep notes that later chats start with.", "tools.memory", []string{"memory_search", "memory_write"}, false},
	{Knowledge, "Knowledge search", "Agents search the workspace's indexed docs.", "tools.knowledge", []string{"knowledge_search"}, false},
	{TreeChannel, "Tree channel", "A shared message channel for the agents of one task tree.", "tools.treeChannel", []string{"tree_post", "tree_read"}, false},
	{SeatRules, "Seat rules", "Profiles limit which agents a seat may start and require a structured brief.", "tools.seatRules", nil, false},
	{"dictation", "Dictation", "A microphone button in the prompt box that turns speech into text.", "tools.dictation", nil, false},
	{"automations", "Automations", "Starts runs on a schedule or on a signal.", "automations.enabled", []string{"schedule_create", "schedule_list", "schedule_update", "schedule_delete", "schedule_run", "schedule_logs", "heartbeat_create"}, false},
	{FullAuto, "Full auto", "Agents may use modes that approve tool calls without asking you.", "tools.fullAuto", nil, true},
	{AnyWorkspace, "Any workspace", "Agents may create tasks in your other workspaces and read archived history outside their own tasks.", "tools.anyWorkspace", nil, true},
	{AutoContinue, "Auto-continue", "Agents may continue a task that a restart interrupted mid-change, without waiting for you.", "tools.autoContinue", nil, true},
	{PermissionAnswers, "Permission answers", "Agents may allow once or deny a permission request from a descendant task.", "tools.permissionAnswers", []string{"permission_respond"}, true},
	{Workspaces, "Workspaces", "Agents may add Git workspaces and rename or remove idle workspaces added by agents.", "tools.workspaces", []string{"workspace_create", "workspace_rename", "workspace_remove"}, true},
	{Terminals, "Terminals", "Agents open terminals and start your dev scripts in the worktrees of their own task tree. What an agent types there is not asked about command by command.", "tools.terminals", []string{"terminal_create", "terminal_list", "terminal_read", "terminal_send", "terminal_close", "script_list", "script_start", "script_stop"}, true},
}

// All returns every set in display order.
func All() []Set { return slices.Clone(sets) }

// Lookup returns the set with id.
func Lookup(id string) (Set, bool) {
	i := slices.IndexFunc(sets, func(s Set) bool { return s.ID == id })
	if i < 0 {
		return Set{}, false
	}
	return sets[i], true
}

// lastRead keeps the last value read per set id.
var lastRead sync.Map

// On reports whether the set is on in config.yaml now. It reads the file, so a
// change applies without a restart. While the file cannot be read (a typo in an
// edit) the last value read counts, so a rule does not stop by accident. An
// unknown id is off.
func On(id string) bool {
	s, ok := Lookup(id)
	if !ok {
		return false
	}
	ev, err := config.Effective(s.Key)
	if err != nil {
		last, _ := lastRead.Load(id)
		on, _ := last.(bool)
		return on
	}
	on := ev.Value == "true"
	lastRead.Store(id, on)
	return on
}

// ToolVisible reports whether an agent sees the MCP tool: a tool of no set
// always, any other when at least one of its sets is on.
func ToolVisible(tool string, on func(id string) bool) bool {
	optional := false
	for _, s := range sets {
		if slices.Contains(s.Tools, tool) {
			optional = true
			if on(s.ID) {
				return true
			}
		}
	}
	return !optional
}
