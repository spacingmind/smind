import AppKit
import SmindKit
import SwiftUI

/// Editors on this Mac that a worktree or a file can be opened in.
struct Editor: Identifiable, Hashable {
    let id: String
    let name: String
    let url: URL

    private static let known = [
        ("com.microsoft.VSCode", "VS Code"), ("com.todesktop.230313mzl4w4u92", "Cursor"), ("dev.zed.Zed", "Zed"), ("com.apple.dt.Xcode", "Xcode"),
    ]

    @MainActor static var installed: [Editor] {
        known.compactMap { id, name in NSWorkspace.shared.urlForApplication(withBundleIdentifier: id).map { Editor(id: id, name: name, url: $0) } }
    }

    static let lastKey = "lastEditor"
}

extension AppModel {
    /// An empty path stands for the worktree itself.
    func open(_ path: String, of task: TaskItem, in editor: Editor) {
        UserDefaults.standard.set(editor.id, forKey: Editor.lastKey)
        perform {
            guard let root = task.worktreePath else { return }
            _ = try await NSWorkspace.shared.open([OpenWith.url(path, in: root)], withApplicationAt: editor.url, configuration: .init())
        }
    }

    func openInDefaultApp(_ path: String, of task: TaskItem) {
        perform {
            guard let root = task.worktreePath else { return }
            _ = try await NSWorkspace.shared.open(OpenWith.document(path, in: root), configuration: .init())
        }
    }

    func revealInFinder(_ path: String, of task: TaskItem) {
        perform {
            guard let root = task.worktreePath else { return }
            NSWorkspace.shared.activateFileViewerSelecting([try OpenWith.url(path, in: root)])
        }
    }

    /// A workspace's own folder.
    func open(folder: String, in editor: Editor) {
        perform { _ = try await NSWorkspace.shared.open([OpenWith.url("", in: folder)], withApplicationAt: editor.url, configuration: .init()) }
    }

    func revealInFinder(folder: String) {
        perform { NSWorkspace.shared.activateFileViewerSelecting([try OpenWith.url("", in: folder)]) }
    }
}

/// "Open in" for a file, or for the whole worktree.
struct OpenInItems: View {
    @Environment(AppModel.self) private var app
    var path = ""
    let task: TaskItem

    var body: some View {
        ForEach(Editor.installed) { editor in
            Button("Open in \(editor.name)") { app.open(path, of: task, in: editor) }
        }
        if OpenWith.isDocument(path) { Button("Open in Default App") { app.openInDefaultApp(path, of: task) } }
        Button("Reveal in Finder") { app.revealInFinder(path, of: task) }
    }
}

/// The toolbar's button: opens the worktree in the editor used last, with the others in its menu.
struct OpenInButton: View {
    @Environment(AppModel.self) private var app
    @AppStorage(Editor.lastKey) private var last = ""
    let task: TaskItem

    var body: some View {
        let editors = Editor.installed
        let editor = editors.first { $0.id == last } ?? editors.first
        Menu {
            OpenInItems(task: task)
            Divider()
            Button("Copy Path") { if let path = task.worktreePath { NSPasteboard.general.copy(path) } }
        } label: {
            Label(editor.map { "Open in \($0.name)" } ?? "Reveal in Finder", systemImage: "arrow.up.forward.app")
        } primaryAction: {
            if let editor { app.open("", of: task, in: editor) } else { app.revealInFinder("", of: task) }
        }
        .help(editor.map { "Open the task's folder in \($0.name)" } ?? "Show the task's folder in Finder")
    }
}
