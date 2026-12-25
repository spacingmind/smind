import SmindKit
import SwiftUI

/// Shown when no daemon answers and none was ever chosen: where the daemon comes from, then which agents are ready.
struct FirstRunSheet: View {
    enum Choice: Hashable { case here, connect }

    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    @State private var choice = Choice.here
    @State private var way = ConnectionForm.Way.url
    @State private var isConnected = false

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text(isConnected ? "Your agents" : "Welcome to sMind").font(.ui(.title2).bold())
            if isConnected { AgentChecklist() } else {
                Text("Choose where the daemon runs. It does the work, and this app shows it. You can change this later in Settings.").foregroundStyle(.secondary)
                card(.here, "desktopcomputer", "On this Mac", here)
                card(.connect, "network", "On another machine", "Connect by address, over SSH or through a relay.")
                if choice == .connect {
                    Picker("How", selection: $way) { ForEach(ConnectionForm.Way.allCases) { Text($0.name).tag($0) } }.pickerStyle(.segmented).labelsHidden()
                    ConnectionForm(way: $way) { isConnected = true }
                }
                if choice == .here, [.install, .update].contains(step), !isRunning, app.localDaemon.isBundledUnreleased { UnreleasedWarning().font(.ui(.callout)) }
                if let error = app.localDaemon.error, choice == .here { ErrorText(error) }
            }
            HStack {
                Button(isConnected ? "" : "Skip for Now") { dismiss() }.buttonStyle(.link).opacity(isConnected ? 0 : 1).disabled(isConnected)
                Spacer()
                if app.localDaemon.running != nil { ProgressView().controlSize(.small) }
                if isConnected {
                    Button("Done") {
                        app.hub.hasChosenDaemon = true
                        app.sheet = app.sidebar.hasLoaded && app.sidebar.sections.isEmpty ? .addProject : nil
                    }
                    .keyboardShortcut(.defaultAction)
                } else if choice == .here {
                    Button(step?.rawValue ?? Step.connect.rawValue) { runHere() }.keyboardShortcut(.defaultAction).disabled(step == nil || app.localDaemon.running != nil)
                }
            }
        }
        .padding(24)
        .frame(width: 560)
        .task { await app.localDaemon.refresh() }
    }

    private func card(_ kind: Choice, _ symbol: String, _ title: String, _ text: String) -> some View {
        Button { choice = kind } label: {
            HStack(spacing: 12) {
                Image(systemName: symbol).accessibilityHidden(true).font(.ui(.title2)).frame(width: 32)
                VStack(alignment: .leading, spacing: 2) {
                    Text(title).bold()
                    Text(text).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true).multilineTextAlignment(.leading)
                }
                Spacer()
                Image(systemName: choice == kind ? "checkmark.circle.fill" : "circle").accessibilityHidden(true).foregroundStyle(choice == kind ? AnyShapeStyle(.tint) : AnyShapeStyle(.tertiary))
            }
            .padding(12)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .background(.background.secondary, in: .rect(cornerRadius: 10))
        .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(choice == kind ? AnyShapeStyle(.tint) : AnyShapeStyle(.separator)) }
        .accessibilityAddTraits(choice == kind ? .isSelected : [])
    }

    private var status: DaemonStatus? { app.localDaemon.status }

    /// What was found on this Mac.
    private var here: String {
        guard let status else { return "Looking at this Mac" }
        if let obstacle = status.obstacle { return obstacle }
        let version = status.version.map { " \($0.text)" } ?? ""
        return switch status.owner {
        case .ours: "sMind\(version) already runs here."
        case .someoneElses: "sMind\(version) already runs here, started another way. This app connects to it and leaves it alone."
        case .untouchable(let why): status.version == nil ? why : "sMind\(version) already runs here as a service. This app connects to it and leaves it alone."
        case .none where status.isInstalled: "sMind is installed and not running."
        case .none: app.localDaemon.bundled == nil ? "No daemon runs here, and this build has none inside. Start one with `smind serve`." : "This app installs a daemon and looks after it."
        }
    }

    private var isRunning: Bool { status?.isReachable == true && status?.version != nil }

    /// What this app can do about a daemon here, if anything.
    private enum Step: String { case connect = "Connect", start = "Start", install = "Install", update = "Update" }

    private var step: Step? {
        guard let status else { return nil }
        let canInstall = app.localDaemon.bundled != nil
        if isRunning { return !status.isRunningTooOld ? .connect : status.owner == .ours && canInstall ? .update : nil }
        guard case .none = status.owner else { return nil }
        return status.canStart ? .start : !canInstall ? nil : status.isInstalled ? .update : .install
    }

    private func runHere() {
        // Its own sheet says what an update ends.
        if step == .update, isRunning { return app.sheet = .updateDaemon }
        let action: LocalDaemon.Action? = switch step {
        case .start: .start
        case .install, .update: .install
        case .connect, nil: nil
        }
        Task {
            if let action, await !app.localDaemon.run(action) { return }
            if app.hub.connect(to: app.connections.local) { isConnected = true }
        }
    }
}

/// Every agent the daemon knows, and what each still needs.
struct AgentChecklist: View {
    @Environment(AppModel.self) private var app
    @State private var checks: [String: ProviderCheck] = [:]
    @State private var round = 0

    var body: some View {
        let options = app.chat.options
        VStack(alignment: .leading, spacing: 10) {
            Text("Agents run with their own command line programs and logins.").foregroundStyle(.secondary)
            if case .waiting(let reason) = app.connection.phase { ErrorText(reason) } else if options.providers.isEmpty { ProgressView() }
            ScrollView {
                VStack(spacing: 0) {
                    ForEach(options.providers) { provider in
                        HStack {
                            Text(provider.label)
                            Spacer()
                            switch checks[provider.id]?.state {
                            case nil: ProgressView().controlSize(.small)
                            case .ready: Label("Ready", systemImage: "checkmark.circle.fill").foregroundStyle(.fine)
                            case .notInstalled:
                                Text("Not installed").foregroundStyle(.secondary)
                                Link("Install Guide", destination: ProviderCheck.guide)
                            case .signedOut:
                                Text("Signed out").foregroundStyle(.secondary)
                                Link("How to Sign In", destination: ProviderCheck.guide)
                            case .failed(let why): Text(why).foregroundStyle(.secondary).lineLimit(2).help(why)
                            }
                        }
                        .padding(.vertical, 7)
                        Divider()
                    }
                }
            }
            .frame(maxHeight: 280)
            Button("Check Again") {
                checks = [:]
                round += 1
            }
        }
        .task(id: "\(round) \(options.providers.map(\.id))") {
            await withTaskGroup(of: (String, ProviderCheck).self) { group in
                for provider in options.providers where checks[provider.id] == nil { group.addTask { (provider.id, await options.check(provider)) } }
                for await (id, check) in group { checks[id] = check }
            }
        }
    }
}
