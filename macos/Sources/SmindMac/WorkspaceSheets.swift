import AppKit
import SmindKit
import SwiftUI

/// The actions of a workspace, in the menu beside its name and under a right-click.
struct WorkspaceMenu: View {
    @Environment(AppModel.self) private var app
    let workspace: Workspace

    var body: some View {
        Button("New Task…") { app.sheet = .newTask(workspaceID: workspace.id) }
        Button("New Space…") { app.sheet = .newSpace(workspace) }
        Button("Archived Tasks…") { app.sheet = .archived(workspace) }
        Divider()
        if app.isDaemonHere, !workspace.path.isEmpty {
            ForEach(Editor.installed) { editor in Button("Open in \(editor.name)") { app.open(folder: workspace.path, in: editor) } }
            Button("Reveal in Finder") { app.revealInFinder(folder: workspace.path) }
            Button("Copy Path") { NSPasteboard.general.copy(workspace.path) }
            Divider()
        }
        Button("Workspace Settings…") { app.sheet = .workspace(workspace) }
        Button("Check Readiness…") { app.sheet = .readiness(workspace) }
        Divider()
        Button("Remove from sMind…", role: .destructive) { app.sheet = .deleteWorkspace(workspace) }
    }
}

struct NewSpaceSheet: View {
    @Environment(AppModel.self) private var app
    let workspace: Workspace
    @State private var title = ""

    var body: some View {
        let title = title.trimmingCharacters(in: .whitespacesAndNewlines)
        ActionSheet(title: "New Space in \(workspace.title)", action: "Create", isEnabled: !title.isEmpty) {
            try await app.sidebar.createSpace(title, in: workspace.id)
            return true
        } content: {
            TextField("Name", text: $title).textFieldStyle(.roundedBorder)
            Text("A space groups tasks in the sidebar.").font(.ui(.callout)).foregroundStyle(.secondary)
        }
    }
}

struct DeleteSpaceSheet: View {
    @Environment(AppModel.self) private var app
    let space: Space
    /// Nil until the daemon has said.
    @State private var archived: Int?
    @State private var error: String?

    var body: some View {
        let tasks = app.sidebar.tasks(in: space)
        ActionSheet(
            title: "Delete “\(space.title)”?", action: tasks.isEmpty ? "Delete" : tasks.count == 1 ? "Delete Space and Its Task" : "Delete Space and \(tasks.count) Tasks",
            isDestructive: true, isEnabled: archived != nil
        ) {
            let gone = Set(app.sidebar.tasks(in: space).map(\.id))
            guard app.hub.mayLeave(gone, "Delete without Saving") else { return false }
            try await app.sidebar.delete(space)
            app.hub.leave(gone)
            return true
        } content: {
            VStack(alignment: .leading, spacing: 8) {
                if !tasks.isEmpty {
                    Label("Its tasks are deleted with it: " + tasks.prefix(8).map(\.title).joined(separator: ", ") + (tasks.count > 8 ? " and \(tasks.count - 8) more" : ""), systemImage: "exclamationmark.triangle.fill")
                        .foregroundStyle(.caution)
                }
                if let archived, archived > 0 { Text(archived == 1 ? "One archived task goes too." : "\(archived) archived tasks go too.") }
                if let error { ErrorText(error) }
                if tasks.isEmpty, archived == 0 { Text("No task is in it.") } else if archived != nil {
                    Text("Their chats and history go for good, and so do their worktrees. Uncommitted work is saved to the tasks' branches first. To keep a task, move it out of the space before.")
                }
            }
            .fixedSize(horizontal: false, vertical: true)
        }
        .task {
            do { archived = try await app.sidebar.archivedTasks(in: space.workspaceID).count { $0.spaceID == space.id } } catch { self.error = error.localizedDescription }
        }
    }
}

struct DeleteWorkspaceSheet: View {
    @Environment(AppModel.self) private var app
    let workspace: Workspace

