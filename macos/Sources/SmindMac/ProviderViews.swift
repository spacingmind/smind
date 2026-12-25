import AppKit
import SmindKit
import SwiftUI

/// Which programs can run as agents, with their logins, keys and models.
struct ProvidersPage: View {
    @Environment(AppModel.self) private var app
    @State private var sheet: ProviderSheet?

    var body: some View {
        DaemonPage(topics: ["provider.", "account.", "config.", "plugin."]) { client in
            let settings = ProviderSettings(client)
            async let providers = settings.providers()
            async let accounts = settings.accounts()
            return try await ProvidersState(providers: providers, accounts: accounts)
        } content: { state, source in
            Form {
                ForEach(state.groups, id: \.title) { group in
                    Section(group.title) {
                        ForEach(group.providers) { provider in NavigationLink(value: provider.id) { row(provider, state) } }
                    }
                }
                if !state.strays.isEmpty {
                    Section("Other Accounts") {
                        ForEach(state.strays) { AccountRow(account: $0, state: state, source: source, sheet: $sheet) }
                    }
                }
            }
            .formStyle(.grouped)
            .navigationDestination(for: String.self) { id in
                if let provider = state.providers.first(where: { $0.id == id }) {
                    ProviderPage(provider: provider, state: state, source: source).navigationTitle(provider.name)
                } else {
                    ContentUnavailableView("This provider is gone", systemImage: "cpu")
                }
            }
            .toolbar {
                Menu("Add", systemImage: "plus") {
                    Button("From a Recipe…") { sheet = .recipe }
                    Button("Another Login of Claude Code or Codex…") { sheet = .instance }
                    if state.providers.contains(where: { $0.credentialKind == "api-key" }) { Button("API Key…") { sheet = .key(nil) } }
                }
                .help("Add a provider")
            }
            .sheet(item: $sheet) { ProviderSheetView(sheet: $0, state: state, source: source) }
        }
        .onAppear { app.hub.agents.ensure(app.chat.options) }
    }

    private func row(_ provider: ProviderSetup, _ state: ProvidersState) -> some View {
        LabeledContent {
            ProviderHealth(provider: provider)
        } label: {
            Text(provider.name)
            Text(provider.kind)
        }
    }
}

struct ProvidersState {
    var providers: [ProviderSetup]
    var accounts: [ProviderAccount]

    /// Accounts that no provider of this daemon uses.
    var strays: [ProviderAccount] {
        let used = Set(providers.compactMap(\.accountProvider))
        return accounts.filter { !used.contains($0.provider) }
    }

    func accounts(of provider: ProviderSetup) -> [ProviderAccount] { accounts.filter { $0.provider == provider.accountProvider } }

    var groups: [(title: String, providers: [ProviderSetup])] {
        [
            ("Built In", providers.filter { $0.custom != true && $0.plugin == nil }), ("Added", providers.filter { $0.custom == true && $0.plugin == nil }),
            ("From Plugins", providers.filter { $0.plugin != nil }),
        ].filter { !$0.1.isEmpty }
    }
}

/// Whether it can start a run, as far as is known.
private struct ProviderHealth: View {
    @Environment(AppModel.self) private var app
    let provider: ProviderSetup

    var body: some View {
        if provider.inactive == true {
            Pill(text: "Off")
        } else if let until = provider.cooldownUntil, until > .now {
            Pill(text: "Rests until \(until.formatted(date: .omitted, time: .shortened))", tone: .warning)
        } else {
            switch app.hub.agents.checks[provider.id]?.state {
            case .ready: Pill(text: "Ready", tone: .good)
            case .notInstalled: Pill(text: "Not installed")
            case .signedOut: Pill(text: "Signed out", tone: .warning)
            case .failed: Pill(text: "Failed", tone: .bad)
            case nil: EmptyView()
            }
        }
    }
}

