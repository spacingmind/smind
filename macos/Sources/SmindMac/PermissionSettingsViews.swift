import SmindKit
import SwiftUI

/// What agents may do in a project, and who answers when they ask.
struct PermissionsPage: View {
    var body: some View {
        ProjectPage(topics: ["workspace."]) { client, project in
            let settings = PermissionSettings(client)
            async let permissions = settings.permissions(of: project)
            async let decisions = settings.decisions(in: project)
            return try await (permissions, decisions)
        } content: { value, project, source in
            PermissionsForm(saved: value.0, decisions: value.1, project: project, source: source)
        }
    }
}

struct PermissionsForm: View {
    @Environment(AppModel.self) private var app
    let saved: ProjectPermissions
    let decisions: [StewardDecision]
    let project: Int64
    let source: PageSource
    @State private var doing = Doing()
    @State private var rules: String?
    @State private var missing: [String] = []

    private var key: String { "permissions/\(app.connections.selectedID)/\(project)" }
    private var settings: PermissionSettings { PermissionSettings(source.client) }
    private var answers: PermissionAnswers { app.hub.unsaved.value(key) ?? PermissionAnswers(saved) }
    private func change(_ edit: (inout PermissionAnswers) -> Void) {
        var next = answers
        edit(&next)
        app.hub.unsaved.set(next.isChange(of: saved) ? next : nil, for: key)
    }

    var body: some View {
        let answers = answers, isChanged = answers.isChange(of: saved)
        Form {
            Section {
                Picker(selection: Binding { answers.preset } set: { name in
                    if let preset = saved.presets.first(where: { $0.name == name }) { change { $0.choose(preset) } }
                }) {
                    if !saved.presets.contains(where: { $0.name == answers.preset }) { Text("Not chosen").tag(answers.preset) }
                    ForEach(saved.presets) { Text($0.title).tag($0.name) }
                } label: {
                    Text("How you work")
                    if let preset = saved.presets.first(where: { $0.name == answers.preset }) { Text(preset.description) }
                }
                Picker(selection: Binding { answers.mode } set: { mode in change { $0.mode = mode } }) {
                    Text("You").tag("supervised")
                    Text("The Steward").tag("steward")
                } label: {
                    Text("Who answers what no rule allows")
                    Text(answers.mode == "steward"
                        ? "The Steward answers what stays inside the task's worktree, and writes each answer down. Installs, network, other worktrees, force pushes, releases, merges and money still come to you."
                        : "Every such request waits for you.")
                }
                if let preset = saved.presets.first(where: { $0.name == saved.preset }), preset.supervisor == true, !isChanged {
                    LabeledContent {
                        Button("Set Up Again") {
                            Task {
                                if await doing.run("again", { missing = try await settings.apply(preset: preset.name, in: project).missing ?? [] }) { source.reload() }
                            }
                        }
                    } label: {
                        Text("Agents of this way of working")
                        Text("Makes those that are gone.")
                    }
                }
                ForEach(missing, id: \.self) { Label("Still needed: \($0)", systemImage: "exclamationmark.triangle").foregroundStyle(.caution) }
                ErrorText(doing.errors["again"])
            }
            Section {
                ForEach(saved.scopes) { scope in
                    Picker(selection: Binding { answers.value(of: scope) } set: { value in change { $0.choose(value, for: scope) } }) {
                        ForEach(scope.values, id: \.self) { Text(ProjectPermissions.title(of: $0) + ($0 == scope.defaults[answers.mode] ? " (usual)" : "")).tag($0) }
                    } label: {
                        Text(scope.title)
                        Text(scope.covers)
                    }
                }
            } header: {
                Text("What Agents May Do")
            } footer: {
                if !saved.configured { Text("Not set up yet: the usual answers hold.").foregroundStyle(.secondary) }
            }
            Section {
                SaveRow(doing: doing, isChanged: isChanged, problem: nil, revert: { app.hub.unsaved.set(PermissionAnswers?.none, for: key) }) { save(answers) }
                if !saved.configured, !isChanged { Button("Keep These Answers") { save(answers) }.disabled(doing.isBusy) }
                DisclosureGroup("The rules this makes") { PromptPreview(text: isChanged ? rules ?? saved.rules : saved.rules, empty: "None.") }
            }
            Section("Always Holds") {
                ForEach(saved.floors) { floor in
                    LabeledContent {
                        Pill(text: floor.level == "human-only" ? "Only you" : "Refused")
                    } label: {
                        Text(floor.title)
                        Text(floor.covers)
                    }
                }
            }
            if saved.mode == "steward" {
                Section("What the Steward Answered") {
                    if decisions.isEmpty { Text("Nothing yet.").foregroundStyle(.secondary) }
                    ForEach(decisions.prefix(10)) { decision($0) }
                    ErrorText(doing.errors["override"])
                }
            }
        }
        .formStyle(.grouped)
        .task(id: answers) {
            guard isChanged else { return rules = nil }
            if let view = try? await settings.permissions(of: project, with: answers.isChange(of: saved) ? answers : nil), !Task.isCancelled { rules = view.rules }
        }
    }

