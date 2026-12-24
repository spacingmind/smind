import SmindKit
import SwiftUI

struct PluginsPage: View {
    private struct Read { var list: PluginList; var offered: BuiltInPlugin? }

    var body: some View {
        DaemonPage(topics: ["plugin.", "config."]) { client in
            let api = Plugins(client), list = try await api.list()
            let offered = await api.builtIns().first { $0.id == BuiltInPlugin.recommended }
            return Read(list: list, offered: list.plugins?.contains { $0.id == BuiltInPlugin.recommended } == true ? nil : offered)
        } content: { state, source in
            PluginListView(list: state.list, offered: state.offered, source: source)
        }
        .navigationDestination(for: PluginRoute.self) { route in
            DaemonPage(topics: ["plugin.", "config."], key: route.id) { try await Plugins($0).list() } content: { list, source in
                if let plugin = list.plugins?.first(where: { $0.id == route.id }) {
                    PluginPage(plugin: plugin, areOn: list.globalEnabled, source: source).navigationTitle(plugin.name)
                } else { ContentUnavailableView("This plugin is gone", systemImage: "puzzlepiece.extension") }
            }
        }
    }
}

struct PluginRoute: Hashable { var id: String }

struct PluginListView: View {
    let list: PluginList
    let offered: BuiltInPlugin?
    let source: PageSource
    @State private var doing = Doing()
    @State private var installs = false

    var body: some View {
        Form {
            Section {
                ConfigToggle(key: .plugins, title: "Plugins", help: "Lets installed plugins run. Each one still needs its own yes.")
            }
            if let offered {
                Section("Recommended") {
                    LabeledContent {
                        Button("Install") { Task { if await doing.run("offered", { _ = try await Plugins(source.client).install("builtin:\(offered.id)") }) { source.reload() } } }
                            .disabled(!list.globalEnabled || doing.isBusy)
                            .help(list.globalEnabled ? "" : "Turn plugins on first")
                    } label: {
                        Text(offered.name)
                        if let text = offered.description { Text(text) }
                        Text("Adds \(offered.skills) skills, \(offered.commands) commands and \(offered.profiles) profiles. It stays off until you have read what it does.")
                    }
                    ErrorText(doing.errors["offered"])
                }
            }
            Section("Installed") {
                ForEach(list.plugins ?? []) { plugin in
                    NavigationLink(value: PluginRoute(id: plugin.id)) {
                        LabeledContent { PluginPills(plugin: plugin, areOn: list.globalEnabled) } label: {
                            Text(plugin.name)
                            Text("\(plugin.id), version \(plugin.version)")
                            if let error = plugin.lastError, !error.isEmpty { Text(error).foregroundStyle(.trouble).lineLimit(2) }
                        }
                    }
                }
                if list.plugins?.isEmpty != false { Text("None yet.").foregroundStyle(.secondary) }
            }
        }
        .formStyle(.grouped)
        .toolbar { Button("Install a Plugin", systemImage: "plus") { installs = true }.disabled(!list.globalEnabled).help(list.globalEnabled ? "Install a plugin" : "Turn plugins on first") }
        .sheet(isPresented: $installs) { PluginSourceSheet(plugin: nil, source: source) }
    }
}

private struct PluginPills: View {
    let plugin: Plugin
    let areOn: Bool
    var body: some View {
        if plugin.pending != nil { Pill(text: "Update waits", tone: .warning) }
        if plugin.lastError?.isEmpty == false { Pill(text: "Error", tone: .bad) }
        Pill(text: !plugin.enabled ? "Off" : areOn ? "On" : "On, but plugins are off", tone: !plugin.enabled ? .calm : areOn ? .good : .warning)
    }
}

struct PluginPage: View {
    enum Sheet: String, Identifiable { case enable, update, check, remove; var id: String { rawValue } }

    let plugin: Plugin
    let areOn: Bool
    let source: PageSource
    @State private var doing = Doing()
    @State private var sheet: Sheet?

    var body: some View {
        let consent = plugin.consent
        Form {
            Section {
                LabeledContent { PluginPills(plugin: plugin, areOn: areOn) } label: {
                    Text(plugin.name).font(.ui(.title3).bold())
                    if let text = consent.description, !text.isEmpty { Text(text) }
                    Text("\(plugin.id), version \(plugin.version). Installed \(plugin.installedAt.formatted(.relative(presentation: .named))), changed \(plugin.updatedAt.formatted(.relative(presentation: .named)))")
                }
                HStack {
                    if plugin.enabled { Button("Turn Off") { act { try await Plugins(source.client).disable(plugin.id) } } } else { Button("Turn On…") { sheet = .enable } }
                    Button("Reload") { act { try await Plugins(source.client).reload(plugin.id) } }.help("Reads its files again")
                    if plugin.pending != nil { Button("Read the Update…") { sheet = .update } } else if !plugin.isLinked { Button("Check for an Update…") { sheet = .check } }
                    Button("Remove…", role: .destructive) { sheet = .remove }
                    if doing.isBusy { ProgressView().controlSize(.small) }
                }
                .disabled(!areOn || doing.isBusy)
                if !areOn { Text("Plugins are off, so nothing here can change.").foregroundStyle(.secondary) }
                ErrorText(doing.errors["act"])
            }
            if let pending = plugin.pending {
                Section("Version \(pending.consent.version) Waits for Your Word") { ChangeRows(changes: consent.changes(to: pending.consent)) }
            }
            if let error = plugin.lastError, !error.isEmpty { Section("Last Error") { Text(error).foregroundStyle(.trouble).textSelection(.enabled) } }
            Section(plugin.active ? "What It Does" : "What It Would Do") { ConsentRows(consent: consent) }
            if let conflicts = plugin.conflicts, !conflicts.isEmpty {
                Section("Left Out") { ForEach(Array(conflicts.enumerated()), id: \.offset) { _, one in LabeledContent("\(one.kind) \(one.name)", value: one.reason) } }
            }
        }
        .formStyle(.grouped)
        .sheet(item: $sheet) { sheet in
            switch sheet {
            case .enable: PluginConsentSheet(plugin: plugin, consent: plugin.consent, isUpdate: false, source: source)
            case .update: if let pending = plugin.pending { PluginConsentSheet(plugin: plugin, consent: pending.consent, isUpdate: true, source: source) } else {
                ActionSheet(title: "This update is gone", action: "", isFinished: true) { true } content: { Text("Somebody took it meanwhile, or it was replaced.") }
            }
            case .check: PluginSourceSheet(plugin: plugin, source: source)
            case .remove: PluginRemoveSheet(plugin: plugin, source: source)
            }
        }
    }

