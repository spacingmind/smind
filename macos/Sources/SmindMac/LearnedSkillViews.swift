import SmindKit
import SwiftUI

/// Skills that wait for the user's word, in the main window's sidebar.
struct WaitingSkills: View {
    @Environment(AppModel.self) private var app
    let count: Int

    var body: some View {
        Button { app.hub.show(.learnedSkills) } label: {
            Label("Learned Skills", systemImage: SettingsPage.learnedSkills.symbol).badge(count)
        }
        .buttonStyle(.plain)
        .help(count == 1 ? "One skill waits for your word" : "\(count) skills wait for your word")
    }
}

/// Counts them.
struct CountsWaitingSkills: ViewModifier {
    @Environment(AppModel.self) private var app
    @Binding var count: Int

    func body(content: Content) -> some View {
        content.task(id: app.hub.changes.count(["learnedSkill.", "workspace."])) {
            guard let client = app.hub.changes.client else { return count = 0 }
            let next = (try? await LearnedSkills(client).status())?.pending ?? 0
            if !Task.isCancelled { count = next }
        }
    }
}

private enum SkillRoute: Hashable { case proposal(Int64), skill(Int64) }

private struct ProjectSkills {
    var status: LearningStatus
    var project: LearningStatus.Project
    var proposals: [SkillProposal]
    var skills: [LearnedSkill]
}

struct LearnedSkillsPage: View {
    var body: some View {
        ProjectPage(topics: ["learnedSkill.", "learning.", "config."]) { client, project in
            let api = LearnedSkills(client)
            async let status = api.status()
            async let proposals = api.proposals(in: project)
            async let skills = api.skills(in: project)
            let read = try await status
            guard let own = read.workspaces?.first(where: { $0.id == project }) else { throw RPCError(message: "The daemon does not know this project any more.") }
            return try await ProjectSkills(status: read, project: own, proposals: proposals, skills: skills)
        } content: { value, _, source in
            SkillList(value: value, source: source)
        }
        .navigationDestination(for: SkillRoute.self) { route in
            switch route {
            case .proposal(let id):
                DaemonPage(topics: ["learnedSkill."], key: "proposal \(id)") { try await LearnedSkills($0).proposal(id) } content: { ProposalPage(detail: $0, source: $1) }
                    .navigationTitle("Proposed Skill")
            case .skill(let id):
                DaemonPage(topics: ["learnedSkill."], key: "skill \(id)") { client in
                    let api = LearnedSkills(client), detail = try await api.skill(id)
                    let runs = await api.runs((detail.evidence ?? []).map(\.runId) + (detail.ledger ?? []).compactMap(\.runId) + [detail.skill.createdByRun ?? ""])
                    return (detail, runs)
                } content: { SkillPage(detail: $0.0, runs: $0.1, source: $1) }
                    .navigationTitle("Learned Skill")
            }
        }
    }
}

private struct SkillList: View {
    let value: ProjectSkills
    let source: PageSource
    @State private var doing = Doing()
    @State private var isForgetting = false
    @State private var typed = ""

