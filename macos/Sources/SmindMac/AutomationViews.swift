import SmindKit
import SwiftUI

/// What starts tasks without the user, and the workflows that run on them.
struct AutomationsPage: View {
    struct Value { var list: AutomationList; var profiles: [ProfileRecord]; var runs: [WorkflowRun]? }

    var body: some View {
        DaemonPage(topics: ["automation.", "config.", "profile.", "workflow.", "run.status"]) { client in
            async let list = AutomationSettings(client).list()
            async let profiles = ProfileSettings(client).profiles()
            // Not every daemon has workflows.
            async let runs = Workflows(client).runs()
            return try await Value(list: list, profiles: profiles, runs: try? runs)
        } content: { AutomationsForm(value: $0, source: $1) }
    }
}

enum AutomationSheet: Identifiable {
    case edit(Automation?), history(Automation), delete(Automation)
    var id: String {
        switch self {
        case .edit(let one): "edit \(one?.id ?? 0)"
        case .history(let one): "history \(one.id)"
        case .delete(let one): "delete \(one.id)"
        }
    }
}

struct AutomationsForm: View {
    let value: AutomationsPage.Value
    let source: PageSource
    @State private var sheet: AutomationSheet?
    @State private var doing = Doing()
    @State private var answers: [Int64: String] = [:]

    private var settings: AutomationSettings { AutomationSettings(source.client) }

    var body: some View {
        Form {
            Section {
                ConfigToggle(key: .automations, title: "Automations", help: "Start tasks on a schedule, when a GitHub workflow fails, or when a watched pull request changes.")
                if value.list.enabled { ConfigToggle(key: .automationsPaused, title: "Pause all", help: "What happens is still written down, but nothing starts.") }
            }
            Section {
                ForEach(value.list.automations) { row($0) }
                if value.list.automations.isEmpty { Text("None yet.").foregroundStyle(.secondary) }
                Button("New Automation…") { sheet = .edit(nil) }.disabled(!value.list.enabled).help(value.list.enabled ? "" : "Automations are off")
            }
            if let runs = value.runs { WorkflowSection(runs: runs, source: source) }
        }
        .formStyle(.grouped)
        .frame(maxWidth: 900)
        .frame(maxWidth: .infinity)
        .sheet(item: $sheet) { sheet in
            switch sheet {
            case .edit(let one): AutomationEditor(automation: one, profiles: value.profiles, source: source)
            case .history(let one): AutomationHistory(automation: one, source: source)
            case .delete(let one): DeleteAutomationSheet(automation: one, source: source)
            }
        }
    }

    private func row(_ one: Automation) -> some View {
        let name = "\(one.id)", isBusy = doing.busy.contains(name)
        return VStack(alignment: .leading, spacing: 8) {
            LabeledContent {
                Pill(text: one.state == .active ? "On" : one.state == .paused ? "Paused" : "Off", tone: one.state == .active ? .good : one.state == .paused ? .warning : .calm)
                // The way off stays open when nothing else does.
                Toggle("\(one.definition.name) is on", isOn: Binding { one.enabled } set: { isOn in act(one) { try await settings.turn(one.id, on: isOn) } })
                    .labelsHidden().toggleStyle(.switch).controlSize(.small)
                    .disabled(isBusy || !one.enabled && !value.list.enabled)
            } label: {
                Text(one.definition.name)
                Text(one.trigger)
                Text(times(one))
            }
            if one.state == .paused {
                HStack {
                    Label(one.pausedReason.flatMap { $0.isEmpty ? nil : $0 } ?? "Paused until you let it go on.", systemImage: "pause.circle").foregroundStyle(.caution)
                    Spacer()
                    Button("Resume") { act(one) { try await settings.resume(one.id) } }.disabled(isBusy || !value.list.enabled)
                }
            }
            if one.budgetBlocked { Label("The last run used up its budget, so the next is held back.", systemImage: "dollarsign.circle").foregroundStyle(.caution) }
            if let answer = answers[one.id] { Text(answer).foregroundStyle(.secondary) }
            ErrorText(doing.errors[name])
            HStack {
                Button("Run Now") { act(one) { answers[one.id] = try await settings.fire(one.id).answer } }.disabled(isBusy || !value.list.enabled)
                Button("History…") { sheet = .history(one) }
                Button("Edit…") { sheet = .edit(one) }.disabled(!value.list.enabled)
                Button("Delete…") { sheet = .delete(one) }
                if isBusy { ProgressView().controlSize(.small) }
            }
            .controlSize(.small)
        }
        .padding(.vertical, 2)
    }

