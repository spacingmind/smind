import Foundation
import Observation

/// What the daemon knows of a task's branch. A missing part means "not known", never zero.
public struct TaskGit: Decodable, Equatable, Sendable {
    public struct Branch: Decodable, Equatable, Sendable { public var name: String; public var owned: Bool? }
    public struct Base: Decodable, Equatable, Sendable {
        public var ref: String?
        /// Set for a stacked task: its base is the parent task's branch.
        public var parentBranch: String?
        public var gone: Bool?
        public var prDefault: String?
    }
    public struct Diff: Decodable, Equatable, Sendable { public var files, insertions, deletions: Int }
    public struct Worktree: Decodable, Equatable, Sendable { public var dirty: Bool; public var staged, unstaged, untracked: Int }
    public struct Commits: Decodable, Equatable, Sendable { public var aheadOfBase, behindBase, sinceFork: Int? }
    public struct Origin: Decodable, Equatable, Sendable {
        public struct Target: Decodable, Equatable, Sendable { public var remote, branch: String }
        public var upstream: String?
        public var published: Bool
        public var ahead, behind: Int?
        public var pushTarget: Target?
    }
    public struct Conflict: Decodable, Equatable, Sendable {
        public var state: String
        public var files: [String]?
        public var against: String?
    }
    public struct Merged: Decodable, Equatable, Sendable { public var state: String; public var via: String? }
    /// Something the user may do, or the daemon's sentence on why not now.
    public struct Action: Decodable, Equatable, Sendable {
        public var enabled: Bool
        public var code: String?
        public var reason: String?
    }

    public var taskId: Int64
    public var branch: Branch?
    public var base: Base?
    public var diff: Diff?
    public var worktree: Worktree?
    public var commits: Commits?
    public var origin: Origin?
    public var conflict: Conflict?
    public var merged: Merged?
    public var pr: PullRequest?
    public var actions: [String: Action]?
    public var untrusted: Bool?

    public var hasChanges: Bool { diff.map { $0.files > 0 || $0.insertions > 0 || $0.deletions > 0 } ?? false }
    public var hasConflicts: Bool { conflict?.state == "conflicts" }
    /// What the branch is measured against, in words.
    public var baseName: String { conflict?.against.nonEmpty ?? base?.ref.nonEmpty ?? "base" }
}

public struct PullRequest: Decodable, Equatable, Sendable {
    public struct Checks: Decodable, Equatable, Sendable { public var state: String; public var passed, failed, pending, total: Int }

    public var number: Int
    public var repo: String?
    public var url: String
    public var title: String
    /// "open", "closed" or "merged".
    public var state: String
    public var draft: Bool
    public var headRef: String?
    public var headSha: String?
    public var baseRef: String?
    public var fromFork: Bool?
    public var mergeable: String?
    public var reviewDecision: String?
    public var checks: Checks?
    public var fetchedAt: String?
    /// Why the state may be old. Empty when it is fresh.
    public var stale: String?

    public var stateName: String {
        switch state {
        case "merged": "Merged"
        case "closed": "Closed"
        default: draft ? "Draft" : "Open"
        }
    }

    /// What needs attention first, of an open one.
    public var headline: String? {
        guard state == "open" else { return nil }
        if let failed = checks?.failed, failed > 0 { return "\(failed) failing" }
        if reviewDecision == "changes_requested" { return "Changes requested" }
        if mergeable == "conflicting" { return "Conflicts" }
        if checks?.state == "pending" { return "Checks running" }
        return checks?.state == "success" ? "Checks passed" : nil
    }

    public var needsWork: Bool {
        state == "open" && ((checks?.failed ?? 0) > 0 || reviewDecision == "changes_requested" || mergeable == "conflicting")
    }

    /// Only a web address may be opened: this text comes from outside.
    public var webURL: URL? { URL(string: url).flatMap { $0.scheme == "https" ? $0 : nil } }

    /// Why what is shown may be old.
    public var staleReason: String? { Self.reason(stale: stale) }

