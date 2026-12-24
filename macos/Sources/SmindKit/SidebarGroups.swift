import Foundation

/// How the sidebar lists tasks.
public enum SidebarGrouping: String, CaseIterable, Codable, Sendable {
    case project, status, stage
    public var title: String { ["Project", "Status", "Stage"][Self.allCases.firstIndex(of: self) ?? 0] }
}

/// What the user chose to see in the sidebar.
public struct SidebarFilter: Codable, Equatable, Sendable {
    public var grouping = SidebarGrouping.project
    /// Only tasks that an automation started.
    public var automations = false
    /// Leaves out projects that another client added to the daemon.
    public var hidesOtherClients = false
    public var isFiltering: Bool { automations || hidesOtherClients }
    public init() {}
}

/// Tasks of all projects that have something in common, the most pressing group first.
public struct SidebarGroup: Identifiable, Equatable, Sendable {
    public var name: String
    public var tasks: [TaskItem]
    public var id: String { name }

    static func all(_ tasks: [TaskItem], names: [String], sorted: Bool = false, _ name: (TaskItem) -> String) -> [SidebarGroup] {
        let groups = Dictionary(grouping: tasks, by: name)
        return names.compactMap { name in
            groups[name].map { tasks in
                SidebarGroup(name: name, tasks: sorted ? tasks.sorted { ($0.updatedAt ?? .distantPast, $0.id) > ($1.updatedAt ?? .distantPast, $1.id) } : tasks)
            }
        }
    }
}

extension SidebarTree {
    /// Keeps the tasks that fit, with the rows above them.
    static func keep(_ nodes: [SidebarNode], where fits: (TaskItem) -> Bool) -> [SidebarNode] {
        nodes.compactMap { node in
            let children = keep(node.children ?? [], where: fits)
            guard node.task.map(fits) == true || !children.isEmpty else { return nil }
            return SidebarNode(kind: node.kind, children: children.isEmpty ? nil : children)
        }
    }
}

extension SidebarModel {
    /// Another program added it. What has no mark could be anyone's.
    func isOthers(_ workspace: Workspace) -> Bool {
        guard let principal = principal.nonEmpty, let owner = workspace.createdByClient.nonEmpty else { return false }
        return owner != principal
    }
    /// Whether that filter has anything to hide.
    public var hasOtherClients: Bool { sections.contains { isOthers($0.workspace) } }

    /// What is left of the projects after the filters and a search.
    public func shown(matching query: String) -> [Section] {
        sections(matching: query).compactMap { section in
            if filter.hidesOtherClients, isOthers(section.workspace) { return nil }
            guard filter.automations else { return section }
            let nodes = SidebarTree.keep(section.nodes) { $0.automationId != nil }
            return nodes.isEmpty ? nil : Section(workspace: section.workspace, nodes: nodes)
        }
    }

    /// The same tasks as one list for each status or stage.
    public func groups(matching query: String, git: [Int64: TaskGit]) -> [SidebarGroup] {
        func flat(_ nodes: [SidebarNode]) -> [TaskItem] { nodes.flatMap { ($0.task.map { [$0] } ?? []) + flat($0.children ?? []) } }
        let tasks = shown(matching: query).flatMap { flat($0.nodes) }
        switch filter.grouping {
        case .project: return []
        case .status: return SidebarGroup.all(tasks, names: ["Needs you", "Failed", "Ready to review", "Running", "Done", "Idle"]) { status(of: $0) }
        case .stage: return SidebarGroup.all(tasks, names: ["Working", "Ready to review", "Done", "Idle"], sorted: true) { stage(of: $0, git[$0.id]) }
        }
    }

    /// The rows from top to bottom as the sidebar lists them now, for going to the next one.
    public func visible(git: [Int64: TaskGit]) -> [TaskItem] {
        func flat(_ nodes: [SidebarNode]) -> [TaskItem] { nodes.flatMap { ($0.task.map { [$0] } ?? []) + flat($0.children ?? []) } }
        let pinned = pinnedTasks
        let rows = filter.grouping == .project ? shown(matching: "").flatMap { flat($0.nodes) } : groups(matching: "", git: git).flatMap(\.tasks)
        return pinned + rows.filter { task in !pinned.contains { $0.id == task.id } }
    }

    private func status(of task: TaskItem) -> String {
        let activity = activity(of: task.id), last = lastStatus[task.id]
        if activity == .needsYou { return "Needs you" }
        if activity == .running { return "Running" }
        if last == .error { return "Failed" }
        guard last == .done else { return "Idle" }
        return unread.contains(task.id) ? "Ready to review" : "Done"
    }

    private func stage(of task: TaskItem, _ git: TaskGit?) -> String {
        if activity(of: task.id) != .idle { return "Working" }
        guard let git else { return "Idle" }
        if git.merged?.state == "merged" || git.pr?.state == "merged" { return "Done" }
        return git.worktree?.dirty == true || git.commits?.aheadOfBase ?? 0 > 0 || git.pr?.state == "open" ? "Ready to review" : "Idle"
    }

    // MARK: - Folding

    /// Rows start open, since a closed one can hide a task that needs an answer. Only the closed ones are remembered.
    public func isOpen(_ node: String) -> Bool { !folded.contains(node) }

    public func setOpen(_ isOpen: Bool, _ node: String) {
        if isOpen { folded.remove(node) } else { folded.insert(node) }
        memory.set(folded, for: Self.foldedKey)
    }

    /// The most pressing thing below a closed row.
    public func activity(below nodes: [SidebarNode]) -> TaskActivity {
        nodes.reduce(.idle) { found, node in
            if found == .needsYou { return found }
            let own = node.task.map { activity(of: $0.id) } ?? .idle, below = activity(below: node.children ?? [])
            return [found, own, below].contains(.needsYou) ? .needsYou : [found, own, below].contains(.running) ? .running : .idle
        }
    }
}

extension TaskGit {
    /// A task's branch in a few signs: "+12 −3 ↑1".
    public var marks: [String] {
        var marks: [String] = []
        if let diff, diff.insertions + diff.deletions > 0 { marks.append("+\(diff.insertions.compact) −\(diff.deletions.compact)") }
        if let ahead = origin?.ahead, ahead > 0 { marks.append("↑\(ahead)") }
        if let behind = origin?.behind, behind > 0 { marks.append("↓\(behind)") }
        return marks
    }
}
