import AppKit
import SmindKit
import SwiftUI

/// A task action that asks before it acts.
enum TaskSheet: Identifiable {
    case newTask(workspaceID: Int64, spaceID: Int64? = nil, parent: TaskItem? = nil)
    case archive(TaskItem)
    case archived(Workspace)
    case archiveFinished(TaskItem)
    case stopTree(TaskItem)
    case budget(TaskItem)
    case setup(TaskItem)
    case push(TaskItem)
    case update(TaskItem)
    case createPR(TaskItem)
    case base(TaskItem)
    case addProject
    case addConnection
    case updateDaemon
    case restartDaemon
    case firstRun
    case appUpdate
    case agents
    case issue(Int, workspaceID: Int64)
    case newSpace(Workspace)
    case deleteSpace(Space)
    case workspace(Workspace)
    case readiness(Workspace)
    case deleteWorkspace(Workspace)

    /// It goes away with the daemon that it is about, since another one's tasks and projects have the same numbers.
    var isTiedToDaemon: Bool {
        switch self {
        case .addConnection, .updateDaemon, .restartDaemon, .firstRun, .appUpdate: false
        default: true
        }
    }

    var id: String {
        switch self {
        case .newTask(let workspace, let space, let parent): "new-\(workspace)-\(space ?? 0)-\(parent?.id ?? 0)"
        case .archive(let task): "archive-\(task.id)"
        case .archived(let workspace): "archived-\(workspace.id)"
        case .archiveFinished(let task): "finished-\(task.id)"
        case .stopTree(let task): "stop-\(task.id)"
        case .budget(let task): "budget-\(task.id)"
        case .setup(let task): "setup-\(task.id)"
        case .push(let task): "push-\(task.id)"
        case .update(let task): "update-\(task.id)"
        case .createPR(let task): "createPR-\(task.id)"
        case .base(let task): "base-\(task.id)"
        case .addProject: "addProject"
        case .addConnection: "addConnection"
        case .updateDaemon: "updateDaemon"
        case .restartDaemon: "restartDaemon"
        case .firstRun: "firstRun"
        case .appUpdate: "appUpdate"
        case .agents: "agents"
        case .issue(let number, let workspace): "issue-\(workspace)-\(number)"
        case .newSpace(let workspace): "space-\(workspace.id)"
        case .deleteSpace(let space): "deleteSpace-\(space.id)"
        case .workspace(let workspace): "workspace-\(workspace.id)"
        case .readiness(let workspace): "readiness-\(workspace.id)"
        case .deleteWorkspace(let workspace): "deleteWorkspace-\(workspace.id)"
        }
    }
}

extension AppModel {
    /// Asks for a new task where the user is now.
    func newTask() {
        guard let workspace = selectedTask?.workspaceID ?? sidebar.sections.first?.id else { return }
        sheet = .newTask(workspaceID: workspace)
    }
}

/// What a right click on a task offers.
struct TaskMenu: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem

    var body: some View {
        let sidebar = app.sidebar
        let isPinned = sidebar.pinned.contains(task.id)
        let hasSubtasks = sidebar.hasSubtasks(task)
        let spaces = sidebar.spaces(in: task.workspaceID)
        Button("New Sub-task…") { app.sheet = .newTask(workspaceID: task.workspaceID, spaceID: task.spaceID, parent: task) }
        Button("Open in New Window") { app.hub.openWindow(for: task) }
        Divider()
        Button(isPinned ? "Unpin" : "Pin") { sidebar.togglePin(task) }
        Button("Mark as Unread") { sidebar.markUnread(task.id) }.disabled(sidebar.unread.contains(task.id))
        if !spaces.isEmpty {
            Menu("Move to Space") {
                if task.spaceID != nil {
                    Button("No Space") { app.perform { try await sidebar.move(task, to: nil) } }
                }
                ForEach(spaces.filter { $0.id != task.spaceID }) { space in
                    Button(space.title) { app.perform { try await sidebar.move(task, to: space.id) } }
                }
            }
        }
        if task.setupStatus.nonEmpty != nil { Button("Setup Output…") { app.sheet = .setup(task) } }
        if task.parentID == nil { Button("Budget…") { app.sheet = .budget(task) } }
        Divider()
        Button("Copy Link") { if let url = DeepLink(taskID: task.id, workspaceID: task.workspaceID).url { NSPasteboard.general.copy(url.absoluteString) } }
        if let branch = task.branch.nonEmpty { Button("Copy Branch Name") { NSPasteboard.general.copy(branch) } }
        Divider()
        Button("Stop All in Tree…") { app.sheet = .stopTree(task) }
        Button("Archive Finished Sub-tasks…") { app.sheet = .archiveFinished(task) }.disabled(!hasSubtasks)
        Button("Archive…") { app.sheet = .archive(task) }
    }
}

