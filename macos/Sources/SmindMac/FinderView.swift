import AppKit
import SmindKit
import SwiftUI

/// Something the palette can open or do.
@MainActor
struct FoundRow: Identifiable {
    var id: String
    var group: String
    var title: String
    var detail = ""
    var symbol: String
    var keys: String?
    var words: [String] = []
    var run: () -> Void
}

/// The command palette and quick open: a field over the window, and what fits the letters in it.
struct FinderView: View {
    @Environment(AppModel.self) private var app
    let kind: AppModel.Finder
    @State private var query = ""
    @State private var active = 0

    private static let most = 60

    var body: some View {
        let rows = rows
        VStack(spacing: 0) {
            FinderField(text: $query, prompt: kind == .files ? "Go to a file by a few letters of its path" : "Find a task, chat, file or command") { key in
                switch key {
                case .up: active = (active - 1 + max(rows.count, 1)) % max(rows.count, 1)
                case .down: active = (active + 1) % max(rows.count, 1)
                case .pick: if rows.indices.contains(active) { pick(rows[active]) }
                case .cancel: app.finder = nil
                }
            }
            .padding(14)
            Divider()
            if rows.isEmpty {
                Text(app.chat.completer.isLoading && kind == .files ? "Reading the files…" : "Nothing fits.").foregroundStyle(.secondary).padding(24)
            } else {
                ScrollViewReader { reader in
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 1) {
                            ForEach(Array(rows.enumerated()), id: \.element.id) { index, row in
                                if kind == .commands, index == 0 || rows[index - 1].group != row.group {
                                    Text(row.group).font(.ui(.caption).bold()).foregroundStyle(.secondary).padding(.horizontal, 10).padding(.top, index == 0 ? 2 : 8)
                                }
                                line(row, isActive: index == active).id(row.id)
                            }
                        }
                        .padding(6)
                    }
                    .frame(maxHeight: 380)
                    .fixedSize(horizontal: false, vertical: true)
                    .onChange(of: active) { if rows.indices.contains(active) { reader.scrollTo(rows[active].id) } }
                }
            }
        }
        .frame(width: 600)
        .background(.regularMaterial, in: .rect(cornerRadius: 12))
        .overlay { RoundedRectangle(cornerRadius: 12).strokeBorder(.separator) }
        .shadow(color: .black.opacity(0.25), radius: 24, y: 8)
        .onChange(of: query) { active = 0 }
        .announces(rows.indices.contains(active) ? rows[active].title : query.isEmpty ? nil : "Nothing fits.")
        .onAppear { if kind == .files { app.chat.completer.loadPathsIfNeeded() } }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(kind == .files ? "Quick open" : "Command palette")
    }

    private func pick(_ row: FoundRow) {
        app.finder = nil
        row.run()
    }

    private func line(_ row: FoundRow, isActive: Bool) -> some View {
        Button { pick(row) } label: {
            HStack(spacing: 10) {
                Image(systemName: row.symbol).accessibilityHidden(true).frame(width: 18).foregroundStyle(.secondary)
                Text(row.title).lineLimit(1).layoutPriority(1)
                Text(row.detail).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
                Spacer(minLength: 0)
                if let keys = row.keys { Text(keys).foregroundStyle(.secondary) }
            }
            .padding(.horizontal, 10)
            .frame(height: 30)
            .background(isActive ? AnyShapeStyle(.tint.opacity(0.2)) : AnyShapeStyle(.clear), in: .rect(cornerRadius: 6))
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isActive ? .isSelected : [])
    }

    private var rows: [FoundRow] {
        if kind == .files {
            return app.chat.completer.files(matching: query, limit: Self.most).filter { !$0.hasSuffix("/") }.map { path in file(path, "Files") }
        }
        let found = Matching.filter(everything, query, limit: Self.most) { row in
            [(row.title, 3), (row.detail, 1.5)] + row.words.map { ($0, 1) }
        }
        // Whole groups, the one with the best hit first.
        var groups: [String] = []
        for row in found where !groups.contains(row.group) { groups.append(row.group) }
        return groups.flatMap { group in found.filter { $0.group == group } }
    }

    private func file(_ path: String, _ group: String) -> FoundRow {
        FoundRow(
            id: "file-\(path)", group: group, title: (path as NSString).lastPathComponent, detail: (path as NSString).deletingLastPathComponent,
            symbol: "doc.text", words: [path]
        ) { app.openFile(path) }
    }

    private var everything: [FoundRow] {
        let sidebar = app.sidebar
        var rows = sidebar.order.map { task in
            FoundRow(
                id: "task-\(task.id)", group: "Tasks", title: task.title, detail: sidebar.workspace(task.workspaceID)?.title ?? "", symbol: "bubble.left",
                words: [task.status, task.branch ?? ""]
            ) { app.hub.open(task: task.id) }
        }
        rows += sidebar.sections.compactMap { section in
            guard let first = sidebar.order.first(where: { $0.workspaceID == section.id }) else { return nil }
            return FoundRow(id: "workspace-\(section.id)", group: "Workspaces", title: section.workspace.title, detail: section.workspace.path, symbol: "folder") {
                app.hub.open(task: first.id)
            }
        }
        if app.selectedTask != nil {
            let open = Set(app.workbench.layout.tabs.compactMap(\.chatID))
            rows += app.chat.chats.filter { !open.contains($0.id) }.map { chat in
                FoundRow(id: "chat-\(chat.id)", group: "Chats", title: chat.name, detail: app.selectedTask?.title ?? "", symbol: "text.bubble") {
                    app.workbench.show(chat: chat.id)
                }
            }
            rows += app.worktree.diffs.keys.sorted().map { file($0, "Changed Files") }
        }
        rows += AppAction.all.filter { !$0.isHidden && $0.isEnabled(app) }.map { action in
            FoundRow(
                id: action.id, group: "Actions", title: action.title, symbol: action.symbol, keys: app.hub.shortcuts[action.id]?.description,
                words: action.words + [action.section.rawValue]
            ) { action.run(app) }
        }
        let options = app.chat.options
        if options.config != nil {
            rows += options.profiles.map { profile in
                FoundRow(id: "profile-\(profile.id)", group: "Profiles", title: "Use \(profile.name)", detail: options.provider(profile.provider)?.label ?? profile.provider, symbol: "person.crop.rectangle", words: ["profile", "agent"]) {
                    options.choose(profile: profile)
                }
            }
            if let provider = options.provider {
                rows += (provider.models ?? []).map { model in
                    FoundRow(id: "model-\(model.id)", group: "Models", title: "Use \(model.label)", detail: provider.label, symbol: "cpu", words: ["model", model.id]) {
                        options.choose(provider: provider.id, model: model.id)
                    }
                }
            }
        }
        rows += (app.hub.panels.all ?? []).map { panel in
            FoundRow(id: "panel-\(panel.place.text)", group: "Plugins", title: panel.title, detail: panel.plugin, symbol: PluginIcon.symbol(panel.icon ?? "")) { app.open(panel: panel.place) }
        }
        if app.selectedTask != nil, let key = app.chat.draftKey {
            // One that asks its plugin for the text runs from the prompt field.
            rows += app.chat.completer.commands.filter { !$0.asksPlugin }.map { command in
                FoundRow(id: "command-\(command.label)", group: "Commands", title: "/\(command.label)", detail: command.description, symbol: "text.insert", words: [command.source]) {
                    app.write(toChat: command.text, key)
                }
            }
        }
        return rows
    }
}