    private func times(_ one: Automation) -> String {
        let last = one.lastFiredAt.map { "Last started \($0.formatted(.relative(presentation: .named)))" } ?? "Never started"
        guard one.state == .active, value.list.enabled, !value.list.paused, let next = one.nextRunAt else { return last }
        return last + ", next \(next.formatted(date: .abbreviated, time: .shortened))"
    }

    private func act(_ one: Automation, _ work: @escaping @MainActor () async throws -> Void) {
        answers[one.id] = nil
        Task { if await doing.run("\(one.id)", work) { source.reload() } }
    }
}

struct DeleteAutomationSheet: View {
    let automation: Automation
    let source: PageSource

    var body: some View {
        ActionSheet(title: "Delete \(automation.definition.name)?", action: "Delete", isDestructive: true) {
            try await AutomationSettings(source.client).delete(automation.id)
            source.reload()
            return true
        } content: {
            Text("Its history and its memory go too. The tasks that it started stay.")
        }
    }
}

/// The limits that every automation has.
struct RailFields: View {
    @Binding var definition: Automation.Definition
    @Binding var budgetValid: Bool

    var body: some View {
        let isPR = definition.signal.kind == "github.pr", isCron = definition.signal.kind == "cron"
        Section {
            number("Starts in an hour", $definition.rails.maxRunsPerHour, usual: isPR ? "1, at most \(FollowUp.mostRuns)" : "2")
            TextField("Minutes in which the same thing counts once", value: $definition.rails.dedupeWindowMinutes, format: .number.grouping(.never), prompt: Text(isCron ? "0" : "1440"))
            number("Pause after failures", $definition.rails.pauseAfterFailures, usual: "3")
            MoneyField(
                "Budget of a run, in dollars",
                amount: Binding { definition.template.budgetUsd == 0 ? nil : definition.template.budgetUsd } set: { definition.template.budgetUsd = $0 ?? 0 },
                prompt: "3",
                isValid: $budgetValid
            )
            number("Longest run, in minutes", $definition.template.maxRunMinutes, usual: "45")
        } header: {
            Text("Limits")
        } footer: {
            Text("Empty fields take the usual value.").foregroundStyle(.secondary)
        }
    }

    private func number(_ title: String, _ value: Binding<Int>, usual: String) -> some View {
        TextField(title, value: Binding { value.wrappedValue == 0 ? nil : value.wrappedValue } set: { value.wrappedValue = max(0, $0 ?? 0) }, format: .number.grouping(.never), prompt: Text(usual))
    }
}

struct AutomationEditor: View {
    @Environment(AppModel.self) private var app
    let automation: Automation?
    let profiles: [ProfileRecord]
    let source: PageSource
    @State private var draft: Automation.Definition
    @State private var budgetValid = true

    init(automation: Automation?, profiles: [ProfileRecord], source: PageSource) {
        (self.automation, self.profiles, self.source) = (automation, profiles, source)
        _draft = State(initialValue: automation?.definition ?? .init())
    }

    private func text(_ path: WritableKeyPath<Automation.Definition, String?>) -> Binding<String> { Binding { draft[keyPath: path] ?? "" } set: { draft[keyPath: path] = $0 } }

