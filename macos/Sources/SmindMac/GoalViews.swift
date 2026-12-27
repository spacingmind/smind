import SmindKit
import SwiftUI

/// What the user wants to come of the work, and how far it is.
struct GoalsPage: View {
    @Environment(AppModel.self) private var app
    @State private var path: [Int64] = []

    var body: some View {
        NavigationStack(path: $path) {
            DaemonPage(topics: ["goal.", "inbox."]) { try await Goals($0).roots() } content: { value, source in
                GoalList(goals: value.goals, summaries: value.summaries, source: source) { path.append($0) }
            }
            .navigationTitle("Goals")
            .navigationDestination(for: Int64.self) { id in
                VStack(alignment: .leading, spacing: 0) {
                    // In words and here: the arrows in the toolbar go through the tasks, and a second one beside them said nothing of where it leads.
                    Button(path.count > 1 ? "Goal Above" : "All Goals", systemImage: "chevron.left") { if !path.isEmpty { path.removeLast() } }
                        .buttonStyle(.link)
                        .padding(.horizontal, 20)
                        .padding(.top, 12)
                    DaemonPage(topics: ["goal.", "inbox."], key: "\(id)") { try await Goals($0).detail(id) } content: { detail, source in
                        GoalPage(detail: detail, source: source) { path.append($0) }
                    }
                }
                .navigationTitle("Goal")
                .navigationBarBackButtonHidden()
            }
        }
        .modifier(Refreshing())
        // Another daemon has other goals under the same numbers.
        .id(app.connections.selectedID)
    }
}

/// Reads the pages inside again now and then, for what the daemon does not announce.
private struct Refreshing: ViewModifier {
    @Environment(AppModel.self) private var app

    func body(content: Content) -> some View {
        content.task {
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(30))
                if !Task.isCancelled, NSApp.isActive { app.hub.changes.poke("goal.") }
            }
        }
    }
}

struct GoalList: View {
    let goals: [Goal]
    let summaries: [Int64: GoalSummary]
    let source: PageSource
    let open: (Int64) -> Void
    @State private var isWriting = false

    var body: some View {
        Form {
            Section {
                ForEach(goals) { goal in GoalRow(goal: goal, summary: summaries[goal.id]) { open(goal.id) } }
                if goals.isEmpty { Text("None yet. A goal is an outcome with a way to tell, a deadline and a budget. It starts as a draft, and nothing runs until you start it.").foregroundStyle(.secondary) }
                Button("New Goal…") { isWriting = true }
            } footer: {
                Text("Agents read the goals. Only you write them.").foregroundStyle(.secondary)
            }
        }
        .formStyle(.grouped)
        .sheet(isPresented: $isWriting) { GoalEditor(goal: nil, parent: nil, source: source) }
    }
}

struct GoalState: View {
    let state: String
    var body: some View {
        Pill(text: state.prefix(1).uppercased() + state.dropFirst(), tone: state == "active" || state == "met" ? .good : state == "paused" ? .warning : state == "missed" ? .bad : .calm)
    }
}

private struct GoalRow: View {
    let goal: Goal
    var summary: GoalSummary?
    var spent: Double?
    let open: () -> Void

    var body: some View {
        Button(action: open) {
            LabeledContent {
                if let count = summary?.openDecisions, count > 0 { Pill(text: count == 1 ? "1 decision for you" : "\(count) decisions for you", tone: .warning) }
                GoalState(state: goal.state)
                Image(systemName: "chevron.right").foregroundStyle(.tertiary).accessibilityHidden(true)
            } label: {
                Text(goal.title)
                Text([goal.deadline.map { "Due \($0.formatted(date: .abbreviated, time: .omitted))" } ?? "No deadline", GoalDetail.budget(goal.budgetUsd)].joined(separator: " · "))
                if let summary {
                    Text([summary.criteria.map { "\($0.text), \($0.ranAt.formatted(.relative(presentation: .named)))" } ?? "Not measured yet", GoalDetail.spent(summary.spendUsd, summary.usedPct)].joined(separator: " · "))
                } else if let spent { Text(GoalDetail.spent(spent, nil)) }
            }
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
    }
}

struct GoalEditor: View {
    let goal: Goal?
    let parent: Int64?
    let source: PageSource
    @State private var draft: GoalDraft
    @State private var budgetValid = true

