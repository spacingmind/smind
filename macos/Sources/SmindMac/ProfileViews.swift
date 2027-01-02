import SmindKit
import SwiftUI

/// Saved run settings, and the seats of a team: what an agent is told and what it may do.
struct ProfilesPage: View {
    @Environment(AppModel.self) private var app
    @State private var sheet: ProfileSheet?

    var body: some View {
        DaemonPage(topics: ["profile.", "provider.", "plugin."]) { client in
            let settings = ProfileSettings(client)
            async let profiles = settings.profiles()
            async let providers = settings.providers()
            async let skills = settings.skills()
            // Not every daemon has role prompts.
            async let pack = settings.rolePack()
            return try await ProfilesState(profiles: profiles, providers: providers, skills: (try? skills) ?? [], pack: try? pack)
        } content: { state, source in
            content(state, source)
                .onChange(of: app.hub.profileToWrite, initial: true) { _, draft in
                    guard let draft else { return }
                    app.hub.profileToWrite = nil
                    sheet = .edit(draft)
                }
        }
    }

    private func content(_ state: ProfilesState, _ source: PageSource) -> some View {
        Form {
            if let pack = state.pack {
                Section {
                    LabeledContent {
                        if !pack.open.isEmpty { Button("Review…") { sheet = .rolePack } }
                    } label: {
                        Text(pack.seatsWithUpdates > 0 ? "The prompts of \(pack.seatsWithUpdates) built-in \(pack.seatsWithUpdates == 1 ? "role has" : "roles have") updates" : "The built-in roles have their newest prompts")
                        Text("Version \(pack.packVersion)")
                    }
                }
            }
            Section {
                ForEach(state.profiles) { row($0, state) }
                if state.profiles.isEmpty { Text("No profiles yet. One keeps an agent, a model and a mode under a name.").foregroundStyle(.secondary) }
            } footer: {
                Text("New chats start with the default profile, unless their project has its own.").foregroundStyle(.secondary)
            }
        }
        .formStyle(.grouped)
        .toolbar { Button("New Profile", systemImage: "plus") { sheet = .edit(ProfileDraft()) }.help("New profile") }
        .sheet(item: $sheet) { sheet in
            switch sheet {
            case .edit(let draft): ProfileEditor(draft: draft, state: state, source: source)
            case .rolePack: if let pack = state.pack { RolePackSheet(pack: pack, source: source) }
            case .delete(let profile): DeleteProfileSheet(profile: profile, source: source)
            }
        }
    }

    private func row(_ profile: ProfileRecord, _ state: ProfilesState) -> some View {
        let options = app.chat.options, isDefault = options.defaultProfileID == profile.id
        return LabeledContent {
            if isDefault { Pill(text: "Default") }
            if let owner = profile.owner { Pill(text: owner) }
            Menu("Actions for \(profile.name)", systemImage: "ellipsis") {
                Button(isDefault ? "Do Not Use as Default" : "Use as Default") { options.setDefault(profile: isDefault ? nil : profile.id) }
                if !profile.isOwned {
                    Button("Edit…") { sheet = .edit(ProfileDraft(profile)) }
                    Divider()
                    Button("Delete…", role: .destructive) { sheet = .delete(profile) }
                }
            }
            .labelStyle(.iconOnly).menuStyle(.button).buttonStyle(.borderless).menuIndicator(.hidden).fixedSize()
        } label: {
            Text(profile.name)
            Text(state.summary(profile))
            if let notes = profile.notes, !notes.isEmpty { Text(notes).lineLimit(2) }
            if let limits = profile.limitsNotEnforced, !limits.isEmpty {
                Text("Its agent cannot keep to: \(limits.map { $0.replacingOccurrences(of: "_", with: " ") }.joined(separator: ", "))").foregroundStyle(.caution)
            }
        }
    }
}

struct ProfilesState {
    var profiles: [ProfileRecord]
    var providers: [Provider]
    var skills: [SkillEntry]
    var pack: RolePack?

