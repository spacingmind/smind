import Foundation
import Observation

/// A task and all below it, as the daemon reports them, parents before their children.
public struct TaskTree: Decodable, Equatable, Sendable {
    public struct Totals: Decodable, Equatable, Sendable {
        // Nil means that the agent did not report it, never zero.
        public var runs: Int?
        public var inputTokens: Int?
        public var outputTokens: Int?
        public var costUsd: Double?

        /// "12K tokens", or nil when nothing was reported.
        public var text: String? {
            guard runs ?? 0 > 0, inputTokens != nil || outputTokens != nil else { return nil }
            return "\(((inputTokens ?? 0) + (outputTokens ?? 0)).compact) tokens"
        }
    }
    public struct Counts: Decodable, Equatable, Sendable {
        public var running, waitingPermission, failed, done, idle: Int?

        /// What is worth saying about the tasks below, or nil.
        public var text: String? {
            [(running, "running"), (waitingPermission, "need you"), (failed, "failed"), (done, "done")]
                .compactMap { count, word in count.flatMap { $0 > 0 ? "\($0) \(word)" : nil } }.joined(separator: " · ").nonEmptyText
        }
    }
    public struct LastRun: Decodable, Equatable, Sendable {
        public var state: String
        public var runningRunIds: [String]?
        public var pendingPermissions: Int?
        public var pendingQuestions: Int?
        public var disposition: String?
        public var failureKind: String?
        public var window: String?
        public var resetAt: Date?
    }

    public struct Node: Decodable, Equatable, Sendable {
        public var id: Int64
        public var parentId: Int64?
        public var title: String
        public var depth: Int
        public var tier: String?
        /// A task on another computer. It can only be looked at, and its id means nothing here.
        public var remote: Bool?
        public var host: String?
        public var globalId: String?
        public var stalled: Bool?
        public var stalledSince: Date?
        public var run: LastRun
        public var counts: Counts
        public var usage: Usage
        public struct Usage: Decodable, Equatable, Sendable { public var own, subtree: Totals }

        public var isRemote: Bool { remote == true || id < 0 }
        public var key: String { isRemote ? "remote \(globalId ?? String(id))" : "\(id)" }
        public var name: String { title.isEmpty ? "Task \(id)" : title }
        public var isRateLimited: Bool { run.state == "error" && run.failureKind == "rate_limited" }
        public var needsYou: Bool { ["waiting_permission", "waiting_question"].contains(run.state) }

        public var state: String {
            switch run.state {
            case "waiting_permission": "Needs a permission"
            case "waiting_question": "Has a question"
            case "error": isRateLimited ? "At its limit" : "Failed"
            case "done": run.disposition == "needs-continue" ? "Stopped at a limit" : "Done"
            case "running": "Running"
            case "stopped": "Stopped"
            default: "Idle"
            }
        }

        public var tone: InboxItem.Tone {
            switch run.state {
            case "waiting_permission", "waiting_question": .warning
            case "error": .bad
            case "running": .good
            default: run.disposition == "needs-continue" ? .warning : .calm
            }
        }

        /// Why nothing goes on, or nil.
        public func trouble(at now: Date) -> String? {
            if isRateLimited {
                return "At its limit" + (run.resetAt.map { $0 > now ? " until \($0.formatted(date: .omitted, time: .shortened))" : "" } ?? "")
            }
            guard stalled == true, let since = stalledSince else { return nil }
            return "No run for \(max(0, Int(now.timeIntervalSince(since) / 60))) min"
        }
    }

    public var nodes: [Node]
    public var truncated: Bool?
    public var relations: [Relation]?

    public func children(of id: Int64) -> [Node] { nodes.filter { $0.parentId == id } }

    /// "2 Running · 1 Done" for all below the first one.
    public var childSummary: String? {
        var order: [String] = [], counts: [String: Int] = [:]
        for node in nodes.dropFirst() {
            if counts[node.state] == nil { order.append(node.state) }
            counts[node.state, default: 0] += 1
        }
        guard !order.isEmpty else { return nil }
        return order.map { "\(counts[$0] ?? 0) \($0.lowercased())" }.joined(separator: " · ") + (truncated == true ? " · partial" : "")
    }
}

