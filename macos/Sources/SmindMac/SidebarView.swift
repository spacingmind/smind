import SmindKit
import SwiftUI

/// What the sidebar's list selects. A type of its own because a list also takes the id of a `ForEach` as a row's tag
/// when the types match: with plain Int64 ids, workspace 1 and its first row were selected along with task 1.
enum SidebarRow: Hashable {
    case page(AppModel.Page)
    case panel(PluginPanelID)
    /// A pinned task has two rows. Only the one that was clicked is highlighted.
    case task(Int64, isPinnedRow: Bool = false)
}

struct SidebarView: View {
    @Environment(AppModel.self) private var app
    @State private var query = ""
    @State private var prefersPinnedRow = false
    @State private var waitingSkills = 0

    var body: some View {
        let sidebar = app.sidebar, isGrouped = sidebar.filter.grouping != .project
        let sections = isGrouped ? [] : sidebar.shown(matching: query)
        let groups = isGrouped ? sidebar.groups(matching: query, git: app.git.byTask) : []
        let pinned = query.isEmpty ? app.sidebar.pinnedTasks : []
        List(selection: selection) {
            if query.isEmpty {
                // Not a section: one without a title takes a row for it.
                ForEach(AppModel.Page.allCases, id: \.self) { page in
                    Label(page.title, systemImage: page.symbol).badge(page == .inbox ? app.hub.inbox.unseen : 0).tag(SidebarRow.page(page))
                }
                if waitingSkills > 0 { WaitingSkills(count: waitingSkills) }
            }
            if query.isEmpty, !app.hub.panels.sidebar.isEmpty {
                Section("Plugins") {
                    ForEach(app.hub.panels.sidebar, id: \.place) { item in
                        Label { Text(item.title) } icon: { PluginIcon(icon: item.icon.map { .name($0) } ?? .name("")) }.tag(SidebarRow.panel(item.place)).help("From the plugin \(item.plugin)")
                    }
                }
            }
            if !pinned.isEmpty {
                Section("Pinned") {
                    ForEach(pinned) { task in
                        TaskRow(task: task).tag(SidebarRow.task(task.id, isPinnedRow: true))
                    }
                }
            }
            ForEach(sections) { section in
                Section(isExpanded: isOpen("project-\(section.id)")) {
                    ForEach(section.nodes) { SidebarBranch(node: $0, isSearching: !query.isEmpty) }
                } header: {
                    WorkspaceHeader(workspace: section.workspace, hidden: isOpen("project-\(section.id)").wrappedValue ? [] : section.nodes)
                }
            }
            ForEach(groups) { group in
                Section(isExpanded: isOpen("group-\(group.name)")) {
                    ForEach(group.tasks) { task in
                        TaskRow(task: task, project: sidebar.workspace(task.workspaceID)?.title).tag(SidebarRow.task(task.id))
                    }
                } header: {
                    HStack {
                        Text(group.name)
                        Spacer()
                        Text(group.tasks.count, format: .number).monospacedDigit().foregroundStyle(.tertiary)
                    }
                }
            }
            if query.isEmpty, sidebar.filter.isFiltering, sidebar.hasLoaded, sections.isEmpty, groups.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    Text("No task fits the filter.").foregroundStyle(.secondary)
                    Button("Show All Tasks") { (sidebar.filter.automations, sidebar.filter.hidesOtherClients) = (false, false) }.buttonStyle(.link)
                }
                .font(.ui(.callout))
                .selectionDisabled()
            }
        }
        .listStyle(.sidebar)
        .modifier(CountsWaitingSkills(count: $waitingSkills))
        .scrollContentBackground(SidebarBackground.isOwn ? .hidden : .automatic)
        .background(SidebarBackground())
        .toolbar {
            ToolbarItem { SidebarOptions() }
            ToolbarItem {
                Button("New Task", systemImage: "square.and.pencil") { app.newTask() }
                    .help("New task (⇧⌘N)")
                    .disabled(app.sidebar.sections.isEmpty)
            }
        }
        .safeAreaInset(edge: .bottom) {
            VStack(alignment: .leading, spacing: 8) {
                UsageSummary()
                HStack {
                    Button { app.sheet = .addProject } label: { Label("Add Project", systemImage: "folder.badge.plus") }
                        .buttonStyle(.borderless)
                        .disabled(!app.sidebar.hasLoaded)
                    Spacer()
                    UpdateButton()
                }
            }
            .padding(10)
        }
        .searchable(text: $query, placement: .sidebar, prompt: "Filter tasks")
        .overlay {
            if !app.sidebar.hasLoaded {
                if app.connection.phase == .connected { ProgressView() }
            } else if sections.isEmpty, groups.isEmpty, !query.isEmpty {
                // Without a project, the home page says what to do.
                ContentUnavailableView.search(text: query)
            }
        }
        .onChange(of: Set(sidebar.sections.map(\.id)), initial: true) { _, all in app.git.list(all) }
    }

    /// A search shows what it finds, whatever was closed.
    private func isOpen(_ node: String) -> Binding<Bool> {
        Binding { !query.isEmpty || app.sidebar.isOpen(node) } set: { if query.isEmpty { app.sidebar.setOpen($0, node) } }
    }

    private var selection: Binding<SidebarRow?> {
        Binding(get: {
            app.selectedTaskID.map { .task($0, isPinnedRow: prefersPinnedRow && query.isEmpty && app.sidebar.pinned.contains($0)) } ?? app.panel.map { .panel($0) } ?? .page(app.page)
        }, set: { row in
            switch row {
            case .page(let page): app.show(page)
            case .panel(let place): app.open(panel: place)
            case .task(let id, let isPinnedRow):
                prefersPinnedRow = isPinnedRow
                app.select(id)
            // A list that is read again lets go of its selection for a moment. The task stays open.
            case nil: break
            }
        })
    }
}

