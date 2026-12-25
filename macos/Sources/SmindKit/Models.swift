import Foundation

// The daemon marshals store rows with their Go field names, so most keys are PascalCase. Only the fields the trial
// shows are decoded; anything a daemon might leave out is optional.

public struct Workspace: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var title: String
    public var path: String
    /// "none" for a folder without git.
    public var vcs: String?
    /// Which client added it, as the daemon names clients.
    public var createdByClient: String?

    public var hasGit: Bool { vcs != "none" }

    enum CodingKeys: String, CodingKey { case id = "ID", title = "Title", path = "Path", vcs, createdByClient }
}

public struct Space: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var workspaceID: Int64
    public var title: String

    enum CodingKeys: String, CodingKey { case id = "ID", workspaceID = "WorkspaceID", title = "Title" }
}

public struct TaskItem: Decodable, Identifiable, Equatable, Hashable, Sendable {
    public var id: Int64
    public var workspaceID: Int64
    public var spaceID: Int64?
    public var parentID: Int64?
    public var title: String
    public var status: String
    public var worktreePath: String?
    public var branch: String?
    public var archivedAt: Date?
    /// Set when archiving deleted the branch too: there is nothing left to restore.
    public var branchDeletedAt: Date?
    /// Works in the workspace's own folder.
    public var inPlace: Bool?
    /// "none" for one that works in a scratch folder.
    public var worktreeMode: String?
    /// The workspace's setup script in this worktree: "running", "ok", "failed", "blocked", or empty for none.
    public var setupStatus: String?
    public var setupError: String?
    public var setupLog: String?
    /// The port kept for this task's programs.
    public var port: Int?
    /// From a fork's pull request: its scripts wait for the user's word.
    public var untrustedSource: Bool?
    public var budgetUsd: Double?
    public var budgetSpentUsd: Double?
    public var budgetPartial: Bool?
    public var budgetUnknownRuns: Int?
    public var overBudget: Bool?
    /// The automation that started it.
    public var automationId: Int64?
    public var automationName: String?
    public var updatedAt: Date?

    public var hasGit: Bool { inPlace != true && worktreeMode != "none" }

    enum CodingKeys: String, CodingKey {
        case branchDeletedAt = "BranchDeletedAt", inPlace, worktreeMode, automationId, automationName, updatedAt = "UpdatedAt"
        case setupStatus = "SetupStatus", setupError = "SetupError", setupLog = "SetupLog", port = "Port"
        case untrustedSource = "UntrustedSource", budgetUsd, budgetSpentUsd, budgetPartial, budgetUnknownRuns, overBudget
        case id = "ID", workspaceID = "WorkspaceID", spaceID = "SpaceID", parentID = "ParentTaskID", title = "Title"
        case status = "Status", worktreePath = "WorktreePath", branch = "Branch", archivedAt = "ArchivedAt"
    }
}

public struct Chat: Decodable, Identifiable, Equatable, Hashable, Sendable {
    public var id: Int64
    public var taskID: Int64
    public var title: String
    public var provider: String?
    public var archivedAt: Date?
    public var fork: Fork?

    /// Where a forked chat comes from.
    public struct Fork: Decodable, Equatable, Hashable, Sendable {
        public var parentChatId: Int64
        public var forkedAtRunId: String
        /// "native" when the agent's own session branched, "seeded" when it only got a summary.
        public var mode: String

        public var isSummary: Bool { mode == "seeded" }
    }

    /// The daemon names a chat after its first prompt, so a new one has no title yet.
    public var name: String { title.isEmpty ? "New chat" : title }

    enum CodingKeys: String, CodingKey {
        case id = "ID", taskID = "TaskID", title = "Title", provider = "Provider", archivedAt = "ArchivedAt", fork
    }
}

/// A run's status. The daemon may add values, so an unknown one is kept as it is and counts as finished.
public struct RunStatus: RawRepresentable, Decodable, Equatable, Hashable, Sendable {
    public var rawValue: String
    public init(rawValue: String) { self.rawValue = rawValue }

    public static let running = RunStatus(rawValue: "running")
    public static let done = RunStatus(rawValue: "done")
    public static let error = RunStatus(rawValue: "error")
    public static let stopped = RunStatus(rawValue: "stopped")
    public static let interrupted = RunStatus(rawValue: "interrupted")
}