    init(goal: Goal?, parent: Int64?, source: PageSource) {
        (self.goal, self.parent, self.source) = (goal, parent, source)
        _draft = State(initialValue: goal.map(GoalDraft.init) ?? GoalDraft())
    }

    var body: some View {
        ActionSheet(title: goal != nil ? "Edit goal" : parent == nil ? "New goal" : "New goal below this one", action: goal == nil ? "Create Draft" : "Save", isEnabled: draft.problem == nil && budgetValid, width: 540) {
            if let goal { try await Goals(source.client).edit(goal, draft) } else { try await Goals(source.client).create(draft, under: parent) }
            source.reload()
            return true
        } content: {
            Form {
                TextField("Title", text: $draft.title, prompt: Text("100 paying customers"))
                LongField(title: "How to tell that it is met", help: "A script or a number, for example.", text: $draft.criteria, height: 64)
                Toggle("Has a deadline", isOn: Binding { draft.deadline != nil } set: { draft.deadline = $0 ? Calendar.current.date(byAdding: .month, value: 1, to: .now) : nil })
                if let deadline = draft.deadline { DatePicker("Deadline", selection: Binding { deadline } set: { draft.deadline = $0 }, displayedComponents: .date) }
                MoneyField("Budget, in dollars", amount: $draft.budget, prompt: "None", allowingZero: true, isValid: $budgetValid)
                TextField("Weight, from 1 to 10", value: $draft.weight, format: .number.grouping(.never), prompt: Text("1"))
                Picker(selection: $draft.autonomy) {
                    ForEach(Goal.Autonomy.allCases, id: \.self) { Text($0.rawValue).tag($0) }
                } label: {
                    Text("What agents decide")
                    Text(draft.autonomy.text)
                }
                .pickerStyle(.segmented)
            }
            .formStyle(.grouped)
            .frame(width: 500, height: 430)
            if let problem = draft.problem, !draft.title.isEmpty { Text(problem).foregroundStyle(.caution) }
        }
    }
}

struct GoalPage: View {
    @Environment(AppModel.self) private var app
    @Environment(\.openURL) private var openURL
    let detail: GoalDetail
    let source: PageSource
    let open: (Int64) -> Void
    @State private var doing = Doing()
    @State private var sheet: Writing?
    @State private var isStopping = false
    @State private var note: String?

    private enum Writing: String, Identifiable { case edit, child; var id: String { rawValue } }