enum ProviderSheet: Identifiable {
    case recipe, instance
    /// For one provider, or any that takes keys.
    case key(ProviderSetup?)
    case replaceKey(ProviderAccount)
    case rename(ProviderAccount)
    case remove(ProviderAccount)
    case secret(ProviderSetup, ProviderSetup.Secret)

    var id: String {
        switch self {
        case .recipe: "recipe"
        case .instance: "instance"
        case .key(let provider): "key-\(provider?.id ?? "")"
        case .replaceKey(let account): "replace-\(account.id)"
        case .rename(let account): "rename-\(account.id)"
        case .remove(let account): "remove-\(account.id)"
        case .secret(let provider, let secret): "secret-\(provider.id)-\(secret.name)"
        }
    }
}

// MARK: - One provider

struct ProviderPage: View {
    @Environment(AppModel.self) private var app
    let provider: ProviderSetup
    let state: ProvidersState
    let source: PageSource
    @State private var doing = Doing()
    @State private var sheet: ProviderSheet?
    @State private var cleared: ProviderSetup.Secret?
    @State private var check: ProviderCheck?

    private var settings: ProviderSettings { ProviderSettings(source.client) }
    private func act(_ name: String, _ work: @escaping @MainActor () async throws -> Void) {
        Task {
            if await doing.run(name, work) {
                forgetCheck()
                source.reload()
            }
        }
    }

    /// What a test said does not hold once a key or an account is another.
    private func forgetCheck() {
        guard check != nil else { return }
        check = nil
        app.hub.agents.reset()
        app.hub.agents.ensure(app.chat.options)
    }

    var body: some View {
        let accounts = state.accounts(of: provider)
        Form {
            status
            if provider.plugin != nil { plugin } else if provider.credentialKind == "api-key" { keys(accounts) }
            if !provider.keys.isEmpty { secrets }
            if provider.plugin == nil {
                if provider.custom != true { FolderSection(provider: provider, source: source) }
                models
                if provider.custom == true, provider.extends != nil { InstanceSection(provider: provider, source: source) }
                if provider.custom == true { origin }
            }
            diagnostics(accounts)
        }
        .formStyle(.grouped)
        .sheet(item: $sheet, onDismiss: forgetCheck) { ProviderSheetView(sheet: $0, state: state, source: source) }
        .confirmationDialog("Clear this key?", isPresented: Binding { cleared != nil } set: { if !$0 { cleared = nil } }, presenting: cleared) { secret in
            Button("Clear", role: .destructive) { act("secret") { try await settings.clearKey(secret.name, of: provider.id) } }
        } message: { _ in
            Text("Runs on this provider fail until a new key is set.")
        }
    }

    private var status: some View {
        Section {
            LabeledContent {
                if doing.busy.contains("test") { ProgressView().controlSize(.small) } else if check != nil { result } else { ProviderHealth(provider: provider) }
                Button("Test") {
                    Task {
                        await doing.run("test") { check = try await settings.test(provider.id) }
                        // The other pages show the same.
                        app.hub.agents.reset()
                        app.hub.agents.ensure(app.chat.options)
                    }
                }
                .disabled(doing.busy.contains("test") || provider.inactive == true)
            } label: {
                Text(provider.kind)
                if case .failed(let why)? = check?.state { Text(why) } else { Text("A test looks for the program and its sign-in. It costs nothing.") }
            }
            if let until = provider.cooldownUntil, until > .now {
                LabeledContent {
                    Button("My Limit Is Reset") { act("cooldown") { try await settings.endCooldown(provider.id) } }
                } label: {
                    Text("Rests until \(until.formatted(date: .omitted, time: .shortened))")
                    Text("It was over its limit. The daemon starts nothing on it until then.")
                }
            }
            if provider.credentialKind != "api-key", provider.plugin == nil, provider.recipe == nil {
                Text("Agents use the program's own sign-in\(provider.extends == nil ? "" : ", kept in its own folder"). Sign in to it in a terminal.").foregroundStyle(.secondary)
            }
            ErrorText(doing.errors["test"] ?? doing.errors["cooldown"])
        }
    }

