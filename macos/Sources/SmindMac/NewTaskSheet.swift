import SmindKit
import SwiftUI

struct NewTaskSheet: View {
    @Environment(AppModel.self) private var app
    let parent: TaskItem?
    @State private var workspaceID: Int64
    @State private var spaceID: Int64?
    @State private var title = ""
    @State private var prompt = ""
    @State private var profileID: Int64?
    @State private var hosts: [HostTarget] = []
    @State private var hostID: String?
    @State private var projects: [RemoteProject]?
    @State private var projectID: Int64?
    @State private var provider = ""
    @State private var model = ""
    @State private var remoteError: String?
    @State private var usesWorktree = true
    @State private var start = Start.head
    @State private var branch: Branch?
    @State private var checksOut = false
    @State private var pullRequest: ForgeItem?
    @State private var issue: ForgeItem?
    @State private var stacksOnParent = true
    @State private var branches: BranchList?
    @FocusState private var isTitleFocused: Bool

    private enum Start: CaseIterable { case head, branch, pullRequest, issue }

    init(workspaceID: Int64, spaceID: Int64?, parent: TaskItem?) {
        self.parent = parent
        _workspaceID = State(initialValue: workspaceID)
        _spaceID = State(initialValue: spaceID)
    }

    var body: some View {
        let workspace = app.sidebar.workspace(workspaceID)
        let hasGit = workspace?.hasGit != false
        let spaces = app.sidebar.spaces(in: workspaceID)
        ActionSheet(
            title: parent.map { "New sub-task of “\($0.title)”" } ?? "New task", action: "Create Task", isEnabled: isComplete
        ) {
            if let parent, let host { try await create(on: host, under: parent) } else { try await create(hasGit: hasGit) }
            return true
        } content: {
            Form {
                TextField("Title", text: $title).focused($isTitleFocused)
                TextField("First message", text: $prompt, prompt: Text(host == nil ? "Optional" : "What the task should do"), axis: .vertical)
                    .lineLimit(3...8)
                if parent != nil, !hosts.isEmpty { hostPicker }
                if let host { remoteFields(host) }
                if host == nil, !app.chat.options.profiles.isEmpty {
                    Picker("Profile", selection: $profileID) {
                        Text("As last used").tag(Int64?.none)
                        ForEach(app.chat.options.profiles.filter { $0.available != false }) { Text($0.name).tag(Optional($0.id)) }
                    }
                }
                if parent == nil, app.sidebar.sections.count > 1 {
                    Picker("Workspace", selection: $workspaceID) {
                        ForEach(app.sidebar.sections) { Text($0.workspace.title).tag($0.id) }
                    }
                    .onChange(of: workspaceID) {
                        spaceID = nil
                        branch = nil
                        pullRequest = nil
                        issue = nil
                    }
                }
                if host == nil, !spaces.isEmpty {
                    Picker("Space", selection: $spaceID) {
                        Text("No Space").tag(Int64?.none)
                        ForEach(spaces) { Text($0.title).tag(Optional($0.id)) }
                    }
                }
                if host != nil {
                    EmptyView()
                } else if hasGit {
                    if usesWorktree {
                        if let parent { base(parent) } else { startPicker }
                    }
                    Toggle("Work in a git worktree", isOn: $usesWorktree)
                    if !usesWorktree { note("Runs in a scratch folder, without a branch or a list of changes.") }
                } else {
                    note("Runs directly in the workspace's folder.")
                }
            }
            if hasGit, usesWorktree, parent == nil, host == nil { choice }
        }
        .onAppear { isTitleFocused = true }
        // Add Project hands over to this sheet inside of one window. The field of the sheet that left is still the first
        // responder when this one appears, and the focus set above is lost with it, which left the window itself.
        .task {
            try? await Task.sleep(for: .milliseconds(120))
            if !isTitleFocused { isTitleFocused = true }
        }
        .task { if parent != nil { hosts = await app.sidebar.hosts() } }
        .task(id: workspaceID) {
            branches = nil
            branches = try? await app.sidebar.branches(in: workspaceID)
        }
    }

    private var host: HostTarget? { hosts.first { $0.hostId == hostID } }

    private var hostPicker: some View {
        Picker("Runs on", selection: $hostID) {
            Text("This Mac").tag(String?.none)
            ForEach(hosts) { host in
                Text(host.create ? host.alias : "\(host.alias) (\(host.reason ?? "cannot start tasks there"))")
                    .tag(Optional(host.hostId))
                    .selectionDisabled(!host.create)
            }
        }
    }

