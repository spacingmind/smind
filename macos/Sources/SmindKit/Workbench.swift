import Foundation
import Observation

/// Something open in a task's work area.
public struct PaneTab: Codable, Equatable, Identifiable, Sendable {
    public enum Kind: String, Codable, Sendable { case chat, terminal, file, diff, plugin }

    public var kind: Kind
    /// The chat's or shell's id, or the file's path in the worktree.
    public var value: String

    public init(_ kind: Kind, _ value: String) {
        self.kind = kind
        self.value = value
    }

    public static func chat(_ id: Int64) -> PaneTab { PaneTab(.chat, String(id)) }
    public var id: String { "\(kind.rawValue):\(value)" }
    public var chatID: Int64? { kind == .chat ? Int64(value) : nil }
}

/// A group of tabs, of which one shows.
public struct Pane: Codable, Equatable, Identifiable, Sendable {
    public var id: Int
    public var tabs: [PaneTab] = []
    public var active: String?

    public var activeTab: PaneTab? { tabs.first { $0.id == active } }

    mutating func remove(_ id: String) {
        guard let index = tabs.firstIndex(where: { $0.id == id }) else { return }
        tabs.remove(at: index)
        if active == id { active = (tabs.indices.contains(index) ? tabs[index] : tabs.last)?.id }
    }
}

public struct Split: Codable, Equatable, Sendable {
    public var id: Int
    /// Stacked, rather than side by side.
    public var isStacked: Bool
    public var children: [LayoutNode]
    /// Shares of the room, which add up to one.
    public var sizes: [Double]
}

public indirect enum LayoutNode: Codable, Equatable, Identifiable, Sendable {
    case pane(Pane)
    case split(Split)

    public var id: Int {
        switch self {
        case .pane(let pane): pane.id
        case .split(let split): split.id
        }
    }

    var panes: [Pane] {
        switch self {
        case .pane(let pane): [pane]
        case .split(let split): split.children.flatMap(\.panes)
        }
    }

    var depth: Int {
        switch self {
        case .pane: 0
        case .split(let split): 1 + (split.children.map(\.depth).max() ?? 0)
        }
    }

    /// Rebuilds the tree with each pane changed by `change`. A pane it returns nil for leaves, and a split with one
    /// child left becomes that child.
    func map(_ change: (Pane) -> LayoutNode?) -> LayoutNode? {
        switch self {
        case .pane(let pane): return change(pane)
        case .split(var split):
            let kept = zip(split.children, split.sizes).compactMap { child, size in child.map(change).map { ($0, size) } }
            if kept.count < 2 { return kept.first?.0 }
            split.children = kept.map(\.0)
            split.sizes = Self.shares(kept.map(\.1))
            return .split(split)
        }
    }

    static let smallestShare = 0.1

    static func shares(_ sizes: [Double]) -> [Double] {
        let sane = sizes.map { $0.isFinite ? max($0, smallestShare) : smallestShare }
        let sum = sane.reduce(0, +)
        return sane.map { $0 / sum }
    }
}

/// The panes of one task. The main pane holds its chats and never leaves.
public struct TaskLayout: Codable, Equatable, Sendable {
    public enum Edge: Sendable, CaseIterable { case left, right, top, bottom }

    public static let mainPane = 0
    static let mostSplits = 5

    public private(set) var root: LayoutNode = .pane(Pane(id: mainPane))
    public private(set) var focused = mainPane
    private var nextID = 1

    public init() {}

    public var panes: [Pane] { root.panes }
    public var tabs: [PaneTab] { panes.flatMap(\.tabs) }
    public var main: Pane { panes.first { $0.id == Self.mainPane } ?? Pane(id: Self.mainPane) }
    public var focusedPane: Pane { panes.first { $0.id == focused } ?? main }

    public func pane(of tab: String) -> Pane? { panes.first { $0.tabs.contains { $0.id == tab } } }

    private mutating func edit(_ id: Int, _ change: (inout Pane) -> Void) {
        root = root.map { pane in
            guard pane.id == id else { return .pane(pane) }
            var pane = pane
            change(&pane)
            return .pane(pane)
        } ?? root
    }

    public mutating func focus(_ pane: Int) { if panes.contains(where: { $0.id == pane }) { focused = pane } }