    private func decision(_ one: StewardDecision) -> some View {
        LabeledContent {
            if one.overridden { Pill(text: "Taken back") }
            if one.canOverride {
                Button("Override") {
                    Task { if await doing.run("override", { try await settings.override(one.requestId, in: project) }) { source.reload() } }
                }
                .disabled(doing.isBusy)
                .help("Writes down that you see it differently. What was done stays done.")
            }
        } label: {
            Text("\(one.decision == "error" ? "Failed, so you were asked" : one.decision == "allow" ? "Allowed" : "Refused"): \(one.target)").lineLimit(2)
            Text("\(one.reason) · \(one.at.formatted(.relative(presentation: .named)))")
        }
    }

    private func save(_ answers: PermissionAnswers) {
        Task {
            if await doing.run("save", { missing = try await settings.save(answers, over: saved, in: project).applied?.missing ?? [] }) {
                if app.hub.unsaved.value(key) == answers { app.hub.unsaved.set(PermissionAnswers?.none, for: key) }
                source.reload()
            }
        }
    }
}

/// Which profiles, providers and models a project takes.
struct ProjectPolicyPage: View {
    struct Value { var policy: ProjectPolicy; var profiles: [ProfileRecord]; var providers: [Provider] }

    var body: some View {
        ProjectPage(topics: ["workspace.", "profile.", "provider."]) { client, project in
            let settings = ProfileSettings(client)
            async let policy = PermissionSettings(client).policy(of: project)
            async let profiles = settings.profiles()
            async let providers = settings.providers()
            return try await Value(policy: policy, profiles: profiles, providers: providers)
        } content: { ProjectPolicyForm(value: $0, project: $1, source: $2) }
    }
}

struct ProjectPolicyForm: View {
    @Environment(AppModel.self) private var app
    let value: ProjectPolicyPage.Value
    let project: Int64
    let source: PageSource
    @State private var doing = Doing()

    private var key: String { "policy/\(app.connections.selectedID)/\(project)" }
    private var draft: ProjectPolicy { app.hub.unsaved.value(key) ?? value.policy }
    private func change(_ edit: (inout ProjectPolicy) -> Void) {
        var next = draft
        edit(&next)
        app.hub.unsaved.set(next == value.policy ? nil : next, for: key)
    }

