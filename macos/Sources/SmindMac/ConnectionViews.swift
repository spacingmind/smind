import SmindKit
import SwiftUI

struct ConnectionSettings: View {
    @Environment(AppModel.self) private var app
    @State private var renamed: SavedConnection?
    @State private var name = ""
    @State private var removed: SavedConnection?
    @State private var hosts: [ProviderHost] = []

    var body: some View {
        let list = app.connections
        Form {
            Section("Connections") {
                ForEach(list.all) { connection in
                    HStack {
                        VStack(alignment: .leading) {
                            Text(connection.name)
                            Text(connection.detail).font(.ui(.caption)).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
                        }
                        Spacer()
                        if connection.id == list.selectedID { Text(state).foregroundStyle(.secondary) } else { Button("Connect") { app.hub.connect(to: connection) } }
                    }
                    .contextMenu {
                        Button("Rename…") {
                            name = connection.name
                            renamed = connection
                        }
                        Button("Remove…", role: .destructive) { removed = connection }.disabled(connection.isLocal || connection.id == list.selectedID)
                    }
                }
                Button("Add Connection…") { app.sheet = .addConnection }
            }
            if !hosts.isEmpty {
                Section("From the Daemon to the Agents' Makers") {
                    ForEach(hosts) { host in
                        LabeledContent {
                            Pill(text: host.isFine ? "Reachable" : host.state == "degraded" ? "Shaky" : "Not reachable", tone: host.isFine ? .good : host.state == "degraded" ? .warning : .bad)
                        } label: {
                            Text(host.name)
                            if !host.isFine {
                                if let since = host.since { Text("Since \(since.formatted(date: .abbreviated, time: .shortened))") }
                                if let error = host.lastErr, !error.isEmpty { Text(error).lineLimit(3) }
                            }
                        }
                    }
                }
            }
            Text("Passwords and sessions are not saved. After this app has quit, a connection with a password asks for it again.").font(.ui(.callout)).foregroundStyle(.secondary)
        }
        .formStyle(.grouped)
        .task(id: app.hub.changes.connection) {
            while !Task.isCancelled {
                hosts = if let client = app.hub.changes.client { await ProviderHost.all(client) } else { [] }
                try? await Task.sleep(for: .seconds(30))
            }
        }
        .alert("Rename connection", isPresented: Binding(get: { renamed != nil }, set: { if !$0 { renamed = nil } })) {
            TextField("Name", text: $name)
            Button("Rename") { if let renamed { list.rename(renamed.id, to: name) } }
            Button("Cancel", role: .cancel) {}
        }
        .confirmationDialog("Remove \(removed?.name ?? "")?", isPresented: Binding(get: { removed != nil }, set: { if !$0 { removed = nil } })) {
            Button("Remove", role: .destructive) { if let removed { app.hub.remove(removed) } }
        } message: {
            Text("Nothing changes on that machine. A relay host has to be paired again.")
        }
    }

    private var state: String {
        switch app.connection.phase {
        case .connected: "Connected"
        case .connecting: "Connecting"
        case .waiting: "Not connected"
        }
    }
}

/// Menu to switch between the saved connections.
struct ConnectionPicker: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        let list = app.connections
        Picker("Connection", selection: Binding(get: { list.selectedID }, set: { id in if let new = list.all.first(where: { $0.id == id }) { app.hub.connect(to: new) } })) {
            ForEach(list.all) { Text($0.name).tag($0.id) }
        }
        .pickerStyle(.inline)
        Button("Add Connection…") { app.sheet = .addConnection }
    }
}

/// Adds a connection one of three ways. Nothing is saved until the daemon has answered.
struct AddConnectionSheet: View {
    @Environment(\.dismiss) private var dismiss
    @State private var way = ConnectionForm.Way.url

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Add a connection").font(.ui(.headline))
            Picker("How", selection: $way) { ForEach(ConnectionForm.Way.allCases) { Text($0.name).tag($0) } }.pickerStyle(.segmented).labelsHidden()
            ConnectionForm(way: $way) { dismiss() }
            HStack {
                Spacer()
                Button("Cancel", role: .cancel) { dismiss() }.keyboardShortcut(.cancelAction)
            }
        }
        .padding(20)
        .frame(width: 500)
    }
}

struct ConnectionForm: View {
    enum Way: String, CaseIterable, Identifiable {
        case url, ssh, relay
        var id: Self { self }
        var name: String { ["url": "Address", "ssh": "SSH", "relay": "Relay Link"][rawValue] ?? "" }
    }

    @Environment(AppModel.self) private var app
    @Binding var way: Way
    let done: () -> Void