    public static func reason(stale: String?) -> String? {
        switch stale ?? "" {
        case "", "not_focused": nil
        case "budget", "rate_limited": "GitHub limits how often it can be asked. This is the last known state."
        case "backoff": "GitHub is not answering. This is the last known state."
        case "unauthenticated": "GitHub is not signed in where the daemon runs. This is the last known state."
        default: "This is the last known state."
        }
    }
}

extension Optional where Wrapped == String {
    public var nonEmpty: String? { flatMap { $0.isEmpty ? nil : $0 } }
}

/// Tells the daemon which task is on screen. None is said with a null.
struct TaskFocus: Encodable, Sendable {
    var taskId: Int64?
    enum CodingKeys: String, CodingKey { case taskId }
    func encode(to encoder: any Encoder) throws {
        var box = encoder.container(keyedBy: CodingKeys.self)
        try box.encode(taskId, forKey: .taskId)
    }
}

/// Git state of the tasks on screen, kept up to date by the daemon's events.
@MainActor
@Observable
public final class GitModel {
    public private(set) var byTask: [Int64: TaskGit] = [:]
    /// Tasks whose pull request is being brought up to date.
    public internal(set) var updatingPR: Set<Int64> = []

    @ObservationIgnored private(set) var client: RPCClient?
    @ObservationIgnored private var tasks: Set<Int64> = []
    @ObservationIgnored private var workspaces: Set<Int64> = []

    struct OfTask: Encodable, Sendable { var taskId: Int64 }

    public init() {}

    /// The task the user looks at, whose branch the daemon then follows closely.
    public var watched: Int64? {
        didSet { if watched != oldValue { focus() } }
    }

    private func focus() {
        guard let client else { return }
        Task { [watched] in try? await client.send("task.gitFocus", TaskFocus(taskId: watched)) }
    }

    public func connected(_ client: RPCClient) {
        self.client = client
        load(tasks)
        read(workspaces)
        if watched != nil { focus() }
    }

    public func disconnected() { client = nil }

    public func forgetDaemon() { (byTask, workspaces) = ([:], []) }

    /// The tasks that windows show.
    public func open(_ tasks: Set<Int64>) {
        let new = tasks.subtracting(self.tasks)
        self.tasks = tasks
        load(new)
    }

    /// The projects in the sidebar, whose tasks all show a few signs of their branch. The daemon answers from what it
    /// knows, and tells later what changes.
    public func list(_ workspaces: Set<Int64>) {
        let new = workspaces.subtracting(self.workspaces)
        self.workspaces = workspaces
        read(new)
    }

    private func read(_ workspaces: Set<Int64>) {
        struct InWorkspace: Encodable, Sendable { var workspaceId: Int64 }
        struct Reply: Decodable, Sendable { var items: [TaskGit]? }
        guard let client else { return }
        for workspace in workspaces {
            Task { [weak self] in
                let reply: Reply? = try? await client.call("task.gitList", InWorkspace(workspaceId: workspace))
                // What an open task's own read or an event said meanwhile is newer.
                for git in reply?.items ?? [] where self?.byTask[git.taskId] == nil || self?.tasks.contains(git.taskId) == false { self?.byTask[git.taskId] = git }
            }
        }
    }

    public func handle(_ n: DaemonNotification) {
        if n.meansRefetch {
            read(workspaces)
            return load(tasks)
        }
        struct Payload: Decodable { var taskId: Int64; var git: TaskGit }
        guard n.topic == "task.git", let p = try? n.decode(Payload.self) else { return }
        byTask[p.taskId] = p.git
    }

    private func load(_ tasks: Set<Int64>) {
        guard let client else { return }
        for task in tasks {
            Task { [weak self] in
                // A task without git answers with an error, and then there is nothing to show.
                let git: TaskGit? = try? await client.call("task.git", OfTask(taskId: task))
                if let git { self?.byTask[task] = git }
            }
        }
    }

    func note(_ git: TaskGit) { byTask[git.taskId] = git }
}