    var body: some View {
        ActionSheet(title: automation.map { "Edit \($0.definition.name)" } ?? "New automation", action: automation == nil ? "Create" : "Save", isEnabled: draft.problem == nil && budgetValid, width: 580) {
            try await AutomationSettings(source.client).save(draft, as: automation?.id)
            source.reload()
            return true
        } content: {
            Form {
                Section {
                    TextField("Name", text: $draft.name, prompt: Text("Nightly check"))
                    Picker("Project", selection: $draft.workspaceId) {
                        if draft.workspaceId == 0 { Text("Choose…").tag(Int64(0)) }
                        ForEach(app.sidebar.sections.map(\.workspace)) { Text($0.title).tag($0.id) }
                    }
                }
                signal
                task
                RailFields(definition: $draft, budgetValid: $budgetValid)
                Section {
                    Toggle(isOn: $draft.rails.memoryEnabled) {
                        Text("Keep notes from run to run")
                        Text("The agent can write down something for the next time.")
                    }
                    if draft.target == nil {
                        Toggle("Archive its tasks when they are done", isOn: Binding { draft.rails.archiveWhenDone == true } set: { draft.rails.archiveWhenDone = $0 })
                    }
                }
            }
            .formStyle(.grouped)
            .frame(width: 540, height: 480)
            if let problem = draft.problem { Text(problem).foregroundStyle(.secondary) } else if automation == nil { Text("It starts off. Turn it on when you are ready.").foregroundStyle(.secondary) }
        }
    }

    private var signal: some View {
        Section("Starts") {
            Picker("When", selection: Binding { draft.signal.kind } set: { draft.choose(signal: $0) }) {
                Text("On a schedule").tag("cron")
                Text("When a GitHub workflow fails").tag("github.workflow_run")
                if !["cron", "github.workflow_run"].contains(draft.signal.kind) { Text(draft.signal.kind == "github.pr" ? "When a watched pull request changes" : draft.signal.kind).tag(draft.signal.kind) }
            }
            if draft.signal.kind == "cron" {
                TextField("Schedule, in UTC", text: text(\.signal.cron), prompt: Text("0 3 * * *")).font(.code(.body))
                let spec = draft.signal.cron ?? ""
                switch Result(catching: { try Cron(spec).next(3) }) {
                case .success(let times):
                    LabeledContent("Next, in your time") { VStack(alignment: .trailing) { ForEach(times, id: \.self) { Text($0.formatted(date: .abbreviated, time: .shortened)) } } }
                case .failure: Text("Minute, hour, day of the month, month, day of the week. Not more often than every 5 minutes.").foregroundStyle(.secondary)
                }
            } else if draft.signal.kind == "github.workflow_run" {
                TextField("Workflow", text: text(\.signal.workflow), prompt: Text("Its name or file"))
                TextField("Branch", text: text(\.signal.branch))
                ForEach(Automation.conclusions, id: \.self) { result in
                    Toggle(result == "failure" ? "It failed" : result == "cancelled" ? "It was cancelled" : "It ran out of time", isOn: Self.member(result, of: $draft.signal.conclusions))
                }
            } else if draft.signal.kind == "github.pr" { FollowUpEvents(definition: $draft) }
        }
    }

    static func member(_ item: String, of list: Binding<[String]?>) -> Binding<Bool> {
        Binding { list.wrappedValue?.contains(item) == true } set: { isIn in
            list.wrappedValue = (list.wrappedValue ?? []).filter { $0 != item } + (isIn ? [item] : [])
        }
    }

