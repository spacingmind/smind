package events

import "sort"

// Kind is one registry entry: the wake policy Append stamps on every event of
// the kind and the wsapi topic E1 will publish it on. The kinds of E0 are the
// committed state transitions that already have a notifier hook; permission and
// question prompts have no committed state and join the registry in E4.
type Kind struct {
	Name  string
	Wake  Wake
	Topic string // wsapi topic name; unchanged by the journal (E1 feeds the bus from it)
}

// Kind names. Each equals its wsapi topic today, but the registry keeps the
// mapping explicit so a later kind can differ.
const (
	KindRunStatus   = "run.status"
	KindRunFailover = "run.failover"
	// KindRunSettled is appended once a finished run has been fully recorded
	// (retry policy applied, history kept): the moment the follow consumer may
	// judge whether the target subtree is quiet. It is daemon-internal: no bus topic.
	KindRunSettled       = "run.settled"
	KindTaskStatus       = "task.status"
	KindTaskCreated      = "task.created"
	KindTaskUpdated      = "task.updated"
	KindTaskArchived     = "task.archived"
	KindTaskDeleted      = "task.deleted"
	KindChatCreated      = "chat.created"
	KindChatUpdated      = "chat.updated"
	KindChatArchived     = "chat.archived"
	KindChatQueueUpdated = "chat.queueUpdated"
	KindWorkspaceCreated = "workspace.created"
	KindWorkspaceDeleted = "workspace.deleted"
	KindSpaceCreated     = "space.created"
	KindSpaceDeleted     = "space.deleted"
)

var kinds = map[string]Kind{
	KindRunStatus:        {KindRunStatus, WakeNow, "run.status"},
	KindRunFailover:      {KindRunFailover, WakeDigest, "run.failover"},
	KindRunSettled:       {KindRunSettled, WakeNow, "run.settled"},
	KindTaskStatus:       {KindTaskStatus, WakeDigest, "task.status"},
	KindTaskCreated:      {KindTaskCreated, WakeDigest, "task.created"},
	KindTaskUpdated:      {KindTaskUpdated, WakeSilent, "task.updated"},
	KindTaskArchived:     {KindTaskArchived, WakeDigest, "task.archived"},
	KindTaskDeleted:      {KindTaskDeleted, WakeDigest, "task.deleted"},
	KindChatCreated:      {KindChatCreated, WakeSilent, "chat.created"},
	KindChatUpdated:      {KindChatUpdated, WakeSilent, "chat.updated"},
	KindChatArchived:     {KindChatArchived, WakeSilent, "chat.archived"},
	KindChatQueueUpdated: {KindChatQueueUpdated, WakeSilent, "chat.queueUpdated"},
	KindWorkspaceCreated: {KindWorkspaceCreated, WakeSilent, "workspace.created"},
	KindWorkspaceDeleted: {KindWorkspaceDeleted, WakeSilent, "workspace.deleted"},
	KindSpaceCreated:     {KindSpaceCreated, WakeSilent, "space.created"},
	KindSpaceDeleted:     {KindSpaceDeleted, WakeSilent, "space.deleted"},
}

// KindInfo returns the registry entry for name.
func KindInfo(name string) (Kind, bool) {
	k, ok := kinds[name]
	return k, ok
}

// Kinds returns every registered kind, sorted by name.
func Kinds() []Kind {
	out := make([]Kind, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