    var body: some View {
        let draft = draft
        Form {
            Section {
                Picker(selection: Binding { draft.dataClass } set: { data in change { $0.dataClass = data } }) {
                    ForEach(ProjectPolicy.dataClasses, id: \.0) { Text($0.1).tag($0.0) }
                    if !ProjectPolicy.dataClasses.contains(where: { $0.0 == draft.dataClass }) { Text(draft.dataClass).tag(draft.dataClass) }
                } label: {
                    Text("The project's data")
                    Text("Profiles and providers that train on what they get may only see open source.")
                }
                Picker(selection: Binding { draft.defaultProfileId } set: { id in change { $0.defaultProfileId = id } }) {
                    Text("None").tag(Int64?.none)
                    ForEach(value.profiles) { Text($0.name).tag(Int64?.some($0.id)) }
                    if let id = draft.defaultProfileId, !value.profiles.contains(where: { $0.id == id }) { Text("Profile \(id), which is gone").tag(Int64?.some(id)) }
                } label: {
                    Text("Default profile")
                    Text("New chats here start with it.")
                }
                TextField("Default model", text: Binding { draft.defaultModel } set: { model in change { $0.defaultModel = model.trimmingCharacters(in: .whitespaces) } }, prompt: Text("The agent's own"))
            }
            let profiles = value.profiles.map { ($0.id, $0.name) }
            let providers = value.providers.map { ($0.id, $0.label) }
            choices("Profiles", profiles, draft.allowProfiles, draft.denyProfiles) { rule, id in change { ProjectPolicy.set(rule, for: id, &$0.allowProfiles, &$0.denyProfiles) } }
            choices("Providers", providers, draft.allowProviders, draft.denyProviders) { rule, id in change { ProjectPolicy.set(rule, for: id, &$0.allowProviders, &$0.denyProviders) } }
            Section("Only These Models") { NameList(names: draft.allowModels, placeholder: "Model id. None means all") { names in change { $0.allowModels = names } } }
            Section("Not These Models") { NameList(names: draft.denyModels, placeholder: "Model id") { names in change { $0.denyModels = names } } }
            Section {
                SaveRow(doing: doing, isChanged: draft != value.policy, problem: nil, revert: { app.hub.unsaved.set(ProjectPolicy?.none, for: key) }) {
                    Task {
                        if await doing.run("save", { try await PermissionSettings(source.client).save(draft, in: project) }) {
                            if app.hub.unsaved.value(key) == draft { app.hub.unsaved.set(ProjectPolicy?.none, for: key) }
                            source.reload()
                        }
                    }
                }
            }
        }
        .formStyle(.grouped)
    }

    /// What is in the lists but no longer there stays in sight, so that it can be let go.
    private func choices<ID: Hashable>(_ title: String, _ known: [(ID, String)], _ allow: [ID], _ deny: [ID], _ set: @escaping (ProjectPolicy.Rule, ID) -> Void) -> some View {
        let gone = (allow + deny).filter { id in !known.contains { $0.0 == id } }.map { ($0, "\($0), not here now") }
        return Section {
            ForEach(known + gone, id: \.0) { id, name in
                Picker(name, selection: Binding { ProjectPolicy.rule(id, allow, deny) } set: { set($0, id) }) {
                    Text(allow.isEmpty ? "May run" : "Not chosen").tag(ProjectPolicy.Rule.none)
                    Text("Chosen").tag(ProjectPolicy.Rule.allow)
                    Text("Never").tag(ProjectPolicy.Rule.deny)
                }
            }
        } header: {
            Text(title)
        } footer: {
            Text(allow.isEmpty ? "All may run but those set to never. Once one is chosen, only the chosen may." : "Only the chosen may run.").foregroundStyle(.secondary)
        }
    }
}

/// Commands that never ask again.
struct GrantsPage: View {
    @Environment(AppModel.self) private var app
    @State private var doing = Doing()
    @State private var leaving: SavedGrant?

    var body: some View {
        DaemonPage(topics: ["run.permission", "workspace.", "mcpServer."]) { try await PermissionSettings($0).grants() } content: { grants, source in
            Form {
                Section {
                    ForEach(grants) { row($0) }
                    if grants.isEmpty { Text("None. When a request offers to always allow a command in this project, what you save shows here.").foregroundStyle(.secondary) }
                    ErrorText(doing.errors["revoke"])
                }
            }
            .formStyle(.grouped)
            .confirmationDialog("Ask again for this command?", isPresented: Binding { leaving != nil } set: { if !$0 { leaving = nil } }, presenting: leaving) { grant in
                Button("Ask Again", role: .destructive) {
                    Task { if await doing.run("revoke", { try await PermissionSettings(source.client).revoke(grant.id) }) { source.reload() } }
                }
            } message: { Text($0.command) }
        }
    }

