import SmindKit
import SwiftUI

/// A text of several lines in a form.
struct LongField: View {
    let title: String
    var help = ""
    @Binding var text: String
    var height: CGFloat = 80

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title)
            if !help.isEmpty { Text(help).font(.ui(.caption)).foregroundStyle(.secondary) }
            TextEditor(text: $text)
                .font(.ui(.body))
                .scrollContentBackground(.hidden)
                .padding(4)
                .frame(height: height)
                .background(.quaternary.opacity(0.4), in: .rect(cornerRadius: 6))
                .accessibilityLabel(title)
        }
    }
}

/// Saves what was typed, or lets go of it.
private struct SaveRow: View {
    let doing: Doing
    let isChanged: Bool
    let problem: String?
    let revert: () -> Void
    let save: () -> Void

    var body: some View {
        if isChanged {
            HStack {
                if let problem { Text(problem).foregroundStyle(.orange) } else { Text("Not saved yet").foregroundStyle(.secondary) }
                if doing.isBusy { ProgressView().controlSize(.small) }
                Spacer()
                Button("Revert", action: revert).disabled(doing.isBusy)
                Button("Save", action: save).buttonStyle(.borderedProminent).disabled(problem != nil || doing.isBusy)
            }
        }
        ErrorText(doing.errors["save"])
    }
}

/// Word for word what an agent gets.
private struct PromptPreview: View {
    let text: String
    let empty: String

    var body: some View {
        if text.isEmpty {
            Text(empty).foregroundStyle(.secondary)
        } else {
            ScrollView { Text(text).font(.code(.caption)).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading) }.frame(maxHeight: 220)
        }
    }
}

// MARK: - Memory

/// What agents remember in a project, for the user to look over.
struct MemoryPage: View {
    @State private var isPending = false
    @State private var typed = ""
    @State private var query = ""

    private struct Entries { var shown: [MemoryEntry]; var pending: Int }

    var body: some View {
        ProjectPage(topics: ["memory."], input: "\(isPending)/\(query)") { client, project in
            let memory = AgentMemory(client)
            async let shown = memory.entries(in: project, status: isPending ? "pending" : "active", query: query)
            async let pending = memory.entries(in: project, status: "pending", query: "").count
            return try await Entries(shown: shown, pending: pending)
        } content: { entries, project, source in
            Form {
                NewMemory(project: project, source: source)
                Section {
                    Picker("Show", selection: $isPending) {
                        Text("In use").tag(false)
                        Text(entries.pending > 0 ? "Waiting for you (\(entries.pending))" : "Waiting for you").tag(true)
                    }
                    .pickerStyle(.segmented)
                    ForEach(entries.shown) { MemoryRow(entry: $0, source: source) }
                    if entries.shown.isEmpty {
                        Text(!query.isEmpty ? "Nothing has all of these words." : isPending ? "Nothing waits. Agents ask before they keep a decision." : "Nothing yet. Agents add to it as they work, and so can you.")
                            .foregroundStyle(.secondary)
                    }
                }
            }
            .formStyle(.grouped)
        }
        .searchable(text: $typed, prompt: "Search the memory")
        .task(id: typed) {
            try? await Task.sleep(for: .milliseconds(250))
            if !Task.isCancelled { query = typed.trimmingCharacters(in: .whitespaces) }
        }
    }
}

private struct NewMemory: View {
    @Environment(AppModel.self) private var app
    let project: Int64
    let source: PageSource
    @State private var kind = MemoryEntry.Kind.fact
    @State private var doing = Doing()

    var body: some View {
        let key = "memory/\(app.connections.selectedID)/\(project)", text = app.hub.unsaved.value(key, as: String.self) ?? ""
        Section {
            TextField("New entry", text: Binding { text } set: { app.hub.unsaved.set($0.isEmpty ? nil : $0, for: key) }, prompt: Text("Something every new chat here should know"), axis: .vertical)
                .lineLimit(1...6)
            HStack {
                Picker("Kind", selection: $kind) { ForEach(MemoryEntry.Kind.known, id: \.self) { Text($0.title).tag($0) } }.labelsHidden().fixedSize()
                Spacer()
                if text.utf8.count > AgentMemory.longest { Text("\(text.utf8.count) of \(AgentMemory.longest) bytes").foregroundStyle(.orange) }
                Button("Add") {
                    Task {
                        if await doing.run("add", { try await AgentMemory(source.client).add(kind, text, in: project) }) {
                            // Typed on in the meantime, it stays.
                            if app.hub.unsaved.value(key) == text { app.hub.unsaved.set(String?.none, for: key) }
                            source.reload()
                        }
                    }
                }
                .disabled(text.allSatisfy(\.isWhitespace) || text.utf8.count > AgentMemory.longest || doing.isBusy)
            }
            ErrorText(doing.errors["add"])
        } footer: {
            Text("What you add is in use at once.").foregroundStyle(.secondary)
        }
    }
}

