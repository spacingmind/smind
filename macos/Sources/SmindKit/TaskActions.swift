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

    /// The first line of a message that has something in it, short enough for the sidebar.
    static func title(from prompt: String) -> String {
        let line = prompt.split(whereSeparator: \.isNewline).first { !$0.allSatisfy(\.isWhitespace) } ?? ""
        let words = line.split(whereSeparator: \.isWhitespace).joined(separator: " ")
        return words.count > 60 ? words.prefix(59) + "…" : words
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

/// How much of a tree's budget is spent. The limit covers the cost that runs report, and some report none.
public struct Budget: Equatable, Sendable {
    public var limit: Double
    public var spent: Double
    /// Runs without a known cost.
    public var unknownRuns: Int
    public var isPartial: Bool
    public var isOver: Bool

    public init?(_ task: TaskItem) {
        guard let limit = task.budgetUsd, limit > 0 else { return nil }
        self.limit = limit
        spent = task.budgetSpentUsd ?? 0
        unknownRuns = task.budgetUnknownRuns ?? 0
        isPartial = unknownRuns > 0 || task.budgetPartial == true
        isOver = task.overBudget == true || (spent * 100).rounded() >= (limit * 100).rounded()
    }

    public var ratio: Double { min(1, spent / limit) }
    public var isNear: Bool { !isOver && ratio >= 0.8 }

    public static func dollars(_ amount: Double) -> String { String(format: "$%.2f", amount) }

    public var text: String {
        isOver ? "Over budget" : "\(Self.dollars(spent))\(isPartial ? "+" : "") / \(Self.dollars(limit))"
    }

    /// Upper bound for dollar fields so extreme input cannot overflow or trap.
    public static let maxAmount = 1_000_000_000.0

    /// Reads "5", "$5.50" or "5,5". Nil when it is not an amount above zero with at most two decimals.
    public static func amount(_ text: String) -> Double? { amount(text, allowingZero: false) }

    /// Reads "0", "5", "$5.50" or "5,5". Nil when it is not a dollar amount with at most two decimals.
    public static func amount(_ text: String, allowingZero: Bool) -> Double? {
        let text = text.trimmingCharacters(in: .whitespaces).replacingOccurrences(of: ",", with: ".")
        let digits = text.hasPrefix("$") ? String(text.dropFirst()).trimmingCharacters(in: .whitespaces) : text
        let parts = digits.split(separator: ".", omittingEmptySubsequences: false)
        guard parts.count <= 2, parts.allSatisfy({ $0.allSatisfy { ("0"..."9").contains($0) } }),
              parts.count == 1 || parts[1].count <= 2, let value = Double(digits),
              value.isFinite, value <= maxAmount,
              allowingZero ? value >= 0 : value > 0 else { return nil }
        return value
    }

    /// Formats a dollar amount for editing without locale grouping separators.
    public static func editable(_ amount: Double) -> String {
        guard amount.isFinite else { return "" }
        let clean = amount == 0 ? 0 : amount
        let pattern = clean.rounded() == clean ? "%.0f" : "%.2f"
        return String(format: pattern, locale: Locale(identifier: "en_US_POSIX"), clean)
    }
}

/// Actions on tasks. Each throws the daemon's own words, for the sheet that asked.
extension SidebarModel {
    private struct InWorkspace: Encodable, Sendable { var workspaceId: Int64; var archived: Bool? }
    private struct OfTask: Encodable, Sendable { var taskId: Int64; var dryRun: Bool? }

    func daemon() throws -> RPCClient {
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

    /// Runs the workspace's setup script again. For a task from a fork this is the user's word that it may run at all.
    public func runSetup(_ task: TaskItem) async throws {
        struct Params: Encodable, Sendable { var id: Int64 }
        let updated: TaskItem = try await daemon().call("task.retrySetup", Params(id: task.id))
        add(updated)
    }

    /// Nil takes the limit away.
    public func setBudget(_ amount: Double?, of task: TaskItem) async throws {
        struct Params: Encodable, Sendable {
            var taskId: Int64
            var budgetUsd: Double?
            enum CodingKeys: String, CodingKey { case taskId, budgetUsd }
            // The daemon wants to see the null.
            func encode(to encoder: any Encoder) throws {
                var c = encoder.container(keyedBy: CodingKeys.self)
                try c.encode(taskId, forKey: .taskId)
                try c.encode(budgetUsd, forKey: .budgetUsd)
            }
        }
        let updated: TaskItem = try await daemon().call("task.setBudget", Params(taskId: task.id, budgetUsd: amount))
        add(updated)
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
