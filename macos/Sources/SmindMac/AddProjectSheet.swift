import AppKit
import SmindKit
import SwiftUI

struct AddProjectSheet: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss

    enum Method: String, CaseIterable {
        case open = "Open Folder", new = "New Folder", clone = "Clone", past = "Past Sessions"
    }

    @State private var method = Method.open
    @State private var path = ""
    @State private var title = ""
    @State private var parent = ""
    @State private var name = ""
    @State private var usesGit = true
    @State private var url = ""
    @State private var picksRepo = false
    @State private var usesSSH = false
    @State private var past: [PastProject]?

    var body: some View {
        ActionSheet(title: "Add Project", action: action, isEnabled: isComplete) {
            try await add()
        } content: {
            Picker("From", selection: $method) {
                ForEach(Method.allCases, id: \.self) { Text($0.rawValue) }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .disabled(isCloning)
            switch method {
            case .open:
                PathField(label: "Folder", path: $path)
                TextField("Name in sMind", text: $title, prompt: Text(path.isEmpty ? "Name in sMind" : (path as NSString).lastPathComponent))
            case .new:
                PathField(label: "Inside", path: $parent)
                TextField("Folder name", text: $name)
                Toggle("Start a git repository", isOn: $usesGit)
                note("Without git, tasks work in scratch folders and there is no diff to review.")
            case .clone: cloneFields
            case .past: pastList
            }
        }
        .textFieldStyle(.roundedBorder)
        .task { parent = await app.projects.usualParent(app.sidebar.sections.map(\.workspace)) }
        .onChange(of: app.projects.clone) { _, clone in if case .done(let workspace) = clone { finish(workspace) } }
        .onDisappear {
            let projects = app.projects
            Task {
                // Closing the sheet is how a clone is called off.
                await projects.cancelClone()
                projects.forgetClone()
            }
        }
    }

    private var isCloning: Bool { if case .running = app.projects.clone { true } else { false } }

    private var action: String {
        switch method {
        case .open, .past: "Add"
        case .new: "Create"
        case .clone: isCloning ? "Cloning…" : "Clone"
        }
    }

    private var isComplete: Bool {
        switch method {
        case .open: !trim(path).isEmpty
        case .new: !trim(parent).isEmpty && !trim(name).isEmpty
        case .clone: !trim(url).isEmpty && !trim(parent).isEmpty && !trim(name).isEmpty && !isCloning
        case .past: false
        }
    }

    private func trim(_ text: String) -> String { text.trimmingCharacters(in: .whitespacesAndNewlines) }

    private func add() async throws -> Bool {
        switch method {
        case .open: try await open(trim(path))
        case .new: finish(try await app.projects.createFolder(trim(name), in: trim(parent), git: usesGit))
        case .clone: try await app.projects.startClone(url, into: trim(parent), as: trim(name))
        case .past: break
        }
        return false
    }

    private func open(_ path: String) async throws {
        // Adding a folder twice means going to it.
        let same = { (a: String, b: String) in (a as NSString).standardizingPath == (b as NSString).standardizingPath }
        if let known = app.sidebar.sections.map(\.workspace).first(where: { same($0.path, path) }) { return finish(known, isNew: false) }
        finish(try await app.projects.open(path, title: trim(title)))
    }

    /// The project is there: go on to its first task.
    private func finish(_ workspace: Workspace, isNew: Bool = true) {
        if isNew { app.hub.newProject = workspace }
        app.sidebar.reload()
        app.sheet = .newTask(workspaceID: workspace.id)
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.ui(.callout)).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder private var cloneFields: some View {
        HStack {
            TextField("Repository", text: $url, prompt: Text("https://github.com/owner/repo or owner/repo"))
                .onChange(of: url) { name = CloneSource.folderName(url) }
            Button("GitHub…") { picksRepo.toggle() }
                .popover(isPresented: $picksRepo, arrowEdge: .bottom) { repoPicker }
        }
        .disabled(isCloning)
        if let address = CloneSource.expanded(url) { note("Clones \(address)") }
        PathField(label: "Into", path: $parent).disabled(isCloning)
        TextField("Folder name", text: $name).disabled(isCloning)
        switch app.projects.clone {
        case .running(let output):
            HStack {
                ProgressView().controlSize(.small)
                Text(output.split(whereSeparator: \.isNewline).last.map(String.init) ?? "Cloning").lineLimit(1).truncationMode(.middle)
                Spacer()
                Button("Stop") { Task { await app.projects.cancelClone() } }
            }
            .font(.ui(.callout))
        case .failed(let error):
            Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.trouble).fixedSize(horizontal: false, vertical: true)
        case .done, nil: EmptyView()
        }
    }

    private var repoPicker: some View {
        VStack {
            Picker("Address", selection: $usesSSH) {
                Text("HTTPS").tag(false)
                Text("SSH").tag(true)
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            SearchList(prompt: "Search GitHub repositories", id: \ForgeRepo.fullName, key: 0) {
                try await app.projects.repos(matching: $0)
            } row: { repo in
                Image(systemName: repo.private == true ? "lock" : "book.closed").accessibilityLabel(repo.private == true ? "Private" : "Public").foregroundStyle(.secondary)
                VStack(alignment: .leading) {
                    Text(repo.fullName)
                    if let text = repo.description, !text.isEmpty { Text(text).font(.ui(.caption)).foregroundStyle(.secondary).lineLimit(1) }
                }
            } pick: { repo in
                url = usesSSH ? repo.sshUrl ?? repo.cloneUrl : repo.cloneUrl
                picksRepo = false
            }
        }
        .padding()
        .frame(width: 420)
    }

    @ViewBuilder private var pastList: some View {
        note("Folders where Claude Code, Codex and other agents worked before.")
        SearchList(prompt: "Filter folders", id: \PastProject.path, key: 1) { query in
            if past == nil { past = try await app.projects.pastProjects() }
            let query = query.trimmingCharacters(in: .whitespaces)
            return (past ?? []).filter { $0.exists && (query.isEmpty || $0.path.localizedCaseInsensitiveContains(query)) }
        } row: { project in
            VStack(alignment: .leading) {
                Text((project.path as NSString).lastPathComponent)
                Text(project.path).font(.ui(.caption)).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
            }
            Spacer()
            Text(project.alreadyWorkspace ? "Added" : "\(project.sessions) sessions").font(.ui(.caption)).foregroundStyle(.secondary)
        } pick: { project in
            app.perform { try await open(project.path) }
        }
    }
}

/// A folder on this Mac, typed or chosen.
struct PathField: View {
    let label: String
    @Binding var path: String

    var body: some View {
        HStack {
            TextField(label, text: $path, prompt: Text(label))
            Button("Choose…") {
                let panel = NSOpenPanel()
                panel.canChooseDirectories = true
                panel.canChooseFiles = false
                panel.canCreateDirectories = true
                if !path.isEmpty { panel.directoryURL = URL(fileURLWithPath: (path as NSString).expandingTildeInPath) }
                if panel.runModal() == .OK, let url = panel.url { path = url.path }
            }
        }
    }
}