    private var task: some View {
        Section {
            if draft.target == nil {
                Picker("Profile", selection: $draft.template.profileId) {
                    if !profiles.contains(where: { $0.id == draft.template.profileId }) { Text(draft.template.profileId == 0 ? "Choose…" : "A profile that is gone").tag(draft.template.profileId) }
                    ForEach(profiles) { Text($0.name).tag($0.id) }
                }
                TextField("Model", text: $draft.template.model, prompt: Text("The exact id. There is no default"))
                Picker("Mode", selection: $draft.template.mode) {
                    ForEach(["default", "acceptEdits", "plan"], id: \.self) { Text($0).tag($0) }
                    if !["default", "acceptEdits", "plan"].contains(draft.template.mode) { Text(draft.template.mode.isEmpty ? "As the chat" : draft.template.mode).tag(draft.template.mode) }
                }
                Picker("Works in", selection: $draft.template.worktree) {
                    Text("As the profile says").tag(String?.none)
                    Text("A git worktree").tag(String?.some("git"))
                    Text("A scratch folder, without git").tag(String?.some("none"))
                }
            }
            TextField("Title", text: $draft.template.titleTemplate, prompt: Text("Nightly check of {{signal.repo}}"))
            LongField(title: "Prompt", text: $draft.template.promptTemplate, height: 110)
        } header: {
            Text(draft.target == nil ? "The Task" : "What the Chat Gets")
        } footer: {
            Text("Filled in: " + (draft.signal.kind == "github.pr" ? FollowUp.placeholders : Automation.placeholders).map { "{{signal.\($0)}}" }.joined(separator: " ") + ". Each is a single value, never an instruction. Nobody is there to answer, so modes that never ask need a permission in config.yaml.")
                .foregroundStyle(.secondary).textSelection(.enabled)
        }
    }
}

/// What is chosen, or the daemon's own choice while nobody changed it.
struct FollowUpEvents: View {
    @Binding var definition: Automation.Definition

    var body: some View {
        ForEach(FollowUp.events, id: \.0) { event, title in
            Toggle(title, isOn: Binding { (definition.signal.prEvents ?? FollowUp.usual).contains(event) } set: { isIn in
                let next = (definition.signal.prEvents ?? FollowUp.usual).filter { $0 != event } + (isIn ? [event] : [])
                definition.signal.prEvents = Set(next) == Set(FollowUp.usual) ? nil : next
            })
        }
    }
}

struct AutomationHistory: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    let automation: Automation
    let source: PageSource
    @State private var events: [AutomationEvent]?
    @State private var isEnd = true
    @State private var filter = ""
    @State private var memory: String?
    @State private var doing = Doing()
    @State private var isClearing = false

    var body: some View {
        let shown = (events ?? []).filter { filter.isEmpty || $0.decision == filter }
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("History of \(automation.definition.name)").font(.ui(.headline))
                Spacer()
                Picker("Show", selection: $filter) {
                    Text("Everything").tag("")
                    ForEach(AutomationEvent.decisions, id: \.self) { Text(AutomationEvent.title(of: $0)).tag($0) }
                }
                .fixedSize()
            }
            List {
                ForEach(shown) { row($0) }
                if events != nil, shown.isEmpty { Text(filter.isEmpty ? "Nothing has happened yet." : "None among those read so far.").foregroundStyle(.secondary) }
                if events == nil, doing.errors["read"] == nil { ProgressView() }
                if !isEnd { Button("Show Older") { read(before: events?.last?.id) }.disabled(doing.busy.contains("read")) }
                ErrorText(doing.errors["read"])
            }
            if automation.memoryEnabled, let memory {
                GroupBox {
                    ScrollView { Text(memory.isEmpty ? "Empty." : memory).font(.code(.caption)).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading) }.frame(height: 90)
                } label: {
                    HStack {
                        Text("What its agent noted")
                        Spacer()
                        Button("Clear…") { isClearing = true }.disabled(memory.isEmpty || doing.busy.contains("clear"))
                    }
                }
                ErrorText(doing.errors["clear"])
            }
            HStack {
                Spacer()
                Button("Done") { dismiss() }.keyboardShortcut(.defaultAction).alwaysEnabled()
            }
        }
        .padding(20)
        .frame(width: 640, height: 540)
        .task {
            read(before: nil)
            memory = try? await AutomationSettings(source.client).memory(of: automation.id)
        }
        .confirmationDialog("Clear what the agent noted?", isPresented: $isClearing) {
            Button("Clear", role: .destructive) {
                Task { if await doing.run("clear", { try await AutomationSettings(source.client).clearMemory(of: automation.id) }) { memory = "" } }
            }
        } message: { Text("Its next runs do without. This cannot be undone.") }
    }

    private func read(before id: Int64?) {
        Task {
            await doing.run("read") {
                let page = try await AutomationSettings(source.client).history(of: automation.id, before: id)
                events = (id == nil ? [] : events ?? []) + page.events
                isEnd = page.isEnd
            }
        }
    }

    private func row(_ event: AutomationEvent) -> some View {
        LabeledContent {
            if let id = event.taskId, let task = app.sidebar.task(id) {
                Button("Open Task") {
                    dismiss()
                    app.hub.open(task: id)
                }
                .help(task.title)
            }
        } label: {
            HStack {
                Pill(text: AutomationEvent.title(of: event.decision), tone: event.decision == "fire" ? .good : event.decision == "failed" ? .bad : ["capped", "paused"].contains(event.decision) ? .warning : .calm)
                Text(event.createdAt.formatted(date: .abbreviated, time: .shortened))
                if event.manual == true { Text("by hand").foregroundStyle(.secondary) }
                if event.catchup == true { Text("made up for").foregroundStyle(.secondary) }
            }
            if let reason = event.reason, !reason.isEmpty { Text(reason) }
            if let outcome = event.outcome, !outcome.isEmpty { Text("Ended: " + [outcome, event.note ?? ""].filter { !$0.isEmpty }.joined(separator: " · ")) }
        }
    }
}