struct TaskSheetView: View {
    let sheet: TaskSheet

    var body: some View {
        switch sheet {
        case .newTask(let workspaceID, let spaceID, let parent):
            NewTaskSheet(workspaceID: workspaceID, spaceID: spaceID, parent: parent)
        case .archive(let task): ArchiveSheet(task: task)
        case .archived(let workspace): ArchivedTasksSheet(workspace: workspace)
        case .archiveFinished(let task): ArchiveFinishedSheet(task: task)
        case .stopTree(let task): StopTreeSheet(task: task)
        case .budget(let task): BudgetSheet(task: task)
        case .setup(let task): SetupSheet(taskID: task.id)
        case .push(let task): PushSheet(task: task)
        case .update(let task): UpdateSheet(task: task)
        case .createPR(let task): CreatePRSheet(task: task)
        case .base(let task): BaseSheet(task: task)
        case .addProject: AddProjectSheet()
        case .addConnection: AddConnectionSheet()
        case .updateDaemon: UpdateDaemonSheet()
        case .restartDaemon: RestartDaemonSheet()
        case .firstRun: FirstRunSheet()
        case .appUpdate: AppUpdateSheet()
        case .agents: AgentsSheet()
        case .issue(let number, let workspaceID): IssueSheet(number: number, workspaceID: workspaceID)
        case .newSpace(let workspace): NewSpaceSheet(workspace: workspace)
        case .deleteSpace(let space): DeleteSpaceSheet(space: space)
        case .workspace(let workspace): WorkspaceSettingsSheet(workspace: workspace)
        case .readiness(let workspace): ReadinessSheet(workspace: workspace)
        case .deleteWorkspace(let workspace): DeleteWorkspaceSheet(workspace: workspace)
        }
    }
}

/// What the workspace's setup script did in this task's worktree, live while it runs.
struct SetupSheet: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    let taskID: Int64

    var body: some View {
        let task = app.sidebar.task(taskID)
        let status = task?.setupStatus ?? ""
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("Setup of \(task?.title ?? "the task")").font(.ui(.headline)).lineLimit(1)
                Spacer()
                if status == "running" { ProgressView().controlSize(.small) }
                Text(["running": "Running", "ok": "Done", "failed": "Failed", "blocked": "Not run"][status] ?? "")
                    .foregroundStyle(status == "failed" ? .trouble : .secondary)
            }
            if let error = task?.setupError.nonEmpty { ErrorText(error) }
            ScrollView {
                Text(task?.setupLog.nonEmpty ?? "No output.").font(.code(.callout)).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading).padding(10)
            }
            .defaultScrollAnchor(.bottom)
            .frame(height: 300)
            .background(.background.secondary, in: .rect(cornerRadius: 8))
            HStack {
                if let port = task?.port { Text("SMIND_PORT is \(String(port))").font(.ui(.callout)).foregroundStyle(.secondary).textSelection(.enabled) }
                Spacer()
                if let task { Button("Run Again") { app.perform { try await app.sidebar.runSetup(task) } }.disabled(status == "running") }
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 620)
    }
}