    @ViewBuilder private var result: some View {
        switch check?.state {
        case .ready: Pill(text: "Ready", tone: .good)
        case .notInstalled: Pill(text: "Not installed")
        case .signedOut: Pill(text: "Signed out", tone: .warning)
        case .failed: Pill(text: "Failed", tone: .bad)
        case nil: EmptyView()
        }
    }

    private var plugin: some View {
        Section {
            LabeledContent("Plugin", value: provider.plugin ?? "")
            LabeledContent("Command") { Text(provider.pluginCommand?.joined(separator: " ") ?? "Not given").font(.code(.callout)).textSelection(.enabled) }
            LabeledContent("Environment", value: provider.pluginEnvKeys?.joined(separator: ", ") ?? "None")
            if provider.inactive == true {
                Text(provider.pluginState == "global_off" ? "Plugins are off. Turn them on to use this provider." : "The plugin is off. Turn it on to use this provider.").foregroundStyle(.secondary)
            }
        }
    }

    private func keys(_ accounts: [ProviderAccount]) -> some View {
        Section("API Keys") {
            ForEach(accounts) { AccountRow(account: $0, state: state, source: source, sheet: $sheet) }
            if accounts.isEmpty { Text("No key yet.").foregroundStyle(.secondary) }
            Button("Add Key…") { sheet = .key(provider) }
        }
    }

    private var secrets: some View {
        Section {
            ForEach(provider.keys) { secret in
                LabeledContent {
                    Button(secret.isSet == true ? "Replace…" : "Set…") { sheet = .secret(provider, secret) }
                    if secret.isSet == true { Button("Clear…") { cleared = secret } }
                } label: {
                    Text(secret.title + (secret.required.map { $0 ? ", required" : ", optional" } ?? ""))
                    Text(secret.state)
                }
                .disabled(provider.inactive == true || doing.busy.contains("secret"))
            }
            ErrorText(doing.errors["secret"])
        } header: {
            Text("Keys")
        } footer: {
            Text(provider.inactive == true ? "Turn the plugin on before you change its keys." : "The daemon keeps them and never shows them again.").foregroundStyle(.secondary)
        }
    }

    private var models: some View {
        Section("Models") {
            Picker(selection: Binding { provider.defaultModel ?? "" } set: { model in act("model") { try await settings.setDefaultModel(model, of: provider.id) } }) {
                Text("The program's own default").tag("")
                ForEach(provider.models ?? []) { Text($0.label).tag($0.id) }
                if let model = provider.defaultModel, !model.isEmpty, provider.models?.contains(where: { $0.id == model }) != true { Text(model).tag(model) }
            } label: {
                Text("Default model")
                Text("For runs that name none.")
            }
            .disabled(doing.busy.contains("model"))
            ErrorText(doing.errors["model"])
            if let models = provider.models, !models.isEmpty {
                DisclosureGroup("\(models.count) models, \(provider.modelsDiscovered == true ? "as the agent reports them" : "from the built-in list")") {
                    ForEach(models) { model in
                        LabeledContent(model.label) { Text(model.id).font(.code(.caption)).textSelection(.enabled) }
                    }
                }
            }
        }
    }

    private var origin: some View {
        Section {
            if let recipe = provider.recipe {
                LabeledContent("Recipe", value: recipe)
                if let kind = provider.endpointKind { LabeledContent("Endpoint", value: kind) }
                if let vendor = provider.vendor, vendor != "generic" { LabeledContent("Vendor", value: vendor) }
                if provider.thinking == "hidden" { LabeledContent("Thinking", value: "Cannot be turned off here") }
                if provider.unverified == true { Label("This recipe was never tried with the real service.", systemImage: "exclamationmark.triangle").foregroundStyle(.caution) }
                ForEach(provider.notes ?? [], id: \.self) { Text($0).foregroundStyle(.secondary) }
            } else {
                ForEach((provider.envEffective ?? [:]).sorted { $0.key < $1.key }, id: \.key) { key, folder in
                    LabeledContent(key == "CODEX_HOME" ? "Codex home" : "Config folder") { Text(folder.path).textSelection(.enabled) }
                    if !folder.exists { Text("This folder does not exist yet.").foregroundStyle(.caution) }
                }
            }
            LabeledContent {
                Button("Reload Providers") { act("reload") { try await settings.reload() } }.disabled(doing.busy.contains("reload"))
            } label: {
                Text("config.yaml")
                Text("This provider stands there under providers.custom. To remove it, delete its entry and reload.")
            }
            ErrorText(doing.errors["reload"])
        }
    }