    /// Another computer starts the task at once, so it needs everything up front.
    @ViewBuilder private func remoteFields(_ host: HostTarget) -> some View {
        Picker("Project on \(host.alias)", selection: $projectID) {
            Text(projects == nil ? "Loading…" : "Choose…").tag(Int64?.none)
            ForEach(projects ?? []) { Text($0.name).tag(Optional($0.id)) }
        }
        .task(id: host.hostId) {
            projects = nil
            projectID = nil
            remoteError = nil
            do { projects = try await app.sidebar.projects(on: host) } catch { remoteError = error.localizedDescription }
            if provider.isEmpty, let first = app.chat.options.provider ?? app.chat.options.providers.first { choose(first) }
        }
        if let remoteError { Text(remoteError).foregroundStyle(.trouble) }
        Picker("Agent", selection: Binding(get: { provider }, set: { id in
            if let found = app.chat.options.provider(id) { choose(found) }
        })) {
            ForEach(app.chat.options.providers) { Text($0.label).tag($0.id) }
        }
        TextField("Model", text: $model)
        note("\(host.alias) runs it straight away under its own permission rules. It shows under this task, read-only.")
    }

    private func choose(_ new: Provider) {
        provider = new.id
        model = new.defaultModel ?? new.models?.first { $0.default == true }?.id ?? new.models?.first?.id ?? ""
    }

    private func create(on host: HostTarget, under parent: TaskItem) async throws {
        guard let projectID else { return }
        try await app.sidebar.create(RemoteTask(
            host: host.hostId, workspaceId: projectID, provider: provider, model: model.trimmingCharacters(in: .whitespaces),
            title: title.trimmingCharacters(in: .whitespacesAndNewlines), prompt: prompt.trimmingCharacters(in: .whitespacesAndNewlines),
            parentTaskId: parent.id
        ))
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.ui(.callout)).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
    }

    private var baseName: String { branches?.defaultBase.flatMap { $0.isEmpty ? nil : $0 } ?? "the workspace default" }

    @ViewBuilder private func base(_ parent: TaskItem) -> some View {
        if let parentBranch = parent.branch, parent.hasGit, !parentBranch.isEmpty {
            Picker("Base", selection: $stacksOnParent) {
                Text("Parent branch (\(parentBranch))").tag(true)
                Text("Default base (\(baseName))").tag(false)
            }
            note(stacksOnParent
                ? "Starts at the parent's last commit. Its uncommitted work is not included."
                : "Starts at \(baseName), not stacked on the parent.")
        } else {
            note("The parent has no branch yet, so this starts from \(baseName).")
        }
    }

    @ViewBuilder private var startPicker: some View {
        Picker("Start from", selection: $start) {
            Text("Workspace HEAD").tag(Start.head)
            Text("Branch").tag(Start.branch)
            Text("Pull Request").tag(Start.pullRequest)
            Text("Issue").tag(Start.issue)
        }
        if start == .head { note("A new branch from \(baseName).") }
    }

    @ViewBuilder private var choice: some View {
        switch start {
        case .head: EmptyView()
        case .branch:
            if let branch {
                Picked(title: branch.ref) { self.branch = nil }
                Picker("Use it as", selection: $checksOut) {
                    Text("Start of a new branch").tag(false)
                    Text("The task's own branch").tag(true)
                }
                .pickerStyle(.radioGroup)
                .labelsHidden()
            } else {
                SearchList(prompt: "Search branches", id: \Branch.self, key: workspaceID) { query in
                    try await app.sidebar.branches(in: workspaceID, matching: query).branches ?? []
                } row: { item in
                    Text(item.name).lineLimit(1).truncationMode(.middle)
                    Spacer()
                    if item.remote == "origin" { Text("origin").foregroundStyle(.secondary) }
                    if let ahead = item.ahead, ahead > 0 { Text("+\(ahead)").foregroundStyle(.secondary) }
                    if let behind = item.behind, behind > 0 { Text("−\(behind)").foregroundStyle(.secondary) }
                } pick: { branch = $0 }
            }
        case .pullRequest: forge(.pullRequest, $pullRequest)
        case .issue: forge(.issue, $issue)
        }
    }

    @ViewBuilder private func forge(_ kind: ForgeItem.Kind, _ picked: Binding<ForgeItem?>) -> some View {
        if let item = picked.wrappedValue {
            Picked(title: "#\(item.number) \(item.title)") { picked.wrappedValue = nil }
            if item.fromFork == true { note("From a fork: setup scripts do not run on their own.") }
        } else {
            SearchList(
                prompt: kind == .issue ? "Search issues" : "Search pull requests", id: \ForgeItem.id, key: workspaceID
            ) { query in
                try await app.sidebar.search(kind, in: workspaceID, matching: query)
            } row: { item in
                Text("#\(item.number)").foregroundStyle(.secondary)
                Text(item.title).lineLimit(1)
                Spacer()
                if item.fromFork == true { Text("fork").foregroundStyle(.caution) }
            } pick: { item in
                picked.wrappedValue = item
                if title.isEmpty { title = item.title }
            }
            // The two lists look alike to SwiftUI, and one must not keep the other's rows.
            .id(kind)
        }
    }

    private var isComplete: Bool {
        guard !title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return false }
        if host != nil {
            return projectID != nil && !provider.isEmpty && !model.trimmingCharacters(in: .whitespaces).isEmpty
                && !prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        }
        guard parent == nil, usesWorktree, app.sidebar.workspace(workspaceID)?.hasGit != false else { return true }
        return switch start {
        case .head: true
        case .branch: branch != nil
        case .pullRequest: pullRequest != nil
        case .issue: issue != nil
        }
    }

    private func create(hasGit: Bool) async throws {
        var new = NewTask(workspaceID: workspaceID, title: title)
        new.spaceID = spaceID
        new.parentID = parent?.id
        // A folder without git has no choice to make: the daemon knows what to do there.
        new.usesWorktree = usesWorktree || !hasGit
        if hasGit, usesWorktree {
            if let parent {
                if let own = parent.branch, parent.hasGit, !own.isEmpty {
                    // Without a base the daemon stacks on the parent, so an unknown default must not pass in silence.
                    var ref: String? = own
                    if !stacksOnParent { ref = try await app.sidebar.branches(in: workspaceID).defaultRef }
                    guard let ref else { throw ConnectError.unexpected("The workspace has no default base branch.") }
                    new.start = .base(ref)
                }
            } else {
                switch start {
                case .branch: if let branch { new.start = checksOut ? .checkout(branch.name) : .base(branch.ref) }
                case .pullRequest: if let pullRequest { new.start = .pullRequest(pullRequest.number) }
                case .head, .issue: break
                }
            }
        }
        let task = try await app.sidebar.create(new)
        let message = prompt.trimmingCharacters(in: .whitespacesAndNewlines)
        let origin = start == .issue && parent == nil ? issue?.prompt : nil
        if !message.isEmpty {
            app.chat.start([origin, message].compactMap { $0 }.joined(separator: "\n\n"), in: task.id, profileID: profileID)
        } else if let origin {
            app.chat.setDraft(origin, for: .task(task.id))
        }
        app.hub.open(task: task.id)
    }
}