    /// Shows a tab where it is, or adds it to a pane.
    public mutating func open(_ tab: PaneTab, in pane: Int? = nil, quietly: Bool = false) {
        if let place = self.pane(of: tab.id) {
            guard !quietly else { return }
            edit(place.id) { $0.active = tab.id }
            focused = place.id
            return
        }
        let id = tab.kind == .chat ? Self.mainPane : panes.first { $0.id == pane }?.id ?? focused
        edit(id) { pane in
            let index = pane.tabs.firstIndex { $0.id == pane.active }.map { $0 + 1 } ?? pane.tabs.count
            pane.tabs.insert(tab, at: index)
            if !quietly || pane.active == nil { pane.active = tab.id }
        }
        if !quietly { focused = id }
    }

    /// Adds a tab in a pane of its own beside another one. False when the panes would get too small.
    @discardableResult
    public mutating func open(_ tab: PaneTab, beside pane: Int, at edge: Edge) -> Bool {
        guard panes.contains(where: { $0.id == pane }), tab.kind != .chat else { return false }
        // A pane that holds only this tab has nothing to be split from.
        if self.pane(of: tab.id).map({ $0.id == pane && $0.tabs.count == 1 && pane != Self.mainPane }) == true { return false }
        var next = self
        if next.pane(of: tab.id) != nil { next.take(tab.id) }
        guard next.panes.contains(where: { $0.id == pane }) else { return false }
        let new = Pane(id: next.nextID, tabs: [tab], active: tab.id)
        let splitID = next.nextID + 1
        next.nextID += 2
        let isStacked = edge == .top || edge == .bottom
        let isFirst = edge == .left || edge == .top
        next.root = Self.insert(new, beside: pane, isStacked, isFirst, splitID, into: next.root)
        guard next.root.depth <= Self.mostSplits else { return false }
        next.focused = new.id
        self = next
        return true
    }

    private static func insert(_ new: Pane, beside id: Int, _ isStacked: Bool, _ isFirst: Bool, _ splitID: Int, into node: LayoutNode) -> LayoutNode {
        switch node {
        case .pane(let pane):
            guard pane.id == id else { return node }
            return .split(Split(id: splitID, isStacked: isStacked, children: isFirst ? [.pane(new), node] : [node, .pane(new)], sizes: isStacked ? isFirst ? [0.35, 0.65] : [0.65, 0.35] : [0.5, 0.5]))
        case .split(var split):
            if split.isStacked == isStacked, let index = split.children.firstIndex(where: { if case .pane(let pane) = $0 { pane.id == id } else { false } }), split.sizes.indices.contains(index) {
                // Takes half of its neighbour's room and joins the row.
                split.sizes[index] /= 2
                split.children.insert(.pane(new), at: isFirst ? index : index + 1)
                split.sizes.insert(split.sizes[index], at: index)
                split.sizes = LayoutNode.shares(split.sizes)
            } else {
                split.children = split.children.map { insert(new, beside: id, isStacked, isFirst, splitID, into: $0) }
            }
            return .split(split)
        }
    }

    public mutating func activate(_ tab: String) {
        guard let pane = pane(of: tab) else { return }
        edit(pane.id) { $0.active = tab }
        focused = pane.id
    }

    /// Moves a tab before another one, or to the end of a pane. Chats stay in the main pane.
    public mutating func move(_ id: String, to pane: Int, before other: String? = nil) {
        guard id != other, let tab = tabs.first(where: { $0.id == id }), tab.kind != .chat || pane == Self.mainPane,
              panes.contains(where: { $0.id == pane }) else { return }
        // Added first, so that the pane it comes from may be the one it goes to.
        edit(pane) { target in
            target.remove(id)
            target.tabs.insert(tab, at: other.flatMap { other in target.tabs.firstIndex { $0.id == other } } ?? target.tabs.count)
            target.active = id
        }
        root = root.map { found in
            guard found.id != pane else { return .pane(found) }
            var found = found
            let had = !found.tabs.isEmpty
            found.remove(id)
            return found.tabs.isEmpty && had && found.id != Self.mainPane ? nil : .pane(found)
        } ?? root
        focused = pane
    }

    public mutating func close(_ id: String) { take(id) }

    public mutating func close(where isGone: (PaneTab) -> Bool) { for tab in tabs where isGone(tab) { take(tab.id) } }