    func provider(_ id: String) -> Provider? { providers.first { $0.id == id } }

    func summary(_ profile: ProfileRecord) -> String {
        let info = provider(profile.provider)
        var parts = [info?.label ?? profile.provider]
        if let model = profile.model, !model.isEmpty { parts.append(info?.modelName(model) ?? model) }
        if let mode = profile.permissionMode, !mode.isEmpty { parts.append(info?.mode(mode)?.label ?? mode) }
        if let level = profile.thinkingLevel, !level.isEmpty { parts.append(info?.thinkingChoices(model: profile.model ?? "").first { $0.id == level }?.label ?? level) }
        if profile.autoAccept == true { parts.append("Auto-accept") }
        return parts.joined(separator: " · ")
    }
}

enum ProfileSheet: Identifiable {
    case edit(ProfileDraft), rolePack, delete(ProfileRecord)

    var id: String {
        switch self {
        case .edit(let draft): "edit \(draft.id ?? 0)"
        case .rolePack: "roles"
        case .delete(let profile): "delete \(profile.id)"
        }
    }
}

struct DeleteProfileSheet: View {
    @Environment(AppModel.self) private var app
    let profile: ProfileRecord
    let source: PageSource

    var body: some View {
        ActionSheet(title: "Delete \(profile.name)?", action: "Delete", isDestructive: true) {
            try await ProfileSettings(source.client).delete(profile.id)
            if app.chat.options.defaultProfileID == profile.id { app.chat.options.setDefault(profile: nil) }
            source.reload()
            return true
        } content: {
            Text("Tasks that ran with it keep their history.")
        }
    }
}

struct ProfileEditor: View {
    @State var draft: ProfileDraft
    let state: ProfilesState
    let source: PageSource

    var body: some View {
        let info = state.provider(draft.provider), problem = draft.problem(among: state.profiles)
        ActionSheet(title: draft.id == nil ? "New profile" : "Edit profile", action: "Save", isEnabled: problem == nil, width: 560) {
            try await ProfileSettings(source.client).save(draft, provider: info)
            source.reload()
            return true
        } content: {
            Form {
                Section {
                    TextField("Name", text: $draft.name, prompt: Text("Quick fixes"))
                    agent(info)
                    TextField("Notes", text: $draft.notes, prompt: Text("When to use it"), axis: .vertical).lineLimit(1...4)
                }
                team
                limit
            }
            .formStyle(.grouped)
            .frame(width: 520, height: 460)
            if let problem, !draft.name.isEmpty { Text(problem).foregroundStyle(.caution) }
        }
    }

    @ViewBuilder private func agent(_ info: Provider?) -> some View {
        Picker("Agent", selection: Binding { draft.provider } set: { draft.choose(provider: $0, model: "", from: state.provider($0)) }) {
            ForEach(state.providers) { Text($0.label).tag($0.id) }
            if info == nil { Text(draft.provider).tag(draft.provider) }
        }
        Picker("Model", selection: Binding { draft.model } set: { draft.choose(provider: draft.provider, model: $0, from: info) }) {
            Text("Default model").tag("")
            ForEach(info?.models ?? []) { Text($0.label).tag($0.id) }
            if !draft.model.isEmpty, info?.models?.contains(where: { $0.id == draft.model }) != true { Text(draft.model).tag(draft.model) }
        }
        if let modes = info?.modes, !modes.isEmpty {
            Picker(selection: $draft.permissionMode) {
                Text("The agent's own default").tag("")
                ForEach(modes) { Text($0.label).tag($0.id) }
            } label: {
                Text("Mode")
                if let mode = info?.mode(draft.permissionMode) {
                    if mode.autoApproves == true { Text(mode.description ?? "Acts without asking.").foregroundStyle(.caution) } else if let text = mode.description { Text(text) }
                }
            }
        }
        let choices = info?.thinkingChoices(model: draft.model) ?? []
        if !choices.isEmpty { Picker("Thinking", selection: $draft.thinkingLevel) { ForEach(choices) { Text($0.label).tag($0.id) } } }
        if info?.supportsAutoAccept == true {
            Toggle(isOn: $draft.autoAccept) {
                Text("Auto-accept")
                Text("Approves every permission request of this agent.")
            }
        }
        if info?.canAsk == true {
            Toggle(isOn: $draft.agentQuestions) {
                Text("May ask questions")
                Text("The agent can stop and ask you something during a run.")
            }
        }
        Toggle(isOn: $draft.codeMode) {
            Text("Code mode")
            Text("The agent can call its tools from small scripts, in a sandbox.")
        }
    }