private struct MemoryRow: View {
    @Environment(AppModel.self) private var app
    let entry: MemoryEntry
    let source: PageSource
    @State private var doing = Doing()
    @State private var draft: (of: MemoryEntry, kind: MemoryEntry.Kind, body: String)?
    @State private var isDeleting = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Pill(text: entry.kind.title)
                if entry.scope == "task" { Pill(text: entry.taskId.flatMap { app.sidebar.task($0)?.title } ?? "One task") }
                if entry.isPending { Pill(text: "Waits for you", tone: .warning) }
            }
            if let draft {
                Picker("Kind", selection: Binding { draft.kind } set: { self.draft?.kind = $0 }) { ForEach(MemoryEntry.Kind.known, id: \.self) { Text($0.title).tag($0) } }.fixedSize()
                TextField("Entry", text: Binding { draft.body } set: { self.draft?.body = $0 }, axis: .vertical).labelsHidden().lineLimit(1...10).textFieldStyle(.roundedBorder)
            } else {
                Text(entry.body).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            }
            HStack {
                Text(author).font(.ui(.caption)).foregroundStyle(.secondary)
                Spacer()
                if let draft {
                    Button("Cancel") { self.draft = nil }
                    Button("Save") {
                        act { try await $0.change(draft.of, to: draft.kind, draft.body) } then: { self.draft = nil }
                    }
                    .disabled(draft.body.allSatisfy(\.isWhitespace) || draft.body.utf8.count > AgentMemory.longest)
                } else {
                    if entry.isPending { Button("Approve") { act { try await $0.approve(entry) } } }
                    Button("Edit") { draft = (entry, entry.kind == .other ? .fact : entry.kind, entry.body) }
                    Button("Delete…") { isDeleting = true }
                }
            }
            .controlSize(.small)
            .disabled(doing.isBusy)
            ErrorText(doing.errors["act"])
        }
        .confirmationDialog("Delete this entry?", isPresented: $isDeleting) {
            Button("Delete", role: .destructive) { act { try await $0.delete(entry.id) } }
        } message: {
            Text("It goes with its history and cannot come back. New chats no longer read it.")
        }
    }

    private var author: String {
        let who = entry.isMine ? "You" : entry.authorTask.map { "An agent in “\(app.sidebar.task($0)?.title ?? "a task that is gone")”" } ?? entry.author
        return who + (entry.updatedAt.map { ", \($0.formatted(.relative(presentation: .named)))" } ?? "")
    }

    private func act(_ work: @escaping @MainActor (AgentMemory) async throws -> Void, then: @escaping @MainActor () -> Void = {}) {
        Task {
            if await doing.run("act", { try await work(AgentMemory(source.client)) }) {
                then()
                source.reload()
            }
        }
    }
}

// MARK: - What a new chat is told

struct AgentContextPage: View {
    var body: some View {
        ProjectPage(topics: ["workspace."]) { try await AgentContextView.read($0, project: $1, draft: nil) } content: { AgentContextForm(saved: $0, project: $1, source: $2) }
    }
}

struct AgentContextForm: View {
    @Environment(AppModel.self) private var app
    let saved: AgentContextView
    let project: Int64
    let source: PageSource
    @State private var doing = Doing()
    @State private var preview: String?

    private var key: String { "context/\(app.connections.selectedID)/\(project)" }
    private var draft: AgentContext { app.hub.unsaved.value(key) ?? saved.context }
    private func binding<T>(_ path: WritableKeyPath<AgentContext, T>) -> Binding<T> {
        Binding { draft[keyPath: path] } set: { value in
            var next = draft
            next[keyPath: path] = value
            app.hub.unsaved.set(next == saved.context ? nil : next, for: key)
        }
    }