    var body: some View {
        let goal = detail.goal
        Form {
            Section {
                LabeledContent {
                    GoalState(state: goal.state)
                } label: { Text(goal.title).font(.ui(.title3).bold()).textSelection(.enabled) }
                if !goal.isOver {
                    HStack {
                        ForEach(goal.moves, id: \.state) { move in
                            Button(move.title) { if move.state == "stopped" { isStopping = true } else { self.move(to: move.state) } }
                        }
                        Button("Edit…") { sheet = .edit }
                        if doing.isBusy { ProgressView().controlSize(.small) }
                    }
                    .disabled(doing.isBusy)
                }
                if let note { Text(note).foregroundStyle(.secondary) }
                ErrorText(doing.errors["move"])
                LabeledContent("Deadline", value: goal.deadline.map { $0.formatted(date: .long, time: .omitted) } ?? "None")
                LabeledContent("Budget", value: goal.budgetUsd.map { _ in GoalDetail.budget(goal.budgetUsd).replacingOccurrences(of: "Budget ", with: "") } ?? "None")
                LabeledContent("Spent", value: detail.spend?.text ?? "Not known yet")
                LabeledContent("Weight", value: goal.weight.map(String.init) ?? "1")
                LabeledContent("Owner", value: goal.pack.flatMap { $0.isEmpty ? nil : $0 } ?? "Not set")
                LabeledContent("Met when") { Text(goal.criteria.flatMap { $0.isEmpty ? nil : $0 } ?? "Not set").textSelection(.enabled) }
                LabeledContent("Last measured", value: detail.latestCriteria.map { "\($0.text), \($0.ranAt.formatted(.relative(presentation: .named)))" } ?? "Not yet")
                LabeledContent("Connections", value: goal.grants)
            }
            decisions
            work
            autonomy
            Section("What the Daemon Saw") {
                ForEach(detail.passes ?? []) { pass in
                    LabeledContent {
                        Text(pass.at, format: .relative(presentation: .named)).foregroundStyle(.secondary)
                    } label: {
                        Text(pass.title)
                        if let reason = pass.reason, !reason.isEmpty { Text(reason) }
                        if let next = pass.next, !next.isEmpty { Text("Next: \(next)") }
                    }
                }
                if detail.passes?.isEmpty != false { Text("It has not looked at this goal yet.").foregroundStyle(.secondary) }
            }
            Section("Asked to Go Outside") {
                ForEach(detail.outbound ?? []) { one in
                    LabeledContent {
                        Text(one.at, format: .relative(presentation: .named)).foregroundStyle(.secondary)
                    } label: {
                        Text("\(Goal.title(ofClass: one.class)), \(one.text)")
                        Text([one.tool, one.seat].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · "))
                    }
                }
                if detail.outbound?.isEmpty != false { Text("No agent of this goal asked to send, publish or pay for anything.").foregroundStyle(.secondary) }
            }
            if let drafts = detail.drafts, !drafts.isEmpty {
                Section("Drafts") {
                    ForEach(drafts) { draft in
                        DisclosureGroup {
                            Text(draft.body).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading)
                        } label: {
                            LabeledContent {
                                Pill(text: draft.state == "waiting" ? "Waits in the Inbox" : draft.state.prefix(1).uppercased() + draft.state.dropFirst(), tone: draft.state == "waiting" ? .warning : draft.state == "approved" ? .good : .calm)
                            } label: {
                                Text(draft.subject)
                                Text("\(draft.title), \(draft.target)")
                            }
                        }
                    }
                }
            }
            Section("Goals Below") {
                let spent = Dictionary((detail.spend?.children ?? []).map { ($0.goalId, $0.total.total) }) { _, last in last }
                ForEach(detail.children ?? []) { child in GoalRow(goal: child, spent: spent[child.id]) { open(child.id) } }
                if detail.children?.isEmpty != false { Text("None.").foregroundStyle(.secondary) }
                if !goal.isOver { Button("Add…") { sheet = .child } }
            }
        }
        .formStyle(.grouped)
        .sheet(item: $sheet) { GoalEditor(goal: $0 == .edit ? goal : nil, parent: goal.id, source: source) }
        .confirmationDialog(goal.isDraft ? "Discard this draft?" : "Stop this goal?", isPresented: $isStopping) {
            Button(goal.isDraft ? "Discard" : "Stop", role: .destructive) { move(to: "stopped") }
        } message: {
            Text(goal.isDraft ? "It stays in the list as stopped and cannot be started any more. The goals below it stop too." : "That is final. Every goal below it that is not finished stops too.")
        }
    }

