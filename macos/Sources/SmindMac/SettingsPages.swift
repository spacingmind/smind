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
    let read: @MainActor (RPCClient) async throws -> Value
    @ViewBuilder let content: (Value, PageSource) -> Content
    @State private var shown: (key: String, value: Value, source: PageSource)?
    @State private var error: String?
    @State private var round = 0

    private struct Trigger: Equatable { var key: String; var count: Int; var round: Int }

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
        .task(id: Trigger(key: key, count: app.hub.changes.count(topics), round: round)) {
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

extension ErrorText {
    /// Nothing without an error.
    init?(_ text: String?) {
        guard let text else { return nil }
        self.init(text)
    }
}

enum SettingsPage: String, CaseIterable, Identifiable {
    case general, appearance, notifications, shortcuts, terminal
    case connections, daemon
    case providers, profiles
    case about

    var id: String { rawValue }

    static let groups: [(name: String?, pages: [SettingsPage])] = [
        (nil, [.general, .appearance, .notifications, .shortcuts, .terminal]),
        ("Agents", [.providers, .profiles]),
        ("Daemon", [.connections, .daemon]),
        (nil, [.about]),
    ]

    var title: String {
        switch self {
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
                        ForEach(group.pages) { Label($0.title, systemImage: $0.symbol).tag($0) }
                    } header: {
                        if let name = group.name { Text(name) }
                    }
                }
            }
            .listStyle(.sidebar)
            .navigationSplitViewColumnWidth(200)
            .toolbar(removing: .sidebarToggle)
        } detail: {
            NavigationStack { page(hub.settingsPage).navigationTitle(hub.settingsPage.title) }
                // Another page starts at its top.
                .id(hub.settingsPage)
        }
        .frame(minWidth: 760, idealWidth: 820, minHeight: 520, idealHeight: 620)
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
        case .about: AboutSettings()
        }
    }
}