// MARK: - Workflows

struct WorkflowSection: View {
    @Environment(AppModel.self) private var app
    let runs: [WorkflowRun]
    let source: PageSource
    @State private var project: Int64?
    @State private var workflows: [Workflow]?
    @State private var listed: Int64?
    @State private var inputs: [Int64: String] = [:]
    @State private var doing = Doing()
    @State private var stopping: WorkflowRun?
    @State private var open: Set<Int64> = []

    var body: some View {
        let projects = app.sidebar.sections.map(\.workspace)
        let chosen = project ?? projects.first?.id
        Section {
            Picker("Project", selection: Binding { chosen } set: { project = $0 }) { ForEach(projects) { Text($0.title).tag(Int64?.some($0.id)) } }
            ForEach(workflows ?? []) { flow in
                HStack {
                    Text(flow.name)
                    Text(flow.steps == 1 ? "1 step" : "\(flow.steps) steps").foregroundStyle(.secondary)
                    TextField("Input of \(flow.name)", text: Binding { inputs[flow.id] ?? "" } set: { inputs[flow.id] = $0 }, prompt: Text("Input, if it takes one")).labelsHidden()
                    Button("Start") {
                        act("start") {
                            let run = try await Workflows(source.client).start(flow.id, input: inputs[flow.id] ?? "")
                            inputs[flow.id] = nil
                            open.insert(run.id)
                        }
                    }
                    .disabled(doing.isBusy)
                }
            }
            if workflows?.isEmpty == true { Text("None is saved in this project. Write one and keep it with `smind workflow save`.").foregroundStyle(.secondary) }
            ErrorText(doing.errors["start"] ?? doing.errors["list"])
        } header: {
            Text("Workflows")
                .task(id: "\(chosen ?? 0) \(app.hub.changes.count(["workflow."]))") {
                    // Those of another project go at once. The same ones stay while they are read again, and so does what is typed beside them.
                    if listed != chosen { (workflows, listed, inputs) = (nil, chosen, [:]) }
                    guard let chosen else { return }
                    if let now = await doing.read("list", { try await Workflows(source.client).list(in: chosen) }) { workflows = now }
                }
        } footer: {
            Text("A workflow runs its steps one after another on one task.").foregroundStyle(.secondary)
        }
        Section {
            ForEach(runs) { run in
                DisclosureGroup(isExpanded: Binding { open.contains(run.id) } set: { if $0 { open.insert(run.id) } else { open.remove(run.id) } }) {
                    WorkflowSteps(run: run, source: source)
                } label: { row(run) }
            }
            if runs.isEmpty { Text("None yet.").foregroundStyle(.secondary) }
            ErrorText(doing.errors["run"])
        } header: {
            Text("Workflow Runs")
                .confirmationDialog(stopping.map { "Stop \($0.name)?" } ?? "", isPresented: Binding { stopping != nil } set: { if !$0 { stopping = nil } }, presenting: stopping) { run in
                    Button("Stop", role: .destructive) { act("run") { try await Workflows(source.client).stop(run.id) } }
                } message: { _ in Text("The step that runs now stops. You can go on from it later.") }
        }
    }