/// How one task belongs with another.
public struct Relation: Decodable, Equatable, Sendable {
    public var type: String
    public var direction: String?
    /// Where it starts, in a tree.
    public var fromTaskId: Int64?
    private var taskId: Int64?
    private var toTaskId: Int64?
    private var taskTitle: String?
    private var targetTitle: String?
    private var archived: Bool?
    private var targetArchived: Bool?
    public var state: String?
    public var commitSha: String?
    public var validationId: Int64?
    public var issueNumber: Int?
    public var prNumber: Int?
    public var hostAlias: String?

    public var taskID: Int64? { taskId ?? toTaskId }
    public var isArchived: Bool { (archived ?? targetArchived) == true }
    public var title: String { (taskTitle ?? targetTitle).nonEmpty ?? taskID.map { "Task \($0)" } ?? "Task" }
    /// It can be opened here.
    public var opens: Int64? { type == "remote" || isArchived ? nil : taskID.flatMap { $0 > 0 ? $0 : nil } }
    public var commit: String? { commitSha.nonEmpty.map { String($0.prefix(7)) } }

    public var label: String {
        let isIncoming = direction == "incoming"
        return switch type {
        case "handoff": isIncoming ? "Handoff from" : "Handoff to"
        case "validates": isIncoming ? "Validated by" : "Validates"
        case "continues": isIncoming ? "Continued by" : "Continues"
        case "same-issue": issueNumber.map { "Same issue #\($0)" } ?? "Same issue"
        case "same-pr": prNumber.map { "Same PR #\($0)" } ?? "Same PR"
        case "remote": "On another computer"
        default: type.prefix(1).uppercased() + type.dropFirst().replacingOccurrences(of: "-", with: " ")
        }
    }

    public static func tone(_ state: String?) -> InboxItem.Tone {
        switch state?.lowercased() {
        case "accepted", "pass", "done", "merged", "delivered": .good
        case "rejected", "fail", "blocked", "error": .bad
        case "running", "pending", "open", "active", "reopen_request", "dependency_request": .warning
        default: .calm
        }
    }
}

public struct RelationGroup: Identifiable, Equatable, Sendable {
    public var name: String
    /// What wants a look first, then the rest, then what is done.
    public var active: [Relation]
    public var archived: [Relation]
    public var issues: [Int] = []
    public var id: String { name }
    public var wantsALook: Bool { active.contains { [.bad, .warning].contains(Relation.tone($0.state)) } }

    /// "4 pass · 1 fail", or how many there are.
    public var summary: String {
        if active.isEmpty, issues.isEmpty { return "\(archived.count) archived" }
        var order: [String] = [], counts: [String: Int] = [:]
        for state in active.compactMap({ $0.state.nonEmpty?.lowercased() }) {
            if counts[state] == nil { order.append(state) }
            counts[state, default: 0] += 1
        }
        guard !order.isEmpty else { return String(active.count + issues.count) }
        return order.prefix(2).map { "\(counts[$0] ?? 0) \($0)" }.joined(separator: " · ") + (order.count > 2 ? " · …" : "")
    }

