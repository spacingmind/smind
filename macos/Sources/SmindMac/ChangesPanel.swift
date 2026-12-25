import AppKit
import SmindKit
import SwiftUI

/// What the task changed: files to look at, stage and commit.
struct ChangesPanel: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem

    var body: some View {
        let tree = app.worktree
        VStack(spacing: 0) {
            GitBar(task: task)
            switch tree.changes {
            case .loading: ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            case .failed(let reason): ContentUnavailableView("No Changes to Show", systemImage: "arrow.triangle.branch", description: Text(reason))
            case .loaded where tree.changed.isEmpty: ContentUnavailableView("No Changes", systemImage: "checkmark.circle", description: Text("Same as \(app.git.byTask[task.id]?.baseName ?? "its base")."))
            case .loaded:
                summary(tree)
                Divider()
                list(tree)
            }
            Divider()
            commitBox(tree)
        }
        // Files that the user changes in a terminal or an editor come with no news from the daemon.
        .task(id: task.id) { await app.worktree.follow() }
    }

    private var isBusy: Bool { app.worktree.isBusy }

    private func summary(_ tree: Worktree) -> some View {
        let staged = tree.changed.filter(\.staged)
        return HStack(spacing: 8) {
            Toggle("Stage all", isOn: Binding(
                get: { staged.count == tree.changed.count },
                set: { all in stage(tree.changed.filter { $0.staged != all }.map(\.path), all) }
            ))
            .labelsHidden()
            .help("Stage every file")
            Text(tree.changed.count == 1 ? "1 file" : "\(tree.changed.count) files")
            Text("+\(tree.diffs.values.reduce(0) { $0 + $1.added })").foregroundStyle(.fine)
            Text("−\(tree.diffs.values.reduce(0) { $0 + $1.removed })").foregroundStyle(.trouble)
            Spacer()
            Button("Show All") { app.openDiff("") }.buttonStyle(.link)
            Button("Refresh", systemImage: "arrow.clockwise") { tree.refresh() }.labelStyle(.iconOnly).buttonStyle(.borderless)
        }
        .font(.ui(.callout))
        .padding(.horizontal, 12)
        .padding(.vertical, 7)
        .disabled(isBusy)
    }

    private func list(_ tree: Worktree) -> some View {
        // A click shows the diff, and so do the arrow keys. A second click keeps its tab.
        List(selection: Binding(get: { tree.selected }, set: { path in
            tree.selected = path
            if let path { app.previewDiff(path) }
        })) {
            ForEach(tree.changed) { file in
                HStack(spacing: 7) {
                    Toggle("Stage \(file.path)", isOn: Binding(get: { file.staged }, set: { stage([file.path], $0) })).labelsHidden()
                    StatusMark(status: file.status)
                    Text(file.path).lineLimit(1).truncationMode(.head).help(file.path)
                    Spacer(minLength: 4)
                    let notes = app.review.notes(task.id).count { $0.path == file.path }
                    if notes > 0 { Label("\(notes)", systemImage: "text.bubble").foregroundStyle(.tint).labelStyle(.titleAndIcon) }
                    if let diff = tree.diffs[file.path] {
                        Text("+\(diff.added)").foregroundStyle(.fine)
                        Text("−\(diff.removed)").foregroundStyle(.trouble)
                    }
                }
                .font(.ui(.callout))
                .monospacedDigit()
                .listRowSeparator(.hidden)
                .tag(file.path)
            }
        }
        .listStyle(.sidebar)
        .scrollContentBackground(.hidden)
        .disabled(isBusy)
        .contextMenu(forSelectionType: String.self) { paths in
            if let file = tree.changed.first(where: { paths.contains($0.path) }) { FileActions(path: file.path, status: file.status, task: task) }
        } primaryAction: { paths in
            if let path = paths.first { app.keepDiff(path) }
        }
    }

    @ViewBuilder private func commitBox(_ tree: Worktree) -> some View {
        let staged = tree.changed.count(where: \.staged)
        VStack(alignment: .leading, spacing: 8) {
            let notes = app.review.notes(task.id).count
            if notes > 0 {
                HStack {
                    Label(notes == 1 ? "1 review note" : "\(notes) review notes", systemImage: "text.bubble")
                    Spacer()
                    SendReviewButton(task: task)
                }
                .font(.ui(.callout))
                Divider()
            }
            TextField("Commit message", text: Binding(get: { tree.message }, set: { tree.message = $0 }), axis: .vertical).lineLimit(2...6).textFieldStyle(.roundedBorder)
            HStack {
                Button("Draft with Agent") { draft() }
                    .disabled(staged == 0 || app.chat.chatID == nil || app.chat.isSending)
                    .help("Asks the open chat to write a message for what is staged")
                Spacer()
                Button(staged == 0 ? "Commit" : "Commit \(staged)") { commit() }
                    .buttonStyle(.borderedProminent)
                    .disabled(staged == 0 || isBusy || tree.message.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
            if let commit = tree.lastCommit { Text("Committed \(commit.commit.prefix(7)): \(commit.subject)").font(.ui(.caption)).foregroundStyle(.secondary).textSelection(.enabled) }
        }
        .padding(12)
    }

    private func stage(_ paths: [String], _ staged: Bool) { app.perform { try await app.worktree.stage(paths, staged) } }

    private func commit() { app.perform { try await app.worktree.commit(app.worktree.message) } }

    private func draft() {
        app.perform {
            let prompt = "Draft a Conventional Commits message for the currently staged changes (`git diff --cached`). Reply with the message only in a fenced block; do not commit."
            if await app.chat.send(prompt), let id = app.chat.chatID { app.workbench.show(chat: id) }
        }
    }
}

struct SendReviewButton: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem

    var body: some View {
        let count = app.review.notes(task.id).count
        Button("Send Review (\(count))") {
            Task { if await app.chat.send(app.review), let id = app.chat.chatID { app.workbench.show(chat: id) } }
        }
        .disabled(count == 0 || app.chat.chatID == nil || app.chat.isSending)
        .help("Sends every note to the open chat as one message")
    }
}