    private func diagnostics(_ accounts: [ProviderAccount]) -> some View {
        Section {
            Button("Copy Diagnostics") {
                NSPasteboard.general.copy(provider.diagnostic(accounts: accounts, check: check ?? app.hub.agents.checks[provider.id], usage: app.hub.usage.accounts))
            }
        } footer: {
            Text("For a report of a problem. No key and no name of an account is in it.").foregroundStyle(.secondary)
        }
    }
}

/// The folder of the program's own settings.
private struct FolderSection: View {
    let provider: ProviderSetup
    let source: PageSource
    @Environment(AppModel.self) private var app
    @State private var doing = Doing()

    private var key: String { "folder/\(app.connections.selectedID)/\(provider.id)" }
    private var text: String? { app.hub.unsaved.value(key) }

    var body: some View {
        if let own = provider.ownFolder, let folder = provider.envEffective?[own.key] {
            let saved = provider.env?[own.key] ?? ""
            let typed = (text ?? saved).trimmingCharacters(in: .whitespaces)
            Section {
                TextField(own.title, text: Binding { text ?? saved } set: { app.hub.unsaved.set($0 == saved ? nil : $0, for: key) }, prompt: Text(folder.path)).disabled(doing.isBusy)
                HStack {
                    Text("Uses \(folder.path), \(folder.origin)").foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
                    Spacer()
                    if !saved.isEmpty { Button("Clear") { save(nil, own.key) } }
                    Button("Save") { save(typed, own.key) }.disabled(typed.isEmpty || typed == saved || !ProviderSettings.isFolder(typed))
                }
                .disabled(doing.isBusy)
                if !typed.isEmpty, !ProviderSettings.isFolder(typed) { Text("Enter a whole path, or one that starts with ~/").foregroundStyle(.caution) }
                if !folder.exists { Text("This folder does not exist yet.").foregroundStyle(.caution) }
                ErrorText(doing.errors["save"])
            } footer: {
                Text("From the next run on. One that has started keeps its folder.").foregroundStyle(.secondary)
            }
        }
    }

    private func save(_ path: String?, _ key: String) {
        Task {
            if await doing.run("save", { try await ProviderSettings(source.client).setFolder(path, key: key, of: provider.id) }) {
                app.hub.unsaved.set(String?.none, for: self.key)
                source.reload()
            }
        }
    }
}

/// What an instance changes about the provider it is of.
private struct InstanceSection: View {
    let provider: ProviderSetup
    let source: PageSource
    @State private var doing = Doing()
    @Environment(AppModel.self) private var app

    /// Nil until the user changes them. They outlive a look at another page.
    private var models: [String]? { get { unsaved("models") } nonmutating set { keep(newValue, "models") } }
    private var adds: Bool? { get { unsaved("adds") } nonmutating set { keep(newValue, "adds") } }
    private var tools: [String]? { get { unsaved("tools") } nonmutating set { keep(newValue, "tools") } }

    private func key(_ name: String) -> String { "\(name)/\(app.connections.selectedID)/\(provider.id)" }
    private func unsaved<T: Sendable>(_ name: String) -> T? { app.hub.unsaved.value(key(name)) }
    private func keep<T: Sendable>(_ value: T?, _ name: String) { app.hub.unsaved.set(value, for: key(name)) }