    private func row(_ grant: SavedGrant) -> some View {
        LabeledContent {
            Pill(text: grant.isActive ? "In use" : grant.status == "expired" ? "Ran out" : grant.status == "revoked" ? "Taken back" : "Out of use", tone: grant.isActive ? .good : .calm)
            if grant.status != "revoked" { Button("Take Back…") { leaving = grant }.disabled(doing.isBusy) }
        } label: {
            Text(grant.command).font(.code(.callout)).textSelection(.enabled).lineLimit(4)
            Text(app.sidebar.workspace(grant.workspaceId)?.title ?? grant.folder ?? "A project that is gone")
            Text(detail(grant))
            if let problem = grant.problem { Text(problem).foregroundStyle(.caution) }
        }
    }

    private func detail(_ grant: SavedGrant) -> String {
        var parts = [grant.runsCode ? "Runs the project's code" : "Only reads", grant.useCount == 1 ? "used once" : "used \(grant.useCount) times"]
        if let last = grant.lastUsedAt { parts[1] += ", last \(last.formatted(.relative(presentation: .named)))" }
        if grant.isActive, let end = grant.expiresAt { parts.append("runs out \(end.formatted(.relative(presentation: .named)))") }
        return parts.joined(separator: " · ")
    }
}

/// The user's file of rules, and what it decided.
struct RulesPage: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        DaemonPage(topics: ["config."]) { client in
            let settings = PermissionSettings(client)
            async let file = settings.policyFile()
            async let log = settings.log()
            return try await (file, log)
        } content: { value, source in
            let (file, log) = value
            Form {
                Section {
                    LabeledContent {
                        Button("Read Again") { source.reload() }
                    } label: {
                        if !file.valid {
                            Label("The file has a mistake", systemImage: "xmark.octagon").foregroundStyle(.trouble)
                            if let error = file.error { Text(error).textSelection(.enabled) }
                        } else if !file.exists {
                            Text("There is no file yet")
                            Text("Every request that is not refused outright asks you.")
                        } else if file.enabled { Text("The rules are in use") } else {
                            Text("The file is fine, but rules are off")
                            Text("Turn on steward.policy.enabled in the daemon's config.yaml.")
                        }
                    }
                    if let path = file.path, !path.isEmpty { LabeledContent("File") { Text(path).font(.code(.callout)).textSelection(.enabled) } }
                } footer: {
                    Text("Change the file in an editor. This app only reads it.").foregroundStyle(.secondary)
                }
                Section("Rules") {
                    ForEach(file.rules ?? []) { rule in
                        LabeledContent {
                            Pill(text: ProjectPermissions.title(of: rule.action), tone: tone(rule.action))
                        } label: {
                            Text(rule.id)
                            if let why = rule.why, !why.isEmpty { Text(why) }
                            Text(rule.scope)
                        }
                    }
                    if file.rules?.isEmpty != false { Text("None.").foregroundStyle(.secondary) }
                }
                Section("Last Decisions") {
                    ForEach(log) { entry in
                        LabeledContent {
                            Pill(text: (entry.decision ?? "").replacingOccurrences(of: "_", with: " "), tone: tone(entry.decision ?? ""))
                        } label: {
                            Text([entry.tool, entry.target].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " ")).font(.code(.callout)).lineLimit(2).help(entry.target ?? "")
                            Text(([entry.createdAt.formatted(.relative(presentation: .named)), entry.ruleId, entry.seat, entry.taskId.flatMap { app.sidebar.task($0)?.title }] as [String?])
                                .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · "))
                        }
                    }
                    if log.isEmpty { Text("None yet.").foregroundStyle(.secondary) }
                }
            }
            .formStyle(.grouped)
        }
    }

    private func tone(_ action: String) -> InboxItem.Tone {
        action.hasSuffix("allow") ? .good : action.hasSuffix("deny") ? .bad : action.hasSuffix("ask") ? .warning : .calm
    }
}