    private var team: some View {
        Section {
            Picker(selection: $draft.tools) {
                Text("As in any run").tag(ProfileDraft.Tools.unmanaged)
                Text("On").tag(ProfileDraft.Tools.on)
                Text("Off").tag(ProfileDraft.Tools.off)
            } label: {
                Text("Tools for other tasks")
                Text("Whether it can start and steer agents of its own.")
            }
            Picker("May start", selection: $draft.children) {
                Text("No agents").tag(ProfileDraft.Children.none)
                Text("Agents that start none themselves").tag(ProfileDraft.Children.leaf)
                Text("Agents of certain profiles").tag(ProfileDraft.Children.profiles)
            }
            .disabled(draft.tools == .off)
            if draft.children == .profiles {
                let others = state.profiles.filter { $0.id != draft.id && !$0.isOwned }
                if others.isEmpty { Text("There is no other profile yet.").foregroundStyle(.secondary) }
                ForEach(others) { other in
                    Toggle(isOn: Binding { draft.childIDs.contains(other.id) } set: { isOn in
                        draft.childIDs.removeAll { $0 == other.id }
                        if isOn { draft.childIDs.append(other.id) }
                    }) {
                        Text(other.name)
                        Text(state.summary(other))
                    }
                }
            }
            LabeledContent("Skills") {
                Menu("Add") {
                    ForEach(state.skills.filter { !draft.skills.contains($0.name) }) { skill in
                        Button {
                            draft.skills.append(skill.name)
                        } label: {
                            Text(skill.name)
                            if let text = skill.description, !text.isEmpty { Text(text) }
                        }
                    }
                }
                .fixedSize()
                .disabled(state.skills.allSatisfy { draft.skills.contains($0.name) })
            }
            ForEach(draft.skills, id: \.self) { skill in
                HStack {
                    Text(skill).font(.code(.callout))
                    Spacer()
                    Button("Remove \(skill)", systemImage: "minus.circle") { draft.skills.removeAll { $0 == skill } }.labelStyle(.iconOnly).buttonStyle(.borderless)
                }
            }
            VStack(alignment: .leading) {
                HStack {
                    Text("Instructions")
                    Spacer()
                    Text("\(draft.instructions.utf8.count) of \(ProfileDraft.longestInstructions) bytes").font(.ui(.caption)).foregroundStyle(.secondary)
                }
                TextEditor(text: $draft.instructions).font(.code(.callout)).frame(height: 110).accessibilityLabel("Instructions")
            }
        } header: {
            Text("Its Part in a Team")
        }
    }

    private var limit: some View {
        Section {
            Picker("At a rate limit", selection: $draft.onLimit) {
                Text("Stop").tag(ProfileDraft.Limit.none)
                Text("Wait and go on").tag(ProfileDraft.Limit.wait)
                Text("Another profile takes over").tag(ProfileDraft.Limit.fallback)
            }
            if draft.onLimit == .fallback {
                // The daemon takes only one on another provider.
                let others = state.profiles.filter { $0.id != draft.id && !$0.isOwned && $0.provider != draft.provider }
                Picker("Takes over", selection: $draft.fallbackID) {
                    Text("Choose…").tag(Int64?.none)
                    ForEach(others) { Text("\($0.name) (\(state.provider($0.provider)?.label ?? $0.provider))").tag(Int64?.some($0.id)) }
                }
            }
        }
    }
}