/// The shape these sheets share: a title, the content, what went wrong, and the buttons.
struct ActionSheet<Content: View>: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    let title: String
    let action: String
    var isDestructive = false
    var isEnabled = true
    /// Leaves nothing but a button that closes.
    var isFinished = false
    /// What comes back has to be read, so the sheet cannot be put away while it works.
    var mustStay = false
    /// As wide as its widest part and 40 points: what is wider is cut off on both sides.
    var width: CGFloat = 480
    /// What the user fills in. An error is about what was there before it changed.
    var input = ""
    let run: @MainActor () async throws -> Bool
    @ViewBuilder let content: Content
    @State private var work = SheetWork()

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text(title).font(.ui(.headline)).accessibilityAddTraits(.isHeader)
            content
            if let error = work.error {
                Label(error, systemImage: "exclamationmark.triangle")
                    .foregroundStyle(.trouble)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
            HStack {
                if work.isBusy { ProgressView().controlSize(.small) }
                Spacer()
                if isFinished {
                    Button("Done") { dismiss() }.keyboardShortcut(.defaultAction).alwaysEnabled()
                } else {
                    // The daemon cannot be called back once it was asked, so nothing here says that it could.
                    Button(work.isBusy ? "Hide" : "Cancel", role: .cancel) {
                        work.hide()
                        dismiss()
                    }
                    .keyboardShortcut(.cancelAction)
                    .disabled(work.isBusy && mustStay)
                    .help(work.isBusy ? "It goes on without this window" : "")
                    .alwaysEnabled()
                    Button(action, role: isDestructive ? .destructive : nil) { act() }
                        .keyboardShortcut(.defaultAction)
                        .disabled(!isEnabled || work.isBusy)
                }
            }
        }
        .padding(20)
        .frame(width: width)
        .interactiveDismissDisabled(work.isBusy)
        .onChange(of: input) { work.forgetError() }
        .announces(work.error)
    }

    private func act() {
        Task { if await work.finishes(run, orTells: { app.alert = "\(title)\n\($0)" }) { dismiss() } }
    }
}

extension View {
    /// Also in a sheet over a page that is disabled because the daemon is away: there is a way out of every sheet.
    func alwaysEnabled() -> some View { environment(\.isEnabled, true) }
}

/// Outlives the sheet, so that a failure still finds its way to the user.
@MainActor
@Observable
final class SheetWork {
    private(set) var isBusy = false
    private(set) var error: String?
    private var isHidden = false

    func hide() { isHidden = isBusy }
    func forgetError() { error = nil }

    /// True when the sheet should close now. A hidden one is gone, and another may be open in its place.
    func finishes(_ run: @MainActor () async throws -> Bool, orTells tell: @MainActor (String) -> Void) async -> Bool {
        guard !isBusy else { return false }
        (isBusy, error) = (true, nil)
        defer { isBusy = false }
        do { return try await run() && !isHidden } catch {
            if isHidden { tell(error.localizedDescription) } else { self.error = error.localizedDescription }
            return false
        }
    }
}

