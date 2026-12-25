import SmindKit
import SwiftUI

/// The tasks that the open one belongs with, one pill for each kind. Nothing when it stands alone.
struct RelatedBar: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        let family = app.family
        if family.taskID == app.selectedTaskID, !family.groups.isEmpty {
            ScrollView(.horizontal) {
                HStack(spacing: 6) { ForEach(family.groups) { RelationPill(group: $0) } }.padding(.horizontal, 14).padding(.vertical, 6)
            }
            .scrollIndicators(.hidden)
            .background(.bar)
            .overlay(alignment: .bottom) { Divider() }
        }
    }
}

private struct RelationPill: View {
    @Environment(AppModel.self) private var app
    let group: RelationGroup
    @State private var isOpen = false
    @State private var showsArchived = false

    var body: some View {
        Button { isOpen.toggle() } label: {
            HStack(spacing: 5) {
                if group.wantsALook { Circle().fill(.orange).frame(width: 6, height: 6) }
                Text(group.name).fontWeight(.medium)
                Text(group.summary).foregroundStyle(.secondary)
            }
            .modifier(ChipShape())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("\(group.name): \(group.summary)")
        .popover(isPresented: $isOpen, arrowEdge: .bottom) {
            VStack(alignment: .leading, spacing: 8) {
                Text(group.name).font(.ui(.headline))
                ForEach(group.issues, id: \.self) { number in
                    Button("Issue #\(String(number))") { show(issue: number) }.buttonStyle(.link)
                }
                let rows = group.active + (showsArchived ? group.archived : [])
                if rows.isEmpty, group.issues.isEmpty { Text("Nothing active.").foregroundStyle(.secondary) }
                ForEach(Array(rows.enumerated()), id: \.offset) { row($0.element) }
                if !group.archived.isEmpty { Toggle("Show \(group.archived.count) archived", isOn: $showsArchived).font(.ui(.callout)) }
                if group.name == "Validations", let task = app.selectedTask {
                    Button("Archive Finished Sub-tasks…") {
                        isOpen = false
                        app.sheet = .archiveFinished(task)
                    }
                    .controlSize(.small)
                }
            }
            .padding(14)
            .frame(width: 380, alignment: .leading)
        }
    }

    private func show(issue number: Int) {
        isOpen = false
        if let workspace = app.selectedTask?.workspaceID { app.sheet = .issue(number, workspaceID: workspace) }
    }

    private func row(_ relation: Relation) -> some View {
        HStack(alignment: .firstTextBaseline) {
            VStack(alignment: .leading, spacing: 2) {
                Text(relation.title).lineLimit(2)
                Text([relation.label, relation.commit, relation.hostAlias, relation.isArchived ? "archived" : nil].compactMap { $0 }.joined(separator: " · "))
                    .font(.ui(.caption)).foregroundStyle(.secondary)
            }
            Spacer(minLength: 6)
            if let state = relation.state.nonEmpty { Pill(text: state, tone: Relation.tone(state)) }
            if let number = relation.issueNumber { Button("#\(String(number))") { show(issue: number) }.controlSize(.small).help("All work on this issue") }
            if let id = relation.opens {
                Button("Open") {
                    isOpen = false
                    app.select(id)
                }
                .controlSize(.small)
            }
        }
    }
}

/// All work on one issue.
struct IssueSheet: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    let number: Int
    let workspaceID: Int64
    @State private var work: IssueWork?
    @State private var error: String?
    @State private var round = 0

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Label("Issue #\(String(number))", systemImage: "smallcircle.filled.circle").font(.ui(.title3).bold())
                if let title = app.sidebar.workspace(workspaceID)?.title { Pill(text: title) }
                Spacer()
                Button("Refresh", systemImage: "arrow.clockwise") { round += 1 }.labelStyle(.iconOnly).buttonStyle(.borderless)
            }
            if let error { ErrorText(error) }
            if let work {
                if work.tasks.isEmpty {
                    ContentUnavailableView(
                        "No Tasks for #\(String(number))", systemImage: "tray", description: Text("Tasks whose title, branch or pull request names this issue show up here.")
                    )
                } else { ScrollView { content(work).frame(maxWidth: .infinity, alignment: .leading) } }
            } else if error == nil { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity) }
            Spacer(minLength: 0)
            HStack {
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 640, height: 520)
        .task(id: round) {
            do { (work, error) = (try await app.sidebar.work(onIssue: number, in: workspaceID), nil) } catch { if !Task.isCancelled { self.error = error.localizedDescription } }
        }
    }

    private func open(_ id: Int64) {
        dismiss()
        app.select(id)
    }

    private func content(_ work: IssueWork) -> some View {
        VStack(alignment: .leading, spacing: 18) {
            part("Tasks (\(work.tasks.count))") {
                ForEach(work.tasks) { task in
                    VStack(alignment: .leading, spacing: 4) {
                        HStack {
                            Text(task.title).fontWeight(.medium).lineLimit(2)
                            Pill(text: task.status, tone: Relation.tone(task.status))
                            if task.archivedAt != nil { Pill(text: "archived") }
                            Spacer()
                            if task.archivedAt == nil { Button("Open") { open(task.id) }.controlSize(.small) }
                        }
                        if let branch = task.branch.nonEmpty { Text(branch).font(.code(.caption)).foregroundStyle(.secondary).textSelection(.enabled) }
                        ForEach(Array((task.relations ?? []).enumerated()), id: \.offset) { _, relation in
                            Text("\(relation.label) \(relation.title)" + (relation.state.nonEmpty.map { " · \($0)" } ?? "")).font(.ui(.caption)).foregroundStyle(.secondary)
                        }
                    }
                    .cardShape()
                }
            }
            part("Validations (\(work.checks.count))") {
                if work.checks.isEmpty { Text("None yet.").foregroundStyle(.secondary) }
                ForEach(work.checks) { check in
                    HStack {
                        Pill(text: check.validation.label, tone: check.validation.tone)
                        Text(check.task.title).lineLimit(1)
                        Text(check.validation.commit).font(.code(.caption)).foregroundStyle(.secondary)
                        if let profile = check.validation.validatorProfile.nonEmpty { Text(profile).font(.ui(.caption)).foregroundStyle(.secondary) }
                        Spacer()
                        if let id = check.validation.validatorTaskId { Button("Validator") { open(id) }.controlSize(.small) }
                    }
                }
            }
            part("Pull requests (\(work.pullRequests.count))") {
                if work.pullRequests.isEmpty { Text("None yet.").foregroundStyle(.secondary) }
                ForEach(work.pullRequests, id: \.number) { pr in
                    HStack {
                        Text("#\(String(pr.number))").font(.code(.callout))
                        Text(pr.title ?? "").lineLimit(1)
                        if let state = pr.state.nonEmpty { Pill(text: state, tone: Relation.tone(state)) }
                        Spacer()
                        if let page = pr.page { Link("GitHub", destination: page) }
                    }
                }
            }
        }
    }

    private func part(_ title: String, @ViewBuilder _ content: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title).font(.ui(.headline))
            content()
        }
    }
}