/// New prompts for the built-in roles, with what each would change. Nothing changes until the user takes it.
struct RolePackSheet: View {
    @State var pack: RolePack
    let source: PageSource
    @State private var outcome: RolePack.Outcome?
    @State private var doing = Doing()
    @State private var asked: (seat: String, field: RolePack.Field)?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Updates of the built-in roles, version \(pack.packVersion)").font(.ui(.headline))
            Text("Nothing changes until you take it. The daemon first saves a copy of every profile that it changes.").foregroundStyle(.secondary)
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    ForEach(pack.open) { seat in
                        VStack(alignment: .leading, spacing: 8) {
                            HStack {
                                Text(seat.name).font(.ui(.headline))
                                if !seat.untouched { Text("edited by you").foregroundStyle(.secondary) }
                            }
                            ForEach(seat.changed) { field(seat, $0) }
                        }
                    }
                    if pack.open.isEmpty { Text("Nothing left to take.").foregroundStyle(.secondary) }
                    if let outcome {
                        ForEach(outcome.results ?? []) { Text($0.text).textSelection(.enabled) }
                        if let folder = outcome.backupDir, !folder.isEmpty { Text("The copy is in \(folder)").foregroundStyle(.secondary).textSelection(.enabled) }
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            ErrorText(doing.errors["apply"])
            HStack {
                if doing.isBusy { ProgressView().controlSize(.small) }
                Spacer()
                Button("Close") { dismiss() }.keyboardShortcut(.cancelAction).alwaysEnabled()
                if pack.defaults > 0 { Button("Take \(pack.defaults) \(pack.defaults == 1 ? "Update" : "Updates")") { apply([]) }.keyboardShortcut(.defaultAction).disabled(doing.isBusy) }
            }
        }
        .padding(20)
        .frame(width: 620, height: 520)
        .confirmationDialog(
            asked.map { "Change \($0.field.title) of \($0.seat)?" } ?? "", isPresented: Binding { asked != nil } set: { if !$0 { asked = nil } }, presenting: asked
        ) { one in
            Button("Take") { apply(["\(one.seat).\(one.field.name)"]) }
        } message: { one in
            Text("This changes what the role may do, from \(one.field.stored ?? "nothing") to \(one.field.want ?? "nothing").")
        }
    }

    private func field(_ seat: RolePack.Seat, _ field: RolePack.Field) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(field.title)
                Pill(text: field.state == "stale" ? "Update" : "Edited by you", tone: field.state == "stale" ? .good : .warning)
                if field.isCapability { Pill(text: "What it may do") }
                Spacer()
                if !seat.isTakenByDefault(field) {
                    Button("Take") { if field.isCapability { asked = (seat.name, field) } else { apply(["\(seat.name).\(field.name)"]) } }.disabled(doing.isBusy)
                }
            }
            if field.isCapability {
                Text("Now \(field.stored ?? "nothing"), new \(field.want ?? "nothing")").foregroundStyle(.secondary)
            } else {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(Array(field.diff.split(separator: "\n", omittingEmptySubsequences: false).enumerated()), id: \.offset) { _, line in
                        Text(line.isEmpty ? " " : String(line))
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(line.hasPrefix("+") ? Color.green.opacity(0.13) : line.hasPrefix("-") ? Color.red.opacity(0.13) : .clear)
                    }
                }
                .font(.code(.caption))
                .textSelection(.enabled)
            }
        }
    }

    private func apply(_ fields: [String]) {
        Task {
            await doing.run("apply") {
                let settings = ProfileSettings(source.client)
                outcome = try await settings.apply(fields)
                pack = try await settings.rolePack()
            }
            source.reload()
        }
    }
}