private struct ArchiveSheet: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem
    @State private var preview: ArchivePreview?
    @State private var deletesBranch = false

    var body: some View {
        let children = app.sidebar.subtasks(of: task)
        ActionSheet(
            title: "Archive “\(task.title)”?", action: children.isEmpty ? "Archive" : "Archive Parent Only", isDestructive: true
        ) {
            guard app.hub.mayLeave([task.id], "Archive without Saving") else { return false }
            // A branch is deleted only as this sheet showed it: by force only where it said what that costs.
            try await app.sidebar.archive(task, deletingBranch: deletesBranch, force: preview?.canDeleteBranch == false)
            app.hub.leave([task.id])
            return true
        } content: {
            Text(explanation).fixedSize(horizontal: false, vertical: true)
            if let preview {
                ForEach(preview.rows, id: \.self) { row in
                    Label(row.text, systemImage: row.isWarning ? "exclamationmark.triangle" : "info.circle")
                        .foregroundStyle(row.isWarning ? AnyShapeStyle(.caution) : AnyShapeStyle(.secondary))
                        .fixedSize(horizontal: false, vertical: true)
                }
                if !preview.branchName.isEmpty { branchChoice(preview) }
            }
            if !children.isEmpty {
                Text("These tasks stay and move up a level: " + children.prefix(8).map(\.title).joined(separator: ", ")
                    + (children.count > 8 ? " and \(children.count - 8) more" : ""))
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .task {
            guard task.hasGit, let found = try? await app.sidebar.archivePreview(of: task) else { return }
            preview = found
            deletesBranch = found.deleteBranchDefault && found.canDeleteBranch
        }
    }

    private var explanation: String {
        if task.hasGit { return "Uncommitted work is saved to the task's branch before its worktree is removed." }
        return task.worktreeMode == "none" ? "This task's scratch folder and its files will be removed." : "Your folder and its files stay in place."
    }

    @ViewBuilder private func branchChoice(_ preview: ArchivePreview) -> some View {
        if preview.canDeleteBranch {
            Toggle("Delete branch \(preview.branchName)", isOn: $deletesBranch)
        } else if preview.ownsBranch {
            Toggle("Delete the branch anyway: \(preview.forceCost)", isOn: $deletesBranch)
        } else if let reason = preview.deleteBlockedReason {
            Text(reason).font(.ui(.callout)).foregroundStyle(.secondary)
        }
    }
}

private struct ArchivedTasksSheet: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    let workspace: Workspace
    @State private var tasks: [TaskItem]?
    @State private var restoring: Int64?
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Archived tasks in \(workspace.title)").font(.ui(.headline))
            if let error { Text(error).foregroundStyle(.trouble).textSelection(.enabled) }
            List(tasks ?? []) { task in
                HStack {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(task.title).lineLimit(1)
                        HStack(spacing: 4) {
                            if let when = task.archivedAt { Text(when, format: .relative(presentation: .named)) }
                            if task.branchDeletedAt != nil { Text("· its branch is deleted, so there is nothing to restore") }
                        }
                        .font(.ui(.caption))
                        .foregroundStyle(.secondary)
                    }
                    Spacer()
                    if restoring == task.id {
                        ProgressView().controlSize(.small)
                    } else {
                        Button("Restore") { restore(task) }.disabled(task.branchDeletedAt != nil || restoring != nil)
                    }
                }
            }
            .frame(height: 300)
            .overlay {
                if tasks == nil, error == nil {
                    ProgressView()
                } else if tasks?.isEmpty == true {
                    ContentUnavailableView("No Archived Tasks", systemImage: "archivebox")
                }
            }
            HStack {
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 520)
        .task {
            do { tasks = try await app.sidebar.archivedTasks(in: workspace.id) } catch { self.error = error.localizedDescription }
        }
    }

    private func restore(_ task: TaskItem) {
        restoring = task.id
        error = nil
        Task {
            do {
                try await app.sidebar.restore(task)
                tasks?.removeAll { $0.id == task.id }
                app.hub.open(task: task.id)
            } catch {
                self.error = error.localizedDescription
            }
            restoring = nil
        }
    }
}

private struct TreeList: View {
    let items: [TreeItem]

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            // One task can be there twice, with two runs.
            ForEach(Array(items.prefix(8).enumerated()), id: \.offset) { _, item in
                Text("• " + item.title + ((item.error ?? item.reason).map { " (\($0))" } ?? ""))
                    .fixedSize(horizontal: false, vertical: true)
            }
            if items.count > 8 { Text("and \(items.count - 8) more") }
        }
    }
}