    @State private var name = ""
    @State private var entry = AddressEntry()
    @State private var host = ""
    @State private var sshPort = ""
    @State private var daemonPort = ""
    @State private var pairing = ""
    @State private var offer: RelayOffer?
    /// What was asked for, until it is done or the form is gone.
    @State private var work: Task<Void, Never>?
    @State private var isBusy = false
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Group {
                switch way {
                case .url: url
                case .ssh: ssh
                case .relay: relay
                }
                TextField("Name (optional)", text: $name)
            }
            .disabled(isBusy)
            if let error { ErrorText(error) }
            HStack {
                if isBusy { ProgressView().controlSize(.small) }
                Spacer()
                Button(next, action: go).keyboardShortcut(.defaultAction).disabled(isBusy || !isFilled)
            }
        }
        .textFieldStyle(.roundedBorder)
        .autocorrectionDisabled()
        .onChange(of: way) { error = nil }
        .onChange(of: entry.address) { error = nil }
        .onChange(of: pairing) { (offer, error) = (nil, nil) }
        .onDisappear { work?.cancel() }
    }

    @ViewBuilder private var url: some View {
        TextField("http://host:4648", text: $entry.address)
        if let probe = entry.probe {
            Label("sMind \(probe.version ?? "") answers.", systemImage: "checkmark.circle").foregroundStyle(.fine)
            if probe.needsPassword { SecureField("Password of the daemon", text: $entry.password) }
            if let endpoint = try? Endpoint(address: entry.address), !endpoint.isEncrypted, !endpoint.isLoopback {
                Label("This connection is not encrypted. The password and everything after it can be read on the way, unless a VPN such as Tailscale carries it.", systemImage: "exclamationmark.triangle")
                    .font(.ui(.callout)).foregroundStyle(.caution).fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    @ViewBuilder private var ssh: some View {
        Text("Goes through the system's ssh with your keys and settings. Nothing changes on that machine, and the daemon must already run there.")
            .font(.ui(.callout)).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        TextField("Host, such as homelab or user@10.0.0.5", text: $host)
        HStack {
            TextField("SSH port (optional)", text: $sshPort)
            TextField("Daemon port (4648)", text: $daemonPort)
        }
    }

    @ViewBuilder private var relay: some View {
        Text("On the daemon's machine, run `smind relay offer --desktop` and paste the link here. It is like a password: do not share it.")
            .font(.ui(.callout)).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        SecureField("Pairing link", text: $pairing)
        if let offer {
            Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 4) {
                GridRow { Text("Host").foregroundStyle(.secondary); Text(offer.host) }
                GridRow { Text("Relay").foregroundStyle(.secondary); Text(offer.relay) }
                GridRow { Text("Key").foregroundStyle(.secondary); Text(offer.fingerprint).monospaced() }
            }
            .textSelection(.enabled)
            if offer.known == "changed" {
                Label("You already have this host, with another key or certificate. Go on only if you know why it changed.", systemImage: "exclamationmark.triangle.fill")
                    .foregroundStyle(.caution).fixedSize(horizontal: false, vertical: true)
            } else if offer.known == "same" { Text("This host is already paired.").foregroundStyle(.secondary) }
        }
    }

    private var isFilled: Bool {
        switch way {
        case .url: !entry.address.isEmpty && (entry.probe?.needsPassword != true || !entry.password.isEmpty)
        case .ssh: !host.isEmpty
        case .relay: !pairing.isEmpty
        }
    }

    private var next: String {
        switch way {
        case .url: entry.probe == nil ? "Check" : "Connect"
        case .ssh: "Connect"
        case .relay: offer == nil ? "Check" : "Pair"
        }
    }

    private func go() {
        // Someone pasted the link into the first field they saw.
        if way == .url, RelayHelper.isPairingLink(entry.address) {
            (pairing, way) = (entry.address, .relay)
            entry = AddressEntry()
            return
        }
        guard !isBusy, isFilled else { return }
        isBusy = true
        error = nil
        let name = name.trimmingCharacters(in: .whitespacesAndNewlines)
        work = Task {
            defer { isBusy = false }
            do {
                switch way {
                case .url:
                    let endpoint = try Endpoint(address: entry.address)
                    guard let probe = entry.probe else {
                        let found = try await DaemonProbe.ask(endpoint)
                        guard found.isDaemon else { throw ActionFailure("Something answers there, but it is not sMind.") }
                        guard endpoint.isLoopback || found.needsPassword else { throw ActionFailure(DaemonProbe.noPasswordMessage) }
                        return entry.probe = found
                    }
                    let session = probe.needsPassword ? try await DaemonProbe.logIn(endpoint, password: entry.password) : nil
                    entry.password = ""
                    try leave(to: SavedConnection(name: name, endpoint: endpoint), session: session)
                case .ssh:
                    let connection = SavedConnection(name: name, ssh: try SSHTarget(host: host, port: sshPort, daemonPort: daemonPort))
                    try await app.hub.tryOut(connection)
                    try leave(to: connection)
                case .relay:
                    guard let helper = app.relay else { throw ActionFailure("This build of the app cannot use a relay.") }
                    guard let offer else { return offer = try await helper.read(pairing, saving: false) }
                    if offer.id != app.connections.selectedID, !app.hub.mayQuit("Switch without Saving") { throw CancellationError() }
                    let saved = try await helper.read(pairing, saving: true)
                    pairing = ""
                    do {
                        try leave(to: SavedConnection(id: saved.id, name: name.isEmpty ? saved.host : name, kind: .relay(host: saved.host)), confirmed: true)
                    } catch {
                        if offer.known == "new" { try? await helper.forget(saved.id) }
                        throw error
                    }
                }
                done()
            } catch is CancellationError {} catch { self.error = error.localizedDescription }
        }
    }

    /// Not after the user has closed the form, or wants to stay for what is not saved.
    private func leave(to connection: SavedConnection, session: String? = nil, confirmed: Bool = false) throws {
        try Task.checkCancellation()
        guard app.hub.connect(to: connection, session: session, confirmed: confirmed) else { throw CancellationError() }
    }
}
