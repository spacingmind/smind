import Foundation

/// What a new task's worktree starts from.
public enum StartPoint: Equatable, Sendable {
    /// The workspace's default base.
    case head
    /// A new branch off this ref.
    case base(String)
    /// This very branch.
    case checkout(String)
    case pullRequest(Int)
}

public struct NewTask: Equatable, Sendable {
    public var workspaceID: Int64
    public var title: String
    public var spaceID: Int64?
    public var parentID: Int64?
    public var start = StartPoint.head
    /// Off: it runs in a scratch folder, without git.
    public var usesWorktree = true

    public init(workspaceID: Int64, title: String) {
        self.workspaceID = workspaceID
        self.title = title
    }
}

public struct Branch: Decodable, Equatable, Hashable, Sendable {
    public var name: String
    /// "local" or "origin".
    public var remote: String
    public var ahead: Int?
    public var behind: Int?

    /// What a new branch starts from: git knows one that is only on origin by its remote name.
    public var ref: String { remote == "origin" ? "origin/\(name)" : name }
}

public struct BranchList: Decodable, Equatable, Sendable {
    public var defaultBase: String?
    public var current: String?
    public var branches: [Branch]?

    /// The default base as a ref.
    public var defaultRef: String? {
        guard let defaultBase, !defaultBase.isEmpty else { return nil }
        let same = (branches ?? []).filter { $0.name == defaultBase }
        return (same.first { $0.remote == "local" } ?? same.first)?.ref ?? defaultBase
    }
}

/// A pull request or an issue on GitHub.
public struct ForgeItem: Decodable, Equatable, Identifiable, Sendable {
    public enum Kind: String, Encodable, Sendable { case pullRequest = "pr", issue }

    public var number: Int
    public var title: String
    public var author: String?
    public var url: String
    public var fromFork: Bool?

    public var id: Int { number }

    /// The start of the first prompt of a task that resolves this issue.
    public var prompt: String { "Resolve #\(number): \(title)\n\(url)" }
}

/// What archiving a task would lose.
public struct ArchivePreview: Decodable, Equatable, Sendable {
    struct BranchInfo: Decodable, Equatable, Sendable { var name: String; var owned: Bool }
    struct Merged: Decodable, Equatable, Sendable { var state: String; var via: String? }
    struct Base: Decodable, Equatable, Sendable { var ref: String }
    struct Risks: Decodable, Equatable, Sendable {
        struct Uncommitted: Decodable, Equatable, Sendable { var files, added, deleted: Int }
        var uncommitted: Uncommitted
        var commitsAheadOfOrigin: Int
        var commitsAheadOfBase: Int
        var published: Bool
    }

    var branch: BranchInfo
    var merged: Merged
    var base: Base
    var risks: Risks
    var ignoredFilesLost: Bool
    var hasTeardown: Bool
    /// Whether the daemon deletes the branch without being forced.
    public var canDeleteBranch: Bool
    public var deleteBranchDefault: Bool
    /// The daemon's reason when it does not.
    public var deleteBlockedReason: String?

    public struct Row: Equatable, Hashable, Sendable {
        public var text: String
        public var isWarning: Bool
    }

    public var branchName: String { branch.name }
    /// One that sMind did not make is never deleted.
    public var ownsBranch: Bool { branch.owned }

    private static func commits(_ count: Int) -> String { "\(count) \(count == 1 ? "commit" : "commits")" }