/// How tasks are grouped, and which ones to leave out.
private struct SidebarOptions: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        @Bindable var sidebar = app.sidebar
        Menu("View Options", systemImage: sidebar.filter.isFiltering ? "line.3.horizontal.decrease.circle.fill" : "line.3.horizontal.decrease.circle") {
            Picker("Group By", selection: $sidebar.filter.grouping) {
                ForEach(SidebarGrouping.allCases, id: \.self) { Text($0.title) }
            }
            .pickerStyle(.inline)
            Divider()
            Toggle("Only Tasks From Automations", isOn: $sidebar.filter.automations)
            if sidebar.hasOtherClients || sidebar.filter.hidesOtherClients {
                Toggle("Hide Projects From Other Clients", isOn: $sidebar.filter.hidesOtherClients)
            }
        }
        .menuIndicator(.hidden)
        .help("Group and filter tasks")
    }
}

/// What a task asks of the user, in one sign.
private struct ActivityMark: View {
    let activity: TaskActivity
    var isUnread = false

    var body: some View {
        switch activity {
        case .idle: if isUnread { Circle().fill(.tint).frame(width: 7, height: 7).accessibilityLabel("Unread") }
        case .running: ProgressView().controlSize(.mini).accessibilityLabel("Running")
        case .needsYou: Image(systemName: "exclamationmark.circle.fill").foregroundStyle(.caution).accessibilityLabel("Needs your answer")
        }
    }
}

private struct WorkspaceHeader: View {
    @Environment(AppModel.self) private var app
    let workspace: Workspace
    /// The rows that are out of sight while it is closed.
    let hidden: [SidebarNode]

    var body: some View {
        HStack {
            Text(workspace.title)
            Spacer()
            ActivityMark(activity: app.sidebar.activity(below: hidden))
            Menu {
                WorkspaceMenu(workspace: workspace)
            } label: {
                Image(systemName: "ellipsis")
            }
            .menuStyle(.button)
            .buttonStyle(.borderless)
            .menuIndicator(.hidden)
            .fixedSize()
            .accessibilityLabel("Actions for \(workspace.title)")
        }
        .contextMenu { WorkspaceMenu(workspace: workspace) }
    }
}