    private mutating func take(_ id: String) {
        root = root.map { pane in
            guard pane.tabs.contains(where: { $0.id == id }) else { return .pane(pane) }
            var pane = pane
            pane.remove(id)
            return pane.tabs.isEmpty && pane.id != Self.mainPane ? nil : .pane(pane)
        } ?? root
        if !panes.contains(where: { $0.id == focused }) { focused = Self.mainPane }
    }

    public mutating func replace(_ id: String, with tab: PaneTab) {
        guard let pane = pane(of: id) else { return }
        edit(pane.id) { pane in
            guard let index = pane.tabs.firstIndex(where: { $0.id == id }) else { return }
            pane.tabs[index] = tab
            if pane.active == id { pane.active = tab.id }
        }
    }

    public mutating func resize(_ split: Int, to sizes: [Double]) {
        func change(_ node: LayoutNode) -> LayoutNode {
            guard case .split(var found) = node else { return node }
            if found.id == split, sizes.count == found.children.count { found.sizes = LayoutNode.shares(sizes) }
            found.children = found.children.map(change)
            return .split(found)
        }
        root = change(root)
    }

    private struct Box { var x = 0.0, y = 0.0, width = 1.0, height = 1.0 }

    private static func places(_ node: LayoutNode, in box: Box) -> [(id: Int, box: Box)] {
        switch node {
        case .pane(let pane): return [(pane.id, box)]
        case .split(let split):
            var at = split.isStacked ? box.y : box.x
            return zip(split.children, split.sizes).flatMap { child, size in
                var room = box
                if split.isStacked { (room.y, room.height) = (at, box.height * size) } else { (room.x, room.width) = (at, box.width * size) }
                at += split.isStacked ? room.height : room.width
                return places(child, in: room)
            }
        }
    }

    /// The pane that touches the focused one on that side, across from its middle.
    public func pane(toward edge: Edge) -> Int? {
        let all = Self.places(root, in: Box())
        guard let from = all.first(where: { $0.id == focused })?.box else { return nil }
        let (x, y) = (from.x + from.width / 2, from.y + from.height / 2), slack = 1e-6
        return all.filter { _, box in
            switch edge {
            case .left: abs(box.x + box.width - from.x) < slack
            case .right: abs(box.x - from.x - from.width) < slack
            case .top: abs(box.y + box.height - from.y) < slack
            case .bottom: abs(box.y - from.y - from.height) < slack
            }
        }.min { a, b in
            func off(_ box: Box) -> Double {
                edge == .left || edge == .right ? abs(box.y + box.height / 2 - y) - box.height / 2 : abs(box.x + box.width / 2 - x) - box.width / 2
            }
            return off(a.box) < off(b.box)
        }?.id
    }

    /// The tab `by` places further in the focused pane, around the end.
    public func neighbour(_ by: Int) -> PaneTab? {
        let pane = focusedPane
        guard pane.tabs.count > 1, let index = pane.tabs.firstIndex(where: { $0.id == pane.active }) else { return nil }
        return pane.tabs[(index + by + pane.tabs.count) % pane.tabs.count]
    }
}

/// The open tabs of every task, for all windows. They come back after a restart: from this Mac, or from the daemon where
/// this Mac has forgotten them.
@MainActor
@Observable
public final class Layouts: DaemonModel {
    static let mostTasks = 20
    static let saveDelay: Duration = .seconds(1)

    /// Tells this app's layouts from those of other clients of the daemon.
    var clientID: String {
        if let id: String = memory.value("clientID") { return id }
        let id = "mac-\(UUID().uuidString.lowercased())"
        memory.set(id, for: "clientID")
        return id
    }
    @ObservationIgnored private let memory: Memory
    @ObservationIgnored private var client: RPCClient?
    @ObservationIgnored private var saving: Task<Void, Never>?

    private struct Saved: Codable, Equatable, Sendable {
        /// Least recently used first.
        var order: [Int64] = []
        var layouts: [Int64: TaskLayout] = [:]
    }
    private var saved: Saved
    @ObservationIgnored private var lastTask: Int64?

    private static let key = "layouts"

    public init(memory: Memory = Memory()) {
        self.memory = memory
        saved = memory.value(Self.key) ?? Saved()
    }

    subscript(_ task: Int64) -> TaskLayout? { saved.layouts[task] }

    func used(_ task: Int64) {
        lastTask = task
        guard saved.layouts[task] != nil else { return }
        saved.order.removeAll { $0 == task }
        saved.order.append(task)
    }