private struct ArchiveFinishedSheet: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem
    @State private var plan: ArchiveFinished?
    @State private var outcome: ArchiveFinished?
    @State private var error: String?

    var body: some View {
        let eligible = plan?.eligible ?? []
        ActionSheet(
            title: "Archive finished sub-tasks of “\(task.title)”?", action: "Archive \(eligible.count)", isDestructive: true,
            isEnabled: !eligible.isEmpty, isFinished: outcome != nil, mustStay: true
        ) {
            guard app.hub.mayLeave(Set(eligible.map(\.id)), "Archive without Saving") else { return false }
            let done = try await app.sidebar.archiveFinished(eligible, under: task)
            app.hub.leave(Set((done.archived ?? []).map(\.id)))
            outcome = done
            // Stay open only to say what is left.
            return done.failed?.isEmpty != false
        } content: {
            Text("Uncommitted work is saved to each task's branch before its worktree is removed. This task itself stays.")
                .fixedSize(horizontal: false, vertical: true)
            if let outcome {
                Text("Archived \(outcome.archived?.count ?? 0) of \(eligible.count). These could not be archived:")
                TreeList(items: outcome.failed ?? [])
            } else if let error {
                Text(error).foregroundStyle(.trouble)
            } else if plan == nil {
                ProgressView().controlSize(.small)
            } else if eligible.isEmpty {
                Text("No sub-task is finished.").foregroundStyle(.secondary)
            } else {
                TreeList(items: eligible)
            }
            if outcome == nil, let kept = plan?.skipped, !kept.isEmpty {
                Text("These are kept:")
                TreeList(items: kept)
            }
        }
        .task {
            do { plan = try await app.sidebar.finishedSubtasks(of: task) } catch { self.error = error.localizedDescription }
        }
    }
}

private struct BudgetSheet: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem
    @State private var text = ""

    var body: some View {
        let budget = Budget(task)
        ActionSheet(
            title: "Budget of “\(task.title)”", action: text.isEmpty && budget != nil ? "Remove Limit" : "Save",
            isEnabled: text.isEmpty ? budget != nil : Budget.amount(text) != nil
        ) {
            try await app.sidebar.setBudget(Budget.amount(text), of: task)
            return true
        } content: {
            if let budget {
                BudgetMeter(budget: budget)
                if budget.isPartial {
                    Text(budget.unknownRuns > 0 ? "\(budget.unknownRuns) runs reported no cost, so the real sum is higher."
                        : "Some runs reported no cost, so the real sum is higher.").foregroundStyle(.secondary)
                }
            }
            TextField("Limit in USD", text: $text, prompt: Text("No limit")).textFieldStyle(.roundedBorder)
            Text("At the limit, agents cannot start new runs or tasks in this tree. You always can, and nothing that runs is stopped.")
                .font(.ui(.callout)).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        }
        .onAppear { text = budget.map { String(format: "%.2f", $0.limit) } ?? "" }
    }
}

struct BudgetMeter: View {
    let budget: Budget

    var body: some View {
        HStack {
            ProgressView(value: budget.ratio).tint(budget.isOver ? .red : budget.isNear ? .orange : Look.accent).frame(maxWidth: 160)
            Text("\(Budget.dollars(budget.spent))\(budget.isPartial ? "+" : "") of \(Budget.dollars(budget.limit))").monospacedDigit()
        }
    }
}

private struct StopTreeSheet: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem
    @State private var plan: StopTree?
    @State private var outcome: StopTree?
    @State private var error: String?

    var body: some View {
        let runs = plan?.runs ?? []
        let queued = plan?.queuedPrompts ?? 0
        ActionSheet(
            title: "Stop everything under “\(task.title)”?", action: "Stop All", isDestructive: true,
            isEnabled: !runs.isEmpty || queued > 0, isFinished: outcome != nil, mustStay: true
        ) {
            let done = try await app.sidebar.stopTree(of: task, dryRun: false)
            outcome = done
            return done.failed?.isEmpty != false
        } content: {
            if let outcome {
                Text("Stopped \(outcome.stopped?.count ?? 0). These could not be stopped:")
                TreeList(items: outcome.failed ?? [])
            } else if let error {
                Text(error).foregroundStyle(.trouble)
            } else if plan == nil {
                ProgressView().controlSize(.small)
            } else if runs.isEmpty, queued == 0 {
                Text("Nothing is running in this task or under it.").foregroundStyle(.secondary)
            } else {
                Text("This stops the running turns of this task and of all tasks under it, and clears their queues.")
                    .fixedSize(horizontal: false, vertical: true)
                TreeList(items: runs)
                if queued > 0 { Text(queued == 1 ? "1 queued prompt is cancelled." : "\(queued) queued prompts are cancelled.") }
            }
        }
        .task {
            do { plan = try await app.sidebar.stopTree(of: task, dryRun: true) } catch { self.error = error.localizedDescription }
        }
    }
}