    /// Lost work first, then where the branch stands.
    public var rows: [Row] {
        var rows: [Row] = []
        let changes = risks.uncommitted
        if changes.files > 0 {
            rows.append(Row(
                text: "Uncommitted changes (\(changes.added) added, \(changes.deleted) deleted lines) are saved to the branch first",
                isWarning: false
            ))
        }
        if risks.commitsAheadOfOrigin > 0 {
            rows.append(Row(text: "\(Self.commits(risks.commitsAheadOfOrigin)) not pushed", isWarning: true))
        } else if !risks.published, risks.commitsAheadOfBase > 0 {
            rows.append(Row(
                text: "\(Self.commits(risks.commitsAheadOfBase)) only on this machine (the branch was never pushed)", isWarning: true
            ))
        }
        if !branch.name.isEmpty {
            if merged.state == "merged" {
                let target = base.ref.isEmpty ? "" : " into \(base.ref)"
                let how = merged.via == "pr" ? " (its pull request was merged)" : ""
                rows.append(Row(text: "Branch \(branch.name) is merged\(target)\(how)", isWarning: false))
            } else if merged.state == "unmerged" {
                rows.append(Row(text: "Branch \(branch.name) is not merged anywhere", isWarning: true))
            }
        }
        if ignoredFilesLost { rows.append(Row(text: "Files git ignores (node_modules, .env) are not kept", isWarning: true)) }
        if hasTeardown { rows.append(Row(text: "The workspace's teardown script runs first", isWarning: false)) }
        return rows
    }

    /// What deleting the branch anyway would cost.
    public var forceCost: String {
        let ahead = risks.commitsAheadOfBase
        if merged.state != "merged", ahead > 0 { return "\(Self.commits(ahead)) \(ahead == 1 ? "is" : "are") not merged anywhere" }
        if risks.uncommitted.files > 0 { return "the saved uncommitted changes would be lost" }
        return "it is not merged anywhere"
    }
}

/// A task in the answer of an action on a whole tree.
public struct TreeItem: Decodable, Equatable, Sendable {
    public var id: Int64
    public var title: String
    public var reason: String?
    public var error: String?
}

public struct ArchiveFinished: Decodable, Equatable, Sendable {
    public var eligible: [TreeItem]?
    public var archived: [TreeItem]?
    public var skipped: [TreeItem]?
    public var failed: [TreeItem]?
    public var remaining: Int?
}

public struct StopTree: Decodable, Equatable, Sendable {
    public var runs: [TreeItem]?
    public var queuedPrompts: Int?
    public var stopped: [TreeItem]?
    public var failed: [TreeItem]?
}

/// Another computer of the user's that can run tasks.
public struct HostTarget: Decodable, Identifiable, Equatable, Sendable {
    public var hostId: String
    public var alias: String
    /// Whether this computer may start tasks there.
    public var create: Bool
    public var reason: String?
    public var projectRoots: [String]?
    public var id: String { hostId }
}

public struct RemoteProject: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var title: String?
    public var repoUrl: String?
    public var name: String { title.nonEmpty ?? repoUrl.nonEmpty ?? "Project \(id)" }
}

/// A sub-task that another computer starts at once.
public struct RemoteTask: Encodable, Equatable, Sendable {
    var op = "create"
    public var host: String
    public var workspaceId: Int64
    public var provider, model, title, prompt: String
    public var parentTaskId: Int64

    public init(host: String, workspaceId: Int64, provider: String, model: String, title: String, prompt: String, parentTaskId: Int64) {
        self.host = host
        self.workspaceId = workspaceId
        self.provider = provider
        self.model = model
        self.title = title
        self.prompt = prompt
        self.parentTaskId = parentTaskId
    }
}

/// Actions on tasks. Each throws the daemon's own words, for the sheet that asked.
extension SidebarModel {
    private struct InWorkspace: Encodable, Sendable { var workspaceId: Int64; var archived: Bool? }
    private struct OfTask: Encodable, Sendable { var taskId: Int64; var dryRun: Bool? }

    private func daemon() throws -> RPCClient {
        guard let client else { throw ConnectionClosedError(reason: "Not connected to the daemon.") }
        return client
    }

    public func branches(in workspaceID: Int64, matching query: String = "") async throws -> BranchList {
        struct Params: Encodable, Sendable { var workspaceId: Int64; var query: String? }
        return try await daemon().call("workspace.branches", Params(workspaceId: workspaceID, query: query.isEmpty ? nil : query))
    }

    public func search(_ kind: ForgeItem.Kind, in workspaceID: Int64, matching query: String) async throws -> [ForgeItem] {
        struct Params: Encodable, Sendable {
            var forge = "github"
            var workspaceId: Int64
            var kind: ForgeItem.Kind
            var query: String
            var limit = 30
        }
        struct Reply: Decodable, Sendable { var items: [ForgeItem]? }
        let reply: Reply = try await daemon().call("forge.search", Params(workspaceId: workspaceID, kind: kind, query: query))
        return reply.items ?? []
    }