// MARK: - Diff

/// The diff of one file, or of all of them, in a tab.
struct DiffTab: View {
    @Environment(AppModel.self) private var app
    @AppStorage("diffSideBySide") private var sideBySide = false
    @AppStorage("diffWraps") private var wraps = false
    let path: String
    let task: TaskItem
    @State private var folded: Set<String> = []

    var body: some View {
        let tree = app.worktree
        let files = path.isEmpty ? tree.changed : tree.changed.filter { $0.path == path }
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                Text(path.isEmpty ? "All changes" : path).lineLimit(1).truncationMode(.head).textSelection(.enabled)
                Spacer()
                if !app.review.notes(task.id).isEmpty { SendReviewButton(task: task) }
                Toggle("Wrap", isOn: $wraps).toggleStyle(.checkbox).disabled(sideBySide).fixedSize()
                Picker("Layout", selection: $sideBySide) {
                    Text("Unified").tag(false)
                    Text("Side by Side").tag(true)
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .fixedSize()
            }
            .font(.ui(.callout))
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            Divider()
            if files.isEmpty {
                if tree.changes == .loading { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity) } else {
                    ContentUnavailableView("No Changes", systemImage: "checkmark.circle")
                }
            } else {
                GeometryReader { room in
                    ScrollView(.vertical) {
                        LazyVStack(alignment: .leading, spacing: 0, pinnedViews: .sectionHeaders) {
                            ForEach(files) { file in
                                Section {
                                    if !folded.contains(file.path) {
                                        FileDiffView(file: file, task: task, sideBySide: sideBySide, wraps: wraps || sideBySide, width: room.size.width)
                                    }
                                } header: { header(file, tree) }
                            }
                        }
                    }
                }
            }
        }
    }

    private func header(_ file: ChangedFile, _ tree: Worktree) -> some View {
        HStack(spacing: 7) {
            Button {
                if folded.remove(file.path) == nil { folded.insert(file.path) }
            } label: {
                Image(systemName: "chevron.down").imageScale(.small).rotationEffect(.degrees(folded.contains(file.path) ? -90 : 0))
            }
            .buttonStyle(.plain)
            .accessibilityLabel(folded.contains(file.path) ? "Show \(file.path)" : "Hide \(file.path)")
            Toggle("Stage \(file.path)", isOn: Binding(get: { file.staged }, set: { on in app.perform { try await app.worktree.stage([file.path], on) } }))
                .labelsHidden()
                .help(file.staged ? "Staged" : "Stage")
            StatusMark(status: file.status)
            Text((tree.diffs[file.path]?.oldPath).map { "\($0) → \(file.path)" } ?? file.path).font(.ui(.callout).weight(.medium)).lineLimit(1).truncationMode(.middle)
            Spacer()
            if file.status != "deleted" { Button("Open File") { app.openFile(file.path) }.buttonStyle(.link) }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 6)
        .background(.bar)
        .overlay(alignment: .bottom) { Divider() }
        .contextMenu { FileActions(path: file.path, status: file.status, task: task) }
    }
}

