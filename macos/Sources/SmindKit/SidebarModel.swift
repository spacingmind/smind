import Foundation
import Observation

/// What a task is doing, for its sidebar row. The most urgent of its runs wins.
public enum TaskActivity: Equatable, Sendable {
    case idle
    case running
    case needsYou
}

@MainActor
@Observable
public final class SidebarModel {
    public struct Section: Identifiable, Equatable, Sendable {
        public var workspace: Workspace
        public var nodes: [SidebarNode]
        public var id: Int64 { workspace.id }

        public var spaces: [Space] {
            nodes.compactMap { if case .space(let space) = $0.kind { space } else { nil } }
        }
    }

    public private(set) var sections: [Section] = []
    public private(set) var hasLoaded = false
    public private(set) var error: String?

    /// Tasks kept at the top, across workspaces. Known to this Mac only.
    public private(set) var pinned: [Int64]

    /// Tasks where something happened since the user last looked. Known to this Mac only.
    public private(set) var unread: Set<Int64>
    /// The task the user is looking at, which is therefore never unread. Nil while the app is not in front.
    @ObservationIgnored public var watched: Int64? {
        didSet { if let watched, unread.remove(watched) != nil { memory.set(unread, for: Self.unreadKey) } }
    }

    private var tasksByID: [Int64: TaskItem] = [:]
    private struct LiveRun { var task: Int64; var chat: Int64? }
    /// The live runs, and which of them wait for an answer.
    private var liveRuns: [String: LiveRun] = [:]
    private var waiting: Set<String> = []

    @ObservationIgnored private(set) var client: RPCClient?
    @ObservationIgnored private let memory: Memory
    @ObservationIgnored private var loading: Task<Void, Never>?
    @ObservationIgnored private var reloadAgain = false

    public init(memory: Memory = Memory()) {
        self.memory = memory
        pinned = memory.value(Self.pinnedKey) ?? []
        unread = memory.value(Self.unreadKey) ?? []
    }

    private static let pinnedKey = "pinnedTasks"
    private static let unreadKey = "unreadTasks"

    public func markUnread(_ taskID: Int64) {
        guard unread.insert(taskID).inserted else { return }
        memory.set(unread, for: Self.unreadKey)
    }

    private func noticed(_ taskID: Int64) {
        if taskID != watched { markUnread(taskID) }
    }

    public var pinnedTasks: [TaskItem] { pinned.compactMap { tasksByID[$0] }.filter { $0.archivedAt == nil } }

    public func togglePin(_ task: TaskItem) {
        if let index = pinned.firstIndex(of: task.id) { pinned.remove(at: index) } else { pinned.append(task.id) }
        memory.set(pinned, for: Self.pinnedKey)
    }

    /// Reads what belongs to the daemon this app now talks to.
    public func forgetDaemon() {
        pinned = memory.value(Self.pinnedKey) ?? []
        unread = memory.value(Self.unreadKey) ?? []
        apply(Snapshot(sections: [], tasks: [], running: []))
        hasLoaded = false
    }

    public func workspace(_ id: Int64) -> Workspace? { sections.first { $0.id == id }?.workspace }

    public func spaces(in workspaceID: Int64) -> [Space] { sections.first { $0.id == workspaceID }?.spaces ?? [] }

    public func hasSubtasks(_ task: TaskItem) -> Bool {
        tasksByID.values.contains { $0.parentID == task.id && $0.archivedAt == nil }
    }

    public func subtasks(of task: TaskItem) -> [TaskItem] {
        tasksByID.values.filter { $0.parentID == task.id && $0.archivedAt == nil }.sorted { $0.id < $1.id }
    }

    /// What goes when the space does, but for archived tasks.
    public func tasks(in space: Space) -> [TaskItem] {
        tasksByID.values.filter { $0.spaceID == space.id && $0.archivedAt == nil }.sorted { $0.id < $1.id }
    }

    /// Shows a task this app just made, without waiting for the next read.
    func add(_ task: TaskItem) {
        tasksByID[task.id] = task
        reload()
    }

    public func task(_ id: Int64) -> TaskItem? { tasksByID[id] }

    public func activity(of taskID: Int64) -> TaskActivity {
        var result = TaskActivity.idle
        for (run, live) in liveRuns where live.task == taskID {
            if waiting.contains(run) { return .needsYou }
            result = .running
        }
        return result
    }

    /// Turns that run now, in every task.
    public var runningCount: Int { liveRuns.count }

    /// Chats of the task with a turn under way.
    public func runningChats(of taskID: Int64) -> Set<Int64> {
        Set(liveRuns.values.filter { $0.task == taskID }.compactMap(\.chat))
    }

