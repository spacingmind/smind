import SmindKit
import SwiftUI

/// Where a page's value came from, for changing it.
struct PageSource {
    let client: RPCClient
    /// Reads the page again. For what the daemon has no event for.
    let reload: @MainActor () -> Void
}

/// A page of what the daemon keeps. It reads again when the daemon says that something changed, and starts over for
/// another daemon or another `key`, such as a project.
struct DaemonPage<Value, Content: View>: View {
    @Environment(AppModel.self) private var app
    /// Events that change what is shown, by the start of their names.
    let topics: [String]
    var key = ""
    /// What else is read by, such as a search. What is shown stays until the answer comes.
    var input = ""
    let read: @MainActor (RPCClient) async throws -> Value
    @ViewBuilder let content: (Value, PageSource) -> Content
    @State private var shown: (key: String, value: Value, source: PageSource)?
    @State private var error: String?
    @State private var round = 0

    private struct Trigger: Equatable { var key, input: String; var count, round: Int }

    var body: some View {
        let key = app.connections.selectedID + "/" + key
        Group {
            if let shown, shown.key == key {
                // A lost connection leaves what the user is writing where it is.
                content(shown.value, shown.source).disabled(app.connection.phase != .connected).id(key)
            } else if let error {
                ContentUnavailableView {
                    Label("Could not read this", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(error)
                } actions: {
                    Button("Try Again") { round += 1 }
                }
            } else if app.connection.phase == .connected {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ContentUnavailableView("Not connected to a daemon", systemImage: "bolt.horizontal.circle")
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            // What is shown may be old.
            if shown?.key == key, let error { ErrorText(error).padding(10).frame(maxWidth: .infinity, alignment: .leading).background(.bar) }
        }
        .task(id: Trigger(key: key, input: input, count: app.hub.changes.count(topics), round: round)) {
            guard let client = app.hub.changes.client else { return }
            do {
                let value = try await read(client)
                guard !Task.isCancelled else { return }
                shown = (key, value, PageSource(client: client, reload: { round += 1 }))
                error = nil
            } catch {
                if !Task.isCancelled, !(error is CancellationError) { self.error = error.localizedDescription }
            }
        }
    }
}

/// A page about one project, with a choice of which. It starts with the project of the open task.
struct ProjectPage<Value, Content: View>: View {
    @Environment(AppModel.self) private var app
    let topics: [String]
    var input = ""
    let read: @MainActor (RPCClient, Int64) async throws -> Value
    @ViewBuilder let content: (Value, Int64, PageSource) -> Content

    var body: some View {
        let projects = app.sidebar.sections.map(\.workspace)
        let chosen = [app.hub.settingsWorkspace, app.selectedTask?.workspaceID, projects.first?.id].compactMap { $0 }.first { id in projects.contains { $0.id == id } }
        if let chosen {
            VStack(spacing: 0) {
                Picker("Project", selection: Binding { chosen } set: { app.hub.settingsWorkspace = $0 }) {
                    ForEach(projects) { Text($0.title.isEmpty ? $0.path : $0.title).tag($0.id) }
                }
                .padding(.horizontal, 20)
                .padding(.vertical, 10)
                Divider()
                DaemonPage(topics: topics, key: "\(chosen)", input: input) { try await read($0, chosen) } content: { content($0, chosen, $1) }
            }
        } else if app.connection.phase == .connected {
            ContentUnavailableView("No project yet", systemImage: "folder", description: Text("Add a project first."))
        } else {
            ContentUnavailableView("Not connected to a daemon", systemImage: "bolt.horizontal.circle")
        }
    }
}

extension ErrorText {
    /// Nothing without an error.
    init?(_ text: String?) {
        guard let text else { return nil }
        self.init(text)
    }
}

enum SettingsPage: String, CaseIterable, Identifiable {
    case general, appearance, notifications, shortcuts, terminal
    case connections, daemon, remote, fleet
    case providers, profiles, plugins, toolServers, tools, memory, agentContext, company, gitHub
    case permissions, projectPolicy, grants, rules, browser
    case about

    var id: String { rawValue }

    static let groups: [(name: String?, pages: [SettingsPage])] = [
        (nil, [.general, .appearance, .notifications, .shortcuts, .terminal]),
        ("Agents", [.providers, .profiles, .plugins, .toolServers, .tools, .memory, .agentContext, .company]),
        ("Safety", [.permissions, .projectPolicy, .grants, .rules, .browser]),
        (nil, [.gitHub]),
        ("Daemon", [.connections, .daemon, .remote, .fleet]),
        (nil, [.about]),
    ]

    var title: String {
        switch self {
        case .toolServers: "Tool Servers"
        case .agentContext: "Project Notes"
        case .company: "Company Profile"
        case .projectPolicy: "What May Run"
        case .grants: "Always Allowed"
        case .remote: "Other Devices"
        case .fleet: "Other Computers"
        case .gitHub: "GitHub"
        default: rawValue.capitalized
        }
    }

    var symbol: String {
        switch self {
        case .general: "gearshape"
        case .appearance: "paintpalette"
        case .notifications: "bell.badge"
        case .shortcuts: "keyboard"
        case .terminal: "terminal"
        case .connections: "network"
        case .daemon: "gearshape.2"
        case .providers: "cpu"
        case .profiles: "person.crop.rectangle.stack"
        case .plugins: "puzzlepiece.extension"
        case .toolServers: "wrench.and.screwdriver"
        case .tools: "switch.2"
        case .memory: "brain"
        case .agentContext: "note.text"
        case .company: "building.2"
        case .permissions: "checkmark.shield"
        case .projectPolicy: "line.3.horizontal.decrease.circle"
        case .grants: "checkmark.seal"
        case .rules: "list.bullet.clipboard"
        case .browser: "globe"
        case .fleet: "desktopcomputer.and.macbook"
        case .remote: "iphone.and.arrow.forward"
        case .gitHub: "arrow.triangle.pull"
        case .about: "info.circle"
        }
    }
}

struct SettingsView: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        @Bindable var hub = app.hub
        NavigationSplitView(columnVisibility: .constant(.all)) {
            List(selection: Binding { hub.settingsPage } set: { if let page = $0 { hub.settingsPage = page } }) {
                ForEach(Array(SettingsPage.groups.enumerated()), id: \.offset) { _, group in
                    Section {
                        ForEach(group.pages.filter { $0 != .memory || hub.tools.isOn("memory") }) { Label($0.title, systemImage: $0.symbol).tag($0) }
                    } header: {
                        if let name = group.name { Text(name) }
                    }
                }
            }
            .listStyle(.sidebar)
            .navigationSplitViewColumnWidth(min: 220, ideal: 240, max: 300)
            .toolbar(removing: .sidebarToggle)
        } detail: {
            NavigationStack {
                page(hub.settingsPage)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .navigationTitle(hub.settingsPage.title)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            // Another page starts at its top, and another daemon with none of the pages below.
            .id("\(hub.settingsPage) \(app.connections.selectedID)")
        }
        .frame(minWidth: 780, idealWidth: 860, maxWidth: .infinity, minHeight: 520, idealHeight: 620, maxHeight: .infinity)
        .modifier(Dressed())
    }

    @ViewBuilder private func page(_ page: SettingsPage) -> some View {
        switch page {
        case .general: GeneralPreferences()
        case .appearance: AppearanceSettings()
        case .notifications: NoticePreferences()
        case .shortcuts: ShortcutList(isEditable: true).padding(16)
        case .terminal: TerminalPreferences()
        case .connections: ConnectionSettings()
        case .daemon: DaemonSettings()
        case .providers: ProvidersPage()
        case .profiles: ProfilesPage()
        case .toolServers: ToolServersPage()
        case .plugins: PluginsPage()
        case .tools: ToolsPage()
        case .memory: MemoryPage()
        case .agentContext: AgentContextPage()
        case .company: CompanyPage()
        case .permissions: PermissionsPage()
        case .projectPolicy: ProjectPolicyPage()
        case .grants: GrantsPage()
        case .rules: RulesPage()
        case .browser: AgentBrowserPage()
        case .remote: RemotePage()
        case .fleet: FleetPage()
        case .gitHub: GitHubPage()
        case .about: AboutSettings()
        }
    }
}

private struct ToolsPage: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        let tools = app.hub.tools
        Form {
            if let sets = tools.sets {
                ForEach(sets.filter { !$0.loosens }) { ConfigToggle($0) }
                let risks = sets.filter(\.loosens)
                if !risks.isEmpty {
                    Section("Lifts a protection") {
                        ForEach(risks) { ConfigToggle($0) }
                    }
                }
            } else if tools.unavailable {
                Text("This daemon could not list its tool sets.")
            } else {
                ProgressView("Loading tools…")
            }
        }
        .formStyle(.grouped)
    }
}