private struct FileDiffView: View {
    @Environment(AppModel.self) private var app
    let file: ChangedFile
    let task: TaskItem
    let sideBySide: Bool
    let wraps: Bool
    let width: CGFloat

    @State private var diff: FileDiff?
    @State private var colors = FileDiff.Colors()
    @State private var failure: String?
    @State private var hasRead = false
    @State private var showsAll = false
    /// Where a note is being written: the first line picked, and the last.
    @State private var picked: (hunk: FileDiff.Hunk.ID, from: Int, to: Int)?
    @State private var note = ""

    /// More lines than this wait for a click: they would take seconds to lay out, and are rarely read.
    private static let mostLines = 2500

    var body: some View {
        Group {
            if let diff {
                if diff.isBinary { hint("Binary file") } else if diff.hunks.isEmpty {
                    hint(diff.notes.isEmpty ? "No lines changed" : diff.notes.joined(separator: ", "))
                } else if diff.count > Self.mostLines, !showsAll {
                    HStack {
                        Text("\(diff.count.formatted()) lines").foregroundStyle(.secondary)
                        Button("Show") { showsAll = true }
                    }
                    .padding(14)
                } else if wraps {
                    content(diff)
                } else {
                    ScrollView(.horizontal) { content(diff).frame(minWidth: width, alignment: .leading) }
                }
            } else if let failure { hint(failure) } else if hasRead { hint("Nothing to show") } else { ProgressView().controlSize(.small).padding(14) }
        }
        .task(id: "\(app.worktree.version) \(file.path)") {
            do {
                let new = try await app.worktree.diff(of: file.path)
                if new != diff { (diff, picked) = (new, nil) }
                failure = nil
            } catch { failure = error.localizedDescription }
            hasRead = true
        }
        .task(id: diff) {
            guard let diff, diff.count <= Self.mostLines, let syntax = Syntax(language: Syntax.language(path: diff.path)) else { return colors = .init() }
            let new = await Task.detached { FileDiff.Colors(diff, syntax) }.value
            if !Task.isCancelled { colors = new }
        }
    }

    private func hint(_ text: String) -> some View { Text(text).font(.ui(.callout)).foregroundStyle(.secondary).padding(14) }

