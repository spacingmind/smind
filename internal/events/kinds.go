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
	KindRunSettled = "run.settled"
	// KindRunProgress is a compact progress summary of a running run (E6,
	// #1275): the progress consumer derives liveness and the #1210 flags from
	// it. It is daemon-internal: no bus topic, the digest is the consumer.
	KindRunProgress = "run.progress"
	// KindTaskStalled marks one stall episode of a seat (E6): the stall
	// absence timer appends it once per episode, the follow consumer wakes
	// the follower from it and the bus publishes it as task.stalled.
	KindTaskStalled      = "task.stalled"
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
	// KindTreePost is a message posted to a task tree's channel (E9, #1278).
	// WakeDigest: posts reach members as a digest; the narrator consumes them.
	KindTreePost = "tree.post"
	// KindTreeMention is an @task mention in a tree channel post (E9, #1278).
	// WakeNow: the mention wakes only the mentioned task (handled by the
	// tree mention consumer); the payload names the target.
	KindTreeMention = "tree.mention"
	// KindWatchPR is one poll's worth of mapped changes of a watched PR
	// (#1385): ids and enums only. WakeNow: the follow consumer tells the
	// task's followers in one coalesced notice and the bus publishes it.
	KindWatchPR = "watch.pr"
	// KindMemoryChanged is one write to the scoped agent memory (#1293):
	// created, updated, approved or deleted, with ids and enums only (never
	// the entry's text). WakeSilent: clients refetch, nobody is woken.
	KindMemoryChanged = "memory.changed"
)

var kinds = map[string]Kind{
	KindRunStatus:        {KindRunStatus, WakeNow, "run.status"},
	KindRunFailover:      {KindRunFailover, WakeDigest, "run.failover"},
	KindRunSettled:       {KindRunSettled, WakeNow, "run.settled"},
	KindRunProgress:      {KindRunProgress, WakeDigest, "run.progress"},
	KindTaskStalled:      {KindTaskStalled, WakeNow, "task.stalled"},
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
	KindTreePost:         {KindTreePost, WakeDigest, "tree.post"},
	KindTreeMention:      {KindTreeMention, WakeNow, "tree.mention"},
	KindWatchPR:          {KindWatchPR, WakeNow, "watch.pr"},
	KindMemoryChanged:    {KindMemoryChanged, WakeSilent, "memory.changed"},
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
