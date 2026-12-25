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
    /// The tasks the user is looking at, which are therefore never unread. None while the app is not in front.
    @ObservationIgnored public var watched: Set<Int64> = [] {
        didSet {
            guard !unread.isDisjoint(with: watched) else { return }
            unread.subtract(watched)
            memory.set(unread, for: Self.unreadKey)
        }
    }

    /// What the user chose to see. Known to this Mac only.
    public var filter: SidebarFilter { didSet { if filter != oldValue { memory.set(filter, for: Self.filterKey) } } }
    /// Rows that the user closed.
    var folded: Set<String>
    /// How the daemon names this app among its clients.
    var principal: String?
    /// How the last turn of each task ended.
    private(set) var lastStatus: [Int64: RunStatus] = [:]

    private var tasksByID: [Int64: TaskItem] = [:]
    private struct LiveRun { var task: Int64; var chat: Int64? }
    private var liveRuns: [String: LiveRun] = [:]

    /// A turn that waits for the user.
    public struct WaitingRun: Identifiable, Equatable, Sendable {
        public var id: String
        public var taskID: Int64
        public var chatID: Int64?
        /// The agent asked a question, rather than for a permission.
        public var isQuestion: Bool
        /// Its requests. A read of the whole state only says that there is one, which counts as "".
        var requests: Set<String> = []
    }
    /// The turns that wait for the user, the newest request last.
    public private(set) var waiting: [WaitingRun] = []

    /// Something the user may want to hear of.
    public enum News: Equatable, Sendable {
        case waits(WaitingRun)
        case failed(run: String, task: Int64, chat: Int64)
    }
    @ObservationIgnored public var onNews: (News) -> Void = { _ in }

    @ObservationIgnored private(set) var client: RPCClient?
    @ObservationIgnored let memory: Memory
    @ObservationIgnored private var loading: Task<Void, Never>?
    @ObservationIgnored private var reloadAgain = false
    @ObservationIgnored private var hasReconnected = false

    public init(memory: Memory = Memory()) {
        self.memory = memory
        pinned = memory.value(Self.pinnedKey) ?? []
        unread = memory.value(Self.unreadKey) ?? []
        filter = memory.value(Self.filterKey) ?? SidebarFilter()
        folded = memory.value(Self.foldedKey) ?? []
    }

    static let foldedKey = "foldedRows"
    private static let filterKey = "sidebarFilter"

    /// Tells this app from other clients of the daemon. It is a label and opens nothing.
    public var clientID: String {
        if let known: String = memory.value("clientID") { return known }
        let new = UUID().uuidString
        memory.set(new, for: "clientID")
        return new
    }

    private static let pinnedKey = "pinnedTasks"
    private static let unreadKey = "unreadTasks"

    public func markUnread(_ taskID: Int64) {
        guard unread.insert(taskID).inserted else { return }
        memory.set(unread, for: Self.unreadKey)
    }

    private func noticed(_ taskID: Int64) {
        if !watched.contains(taskID) { markUnread(taskID) }
    }

    /// Every task the sidebar lists, from top to bottom.
    public var order: [TaskItem] {
        func flat(_ nodes: [SidebarNode]) -> [TaskItem] { nodes.flatMap { ($0.task.map { [$0] } ?? []) + flat($0.children ?? []) } }
        let pinned = pinnedTasks
        return pinned + sections.flatMap { flat($0.nodes) }.filter { task in !pinned.contains { $0.id == task.id } }
    }

    public var pinnedTasks: [TaskItem] { pinned.compactMap { tasksByID[$0] }.filter { $0.archivedAt == nil } }

    public func togglePin(_ task: TaskItem) {
        if let index = pinned.firstIndex(of: task.id) { pinned.remove(at: index) } else { pinned.append(task.id) }
        memory.set(pinned, for: Self.pinnedKey)
    }

    /// Reads what belongs to the daemon this app now talks to.
    public func forgetDaemon() {
        hasLoaded = false
        pinned = memory.value(Self.pinnedKey) ?? []
        unread = memory.value(Self.unreadKey) ?? []
        filter = memory.value(Self.filterKey) ?? SidebarFilter()
        folded = memory.value(Self.foldedKey) ?? []
        (principal, lastStatus) = (nil, [:])
        apply(Snapshot(sections: [], tasks: [], running: []))
        waiting = []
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

    /// Waits for a task that this app may not know yet: it has just opened, or the task was just made. False when it is
    /// not there, nil when the daemon did not say in time.
    public func find(_ id: Int64, patience: Duration = .seconds(15)) async -> Bool? {
        if tasksByID[id] != nil { return true }
        let end = ContinuousClock.now + patience
        var hasAsked = false
        while ContinuousClock.now < end {
            if client != nil, !hasAsked {
                hasAsked = true
                reload()
            }
            if tasksByID[id] != nil { return true }
            if hasAsked, hasLoaded, loading == nil { return false }
            try? await Task.sleep(for: .milliseconds(50))
        }
        return nil
    }

    public func activity(of taskID: Int64) -> TaskActivity {
        var result = TaskActivity.idle
        for (run, live) in liveRuns where live.task == taskID {
            if waiting.contains(where: { $0.id == run }) { return .needsYou }
            result = .running
        }
        return result
    }

    /// Of the task's newest turn, as far as it is known.
    public func latestStatus(of taskID: Int64) -> RunStatus? { activity(of: taskID) == .idle ? lastStatus[taskID] : .running }

    /// Turns that run now, in every task.
    public var runningCount: Int { liveRuns.count }

    /// A turn runs in one of the workspace's tasks.
    public var busyWorkspaces: Set<Int64> { Set(liveRuns.values.compactMap { task($0.task)?.workspaceID }) }
    public func isBusy(workspace id: Int64) -> Bool { liveRuns.values.contains { task($0.task)?.workspaceID == id } }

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
        hasReconnected = true
        reload()
        readRuns()
        Task { [weak self, clientID] in
            struct Params: Encodable, Sendable { var clientId: String }
            struct Reply: Decodable, Sendable { var principal: String? }
            let reply: Reply? = try? await client.call("client.whoami", Params(clientId: clientID))
            if let reply { self?.principal = reply.principal }
        }
    }

    /// Events tell of turns that end from now on. This is for the ones before.
    private func readRuns() {
        guard let client else { return }
        Task { [weak self] in
            guard let runs = try? await client.list("run.list", NoParams(), of: RunSummary.self), let self, client === self.client else { return }
            let last = Dictionary(runs.map { ($0.taskID, $0) }) { $0.startedAt > $1.startedAt ? $0 : $1 }
            self.lastStatus = last.mapValues(\.status)
        }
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
            readRuns()
            return
        }
        // These come often and change no row.
        if n.topic == "task.git" || n.topic.hasPrefix("workspace.clone.") { return }
        // A read under way may have seen the state before this event: read once more after it.
        if loading != nil { reloadAgain = true }
        switch n.topic {
        case "run.status":
            guard let p = try? n.decode(RunStatusPayload.self) else { return }
            lastStatus[p.taskId] = p.status
            if p.status == .running {
                liveRuns[p.runId] = LiveRun(task: p.taskId, chat: p.chatId)
            } else {
                if liveRuns.removeValue(forKey: p.runId) != nil { noticed(p.taskId) }
                waiting.removeAll { $0.id == p.runId }
                if p.status == .error { onNews(.failed(run: p.runId, task: p.taskId, chat: p.chatId)) }
                // What a tree spent changes with each finished run.
                if tasksByID.values.contains(where: { $0.budgetUsd != nil }) { reload() }
            }
        case "permission.pending", "question.pending":
            guard let p = try? n.decode(RequestPayload.self) else { return }
            liveRuns[p.runId] = LiveRun(task: p.taskId, chat: p.chatId ?? liveRuns[p.runId]?.chat)
            waits(p, isQuestion: n.topic == "question.pending")
        case "permission.resolved", "question.resolved":
            guard let p = try? n.decode(RequestPayload.self), let index = waiting.firstIndex(where: { $0.id == p.runId }) else { return }
            waiting[index].requests.remove(p.requestId ?? "")
            // Which request that one stood for is not known, so another one may still be open.
            let wasUnknown = waiting[index].requests.remove("") != nil
            if waiting[index].requests.isEmpty { waiting.remove(at: index) }
            if wasUnknown { reload() }
        case let topic where topic.hasPrefix("task.") || topic.hasPrefix("space.") || topic.hasPrefix("workspace."):
            reload()
        default: return
        }
    }

    private func waits(_ p: RequestPayload, isQuestion: Bool) {
        let request = p.requestId ?? ""
        if let index = waiting.firstIndex(where: { $0.id == p.runId }) {
            waiting[index].requests.insert(request)
            return
        }
        let run = WaitingRun(id: p.runId, taskID: p.taskId, chatID: liveRuns[p.runId]?.chat, isQuestion: isQuestion, requests: [request])
        waiting.append(run)
        noticed(p.taskId)
        onNews(.waits(run))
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
        // Events during the read are newer than it. The next read, which follows at once, has them.
        if !reloadAgain { resync(snapshot) }
        let gone = unread.filter { tasksByID[$0] == nil }
        if hasLoaded, !gone.isEmpty {
            unread.subtract(gone)
            memory.set(unread, for: Self.unreadKey)
        }
        hasLoaded = true
        error = nil
    }

    private func resync(_ snapshot: Snapshot) {
        let known = Dictionary(waiting.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        let order = waiting.map(\.id)
        waiting = snapshot.running.filter { $0.pendingPermission == true || snapshot.asking.contains($0.id) }.map { run in
            var entry = known[run.id] ?? WaitingRun(id: run.id, taskID: run.taskID, chatID: run.chatID, isQuestion: snapshot.asking.contains(run.id))
            // The requests may be others than before the connection was lost.
            if hasReconnected || entry.requests.isEmpty { entry.requests = [""] }
            return entry
        }
        .sorted { (order.firstIndex(of: $0.id) ?? .max) < (order.firstIndex(of: $1.id) ?? .max) }
        hasReconnected = false
        // A request from while the connection was away. What the app finds when it opens is no news.
        guard hasLoaded else { return }
        for run in waiting where known[run.id] == nil {
            noticed(run.taskID)
            onNews(.waits(run))
        }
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