    private func row(_ run: WorkflowRun) -> some View {
        LabeledContent {
            Pill(text: WorkflowRun.title(of: run.status), tone: run.status == "done" ? .good : run.status == "failed" ? .bad : run.status == "stopped" ? .warning : .calm)
            if let id = run.taskId, id > 0, app.sidebar.task(id) != nil { Button("Open Task") { app.hub.open(task: id) } }
            if run.canRetry { Button("Go On") { act("run") { try await Workflows(source.client).retry(run.id) } }.disabled(doing.isBusy).help("From the step that stopped it") }
            if run.isRunning { Button("Stop…") { stopping = run }.disabled(doing.isBusy) }
        } label: {
            Text(run.name)
            Text("Started \(run.startedAt.formatted(.relative(presentation: .named)))" + (run.origin == "automation" ? " by an automation" : run.origin == "agent" ? " by an agent" : "")
                + (run.endedAt.map { ", ended \($0.formatted(.relative(presentation: .named)))" } ?? ""))
            if let error = run.error, !error.isEmpty { Text(error).foregroundStyle(.trouble) }
        }
    }

    private func act(_ name: String, _ work: @escaping @MainActor () async throws -> Void) {
        Task { if await doing.run(name, work) { source.reload() } }
    }
}

private struct WorkflowSteps: View {
    @Environment(AppModel.self) private var app
    let run: WorkflowRun
    let source: PageSource
    @State private var steps: [WorkflowRun.Step]?
    @State private var doing = Doing()

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(steps ?? []) { step in
                LabeledContent {
                    Pill(text: WorkflowRun.title(of: step.status), tone: step.status == "done" ? .good : step.status == "failed" ? .bad : .calm)
                    if let chat = step.chatId, chat > 0, let task = run.taskId, app.sidebar.task(task) != nil { Button("Open Chat") { app.hub.open(task: task, chat: chat) } }
                } label: {
                    Text("\(step.stepIndex + 1). \(step.stepId)" + (step.attempt > 1 ? ", try \(step.attempt)" : ""))
                    if let text = [step.summary, step.note].compactMap({ $0 }).first(where: { !$0.isEmpty }) { Text(text).textSelection(.enabled) }
                }
            }
            if steps?.isEmpty == true { Text("No step has started yet.").foregroundStyle(.secondary) }
            ErrorText(doing.errors["read"])
        }
        // The run is another value with every change of it, and its agents' turns move the steps.
        .task(id: "\(run.status) \(app.hub.changes.count(["workflow.", "run.status"]))") {
            if let now = await doing.read("read", { try await Workflows(source.client).steps(of: run.id) }) { steps = now }
        }
    }
}

// MARK: - Follow-up of a pull request

/// Under the watch of a pull request: sends its task a prompt when something changes there.
struct FollowUpRow: View {
    @Environment(AppModel.self) private var app
    let task: TaskItem
    let number: Int
    let isWatched: Bool
    @State private var found: (task: Int64, list: AutomationList, one: Automation?)?
    @State private var isOpen = false
    @State private var round = 0