    private var decisions: some View {
        Section("Decisions") {
            let all = detail.decisions ?? [], waiting = all.filter(\.isOpen)
            ForEach(waiting) { one in
                LabeledContent {
                    Button("Answer in the Inbox") {
                        app.hub.inboxItem = one.inboxKey
                        app.show(.inbox)
                    }
                } label: {
                    Text(one.question).textSelection(.enabled)
                    Text([InboxItem.title(ofDecision: one.kind), one.createdAt.formatted(.relative(presentation: .named))].joined(separator: " · ") + (one.budgetUsd.map { " · proposes a budget of \($0.formatted(.currency(code: "USD")))" } ?? ""))
                }
            }
            if waiting.isEmpty { Text("Nothing waits for you.").foregroundStyle(.secondary) }
            ForEach(all.filter { !$0.isOpen }.prefix(5)) { one in
                LabeledContent {
                    if let at = one.answeredAt { Text(at, format: .relative(presentation: .named)).foregroundStyle(.secondary) }
                } label: {
                    Text(InboxItem.title(ofDecision: one.kind) + ": " + (one.answer.map { "you said “\($0)”" } ?? one.state)).foregroundStyle(.secondary)
                }
            }
        }
    }

    private var work: some View {
        Section("Work") {
            ForEach(detail.links ?? []) { link in
                LabeledContent {
                    Text("linked \(link.linkedAt.formatted(.relative(presentation: .named)))").foregroundStyle(.secondary)
                    if app.sidebar.task(link.taskId) != nil { Button("Open") { app.hub.open(task: link.taskId) } }
                } label: { Text(link.taskTitle.flatMap { $0.isEmpty ? nil : $0 } ?? "Task \(link.taskId)") }
            }
            ForEach(detail.openItems) { item in
                LabeledContent {
                    if let page = item.page { Button("Open on GitHub") { openURL(page) } } else if let task = item.taskId, app.sidebar.task(task) != nil { Button("Open") { app.hub.open(task: task) } }
                } label: {
                    Text(item.page != nil ? "Issue \(item.issueNumber.map { "#\($0)" } ?? "")" : item.taskId.flatMap { app.sidebar.task($0)?.title } ?? "Task")
                    Text("From item \(item.itemIndex + 1) of the plan" + (item.linked == true ? ". The issue was there already" : ""))
                }
            }
            let waiting = (detail.drafts ?? []).count { $0.state == "waiting" }
            if waiting > 0 { Text(waiting == 1 ? "One draft waits for you in the Inbox." : "\(waiting) drafts wait for you in the Inbox.").foregroundStyle(.secondary) }
            if detail.links?.isEmpty != false, detail.openItems.isEmpty, waiting == 0 { Text("Nothing yet. Tasks that belong to it, and what comes of a plan that you approve, show here.").foregroundStyle(.secondary) }
        }
    }

    private var autonomy: some View {
        Section("What Agents Decide") {
            let level = detail.goal.autonomy.flatMap(Goal.Autonomy.init) ?? .l0
            Picker(selection: Binding { level } set: { next in
                if next != level { act("autonomy") { try await Goals(source.client).set(next, of: detail.goal.id) } }
            }) {
                ForEach(Goal.Autonomy.allCases, id: \.self) { Text($0.rawValue).tag($0) }
            } label: {
                Text("Level")
                Text(level.text)
            }
            .pickerStyle(.segmented)
            .disabled(detail.goal.isOver || doing.isBusy)
            ErrorText(doing.errors["autonomy"])
            if let evidence = detail.evidence { ForEach(evidence.rows, id: \.title) { LabeledContent($0.title, value: $0.text) } } else {
                Text("What speaks for a level is not measured yet.").foregroundStyle(.secondary)
            }
            ForEach(detail.autonomyChanges ?? []) { change in
                Text("\(change.from) to \(change.to), \(change.changedAt.formatted(.relative(presentation: .named)))").foregroundStyle(.secondary)
            }
        }
    }

    private func move(to state: String) {
        note = nil
        act("move") {
            let count = try await Goals(source.client).move(detail.goal.id, to: state)
            if count > 0 { note = count == 1 ? "One goal below it stopped too." : "\(count) goals below it stopped too." }
        }
    }

    private func act(_ name: String, _ work: @escaping @MainActor () async throws -> Void) {
        Task { if await doing.run(name, work) { source.reload() } }
    }
}
