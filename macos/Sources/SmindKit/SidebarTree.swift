import Foundation

/// One row of the sidebar's task outline.
public struct SidebarNode: Identifiable, Equatable, Sendable {
    public enum Kind: Equatable, Sendable {
        case space(Space)
        case task(TaskItem)
    }

    public var kind: Kind
    /// Nil for a leaf, so an outline draws no disclosure arrow.
    public var children: [SidebarNode]?

    public var id: String {
        switch kind {
        case .space(let space): "space-\(space.id)"
        case .task(let task): "task-\(task.id)"
        }
    }

    public var task: TaskItem? {
        if case .task(let task) = kind { return task }
        return nil
    }
}

enum SidebarTree {
    /// Builds a workspace's outline: spaces first, then the tasks outside any space, newest first at every level.
    /// Every open task appears exactly once: one whose parent or space is missing (archived, not loaded) moves up
    /// instead of vanishing.
    static func build(spaces: [Space], tasks: [TaskItem]) -> [SidebarNode] {
        let open = tasks.filter { $0.archivedAt == nil }.sorted { $0.id > $1.id }
        let byID = Dictionary(open.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        var childrenOf: [Int64: [TaskItem]] = [:]
        var roots: [TaskItem] = []
        for task in open {
            if let parent = task.parentID, byID[parent] != nil, !isInLoop(task, byID) {
                childrenOf[parent, default: []].append(task)
            } else {
                roots.append(task)
            }
        }

        func node(_ task: TaskItem) -> SidebarNode {
            let children = childrenOf[task.id]?.map(node)
            return SidebarNode(kind: .task(task), children: children)
        }

        let known = Set(spaces.map(\.id))
        let grouped = spaces.sorted { $0.id < $1.id }.map { space in
            SidebarNode(kind: .space(space), children: roots.filter { $0.spaceID == space.id }.map(node))
        }
        return grouped + roots.filter { $0.spaceID.map { !known.contains($0) } ?? true }.map(node)
    }

    /// The daemon refuses parent loops; this only keeps a bad row from hanging or hiding tasks.
    private static func isInLoop(_ task: TaskItem, _ byID: [Int64: TaskItem]) -> Bool {
        var seen: Set<Int64> = [task.id]
        var next = task.parentID
        while let id = next, let parent = byID[id] {
            if id == task.id { return true }
            if !seen.insert(id).inserted { return false }
            next = parent.parentID
        }
        return false
    }

    /// Keeps the rows whose title contains the query, with the rows above them.
    static func filter(_ nodes: [SidebarNode], query: String) -> [SidebarNode] {
        let query = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !query.isEmpty else { return nodes }
        return nodes.compactMap { node in
            let children = filter(node.children ?? [], query: query)
            let title = switch node.kind {
            case .space(let space): space.title
            case .task(let task): task.title
            }
            let matches = title.range(of: query, options: [.caseInsensitive, .diacriticInsensitive]) != nil
            guard matches || !children.isEmpty else { return nil }
            // A match keeps everything below it; a mere ancestor keeps only what matched.
            return SidebarNode(kind: node.kind, children: matches ? node.children : children)
        }
    }
}