/// One row and the rows under it.
private struct SidebarBranch: View {
    @Environment(AppModel.self) private var app
    let node: SidebarNode
    var isSearching = false

    private var isOpen: Binding<Bool> {
        Binding { isSearching || app.sidebar.isOpen(node.id) } set: { if !isSearching { app.sidebar.setOpen($0, node.id) } }
    }

    var body: some View {
        if let children = node.children {
            DisclosureGroup(isExpanded: isOpen) {
                ForEach(children) { SidebarBranch(node: $0, isSearching: isSearching) }
            } label: {
                row
            }
        } else {
            row
        }
    }

    @ViewBuilder private var row: some View {
        let hidden = isOpen.wrappedValue ? .idle : app.sidebar.activity(below: node.children ?? [])
        switch node.kind {
        case .space(let space):
            HStack {
                Label(space.title, systemImage: "square.stack").foregroundStyle(.secondary)
                Spacer(minLength: 4)
                ActivityMark(activity: hidden)
            }
                .selectionDisabled()
                .contextMenu {
                    Button("New Task in This Space…") { app.sheet = .newTask(workspaceID: space.workspaceID, spaceID: space.id) }
                    Button("Delete Space…", role: .destructive) { app.sheet = .deleteSpace(space) }
                }
        case .task(let task):
            TaskRow(task: task, hidden: hidden)
                .tag(SidebarRow.task(task.id))
        }
    }
}

private struct TaskRow: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem
    /// Named where the list mixes projects.
    var project: String?
    /// What closed rows under it ask for.
    var hidden = TaskActivity.idle

    var body: some View {
        let own = app.sidebar.activity(of: task.id), isUnread = app.sidebar.unread.contains(task.id)
        let git = task.hasGit ? app.git.byTask[task.id] : nil
        HStack(spacing: 6) {
            if task.automationId != nil {
                Image(systemName: "bolt.badge.clock")
                    .foregroundStyle(.secondary)
                    .accessibilityLabel(task.automationName.map { "Started by automation: \($0)" } ?? "Started by an automation")
            }
            VStack(alignment: .leading, spacing: 1) {
                Text(task.title)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .fontWeight(isUnread ? .semibold : nil)
                if let project { Text(project).font(.ui(.caption)).foregroundStyle(.secondary).lineLimit(1) }
            }
            Spacer(minLength: 4)
            if let git { GitMarks(git: git) }
            ActivityMark(activity: own == .needsYou || hidden == .needsYou ? .needsYou : own == .running || hidden == .running ? .running : .idle, isUnread: isUnread)
        }
        .help(help(git))
        .contextMenu { TaskMenu(task: task) }
    }

    private func help(_ git: TaskGit?) -> String {
        var lines = [task.title]
        if let branch = git?.branch?.name { lines.append(branch) }
        if let marks = git?.marks, !marks.isEmpty { lines.append(marks.joined(separator: "  ")) }
        if git?.conflict?.state == "conflicts" { lines.append("Conflicts with \(git?.base?.ref ?? "its base")") }
        if task.automationId != nil { lines.append(task.automationName.map { "Started by automation: \($0)" } ?? "Started by an automation") }
        return lines.joined(separator: "\n")
    }
}

/// The state of a task's branch, small enough for a row.
private struct GitMarks: View {
    let git: TaskGit

    var body: some View {
        HStack(spacing: 4) {
            if git.conflict?.state == "conflicts" {
                Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.trouble).accessibilityLabel("Conflicts")
            }
            if let pr = git.pr {
                Image(systemName: "arrow.triangle.pull")
                    .foregroundStyle(pr.state == "merged" ? .purple : pr.state == "open" ? .fine : .secondary)
                    .accessibilityLabel("Pull request \(pr.number), \(pr.state)")
            } else if let mark = git.marks.first {
                Text(mark).font(.ui(.caption2)).monospacedDigit().foregroundStyle(.secondary)
            }
        }
        .imageScale(.small)
        .fixedSize()
    }
}
