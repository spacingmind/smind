import AppKit
import SmindKit
import SwiftUI

/// What stands beside the panes of a task.
struct SidePanel: View {
    enum Page: String, CaseIterable, Identifiable {
        case files = "Files", changes = "Changes", pullRequest = "PR", agents = "Agents"
        var id: String { rawValue }
    }

    @Environment(AppModel.self) private var app
    let task: TaskItem

    var body: some View {
        @Bindable var app = app
        VStack(spacing: 0) {
            Picker("Panel", selection: $app.sidePage) {
                ForEach(Page.allCases) { Text($0.rawValue).tag($0) }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .padding(8)
            Divider()
            Group {
                switch app.sidePage {
                case .files: FilesPanel(task: task)
                case .changes: ChangesPanel(task: task)
                case .pullRequest: PullRequestPanel(task: task)
                case .agents: AgentsPanel(task: task)
                }
            }
            .id(task.id)
        }
        .frame(maxHeight: .infinity, alignment: .top)
    }
}

/// The letter and color git tools use for what happened to a file.
struct StatusMark: View {
    let status: String

    var body: some View {
        Text(letter).font(.code(.caption).bold()).foregroundStyle(Self.color(status)).accessibilityLabel(status)
    }

    private var letter: String { status == "added" ? "A" : status == "deleted" ? "D" : status == "modified" ? "M" : String(status.prefix(1)).uppercased() }

    static func color(_ status: String?) -> Color {
        switch status {
        case nil: .primary
        case "added": .fine
        case "deleted": .trouble
        default: .caution
        }
    }
}

struct FilesPanel: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem

    var body: some View {
        let tree = app.worktree
        ScrollViewReader { reader in
            List(selection: Binding(get: { tree.selected }, set: { tree.selected = $0 })) {
                ForEach(tree.rows) { row in line(row).listRowSeparator(.hidden).tag(row.path) }
            }
            .listStyle(.sidebar)
            .scrollContentBackground(.hidden)
            .environment(\.defaultMinListRowHeight, 22)
            .onChange(of: tree.selected) { if let path = tree.selected { reader.scrollTo(path) } }
            .contextMenu(forSelectionType: String.self) { paths in
                if let path = paths.first, let row = tree.rows.first(where: { $0.path == path }) { FileActions(path: path, isFolder: row.isFolder, status: row.status, task: task) }
            } primaryAction: { paths in
                guard let path = paths.first, let row = tree.rows.first(where: { $0.path == path }) else { return }
                if row.isFolder { tree.toggle(path) } else { app.openFile(path) }
            }
        }
    }

    @ViewBuilder private func line(_ row: FileRow) -> some View {
        let indent = CGFloat(row.depth) * 14
        switch row.kind {
        case .folder(let isOpen):
            HStack(spacing: 5) {
                Button { app.worktree.toggle(row.path) } label: {
                    Image(systemName: "chevron.right").imageScale(.small).rotationEffect(.degrees(isOpen ? 90 : 0)).frame(width: 12)
                }
                .buttonStyle(.plain)
                .foregroundStyle(.secondary)
                .accessibilityLabel(isOpen ? "Close \(row.name)" : "Open \(row.name)")
                Image(systemName: isOpen ? "folder" : "folder.fill").foregroundStyle(.secondary)
                Text(row.name).lineLimit(1).foregroundStyle(StatusMark.color(row.status))
            }
            .padding(.leading, indent)
        case .file:
            HStack(spacing: 5) {
                Image(systemName: "doc").accessibilityHidden(true).foregroundStyle(.tertiary)
                Text(row.name).lineLimit(1).truncationMode(.middle).foregroundStyle(StatusMark.color(row.status))
                Spacer(minLength: 4)
                if let status = row.status { StatusMark(status: status) }
            }
            .padding(.leading, indent + 17)
            .draggable(row.path)
        case .loading: ProgressView().controlSize(.small).padding(.leading, indent + 17)
        case .empty: Text("Empty").foregroundStyle(.tertiary).padding(.leading, indent + 17)
        case .failed(let reason):
            HStack {
                Text(reason).foregroundStyle(.secondary).lineLimit(3)
                Button("Try Again") { app.worktree.refresh() }.buttonStyle(.link)
            }
            .padding(.leading, indent)
        }
    }
}

/// What can be done with a file wherever it is listed.
struct FileActions: View {
    @Environment(AppModel.self) private var app
    let path: String
    var isFolder = false
    var status: String?
    let task: TaskItem

    var body: some View {
        if isFolder {
            Button(app.worktree.isOpen(path) ? "Close" : "Open") { app.worktree.toggle(path) }
        } else {
            if status != "deleted" {
                Button("Open") { app.openFile(path) }
                Button("Open to the Right") { app.openFile(path, at: .right) }
            }
            if status != nil { Button("Show Changes") { app.openDiff(path) } }
        }
        Divider()
        if status != "deleted" { Button("Mention in Chat") { app.mention(path) } }
        if app.sidePage != .files { Button("Show in Files") { app.revealInTree(path) } }
        Divider()
        if let root = task.worktreePath, app.isDaemonHere {
            let url = URL(fileURLWithPath: root).appendingPathComponent(path)
            if status != "deleted" { OpenInItems(path: path, task: task) }
            Button("Copy Path") { NSPasteboard.general.copy(url.path) }
        }
        Button("Copy Relative Path") { NSPasteboard.general.copy(path) }
    }
}

extension NSPasteboard {
    func copy(_ text: String) {
        clearContents()
        setString(text, forType: .string)
    }
}