    private func content(_ diff: FileDiff) -> some View {
        LazyVStack(alignment: .leading, spacing: 0) {
            ForEach(diff.hunks) { hunk in
                HStack(spacing: 8) {
                    Text("@@ \(hunk.range) @@").foregroundStyle(.secondary)
                    Text(hunk.context).foregroundStyle(.tertiary).lineLimit(1)
                    Spacer(minLength: 0)
                    Menu("Hunk actions", systemImage: "ellipsis") {
                        Button("Add to Chat") { app.send(toChat: hunk.text, about: "From the changes in \(file.path):", language: "diff") }
                        Button("Copy") { NSPasteboard.general.copy(hunk.text) }
                    }
                    .labelStyle(.iconOnly).menuStyle(.button).buttonStyle(.borderless).menuIndicator(.hidden).fixedSize()
                }
                .font(.code(.caption))
                .padding(.horizontal, 12)
                .padding(.vertical, 3)
                .frame(maxWidth: width, alignment: .leading)
                .background(.quaternary.opacity(0.5))
                if sideBySide {
                    ForEach(hunk.pairs) { pair in
                        HStack(alignment: .top, spacing: 0) {
                            half(pair.old, hunk, .old)
                            Divider()
                            half(pair.new, hunk, .new)
                        }
                        below([pair.old?.id, pair.new?.id].compactMap { $0 }, hunk)
                    }
                } else {
                    ForEach(hunk.lines) { line in
                        row(line, hunk)
                        below([line.id], hunk)
                    }
                }
            }
        }
        .font(.code(.callout))
        .padding(.bottom, 10)
    }

