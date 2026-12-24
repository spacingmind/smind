import SmindKit
import SwiftUI

/// What the sidebar's list selects. A type of its own because a list also takes the id of a `ForEach` as a row's tag
/// when the types match: with plain Int64 ids, workspace 1 and its first row were selected along with task 1.
enum SidebarRow: Hashable {
    case page(AppModel.Page)
    /// A pinned task has two rows. Only the one that was clicked is highlighted.
    case task(Int64, isPinnedRow: Bool = false)
}

struct SidebarView: View {
    @Environment(AppModel.self) private var app
    @State private var query = ""
    @State private var prefersPinnedRow = false

    var body: some View {
        let sections = app.sidebar.sections(matching: query)
        let pinned = query.isEmpty ? app.sidebar.pinnedTasks : []
        List(selection: selection) {
            if query.isEmpty {
                Section {
                    ForEach(AppModel.Page.allCases, id: \.self) { page in
                        Label(page.title, systemImage: page.symbol).badge(page == .inbox ? app.hub.inbox.unseen : 0).tag(SidebarRow.page(page))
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
                Section {
                    ForEach(section.nodes) { SidebarBranch(node: $0) }
                } header: {
                    WorkspaceHeader(workspace: section.workspace)
                }
            }
        }
        .listStyle(.sidebar)
        .toolbar {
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
            } else if sections.isEmpty {
                // Without a project, the home page says what to do.
                if !query.isEmpty {
                    ContentUnavailableView.search(text: query)
                }
            }
        }
    }

    private var selection: Binding<SidebarRow?> {
        Binding(get: {
            app.selectedTaskID.map { .task($0, isPinnedRow: prefersPinnedRow && query.isEmpty && app.sidebar.pinned.contains($0)) } ?? .page(app.page)
        }, set: { row in
            switch row {
            case .page(let page): app.show(page)
            case .task(let id, let isPinnedRow):
                prefersPinnedRow = isPinnedRow
                app.select(id)
            // A list that is read again lets go of its selection for a moment. The task stays open.
            case nil: break
            }
        })
    }
}

private struct WorkspaceHeader: View {
    @Environment(AppModel.self) private var app
    let workspace: Workspace

    var body: some View {
        HStack {
            Text(workspace.title)
            Spacer()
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

/// One row and the rows under it. Groups start open, since a closed one would hide a task that needs an answer.
private struct SidebarBranch: View {
    @Environment(AppModel.self) private var app
    let node: SidebarNode
    @State private var isOpen = true

    var body: some View {
        if let children = node.children {
            DisclosureGroup(isExpanded: $isOpen) {
                ForEach(children) { SidebarBranch(node: $0) }
            } label: {
                row
            }
        } else {
            row
        }
    }

    @ViewBuilder private var row: some View {
        switch node.kind {
        case .space(let space):
            Label(space.title, systemImage: "square.stack")
                .foregroundStyle(.secondary)
                .selectionDisabled()
                .contextMenu {
                    Button("New Task in This Space…") { app.sheet = .newTask(workspaceID: space.workspaceID, spaceID: space.id) }
                    Button("Delete Space…", role: .destructive) { app.sheet = .deleteSpace(space) }
                }
        case .task(let task):
            TaskRow(task: task)
                .tag(SidebarRow.task(task.id))
        }
    }
}

private struct TaskRow: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem

    var body: some View {
        let activity = app.sidebar.activity(of: task.id)
        HStack(spacing: 6) {
            Text(task.title)
                .lineLimit(1)
                .truncationMode(.tail)
                .fontWeight(app.sidebar.unread.contains(task.id) ? .semibold : nil)
            Spacer(minLength: 4)
            switch activity {
            case .idle:
                if app.sidebar.unread.contains(task.id) {
                    Circle().fill(.tint).frame(width: 7, height: 7).accessibilityLabel("Unread")
                }
            case .running:
                ProgressView()
                    .controlSize(.mini)
                    .accessibilityLabel("Running")
            case .needsYou:
                Image(systemName: "exclamationmark.circle.fill")
                    .foregroundStyle(.orange)
                    .accessibilityLabel("Needs your answer")
            }
        }
        .help(task.title)
        .contextMenu { TaskMenu(task: task) }
    }
}