    public func sections(matching query: String) -> [Section] {
        guard !query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return sections }
        return sections.compactMap { section in
            let nodes = SidebarTree.filter(section.nodes, query: query)
            return nodes.isEmpty ? nil : Section(workspace: section.workspace, nodes: nodes)
        }
    }

    // MARK: - Live updates

    public func connected(_ client: RPCClient) {
        self.client = client
        reload()
    }

    /// Keeps the last known rows on screen while the connection is away.
    public func disconnected() {
        client = nil
        loading?.cancel()
        loading = nil
        reloadAgain = false
    }

    public func handle(_ n: DaemonNotification) {
        if n.meansRefetch {
            reload()
            return
        }
        // These come often and change no row.
        if n.topic == "task.git" || n.topic.hasPrefix("workspace.clone.") { return }
        // A read under way may have seen the state before this event: read once more after it.
        if loading != nil { reloadAgain = true }
        switch n.topic {
        case "run.status":
            guard let p = try? n.decode(RunStatusPayload.self) else { return }
            if p.status == .running {
                liveRuns[p.runId] = LiveRun(task: p.taskId, chat: p.chatId)
            } else {
                if liveRuns.removeValue(forKey: p.runId) != nil { noticed(p.taskId) }
                waiting.remove(p.runId)
                // What a tree spent changes with each finished run.
                if tasksByID.values.contains(where: { $0.budgetUsd != nil }) { reload() }
            }
        case "permission.pending", "question.pending":
            guard let p = try? n.decode(RequestPayload.self) else { return }
            liveRuns[p.runId] = LiveRun(task: p.taskId, chat: p.chatId ?? liveRuns[p.runId]?.chat)
            if waiting.insert(p.runId).inserted { noticed(p.taskId) }
        case "permission.resolved", "question.resolved":
            guard let p = try? n.decode(RequestPayload.self) else { return }
            waiting.remove(p.runId)
        case let topic where topic.hasPrefix("task.") || topic.hasPrefix("space.") || topic.hasPrefix("workspace."):
            reload()
        default: return
        }
    }

    /// Reads everything again. Calls while a read is under way collapse into one more read after it, so a burst of
    /// events costs two reads, and the last state always wins.
    public func reload() {
        guard loading == nil else {
            reloadAgain = true
            return
        }
        guard let client else { return }
        loading = Task { [weak self] in
            var snapshot: Snapshot?
            var failure: (any Error)?
            do { snapshot = try await Snapshot.read(client) } catch { failure = error }
            guard !Task.isCancelled, let self else { return }
            self.loading = nil
            if let snapshot { self.apply(snapshot) }
            if let failure { self.error = failure.localizedDescription }
            if self.reloadAgain {
                self.reloadAgain = false
                self.reload()
            }
        }
    }

    func apply(_ snapshot: Snapshot) {
        sections = snapshot.sections
        tasksByID = Dictionary(snapshot.tasks.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        liveRuns = Dictionary(snapshot.running.map { ($0.id, LiveRun(task: $0.taskID, chat: $0.chatID)) }, uniquingKeysWith: { first, _ in first })
        waiting = Set(snapshot.running.filter { $0.pendingPermission == true }.map(\.id)).union(snapshot.asking)
        let gone = unread.filter { tasksByID[$0] == nil }
        if hasLoaded, !gone.isEmpty {
            unread.subtract(gone)
            memory.set(unread, for: Self.unreadKey)
        }
        hasLoaded = true
        error = nil
    }

    struct Snapshot: Sendable {
        var sections: [Section]
        var tasks: [TaskItem]
        var running: [RunSummary]
        /// Runs that wait for an answer to a question.
        var asking: Set<String> = []

        static func read(_ client: RPCClient) async throws -> Snapshot {
            struct InWorkspace: Encodable, Sendable { var workspaceId: Int64 }
            struct ByStatus: Encodable, Sendable { var status: String }

            let workspaces = try await client.list("workspace.list", NoParams(), of: Workspace.self)
            var sections: [Section] = []
            var tasks: [TaskItem] = []
            for workspace in workspaces {
                let here = InWorkspace(workspaceId: workspace.id)
                async let spaces = client.list("space.list", here, of: Space.self)
                async let rows = client.list("task.list", here, of: TaskItem.self)
                let (s, t) = try await (spaces, rows)
                sections.append(Section(workspace: workspace, nodes: SidebarTree.build(spaces: s, tasks: t)))
                tasks += t
            }
            let running = try await client.list("run.list", ByStatus(status: "running"), of: RunSummary.self)
            // Older daemons have no questions.
            struct Questions: Decodable, Sendable { struct Entry: Decodable, Sendable { var runId: String }; var questions: [Entry]? }
            let asking: Questions? = try? await client.call("run.pendingQuestions", NoParams())
            return Snapshot(
                sections: sections, tasks: tasks, running: running, asking: Set((asking?.questions ?? []).map(\.runId))
            )
        }
    }
}