    private var savedAdds: Bool { provider.instance?.additionalModels?.isEmpty == false }
    private var savedModels: [String] { ((savedAdds ? provider.instance?.additionalModels : provider.instance?.models) ?? []).map(\.id) }
    private var savedTools: [String] { provider.instance?.disallowedTools ?? [] }

    var body: some View {
        let adds = adds ?? savedAdds, models = models ?? savedModels, tools = tools ?? savedTools
        Section {
            Picker("Own models", selection: Binding { adds } set: { self.adds = $0 }) {
                Text("Replace the list").tag(false)
                Text("Add to the list").tag(true)
            }
            NameList(names: models, placeholder: "Model id") { self.models = $0 }
            if models != savedModels || adds != savedAdds && !models.isEmpty {
                HStack {
                    Spacer()
                    Button("Revert") { (self.models, self.adds) = (nil, nil) }
                    Button("Save Models") { saveModels(models, adds: adds) }
                }
            }
            ErrorText(doing.errors["models"])
        } header: {
            Text("This Instance")
        }
        .disabled(doing.isBusy)
        if provider.harness == "claude-code" {
            Section {
                NameList(names: tools, placeholder: "Tool, such as WebSearch") { self.tools = $0 }
                if tools != savedTools {
                    HStack {
                        Spacer()
                        Button("Revert") { self.tools = nil }
                        Button("Save Tools") {
                            change("tools") { $0.disallowedTools = tools } then: { self.tools = nil }
                        }
                    }
                }
                ErrorText(doing.errors["tools"])
            } header: {
                Text("Tools It May Not Use")
            }
            .disabled(doing.isBusy)
            Section {
                Toggle(isOn: Binding { provider.instance?.inheritClaudeConfig == true } set: { isOn in change("inherit") { $0.inheritClaudeConfig = isOn } }) {
                    Text("Use ~/.claude")
                    Text("Shares your usual sign-in and settings of Claude Code instead of a folder of its own.")
                }
                if provider.hasGatewayChoice {
                    Toggle(isOn: Binding { provider.instance?.allowGatewayAuto == true } set: { isOn in change("gateway") { $0.allowGatewayAuto = isOn } }) {
                        Text("Automatic mode through a gateway")
                        Text("Lets it decide by itself what is safe, although the service behind it is not Anthropic's.")
                    }
                }
                ErrorText(doing.errors["inherit"] ?? doing.errors["gateway"])
            }
            .disabled(doing.isBusy)
        }
    }

    private func saveModels(_ ids: [String], adds: Bool) {
        let instance = provider.instance
        let known = Dictionary(((instance?.models ?? []) + (instance?.additionalModels ?? [])).map { ($0.id, $0) }) { first, _ in first }
        let entries = ids.map { known[$0] ?? ProviderSetup.Entry(id: $0) }
        change("models") { ($0.models, $0.additionalModels) = adds ? ([], entries) : (entries, []) } then: { (models, self.adds) = (nil, nil) }
    }

    private func change(_ name: String, _ edit: (inout ProviderSettings.Change) -> Void, then: @escaping @MainActor () -> Void = {}) {
        var change = ProviderSettings.Change(id: provider.id)
        edit(&change)
        Task { [change] in
            if await doing.run(name, { try await ProviderSettings(source.client).update(change) }) {
                then()
                source.reload()
            }
        }
    }
}

/// Short names, one under the other, to add to and take from.
struct NameList: View {
    let names: [String]
    let placeholder: String
    let change: ([String]) -> Void
    @State private var text = ""

    var body: some View {
        ForEach(names, id: \.self) { name in
            HStack {
                Text(name).font(.code(.callout)).textSelection(.enabled)
                Spacer()
                Button("Remove \(name)", systemImage: "minus.circle") { change(names.filter { $0 != name }) }.labelStyle(.iconOnly).buttonStyle(.borderless)
            }
        }
        HStack {
            TextField(placeholder, text: $text, prompt: Text(placeholder)).labelsHidden().onSubmit(add)
            Button("Add", action: add).disabled(new == nil)
        }
    }