/// A plain text field that hands the keys for the list below to its owner. SwiftUI's own keeps the arrows.
private struct FinderField: NSViewRepresentable {
    enum Key { case up, down, pick, cancel }

    @Binding var text: String
    let prompt: String
    let press: @MainActor (Key) -> Void

    @MainActor
    final class Coordinator: NSObject, NSTextFieldDelegate {
        var field: FinderField
        init(_ field: FinderField) { self.field = field }

        func controlTextDidChange(_ note: Notification) {
            if let view = note.object as? NSTextField { field.text = view.stringValue }
        }

        func control(_ control: NSControl, textView: NSTextView, doCommandBy selector: Selector) -> Bool {
            // An input method that is still composing keeps its keys for itself.
            guard !textView.hasMarkedText() else { return false }
            switch selector {
            case #selector(NSResponder.moveUp(_:)): field.press(.up)
            case #selector(NSResponder.moveDown(_:)): field.press(.down)
            case #selector(NSResponder.insertNewline(_:)): field.press(.pick)
            case #selector(NSResponder.cancelOperation(_:)): field.press(.cancel)
            default: return false
            }
            return true
        }
    }

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    func makeNSView(context: Context) -> NSTextField {
        let view = NSTextField(string: text)
        view.isBordered = false
        view.drawsBackground = false
        view.focusRingType = .none
        view.font = .preferredFont(forTextStyle: .title3)
        view.placeholderString = prompt
        view.delegate = context.coordinator
        view.setAccessibilityLabel(prompt)
        // It is not in a window yet.
        Task { @MainActor in view.window?.makeFirstResponder(view) }
        return view
    }

    func updateNSView(_ view: NSTextField, context: Context) {
        context.coordinator.field = self
        if view.stringValue != text { view.stringValue = text }
    }
}

/// Puts the palette over a window. A click beside it closes it, and the message field gets the keys back.
struct FinderOverlay: ViewModifier {
    @Environment(AppModel.self) private var app

    func body(content: Content) -> some View {
        content.overlay(alignment: .top) {
            if let kind = app.finder {
                ZStack(alignment: .top) {
                    Color.black.opacity(0.08).contentShape(.rect).onTapGesture { app.finder = nil }.accessibilityHidden(true)
                    FinderView(kind: kind).id(kind).padding(.top, 60)
                }
                .onDisappear { app.promptField.focus() }
            }
        }
    }
}