    var body: some View {
        let project = value.project
        Form {
            Section {
                ConfigToggle(key: .learning, title: "Learn from runs", help: "For every project. While this is off nothing is collected, and no agent gets a learned skill.")
                Toggle(isOn: Binding { project.learns } set: { isOn in
                    Task { if await doing.run("mode", { try await LearnedSkills(source.client).setLearning(isOn, in: project.id) }) { source.reload() } }
                }) {
                    Text("Learn from \(project.title)")
                    Text("Parts of this project's chats go to the model, which looks for what can be used again. What it finds is a proposal: no agent gets it before you approve it.")
                }
                .disabled(!value.status.enabled || doing.isBusy)
                ErrorText(doing.errors["mode"])
                if project.learns, let budget = project.budget { BudgetRows(budget: budget) }
            }
            Section("Waits for Your Word") {
                ForEach(value.proposals) { proposal in
                    NavigationLink(value: SkillRoute.proposal(proposal.id)) {
                        LabeledContent {
                            if let duplicate = proposal.duplicate { Pill(text: "Like another", tone: .warning).help(duplicate) }
                            Pill(text: proposal.title)
                        } label: {
                            Text(proposal.name)
                            Text(proposal.summary)
                            Text("Proposed \(proposal.createdAt.formatted(.relative(presentation: .named)))")
                        }
                    }
                }
                if value.proposals.isEmpty { Text("Nothing. When a run shows something that can be used again, it comes here first.").foregroundStyle(.secondary) }
            }
            skills("In Use", value.skills.filter { $0.status != "archived" }, project.learns ? "None yet. What you approve becomes a skill that agents of this project can load." : "None yet. Turn learning on to collect proposals.")
            skills("Archived", value.skills.filter { $0.status == "archived" }, "None.")
            Section {
                Button("Forget Everything…", role: .destructive) {
                    typed = ""
                    isForgetting = true
                }
            } footer: {
                Text("Deletes every proposal, skill, version and record that was learned in \(project.title).").foregroundStyle(.secondary)
            }
        }
        .formStyle(.grouped)
        .sheet(isPresented: $isForgetting) {
            ActionSheet(title: "Forget everything learned in \(project.title)?", action: "Forget Everything", isDestructive: true, isEnabled: typed == project.title) {
                try await LearnedSkills(source.client).forget(project.id)
                source.reload()
                return true
            } content: {
                Text("This deletes the project's proposals, learned skills, versions, history and learning jobs for good. A try that runs is stopped. Skills that you wrote yourself stay.")
                    .fixedSize(horizontal: false, vertical: true)
                TextField("Type \(project.title) to go on", text: $typed)
            }
        }
    }

    private func skills(_ title: String, _ skills: [LearnedSkill], _ empty: String) -> some View {
        Section(title) {
            ForEach(skills) { skill in
                NavigationLink(value: SkillRoute.skill(skill.id)) {
                    LabeledContent { SkillPills(skill: skill) } label: {
                        Text(skill.name)
                        Text(skill.description)
                        Text("Offered to \(skill.offeredRuns) runs, loaded in \(skill.loadedRuns), \(skill.rate)")
                    }
                }
            }
            if skills.isEmpty { Text(empty).foregroundStyle(.secondary) }
        }
    }
}

private struct BudgetRows: View {
    let budget: LearningStatus.Budget

    var body: some View {
        LabeledContent {
            VStack(alignment: .trailing) {
                bar("Cost", budget.costShare, budget.cost)
                bar("Tokens", budget.tokenShare, budget.tokens)
            }
            .tint(budget.isTight ? .orange : nil)
        } label: {
            Text("Used in the last \(budget.windowHours) hours")
            if budget.isUsedUp { Text("Learning waits until the use drops. Nothing is lost.").foregroundStyle(.caution) }
            if let count = budget.unreportedRuns, count > 0 { Text(count == 1 ? "One run did not say what it used, so that is a guess." : "\(count) runs did not say what they used, so that is a guess.") }
        }
    }

    private func bar(_ title: String, _ share: Double, _ text: String) -> some View {
        ProgressView(value: share) { Text("\(title): \(text)").font(.ui(.caption)) }.frame(width: 180)
    }
}

private struct SkillPills: View {
    let skill: LearnedSkill
    var body: some View {
        if skill.pinned { Pill(text: "Pinned", symbol: "pin") }
        if skill.probation { Pill(text: "On trial", tone: .warning).help("Too few runs have had it to say whether it is any good") }
        if skill.status != "active" { Pill(text: skill.status.capitalized) }
    }
}

/// Opens the chat of a run that something was learned from, when that is still there.
private struct RunButton: View {
    @Environment(AppModel.self) private var app
    let run: RunSummary?
    var body: some View {
        if let run { Button("Open Chat") { app.hub.open(task: run.taskID, chat: run.chatID) }.buttonStyle(.link) }
    }
}

private struct EvidenceRows: View {
    let evidence: [SkillEvidence]
    let runs: [String: RunSummary]
    var body: some View {
        ForEach(Array(evidence.enumerated()), id: \.offset) { _, one in
            LabeledContent { RunButton(run: runs[one.runId]) } label: {
                Text(one.title)
                Text("“\(one.quote)”").textSelection(.enabled)
            }
        }
        if evidence.isEmpty { Text("Nothing was recorded.").foregroundStyle(.secondary) }
    }
}

