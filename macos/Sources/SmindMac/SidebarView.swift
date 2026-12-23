import SmindKit
import SwiftUI

struct SidebarView: View {
    @Environment(AppModel.self) private var app
    @State private var query = ""

    var body: some View {
        @Bindable var app = app
        let sections = app.sidebar.sections(matching: query)
        List(selection: $app.selectedTaskID) {
            ForEach(sections) { section in
                Section(section.workspace.title) {
                    ForEach(section.nodes) { SidebarBranch(node: $0) }
                }
            }
        }
        .listStyle(.sidebar)
        .searchable(text: $query, placement: .sidebar, prompt: "Filter tasks")
        .overlay {
            if !app.sidebar.hasLoaded {
                if app.connection.phase == .connected { ProgressView() }
            } else if sections.isEmpty {
                if query.isEmpty {
                    ContentUnavailableView(
                        "No Workspaces", systemImage: "folder", description: Text("Add one in the sMind app or with the CLI.")
                    )
                } else {
                    ContentUnavailableView.search(text: query)
                }
            }
        }
    }
}

/// One row and the rows under it. Groups start open, since a closed one would hide a task that needs an answer.
private struct SidebarBranch: View {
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
        case .task(let task):
            TaskRow(task: task)
                .tag(task.id)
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
            Spacer(minLength: 4)
            switch activity {
            case .idle: EmptyView()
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
    }
}