    var body: some View {
        // The task's first chat.
        let chat = app.chat.taskID == task.id ? app.chat.chats.map(\.id).min() : nil
        // Not a group: with nothing in it there would be no view to ask, and so never an answer.
        VStack(alignment: .leading, spacing: 0) {
            if let found, found.task == task.id, isWatched || found.one != nil, let client = app.hub.changes.client {
                HStack {
                    Button(found.one == nil ? "Set Up a Follow-Up…" : "Follow-Up…") { isOpen = true }.disabled(found.one == nil && chat == nil)
                    if let one = found.one { Pill(text: one.state == .active ? "On" : one.state == .paused ? "Paused" : "Off", tone: one.state == .active ? .good : one.state == .paused ? .warning : .calm) }
                }
                .controlSize(.small)
                .sheet(isPresented: $isOpen) {
                    FollowUpSheet(
                        saved: found.one, draft: found.one?.definition ?? FollowUp.definition(for: task.id, in: task.workspaceID, chat: chat ?? 0, pr: number),
                        isWatched: isWatched, areOn: found.list.enabled, source: PageSource(client: client, reload: { round += 1 })
                    )
                }
            }
        }
        .task(id: "\(task.id) \(round) \(app.hub.changes.count(["automation.", "config."]))") {
            // Without an answer what is there stays, and with it what someone may be writing in the sheet.
            guard let client = app.hub.changes.client, let list = try? await AutomationSettings(client).list(), !Task.isCancelled else { return }
            found = (task.id, list, list.automations.first { $0.isFollowUp && $0.definition.target?.taskId == task.id })
        }
    }
}

struct FollowUpSheet: View {
    let saved: Automation?
    @State var draft: Automation.Definition
    let isWatched: Bool
    let areOn: Bool
    let source: PageSource
    @State private var doing = Doing()
    @State private var made: Int64?
    @State private var budgetValid = true

    private var settings: AutomationSettings { AutomationSettings(source.client) }

    var body: some View {
        let problem = draft.rails.maxRunsPerHour > FollowUp.mostRuns ? "At most \(FollowUp.mostRuns) starts in an hour." : draft.problem
        ActionSheet(title: draft.template.titleTemplate, action: saved == nil ? "Create and Turn On" : "Save", isEnabled: problem == nil && budgetValid && (saved != nil || isWatched), width: 540) {
            // Made but not turned on, it is not made again.
            let one = try await settings.save(draft, as: saved?.id ?? made)
            made = one.id
            if saved == nil { try await settings.turn(one.id, on: true) }
            source.reload()
            return true
        } content: {
            Text("When the pull request changes, this task gets one prompt. It never pushes by force and never merges.").foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            if !areOn { ConfigToggle(key: .automations, title: "Automations", help: "They are off, so nothing starts.") }
            if !isWatched { Label("The pull request is not watched now, so nothing starts it.", systemImage: "exclamationmark.triangle").foregroundStyle(.caution) }
            if let saved {
                if saved.state == .paused {
                    HStack {
                        Label(saved.pausedReason.flatMap { $0.isEmpty ? nil : $0 } ?? "It paused itself after failures.", systemImage: "pause.circle").foregroundStyle(.caution)
                        Spacer()
                        Button("Resume") { act { try await settings.resume(saved.id) } }.disabled(doing.isBusy)
                    }
                } else {
                    Toggle("On", isOn: Binding { saved.enabled } set: { isOn in act { try await settings.turn(saved.id, on: isOn) } }).toggleStyle(.switch).disabled(doing.isBusy)
                }
                ErrorText(doing.errors["turn"])
            }
            Form {
                Section("When") { FollowUpEvents(definition: $draft) }
                Section {
                    LongField(title: "Prompt", text: $draft.template.promptTemplate, height: 100)
                } footer: {
                    Text("Filled in: " + FollowUp.placeholders.map { "{{signal.\($0)}}" }.joined(separator: " ")).foregroundStyle(.secondary).textSelection(.enabled)
                }
                RailFields(definition: $draft, budgetValid: $budgetValid)
            }
            .formStyle(.grouped)
            .frame(width: 500, height: 380)
            if let problem { Text(problem).foregroundStyle(.caution) }
        }
    }

    private func act(_ work: @escaping @MainActor () async throws -> Void) { Task { if await doing.run("turn", work) { source.reload() } } }
}