    private var new: String? {
        let name = text.trimmingCharacters(in: .whitespaces)
        return name.isEmpty || names.contains(name) ? nil : name
    }

    private func add() {
        guard let new else { return }
        change(names + [new])
        text = ""
    }
}

private struct AccountRow: View {
    let account: ProviderAccount
    let state: ProvidersState
    let source: PageSource
    @Binding var sheet: ProviderSheet?

    var body: some View {
        LabeledContent {
            Menu("Actions for \(account.label)", systemImage: "ellipsis") {
                Button("Rename…") { sheet = .rename(account) }
                Button(account.isKey ? "Replace Key…" : "Replace Credential…") { sheet = .replaceKey(account) }
                Divider()
                Button("Remove…", role: .destructive) { sheet = .remove(account) }
            }
            .labelStyle(.iconOnly).menuStyle(.button).buttonStyle(.borderless).menuIndicator(.hidden).fixedSize()
        } label: {
            Text(account.label)
            Text("\(account.provider), \(account.isKey ? "API key" : "signed in")")
        }
    }
}

// MARK: - Sheets

struct ProviderSheetView: View {
    let sheet: ProviderSheet
    let state: ProvidersState
    let source: PageSource

    var body: some View {
        switch sheet {
        case .recipe: RecipeSheet(source: source)
        case .instance: InstanceSheet(source: source)
        case .key(let provider): KeySheet(provider: provider, state: state, source: source)
        case .replaceKey(let account): ReplaceKeySheet(account: account, source: source)
        case .rename(let account): RenameSheet(account: account, source: source)
        case .remove(let account): RemoveSheet(account: account, state: state, source: source)
        case .secret(let provider, let secret): SecretSheet(provider: provider, secret: secret, source: source)
        }
    }
}

private struct KeySheet: View {
    let provider: ProviderSetup?
    let state: ProvidersState
    let source: PageSource
    @State private var kind = ""
    @State private var label = ""
    @State private var key = ""
    @State private var address = ""

    var body: some View {
        let kinds = state.providers.filter { $0.credentialKind == "api-key" && $0.accountProvider != nil }
        let kind = provider?.accountProvider ?? (self.kind.isEmpty ? kinds.first?.accountProvider ?? "" : self.kind)
        let trimmed = (label.trimmingCharacters(in: .whitespaces), key.trimmingCharacters(in: .whitespacesAndNewlines))
        ActionSheet(title: provider.map { "Add a key for \($0.name)" } ?? "Add an API key", action: "Save", isEnabled: !kind.isEmpty && !trimmed.0.isEmpty && !trimmed.1.isEmpty) {
            try await ProviderSettings(source.client).addAccount(provider: kind, label: trimmed.0, key: trimmed.1, address: address.trimmingCharacters(in: .whitespaces))
            source.reload()
            return true
        } content: {
            Form {
                if provider == nil {
                    Picker("Provider", selection: Binding { kind } set: { self.kind = $0 }) { ForEach(kinds) { Text($0.name).tag($0.accountProvider ?? "") } }
                }
                TextField("Name", text: $label, prompt: Text("Work"))
                SecureField("API key", text: $key)
                TextField("Address", text: $address, prompt: Text("Only for another endpoint"))
            }
        }
    }
}

private struct ReplaceKeySheet: View {
    let account: ProviderAccount
    let source: PageSource
    @State private var key = ""
    @State private var address = ""

    var body: some View {
        let typed = key.trimmingCharacters(in: .whitespacesAndNewlines)
        ActionSheet(title: "Replace the \(account.isKey ? "key" : "credential") of \(account.label)", action: "Save", isEnabled: !typed.isEmpty) {
            try await ProviderSettings(source.client).setKey(typed, address: address.trimmingCharacters(in: .whitespaces), of: account.id)
            source.reload()
            return true
        } content: {
            Form {
                SecureField(account.isKey ? "API key" : "Credential (JSON)", text: $key)
                if account.isKey { TextField("Address", text: $address, prompt: Text("Only for another endpoint")) }
            }
            Text("The one it has now is gone after this.").foregroundStyle(.secondary)
        }
    }
}