    func set(_ layout: TaskLayout, for task: Int64) {
        saved.layouts[task] = layout
        if !saved.order.contains(task) { saved.order.append(task) }
        while saved.order.count > Self.mostTasks { saved.layouts[saved.order.removeFirst()] = nil }
        memory.set(saved, for: Self.key)
        save()
    }

    // MARK: - Daemon

    private struct View: Codable, Sendable {
        var v = 1
        var workspaceId: Int64?
        var taskId: Int64?
        var tasks: [String: Lossless]
    }

    /// A layout of another version of this app is skipped, and does not hide the others.
    private struct Lossless: Codable, Sendable {
        var layout: TaskLayout?
        init(_ layout: TaskLayout) { self.layout = layout }
        init(from decoder: any Decoder) { layout = try? TaskLayout(from: decoder) }
        func encode(to encoder: any Encoder) throws { try layout?.encode(to: encoder) }
    }

    public func connected(_ client: RPCClient) {
        struct Params: Encodable, Sendable { var clientId: String; var window = "main" }
        struct Reply: Decodable, Sendable { var view: View? }
        self.client = client
        Task { [weak self, clientID] in
            guard let reply: Reply = try? await client.call("client.view.get", Params(clientId: clientID)), let view = reply.view else { return }
            self?.adopt(view)
        }
    }

    private func adopt(_ view: View) {
        for (key, entry) in view.tasks {
            guard let id = Int64(key), saved.layouts[id] == nil, let layout = entry.layout else { continue }
            saved.layouts[id] = layout
            saved.order.insert(id, at: 0)
        }
        memory.set(saved, for: Self.key)
    }

    public func disconnected() {
        client = nil
        saving?.cancel()
    }

    public func forgetDaemon() { saved = memory.value(Self.key) ?? Saved() }

    private func save() {
        struct Params: Encodable, Sendable { var clientId: String; var window = "main"; var view: View }
        saving?.cancel()
        saving = Task { [weak self] in
            try? await Task.sleep(for: Self.saveDelay)
            guard !Task.isCancelled, let self, let client = self.client else { return }
            let view = View(taskId: self.lastTask, tasks: Dictionary(uniqueKeysWithValues: self.saved.layouts.map { (String($0), Lossless($1)) }))
            // Only a copy: the layout on this Mac is what counts.
            try? await client.send("client.view.set", Params(clientId: self.clientID, view: view))
        }
    }
}

/// The tabs of the task that one window shows.
@MainActor
@Observable
public final class Workbench {
    @ObservationIgnored private let layouts: Layouts
    @ObservationIgnored private let chat: ChatModel
    public private(set) var taskID: Int64?

    public init(layouts: Layouts = Layouts(), chat: ChatModel) {
        self.layouts = layouts
        self.chat = chat
        chat.preferredChat = { [weak self] in self?.layouts[$0]?.main.activeOrFirstChat }
        chat.onOpen = { [weak self] task, id, isRestoring in self?.edit(task) { $0.open(.chat(id), quietly: isRestoring) } }
        chat.onChats = { [weak self] task, ids in
            self?.edit(task) { layout in layout.close { tab in tab.chatID.map { !ids.contains($0) } ?? false } }
        }
    }

    /// The task has been open in this app before.
    public func knows(_ taskID: Int64) -> Bool { layouts[taskID] != nil }

    public var layout: TaskLayout { taskID.flatMap { layouts[$0] } ?? TaskLayout() }

    public func open(taskID: Int64?) {
        self.taskID = taskID
        if let taskID { layouts.used(taskID) }
    }

    /// Shows a chat, also one that is open but has no tab.
    public func show(chat id: Int64) { edit { $0.open(.chat(id)) } }

    /// Changes the open task's layout.
    public func edit(_ change: (inout TaskLayout) -> Void) { if let taskID { edit(taskID, change) } }

    public func edit(_ task: Int64, _ change: (inout TaskLayout) -> Void) {
        let old = layouts[task] ?? TaskLayout()
        var new = old
        change(&new)
        guard new != old else { return }
        layouts.set(new, for: task)
        // The chat that shows is the one the message field writes to.
        if task == taskID, let id = new.main.activeTab?.chatID, id != chat.chatID { chat.open(chatID: id) }
    }
}

private extension Pane {
    var activeOrFirstChat: Int64? { activeTab?.chatID ?? tabs.lazy.compactMap(\.chatID).first }
}