    var body: some View {
        ActionSheet(title: "Remove “\(workspace.title)” from sMind?", action: "Remove", isDestructive: true) {
            let gone = Set(app.sidebar.order.filter { $0.workspaceID == workspace.id }.map(\.id))
            guard app.hub.mayLeave(gone, "Remove without Saving") else { return false }
            try await app.sidebar.delete(workspace)
            app.hub.leave(gone)
            return true
        } content: {
            Text("Its tasks, chats and history go for good. The folder at \(workspace.path) stays as it is, and uncommitted work in task worktrees is saved to their branches first.")
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

struct WorkspaceSettingsSheet: View {
    @Environment(AppModel.self) private var app
    let workspace: Workspace
    @State private var saved: WorkspaceSettings?
    @State private var settings = WorkspaceSettings()
    @State private var error: String?

    var body: some View {
        ActionSheet(title: "Settings of \(workspace.title)", action: "Save", isEnabled: saved != nil && saved != settings) {
            guard let saved else { return true }
            var new = settings
            new.defaultBase = new.defaultBase.trimmingCharacters(in: .whitespaces)
            try await app.sidebar.save(new, over: saved, of: workspace)
            return true
        } content: {
            if saved != nil { fields } else if let error {
                Text(error).foregroundStyle(.trouble)
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        }
        .task {
            do {
                let found = try await app.sidebar.settings(of: workspace)
                settings = found
                saved = found
            } catch { self.error = error.localizedDescription }
        }
    }

    @ViewBuilder private var fields: some View {
        if workspace.hasGit {
            field("Default base branch", "New tasks start from it.") {
                TextField("Branch", text: $settings.defaultBase, prompt: Text(settings.detectedBase.isEmpty ? "Found automatically" : settings.detectedBase))
                    .textFieldStyle(.roundedBorder)
            }
        }
        field("Setup script", "Runs in each new worktree, before the agent starts.") { ScriptEditor(text: $settings.setupScript) }
        field("Teardown script", "Runs before a worktree is removed.") { ScriptEditor(text: $settings.teardownScript) }
        if let enqueues = settings.enqueues {
            Toggle("Add pull requests to the merge queue by themselves", isOn: Binding(get: { enqueues }, set: { settings.enqueues = $0 }))
        }
    }

    private func field(_ title: String, _ help: String, @ViewBuilder _ control: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(title)
            control()
            Text(help).font(.ui(.caption)).foregroundStyle(.secondary)
        }
    }
}

private struct ScriptEditor: View {
    @Binding var text: String

    var body: some View {
        TextEditor(text: $text)
            .font(.code(.body))
            .autocorrectionDisabled()
            .frame(height: 90)
            .overlay { RoundedRectangle(cornerRadius: 4).strokeBorder(.separator) }
    }
}

struct ReadinessSheet: View {
    @Environment(AppModel.self) private var app
    let workspace: Workspace
    @State private var findings: [ReadinessFinding]?

    var body: some View {
        ActionSheet(title: "Readiness of \(workspace.title)", action: "Check Again") {
            findings = try await app.sidebar.readiness(of: workspace)
            return false
        } content: {
            Text("How ready this repository is for agents to work in.").foregroundStyle(.secondary)
            if let findings {
                ScrollView {
                    VStack(alignment: .leading, spacing: 12) {
                        ForEach(findings) { finding in
                            HStack(alignment: .firstTextBaseline) {
                                symbol(finding.status)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(finding.title)
                                    ForEach([finding.evidence, finding.status == "pass" ? nil : finding.fix].compactMap { $0.nonEmpty }, id: \.self) {
                                        Text($0).font(.ui(.callout)).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                                    }
                                }
                            }
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: 360)
            } else { ProgressView().frame(maxWidth: .infinity) }
        }
        .task { findings = (try? await app.sidebar.readiness(of: workspace)) ?? [] }
    }

    @ViewBuilder private func symbol(_ status: String) -> some View {
        switch status {
        case "pass": Image(systemName: "checkmark.circle.fill").foregroundStyle(.fine).accessibilityLabel("Fine")
        case "warn": Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.caution).accessibilityLabel("Warning")
        default: Image(systemName: "info.circle").foregroundStyle(.secondary).accessibilityLabel("Note")
        }
    }
}