private struct RenameSheet: View {
    let account: ProviderAccount
    let source: PageSource
    @State private var label = ""

    var body: some View {
        let typed = label.trimmingCharacters(in: .whitespaces)
        ActionSheet(title: "Rename \(account.label)", action: "Rename", isEnabled: !typed.isEmpty && typed != account.label) {
            try await ProviderSettings(source.client).rename(account.id, to: typed)
            source.reload()
            return true
        } content: {
            TextField("Name", text: $label).textFieldStyle(.roundedBorder)
        }
        .onAppear { label = account.label }
    }
}

private struct RemoveSheet: View {
    let account: ProviderAccount
    let state: ProvidersState
    let source: PageSource
    @State private var running = 0

    var body: some View {
        let users = state.providers.filter { $0.accountProvider == account.provider }
        let isLast = state.accounts.filter { $0.provider == account.provider }.count == 1
        ActionSheet(title: "Remove \(account.label)?", action: "Remove", isDestructive: true) {
            try await ProviderSettings(source.client).remove(account.id)
            source.reload()
            return true
        } content: {
            Text("Its key, its usage history and its links to projects are gone from the daemon.").fixedSize(horizontal: false, vertical: true)
            if isLast { Text(users.contains { $0.credentialKind != "api-key" } ? "The next run uses the program's own sign-in." : "Runs on this provider then have no account.") }
            if running > 0 {
                Label(isLast ? "\(running) running now will fail." : "\(running) running now go on with another account.", systemImage: "exclamationmark.triangle").foregroundStyle(.caution)
            }
        }
        .task { running = (try? await ProviderSettings(source.client).running(on: Set(users.map(\.id)))) ?? 0 }
    }
}

private struct SecretSheet: View {
    let provider: ProviderSetup
    let secret: ProviderSetup.Secret
    let source: PageSource
    @State private var value = ""

    var body: some View {
        ActionSheet(title: "\(secret.isSet == true ? "Replace" : "Set") \(secret.title)", action: "Save", isEnabled: !value.isEmpty) {
            try await ProviderSettings(source.client).setKey(value, name: secret.name, of: provider.id)
            source.reload()
            return true
        } content: {
            SecureField("Key", text: $value).textFieldStyle(.roundedBorder)
            Text("The daemon keeps it and never shows it again.").foregroundStyle(.secondary)
        }
    }
}

/// A second login of a built-in program, in a folder of its own.
private struct InstanceSheet: View {
    let source: PageSource
    @State private var found: [LoginFolder]?
    @State private var base = "claude-native"
    @State private var id = ""
    @State private var label = ""
    @State private var folder = ""

    var body: some View {
        let values = [id, label, folder].map { $0.trimmingCharacters(in: .whitespaces) }
        ActionSheet(title: "Another login of Claude Code or Codex", action: "Add", isEnabled: !values.contains("") && ProviderSettings.isFolder(values[2])) {
            try await ProviderSettings(source.client).addInstance(of: base, id: values[0], label: values[1], folder: values[2])
            source.reload()
            return true
        } content: {
            Text("It keeps its own sign-in in its own folder, and works beside the usual one.").foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            if let found, !found.isEmpty {
                Picker("Found in your home folder", selection: Binding { folder } set: { dir in
                    if let one = found.first(where: { $0.dir == dir }) { (base, id, label, folder) = (one.extends, one.suggestedId, one.suggestedLabel, one.dir) }
                }) {
                    Text("Choose…").tag("")
                    ForEach(found) { Text("~/\($0.name)").tag($0.dir) }
                }
            }
            Form {
                Picker("Program", selection: $base) {
                    Text("Claude Code").tag("claude-native")
                    Text("Codex").tag("codex-native")
                }
                TextField("Id", text: $id, prompt: Text("claude-work"))
                TextField("Name", text: $label, prompt: Text("Claude Work"))
                TextField("Folder", text: $folder, prompt: Text("~/.claude-work"))
            }
        }
        .task { found = try? await ProviderSettings(source.client).loginFolders() }
    }
}