    var body: some View {
        let draft = draft, problem = saved.problem(draft)
        Form {
            Section {
                LongField(title: "Notes", help: "Conventions, commands to use, folders not to touch. \(draft.notes.utf8.count) of \(saved.maxNotesBytes) bytes.", text: binding(\.notes), height: 130)
            } footer: {
                Text("Every new chat here starts with them. Agents cannot change them.").foregroundStyle(.secondary)
            }
            Section {
                Toggle("Tell new chats how the project looks now", isOn: binding(\.snapshot))
                Group {
                    Toggle("Branch and number of changed files", isOn: binding(\.git))
                    Toggle("Folders, two levels deep", isOn: binding(\.tree))
                    Toggle("Commands to build, test and lint", isOn: binding(\.commands))
                    TextField("At most this many bytes", value: binding(\.byteCap), format: .number.grouping(.never))
                }
                .disabled(!draft.snapshot)
            } footer: {
                Text("Agents then look around less. Later turns do not get it again.").foregroundStyle(.secondary)
            }
            Section { SaveRow(doing: doing, isChanged: draft != saved.context, problem: problem, revert: { app.hub.unsaved.set(AgentContext?.none, for: key) }) { save(draft) } }
            Section("Before the First Message") {
                PromptPreview(text: draft == saved.context ? saved.preview : preview ?? saved.preview, empty: "Nothing. New chats start with your message alone.")
            }
        }
        .formStyle(.grouped)
        .task(id: draft) {
            guard draft != saved.context, problem == nil else { return preview = nil }
            try? await Task.sleep(for: .milliseconds(300))
            guard !Task.isCancelled else { return }
            if let view = try? await AgentContextView.read(source.client, project: project, draft: draft), !Task.isCancelled { preview = view.preview }
        }
    }

    private func save(_ draft: AgentContext) {
        Task {
            if await doing.run("save", { try await AgentContextView.save(source.client, project: project, draft) }) {
                if app.hub.unsaved.value(key) == draft { app.hub.unsaved.set(AgentContext?.none, for: key) }
                source.reload()
            }
        }
    }
}

struct CompanyPage: View {
    var body: some View {
        DaemonPage(topics: ["company."]) { try await CompanyView.read($0) } content: { CompanyForm(saved: $0, source: $1) }
    }
}

struct CompanyForm: View {
    @Environment(AppModel.self) private var app
    let saved: CompanyView
    let source: PageSource
    @State private var doing = Doing()

    var body: some View {
        let key = "company/\(app.connections.selectedID)", draft = app.hub.unsaved.value(key, as: CompanyProfile.self) ?? saved.profile
        Form {
            Section {
                ForEach(CompanyProfile.fields, id: \.title) { field in
                    LongField(title: field.title, help: field.help, text: Binding { draft[keyPath: field.path] } set: { text in
                        var next = app.hub.unsaved.value(key, as: CompanyProfile.self) ?? saved.profile
                        next[keyPath: field.path] = text
                        app.hub.unsaved.set(next == saved.profile ? nil : next, for: key)
                    }, height: 56)
                }
            } footer: {
                Text("Every new chat in every project starts with it, before the project's own notes. Empty fields are left out. Agents cannot change it.").foregroundStyle(.secondary)
            }
            Section {
                SaveRow(doing: doing, isChanged: draft != saved.profile, problem: saved.problem(draft), revert: { app.hub.unsaved.set(CompanyProfile?.none, for: key) }) {
                    Task {
                        if await doing.run("save", { try await CompanyView.save(source.client, draft) }) {
                            if app.hub.unsaved.value(key) == draft { app.hub.unsaved.set(CompanyProfile?.none, for: key) }
                            source.reload()
                        }
                    }
                }
            }
            Section {
                PromptPreview(text: saved.preview, empty: "Nothing. New chats start without it.")
            } header: {
                Text("Before the First Message")
            } footer: {
                Text("As saved. A new chat gets \(saved.promptCapBytes) bytes of it at most.").foregroundStyle(.secondary)
            }
        }
        .formStyle(.grouped)
    }
}