    @ViewBuilder private func half(_ line: FileDiff.Line?, _ hunk: FileDiff.Hunk, _ side: FileDiff.Side) -> some View {
        Group {
            if let line {
                HStack(alignment: .top, spacing: 0) {
                    number(side == .old ? line.old : line.new, line, hunk)
                    text(line)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(tint(line, hunk))
            } else {
                Rectangle().fill(.quaternary.opacity(0.3))
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
    }

    private func row(_ line: FileDiff.Line, _ hunk: FileDiff.Hunk) -> some View {
        HStack(alignment: .top, spacing: 0) {
            number(line.old, line, hunk)
            number(line.new, line, hunk)
            Text(line.kind == .added ? "+" : line.kind == .removed ? "-" : " ").foregroundStyle(.secondary).frame(width: 14)
            text(line)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(tint(line, hunk))
    }

    /// The line's number, which picks the line for a note. With Shift it picks up to that line.
    private func number(_ number: Int?, _ line: FileDiff.Line, _ hunk: FileDiff.Hunk) -> some View {
        Button { pick(line, hunk) } label: {
            Text(number.map(String.init) ?? "").foregroundStyle(.tertiary).frame(width: 44, alignment: .trailing).padding(.trailing, 6).contentShape(.rect)
        }
        .buttonStyle(.plain)
        .help("Write a note. Shift-click picks more lines.")
        .accessibilityLabel(number.map { "Write a note on line \($0)" } ?? "Write a note")
        .accessibilityHidden(number == nil)
    }

    private func text(_ line: FileDiff.Line) -> some View {
        Text(colored(line))
            .textSelection(.enabled)
            .fixedSize(horizontal: !wraps, vertical: true)
            .padding(.trailing, 12)
            .help(line.endsFile ? "No line break at the end of the file" : "")
    }

    private func colored(_ line: FileDiff.Line) -> AttributedString {
        // An empty line still takes its height.
        guard !line.text.isEmpty else { return " " }
        let text = NSMutableAttributedString(string: line.text)
        for token in colors.tokens(of: line) { text.addAttribute(.foregroundColor, value: token.kind.color, range: token.range) }
        if let edited = line.edited {
            text.addAttribute(.backgroundColor, value: (line.kind == .added ? Look.color("diff-added-foreground", .systemGreen) : Look.color("diff-removed-foreground", .systemRed)).withAlphaComponent(0.3), range: NSRange(edited))
        }
        return AttributedString(text)
    }

    private func tint(_ line: FileDiff.Line, _ hunk: FileDiff.Hunk) -> Color {
        if let picked, picked.hunk == hunk.id, pickedLines(hunk).contains(where: { $0.id == line.id }) { return Look.accent.opacity(0.22) }
        switch line.kind {
        case .added: return Look.themed("diff-added", .clear) ?? .green.opacity(0.12)
        case .removed: return Look.themed("diff-removed", .clear) ?? .red.opacity(0.12)
        case .same: return .clear
        }
    }

    // MARK: Notes

    private func pick(_ line: FileDiff.Line, _ hunk: FileDiff.Hunk) {
        if let old = picked, old.hunk == hunk.id, NSEvent.modifierFlags.contains(.shift) {
            picked = (hunk.id, min(old.from, line.id), max(old.from == old.to ? old.from : old.to, line.id))
        } else {
            picked = picked.map { $0.hunk == hunk.id && $0.to == line.id && note.isEmpty } == true ? nil : (hunk.id, line.id, line.id)
        }
    }

    /// A note stands on one side: the side of its last line.
    private func pickedLines(_ hunk: FileDiff.Hunk) -> [FileDiff.Line] {
        guard let picked, picked.hunk == hunk.id, let last = hunk.lines.first(where: { $0.id == picked.to }) else { return [] }
        return hunk.lines.filter { ($0.id >= picked.from && $0.id <= picked.to) && ($0.kind == .same || last.kind == .same || $0.side == last.side) }
    }

    /// What stands under a line: its notes, and the one being written.
    @ViewBuilder private func below(_ ids: [Int], _ hunk: FileDiff.Hunk) -> some View {
        let lines = hunk.lines.filter { ids.contains($0.id) }
        let notes = app.review.notes(task.id).filter { note in
            note.path == file.path && note.line != nil && lines.contains { ($0.kind == .same || $0.side == note.side) && (note.side == .old ? $0.old : $0.new) == note.endLine ?? note.line }
        }
        ForEach(notes) { NoteView(note: $0, task: task).frame(maxWidth: width, alignment: .leading) }
        if let picked, picked.hunk == hunk.id, ids.contains(picked.to) {
            VStack(alignment: .trailing, spacing: 6) {
                TextField("Note for the agent", text: $note, axis: .vertical).lineLimit(2...8).textFieldStyle(.roundedBorder).font(.ui(.body))
                HStack {
                    Button("Cancel", role: .cancel) { (self.picked, note) = (nil, "") }
                    Button("Add Note") {
                        app.review.add(ReviewNote(path: file.path, lines: pickedLines(hunk), body: note), to: task.id)
                        (self.picked, note) = (nil, "")
                    }
                    .keyboardShortcut(.return, modifiers: .command)
                    .disabled(note.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
            .padding(10)
            .frame(maxWidth: min(width, 640))
        }
    }
}

private struct NoteView: View {
    @Environment(AppModel.self) private var app
    let note: ReviewNote
    let task: TaskItem
    @State private var text: String?

    var body: some View {
        HStack(alignment: .top, spacing: 8) {
            Image(systemName: "text.bubble").accessibilityHidden(true).foregroundStyle(.tint)
            if let text {
                TextField("Note", text: Binding(get: { text }, set: { self.text = $0 }), axis: .vertical).lineLimit(1...8).textFieldStyle(.roundedBorder)
                Button("Save") {
                    app.review.change(note.id, in: task.id, to: text)
                    self.text = nil
                }
                .disabled(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            } else {
                Text(note.body).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading)
                Button("Edit", systemImage: "pencil") { text = note.body }.labelStyle(.iconOnly).buttonStyle(.borderless)
                Button("Delete note", systemImage: "trash") { app.review.remove([note.id], from: task.id) }.labelStyle(.iconOnly).buttonStyle(.borderless)
            }
        }
        .font(.ui(.body))
        .padding(10)
        .background(.background.secondary, in: .rect(cornerRadius: 8))
        .overlay { RoundedRectangle(cornerRadius: 8).strokeBorder(.separator) }
        .padding(.horizontal, 12)
        .padding(.vertical, 5)
    }
}