public struct RunSummary: Decodable, Identifiable, Equatable, Sendable {
    public var id: String
    public var taskID: Int64
    public var chatID: Int64
    public var provider: String
    public var prompt: String
    public var status: RunStatus
    public var startedAt: Date
    public var finishedAt: Date?
    public var error: String?
    public var pendingPermission: Bool?
    public var attachments: [Attachment]?
    /// What the user asked for. Empty is the agent's default.
    public var model: String?
    public var thinkingLevel: String?
    public var permissionMode: String?
    public var autoAccept: Bool?
    public var profileID: Int64?
    public var usage: RunUsage?
    public var stopReason: String?
    /// "needs-continue" for a turn that hit a limit before it was finished.
    public var disposition: String?
    public var sideEffects: String?
    public var failureKind: String?
    public var failureAction: Lossy<FailureAction>?
    public var failureWindow: String?
    public var failureResetAt: Date?
    public var failureResetInferred: Bool?
    /// The failed turn this one goes on from.
    public var failoverOf: String?
    /// How this turn's agent got the turns before: "native", "summary" or "none".
    public var carry: String?
    /// "child_event" when the daemon wrote the prompt, to tell of the task's children.
    public var origin: String?
    /// Names the turn in the daemon's own records of what it did, where those are kept.
    public var traceId: String?

    enum CodingKeys: String, CodingKey {
        case attachments, origin, traceId
        case id = "ID", taskID = "TaskID", chatID = "ChatID", provider = "Provider", prompt = "Prompt"
        case status = "Status", startedAt = "StartedAt", finishedAt = "FinishedAt", error = "Err"
        case pendingPermission = "PendingPermission"
        case model = "Model", thinkingLevel = "ThinkingLevel", permissionMode = "PermissionMode", autoAccept = "AutoAccept"
        case profileID = "ProfileID", usage, stopReason = "StopReason", disposition = "Disposition", sideEffects
        case failureKind = "FailureKind", failureAction = "FailureAction", failureWindow = "FailureWindow"
        case failureResetAt = "FailureResetAt", failureResetInferred = "FailureResetInferred", failoverOf = "FailoverOf", carry
    }
}

/// What a turn used, as far as its agent says.
public struct RunUsage: Decodable, Equatable, Sendable {
    public var inputTokens, cachedInputTokens, cacheWriteTokens, outputTokens, reasoningTokens: Int64?
    public var costUsd: Double?
    public var model: String?
    public var contextUsed, contextSize: Int64?
}

/// What the daemon says about a failure and the way out of it.
public struct FailureAction: Decodable, Equatable, Sendable {
    public var kind: String?
    public var summary: String?
    public var label: String?
    public var models: [String]?
    public var attempt: Int?
    public var max: Int?
    public var nextAt: Date?
    public var profileId: Int64?
}

struct RunLogs: Decodable, Sendable {
    var attachments: [Attachment]?
    var truncated: Bool?
    var fallbackProfileId: Int64?
    var events: [RunEvent]?
}

struct RunStart: Decodable, Sendable {
    var runId: String?
    var queued: Bool?
}

struct TerminalSession: Decodable, Identifiable, Equatable, Sendable {
    var id: String
    var status: String

    enum CodingKeys: String, CodingKey { case id = "ID", status = "Status" }
}

/// A prompt the daemon starts when the chat is free.
public struct QueueItem: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var prompt: String
    public var status: String
    public var source: String?
    public var priority: Int?
    public var cancelReason: String?
    /// "auto" when the daemon gave up on it, rather than the user.
    public var cancelKind: String?
    public var notBefore: Date?
    /// When it last changed: for a cancelled item, when it was cancelled.
    public var updatedAt: Date?
    public var heldFor: Ignored?
    public var waitingFor: WaitingFor?
    public var attachments: [Attachment]?

    public struct WaitingFor: Decodable, Equatable, Sendable { public var title: String }

    enum CodingKeys: String, CodingKey {
        case id = "ID", prompt = "Prompt", status = "Status", source = "Source", priority = "Priority"
        case cancelReason = "CancelReason", cancelKind = "CancelKind", notBefore = "NotBefore", updatedAt = "UpdatedAt", heldFor, waitingFor, attachments
    }

    /// The daemon's own summary of news from child tasks, not something the user wrote.
    public var isChildUpdate: Bool { source == "child_event" }

    /// Why it does not simply wait for the current turn.
    public var note: String? {
        if heldFor != nil {
            return "On hold: the last turn was interrupted and may have changed things. Send a message to go on, or remove this one."
        }
        if let waitingFor { return "Waiting for \(waitingFor.title), which is using this folder." }
        if let notBefore, notBefore > .now { return "Starts at \(notBefore.formatted(date: .omitted, time: .shortened))." }
        return nil
    }
}

struct QueueList: Decodable, Sendable { var items: [QueueItem]? }

// MARK: - Notification payloads

struct RunStatusPayload: Decodable {
    var runId: String
    var taskId: Int64
    var chatId: Int64
    var status: RunStatus
    var err: String?
}

struct RequestPayload: Decodable {
    var runId: String
    var taskId: Int64
    var chatId: Int64?
    var requestId: String?
}

struct ChatPayload: Decodable { var chat: Chat }

struct QueuePayload: Decodable {
    var chatId: Int64
    var items: [QueueItem]?
}