    public func create(_ new: NewTask) async throws -> TaskItem {
        struct Params: Encodable, Sendable {
            var workspaceId: Int64
            var title: String
            var spaceId: Int64?
            var parentTaskId: Int64?
            var baseRef: String?
            var branch: String?
            var prNumber: Int?
            var worktree: String?
        }
        var params = Params(
            workspaceId: new.workspaceID, title: new.title.trimmingCharacters(in: .whitespacesAndNewlines),
            spaceId: new.spaceID, parentTaskId: new.parentID
        )
        if !new.usesWorktree {
            params.worktree = "none"
        } else {
            switch new.start {
            case .head: break
            case .base(let ref): params.baseRef = ref
            case .checkout(let name): params.branch = name
            case .pullRequest(let number): params.prNumber = number
            }
        }
        let task: TaskItem = try await daemon().call("task.create", params)
        add(task)
        return task
    }

    public func hosts() async -> [HostTarget] {
        struct Reply: Decodable, Sendable { var hosts: [HostTarget]? }
        // Off, or an older daemon: then there are none.
        let reply: Reply? = try? await client?.call("remote.targets", NoParams())
        return reply?.hosts ?? []
    }

    public func projects(on host: HostTarget) async throws -> [RemoteProject] {
        struct Params: Encodable, Sendable { var host: String; var op = "workspaces" }
        struct Reply: Decodable, Sendable { struct Inner: Decodable, Sendable { var workspaces: [RemoteProject]? }; var data: Inner? }
        let reply: Reply = try await daemon().call("remote.read", Params(host: host.hostId))
        return reply.data?.workspaces ?? []
    }

    public func create(_ task: RemoteTask) async throws {
        try await daemon().send("remote.write", task)
        reload()
    }

    public func archivePreview(of task: TaskItem) async throws -> ArchivePreview {
        try await daemon().call("task.archivePreview", OfTask(taskId: task.id))
    }

    /// `force` deletes a branch whose work is not merged.
    public func archive(_ task: TaskItem, deletingBranch: Bool = false, force: Bool = false) async throws {
        struct Params: Encodable, Sendable { var taskId: Int64; var deleteBranch, force: Bool? }
        try await daemon().send("task.archive", Params(
            taskId: task.id, deleteBranch: deletingBranch ? true : nil, force: deletingBranch && force ? true : nil
        ))
        reload()
    }

    public func archivedTasks(in workspaceID: Int64) async throws -> [TaskItem] {
        try await daemon().list("task.list", InWorkspace(workspaceId: workspaceID, archived: true), of: TaskItem.self)
    }

    public func restore(_ task: TaskItem) async throws {
        let restored: TaskItem = try await daemon().call("task.restore", OfTask(taskId: task.id))
        add(restored)
    }

    /// Nil takes it out of its space.
    public func move(_ task: TaskItem, to spaceID: Int64?) async throws {
        struct Params: Encodable, Sendable { var id: Int64; var spaceId: Int64? }
        try await daemon().send("task.move", Params(id: task.id, spaceId: spaceID))
        reload()
    }

    /// Which tasks under this one are finished and can be archived.
    public func finishedSubtasks(of task: TaskItem) async throws -> ArchiveFinished {
        try await daemon().call("task.archiveFinished", OfTask(taskId: task.id, dryRun: true))
    }

    /// Archives those of these tasks that are still finished.
    public func archiveFinished(_ tasks: [TreeItem], under task: TaskItem) async throws -> ArchiveFinished {
        struct Params: Encodable, Sendable { var taskId: Int64; var ids: [Int64] }
        defer { reload() }
        return try await daemon().call("task.archiveFinished", Params(taskId: task.id, ids: tasks.map(\.id)))
    }

    /// Stops this task's runs and those of all tasks under it.
    public func stopTree(of task: TaskItem, dryRun: Bool) async throws -> StopTree {
        try await daemon().call("task.stopTree", OfTask(taskId: task.id, dryRun: dryRun ? true : nil))
    }
}
