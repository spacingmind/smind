import Foundation

// The daemon marshals store rows with their Go field names, so most keys are PascalCase. Only the fields the trial
// shows are decoded; anything a daemon might leave out is optional.

public struct Workspace: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var title: String
    public var path: String

    enum CodingKeys: String, CodingKey { case id = "ID", title = "Title", path = "Path" }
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

    enum CodingKeys: String, CodingKey {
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

    /// The daemon names a chat after its first prompt, so a new one has no title yet.
    public var name: String { title.isEmpty ? "New chat" : title }

    enum CodingKeys: String, CodingKey {
        case id = "ID", taskID = "TaskID", title = "Title", provider = "Provider", archivedAt = "ArchivedAt"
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

    enum CodingKeys: String, CodingKey {
        case id = "ID", taskID = "TaskID", chatID = "ChatID", provider = "Provider", prompt = "Prompt"
        case status = "Status", startedAt = "StartedAt", finishedAt = "FinishedAt", error = "Err"
        case pendingPermission = "PendingPermission"
    }
}

public struct Provider: Decodable, Identifiable, Equatable, Hashable, Sendable {
    public var id: String
    public var label: String
}

struct ProviderList: Decodable { var providers: [Provider] }

struct RunLogs: Decodable, Sendable {
    var truncated: Bool?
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

public struct QueueItem: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var prompt: String
    public var status: String

    enum CodingKeys: String, CodingKey { case id = "ID", prompt = "Prompt", status = "Status" }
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
}

struct ChatPayload: Decodable { var chat: Chat }

struct QueuePayload: Decodable {
    var chatId: Int64
    var items: [QueueItem]?
}