    static func all(_ relations: [Relation], issues: [Int]) -> [RelationGroup] {
        let names: KeyValuePairs = [
            "validates": "Validations", "same-issue": "Same Issue", "handoff": "Handoff", "continues": "Continues", "same-pr": "Issues and PRs", "remote": "Remote",
        ]
        let rank: [InboxItem.Tone: Int] = [.bad: 0, .warning: 0, .calm: 1, .good: 2]
        let known = Set(names.map(\.key))
        let groups = names.map { type, name in
            let own = relations.filter { $0.type == type }
            let active = own.filter { !$0.isArchived }.enumerated().sorted {
                (rank[Relation.tone($0.element.state)] ?? 1, $0.offset) < (rank[Relation.tone($1.element.state)] ?? 1, $1.offset)
            }.map(\.element)
            return RelationGroup(name: name, active: active, archived: own.filter(\.isArchived), issues: type == "same-pr" ? issues : [])
        } + [RelationGroup(name: "Other", active: relations.filter { !known.contains($0.type) }, archived: [])]
        func place(_ group: RelationGroup) -> Int { group.wantsALook ? 0 : group.active.isEmpty && group.issues.isEmpty ? 2 : 1 }
        return groups.filter { !($0.active.isEmpty && $0.archived.isEmpty && $0.issues.isEmpty) }
            .enumerated().sorted { (place($0.element), $0.offset) < (place($1.element), $1.offset) }.map(\.element)
    }
}

/// One check of a task's commit against its contract by another agent.
public struct Validation: Decodable, Identifiable, Equatable, Sendable {
    public struct Verdict: Decodable, Equatable, Sendable { public var status: String?; public var blockedReason: String?; public var summary: String? }
    public var id: Int64
    public var taskId: Int64
    public var contractVersion: Int?
    public var commitSha: String
    public var validatorTaskId: Int64?
    public var validatorProfile: String?
    public var status: String
    public var verdict: Verdict?
    public var mergeReady: Bool?
    public var stale: Bool?
    public var notReadyReason: String?
    public var evidenceDir: String?
    public var createdAt: Date?
    public var finishedAt: Date?

    public var commit: String { String(commitSha.prefix(7)) }
    public var label: String { ["pass": "Passed", "fail": "Failed", "blocked": "Blocked", "running": "Running"][status] ?? status }
    public var tone: InboxItem.Tone { status == "pass" ? .good : status == "fail" ? .bad : status == "blocked" ? .warning : .calm }

    /// The branch has moved on since.
    public func isBehind(_ head: String?) -> Bool {
        guard let head = head.nonEmpty else { return stale == true }
        return stale == true || !(head.hasPrefix(commit) || commitSha.hasPrefix(head))
    }
}

/// What the tasks below work on together.
public struct TreeOverview: Decodable, Equatable, Sendable {
    public struct Stream: Decodable, Equatable, Sendable { public var authorTaskId: Int64; public var authorTitle: String?; public var lastBody: String? }
    public var total, done, running, blocked, failed: Int?
    public var workstreams: [Stream]?
}

extension RunUsage {
    /// How full the model's context is, from 0 to 1.
    public var contextShare: Double? {
        guard let used = contextUsed, let size = contextSize, used >= 0, size > 0 else { return nil }
        return min(1, Double(used) / Double(size))
    }
}

extension Int {
    /// "1.2K"
    public var compact: String { formatted(.number.notation(.compactName)) }
}

private extension String {
    var nonEmptyText: String? { isEmpty ? nil : self }
}

/// The tasks around the open one: what is below it, what it belongs with, and how it was checked.
@MainActor
@Observable
public final class TaskFamily: DaemonModel {
    public private(set) var taskID: Int64?
    public private(set) var tree: TaskTree?
    /// The last run of each task in the tree.
    public private(set) var runs: [Int64: RunSummary] = [:]
    public private(set) var overview: TreeOverview?
    /// The newest first.
    public private(set) var validations: [Validation] = []
    public private(set) var groups: [RelationGroup] = []
    public private(set) var error: String?
    /// Read before the connection was lost.
    public private(set) var isStale = false

    @ObservationIgnored private var client: RPCClient?
    @ObservationIgnored private var loading: Task<Void, Never>?

    public init() {}

    public var node: TaskTree.Node? { tree?.nodes.first }
    public var children: [TaskTree.Node] { taskID.flatMap { tree?.children(of: $0) } ?? [] }

    public func open(taskID: Int64?) {
        guard taskID != self.taskID else { return }
        self.taskID = taskID
        clear()
        reload(after: .zero)
    }