private struct Picked: View {
    let title: String
    let change: () -> Void

    var body: some View {
        HStack {
            Text(title).lineLimit(1).truncationMode(.middle)
            Spacer()
            Button("Change", action: change).buttonStyle(.link)
        }
        .padding(8)
        .background(.quaternary.opacity(0.5), in: .rect(cornerRadius: 6))
    }
}

/// A search field over a list the daemon fills.
struct SearchList<Item, ID: Hashable, Row: View>: View {
    let prompt: String
    let id: KeyPath<Item, ID>
    /// Loads again when it changes.
    let key: Int64
    let load: @MainActor (String) async throws -> [Item]
    @ViewBuilder let row: (Item) -> Row
    let pick: (Item) -> Void
    @State private var query = ""
    @State private var items: [Item] = []
    @State private var isLoading = true
    @State private var error: String?

    var body: some View {
        VStack(spacing: 6) {
            TextField(prompt, text: $query, prompt: Text(prompt)).labelsHidden().textFieldStyle(.roundedBorder)
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    ForEach(items, id: id) { item in
                        Button { pick(item) } label: {
                            HStack(spacing: 6) { row(item) }
                                .padding(.horizontal, 8)
                                .padding(.vertical, 5)
                                .contentShape(.rect)
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            .frame(height: 170)
            .background(.background.secondary, in: .rect(cornerRadius: 6))
            .overlay {
                if let error {
                    Text(error).foregroundStyle(.trouble).padding()
                } else if isLoading, items.isEmpty {
                    ProgressView().controlSize(.small)
                } else if items.isEmpty {
                    Text("Nothing found").foregroundStyle(.secondary)
                }
            }
        }
        .task(id: "\(key) \(query)") {
            isLoading = true
            // Wait until typing pauses.
            if !query.isEmpty { try? await Task.sleep(for: .milliseconds(300)) }
            guard !Task.isCancelled else { return }
            do {
                let found = try await load(query)
                guard !Task.isCancelled else { return }
                items = found
                error = nil
            } catch {
                guard !Task.isCancelled else { return }
                self.error = error.localizedDescription
            }
            isLoading = false
        }
    }
}