    private func act(_ work: @escaping @MainActor () async throws -> Void) {
        Task { if await doing.run("act", work) { source.reload() } }
    }
}

private struct ConsentRows: View {
    let consent: PluginConsent

    var body: some View {
        if consent.dataOnly { Label("It runs nothing. It only adds tool servers, skills or profiles.", systemImage: "checkmark.shield") } else {
            Label("It runs programs as you, with your files and your logins.", systemImage: "exclamationmark.triangle").foregroundStyle(.caution)
        }
        if let warning = consent.linkWarning, !warning.isEmpty { Label(warning.prefix(1).uppercased() + warning.dropFirst(), systemImage: "link").foregroundStyle(.caution) }
        ForEach(consent.rows, id: \.title) { row in
            LabeledContent(row.title) { Text(row.lines.joined(separator: "\n")).textSelection(.enabled).multilineTextAlignment(.trailing) }
        }
        ForEach((consent.profiles ?? []).filter(\.isRisky), id: \.name) { profile in
            Label("\(profile.name): \((profile.escalations ?? []).joined(separator: "; "))", systemImage: "exclamationmark.shield").foregroundStyle(.caution)
        }
    }
}

private struct ChangeRows: View {
    let changes: [PluginConsent.Change]
    var body: some View {
        ForEach(Array(changes.enumerated()), id: \.offset) { _, change in
            LabeledContent("\(change.what), \(change.kind.rawValue.lowercased())") { Text(change.text).textSelection(.enabled).multilineTextAlignment(.trailing) }
        }
        if changes.isEmpty { Text("It says the same as the version that you have.").foregroundStyle(.secondary) }
    }
}

struct PluginConsentSheet: View {
    let plugin: Plugin
    let consent: PluginConsent
    let isUpdate: Bool
    let source: PageSource

    var body: some View {
        ActionSheet(title: isUpdate ? "Update \(plugin.name) to version \(consent.version)?" : "Turn on \(plugin.name)?", action: isUpdate ? "Update" : "Turn On") {
            if isUpdate { try await Plugins(source.client).apply(plugin.id, read: consent) } else { try await Plugins(source.client).enable(plugin.id, read: consent) }
            source.reload()
            return true
        } content: {
            Text(isUpdate ? "The version that you have goes on until you say yes." : "Nothing of it is loaded before you say yes.")
            Form {
                if isUpdate { Section("What Changes") { ChangeRows(changes: plugin.consent.changes(to: consent)) } }
                Section("What It Does") { ConsentRows(consent: consent) }
            }
            .formStyle(.grouped)
            .frame(height: 340)
        }
    }
}

/// Where a plugin, or a newer version of one, comes from.
struct PluginSourceSheet: View {
    let plugin: Plugin?
    let source: PageSource
    @State private var text = ""
    @State private var result: String?

    var body: some View {
        let asks = plugin?.needsSource ?? true
        ActionSheet(title: plugin.map { "Check \($0.name) for an update" } ?? "Install a plugin", action: plugin == nil ? "Install" : "Check",
                    isEnabled: !asks || !text.allSatisfy(\.isWhitespace), isFinished: result != nil) {
            let api = Plugins(source.client)
            if let plugin { result = try await api.check(plugin.id, source: asks ? text : nil).text(before: plugin) } else {
                result = "\(try await api.install(text).name) is installed. It stays off until you have read what it does and turned it on."
            }
            source.reload()
            return false
        } content: {
            if let result { Text(result) } else if asks {
                TextField("Source", text: $text, prompt: Text(plugin == nil ? "A folder, git+https://…@commit, or an archive#sha256=…" : "git+https://…@commit, or an archive#sha256=…"))
                Text(plugin == nil ? "A folder on the daemon's computer, a Git address with its full commit, or an archive with its hash. It stays off until you turn it on." : "The new version's Git address with its full commit, or its archive with its hash.")
                    .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            } else {
                Text("This reads the folder it came from again. A version that runs something else than now waits for your word.").fixedSize(horizontal: false, vertical: true)
            }
        }
    }
}

struct PluginRemoveSheet: View {
    let plugin: Plugin
    let source: PageSource
    @State private var keepsData = false

    var body: some View {
        ActionSheet(title: "Remove \(plugin.name)?", action: "Remove", isDestructive: true) {
            try await Plugins(source.client).remove(plugin.id, keepingData: keepsData)
            source.reload()
            return true
        } content: {
            Text("This removes the plugin, the agents, tool servers and skills that it added, and its files." + (plugin.isLinked ? " The folder that it is linked to stays." : ""))
                .fixedSize(horizontal: false, vertical: true)
            Toggle("Keep what it has stored", isOn: $keepsData)
        }
    }
}