    private func clear() { (tree, runs, overview, validations, groups, error, isStale) = (nil, [:], nil, [], [], nil, false) }

    public func connected(_ client: RPCClient) {
        self.client = client
        reload(after: .zero)
    }

    public func disconnected() {
        client = nil
        loading?.cancel()
        loading = nil
        isStale = tree != nil
    }

    public func forgetDaemon() { clear() }

    static let topics: Set<String> = [
        "task.created", "task.updated", "task.archived", "task.deleted", "task.git", "run.status",
        "permission.pending", "permission.resolved", "question.pending", "question.resolved", "validation.updated",
    ]

    public func handle(_ n: DaemonNotification) {
        if n.meansRefetch { return reload(after: .milliseconds(150)) }
        guard Self.topics.contains(n.topic), let taskID else { return }
        struct About: Decodable { var taskId: Int64?; var id: Int64?; var parentTaskId: Int64? }
        // Only what is in this tree, or may just have joined it.
        if let about = try? n.decode(About.self), let task = about.taskId ?? about.id, task != taskID, !(tree?.nodes.contains { $0.id == task } ?? false) {
            guard let parent = about.parentTaskId, parent == taskID || tree?.nodes.contains(where: { $0.id == parent }) == true else { return }
        }
        reload(after: .milliseconds(150))
    }

    public func refresh() { reload(after: .zero) }

    private func reload(after delay: Duration) {
        loading?.cancel()
        guard client != nil, taskID != nil else { return }
        loading = Task { [weak self] in
            if delay > .zero { try? await Task.sleep(for: delay) }
            guard !Task.isCancelled else { return }
            await self?.load()
        }
    }

    private struct OfTask: Encodable, Sendable { var taskId: Int64 }
    private struct ByID: Encodable, Sendable { var id: Int64 }
    private struct OfTasks: Encodable, Sendable { var taskIds: [Int64] }
    /// The most tasks that the daemon takes in one `run.list`.
    nonisolated static let runListChunk = 500

    private func load() async {
        guard let client, let task = taskID else { return }
        struct Details: Decodable, Sendable { var relations: [Relation]?; var issueNumbers: [Int]? }
        async let tree: TaskTree = client.call("task.tree", OfTask(taskId: task))
        async let details: Details? = try? client.call("task.get", ByID(id: task))
        async let validations: [Validation]? = try? client.list("validation.list", OfTask(taskId: task))
        async let overview: TreeOverview? = try? client.call("tree.overview", OfTask(taskId: task))
        do {
            let new = try await tree
            let ids = new.nodes.filter { !$0.isRemote }.map(\.id)
            var runs: [RunSummary] = []
            for start in stride(from: 0, to: ids.count, by: Self.runListChunk) {
                let chunk = Array(ids[start..<min(start + Self.runListChunk, ids.count)])
                if let part: [RunSummary] = try? await client.list("run.list", OfTasks(taskIds: chunk)) { runs += part }
            }
            guard !Task.isCancelled, task == taskID else { return }
            self.tree = new
            self.runs = Dictionary(grouping: runs, by: \.taskID).compactMapValues { runs in
                runs.max { ($0.status == .running ? 1 : 0, $0.startedAt) < ($1.status == .running ? 1 : 0, $1.startedAt) }
            }
            (error, isStale) = (nil, false)
        } catch {
            guard !Task.isCancelled, task == taskID else { return }
            self.error = error.localizedDescription
        }
        let (found, checks, board) = await (details, validations, overview)
        guard !Task.isCancelled, task == taskID else { return }
        if let found { groups = RelationGroup.all(found.relations ?? [], issues: found.issueNumbers ?? []) }
        if let checks { self.validations = checks.sorted { $0.id > $1.id } }
        self.overview = board
    }

    public func stop(_ run: RunSummary) async throws {
        struct Params: Encodable, Sendable { var runId: String }
        guard let client else { throw ConnectionClosedError(reason: "Not connected to the daemon.") }
        try await client.send("run.stop", Params(runId: run.id))
    }
}