/// A service that is known to work with one of the built-in programs.
private struct RecipeSheet: View {
    let source: PageSource
    @State private var recipes: [ProviderRecipe]?
    @State private var error: String?
    @State private var chosen: ProviderRecipe?
    @State private var id = ""
    @State private var label = ""
    @State private var address = ""
    @State private var key = ""
    @State private var models: [String] = []

    var body: some View {
        let recipe = chosen
        let isReady = recipe.map { recipe in
            (recipe.needsKey != true || !key.trimmingCharacters(in: .whitespaces).isEmpty) && (recipe.modelsRequired != true || !models.isEmpty)
                && (recipe.needsBaseUrl != true || !address.trimmingCharacters(in: .whitespaces).isEmpty)
        }
        ActionSheet(title: recipe.map { "Add \($0.label)" } ?? "Add a provider from a recipe", action: "Add", isEnabled: isReady == true) {
            guard let recipe else { return false }
            try await ProviderSettings(source.client).add(.init(
                recipe: recipe.id, id: id.trimmingCharacters(in: .whitespaces), label: label.trimmingCharacters(in: .whitespaces),
                baseUrl: recipe.needsBaseUrl == true ? address.trimmingCharacters(in: .whitespaces) : "", models: models, key: recipe.needsKey == true ? key.trimmingCharacters(in: .whitespacesAndNewlines) : ""
            ))
            source.reload()
            return true
        } content: {
            if let recipe { form(recipe) } else { list }
        }
        .task {
            do { recipes = try await ProviderSettings(source.client).recipes() } catch { if !Task.isCancelled, !(error is CancellationError) { self.error = error.localizedDescription } }
        }
    }

    @ViewBuilder private var list: some View {
        if let error { ErrorText(error) } else if let recipes {
            if recipes.isEmpty { Text("This daemon has no recipes.").foregroundStyle(.secondary) }
            ScrollView {
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(recipes) { recipe in
                        Button {
                            (chosen, models) = (recipe, (recipe.models ?? []).map(\.id))
                        } label: {
                            HStack {
                                VStack(alignment: .leading) {
                                    Text(recipe.label)
                                    Text(recipe.description).font(.ui(.callout)).foregroundStyle(.secondary).multilineTextAlignment(.leading)
                                }
                                Spacer()
                                if recipe.unverified == true { Pill(text: "Not tried", tone: .warning) }
                                Pill(text: recipe.endpointKind)
                            }
                            .padding(8)
                            .contentShape(.rect)
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            .frame(height: 340)
        } else { ProgressView() }
    }

    private func form(_ recipe: ProviderRecipe) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 10) {
                // What was typed belongs to the recipe that was chosen.
                Button("Other Recipes", systemImage: "chevron.left") { (chosen, id, label, address, key, models) = (nil, "", "", "", "", []) }.buttonStyle(.link)
                ForEach(recipe.notes ?? [], id: \.self) { Text($0).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true) }
                if recipe.unverified == true {
                    Label("Never tried with the real service" + (recipe.unverifiedAspects?.isEmpty == false ? ": " + (recipe.unverifiedAspects ?? []).joined(separator: ", ") : "") + ".", systemImage: "exclamationmark.triangle")
                        .foregroundStyle(.caution).fixedSize(horizontal: false, vertical: true)
                }
                if let page = recipe.page { Link("Its documentation", destination: page) }
                Form {
                    if recipe.needsKey == true { SecureField("API key", text: $key) }
                    if recipe.needsBaseUrl == true { TextField("Address", text: $address, prompt: Text("https://…")) }
                    TextField("Name", text: $label, prompt: Text(recipe.label))
                    TextField("Id", text: $id, prompt: Text(recipe.id))
                    Section("Models") { NameList(names: models, placeholder: "Model id") { models = $0 } }
                }
            }
        }
        .frame(height: 340)
    }
}