private struct SkillBody: View {
    let text: String
    var body: some View {
        Text(text).font(.code(.callout)).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct ProposalPage: View {
    enum Sheet: String, Identifiable { case edit, merge, reject; var id: String { rawValue } }

    let detail: SkillProposalDetail
    let source: PageSource
    @State private var doing = Doing()
    @State private var sheet: Sheet?

    var body: some View {
        let proposal = detail.proposal, items = proposal.items ?? [], troubles = detail.troubles
        let canApprove = troubles.isEmpty && !doing.isBusy
        Form {
            Section {
                LabeledContent {
                    Pill(text: proposal.isPending ? proposal.title : proposal.status.capitalized, tone: proposal.status == "approved" ? .good : .calm)
                } label: {
                    Text(proposal.name).font(.ui(.title3).bold()).textSelection(.enabled)
                    if let reason = items.first?.reason, !reason.isEmpty { Text(reason) }
                    if let note = proposal.note, !note.isEmpty { Text("Note: \(note)") }
                    Text("Proposed \(proposal.createdAt.formatted(.relative(presentation: .named)))")
                }
                if proposal.malformed == true { Label("It cannot be read, so it cannot be approved. Reject it to clear it.", systemImage: "exclamationmark.triangle").foregroundStyle(.caution) }
                if let duplicate = proposal.duplicate {
                    Label(detail.merge == nil ? "\(duplicate). That one is yours or a plugin's, and is never changed. This can still be a skill of its own." : "\(duplicate). Merge this into it to keep one, or keep both.", systemImage: "doc.on.doc")
                        .foregroundStyle(.caution)
                }
                if !troubles.isEmpty {
                    Label(troubles.joined(separator: " ") + " Reject it. It can be proposed again.", systemImage: "clock.arrow.circlepath").foregroundStyle(.caution)
                }
                if proposal.isPending {
                    HStack {
                        if proposal.malformed != true {
                            if detail.merge != nil { Button("Merge…") { sheet = .merge }.disabled(!canApprove) }
                            Button(detail.merge == nil ? "Approve" : "Keep Both") { act("approve") { try await LearnedSkills(source.client).approve(proposal.id) } }.disabled(!canApprove)
                            if proposal.kind == "create" { Button("Edit First…") { sheet = .edit }.disabled(!canApprove) }
                        }
                        Button("Reject…") { sheet = .reject }.disabled(doing.isBusy)
                        if doing.busy.contains("approve") { ProgressView().controlSize(.small) }
                    }
                    ErrorText(doing.errors["approve"])
                }
            }
            ForEach(Array(items.filter { $0.action != "delete" }.enumerated()), id: \.offset) { _, item in
                Section(item.action == "patch" ? "Changes \(item.name)" : "What It Says") {
                    if item.action == "patch" { DiffText(text: item.difference(from: item.targetSkillId.flatMap { detail.targets[$0] })) } else {
                        LabeledContent("Used when") { Text(item.description).textSelection(.enabled) }
                        SkillBody(text: item.body)
                    }
                }
            }
            if let target = detail.merge?.target {
                Section("The One That Is There: \(target.name)") {
                    LabeledContent("Used when") { Text(target.description).textSelection(.enabled) }
                    SkillBody(text: target.body ?? "")
                }
            }
            let gone = items.filter { $0.action == "delete" }
            if !gone.isEmpty {
                Section("Archived With This") {
                    ForEach(Array(gone.enumerated()), id: \.offset) { _, item in
                        LabeledContent(item.name, value: [item.absorbedInto.flatMap { $0.isEmpty ? nil : "becomes part of \($0)" }, item.reason].compactMap { $0 }.joined(separator: ", "))
                    }
                }
            }
            Section("Learned From") {
                EvidenceRows(evidence: proposal.evidence ?? [], runs: detail.runs)
                if let seen = detail.prevalence { ForEach(Array((seen.signatures ?? []).enumerated()), id: \.offset) { _, one in Text(seen.text(one)).foregroundStyle(.secondary) } }
            }
            if proposal.isPending, proposal.malformed != true { ProbeSection(proposal: proposal.id, probe: detail.probe, runs: detail.runs, source: source) }
        }
        .formStyle(.grouped)
        .sheet(item: $sheet) { ProposalSheet(sheet: $0, detail: detail, source: source) }
    }

    private func act(_ name: String, _ work: @escaping @MainActor () async throws -> Void) {
        Task { if await doing.run(name, work) { source.reload() } }
    }
}

struct ProposalSheet: View {
    let sheet: ProposalPage.Sheet
    let detail: SkillProposalDetail
    let source: PageSource
    @State private var description: String
    @State private var text: String

    init(sheet: ProposalPage.Sheet, detail: SkillProposalDetail, source: PageSource) {
        (self.sheet, self.detail, self.source) = (sheet, detail, source)
        let first = detail.proposal.items?.first
        _description = State(initialValue: first?.description ?? "")
        _text = State(initialValue: sheet == .reject ? "" : sheet == .merge ? detail.merge?.target.body ?? "" : first?.body ?? "")
    }

    var body: some View {
        let id = detail.proposal.id, api = LearnedSkills(source.client)
        let problem = sheet == .reject ? nil : SkillText.problem(description: sheet == .edit ? description : nil, body: text)
        ActionSheet(title: sheet == .reject ? "Reject this?" : sheet == .merge ? "Merge into \(detail.merge?.target.name ?? "")" : "Edit \(detail.proposal.name)",
                    action: sheet == .reject ? "Reject" : "Approve", isEnabled: problem == nil) {
            switch sheet {
            case .reject: try await api.reject(id, note: text)
            case .edit: try await api.approve(id, description: description, body: text)
            case .merge: try await api.approve(id, body: text, mergeInto: detail.merge?.target.name)
            }
            source.reload()
            return true
        } content: {
            switch sheet {
            case .reject:
                LongField(title: "Why it is not wanted", help: "If you like. What learns from the runs reads this too.", text: $text)
            case .edit:
                TextField("Used when", text: $description, prompt: Text("Use when …"))
                LongField(title: "Instructions", help: "\(SkillText.lines(text)) of \(SkillText.mostLines) lines", text: $text, height: 220)
            case .merge:
                Text("What the skill says afterwards. It starts with what it says now.")
                LongField(title: "Instructions", help: "\(SkillText.lines(text)) of \(SkillText.mostLines) lines", text: $text, height: 160)
                DisclosureGroup("What was proposed") { ScrollView { SkillBody(text: detail.proposal.items?.first?.body ?? "") }.frame(height: 110) }
            }
            if let problem { Text(problem).foregroundStyle(.caution) }
        }
    }
}

/// The run that a skill was learned from once more, with and without it, before the user decides.
struct ProbeSection: View {
    let proposal: Int64
    let probe: SkillProbe?
    let runs: [String: RunSummary]
    let source: PageSource
    @State private var doing = Doing()
    @State private var isQuick = false
    @State private var estimate: (quick: Bool, value: SkillProbe.Estimate)?
    @State private var error: String?

    var body: some View {
        let isRunning = probe?.isRunning == true
        Section {
            if let probe {
                LabeledContent {
                    Pill(text: probe.result ?? "", tone: probe.isHarmful ? .bad : .calm)
                } label: {
                    Text(isRunning ? "\(SkillProbe.time(probe.elapsedMs)), \(probe.spent)" : "Took \(SkillProbe.time(probe.elapsedMs)) and \(probe.costUSD.formatted(.currency(code: "USD")))")
                    if let reason = probe.verdictReason, !reason.isEmpty { Text(reason) }
                    if probe.quick, !isRunning { Text("A quick try cannot tell chance from effect.") }
                }
                ForEach(probe.arms ?? []) { arm in
                    LabeledContent {
                        Text(arm.hasStarted ? "\(arm.state), \(SkillProbe.time(arm.elapsedMs)), \(arm.costUSD.formatted(.currency(code: "USD")))" : arm.state)
                        RunButton(run: arm.runId.flatMap { runs[$0] })
                    } label: {
                        Text(arm.title)
                        if let failed = arm.failureRecurred { Text(failed ? "It failed the same way" : "It did not fail that way") }
                    }
                }
                if let contrast = probe.contrast {
                    LabeledContent("The skill was loaded", value: contrast.loaded ? "Yes" : "No")
                    ForEach(contrast.metrics ?? []) { metric in
                        LabeledContent(metric.title) {
                            Text("\(metric.text(metric.a)) without, \(metric.text(metric.b)) with: \(metric.change)" + (metric.noise.map { ", chance ±\(metric.text($0))" } ?? ""))
                                .foregroundStyle(metric.worse ? .caution : .secondary)
                            if metric.worse { Text("Worse").foregroundStyle(.caution) }
                        }
                    }
                }
                if let diff = probe.arms?.first(where: { $0.role == "B" })?.diff, !diff.isEmpty { DisclosureGroup("What it changed with the skill") { DiffText(text: diff) } }
            }
            if isRunning {
                Button("Stop") { act("stop") { try await LearnedSkills(source.client).cancelProbe(proposal) } }.disabled(doing.isBusy)
                ErrorText(doing.errors["stop"])
            } else { start }
        } header: {
            Text("Try It")
                .task(id: "\(isQuick) \(isRunning)") {
                    guard !isRunning else {
                        // The daemon does not announce every step.
                        while !Task.isCancelled {
                            try? await Task.sleep(for: .seconds(5))
                            if !Task.isCancelled { source.reload() }
                        }
                        return
                    }
                    do {
                        let value = try await LearnedSkills(source.client).estimate(proposal, quick: isQuick)
                        if !Task.isCancelled { (estimate, error) = ((isQuick, value), nil) }
                    } catch { if !Task.isCancelled { (estimate, self.error) = (nil, error.localizedDescription) } }
                }
        } footer: {
            Text("This runs what it was learned from once more, with and without it. It costs money, and it says only whether the skill helps there. The decision stays yours.").foregroundStyle(.secondary)
        }
    }

    @ViewBuilder private var start: some View {
        if let value = estimate?.value {
            if value.isImpossible { Text(value.reasons?.first?.message ?? "").foregroundStyle(.secondary) } else {
                Picker("How thorough", selection: $isQuick) {
                    Text("Three runs, to tell chance from effect").tag(false)
                    Text("Two runs").tag(true)
                }
                // Never with a price that is for the other choice.
                let isCurrent = estimate?.quick == isQuick
                Button((probe == nil ? "Try It" : "Try Again") + (value.eligible && isCurrent ? " (\(value.price))" : "")) {
                    let quick = isQuick
                    act("start") { try await LearnedSkills(source.client).startProbe(proposal, quick: quick) }
                }
                .disabled(!value.eligible || !isCurrent || doing.isBusy)
                if isCurrent { ForEach(value.reasons ?? [], id: \.code) { Text($0.message).foregroundStyle(.secondary) } }
                ErrorText(doing.errors["start"])
            }
        } else if let error { Text(error).foregroundStyle(.secondary) } else { ProgressView().controlSize(.small) }
    }

    private func act(_ name: String, _ work: @escaping @MainActor () async throws -> Void) {
        Task { if await doing.run(name, work) { source.reload() } }
    }
}

struct SkillPage: View {
    @Environment(\.dismiss) private var dismiss
    let detail: LearnedSkillDetail
    let runs: [String: RunSummary]
    let source: PageSource
    @State private var doing = Doing()
    @State private var isExporting = false
    @State private var isDeleting = false
    @State private var restored: LearnedSkillDetail.Version?

    var body: some View {
        let skill = detail.skill
        Form {
            Section {
                LabeledContent { SkillPills(skill: skill) } label: {
                    Text(skill.name).font(.ui(.title3).bold()).textSelection(.enabled)
                    Text(skill.description).textSelection(.enabled)
                }
                HStack {
                    if skill.status == "archived" { button("Bring Back", .restore) } else {
                        button(skill.pinned ? "Unpin" : "Pin", skill.pinned ? .unpin : .pin)
                        if skill.status == "active" { button("Turn Off", .disable) } else { button("Turn On", .enable) }
                        button("Archive", .archive)
                    }
                    Button("Export…") { isExporting = true }
                    Button("Delete…", role: .destructive) { isDeleting = true }
                    if doing.isBusy { ProgressView().controlSize(.small) }
                }
                .disabled(doing.isBusy)
                ErrorText(doing.errors["act"])
            }
            Section("Instructions") { SkillBody(text: detail.body) }
            Section("Use") { ForEach(skill.usage, id: \.title) { LabeledContent($0.title, value: $0.text) } }
            Section("Learned From") {
                LabeledContent {
                    RunButton(run: skill.createdByRun.flatMap { runs[$0] })
                } label: { Text("By the \(skill.source), \(skill.createdAt.formatted(.relative(presentation: .named)))") }
                EvidenceRows(evidence: detail.evidence ?? [], runs: runs)
            }
            Section("Versions") {
                ForEach(detail.history) { version in
                    DisclosureGroup {
                        if let changes = detail.changes(in: version) {
                            if changes.isEmpty { Text("Nothing changed.").foregroundStyle(.secondary) } else { DiffText(text: changes) }
                        } else { SkillBody(text: version.body) }
                    } label: {
                        LabeledContent {
                            if version.version == skill.version { Pill(text: "Now", tone: .good) } else { Button("Go Back to This…") { restored = version }.disabled(doing.isBusy) }
                        } label: {
                            Text("Version \(version.version)")
                            Text("\(version.actor), \(version.createdAt.formatted(.relative(presentation: .named)))")
                        }
                    }
                }
            }
            Section("History") {
                ForEach(detail.ledger ?? []) { entry in
                    LabeledContent {
                        RunButton(run: entry.runId.flatMap { runs[$0] })
                        Text(entry.createdAt, format: .relative(presentation: .named)).foregroundStyle(.secondary)
                    } label: {
                        Text("\(entry.action.capitalized), by \(entry.actor)")
                        if !entry.text.isEmpty { Text(entry.text) }
                    }
                }
                if detail.ledger?.isEmpty != false { Text("Nothing yet.").foregroundStyle(.secondary) }
            }
        }
        .formStyle(.grouped)
        .sheet(isPresented: $isExporting) { SkillExportSheet(skill: skill, source: source) }
        .confirmationDialog("Delete \(skill.name)?", isPresented: $isDeleting) {
            Button("Delete", role: .destructive) {
                Task { if await doing.run("act", { try await LearnedSkills(source.client).act(.delete, on: skill.id) }) { dismiss() } }
            }
        } message: { Text("The skill and its history go for good. Turn it off or archive it to only keep agents from using it.") }
        .confirmationDialog("Go back to version \(restored?.version ?? 0)?", isPresented: Binding { restored != nil } set: { if !$0 { restored = nil } }, presenting: restored) { version in
            Button("Go Back") { act { try await LearnedSkills(source.client).goBack(skill.id, to: version.version) } }
        } message: { _ in Text("What it said then becomes a new version. The versions in between stay.") }
    }

    private func button(_ title: String, _ action: LearnedSkills.Action) -> some View {
        Button(title) { act { try await LearnedSkills(source.client).act(action, on: detail.skill.id) } }
    }

    private func act(_ work: @escaping @MainActor () async throws -> Void) {
        Task { if await doing.run("act", work) { source.reload() } }
    }
}

struct SkillExportSheet: View {
    let skill: LearnedSkill
    let source: PageSource
    @State private var target = SkillExport.Target.repo
    @State private var replaces = false
    @State private var result: SkillExport?

    var body: some View {
        ActionSheet(title: "Export \(skill.name)", action: "Export", isFinished: result.map { !$0.isRefused } ?? false) {
            result = try await LearnedSkills(source.client).export(skill.id, to: target, replacing: replaces && result?.isRefused == true)
            source.reload()
            return false
        } content: {
            Text("This writes a SKILL.md on the daemon's computer. The file is yours from then on: what changes here later does not change it.").fixedSize(horizontal: false, vertical: true)
            Picker("Write it to", selection: $target) { ForEach(SkillExport.Target.allCases, id: \.self) { Text($0.title).tag($0) } }
                .pickerStyle(.radioGroup)
                .onChange(of: target) { (result, replaces) = (nil, false) }
            if let result {
                if result.isRefused {
                    Text("Another SKILL.md is there and was left alone: \((result.skipped ?? []).joined(separator: ", "))").foregroundStyle(.caution).textSelection(.enabled)
                    Toggle("Replace it", isOn: $replaces)
                } else {
                    Text(result.files?.isEmpty != false ? "It was there already, as it is now." : "Written to \(result.dir)").textSelection(.enabled)
                }
            }
        }
    }
}
